package playback

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec/ffexectest"
	"watchmymedia/server/internal/logline/linetest"
)

// What a run says decides what is done about it: only words that name the
// graphics hardware may rest it.
func TestCauseOf(t *testing.T) {
	t.Parallel()
	here := filepath.Join(t.TempDir(), "film.mkv")
	if err := os.WriteFile(here, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		tail, path string
		want       failureCause
	}{
		"quick sync's session":    {"[h264_qsv @ 0x1] Error initializing an internal MFX session: unsupported (-3)", here, causeDevice},
		"no NVIDIA driver":        {"[h264_nvenc @ 0x1] Cannot load libcuda.so.1", here, causeDevice},
		"a lost NVIDIA card":      {"[h264_nvenc @ 0x1] dl_fn->cuda_dl->cuInit(0) failed -> CUDA_ERROR_NO_DEVICE: no CUDA-capable device is detected", here, causeDevice},
		"NVIDIA out of sessions":  {"[h264_nvenc @ 0x1] OpenEncodeSessionEx failed: out of memory (10): (no details)", here, causeUnknown},
		"a size NVIDIA refuses":   {"[h264_nvenc @ 0x1] No capable devices found", here, causeUnknown},
		"a stream NVDEC refuses":  {"[hevc @ 0x1] decoder->cvdl->cuvidCreateDecoder(&decoder->decoder, params) failed -> CUDA_ERROR_NOT_SUPPORTED: operation not supported", here, causeUnknown},
		"a device that is gone":   {"Device creation failed: -5.\nError opening input files: Input/output error", here, causeDevice},
		"VideoToolbox":            {"[h264_videotoolbox @ 0x1] Error: cannot create compression session: -12903", here, causeUnknown},
		"a file it can't open":    {"Error opening input file /m/film.mkv.\nError opening input files: Invalid data found when processing input", here, causeSource},
		"a file that is gone":     {"[h264_qsv @ 0x1] device failed (-17)", here + ".gone", causeSource},
		"a full disk":             {"av_interleaved_write_frame(): No space left on device", here, causeSource},
		"an encoder's own words":  {"Error while opening encoder - maybe incorrect parameters such as bit_rate, rate, width or height.", here, causeUnknown},
		"nothing said":            {"", here, causeUnknown},
		"one bad frame, reported": {"[hevc @ 0x1] Could not find ref with POC 12", here, causeUnknown},
	} {
		if got := causeOf(c.tail, c.path); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A play has two tries at each way it has, in order, and video made between
// two failures keeps the first from counting.
func TestPlayHealthSteps(t *testing.T) {
	t.Parallel()
	enough := triesForget.Microseconds()
	for name, c := range map[string]struct {
		framesOff bool
		cause     failureCause
		made      []int64 // the video made before each failure
		want      []step
	}{
		"all three ways": {true, causeUnknown, make([]int64, 6), []step{stepAgain, stepFramesOff, stepAgain, stepProcessor, stepAgain, stepFail}},
		"two ways":       {false, causeDevice, make([]int64, 4), []step{stepAgain, stepProcessor, stepAgain, stepFail}},
		"now and then":   {true, causeDevice, []int64{0, enough, enough}, []step{stepAgain, stepAgain, stepAgain}},
		"not long after": {true, causeDevice, []int64{0, enough - 1}, []step{stepAgain, stepFramesOff}},
		"a hang":         {true, causeHang, make([]int64, 1), []step{stepProcessor}},
		"the file":       {true, causeSource, make([]int64, 3), []step{stepFail, stepFail, stepFail}},
	} {
		h := &playHealth{}
		for i, made := range c.made {
			h.made += made
			if got := h.next(c.cause, c.framesOff); got != c.want[i] {
				t.Errorf("%s: failure %d gives step %d, want %d", name, i+1, got, c.want[i])
			}
		}
	}
}

func TestRest(t *testing.T) {
	t.Parallel()
	one, two := ofFile(1), ofFile(2)
	t.Run("grows, then asks for detection", func(t *testing.T) {
		c := &clock{t: time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)}
		r := &Rest{now: c.now}
		for i, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
			if got, detect := r.failed(one, causeDevice); got != want || detect || !r.Resting() {
				t.Fatalf("failure %d rests it %v (detect %v), want %v", i+1, got, detect, want)
			}
			c.advance(want)
			if r.Resting() {
				t.Fatalf("still resting after %v", want)
			}
		}
		if got, detect := r.failed(one, causeDevice); got != restLongest || !detect || !r.Resting() {
			t.Errorf("after three of the longest: rest %v, detect %v; want it to rest while it is looked at", got, detect)
		}
	})
	t.Run("one rest for plays that fail together", func(t *testing.T) {
		c := &clock{t: time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)}
		r := &Rest{now: c.now}
		r.failed(one, causeDevice)
		c.advance(10 * time.Second)
		if got, _ := r.failed(two, causeDevice); got != 20*time.Second {
			t.Errorf("the second play's failure rests it %v, want the 20s left", got)
		}
	})
	t.Run("an unknown cause is one play's", func(t *testing.T) {
		c := &clock{t: time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)}
		r := &Rest{now: c.now}
		for range 3 {
			if got, _ := r.failed(one, causeUnknown); got != 0 {
				t.Fatalf("one file's plays rested it %v", got)
			}
		}
		c.advance(2 * time.Minute)
		if got, _ := r.failed(two, causeUnknown); got != 0 {
			t.Fatalf("a file failing two minutes later rested it %v", got)
		}
		c.advance(30 * time.Second)
		if got, _ := r.failed(one, causeUnknown); got != restFirst {
			t.Errorf("two files in a minute rest it %v, want %v", got, restFirst)
		}
	})
	t.Run("a run that works forgets", func(t *testing.T) {
		c := &clock{t: time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)}
		r := &Rest{now: c.now}
		before := c.t
		r.failed(one, causeDevice)
		c.advance(time.Minute)
		r.worked(before, time.Hour)
		r.worked(c.t, restCleared-1)
		if got, _ := r.failed(one, causeDevice); got != time.Minute {
			t.Fatalf("the next rest is %v, want 1m: a run from before the rest, or a short one, proves nothing", got)
		}
		c.advance(time.Minute)
		r.worked(c.t, restCleared)
		if got, _ := r.failed(one, causeDevice); got != restFirst {
			t.Errorf("after a run that worked the rest is %v, want %v", got, restFirst)
		}
	})
}

