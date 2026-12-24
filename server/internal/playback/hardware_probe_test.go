package playback

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/bgwork"
	"watchmymedia/server/internal/probe"
)

type fakeHardwareProbe struct {
	fail       map[string]error
	cpuToneMap bool
	noHEVC     bool
	incomplete bool
	// startup comes before the 4K pipeline's first frame; fps is its rate
	// after that (96 when unset).
	startup time.Duration
	fps     float64
	// softwareFPS is the rate of the processor's 1080p test (60 when
	// unset), which its timeout stops at cut when that is set.
	softwareFPS float64
	cut         time.Duration
	calls       [][]string
	timeouts    []time.Duration
}

func (f *fakeHardwareProbe) run(_ context.Context, a []string, d time.Duration) hardwareProbeResult {
	f.calls = append(f.calls, slices.Clone(a))
	f.timeouts = append(f.timeouts, d)
	var result hardwareProbeResult
	has := func(s string) bool { return slices.Contains(a, s) }
	switch {
	case has("-encoders"):
		result.output = " V..... libx264 x264\n V..... h264_nvenc NVIDIA\n V..... hevc_nvenc NVIDIA\n V..... h264_qsv Intel\n V..... h264_amf AMD\n"
		if !f.noHEVC {
			result.output += " V..... libx265 HEVC\n"
		}
	case has("-filters"):
		result.output = " ... subtitles text\n ... overlay image\n"
		if f.cpuToneMap {
			result.output += " ... zscale scale\n ... tonemap map\n"
		}
	case has("-bsfs"):
		return result
	case has("matroska"):
		if err := f.fail["fixture"]; err != nil {
			result.err = err
			return result
		}
		result.err = os.WriteFile(a[len(a)-1], []byte("synthetic stand-in input"), 0o600)
	default:
		stage := "encode"
		joined := strings.Join(a, " ")
		switch {
		case has("-progress") && strings.Contains(joined, filmInput.name):
			stage = "1080p-pipeline"
		case has("-progress"):
			stage = "4k-pipeline"
		case !has("lavfi") && strings.Contains(joined, tenBitInput.name):
			stage = "decode-scale-10bit"
		case !has("lavfi"):
			stage = "decode-scale"
			if strings.Contains(joined, "tonemap_") {
				stage = "decode-tonemap"
			}
		}
		result.err = f.fail[stage]
		switch {
		case stage == "4k-pipeline" && f.incomplete:
			result.output, result.at = "frame=0\nprogress=end\n", []time.Duration{time.Second, time.Second}
		case stage == "4k-pipeline":
			fps := f.fps
			if fps == 0 {
				fps = 96
			}
			result.output, result.at = progressOutput(f.startup, fps, fourKBenchmarkFrames)
		case stage == "1080p-pipeline" && result.err == nil:
			fps := f.softwareFPS
			if fps == 0 {
				fps = 60
			}
			result.output, result.at = progressOutput(200*time.Millisecond, fps, softwareBenchmarkFrames)
			if f.cut > 0 {
				result.output, result.at = cutAt(result.output, result.at, f.cut)
				result.err = context.DeadlineExceeded
			}
		}
	}
	return result
}

// progressOutput is what ffmpeg's -progress writes every 50 ms (-stats_period)
// for frames frames that start after startup and come at fps, with when each
// line arrived.
func progressOutput(startup time.Duration, fps float64, frames int) (string, []time.Duration) {
	var b strings.Builder
	var at []time.Duration
	block := func(t time.Duration, frames int, progress string) {
		fmt.Fprintf(&b, "frame=%d\nfps=0.00\nprogress=%s\n", frames, progress)
		at = append(at, t, t, t)
	}
	done := startup + time.Duration(float64(frames)/fps*float64(time.Second))
	for t := 50 * time.Millisecond; t < done; t += 50 * time.Millisecond {
		n := 0
		if t > startup {
			n = int((t - startup).Seconds() * fps)
		}
		block(t, n, "continue")
	}
	block(done, frames, "end")
	return b.String(), at
}

