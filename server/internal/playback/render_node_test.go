package playback

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeLinuxProbe is an ffmpeg on Linux with VAAPI and QSV encoders.
type fakeLinuxProbe struct {
	fakeHardwareProbe
	encodeErr error
}

func (f *fakeLinuxProbe) run(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
	if slices.Contains(a, "-encoders") {
		f.calls = append(f.calls, slices.Clone(a))
		return hardwareProbeResult{output: " V..... libx264 x264\n V..... libx265 HEVC\n V..... h264_qsv Intel\n V..... hevc_qsv Intel\n V..... h264_vaapi VAAPI\n V..... hevc_vaapi VAAPI\n"}
	}
	if f.encodeErr != nil && slices.Contains(a, "lavfi") && !slices.Contains(a, "matroska") {
		f.calls = append(f.calls, slices.Clone(a))
		return hardwareProbeResult{err: f.encodeErr}
	}
	return f.fakeHardwareProbe.run(ctx, a, d)
}

// Without a render node, VAAPI and QSV are not probed on Linux: each gets a
// diagnostic that says what is missing, and software is used.
func TestLinuxWithoutRenderNodeExplainsItself(t *testing.T) {
	t.Parallel()
	none := func(*int) string { return "" }
	f := fakeLinuxProbe{}
	c := detectHardwareOn(t.Context(), "fake-ffmpeg", "auto", nil, slog.New(slog.DiscardHandler), f.run, f.run, "linux", none)
	if c.HWAccel != "software" || c.Encoder != "libx264" {
		t.Fatalf("caps=%+v", c)
	}
	var devices []HardwareDiagnostic
	for _, d := range c.Diagnostics {
		if d.Stage == "device" {
			devices = append(devices, d)
		}
	}
	if len(devices) != 4 {
		t.Fatalf("device diagnostics: %+v", c.Diagnostics)
	}
	for _, d := range devices {
		if d.OK || !strings.Contains(d.Detail, "--device /dev/dri") {
			t.Fatalf("diagnostic=%+v", d)
		}
	}
	for _, a := range f.calls {
		if slices.Contains(a, "h264_vaapi") || slices.Contains(a, "h264_qsv") {
			t.Fatalf("probed without a node: %v", a)
		}
	}
	// An index that names a node the machine lacks says which.
	one := 1
	f = fakeLinuxProbe{}
	c = detectHardwareOn(t.Context(), "fake-ffmpeg", "vaapi", &one, slog.New(slog.DiscardHandler), f.run, f.run, "linux", none)
	if c.HWAccel != "software" || !strings.Contains(c.Diagnostics[0].Detail, "renderD129 does not exist") {
		t.Fatalf("caps=%+v diagnostics=%+v", c, c.Diagnostics)
	}
}

// A render node the server's user may not open fails every VAAPI probe with
// ffmpeg's "Permission denied"; the diagnostic names the node and the fix.
func TestRenderNodePermissionDeniedIsExplained(t *testing.T) {
	t.Parallel()
	node := func(*int) string { return "/dev/dri/renderD128" }
	f := fakeLinuxProbe{encodeErr: errors.New("exit status 1: Failed to open /dev/dri/renderD128: Permission denied")}
	c := detectHardwareOn(t.Context(), "fake-ffmpeg", "vaapi", nil, slog.New(slog.DiscardHandler), f.run, f.run, "linux", node)
	if c.HWAccel != "software" {
		t.Fatalf("caps=%+v", c)
	}
	var found bool
	for _, d := range c.Diagnostics {
		if d.Encoder == "h264_vaapi" && d.Stage == "encode" {
			found = true
			if d.OK || !strings.Contains(d.Detail, "cannot open /dev/dri/renderD128") || !strings.Contains(d.Detail, "--device /dev/dri") {
				t.Fatalf("diagnostic=%+v", d)
			}
		}
	}
	if !found {
		t.Fatalf("no encode diagnostic: %+v", c.Diagnostics)
	}
	// The probe named the node for the encoder and uploaded to it.
	for _, a := range f.calls {
		if slices.Contains(a, "h264_vaapi") {
			joined := strings.Join(a, " ")
			if !strings.Contains(joined, "-init_hw_device vaapi=va:/dev/dri/renderD128 -filter_hw_device va") || !strings.Contains(joined, "format=nv12,hwupload") || strings.Contains(joined, "-vaapi_device") {
				t.Fatalf("vaapi probe: %s", joined)
			}
			return
		}
	}
	t.Fatal("h264_vaapi was not probed")
}

