package playback

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMatroskaKeyframes(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	src := keyedSample(t, ffmpeg, 20, "0,1.7,3.1,6.9,7.4,12,15.5")
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cues, err := matroskaKeyframes(f)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{0, 1708, 3125, 6917, 7417, 12000, 15500} // frame times at 24 fps, in ms
	if len(cues) != len(want) {
		t.Fatalf("cues = %v", cues)
	}
	for i, ns := range cues {
		if ns/1_000_000 != want[i] {
			t.Errorf("cue %d = %dns, want %dms", i, ns, want[i])
		}
	}
	// Through the cache type, with the start time applied, and from disk next time.
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	k := NewKeyframes(ffprobe, dir, log)
	// A scan answers from memory before it writes its result into dir, so
	// wait for it before the folder goes: on Windows the write landed during
	// cleanup ("TempDir RemoveAll cleanup: ... The directory is not empty").
	t.Cleanup(k.Close)
	st, _ := os.Stat(src)
	got, err := k.Get(context.Background(), src, st.Size(), st.ModTime().String())
	if err != nil || len(got) != len(want) || got[3] != 6917000 {
		t.Fatalf("keyframes = %v %v", got, err)
	}
	k2 := NewKeyframes("/nonexistent/ffprobe", dir, log)
	if again, err := k2.Get(context.Background(), src, st.Size(), st.ModTime().String()); err != nil || len(again) != len(want) {
		t.Errorf("cached keyframes = %v %v", again, err)
	}
	// With the start time from the stored probe, the Cues are read without ffprobe.
	if fresh, err := NewKeyframes("/nonexistent/ffprobe", "", log).GetFrom(context.Background(), src, st.Size(), "other", 0); err != nil || len(fresh) != len(want) || fresh[3] != 6917000 {
		t.Errorf("keyframes from the stored start = %v %v", fresh, err)
	}
	// Not Matroska: a background packet scan, then the answer.
	mp4 := filepath.Join(t.TempDir(), "keyed.mp4")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y", "-i", src, "-c", "copy", mp4).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	st, _ = os.Stat(mp4)
	if _, err := k.Get(context.Background(), mp4, st.Size(), st.ModTime().String()); !errors.Is(err, ErrKeyframesPending) {
		t.Fatalf("mp4 first ask -> %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		got, err := k.Get(context.Background(), mp4, st.Size(), st.ModTime().String())
		if err == nil {
			if len(got) != len(want) || got[5] != 12000000 {
				t.Errorf("scanned keyframes = %v", got)
			}
			break
		}
		if !errors.Is(err, ErrKeyframesPending) || time.Now().After(deadline) {
			t.Fatalf("scan -> %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestCheckKeyframes(t *testing.T) {
	t.Parallel()
	if v, err := checkKeyframes([]int64{4e6, 0, 2e6, 2e6}, time.Minute); err != nil || len(v) != 3 || v[0] != 0 || v[2] != 4e6 {
		t.Errorf("sorted = %v %v", v, err)
	}
	if _, err := checkKeyframes([]int64{0, 30e6}, maxCueGap); err == nil {
		t.Error("a 30 s gap passed")
	}
	if _, err := checkKeyframes([]int64{0}, maxCueGap); err == nil {
		t.Error("a single keyframe passed")
	}
}

// The keyframe nearest a time is the one meant, not the first within the
// tolerance: two can be a frame apart, as at a scene cut just before one.
// That held a run started at the later of two such keyframes (24 fps,
// 50 ms) a frame early, and a segment starting at one at 60 fps (25 ms).
func TestNearestKeyframe(t *testing.T) {
	t.Parallel()
	const ms = int64(time.Millisecond / time.Microsecond)
	keys := []int64{0, 5_958_333, 6_000_000, 6_041_667, 11_983_333, 12_000_000}
	for _, c := range []struct {
		name    string
		us, tol int64
		want    int // -1 for none within tol
	}{
		{"the first", 0, 50 * ms, 0},
		{"a run's start, rounded to the millisecond", 5_958_000, 50 * ms, 1},
		{"on a keyframe a frame after another", 6_000_000, 50 * ms, 2},
		{"just past it", 6_001_000, 50 * ms, 2},
		{"half way, the earlier", 6_020_833, 50 * ms, 2},
		{"a segment at 60 fps", 12_000_000, 25 * ms, 5},
		{"before the last", 11_984_000, 25 * ms, 4},
		{"none near", 9_000_000, 50 * ms, -1},
		{"past the last", 12_030_000, 25 * ms, -1},
		{"before the first", -40 * ms, 25 * ms, -1},
	} {
		i, ok := nearestKeyframe(keys, c.us, c.tol)
		if got := map[bool]int{true: i, false: -1}[ok]; got != c.want {
			t.Errorf("%s: keyframe %d for %d µs, want %d", c.name, got, c.us, c.want)
		}
	}
	if _, ok := nearestKeyframe(nil, 0, 50*ms); ok {
		t.Error("a keyframe found in an empty list")
	}
	// The packager's segments start at the nearest sync sample too.
	if got, err := matchBounds(keys, []int64{0, 6_000_000, 12_000_000, 18_000_000}); err != nil || got[1] != 2 || got[2] != 5 || got[3] != len(keys) {
		t.Errorf("segments start at sync samples %v (%v), want [0 2 5 %d]", got, err, len(keys))
	}
}