// cutAt is the progressOutput a timeout at d lets through: the blocks
// written before it.
func cutAt(output string, at []time.Duration, d time.Duration) (string, []time.Duration) {
	n := 0
	for n < len(at) && at[n] <= d {
		n++
	}
	n -= n % 3
	return strings.Join(strings.SplitAfter(output, "\n")[:n], ""), at[:n]
}

func TestHardwareProbesGateTheActualPipeline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		f         fakeHardwareProbe
		gpu, tone bool
		height    int
	}{
		{"complete GPU pipeline", fakeHardwareProbe{}, true, true, 2160},
		{"decoder fails", fakeHardwareProbe{fail: map[string]error{"decode-scale": errors.New("decoder unavailable")}}, false, false, 1080},
		{"tone mapper fails", fakeHardwareProbe{fail: map[string]error{"decode-tonemap": errors.New("tone map unavailable")}}, true, false, 1080},
		{"CPU filters measured too", fakeHardwareProbe{cpuToneMap: true, fail: map[string]error{"decode-tonemap": errors.New("no GPU tone map")}}, true, false, 2160},
		{"slow full pipeline", fakeHardwareProbe{fps: 24}, true, true, 1080},
		{"just below the bar", fakeHardwareProbe{fps: 47}, true, true, 1080},
		{"slow start-up, fast frames", fakeHardwareProbe{startup: 3 * time.Second, fps: 60}, true, true, 2160},
		{"quick start-up, slow frames", fakeHardwareProbe{startup: 10 * time.Millisecond, fps: 40}, true, true, 1080},
		{"not all frames encoded", fakeHardwareProbe{incomplete: true}, true, true, 1080},
		{"HEVC input unavailable", fakeHardwareProbe{noHEVC: true}, true, false, 1080},
		{"benchmark timeout", fakeHardwareProbe{fail: map[string]error{"4k-pipeline": context.DeadlineExceeded}}, true, true, 1080},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var low [][]string
			lowRun := func(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
				low = append(low, a)
				return tc.f.run(ctx, a, d)
			}
			c := detectHardware(t.Context(), "fake-ffmpeg", "nvenc", nil, slog.New(slog.DiscardHandler), tc.f.run, lowRun)
			if c.Encoder != "h264_nvenc" || c.GPUFilters != tc.gpu || c.gpuToneMap != tc.tone || c.MaxHeight != tc.height {
				t.Fatalf("caps=%+v", c)
			}
			// Only building the 4K and 1080p inputs runs below normal priority.
			for _, a := range low {
				if !building4KInput(a) && !building1080pInput(a) {
					t.Fatalf("ran below normal priority: %v", a)
				}
			}
			if len(c.Diagnostics) == 0 {
				t.Fatal("probe results missing")
			}
			// Without a 4K result, the 1080p test times the encoder, on the
			// GPU chain where there is one, and sets the limit.
			if (c.Speed4K == 0) != (c.speed1080 > 0) {
				t.Fatalf("4K %v, 1080p %v", c.Speed4K, c.speed1080)
			}
			if n, ok := measuredConversions(c); !ok || c.Speed4K == 0 && n != ConversionsForHardwareSpeed(c.speed1080) {
				t.Fatalf("limit %d %v from %+v", n, ok, c)
			}
			for _, a := range tc.f.calls {
				if !slices.Contains(a, "-progress") {
					continue
				}
				joined := strings.Join(a, " ")
				switch {
				case slices.Contains(a, "lavfi"):
					t.Fatalf("benchmark did not decode the real input: %v", a)
				case strings.Contains(joined, hdrInput.name):
				case strings.Contains(joined, filmInput.name) && c.Speed4K == 0:
					gpu := strings.Contains(joined, "-hwaccel cuda ") && strings.Contains(joined, "scale_cuda=w=1920:h=1080:format=nv12 -c:v h264_nvenc")
					cpu := !strings.Contains(joined, "-hwaccel") && strings.Contains(joined, "-vf scale=1920:1080,format=yuv420p -c:v h264_nvenc")
					if (c.GPUFilters && !gpu) || (!c.GPUFilters && !cpu) || !strings.Contains(joined, "-frames:v 240 ") {
						t.Fatalf("1080p test: %v", a)
					}
				default:
					t.Fatalf("benchmark: %v", a)
				}
			}
		})
	}
}