// What is remembered of plays is bounded, in number and in time.
func TestRecoveryForgets(t *testing.T) {
	t.Parallel()
	c := &clock{t: time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)}
	r := &recovery{}
	r.gpu.now = c.now
	for i := range healthMax + 10 {
		r.onProcessor(playKey{fmt.Sprint(i), 1}, "why")
		c.advance(time.Millisecond)
	}
	if n := len(r.plays); n != healthMax {
		t.Errorf("%d plays remembered, want %d", n, healthMax)
	}
	last := playKey{fmt.Sprint(healthMax + 9), 1}
	if _, ok := r.of(playKey{"0", 1}); ok {
		t.Error("the oldest is still remembered")
	}
	if _, ok := r.of(last); !ok {
		t.Error("the newest is not remembered")
	}
	if _, ok := r.of(playKey{last.play, 2}); ok {
		t.Error("another person's play of the same ID is remembered")
	}
	for range 3 {
		c.advance(healthKeep - time.Second)
		r.made(last, 1)
	}
	if h, ok := r.of(last); !ok || h.way != wayProcessor {
		t.Error("a play still converting is forgotten")
	}
	c.advance(healthKeep + time.Second)
	if s := r.failed(last, causeUnknown, false, false, "why"); s != stepAgain {
		t.Errorf("a failure long after gives step %d, want a first try", s)
	}
	c.advance(healthKeep + time.Second)
	if _, ok := r.of(last); ok {
		t.Error("a play unused for longer than healthKeep is remembered")
	}
}

// A play that failed on the processor while the GPU rested has the GPU's
// ways to try once it has it back.
func TestPlayAfterARestHasEveryWay(t *testing.T) {
	t.Parallel()
	r, key := &recovery{}, playKey{"p1", 1}
	if s := r.failed(key, causeUnknown, true, false, "why"); s != stepAgain {
		t.Fatalf("on the processor: step %d", s)
	}
	for i, want := range []step{stepAgain, stepProcessor} {
		if s := r.failed(key, causeDevice, false, false, "why"); s != want {
			t.Errorf("failure %d on the GPU gives step %d, want %d", i+1, s, want)
		}
	}
}

// A machine takes over a play only as it was decided.
func TestCanRun(t *testing.T) {
	t.Parallel()
	caps := Capabilities{Encoder: "libx264", HWAccel: "software", MaxHeight: 1080}
	spec := func(height int, toneMap bool) Spec {
		return Spec{BurnIn: -1, Video: VideoPlan{Codec: "h264", Height: height, ToneMap: toneMap}}
	}
	if !canRun(spec(1080, false), caps) {
		t.Error("1080p is refused")
	}
	if canRun(spec(2160, false), caps) {
		t.Error("4K goes to a machine that converts to 1080p at most")
	}
	if canRun(spec(1080, true), caps) {
		t.Error("HDR goes to a machine that can't map it to SDR")
	}
	if caps.ToneMap = true; !canRun(spec(1080, true), caps) {
		t.Error("HDR is refused by a machine that maps it")
	}
}