// A working VAAPI node on Linux gets the GPU pipeline proved like the others:
// the decode-scale and decode-tonemap probes run the vaapi chain on the node,
// and a QSV index on Linux is a render node too.
func TestLinuxVAAPIPipelineIsProved(t *testing.T) {
	t.Parallel()
	node := func(d *int) string {
		if d != nil && *d == 1 {
			return "/dev/dri/renderD129"
		}
		return "/dev/dri/renderD128"
	}
	f := fakeLinuxProbe{}
	c := detectHardwareOn(t.Context(), "fake-ffmpeg", "vaapi", nil, slog.New(slog.DiscardHandler), f.run, f.run, "linux", node)
	if c.HWAccel != "vaapi" || c.Encoder != "h264_vaapi" || c.HEVCEncoder != "hevc_vaapi" || !c.GPUFilters || !c.gpuToneMap || !c.ToneMap {
		t.Fatalf("caps=%+v", c)
	}
	var scale, tone bool
	for _, a := range f.calls {
		joined := strings.Join(a, " ")
		if strings.Contains(joined, "scale_vaapi") && strings.Contains(joined, "-hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi -init_hw_device vaapi=va:/dev/dri/renderD128") {
			if strings.Contains(joined, "tonemap_vaapi=format=nv12") {
				tone = true
			} else {
				scale = true
			}
		}
	}
	if !scale || !tone {
		t.Fatalf("pipeline probes missing (scale %v, tone %v): %v", scale, tone, f.calls)
	}
	// Mesa (AMD) has no tonemap_vaapi: GPU scaling stays, GPU tone mapping goes.
	f = fakeLinuxProbe{fakeHardwareProbe{cpuToneMap: true, fail: map[string]error{"decode-tonemap": errors.New("Function not implemented")}}, nil}
	c = detectHardwareOn(t.Context(), "fake-ffmpeg", "vaapi", nil, slog.New(slog.DiscardHandler), f.run, f.run, "linux", node)
	if c.HWAccel != "vaapi" || !c.GPUFilters || c.gpuToneMap || !c.ToneMap {
		t.Fatalf("amd caps=%+v", c)
	}
	one := 1
	f = fakeLinuxProbe{}
	c = detectHardwareOn(t.Context(), "fake-ffmpeg", "qsv", &one, slog.New(slog.DiscardHandler), f.run, f.run, "linux", node)
	if c.HWAccel != "qsv" || c.Device == nil || *c.Device != 1 {
		t.Fatalf("qsv caps=%+v", c)
	}
	for _, a := range f.calls {
		if slices.Contains(a, "h264_qsv") && !slices.Contains(a, "qsv=qs:hw,child_device=/dev/dri/renderD129") {
			t.Fatalf("qsv probe lost its render node: %v", a)
		}
	}
}

// fakeRockchipProbe is jellyfin-ffmpeg on a Linux arm64 board: libx264,
// libx265 and Rockchip's MPP encoders, whose HEVC one refuses Main 10. mpp,
// when set, is how every run that opens MPP fails; no2160 is an encoder
// that refuses a 2160p picture, as one rated for 1080p may.
type fakeRockchipProbe struct {
	fakeHardwareProbe
	mpp    error
	no2160 bool
}