// A 10-bit SDR film goes through the GPU chain only after a 10-bit input
// went through it: a chain that fails with one keeps such films on the
// processor, and one that couldn't be checked (no libx265 to build the
// input) keeps them on the GPU, as before the check.
func TestTenBitSourcesAreCheckedOnTheGPU(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	for _, tc := range []struct {
		name        string
		f           fakeHardwareProbe
		tenBitOnCPU bool
		ok          bool
	}{
		{"takes 10-bit frames", fakeHardwareProbe{}, false, true},
		{"refuses 10-bit frames", fakeHardwareProbe{fail: map[string]error{"decode-scale-10bit": errors.New("exit status 234: Unsupported input format p010le")}}, true, false},
		{"no libx265 to check with", fakeHardwareProbe{noHEVC: true}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := detectHardware(t.Context(), "fake-ffmpeg", "nvenc", nil, log, tc.f.run, tc.f.run)
			if c.Encoder != "h264_nvenc" || !c.GPUFilters || c.tenBitOnCPU != tc.tenBitOnCPU {
				t.Fatalf("caps=%+v tenBitOnCPU=%v", c, c.tenBitOnCPU)
			}
			i := slices.IndexFunc(c.Diagnostics, func(d HardwareDiagnostic) bool { return d.Stage == "decode-scale-10bit" })
			if i < 0 || c.Diagnostics[i].OK != tc.ok || c.Diagnostics[i].Encoder != "h264_nvenc" {
				t.Fatalf("diagnostics=%+v", c.Diagnostics)
			}
			if tc.f.noHEVC {
				return
			}
			checked := slices.ContainsFunc(tc.f.calls, func(a []string) bool {
				joined := strings.Join(a, " ")
				return strings.Contains(joined, "-hwaccel cuda") && strings.HasSuffix(a[slices.Index(a, "-i")+1], tenBitInput.name) &&
					strings.Contains(joined, "scale_cuda=w=256:h=144:format=nv12") && strings.Contains(joined, "-c:v h264_nvenc")
			})
			built := slices.ContainsFunc(tc.f.calls, func(a []string) bool {
				return slices.Contains(a, "matroska") && strings.Contains(strings.Join(a, " "), "-pix_fmt yuv420p10le") && filepath.Base(a[len(a)-1]) == tenBitInput.name
			})
			if !checked || !built {
				t.Fatalf("10-bit check ran %v, input built %v: %v", checked, built, tc.f.calls)
			}
		})
	}
	// A chain that fails its 8-bit check isn't checked with 10-bit frames.
	f := fakeHardwareProbe{fail: map[string]error{"decode-scale": errors.New("decoder unavailable")}}
	if c := detectHardware(t.Context(), "fake-ffmpeg", "nvenc", nil, log, f.run, f.run); c.GPUFilters || c.tenBitOnCPU ||
		slices.ContainsFunc(c.Diagnostics, func(d HardwareDiagnostic) bool { return d.Stage == "decode-scale-10bit" }) {
		t.Fatalf("caps=%+v", c)
	}
}

func building4KInput(a []string) bool {
	return slices.Contains(a, "matroska") && filepath.Base(a[len(a)-1]) == hdrInput.name
}

func building1080pInput(a []string) bool {
	return slices.Contains(a, "matroska") && filepath.Base(a[len(a)-1]) == filmInput.name
}