func TestCapabilitiesOnProcessor(t *testing.T) {
	t.Parallel()
	device := 0
	c := Capabilities{Encoders: []string{"libx264", "h264_qsv", "hevc_qsv"}, Encoder: "h264_qsv", HEVCEncoder: "hevc_qsv", HWAccel: "qsv", MaxHeight: 2160,
		Speed4K: 90, Device: &device, GPUFilters: true, ToneMap: true, gpuToneMap: true, processor1080: 80}
	got := c.onProcessor("why")
	if got.Encoder != "libx264" || got.HEVCEncoder != "" || got.HWAccel != "software" || got.MaxHeight != 1080 || got.GPUFilters || got.Device != nil || got.gpuFailed != "why" {
		t.Errorf("on the processor: %+v", got)
	}
	if got.ToneMap {
		t.Error("tone mapping is promised, but only the GPU had it")
	}
	if n, _ := measuredConversions(got); n != ConversionsForSoftwareSpeed(80) {
		t.Errorf("%d conversions, want what the processor's own test gives", n)
	}
	if c.Encoders = []string{"h264_qsv"}; c.onProcessor("why").Encoder != "h264_qsv" {
		t.Error("moved to a processor encoder ffmpeg doesn't have")
	}
	for _, why := range []string{failedPartWay("h264_qsv"), failedAtStart("h264_qsv"), gpuRests("h264_qsv")} {
		if k := ReasonKind(why); k != "" {
			t.Errorf("%q counts as a reason to convert (%s)", why, k)
		}
	}
}

// failingGPU is a stand-in ffmpeg with a "Quick Sync" encoder that is
// really libx264, and that fails when told to.
type failingGPU struct {
	t        *testing.T
	bin, dir string
}

// newFailingGPU runs the real ffmpeg with h264_qsv's arguments made
// libx264's, which takes the same. fail holds which runs fail, by the way
// they convert (frames, encode or cpu), how many times, and what they say.
func newFailingGPU(t *testing.T, ffmpeg string) *failingGPU {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	g := &failingGPU{t: t, dir: t.TempDir()}
	g.bin = filepath.Join(g.dir, "ffmpeg")
	script := `#!/bin/sh
ctl='` + g.dir + `'
way=cpu
for a; do case "$a" in h264_qsv) [ $way = cpu ] && way=encode ;; -hwaccel) way=frames ;; esac; done
echo $way >> "$ctl/runs"
if [ -f "$ctl/$way" ]; then
  n=$(cat "$ctl/$way")
  if [ "$n" -gt 0 ]; then
    echo $((n - 1)) > "$ctl/$way"
    cat "$ctl/says" >&2
    exit 1
  fi
fi
if [ $way = encode ] && [ -f "$ctl/hang" ]; then exec sleep 60; fi
cut=0
if [ -f "$ctl/cut" ]; then
  cut=$(cat "$ctl/cut")
  echo $((cut - 1)) > "$ctl/cut"
fi
n=$#
while [ $n -gt 0 ]; do
  a=$1; shift; n=$((n - 1))
  case "$a" in
  h264_qsv) a=libx264 ;;
  -vf) if [ "$cut" -gt 0 ]; then set -- "$@" -vf "$1,scale=w='if(gt(t,20),99999999,320)':h=180:eval=frame"; shift; n=$((n - 1)); continue; fi ;;
  -hwaccel|-hwaccel_device|-hwaccel_output_format|-init_hw_device|-filter_hw_device) shift; n=$((n - 1)); continue ;;
  *hwupload*) a=scale=320:180,format=yuv420p ;;
  -bufsize) if [ $way = encode ] && [ -f "$ctl/other" ]; then set -- "$@" -level 5.1; fi ;;
  esac
  set -- "$@" "$a"
done
exec '` + ffmpeg + `' "$@"
`
	if err := ffexectest.WriteScript(g.bin, script); err != nil {
		t.Fatal(err)
	}
	return g
}

const deviceSays = "[h264_qsv @ 0x1] Error initializing an internal MFX session: device failed (-17)"

// fail has the next n runs that convert that way fail, saying says.
func (g *failingGPU) fail(way string, n int, says string) {
	g.t.Helper()
	for name, body := range map[string]string{way: fmt.Sprint(n), "says": says} {
		if err := os.WriteFile(filepath.Join(g.dir, name), []byte(body), 0o600); err != nil {
			g.t.Fatal(err)
		}
	}
}

