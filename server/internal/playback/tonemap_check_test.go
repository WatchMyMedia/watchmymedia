package playback

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The chains measured are the ones plays run: a play's own arguments, with
// nothing between them and the encoder but the check that the GPU decoded.
func TestToneChainsTakePlaysArguments(t *testing.T) {
	t.Parallel()
	bt2390 := "tonemap=bt2390:desat=0:peak=100:t=bt709:m=bt709:p=bt709:format="
	type want struct{ input, filters, encoder, format string }
	onGPU := func(hw, encoder string) Capabilities {
		return Capabilities{HWAccel: hw, Encoder: encoder, GPUFilters: true, gpuToneMap: true, zscale: true, DoviToneMap: true}
	}
	vt := onGPU("videotoolbox", "h264_videotoolbox")
	vtInput := "-hwaccel videotoolbox -hwaccel_output_format videotoolbox_vld -init_hw_device videotoolbox=vt -filter_hw_device vt"
	vtScaled := "format=videotoolbox_vld,format=nv12|p010le|videotoolbox_vld,hwupload,scale_vt=w=1280:h=720"
	vtEncoder := "-c:v h264_videotoolbox -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -profile:v high -realtime true"
	qsv := onGPU("qsv", "h264_qsv")
	qsvInput := "-hwaccel qsv -hwaccel_device qs -hwaccel_output_format qsv -init_hw_device qsv=qs -filter_hw_device qs"
	qsvScaled := "format=qsv,format=nv12|p010le|qsv,hwupload=extra_hw_frames=64,vpp_qsv=w=1280:h=720:format="
	qsvEncoder := "-c:v h264_qsv -preset veryfast -b:v 4000000 -maxrate 4000000 -bufsize 8000000"
	// A GPU that scales and can't map HDR leaves plays the processor's filters.
	noMapper := onGPU("nvenc", "h264_nvenc")
	noMapper.gpuToneMap = false
	zscale := "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"
	software := Capabilities{Encoders: []string{"libx264"}, zscale: true, DoviToneMap: true}
	x264 := "-c:v libx264 -preset veryfast -crf 22 -maxrate 4000000 -bufsize 8000000 -profile:v high"

	for _, tc := range []struct {
		name   string
		chains []toneChain
		want   map[string]want
	}{
		{"VideoToolbox", hardwareToneChains(vt), map[string]want{
			chainPlay:      {vtInput, vtScaled + ":color_matrix=bt709:color_primaries=bt709:color_transfer=bt709", vtEncoder, "p010le on the GPU"},
			chainGPUDecode: {vtInput, vtScaled + ",hwdownload,format=p010le,tonemapx=" + bt2390 + "nv12", vtEncoder, "nv12"},
			chainGPUCurve:  {vtInput, vtScaled + ",tonemap_videotoolbox=" + bt2390 + "nv12", vtEncoder, "nv12 on the GPU"},
		}},
		{"Quick Sync", hardwareToneChains(qsv), map[string]want{
			chainPlay:      {qsvInput, qsvScaled + "nv12:tonemap=1:out_color_matrix=bt709:out_color_primaries=bt709:out_color_transfer=bt709", qsvEncoder, "nv12 on the GPU"},
			chainGPUDecode: {qsvInput, qsvScaled + "p010le,hwdownload,format=p010le,tonemapx=" + bt2390 + "nv12", qsvEncoder, "nv12"},
			chainGPUCurve: {qsvInput, qsvScaled + "p010le,hwmap=derive_device=opencl:mode=read,tonemap_opencl=" + bt2390 +
				"nv12,hwmap=derive_device=qsv:mode=write:reverse=1:extra_hw_frames=64,format=qsv", qsvEncoder, "nv12 on the GPU"},
		}},
		{"NVENC with no tone mapper", hardwareToneChains(noMapper), map[string]want{
			chainPlay: {"", "scale=1280:720," + zscale, "-c:v h264_nvenc -preset p4 -rc vbr -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -profile:v high", "yuv420p"},
			chainGPUDecode: {"-hwaccel cuda -hwaccel_device cu -hwaccel_output_format cuda -init_hw_device cuda=cu -filter_hw_device cu",
				"format=cuda,format=nv12|p010le|cuda,hwupload,scale_cuda=w=1280:h=720:format=p010le,hwdownload,format=p010le,tonemapx=" + bt2390 + "nv12",
				"-c:v h264_nvenc -preset p4 -rc vbr -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -profile:v high", "nv12"},
		}},
		{"the processor", processorToneChains(software), map[string]want{
			chainProcessor:  {"", "scale=1280:720,tonemapx=" + bt2390 + "yuv420p", x264, "yuv420p"},
			chainProcessorZ: {"", "scale=1280:720," + zscale, x264, "yuv420p"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.chains) != len(tc.want) {
				t.Fatalf("%d chains, want %d", len(tc.chains), len(tc.want))
			}
			for _, chain := range tc.chains {
				if chain.err != "" {
					t.Fatalf("%s: %s", chain.name, chain.err)
				}
				c := chain.build(toneSpec("hdr10", 1280, 720))
				format := c.format
				if c.onGPU {
					format += " on the GPU"
				}
				got := want{strings.Join(c.input, " "), strings.Join(c.filters, ","), strings.Join(c.encoder, " "), format}
				if got != tc.want[chain.name] {
					t.Errorf("%s:\n got %+v\nwant %+v", chain.name, got, tc.want[chain.name])
				}
			}
		})
	}
	// VAAPI's encoder takes only frames on its device, so what the
	// processor mapped goes back up, and comes down again to be read.
	vaapi := onGPU("vaapi", "h264_vaapi")
	vaapi.gpuToneMap = false
	for _, chain := range hardwareToneChains(vaapi)[:2] {
		c := chain.build(toneSpec("hdr10", 1280, 720))
		if !c.onGPU || c.format != "nv12" || !strings.HasSuffix(strings.Join(c.filters, ","), ",format=nv12,hwupload") {
			t.Errorf("VAAPI, %s: %+v", chain.name, c)
		}
	}
}