// A Mac whose cores are all busy starves a build below normal priority: it
// is built again at normal priority, and only when it timed out.
func TestStarved4KInputIsBuiltAgainAtNormalPriority(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// low and normal are what the build comes to at each priority.
		low, normal error
		// over: detection itself ends during the low build.
		over    bool
		rebuilt bool
		height  int
	}{
		{"starved below normal priority", context.DeadlineExceeded, nil, false, true, 2160},
		{"times out at normal priority too", context.DeadlineExceeded, context.DeadlineExceeded, false, true, 1080},
		{"ffmpeg fails", errors.New("ffmpeg exited: exit status 1"), nil, false, false, 1080},
		{"detection ends", context.DeadlineExceeded, nil, true, false, 1080},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f := fakeHardwareProbe{}
			// A build cut short leaves part of a file, which must not be
			// mistaken for the input.
			partial := func(a []string, err error) hardwareProbeResult {
				if werr := os.WriteFile(a[len(a)-1], []byte("part of"), 0o600); werr != nil {
					t.Error(werr)
				}
				return hardwareProbeResult{err: err}
			}
			var lows, rebuilds int
			low := func(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
				if building1080pInput(a) {
					// Without a 4K result the 1080p test runs.
					return f.run(ctx, a, d)
				}
				if !building4KInput(a) {
					t.Errorf("ran below normal priority: %v", a)
				}
				lows++
				if tc.over {
					cancel()
				}
				return partial(a, tc.low)
			}
			run := func(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
				if building4KInput(a) {
					rebuilds++
					if tc.normal != nil {
						return partial(a, tc.normal)
					}
				}
				return f.run(ctx, a, d)
			}
			c := detectHardware(ctx, "fake-ffmpeg", "nvenc", nil, slog.New(slog.DiscardHandler), run, low)
			want := 0
			if tc.rebuilt {
				want = 1
			}
			if lows != 1 || rebuilds != want {
				t.Fatalf("built %d times below normal priority, %d at normal priority", lows, rebuilds)
			}
			if c.Encoder != "h264_nvenc" || !c.GPUFilters || c.gpuToneMap != (tc.height == 2160) || c.MaxHeight != tc.height {
				t.Fatalf("caps=%+v", c)
			}
			// The 10-bit input is built first, at normal priority.
			var builds []HardwareDiagnostic
			for _, d := range c.Diagnostics {
				if d.Encoder == "libx265" {
					builds = append(builds, d)
				}
			}
			if len(builds) != 2 || !builds[0].OK || builds[1].OK != (tc.height == 2160) {
				t.Fatalf("4K input diagnostics=%+v", builds)
			}
			for _, a := range f.calls {
				if slices.Contains(a, "-progress") && strings.Contains(strings.Join(a, " "), hdrInput.name) && tc.height != 2160 {
					t.Fatalf("benchmarked an input that was not built: %v", a)
				}
			}
		})
	}
}

func TestSelectedAdapterScopesProbesAndDiagnostics(t *testing.T) {
	t.Parallel()
	n := 2
	f := fakeHardwareProbe{fail: map[string]error{"encode": errors.New(strings.Repeat("driver unavailable ", 500))}}
	c := detectHardware(t.Context(), "fake-ffmpeg", "nvenc", &n, slog.New(slog.DiscardHandler), f.run, f.run)
	if c.HWAccel != "software" || c.Device != nil || c.MaxHeight != 1080 {
		t.Fatalf("failed adapter was selected: %+v", c)
	}
	for _, d := range c.Diagnostics {
		if d.Device == nil || *d.Device != 2 || len([]rune(d.Detail)) > 2000 {
			t.Fatalf("diagnostic=%+v", d)
		}
	}
	for _, a := range f.calls {
		if slices.Contains(a, "h264_qsv") || slices.Contains(a, "h264_amf") {
			t.Fatal("CUDA index was applied to another backend")
		}
		if slices.Contains(a, "h264_nvenc") && !slices.Contains(a, "-gpu") {
			t.Fatalf("encoder omitted adapter: %v", a)
		}
	}
}