// set makes the stand-in's control file name hold body: hang has runs on the
// GPU do nothing, and cut the next so many stop part way through a piece.
func (g *failingGPU) set(name, body string) {
	g.t.Helper()
	if err := os.WriteFile(filepath.Join(g.dir, name), []byte(body), 0o600); err != nil {
		g.t.Fatal(err)
	}
}

// ran is the way each run converted, in order.
func (g *failingGPU) ran() []string {
	b, _ := os.ReadFile(filepath.Join(g.dir, "runs"))
	return strings.Fields(string(b))
}

func (g *failingGPU) caps(frames bool) Capabilities {
	return Capabilities{Encoders: []string{"libx264", "h264_qsv"}, Encoder: "h264_qsv", HWAccel: "qsv", MaxHeight: 1080, GPUFilters: frames, ToneMap: true, zscale: true}
}

// manager is a server with that GPU, whose runs stop soon after what is
// asked for, so that a test's requests start new ones.
func (g *failingGPU) manager(t *testing.T, frames bool) (*Manager, *linetest.Lines, *clock) {
	t.Helper()
	log, lines := linetest.New()
	m := NewManager(g.bin, filepath.Join(t.TempDir(), "transcode"), g.caps(frames), time.Minute, 4, log)
	m.vodAhead, m.vodResume = 12*time.Second, 4*time.Second
	c := &clock{t: time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)}
	m.recovery.gpu.now = c.now
	t.Cleanup(m.StopAll)
	return m, lines, c
}

func gpuSpec(m *Manager, src string) Spec {
	spec := vodTranscodeSpec(src)
	caps := m.CapabilitiesFor(spec.PlayID, spec.UserID)
	spec.Video.Encoder = caps.Encoder
	return Decision{caps: &caps}.BindCapabilities(spec)
}

// startPart starts a play and has its first run stop part way.
func startPart(t *testing.T, m *Manager, spec Spec) *Session {
	t.Helper()
	s, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	pauseOnBoundary(t, s, 3)
	return s
}

func segmentsOf(s *Session) []int {
	order := make([]int, s.vod.Segments())
	for k := range order {
		order[k] = k
	}
	return order
}