// fakeToneMachine stands in for ffmpeg on a machine with an NVIDIA GPU: it
// gives the charts back as levels says for the filters it is run with.
type fakeToneMachine struct {
	fakeHardwareProbe
	mu       sync.Mutex
	tonemapx bool
	// broken fails every run whose arguments hold it.
	broken string
	timed  map[string]int
}

func (f *fakeToneMachine) run(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	joined := strings.Join(a, " ")
	switch {
	case f.broken != "" && strings.Contains(joined, f.broken):
		return hardwareProbeResult{err: errors.New("ffmpeg exited: exit status 1: no " + f.broken)}
	case slices.Contains(a, "-version"):
		return hardwareProbeResult{output: "ffmpeg version 1 for tests\nbuilt with nothing\n"}
	case slices.Contains(a, "-filters"):
		r := f.fakeHardwareProbe.run(ctx, a, d)
		if f.tonemapx {
			r.output += " ... tonemapx map\n"
		}
		return r
	case slices.Contains(a, "filter=tonemapx"):
		return hardwareProbeResult{output: "apply_dovi"}
	case slices.Contains(a, "yuv4mpegpipe"):
		codes := steps(16, 5)
		if strings.Contains(joined, "tonemap_cuda") {
			// A mapper that turns everything up to a nit black.
			for i := range codes[:darkPatches()+1] {
				codes[i] = 16
			}
		}
		if strings.Contains(joined, "format=yuv420p10le") {
			// The chart read back, by its name.
			for _, chart := range toneCharts {
				if strings.Contains(joined, chart.input().name) {
					for i, nits := range chartNits {
						codes[i] = chart.code(nits)
					}
				}
			}
			return hardwareProbeResult{err: os.WriteFile(a[len(a)-1], madeUpFrame(640, 360, true, false, codes), 0o600)}
		}
		return hardwareProbeResult{err: os.WriteFile(a[len(a)-1], madeUpFrame(640, 360, false, false, codes), 0o600)}
	case slices.Contains(a, "-progress") && strings.Contains(joined, "hdr10-film-"):
		f.timed[joined]++
		output, at := progressOutput(100*time.Millisecond, 100, 10_000)
		output, at = cutAt(output, at, d)
		return hardwareProbeResult{output: output, at: at, err: context.DeadlineExceeded}
	}
	return f.fakeHardwareProbe.run(ctx, a, d)
}

