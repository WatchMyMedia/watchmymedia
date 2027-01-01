package playback

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/ffexec/ffexectest"
)

// subtitledClip is a two-minute video, a keyframe every 2 s, with an SRT
// track (stream 2): a cue between the keyframe at 14 s and 15 s, where a cut
// of 30–45 s seeks to, so that it is read and comes before the seek point;
// a cue that begins in the lead before 30 s and runs past it, one inside
// 30–45 s, one that runs across 45 s, and, after a long quiet stretch, one
// near the end.
func subtitledClip(t *testing.T, ffmpeg string) string {
	t.Helper()
	dir := t.TempDir()
	srt := filepath.Join(dir, "subs.srt")
	cues := "1\n00:00:01,000 --> 00:00:03,000\nFirst\n\n" +
		"2\n00:00:14,500 --> 00:00:16,000\nJust before the seek\n\n" +
		"3\n00:00:27,000 --> 00:00:32,500\nAlready showing\n\n" +
		"4\n00:00:36,250 --> 00:00:38,000\nInside\n\n" +
		"5\n00:00:44,000 --> 00:00:47,000\nAcross the end\n\n" +
		"6\n00:01:55,000 --> 00:01:57,000\nAfter a quiet stretch\n"
	if err := os.WriteFile(srt, []byte(cues), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "clip.mkv")
	cmd := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=120",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=120",
		"-i", srt, "-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "mpeg4", "-q:v", "5", "-g", "48", "-c:a", "aac", "-c:s", "srt", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	return out
}

func cueTimes(data []byte) []string {
	var out []string
	for _, c := range parseVTT(data) {
		out = append(out, formatVTTTime(c.start)+" "+formatVTTTime(c.end)+" "+c.text)
	}
	return out
}

// A window cut from the file has exactly the whole track's cues for that
// stretch, in file time, without waiting for the whole track.
func TestEmbeddedWindowMatchesTheWholeTrack(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	clip := subtitledClip(t, ffmpeg)
	// MP4 seeks each track apart, Matroska by the video's keyframes.
	mp4 := filepath.Join(filepath.Dir(clip), "clip.mp4")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y", "-i", clip, "-map", "0", "-c", "copy", "-c:s", "mov_text", mp4).CombinedOutput(); err != nil {
		t.Fatalf("mp4: %v\n%s", err, b)
	}
	subs := NewSubtitles(ffmpeg, filepath.Join(t.TempDir(), "subs"))
	t.Cleanup(subs.Close) // stops the whole-track reads the cuts set going
	for i, video := range []string{clip, mp4} {
		whole, err := exec.Command(ffmpeg, "-v", "error", "-i", video, "-map", "0:2", "-f", "webvtt", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, c := range parseVTT(whole) {
			if c.end > 30_000_000 && c.start < 45_000_000 {
				want = append(want, formatVTTTime(c.start)+" "+formatVTTTime(c.end)+" "+c.text)
			}
		}
		if len(want) != 3 {
			t.Fatalf("%s: the whole track has %v in 30–45 s", filepath.Base(video), want)
		}
		began := time.Now()
		data, isWhole, err := subs.EmbeddedWindow(context.Background(), int64(i+1), video, 2, 30_000_000, 45_000_000)
		if err != nil || isWhole {
			t.Fatalf("%s: window: whole %v, %v", filepath.Base(video), isWhole, err)
		}
		if got := cueTimes(data); !slices.Equal(got, want) {
			t.Errorf("%s: window cues = %q, want %q", filepath.Base(video), got, want)
		}
		t.Logf("%s cut in %v", filepath.Base(video), time.Since(began))
	}

	// Once the track is cached, that comes back instead.
	cached := []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nCached\n")
	if err := os.MkdirAll(subs.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subs.dir, embeddedKey(1, 2, "webvtt")), cached, 0o600); err != nil {
		t.Fatal(err)
	}
	data, isWhole, err := subs.EmbeddedWindow(context.Background(), 1, clip, 2, 30_000_000, 45_000_000)
	if err != nil || !isWhole || string(data) != string(cached) {
		t.Errorf("cached track: whole %v, %v:\n%s", isWhole, err, data)
	}
}