// A GPU that fails part way through a play: a single failure is never seen,
// the frames move to the processor under the same session, and only when
// the GPU can't encode at all does the session end for the play to start
// again on the processor.
func TestGPUFailsPartWay(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 60, "0")
	plays := func(t *testing.T, s *Session) {
		t.Helper()
		f, _ := fetchAll(t, s, segmentsOf(s))
		pts, _ := packets(t, ffmpeg, f, "v:0")
		checkContinuous(t, pts, 0, 59.9)
	}
	t.Run("once", func(t *testing.T) {
		t.Parallel()
		g := newFailingGPU(t, ffmpeg)
		m, lines, _ := g.manager(t, false)
		s := startPart(t, m, gpuSpec(m, src))
		g.fail("encode", 1, deviceSays)
		plays(t, s)
		if _, ok := m.Get(s.ID); !ok {
			t.Error("the session ended")
		}
		if c := m.CapabilitiesFor("p1", 1); c.Encoder != "h264_qsv" || m.recovery.gpu.Resting() {
			t.Errorf("one failure left the play on %s, resting %v", c.Encoder, m.recovery.gpu.Resting())
		}
		if of := lines.Of("playback run failed"); len(of) != 1 || of[0].Attr("cause") != "device" || of[0].Attr("encoder") != "h264_qsv" {
			t.Errorf("logged %q", lines.Texts())
		}
	})
	t.Run("part way through a piece", func(t *testing.T) {
		t.Parallel()
		// ffmpeg that gives up finishes the piece it is writing, which is
		// then too short to make its segment with.
		g := newFailingGPU(t, ffmpeg)
		m, lines, _ := g.manager(t, false)
		m.vodAhead = time.Minute
		g.set("cut", "1")
		s, err := m.Start(context.Background(), gpuSpec(m, src))
		if err != nil {
			t.Fatal(err)
		}
		plays(t, s)
		if of := lines.Of("playback run failed"); len(of) != 1 {
			t.Errorf("logged %q", lines.Texts())
		}
	})
	t.Run("by hanging", func(t *testing.T) {
		t.Parallel()
		g := newFailingGPU(t, ffmpeg)
		m, _, _ := g.manager(t, false)
		m.stallAfter = 4 * time.Second
		s := startPart(t, m, gpuSpec(m, src))
		before := len(g.ran())
		g.set("hang", "")
		if _, _, err := s.VODFile(context.Background(), "v00004.m4s"); !errors.Is(err, ErrStopped) {
			t.Fatalf("segment 4: %v, want the session stopped within one request", err)
		}
		if n := len(g.ran()) - before; n != 1 {
			t.Errorf("%d runs hung before the play left the GPU, want 1", n)
		}
		if c := m.CapabilitiesFor("p1", 1); c.Encoder != "libx264" {
			t.Errorf("the play goes on with %s", c.Encoder)
		}
	})
	t.Run("only with its frames on the GPU", func(t *testing.T) {
		t.Parallel()
		g := newFailingGPU(t, ffmpeg)
		m, _, _ := g.manager(t, true)
		s := startPart(t, m, gpuSpec(m, src))
		g.fail("frames", 99, deviceSays)
		plays(t, s)
		if _, ok := m.Get(s.ID); !ok {
			t.Error("the session ended")
		}
		ran := g.ran()
		if n := len(slices.DeleteFunc(slices.Clone(ran), func(w string) bool { return w != "frames" })); n != 3 || slices.Contains(ran, "cpu") {
			t.Errorf("runs %q: want the first and two failures with frames on the GPU, then encoding alone", ran)
		}
		if c := m.CapabilitiesFor("p1", 1); c.GPUFilters || c.Encoder != "h264_qsv" {
			t.Errorf("the play's next session would convert with %+v", c)
		}
		if c := m.CapabilitiesFor("p2", 1); !c.GPUFilters {
			t.Error("another play lost its GPU frames")
		}
	})
	t.Run("the frames off the GPU change the stream", func(t *testing.T) {
		t.Parallel()
		g := newFailingGPU(t, ffmpeg)
		m, _, _ := g.manager(t, true)
		s := startPart(t, m, gpuSpec(m, src))
		g.fail("frames", 99, deviceSays)
		g.fail("other", 0, deviceSays)
		if _, _, err := s.VODFile(context.Background(), "v00004.m4s"); !errors.Is(err, ErrStopped) {
			t.Fatalf("segment 4: %v, want the session stopped", err)
		}
		if _, ok := m.Get(s.ID); ok {
			t.Error("the session goes on with pieces its player can't follow")
		}
		s, err := m.Start(context.Background(), gpuSpec(m, src))
		if err != nil {
			t.Fatal(err)
		}
		plays(t, s)
	})
	t.Run("for good", func(t *testing.T) {
		t.Parallel()
		g := newFailingGPU(t, ffmpeg)
		m, lines, c := g.manager(t, false)
		s := startPart(t, m, gpuSpec(m, src))
		g.fail("encode", 99, deviceSays)
		if _, _, err := s.VODFile(context.Background(), "v00004.m4s"); !errors.Is(err, ErrStopped) {
			t.Fatalf("segment 4: %v, want the session stopped", err)
		}
		if _, ok := m.Get(s.ID); ok {
			t.Fatal("the session goes on")
		}
		if !m.RecoversPlay("p1", 1) || m.RecoversPlay("p1", 2) {
			t.Error("the play isn't known to start again, or somebody else's is")
		}
		if got := m.CapabilitiesFor("p2", 2); got.Encoder != "libx264" || got.gpuFailed != gpuRests("h264_qsv") {
			t.Errorf("a new play while the GPU rests: %s, %q", got.Encoder, got.gpuFailed)
		}
		if of := lines.Of("the GPU rests: new plays convert on the processor meanwhile"); len(of) != 1 {
			t.Errorf("logged %q", lines.Texts())
		}
		c.advance(restFirst)
		if got := m.CapabilitiesFor("p2", 2); got.Encoder != "h264_qsv" {
			t.Errorf("a new play after the rest: %s", got.Encoder)
		}
		s, err := m.Start(context.Background(), gpuSpec(m, src))
		if err != nil {
			t.Fatal(err)
		}
		if want := failedPartWay("h264_qsv"); s.Encoder != "libx264" || s.Fallback != want {
			t.Errorf("the play goes on with %s, saying %q; want %q", s.Encoder, s.Fallback, want)
		}
		plays(t, s)
	})
	t.Run("because of the file", func(t *testing.T) {
		t.Parallel()
		g := newFailingGPU(t, ffmpeg)
		m, _, _ := g.manager(t, false)
		s := startPart(t, m, gpuSpec(m, src))
		before := len(g.ran())
		g.fail("encode", 99, "Error opening input files: Invalid data found when processing input")
		if _, _, err := s.VODFile(context.Background(), "v00004.m4s"); err == nil || errors.Is(err, ErrStopped) {
			t.Fatalf("segment 4: %v, want ffmpeg's failure", err)
		}
		if n := len(g.ran()) - before; n != 1 {
			t.Errorf("%d runs for a file that can't be read, want 1", n)
		}
		if m.RecoversPlay("p1", 1) || m.recovery.gpu.Resting() {
			t.Error("the file's failure counts against the play's way or the GPU")
		}
	})
	t.Run("and the processor too", func(t *testing.T) {
		t.Parallel()
		g := newFailingGPU(t, ffmpeg)
		m, _, _ := g.manager(t, false)
		m.recovery.onProcessor(playKey{"p1", 1}, failedPartWay("h264_qsv"))
		s := startPart(t, m, gpuSpec(m, src))
		before := len(g.ran())
		g.fail("cpu", 99, "Conversion failed!")
		for range 3 {
			if _, _, err := s.VODFile(context.Background(), "v00004.m4s"); err == nil || errors.Is(err, ErrStopped) {
				t.Fatalf("segment 4: %v, want ffmpeg's failure", err)
			}
		}
		if n := len(g.ran()) - before; n != triesPerWay {
			t.Errorf("%d runs for three requests, want %d: asking again starts no more", n, triesPerWay)
		}
		// Its run starts a segment early, for the sound.
		for range 3 {
			for _, name := range []string{"v00003.m4s", "v00004.m4s"} {
				if _, _, err := s.VODFile(context.Background(), name); err == nil || errors.Is(err, ErrStopped) {
					t.Fatalf("%s: %v, want ffmpeg's failure", name, err)
				}
			}
		}
		if n := len(g.ran()) - before; n != 2*triesPerWay {
			t.Errorf("%d runs once the segment before was asked for too, want %d", n, 2*triesPerWay)
		}
		g.fail("cpu", 0, "")
		if _, _, err := s.VODFile(context.Background(), "v00006.m4s"); err != nil {
			t.Errorf("a seek past it: %v", err)
		}
	})
}