func (f *fakeRockchipProbe) run(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
	switch joined := strings.Join(a, " "); {
	case slices.Contains(a, "-encoders"):
		f.calls = append(f.calls, slices.Clone(a))
		return hardwareProbeResult{output: " V..... libx264 x264\n V..... libx265 HEVC\n V..... h264_rkmpp Rockchip MPP\n V..... hevc_rkmpp Rockchip MPP\n"}
	case f.mpp != nil && strings.Contains(joined, "rkmpp"):
		f.calls = append(f.calls, slices.Clone(a))
		return hardwareProbeResult{err: f.mpp}
	case f.no2160 && slices.Contains(a, "lavfi") && strings.Contains(joined, "s=3840x2160") && strings.Contains(joined, "_rkmpp"):
		f.calls = append(f.calls, slices.Clone(a))
		return hardwareProbeResult{err: errors.New("exit status 187: Failed to set MPP encoder config: -6")}
	case slices.Contains(a, "hevc_rkmpp") && slices.Contains(a, "main10"):
		f.calls = append(f.calls, slices.Clone(a))
		return hardwareProbeResult{err: errors.New(`exit status 234: Unable to parse "profile" option value "main10"`)}
	}
	return f.fakeHardwareProbe.run(ctx, a, d)
}

// On a Rockchip board, auto finds MPP, last of Linux's backends: it
// converts to H.264 (its HEVC encoder has no Main 10), and its pipeline is
// proved like the others, MPP decoding, the RGA scaling and OpenCL tone
// mapping. Elsewhere MPP fails to start, and the diagnostic says what it
// needs on a board.
func TestRockchipMPPIsProved(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	none := func(*int) string { return "" }
	for _, pref := range []string{"auto", "rkmpp"} {
		f := fakeRockchipProbe{}
		c := detectHardwareOn(t.Context(), "fake-ffmpeg", pref, nil, log, f.run, f.run, "linux", none)
		if c.HWAccel != "rkmpp" || c.Encoder != "h264_rkmpp" || c.HEVCEncoder != "" || !c.GPUFilters || !c.gpuToneMap || c.MaxHeight != 2160 {
			t.Fatalf("%s: caps=%+v", pref, c)
		}
		var scale, tone, benchmark bool
		for _, a := range f.calls {
			joined := strings.Join(a, " ")
			if !strings.HasPrefix(joined, "-hwaccel rkmpp -hwaccel_device rk -hwaccel_output_format drm_prime -init_hw_device rkmpp=rk -filter_hw_device rk ") {
				continue
			}
			switch {
			case slices.Contains(a, "-progress"):
				benchmark = strings.Contains(joined, "vpp_rkrga=w=3840:h=2160:format=p010,hwmap=derive_device=opencl,tonemap_opencl=") && strings.Contains(joined, "-c:v h264_rkmpp -rc_mode VBR")
			case strings.Contains(joined, "format=drm_prime,format=nv12|p010le|drm_prime,hwupload,vpp_rkrga=w=256:h=144:format=nv12 "):
				scale = true
			case strings.Contains(joined, "vpp_rkrga=w=640:h=360:format=p010,hwmap=derive_device=opencl,tonemap_opencl=tonemap=bt2390:desat=0:peak=100:t=bt709:m=bt709:p=bt709:format=nv12,hwmap=derive_device=rkmpp:reverse=1,format=drm_prime "):
				tone = true
			}
		}
		if !scale || !tone || !benchmark {
			t.Fatalf("%s: pipeline probes missing (scale %v, tone %v, 4K %v): %v", pref, scale, tone, benchmark, f.calls)
		}
		// The 4K test set the limit, so the 1080p one didn't run.
		if c.Speed4K == 0 || c.speed1080 != 0 || !slices.ContainsFunc(c.Diagnostics, func(d HardwareDiagnostic) bool { return d.Stage == "encode-2160p" && d.OK }) {
			t.Fatalf("%s: 4K %v, 1080p %v: %+v", pref, c.Speed4K, c.speed1080, c.Diagnostics)
		}
		if !slices.ContainsFunc(c.Diagnostics, func(d HardwareDiagnostic) bool {
			return d.Encoder == "hevc_rkmpp" && d.Stage == "encode" && !d.OK && strings.Contains(d.Detail, "main10")
		}) {
			t.Fatalf("%s: no Main 10 diagnostic: %+v", pref, c.Diagnostics)
		}
	}

	f := fakeRockchipProbe{mpp: errors.New("exit status 187: Failed to init MPP context: -1")}
	c := detectHardwareOn(t.Context(), "fake-ffmpeg", "auto", nil, log, f.run, f.run, "linux", none)
	if c.HWAccel != "software" || c.Encoder != "libx264" || c.GPUFilters {
		t.Fatalf("without MPP: caps=%+v", c)
	}
	if !slices.ContainsFunc(c.Diagnostics, func(d HardwareDiagnostic) bool {
		return d.Encoder == "h264_rkmpp" && d.Stage == "encode" && !d.OK && strings.Contains(d.Detail, "/dev/mpp_service") && strings.Contains(d.Detail, "/dev/mali0") &&
			strings.Contains(d.Detail, "--device") && strings.Contains(d.Detail, "--security-opt systempaths=unconfined") && strings.Contains(d.Detail, "--security-opt apparmor=unconfined")
	}) {
		t.Fatalf("MPP's failure is not explained: %+v", c.Diagnostics)
	}
}

