package playback

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/ffexec/ffexectest"
)

func TestCapabilitiesWaitCanBeCanceledByViewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewManager("unused", t.TempDir(), Capabilities{Encoder: "libx264"}, time.Minute, 1, testLog)
		m.capsReady = make(chan struct{}) // Detection is still running.
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan Capabilities, 1)
		go func() { done <- m.CapabilitiesContext(ctx) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case c := <-done:
			if c.Encoder != "libx264" || m.ctx.Err() != nil {
				t.Fatal("viewer cancellation affected shared encoder detection")
			}
		default:
			t.Fatal("viewer cancellation did not stop waiting for detection")
		}
		close(m.capsReady)
	})
}

// slowDetectFFmpeg is a stand-in ffmpeg whose encoder list takes delay
// seconds and lists libx264 and h264_nvenc, which does not work; runs counts
// the lists.
func slowDetectFFmpeg(t *testing.T, delay string) (bin, runs string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	bin, runs = filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "runs")
	script := `#!/bin/sh
case "$*" in
*-version*) echo "ffmpeg version test" ;;
*-encoders*) echo run >> "` + runs + `"; sleep ` + delay + `; printf ' V..... libx264              x264\n V....D h264_nvenc           NVENC\n' ;;
*h264_nvenc*) exit 1 ;;
esac
exit 0
`
	if err := ffexectest.WriteScript(bin, script); err != nil {
		t.Fatal(err)
	}
	return bin, runs
}

// Detection runs in the background: Capabilities waits for it, the result
// is kept, and the next start uses what was kept at once while it detects
// again.
func TestDetectInBackground(t *testing.T) {
	t.Parallel()
	bin, runs := slowDetectFFmpeg(t, "0.5")
	cache := filepath.Join(t.TempDir(), "transcoder.json")
	log := slog.New(slog.DiscardHandler)

	m := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 1, log)
	// Its detection keeps the result in the cache's folder; wait for
	// that before the folder goes.
	t.Cleanup(m.detectWG.Wait)
	start := time.Now()
	m.DetectInBackground("auto", cache)
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("DetectInBackground blocked for %v", d)
	}
	if c := m.currentCaps(); c.Encoder != "libx264" || c.MaxHeight != 1080 {
		t.Errorf("before detection: %+v", c)
	}
	c := m.Capabilities()
	if d := time.Since(start); d < 400*time.Millisecond {
		t.Errorf("Capabilities answered after %v, before detection finished", d)
	}
	if !slices.Equal(c.Encoders, []string{"libx264"}) || c.Detected.IsZero() {
		t.Fatalf("detected %+v", c)
	}
	eventually(t, "the detection was not kept", func() bool { _, err := os.Stat(cache); return err == nil })

	// The next start answers from what was kept, and detects again.
	m2 := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 1, log)
	t.Cleanup(m2.detectWG.Wait)
	start = time.Now()
	m2.DetectInBackground("auto", cache)
	c2 := m2.Capabilities()
	if d := time.Since(start); d > 400*time.Millisecond || !c2.Detected.Equal(c.Detected) {
		t.Errorf("kept detection: %v, detected %v (first %v)", d, c2.Detected, c.Detected)
	}
	eventually(t, "it did not detect again", func() bool { return countRuns(t, runs) == 2 })

	// Another preference is not what was kept.
	m3 := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 1, log)
	t.Cleanup(m3.detectWG.Wait)
	start = time.Now()
	m3.DetectInBackground("software", cache)
	m3.Capabilities()
	if d := time.Since(start); d < 400*time.Millisecond {
		t.Errorf("used a detection kept for another preference (%v)", d)
	}
	// A newer detection's result is not overwritten by an older one.
	m4 := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 1, log)
	older, newer := m4.newDetection(), m4.newDetection()
	m4.setCaps(newer, Capabilities{Encoder: "h264_videotoolbox"})
	if m4.setCaps(older, Capabilities{Encoder: "libx264"}) || m4.Capabilities().Encoder != "h264_videotoolbox" {
		t.Errorf("an older detection replaced a newer one: %+v", m4.Capabilities())
	}
}

// Shutting down lets requests waiting on detection go.
func TestCapabilitiesDuringShutdown(t *testing.T) {
	t.Parallel()
	bin, _ := slowDetectFFmpeg(t, "30")
	m := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 1, slog.New(slog.DiscardHandler))
	m.DetectInBackground("auto", "")
	ctx, cancel := context.WithCancel(context.Background())
	go m.Run(ctx)
	cancel()
	done := make(chan Capabilities)
	go func() { done <- m.Capabilities() }()
	select {
	case c := <-done:
		if c.Encoder != "libx264" {
			t.Errorf("caps = %+v", c)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Capabilities did not return")
	}
}

// A kept detection keeps what only the session reads: zscale, the GPU's
// tone mapping and dovi_rpu, and the processor's speed, which only the
// conversion limit reads.
func TestKeptDetectionKeepsUnexportedCaps(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "transcoder.json")
	key := capsKey{Path: "/usr/bin/ffmpeg", Size: 1, Version: "ffmpeg version 8.1.3-Jellyfin", Pref: "auto"}
	c := Capabilities{Encoder: "libx264", HWAccel: "software", ToneMap: true, DoviToneMap: true, zscale: true, gpuToneMap: true, doviStrip: true, speed1080: 55.5}
	storeCaps(file, key, c)
	got, ok := loadCaps(file, key)
	if !ok || !got.DoviToneMap || !got.zscale || !got.gpuToneMap || !got.doviStrip || got.speed1080 != 55.5 {
		t.Errorf("kept %+v, %v", got, ok)
	}
}