// A play whose hardware encoder fails before anything plays is not given to
// it again, and neither is the next one while it rests.
func TestGPUFailsAtStart(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 20, "0")
	g := newFailingGPU(t, ffmpeg)
	m, _, c := g.manager(t, false)
	g.fail("encode", 99, deviceSays)
	s, err := m.Start(context.Background(), gpuSpec(m, src))
	if err != nil {
		t.Fatal(err)
	}
	if want := failedAtStart("h264_qsv"); s.Fallback != want || s.Encoder != "libx264" {
		t.Errorf("%s, saying %q; want %q", s.Encoder, s.Fallback, want)
	}
	if m.CapabilitiesFor("p2", 1).Encoder != "libx264" {
		t.Error("the GPU doesn't rest")
	}
	c.advance(restFirst)
	if a, b := m.CapabilitiesFor("p1", 1).Encoder, m.CapabilitiesFor("p2", 1).Encoder; a != "libx264" || b != "h264_qsv" {
		t.Errorf("after the rest the play gets %s and another %s", a, b)
	}
}

// A GPU that hangs before anything plays has the play start on the
// processor, as one that fails does.
func TestGPUHangsAtStart(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 20, "0")
	for _, name := range []string{"vod", "event"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newFailingGPU(t, ffmpeg)
			m, _, _ := g.manager(t, false)
			m.stallAfter = 4 * time.Second
			g.set("hang", "")
			spec := gpuSpec(m, src)
			if name == "event" {
				spec.VOD = nil
			}
			s, err := m.Start(context.Background(), spec)
			if err != nil {
				t.Fatal(err)
			}
			if want := failedAtStart("h264_qsv"); s.Fallback != want || s.Encoder != "libx264" {
				t.Errorf("%s, saying %q; want %q", s.Encoder, s.Fallback, want)
			}
		})
	}
}