// A board whose encoder won't encode 2160p, or that has no tone mapping on
// its Mali GPU, isn't put through the 4K test, which would come to nothing
// on it at a high price; its 1080p test, through MPP and the RGA as a play
// runs, sets the conversion limit instead.
func TestRockchipWithout4KIsTimedAt1080p(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	none := func(*int) string { return "" }
	for _, tc := range []struct {
		name string
		f    fakeRockchipProbe
		// probed2160 is whether the encoder was asked for a 2160p picture.
		probed2160 bool
		skipped    string
	}{
		{"encoder rated for 1080p", fakeRockchipProbe{softwareFPS: 100, no2160: true}, true, "2160p"},
		{"no OpenCL on the Mali GPU", fakeRockchipProbe{softwareFPS: 100, fail: map[string]error{"decode-tonemap": errors.New("exit status 1: Failed to get number of OpenCL platforms: -1001")}}, false, "tone mapped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := detectHardwareOn(t.Context(), "fake-ffmpeg", "auto", nil, log, tc.f.run, tc.f.run, "linux", none)
			if c.HWAccel != "rkmpp" || c.Encoder != "h264_rkmpp" || !c.GPUFilters || c.Speed4K != 0 || c.MaxHeight != 1080 || math.Abs(c.speed1080-100) >= 1 {
				t.Fatalf("caps=%+v speed1080=%v", c, c.speed1080)
			}
			if n, ok := measuredConversions(c); !ok || n != 3 {
				t.Fatalf("limit %d %v", n, ok)
			}
			var probed2160, timed bool
			for _, a := range tc.f.calls {
				joined := strings.Join(a, " ")
				switch {
				case strings.Contains(joined, "s=3840x2160") && strings.Contains(joined, "-c:v h264_rkmpp"):
					probed2160 = true
				case slices.Contains(a, "-progress") && strings.Contains(joined, hdrInput.name):
					t.Fatalf("the 4K test ran: %v", a)
				case slices.Contains(a, "-progress"):
					timed = strings.HasPrefix(joined, "-hwaccel rkmpp -hwaccel_device rk -hwaccel_output_format drm_prime -init_hw_device rkmpp=rk -filter_hw_device rk -stream_loop -1 -i ") &&
						strings.HasSuffix(a[slices.Index(a, "-i")+1], filmInput.name) &&
						strings.Contains(joined, "-vf format=drm_prime,format=nv12|p010le|drm_prime,hwupload,vpp_rkrga=w=1920:h=1080:format=nv12 -c:v h264_rkmpp -rc_mode VBR -b:v 8000000")
				}
			}
			if probed2160 != tc.probed2160 || !timed {
				t.Fatalf("2160p probe %v, 1080p test %v: %v", probed2160, timed, tc.f.calls)
			}
			if !slices.ContainsFunc(c.Diagnostics, func(d HardwareDiagnostic) bool {
				return d.Stage == "4k-pipeline" && !d.OK && strings.Contains(d.Detail, "not run") && strings.Contains(d.Detail, tc.skipped)
			}) || !slices.ContainsFunc(c.Diagnostics, func(d HardwareDiagnostic) bool {
				return d.Stage == "1080p-pipeline" && d.OK && d.Encoder == "h264_rkmpp" && d.FPS == c.speed1080
			}) {
				t.Fatalf("diagnostics=%+v", c.Diagnostics)
			}
		})
	}
}