func TestWaitingHardwareProbeStopsWithItsContext(t *testing.T) {
	// Sequential: parallel probes have not started while this owns the slot.
	hardwareProbeSlot <- struct{}{}
	defer func() { <-hardwareProbeSlot }()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	f := fakeHardwareProbe{}
	c := detectHardware(ctx, "fake-ffmpeg", "nvenc", nil, slog.New(slog.DiscardHandler), f.run, f.run)
	if ctx.Err() == nil || c.GPUFilters || c.MaxHeight != 1080 {
		t.Fatalf("waiting probe ignored cancellation: %+v", c)
	}
	last := c.Diagnostics[len(c.Diagnostics)-1]
	if last.Stage != "selection" || last.OK || !strings.Contains(last.Detail, "deadline") {
		t.Fatalf("missing cancellation diagnostic: %+v", last)
	}
}

// patientProbe is a probe that waits as long as ffmpeg takes, for tests of
// what it makes: detection gives up on an input after a minute, which a test
// machine busy with every other package's tests can need for the 4K one.
func patientProbe(t *testing.T, ffmpeg string) hardwareProbe {
	t.Helper()
	run := probeRunner(ffmpeg, false)
	patient := func(ctx context.Context, args []string, _ time.Duration) hardwareProbeResult {
		return run(ctx, args, 10*time.Minute)
	}
	return hardwareProbe{ctx: t.Context(), ffmpeg: ffmpeg, log: slog.New(slog.DiscardHandler), run: patient, low: patient}
}

func TestEncodedProbeFixture(t *testing.T) {
	// Keep this CPU-heavy functional check ahead of the parallel session tests.
	ffmpeg := needFFmpeg(t)
	p := patientProbe(t, ffmpeg)
	p.encoders = p.run(t.Context(), []string{"-encoders"}, time.Second*15).output
	if !strings.Contains(p.encoders, " libx265 ") {
		t.Skip("libx265 unavailable")
	}
	input, err := p.fixture(hdrInput)
	defer func() {
		if p.dir != "" {
			_ = os.RemoveAll(p.dir)
		}
	}()
	if err != nil {
		t.Fatal(err)
	}
	info, err := (&probe.Prober{Path: "ffprobe"}).Probe(t.Context(), input)
	if err != nil || len(info.Video) != 1 {
		t.Fatalf("probe: %v, %v", info, err)
	}
	v := info.Video[0]
	if v.Codec != "hevc" || v.BitDepth != 10 || v.Width != 3840 || v.Height != 2160 || v.HDR != "hdr10" {
		t.Fatalf("fixture is not HEVC Main 10 4K HDR: %+v", v)
	}
	// A real decoder must read all 48 frames of the generated HEVC Main 10 input.
	r := p.run(t.Context(), []string{"-stream_loop", "-1", "-i", input, "-vf", "format=yuv420p10le", "-frames:v", "48", "-progress", "pipe:1", "-f", "null", "-"}, time.Second*30)
	if r.err != nil || !strings.Contains(r.output, "frame=48") {
		t.Fatalf("fixture could not be decoded: %v, %s", r.err, r.output)
	}
	filters := p.run(t.Context(), []string{"-filters"}, 15*time.Second).output
	if strings.Contains(filters, " zscale ") && strings.Contains(filters, " tonemap ") {
		c := Capabilities{Encoder: "libx264", HWAccel: "software", zscale: true}
		r = p.run(t.Context(), p.pipelineBenchmarkArgs(c, input), 2*time.Minute)
		if r.err != nil || !strings.Contains(r.output, "frame=48") {
			t.Fatalf("real HDR-to-SDR decode/filter/encode failed: %v, %s", r.err, r.output)
		}
		// Real progress blocks come often enough to time the frames apart from start-up.
		if fps, err := pipelineFPS(r, fourKBenchmarkFrames); err != nil || fps <= 0 {
			t.Fatalf("frames were not timed: %v, %v, %s", fps, err, r.output)
		}
	}
}

