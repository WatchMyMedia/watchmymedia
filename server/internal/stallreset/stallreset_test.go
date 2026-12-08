package stallreset

import (
	"context"
	"testing"
	"time"
)

func TestTrackerStallsOnlyWhenQueuedBytesStopMoving(t *testing.T) {
	type step struct {
		at       time.Duration
		queued   uint64
		progress uint64
		unknown  bool
		want     bool
	}
	const after = 10 * time.Second
	for _, tc := range []struct {
		name  string
		steps []step
	}{
		{"queued bytes that never move", []step{
			{at: 0, queued: 900 << 10, progress: 100 << 10},
			{at: 5 * time.Second, queued: 900 << 10, progress: 100 << 10},
			{at: 9 * time.Second, queued: 900 << 10, progress: 100 << 10},
			{at: 10 * time.Second, queued: 900 << 10, progress: 100 << 10, want: true},
		}},
		{"an empty queue is never a stall, however long", []step{
			{at: 0},
			{at: time.Minute},
			{at: 2 * time.Minute},
		}},
		{"the time runs from the last look at an empty queue", []step{
			{at: 0},
			{at: 30 * time.Second},
			{at: 31 * time.Second, queued: 64 << 10},
			{at: 39 * time.Second, queued: 64 << 10},
			{at: 40 * time.Second, queued: 64 << 10, want: true},
		}},
		{"bytes moving keep it alive while the queue stays full", []step{
			{at: 0, queued: 4 << 20, progress: 0},
			{at: 6 * time.Second, queued: 4 << 20, progress: 64 << 10},
			{at: 12 * time.Second, queued: 4 << 20, progress: 128 << 10},
			{at: 18 * time.Second, queued: 4 << 20, progress: 192 << 10},
		}},
		{"a queue that shrinks is moving", []step{
			{at: 0, queued: 512 << 10, progress: 1 << 20},
			{at: 6 * time.Second, queued: 256 << 10, progress: 1 << 20},
			{at: 12 * time.Second, queued: 128 << 10, progress: 1 << 20},
			{at: 18 * time.Second, queued: 128 << 10, progress: 1 << 20},
			{at: 22 * time.Second, queued: 128 << 10, progress: 1 << 20, want: true},
		}},
		{"zero-window probes of a byte are not movement", []step{
			{at: 0, queued: 300 << 10, progress: 5000},
			{at: 5 * time.Second, queued: 300 << 10, progress: 5001},
			{at: 10 * time.Second, queued: 300 << 10, progress: 5002, want: true},
		}},
		{"small moves add up", []step{
			{at: 0, queued: 300 << 10, progress: 0},
			{at: 3 * time.Second, queued: 300 << 10, progress: 2 << 10},
			{at: 6 * time.Second, queued: 300 << 10, progress: 4 << 10},
			{at: 15 * time.Second, queued: 300 << 10, progress: 4 << 10},
			{at: 16 * time.Second, queued: 300 << 10, progress: 4 << 10, want: true},
		}},
		{"a kernel that counts nothing is never judged", []step{
			{at: 0, queued: 300 << 10, unknown: true},
			{at: time.Minute, queued: 300 << 10, unknown: true},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tracker{after: after}
			start := time.Unix(1_800_000_000, 0)
			for i, s := range tc.steps {
				got := tr.observe(start.Add(s.at), sample{queued: s.queued, progress: s.progress, known: !s.unknown})
				if got != s.want {
					t.Fatalf("step %d at %v: stalled = %v, want %v", i, s.at, got, s.want)
				}
			}
		})
	}
}

func TestStartWithoutAConnectionWatchesNothing(t *testing.T) {
	w := Start(context.Background(), time.Second, func(Stall) { t.Error("reported a stall") })
	if w != nil {
		t.Fatalf("Start = %v, want nil", w)
	}
	w.Finish()
}