// An event play can't take pieces from another run than its own: it ends,
// and starts again, on the GPU the first time and on the processor after.
func TestEventPlayStartsAgain(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 40, "0")
	g := newFailingGPU(t, ffmpeg)
	m, _, _ := g.manager(t, false)
	m.eventAhead, m.eventResume = 12*time.Second, 4*time.Second
	for i, want := range []string{"h264_qsv", "h264_qsv", "libx264"} {
		g.fail("encode", 0, deviceSays)
		spec := gpuSpec(m, src)
		spec.VOD = nil
		s, err := m.Start(t.Context(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if s.Encoder != want {
			t.Fatalf("start %d converts with %s, want %s", i+1, s.Encoder, want)
		}
		if want == "libx264" {
			break
		}
		eventually(t, "the first run did not pause", func() bool { return !s.event.running() && s.event.preparedMs.Load() >= 11_000 })
		if h, ok := m.recovery.of(playKey{"p1", 1}); i > 0 && (!ok || h.made < 11_000_000) {
			t.Errorf("%d µs noted as made since the first failure", h.made)
		}
		g.fail("encode", 99, deviceSays)
		b, err := s.ReadPlaylist()
		if err != nil {
			t.Fatal(err)
		}
		p := parseEventPlaylist(b)
		for name, end := range p.segments {
			if end == p.endMs {
				s.EventSegmentRequested(name)
			}
		}
		eventually(t, "the session did not end", func() bool { _, ok := m.Get(s.ID); return !ok && s.Finished() })
		if !errors.Is(s.Err(), ErrStopped) || !m.RecoversPlay("p1", 1) {
			t.Fatalf("it ended with %v, and starts again: %v", s.Err(), m.RecoversPlay("p1", 1))
		}
	}
}

// A machine other than this server that fails a play twice loses it, and
// isn't offered it again.
func TestPlayLeavesAMachineThatFailsIt(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 60, "0")
	g := newFailingGPU(t, ffmpeg)
	m := testManager(t, ffmpeg, "software")
	m.vodAhead, m.vodResume = 12*time.Second, 4*time.Second
	machine := newRemoteMachine(t, "mini PC", g.bin, g.caps(false))
	var avoided []Machine
	m.SetPlacer(placerFunc(func(_ context.Context, p Play) (*Placement, error) {
		if avoided = p.Avoid; slices.Contains(p.Avoid, Machine(machine)) {
			return nil, nil
		}
		return NewPlacement(machine, machine.caps, func() {}), nil
	}))
	spec := vodTranscodeSpec(src)
	spec.Video.Encoder = "h264_qsv"
	s := startPlaced(t, m, spec)
	pauseOnBoundary(t, s, 3)
	before := machine.runs.Load()
	g.fail("encode", 99, deviceSays)
	if _, _, err := s.VODFile(context.Background(), "v00004.m4s"); err != nil && !errors.Is(err, ErrStopped) {
		t.Fatalf("segment 4: %v, want it made here, or the session stopped", err)
	}
	if n := machine.runs.Load() - before; n != triesPerWay {
		t.Errorf("%d runs there after the first failure, want %d", n, triesPerWay)
	}
	if len(avoided) != 1 {
		t.Errorf("the play avoids %v", avoided)
	}
	if p, err := m.PlaceConversion(context.Background(), "p1", 1, nil); p != nil || err != nil {
		t.Errorf("placed again: %v, %v", p, err)
	}
	if m.recovery.gpu.Resting() {
		t.Error("another machine's failure rests this server's GPU")
	}
}

// A play that another machine can't start is started here instead, and that
// machine isn't given it again.
func TestPlayStartsHereWhenAMachineCannot(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 60, "0")
	g := newFailingGPU(t, ffmpeg)
	g.fail("encode", 99, deviceSays)
	m := testManager(t, ffmpeg, "software")
	machine := newRemoteMachine(t, "mini PC", g.bin, g.caps(false))
	freed := placeOn(m, machine)
	spec := vodTranscodeSpec(src)
	spec.Video.Encoder = "h264_qsv"
	s := startPlaced(t, m, spec)
	if s.Encoder != "libx264" || s.Machine() != "" || s.Fallback != failedAtStart("h264_qsv") {
		t.Errorf("it converts with %s on %q, saying %q", s.Encoder, s.Machine(), s.Fallback)
	}
	f, _ := fetchAll(t, s, segmentsOf(s))
	pts, _ := packets(t, ffmpeg, f, "v:0")
	checkContinuous(t, pts, 0, 59.9)
	if h, _ := m.recovery.of(playKey{"p1", 1}); !slices.Contains(h.avoid, Machine(machine)) {
		t.Error("the machine may be given the play again")
	}
	eventually(t, "its place was not given back", func() bool { return freed.Load() == 1 })
	// A file it can't read is no better here.
	g.fail("encode", 99, deviceSays)
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	p, err := m.PlaceConversion(context.Background(), "p3", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Release()
	caps := p.Capabilities()
	spec.PlayID = "p3"
	if _, err := m.Start(context.Background(), Decision{caps: &caps}.BindCapabilities(spec)); err == nil {
		t.Error("a file that has gone started")
	}
}