// The processor's test runs on a real ffmpeg: its input is a second of
// 1080p H.264, and its conversion is timed.
func TestProcessorTestOnRealFFmpeg(t *testing.T) {
	// Sequential, like TestEncodedProbeFixture: it keeps the processor busy
	// for a second or two.
	ffmpeg := needFFmpeg(t)
	p := patientProbe(t, ffmpeg)
	p.encoders = p.run(t.Context(), []string{"-encoders"}, 15*time.Second).output
	if !strings.Contains(p.encoders, " libx264 ") {
		t.Skip("libx264 unavailable")
	}
	input, err := p.fixture(filmInput)
	defer p.removeInputs()
	if err != nil {
		t.Fatal(err)
	}
	info, err := (&probe.Prober{Path: "ffprobe"}).Probe(t.Context(), input)
	if err != nil || len(info.Video) != 1 {
		t.Fatalf("probe: %v, %v", info, err)
	}
	if v := info.Video[0]; v.Codec != "h264" || v.Width != 1920 || v.Height != 1080 {
		t.Fatalf("input is not 1080p H.264: %+v", v)
	}
	idle := bgwork.Gate{Busy: func() bool { return false }}
	fps, diagnostics, err := measureSoftwareSpeed(t.Context(), idle, ffmpeg, slog.New(slog.DiscardHandler), probeRunner(ffmpeg, false))
	if err != nil || fps <= 0 {
		t.Fatalf("fps=%v err=%v diagnostics=%+v", fps, err, diagnostics)
	}
	t.Logf("the processor's test ran at %.1f fps: %d conversions", fps, ConversionsForSoftwareSpeed(fps))
}

func TestPipelineFPSTimesOnlyTheFrames(t *testing.T) {
	t.Parallel()
	block := func(frames int, progress string) string {
		return fmt.Sprintf("frame=%d\nout_time_us=0\nprogress=%s\n", frames, progress)
	}
	stamps := func(ts ...time.Duration) []time.Duration {
		var at []time.Duration
		for _, t := range ts {
			at = append(at, t, t, t)
		}
		return at
	}
	cut := context.DeadlineExceeded
	for _, tc := range []struct {
		name   string
		output string
		at     []time.Duration
		// ran is how the run ended: nil when ffmpeg finished, cut when its
		// timeout stopped it.
		ran error
		fps float64
		err bool
	}{
		// Two seconds of start-up, then 24 frames in half a second.
		{"start-up not counted", block(0, "continue") + block(24, "continue") + block(48, "end"),
			stamps(time.Second, 2*time.Second, 2*time.Second+500*time.Millisecond), nil, 48, false},
		{"below the bar does not round up", block(0, "continue") + block(24, "continue") + block(48, "end"),
			stamps(time.Second, 2*time.Second, 2*time.Second+500*time.Millisecond+time.Microsecond), nil, 47.9, false},
		{"all frames in the last block", block(0, "continue") + block(48, "end"),
			stamps(time.Second, 2*time.Second), nil, 0, true},
		{"no end", block(0, "continue") + block(48, "continue"),
			stamps(time.Second, 2*time.Second), nil, 0, true},
		{"frames missing", block(10, "continue") + block(40, "end"),
			stamps(time.Second, 2*time.Second), nil, 0, true},
		{"no arrival times", block(10, "continue") + block(48, "end"), nil, nil, 0, true},
		// A slow processor's timeout stops it: timed over what it converted.
		{"stopped by its timeout", block(0, "continue") + block(6, "continue") + block(36, "continue"),
			stamps(time.Second, 2*time.Second, 3*time.Second), cut, 30, false},
		{"stopped before a frame", block(0, "continue") + block(0, "continue"),
			stamps(time.Second, 2*time.Second), cut, 0, true},
		{"stopped after one report", block(0, "continue") + block(6, "continue"),
			stamps(time.Second, 2*time.Second), cut, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fps, err := pipelineFPS(hardwareProbeResult{output: tc.output, at: tc.at, err: tc.ran}, 48)
			if fps != tc.fps || (err != nil) != tc.err {
				t.Fatalf("fps=%v err=%v, want %v (error %v)", fps, err, tc.fps, tc.err)
			}
		})
	}
}

