//go:build unix

package claim

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// claimedHarness is a running pipedHarness that robin has claimed.
func claimedHarness(t *testing.T, ctx context.Context) (*harness, chan *pipedChild) {
	t.Helper()
	h, started, _ := pipedHarness(t)
	h.run(ctx)
	if a := h.say("claim", robin, true); a != Claimed {
		t.Fatal(a)
	}
	return h, started
}

// An update drains the worker before the swap, and no worker starts until
// it resumes; the one draining still hears how installing goes.
func TestQuiesceDrainsTheWorkerFirst(t *testing.T) {
	t.Parallel()
	h, started := claimedHarness(t, t.Context())
	w := next(t, started, "worker")
	pipe := NewPipe(w.worker)
	heard := make(chan string, 8)
	go pipe.Run(func(_, s, _, _ string, _ time.Time) { heard <- s })

	resume, err := h.s.Quiesce(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.Done():
	default:
		t.Error("the worker still runs")
	}
	if err := h.s.Tell("3.3.1", "installing", "", "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if s := next(t, heard, "state"); s != "installing" {
		t.Errorf("heard %q", s)
	}
	// Stopped as one that stops by itself is, yet none starts while held.
	nothing(t, started, "a worker started during the swap")
	resume()
	if w := next(t, started, "worker"); w.owner.UID != robin.UID {
		t.Errorf("started again as %+v", w.owner)
	}
}

// Plays that go on past the ceiling put the update off. The worker is
// never cut off: it goes on draining, and starts again once it stops.
func TestQuiescePastTheCeiling(t *testing.T) {
	t.Parallel()
	h, started := claimedHarness(t, t.Context())
	w := next(t, started, "worker")
	w.drains.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := h.s.Quiesce(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("quiesce: %v", err)
	}
	select {
	case <-w.Done():
		t.Fatal("the worker was cut off")
	default:
	}
	nothing(t, started, "a worker started beside one still draining")
	w.Kill() // its plays end, and it stops by itself
	if w := next(t, started, "worker"); w.owner.UID != robin.UID {
		t.Errorf("started again as %+v", w.owner)
	}
}

// A worker that has stopped by the time the ceiling passes doesn't put the
// update off, whichever the wait sees first.
func TestQuiesceStoppedAsTheCeilingPasses(t *testing.T) {
	t.Parallel()
	h, started := claimedHarness(t, t.Context())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for i := range 20 {
		next(t, started, "worker") // it stops as soon as it is told
		resume, err := h.s.Quiesce(ctx)
		if err != nil {
			t.Fatalf("try %d: %v", i, err)
		}
		resume()
	}
}

// Releasing the worker while an update drains it stops it, as a release
// does.
func TestReleasedWhileQuiescing(t *testing.T) {
	t.Parallel()
	h, started := claimedHarness(t, t.Context())
	w := next(t, started, "worker")
	w.drains.Store(true)
	held := make(chan error, 1)
	go func() {
		_, err := h.s.Quiesce(t.Context())
		held <- err
	}()
	waitHolding(t, h.s)
	if a := h.say("release", robin, true); a != Released {
		t.Fatalf("releasing: %s", a)
	}
	select {
	case <-w.Done():
	default:
		t.Error("the released worker still runs")
	}
	if err := next(t, held, "quiesce"); err != nil {
		t.Errorf("quiesce: %v", err)
	}
}

// launchd stopping the service while an update drains the worker waits
// for it, without telling it twice (a second SIGTERM stops the worker at
// once), then cuts it off.
func TestStoppedWhileQuiescing(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	h, started := claimedHarness(t, ctx)
	w := next(t, started, "worker")
	counted := &countingChild{pipedChild: w}
	w.drains.Store(true)
	h.s.mu.Lock()
	h.s.child = counted
	h.s.mu.Unlock()
	go func() { _, _ = h.s.Quiesce(ctx) }()
	waitHolding(t, h.s)
	cancel()
	if err := next(t, h.ended, "end"); err != nil {
		t.Errorf("stopped: %v", err)
	}
	select {
	case <-w.Done():
	default:
		t.Error("the held worker outlived the service")
	}
	if n := counted.stopped(); n != 1 {
		t.Errorf("the worker was told to stop %d times", n)
	}
}

func waitHolding(t *testing.T, s *Service) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s.mu.Lock()
		holding := s.holding
		s.mu.Unlock()
		if holding {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("never held")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// countingChild counts the times it is told to stop.
type countingChild struct {
	*pipedChild
	mu    sync.Mutex
	stops int
}

func (c *countingChild) Stop() {
	c.mu.Lock()
	c.stops++
	c.mu.Unlock()
	c.pipedChild.Stop()
}

func (c *countingChild) stopped() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stops
}

// While an update holds the worker no worker starts by any way the service
// has: not again after one stopped by itself, nor on a claim.
func TestNothingStartsWhileHeld(t *testing.T) {
	t.Parallel()
	t.Run("again after stopping by itself", func(t *testing.T) {
		t.Parallel()
		h, started := claimedHarness(t, t.Context())
		w := next(t, started, "worker")
		w.Kill()
		deadline := time.Now().Add(10 * time.Second)
		for {
			h.s.mu.Lock()
			gone := h.s.child == nil
			h.s.mu.Unlock()
			if gone {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the service never saw the worker stop")
			}
			time.Sleep(time.Millisecond)
		}
		// Its start again is due in 50 ms.
		resume, err := h.s.Quiesce(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		nothing(t, started, "a worker started while held")
		resume()
		next(t, started, "worker once resumed")
	})
	t.Run("claimed", func(t *testing.T) {
		t.Parallel()
		h, started, _ := pipedHarness(t)
		h.run(t.Context())
		resume, err := h.s.Quiesce(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if a := h.say("claim", robin, true); a != Claimed {
			t.Fatal(a)
		}
		nothing(t, started, "a worker started while held")
		resume()
		next(t, started, "worker once resumed")
	})
}

// The service's loop, woken while the update holds the worker, watches no
// worker then. Plays that go on past the ceiling hand the worker back to
// it, and it watches that one again: once its plays end and it stops, it
// starts again.
func TestQuiescePastTheCeilingWakesTheLoop(t *testing.T) {
	t.Parallel()
	h, started := claimedHarness(t, t.Context())
	w := next(t, started, "worker")
	w.drains.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	failed := make(chan error, 1)
	go func() {
		_, err := h.s.Quiesce(ctx)
		failed <- err
	}()
	for {
		h.s.mu.Lock()
		held := h.s.holding
		h.s.mu.Unlock()
		if held {
			break
		}
		time.Sleep(time.Millisecond)
	}
	// Twice taken, the loop has gone round once with no worker to watch.
	for range 2 {
		h.s.poke()
		deadline := time.Now().Add(10 * time.Second)
		for len(h.s.wake) != 0 {
			if time.Now().After(deadline) {
				t.Fatal("the loop never woke")
			}
			time.Sleep(time.Millisecond)
		}
	}
	cancel()
	if err := next(t, failed, "quiesce"); !errors.Is(err, context.Canceled) {
		t.Fatalf("quiesce: %v", err)
	}
	w.Kill()
	if w := next(t, started, "worker"); w.owner.UID != robin.UID {
		t.Errorf("started again as %+v", w.owner)
	}
}