// A Placer that gave the machine back would have the play tried there for
// ever.
func TestPlayIsNotStartedAgainWhereItFailed(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 20, "0")
	g := newFailingGPU(t, ffmpeg)
	g.fail("encode", 99, deviceSays)
	m := testManager(t, ffmpeg, "software")
	machine := newRemoteMachine(t, "mini PC", g.bin, g.caps(false))
	m.SetPlacer(placerFunc(func(context.Context, Play) (*Placement, error) {
		return NewPlacement(machine, machine.caps, func() {}), nil
	}))
	p, err := m.PlaceConversion(context.Background(), "p1", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Release()
	caps := p.Capabilities()
	spec := vodTranscodeSpec(src)
	spec.Video.Encoder = "h264_qsv"
	if _, err := m.Start(context.Background(), Decision{caps: &caps}.BindCapabilities(spec)); err == nil {
		t.Error("it started")
	}
	if n := machine.runs.Load(); n != 1 {
		t.Errorf("%d runs there, want 1", n)
	}
}

// Plays the GPU failed get as many places on the processor as its own speed
// gives, not as many as the GPU's did.
func TestProcessorKeepsItsOwnLimit(t *testing.T) {
	t.Parallel()
	bin := fakeVODFFmpeg(t, "")
	caps := Capabilities{Encoders: []string{"libx264", "h264_qsv"}, Encoder: "h264_qsv", HWAccel: "qsv", MaxHeight: 2160, Speed4K: 120, processor1080: 45}
	m := NewManager(bin, t.TempDir(), caps, time.Minute, 0, testLog)
	t.Cleanup(m.StopAll)
	if m.Limit() < 10 || m.cpuLimit.Load() != 1 {
		t.Fatalf("limits %d and %d on the processor", m.Limit(), m.cpuLimit.Load())
	}
	var landed *Session
	reserve := func(c Capabilities) error {
		spec := vodTranscodeSpec("/m/movie.mkv")
		spec.caps, spec.Video.Encoder, spec.PlayID = &c, c.Encoder, NewPlayID()
		m.mu.Lock()
		defer m.mu.Unlock()
		s, _, err := m.newSessionLocked(spec, c.Encoder)
		if err == nil {
			s.starting.Store(true)
			m.sessions[s.ID] = s
			t.Cleanup(func() { close(s.done) })
			if s.landed {
				landed = s
			}
		}
		return err
	}
	live, err := m.ReserveLive(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer live.Release()
	if err := reserve(caps); err != nil {
		t.Fatal(err)
	}
	soft := caps.onProcessor("why")
	if err := reserve(soft); err != nil {
		t.Fatalf("the first on the processor: %v", err)
	}
	if err := reserve(soft); !errors.Is(err, ErrTooManySessions) {
		t.Errorf("the second on the processor: %v, want too many", err)
	}
	if err := reserve(caps); err != nil {
		t.Errorf("another on the GPU: %v", err)
	}
	if err := live.OnProcessor(true); !errors.Is(err, ErrTooManySessions) {
		t.Errorf("a channel the GPU can't take: %v, want too many", err)
	}
	// Paused ahead of its player, the play keeps its place while watched.
	landed.event = &eventState{}
	landed.starting.Store(false)
	if err := reserve(soft); !errors.Is(err, ErrTooManySessions) {
		t.Errorf("beside one paused ahead: %v, want too many", err)
	}
	landed.last.Store(time.Now().Add(-2 * m.idle).UnixNano())
	if err := live.OnProcessor(true); err != nil {
		t.Errorf("a channel once nobody watches the play: %v", err)
	}
	if err := reserve(soft); !errors.Is(err, ErrTooManySessions) {
		t.Errorf("a play beside that channel: %v, want too many", err)
	}
}

// A run that hangs is given up on once a request has waited for it.
func TestStalledRun(t *testing.T) {
	t.Parallel()
	s := &Session{PlayID: "p1"}
	s.served.Store(true)
	r := &vodRun{done: make(chan struct{})}
	v := &vodState{m: &Manager{stallAfter: stallAfter}, s: s, run: r, spec: Spec{Mode: ModeTranscode, Video: VideoPlan{Codec: "h264"}}}
	now := time.Now()
	at := func(after time.Duration, want bool, what string) {
		t.Helper()
		if got := v.stalledLocked(r, now.Add(after)); got != want {
			t.Errorf("%s: stalled %v, want %v", what, got, want)
		}
	}
	v.waits = []*chainWait{{}}
	at(0, false, "as it starts")
	at(stallAfter-time.Second, false, "a slow first seek")
	at(stallAfter, true, "nothing made, with time left for another run")
	s.outMs.Store(4000)
	at(stallAfter+time.Second, false, "moving again")
	at(2*stallAfter, false, "just short")
	at(2*stallAfter+time.Second, true, "stuck")
	v.waits = nil
	at(time.Hour, false, "nobody waits")
	v.waits = []*chainWait{{}}
	s.cpu.Store(true)
	at(time.Hour, false, "on the processor")
}