// The processor's test converts a grainy 1080p film the way a play
// converted there does, and gives the frames a second it converted, also
// when its timeout stops a slow processor before the last frame. A
// processor too slow to time in that time counts as the slowest there is.
func TestProcessorTestTimesA1080pConversion(t *testing.T) {
	t.Parallel()
	idle := bgwork.Gate{Busy: func() bool { return false }}
	for _, tc := range []struct {
		name string
		f    fakeHardwareProbe
		fps  float64
		// untimed: the test ran its whole time without a frame it could
		// time, and counts as the slowest speed there is.
		untimed bool
	}{
		{"fast processor", fakeHardwareProbe{softwareFPS: 200}, 200, false},
		{"slow processor stopped by the timeout", fakeHardwareProbe{softwareFPS: 30, cut: softwareBenchmarkTime}, 30, false},
		{"input not built", fakeHardwareProbe{fail: map[string]error{"fixture": errors.New("exit status 1")}}, 0, false},
		{"conversion fails", fakeHardwareProbe{fail: map[string]error{"1080p-pipeline": errors.New("exit status 1")}}, 0, false},
		{"no frame before the timeout", fakeHardwareProbe{softwareFPS: 30, cut: 150 * time.Millisecond}, untimedFPS, true},
		{"one report before the timeout", fakeHardwareProbe{softwareFPS: 10, cut: 320 * time.Millisecond}, untimedFPS, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fps, diagnostics, err := measureSoftwareSpeed(t.Context(), idle, "fake-ffmpeg", slog.New(slog.DiscardHandler), tc.f.run)
			if err != nil || math.Abs(fps-tc.fps) >= 1 || (tc.fps == 0) != (fps == 0) {
				t.Fatalf("fps=%v err=%v, want %v", fps, err, tc.fps)
			}
			if tc.untimed && (fps != untimedFPS || ConversionsForSoftwareSpeed(fps) != 1) {
				t.Fatalf("an untimed test gave %v fps, %d conversions", fps, ConversionsForSoftwareSpeed(fps))
			}
			last := diagnostics[len(diagnostics)-1]
			if last.Encoder != "libx264" || last.Stage != "1080p-pipeline" || last.OK != (fps > 0) || last.FPS != fps || (fps == 0 || tc.untimed) == (last.Detail == "") {
				t.Fatalf("diagnostic=%+v", last)
			}
			var input string
			for i, a := range tc.f.calls {
				joined := strings.Join(a, " ")
				switch {
				case slices.Contains(a, "matroska"):
					input = a[len(a)-1]
					if !strings.Contains(joined, "-i "+filmInput.source+" -frames:v 24") || !strings.Contains(joined, "-c:v libx264 -preset superfast") {
						t.Fatalf("input build: %s", joined)
					}
				case slices.Contains(a, "-progress"):
					for _, want := range []string{"-stream_loop -1 -i " + input + " -an -vf scale=1920:1080,format=yuv420p ",
						"-c:v libx264 -preset veryfast -crf 22 -maxrate 8000000 -bufsize 16000000 -profile:v high ", "-frames:v 240 "} {
						if !strings.Contains(joined, want) {
							t.Fatalf("test lacks %q: %s", want, joined)
						}
					}
					if tc.f.timeouts[i] != softwareBenchmarkTime {
						t.Fatalf("timeout %v", tc.f.timeouts[i])
					}
				default:
					t.Fatalf("unexpected run: %s", joined)
				}
			}
			if input != "" {
				if _, err := os.Stat(filepath.Dir(input)); !os.IsNotExist(err) {
					t.Fatalf("the input was left behind: %v", err)
				}
			}
		})
	}
}