func TestCheckToneMapping(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		f    *fakeToneMachine
		// chains are the outcomes in the report's order: the dark patches
		// told apart on the first chart, or part of why it can't run.
		chains []string
		note   string
		err    string
	}{
		{"every filter there", &fakeToneMachine{cpuToneMap: true, tonemapx: true},
			[]string{"0", "8", "8", "8"}, "", ""},
		{"no tonemapx", &fakeToneMachine{cpuToneMap: true},
			[]string{"0", "no tonemapx filter", "no tonemapx filter", "8"}, "", ""},
		{"no zscale", &fakeToneMachine{tonemapx: true},
			[]string{"0", "8", "8", "lacks the zscale"}, "", ""},
		{"the GPU can't map HDR", &fakeToneMachine{cpuToneMap: true, tonemapx: true, broken: "tonemap_cuda"},
			[]string{"8", "8", "8", "8"}, "the processor maps HDR on this path: ffmpeg exited: exit status 1: no tonemap_cuda", ""},
		{"the GPU can't scale", &fakeToneMachine{cpuToneMap: true, tonemapx: true, broken: "scale_cuda"},
			[]string{"8", "can't decode and scale: ffmpeg exited: exit status 1: no scale_cuda", "8", "8"}, "the processor maps HDR on this path: ffmpeg exited: exit status 1: no scale_cuda", ""},
		{"the encoder doesn't work", &fakeToneMachine{cpuToneMap: true, tonemapx: true, broken: "h264_nvenc"},
			[]string{"no h264_nvenc", "8", "8"}, "", ""},
		{"a filter that fails when it runs", &fakeToneMachine{cpuToneMap: true, tonemapx: true, broken: "tonemapx="},
			[]string{"0", "no tonemapx=", "no tonemapx=", "8"}, "", ""},
		{"no libx265", &fakeToneMachine{noHEVC: true}, nil, "", "build the chart HDR10 on black, 4K: libx265 is unavailable"},
		{"no ffmpeg", &fakeToneMachine{broken: "-version"}, nil, "", "start ffmpeg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.f.timed = map[string]int{}
			check := ToneMapCheck{FFmpeg: "fake-ffmpeg", HWAccel: "nvenc", AtOnce: 2, Time: 2 * time.Second, Log: slog.New(slog.DiscardHandler)}
			report, err := checkToneMapping(t.Context(), check, tc.f.run)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("error %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if report.Version != "ffmpeg version 1 for tests" || len(report.Charts) != 8 || report.ChartsOff != 0 || !slices.Equal(report.Sizes, []string{"4K to 1080p", "4K to 720p", "1080p to 1080p"}) {
				t.Fatalf("report %+v", report)
			}
			if len(report.Chains) != len(tc.chains) {
				t.Fatalf("%d chains, want %d: %+v", len(report.Chains), len(tc.chains), report.Chains)
			}
			for i, c := range report.Chains {
				want := tc.chains[i]
				if c.Err != "" {
					if len(want) == 1 || !strings.Contains(c.Err, want) || len(c.Speeds) != 0 {
						t.Errorf("%s, %s: can't run: %q, want %q", c.Path, c.Name, c.Err, want)
					}
					continue
				}
				if len(want) != 1 || len(c.Readings) != 8 || c.Readings[0].Detail != int(want[0]-'0') {
					t.Errorf("%s, %s: %+v, want %q", c.Path, c.Name, c.Readings, want)
				}
				for _, s := range c.Speeds {
					if s.Err != "" || len(s.FPS) != 2 || s.FPS[0] < 95 || s.FPS[0] > 105 {
						t.Errorf("%s, %s: speed %+v", c.Path, c.Name, s)
					}
				}
			}
			if note := report.Chains[0].Note; !strings.Contains(note, tc.note) || (note == "") != (tc.note == "") {
				t.Errorf("note %q, want %q", note, tc.note)
			}
			// Each size ran alone and then twice at once.
			for a, n := range tc.f.timed {
				if n != 3 {
					t.Errorf("timed %d times, want 3: %s", n, a)
				}
			}
		})
	}
}

// Asked not to time anything, the check only reads the charts; and it ends
// with its context.
func TestCheckToneMappingStops(t *testing.T) {
	t.Parallel()
	f := fakeToneMachine{cpuToneMap: true, tonemapx: true, timed: map[string]int{}}
	check := ToneMapCheck{FFmpeg: "fake-ffmpeg", HWAccel: "nvenc", Time: time.Second, Log: slog.New(slog.DiscardHandler)}
	report, err := checkToneMapping(t.Context(), check, f.run)
	if err != nil || len(f.timed) != 0 || len(report.Sizes) != 0 || len(report.Chains) != 4 {
		t.Fatalf("timed %v, %v: %+v", f.timed, err, report)
	}
	ctx, cancel := context.WithCancel(t.Context())
	stopping := func(c context.Context, a []string, d time.Duration) hardwareProbeResult {
		if slices.Contains(a, "yuv4mpegpipe") && strings.Contains(strings.Join(a, " "), "tonemap_cuda") {
			cancel()
			return hardwareProbeResult{err: ctx.Err()}
		}
		return f.run(c, a, d)
	}
	if report, err := checkToneMapping(ctx, check, stopping); !errors.Is(err, context.Canceled) || len(report.Chains) != 1 {
		t.Fatalf("went on after its context ended: %v, %+v", err, report.Chains)
	}
}
