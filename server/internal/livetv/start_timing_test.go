package livetv

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/playback"
)

// liveStarts is the tunes recorded, once there is one or 5 s have passed: a
// tune is recorded just after WaitReady is told it is playing or has failed.
func liveStarts(pm *playback.Manager) []playback.StartRecord {
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var out []playback.StartRecord
		for _, r := range pm.RecentStarts() {
			if r.Kind == "live" {
				out = append(out, r)
			}
		}
		if len(out) > 0 || time.Now().After(deadline) {
			return out
		}
	}
}

// A tune is timed up to its first segment: the process slot, the tuner, the
// encoder choice, ffmpeg and the first segment, in that order.
func TestLiveStartIsTimedToTheFirstSegment(t *testing.T) {
	t.Parallel()
	e := newLiveTest(t, true, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	v, err := e.manager.Start(ctx, e.owner, e.channels[0].ID, "480", "timed", "Browser")
	if err != nil {
		t.Fatal(err)
	}
	if ready, err := e.manager.WaitReady(ctx, e.owner, v.ID); err != nil || ready.State != "playing" {
		t.Fatalf("ready=%+v err=%v", ready, err)
	}
	starts := liveStarts(e.playback)
	if len(starts) != 1 || starts[0].Failed {
		t.Fatalf("starts %+v", starts)
	}
	var names []string
	for _, s := range starts[0].Steps {
		names = append(names, s.Name)
	}
	want := []string{"process_slot", "tuner", "encoders", "ffmpeg", "first_segment"}
	if !slices.Equal(names, want) && !slices.Equal(names, append(want, "rest")) {
		t.Fatalf("steps %v", names)
	}
}

// A tune that fails before its first segment is recorded as failed, with
// the steps it got through.
func TestFailedLiveStartIsTimed(t *testing.T) {
	t.Parallel()
	e := newLiveTest(t, false, 1)
	e.manager.opts.FFmpeg = filepath.Join(t.TempDir(), "no-encoder")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	v, err := e.manager.Start(ctx, e.owner, e.channels[0].ID, "480", "timed-failure", "test")
	if err != nil {
		t.Fatal(err)
	}
	if failed, err := e.manager.WaitReady(ctx, e.owner, v.ID); err != nil || failed.Reason != "encoder_failed" {
		t.Fatalf("failure: %+v %v", failed, err)
	}
	starts := liveStarts(e.playback)
	if len(starts) != 1 || !starts[0].Failed {
		t.Fatalf("starts %+v", starts)
	}
	if slices.ContainsFunc(starts[0].Steps, func(s playback.StartTimingStep) bool { return s.Name == "first_segment" }) {
		t.Fatalf("a failed tune reached its first segment: %+v", starts[0].Steps)
	}
}