// The processor's test runs only while nothing plays: it waits for plays to
// stop, and starts again from the beginning when one starts during it.
// A play that starts in the test's last second, before the gate looks
// again, shared the processor with it all the same: the test's speed is
// not kept, and the test runs again once nothing plays.
func TestProcessorTestRunsAgainAfterAPlayItMissed(t *testing.T) {
	// Sequential: it holds hardwareProbeSlot, inside a bubble.
	synctest.Test(t, func(t *testing.T) {
		var busy atomic.Bool
		var tests atomic.Int32
		shared, alone := fakeHardwareProbe{softwareFPS: 20}, fakeHardwareProbe{softwareFPS: 50}
		run := func(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
			if !slices.Contains(a, "-progress") {
				return alone.run(ctx, a, d)
			}
			if tests.Add(1) == 1 {
				// The play starts as the first test ends, and the gate
				// hasn't looked since.
				busy.Store(true)
				return shared.run(ctx, a, d)
			}
			return alone.run(ctx, a, d)
		}
		type result struct {
			fps float64
			err error
		}
		done := make(chan result, 1)
		go func() {
			fps, _, err := measureSoftwareSpeed(t.Context(), bgwork.Gate{Busy: busy.Load}, "fake-ffmpeg", slog.New(slog.DiscardHandler), run)
			done <- result{fps, err}
		}()
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := tests.Load(); n != 1 || len(done) != 0 {
			t.Fatalf("%d tests, one shared with a play was kept: %v", n, len(done) != 0)
		}
		busy.Store(false)
		r := <-done
		if r.err != nil || math.Abs(r.fps-50) >= 1 || tests.Load() != 2 {
			t.Fatalf("fps=%v err=%v after %d tests", r.fps, r.err, tests.Load())
		}
	})
}

func TestProcessorTestGivesWayToPlays(t *testing.T) {
	// Sequential: it holds hardwareProbeSlot, inside a bubble.
	synctest.Test(t, func(t *testing.T) {
		var busy atomic.Bool
		busy.Store(true)
		var tests atomic.Int32
		f := fakeHardwareProbe{softwareFPS: 50}
		run := func(ctx context.Context, a []string, d time.Duration) hardwareProbeResult {
			if !slices.Contains(a, "-progress") {
				return f.run(ctx, a, d)
			}
			if busy.Load() {
				t.Error("the test ran during a play")
			}
			if tests.Add(1) == 1 {
				// A play starts during the first.
				busy.Store(true)
				<-ctx.Done()
				return hardwareProbeResult{err: ctx.Err()}
			}
			return f.run(ctx, a, d)
		}
		type result struct {
			fps float64
			err error
		}
		done := make(chan result, 1)
		go func() {
			fps, _, err := measureSoftwareSpeed(t.Context(), bgwork.Gate{Busy: busy.Load}, "fake-ffmpeg", slog.New(slog.DiscardHandler), run)
			done <- result{fps, err}
		}()
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := tests.Load(); n != 0 {
			t.Fatalf("%d tests ran during a play", n)
		}
		busy.Store(false)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if n := tests.Load(); n != 1 || len(done) != 0 {
			t.Fatalf("%d tests, interrupted one finished: %v", n, len(done) != 0)
		}
		busy.Store(false)
		r := <-done
		if r.err != nil || math.Abs(r.fps-50) >= 1 || tests.Load() != 2 {
			t.Fatalf("fps=%v err=%v after %d tests", r.fps, r.err, tests.Load())
		}
	})
}