func TestDetectionCacheSeparatesAdaptersAndProbeRevisions(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	one, two := 1, 2
	a := capsKeyForDevice(t.Context(), ffmpeg, "nvenc", &one)
	b := capsKeyForDevice(t.Context(), ffmpeg, "nvenc", &two)
	if a == b || a.Revision != hardwareProbeRevision {
		t.Fatal("cache did not distinguish adapters/revision")
	}
	c := Capabilities{Encoder: "h264_nvenc", HWAccel: "nvenc", Device: &one, MaxHeight: 2160, Diagnostics: []HardwareDiagnostic{{Encoder: "h264_nvenc", Stage: "4k-pipeline", OK: true, FPS: 96}}}
	file := filepath.Join(t.TempDir(), "caps.json")
	storeCaps(file, a, c)
	if got, ok := loadCaps(file, a); !ok || got.Device == nil || *got.Device != 1 || len(got.Diagnostics) != 1 {
		t.Fatalf("cache lost device/diagnostics: %+v %v", got, ok)
	}
	if _, ok := loadCaps(file, b); ok {
		t.Fatal("cache from another adapter was reused")
	}
	// Earlier revisions timed the encoder alone, then ffmpeg's start-up with the frames.
	for rev := range hardwareProbeRevision {
		old := a
		old.Revision = rev
		storeCaps(file, old, c)
		if _, ok := loadCaps(file, a); ok {
			t.Fatalf("revision %d 4K result was reused", rev)
		}
	}
}

// softwareFFmpeg is a stand-in ffmpeg with libx264 and no hardware encoder,
// whose processor test converts 228 frames in two seconds; runs counts the
// tests.
func softwareFFmpeg(t *testing.T) (bin, runs string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	bin, runs = filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "runs")
	script := `#!/bin/sh
case "$*" in
*-version*) echo "ffmpeg version test" ;;
*-encoders*) printf ' V..... libx264              x264\n' ;;
*-progress*) echo run >> "` + runs + `"; printf 'frame=12\nprogress=continue\n'; sleep 2; printf 'frame=240\nprogress=end\n' ;;
*matroska*) for a in "$@"; do last="$a"; done; echo input > "$last" ;;
esac
exit 0
`
	if err := ffexectest.WriteScript(bin, script); err != nil {
		t.Fatal(err)
	}
	return bin, runs
}

// playing sets whether a Live TV stream holds one of m's slots, as one
// does while it plays.
func playing(m *Manager, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if on {
		m.liveReservations++
	} else {
		m.liveReservations--
	}
}

// Without a hardware encoder, the processor's own test sets the conversion
// limit once nothing plays; plays never wait for it. The speed is kept with
// the detection, so the next start has its limit at once.
func TestProcessorTestSetsTheLimitWhenIdle(t *testing.T) {
	t.Parallel()
	bin, runs := softwareFFmpeg(t)
	cache := filepath.Join(t.TempDir(), "transcoder.json")
	log := slog.New(slog.DiscardHandler)

	m := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 0, log)
	t.Cleanup(func() { m.cancel(); m.detectWG.Wait() })
	playing(m, true)
	m.DetectInBackground("auto", cache)
	if c := m.Capabilities(); c.HWAccel != "software" || c.Encoder != "libx264" {
		t.Fatalf("detected %+v", c)
	}
	time.Sleep(1500 * time.Millisecond)
	if n := countRuns(t, runs); n != 0 || m.Limit() != defaultConversions {
		t.Fatalf("%d tests ran during a play; limit %d", n, m.Limit())
	}
	playing(m, false)
	// The test takes its turn at hardwareProbeSlot behind the hardware
	// probes of every other test's detection, which take a while when the
	// package's tests run together.
	const turn = 3 * time.Minute
	eventuallyWithin(t, turn, "the processor's test did not set the limit", func() bool { return m.Limit() != defaultConversions })
	m.detectWG.Wait()
	c := m.currentCaps()
	// 228 frames in a little over two seconds.
	if c.speed1080 <= 0 || c.speed1080 > 114 || m.Limit() != ConversionsForSoftwareSpeed(c.speed1080) || countRuns(t, runs) != 1 {
		t.Fatalf("speed %v, limit %d, %d tests", c.speed1080, m.Limit(), countRuns(t, runs))
	}
	if last := c.Diagnostics[len(c.Diagnostics)-1]; last.Stage != "1080p-pipeline" || !last.OK || last.FPS != c.speed1080 {
		t.Fatalf("diagnostic=%+v", last)
	}

	// The next start takes the limit from the kept speed, and keeps the
	// speed through its own detection until its test has run.
	m2 := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 0, log)
	t.Cleanup(func() { m2.cancel(); m2.detectWG.Wait() })
	playing(m2, true)
	m2.DetectInBackground("auto", cache)
	m2.Capabilities()
	if m2.Limit() != m.Limit() {
		t.Fatalf("kept speed gave limit %d, want %d", m2.Limit(), m.Limit())
	}
	key := capsKeyForDevice(t.Context(), bin, "auto", nil)
	eventuallyWithin(t, turn, "the next detection lost the kept speed", func() bool {
		kept, ok := loadCaps(cache, key)
		return ok && !kept.Detected.Equal(c.Detected) && kept.speed1080 == c.speed1080
	})

	// A limit the admin set is not tested for.
	m3 := NewManager(bin, t.TempDir(), Capabilities{}, time.Minute, 3, log)
	m3.DetectInBackground("auto", "")
	m3.Capabilities()
	m3.detectWG.Wait()
	if m3.Limit() != 3 || countRuns(t, runs) != 1 {
		t.Fatalf("limit %d after %d tests", m3.Limit(), countRuns(t, runs))
	}
}