// A cut stops once the read has passed the window, rather than reading on
// to the next cue, which after a quiet stretch can be most of the file away.
func TestEmbeddedWindowStopsAfterTheWindow(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "ffmpeg")
	// Writes a cue inside the window and one past it, reports packets from
	// the seek (5 s) to 45 s, file time, then "reads" a long quiet stretch.
	script := `#!/bin/sh
while [ $# -gt 0 ]; do
  if [ "$1" = "-f" ] && [ "$2" = "srt" ]; then printf '1\n00:00:21,000 --> 00:00:23,000\nInside\n\n2\n00:00:44,000 --> 00:00:45,000\nPast\n\n' > "$3"; fi
  shift
done
echo '#tb 0: 1/1000'
t=5000
while [ $t -le 45000 ]; do echo "0, $t, $t, 1000, 100, 0x00000000"; t=$((t + 1000)); done
sleep 30
`
	if err := ffexectest.WriteScript(bin, script); err != nil {
		t.Fatal(err)
	}
	subs := NewSubtitles(bin, filepath.Join(dir, "subs"))
	subs.PrepareDelay = time.Hour
	t.Cleanup(subs.Close)
	began := time.Now()
	// The window is 20–30 s, so the cut seeks to 5 s and stops past 35 s.
	data, err := subs.cut(context.Background(), filepath.Join(dir, "v.mkv"), 2, 20_000_000, 30_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("the cut took %v: it waited for ffmpeg to end", took)
	}
	if got := cueTimes(data); !slices.Equal(got, []string{"00:00:21.000 00:00:23.000 Inside"}) {
		t.Errorf("cues = %q", got)
	}
}

// A whole-file read is stopped when it stops reading, not for taking long:
// one that keeps reading goes on however long it takes. On a fake clock, as
// the low-priority process a real test would run can itself go quiet on a
// busy machine.
func TestStallWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var stalled atomic.Bool
		w := watchStall(ctx, time.Minute, func() { stalled.Store(true) })
		for range 12 { // ten minutes in all, a packet every 50 s
			time.Sleep(50 * time.Second)
			w.seen()
		}
		synctest.Wait()
		if stalled.Load() {
			t.Fatal("a read that kept going was stopped")
		}
		time.Sleep(75 * time.Second)
		synctest.Wait()
		if !stalled.Load() {
			t.Fatal("a read that went quiet was not stopped")
		}
	})
}

// A read that goes quiet is stopped and fails, rather than holding its slot
// until the ceiling.
func TestStalledExtractionStops(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "ffmpeg")
	script := `#!/bin/sh
echo '#tb 0: 1/1000'
echo "0, 0, 0, 1, 1, 0x0"
sleep 30
`
	if err := ffexectest.WriteScript(bin, script); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "v.mkv")
	if err := os.WriteFile(video, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	subs := NewSubtitles(bin, filepath.Join(dir, "subs"))
	subs.ReadsAtNormalPriority()
	subs.stall = 600 * time.Millisecond
	t.Cleanup(subs.Close)
	began := time.Now()
	_, err := subs.Embedded(context.Background(), 1, video, 2, "webvtt")
	if err == nil || !strings.Contains(err.Error(), "read nothing") {
		t.Errorf("a stalled read: %v", err)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("stopped after %v", took)
	}
}

// framecrc's lines give each packet's time in its stream's time base, and
// its size.
func TestFrameTimes(t *testing.T) {
	var got, sizes []int64
	f := &frameTimes{packet: func(us, size int64) { got, sizes = append(got, us), append(sizes, size) }}
	for _, chunk := range []string{"#software: Lavf\n#tb 0: 1/1000\n#tb 1: 1/48000\n0,   0,   0,  42, 2357, 0x6b0e9f0b\n1,  1024,  1", "024, 1024, 6, 0x00000000\n0, 2000, 2040, 42, 99, 0x1\n2, 9, 9, 1, 1, 0x0\n"} {
		if _, err := f.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if want := []int64{0, 21_333, 2_040_000}; !slices.Equal(got, want) {
		t.Errorf("times = %v, want %v", got, want)
	}
	if want := []int64{2357, 6, 99}; !slices.Equal(sizes, want) {
		t.Errorf("sizes = %v, want %v", sizes, want)
	}
}

// Until the whole track is ready, a VOD subtitle segment is cut from the
// file, one cut serving the segments a minute ahead, and never waits for the
// whole track; once the track is ready it is used. A track that is not cut
// (a sidecar), or a cut that fails, falls back to the whole track.
func TestVODSubtitleSegmentsDontWaitForTheTrack(t *testing.T) {
	t.Parallel()
	const vtt = "WEBVTT\n\n00:00:05.000 --> 00:00:07.000\nEarly\n\n00:01:20.000 --> 00:01:22.000\nLater\n"
	var cuts, wholes atomic.Int32
	var ready, failing atomic.Bool
	bounds := []int64{}
	for us := int64(0); us <= 120_000_000; us += 6_000_000 {
		bounds = append(bounds, us)
	}
	v := &vodState{m: &Manager{log: testLog}, s: &Session{ID: "test"}, bounds: bounds, cues: map[string][]vttCue{}, windows: map[string]subtitleWindow{},
		opts: VODOptions{
			Subtitles: []VODSubtitle{{ID: "s2"}, {ID: "x0"}},
			Subtitle: func(ctx context.Context, id string) ([]byte, error) {
				wholes.Add(1)
				if id == "s2" && !ready.Load() {
					<-ctx.Done() // the whole-file read: longer than anyone waits
					return nil, ctx.Err()
				}
				return []byte(vtt), nil
			},
			SubtitleWindow: func(_ context.Context, id string, from, to int64) ([]byte, bool, error) {
				if id != "s2" {
					return nil, false, ErrNoSubtitleWindow
				}
				if ready.Load() {
					return []byte(vtt), true, nil
				}
				cuts.Add(1)
				if failing.Load() {
					return nil, false, errors.New("ffmpeg exited")
				}
				var b strings.Builder
				b.WriteString("WEBVTT\n\n")
				for _, c := range parseVTT([]byte(vtt)) {
					if c.end > from && c.start < to {
						fmt.Fprintf(&b, "%s --> %s\n%s\n\n", formatVTTTime(c.start), formatVTTTime(c.end), c.text)
					}
				}
				return []byte(b.String()), false, nil
			},
		}}
	segment := func(id string, k int) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		b, err := v.SubtitleSegment(ctx, id, k)
		if err != nil {
			t.Fatalf("%s segment %d: %v", id, k, err)
		}
		return string(b)
	}
	for k := range 10 { // 0–60 s: one cut
		got := segment("s2", k)
		if strings.Contains(got, "Early") != (k <= 1) || strings.Contains(got, "Later") {
			t.Errorf("segment %d:\n%s", k, got)
		}
	}
	if cuts.Load() != 1 || wholes.Load() != 0 {
		t.Errorf("after the first minute: %d cuts, %d whole-track reads", cuts.Load(), wholes.Load())
	}
	if got := segment("s2", 13); !strings.Contains(got, "Later") || cuts.Load() != 2 {
		t.Errorf("segment 13 (%d cuts):\n%s", cuts.Load(), got)
	}
	// The whole track is ready: it replaces the cuts.
	ready.Store(true)
	if got := segment("s2", 0); !strings.Contains(got, "Early") || cuts.Load() != 2 {
		t.Errorf("segment 0 once the track is ready (%d cuts):\n%s", cuts.Load(), got)
	}
	if _, ok := v.windows["s2"]; ok || len(v.cues["s2"]) != 2 {
		t.Errorf("windows %v, cues %v", v.windows, v.cues["s2"])
	}
	// A sidecar is read whole, as before.
	if got := segment("x0", 0); !strings.Contains(got, "Early") {
		t.Errorf("sidecar segment:\n%s", got)
	}
	// A cut that fails waits for the whole track instead.
	v.cues, v.windows = map[string][]vttCue{}, map[string]subtitleWindow{}
	ready.Store(false)
	failing.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	before := wholes.Load()
	if _, err := v.SubtitleSegment(ctx, "s2", 0); !errors.Is(err, context.DeadlineExceeded) || wholes.Load() != before+1 {
		t.Errorf("after a failed cut: %v, whole-track reads %d → %d", err, before, wholes.Load())
	}
}
