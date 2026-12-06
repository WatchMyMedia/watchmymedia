package livetv

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
)

// newChangeTest is a two-tuner source, as the server counts it, on a fake
// device with a third tuner spare: the fake frees a tuner only once its
// broadcast's ffmpeg has exited, a little after the server closed the
// stream, and a change that ends one session starts the next at once.
func newChangeTest(t *testing.T, limit int, configure func(*hdhrtest.Tuner)) *liveTest {
	t.Helper()
	e := newLiveTestWith(t, true, limit, func(f *hdhrtest.Tuner) {
		f.Capacity = 3
		if configure != nil {
			configure(f)
		}
	})
	source, err := e.service.q.GetLiveSource(t.Context(), e.channels[0].SourceID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.service.q.RefreshedLiveSource(t.Context(), db.RefreshedLiveSourceParams{Model: source.Model, Firmware: source.Firmware, TunerCount: 2, RefreshedAt: source.RefreshedAt, ID: source.ID}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *liveTest) startOn(ctx context.Context, channel Channel, requestID string) func() (SessionView, error) {
	return func() (SessionView, error) {
		return e.manager.Start(ctx, e.owner, channel.ID, "480", requestID, "test")
	}
}

func (e *liveTest) playing(t *testing.T, ctx context.Context, channel Channel, requestID string) SessionView {
	t.Helper()
	v, err := e.startOn(ctx, channel, requestID)()
	if err != nil {
		t.Fatal(err)
	}
	if v, err = e.manager.WaitReady(ctx, e.owner, v.ID); err != nil || v.State != "playing" {
		t.Fatalf("%s did not play: %+v %v", requestID, v, err)
	}
	return v
}

func (e *liveTest) session(id string) *session {
	e.manager.mu.Lock()
	defer e.manager.mu.Unlock()
	return e.manager.items[id]
}

func (e *liveTest) view(s *session) SessionView {
	e.manager.mu.Lock()
	defer e.manager.mu.Unlock()
	return s.view
}

func ended(s *session) bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func waitEnded(t *testing.T, ctx context.Context, s *session) {
	t.Helper()
	select {
	case <-s.done:
	case <-ctx.Done():
		t.Fatalf("%s never ended", s.view.ID)
	}
}

// readSegment reads a session's first segment, as a player does once it has
// moved to the session; reading its playlist alone is not moving.
func (e *liveTest) readSegment(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	f, err := e.manager.Media(ctx, e.owner, id, "live.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	segment := ""
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.HasSuffix(line, ".ts") {
			segment = line
			break
		}
	}
	if segment == "" {
		t.Fatalf("no segment in %q", b)
	}
	f, err = e.manager.Media(ctx, e.owner, id, segment)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
}

// With a tuner and a conversion free, a change keeps the old channel playing
// until the player reads the new one, and never holds more tuners than the
// source has.
func TestChannelChangeKeepsOldChannelUntilNewIsRead(t *testing.T) {
	t.Parallel()
	e := newChangeTest(t, 2, nil)
	m := e.manager
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	a := e.playing(t, ctx, e.channels[0], "a")
	b, err := m.StartReplacing(ctx, e.owner, a.ID, "b", e.startOn(ctx, e.channels[1], "b"))
	if err != nil {
		t.Fatal(err)
	}
	if b.Replacing != a.ID || b.State != "starting" {
		t.Fatalf("change reply: replacing %q state %s, want %q starting", b.Replacing, b.State, a.ID)
	}
	// A retry of the change answers as the first did and ends nothing.
	again, err := m.StartReplacing(ctx, e.owner, a.ID, "b", e.startOn(ctx, e.channels[1], "b"))
	if err != nil || again.ID != b.ID || again.Replacing != a.ID {
		t.Fatalf("retried change: %+v %v", again, err)
	}
	if b, err = m.WaitReady(ctx, e.owner, b.ID); err != nil || b.State != "playing" || b.Replacing != a.ID {
		t.Fatalf("new channel: %+v %v", b, err)
	}
	old := e.session(a.ID)
	f, err := m.Media(ctx, e.owner, b.ID, "live.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if ended(old) || e.view(old).State != "playing" {
		t.Fatalf("reading the new playlist ended the old channel: %+v", e.view(old))
	}
	if v, err := m.Status(ctx, e.owner, a.ID); err != nil || v.State != "playing" {
		t.Fatalf("old channel during the change: %+v %v", v, err)
	}
	e.readSegment(t, ctx, b.ID)
	// At once, not at the bound for a player that never reads.
	soon, cancelSoon := context.WithDeadline(ctx, b.StartedAt.Add(TuneTimeout))
	defer cancelSoon()
	waitEnded(t, soon, old)
	if v := e.view(old); v.State != "stopped" || v.Reason != "replaced" {
		t.Fatalf("old channel after the player moved: %s %s", v.State, v.Reason)
	}
	if v, err := m.Status(ctx, e.owner, b.ID); err != nil || v.State != "playing" || v.Replacing != "" {
		t.Fatalf("new channel after the move: %+v %v", v, err)
	}
	waitTuner(t, e.tuner, 1)
	if _, peak, _ := e.tuner.Counts(); peak > 2 {
		t.Fatalf("the change held %d tuners of 2", peak)
	}
}

// With no tuner free, the old channel ends and frees its tuner before the
// new one starts; so it does with no conversion free.
func TestChannelChangeLeavesFirstWhenNothingIsFree(t *testing.T) {
	t.Parallel()
	t.Run("tuner", func(t *testing.T) {
		t.Parallel()
		e := newChangeTest(t, 2, nil)
		m := e.manager
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		a := e.playing(t, ctx, e.channels[0], "a")
		// A recording holds the other tuner.
		release, err := e.service.ReserveRecording(ctx, "recording", a.Channel.SourceID)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		b, err := m.StartReplacing(ctx, e.owner, a.ID, "b", e.startOn(ctx, e.channels[1], "b"))
		if err != nil {
			t.Fatal(err)
		}
		old := e.session(a.ID)
		if b.Replacing != "" || !ended(old) || e.view(old).Reason != "replaced" {
			t.Fatalf("change with no tuner free: replacing %q, old %+v", b.Replacing, e.view(old))
		}
		if b, err = m.WaitReady(ctx, e.owner, b.ID); err != nil || b.State != "playing" {
			t.Fatalf("new channel: %+v %v", b, err)
		}
	})
	t.Run("conversion", func(t *testing.T) {
		t.Parallel()
		e := newChangeTest(t, 1, nil)
		m := e.manager
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		a := e.playing(t, ctx, e.channels[0], "a")
		b, err := m.StartReplacing(ctx, e.owner, a.ID, "b", e.startOn(ctx, e.channels[1], "b"))
		if err != nil {
			t.Fatal(err)
		}
		if old := e.session(a.ID); b.Replacing != "" || !ended(old) {
			t.Fatalf("change with no conversion free: replacing %q, old %+v", b.Replacing, e.view(old))
		}
		// The new channel takes the slot the old one left, rather than
		// failing as busy.
		if b, err = m.WaitReady(ctx, e.owner, b.ID); err != nil || b.State != "playing" {
			t.Fatalf("new channel: %+v %v", b, err)
		}
	})
}

// A second pick while the first is still tuning ends the one tuning and
// keeps the one playing, and once the player moves only one session is left.
// A client naming the session it left, not the one tuning, gets the same.
func TestChannelChangeAgainWhileTuning(t *testing.T) {
	t.Parallel()
	e := newChangeTest(t, 2, nil)
	m := e.manager
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	a := e.playing(t, ctx, e.channels[0], "a")
	b, err := m.StartReplacing(ctx, e.owner, a.ID, "b", e.startOn(ctx, e.channels[1], "b"))
	if err != nil || b.Replacing != a.ID {
		t.Fatalf("first change: %+v %v", b, err)
	}
	c, err := m.StartReplacing(ctx, e.owner, b.ID, "c", e.startOn(ctx, e.channels[0], "c"))
	if err != nil {
		t.Fatal(err)
	}
	tuning, old := e.session(b.ID), e.session(a.ID)
	if c.Replacing != a.ID || !ended(tuning) || e.view(tuning).Reason != "replaced" || ended(old) {
		t.Fatalf("second change: replacing %q, tuning %+v, playing %+v", c.Replacing, e.view(tuning), e.view(old))
	}
	d, err := m.StartReplacing(ctx, e.owner, a.ID, "d", e.startOn(ctx, e.channels[1], "d"))
	if err != nil {
		t.Fatal(err)
	}
	if tuning := e.session(c.ID); d.Replacing != a.ID || !ended(tuning) || ended(old) {
		t.Fatalf("change naming the session left: replacing %q, tuning %+v", d.Replacing, e.view(tuning))
	}
	if live := m.Activity(e.owner, false); len(live) != 2 {
		t.Fatalf("during the changes the viewer has %d sessions, want 2", len(live))
	}
	if _, err := m.WaitReady(ctx, e.owner, d.ID); err != nil {
		t.Fatal(err)
	}
	e.readSegment(t, ctx, d.ID)
	waitEnded(t, ctx, old)
	if live := m.Activity(e.owner, false); len(live) != 1 || live[0].ID != d.ID {
		t.Fatalf("after the player moved: %+v", live)
	}
}

// If the new channel fails, the old one plays on, and the failed session
// names it.
func TestChannelChangeThatFailsKeepsOldChannel(t *testing.T) {
	t.Parallel()
	e := newChangeTest(t, 2, func(f *hdhrtest.Tuner) {
		broadcast := f.Stream
		f.Stream = func(w http.ResponseWriter, r *http.Request) {
			// The second channel's signal is gone as soon as it tunes.
			if !strings.HasSuffix(r.URL.Path, "/v12.2") {
				broadcast(w, r)
			}
		}
	})
	m := e.manager
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	a := e.playing(t, ctx, e.channels[0], "a")
	b, err := m.StartReplacing(ctx, e.owner, a.ID, "b", e.startOn(ctx, e.channels[1], "b"))
	if err != nil || b.Replacing != a.ID {
		t.Fatalf("change: %+v %v", b, err)
	}
	waitEnded(t, ctx, e.session(b.ID))
	if v, err := m.Status(ctx, e.owner, b.ID); err != nil || v.State != "failed" || v.Replacing != a.ID {
		t.Fatalf("failed change: %+v %v", v, err)
	}
	if v, err := m.Status(ctx, e.owner, a.ID); err != nil || v.State != "playing" {
		t.Fatalf("old channel after the change failed: %+v %v", v, err)
	}
	e.readSegment(t, ctx, a.ID)
}

// A recording that needs a tuner during a change takes the new session's,
// the newest, and the old channel plays on.
func TestChannelChangeGivesWayToRecording(t *testing.T) {
	t.Parallel()
	e := newChangeTest(t, 2, nil)
	m := e.manager
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	a := e.playing(t, ctx, e.channels[0], "a")
	b, err := m.StartReplacing(ctx, e.owner, a.ID, "b", e.startOn(ctx, e.channels[1], "b"))
	if err != nil || b.Replacing != a.ID {
		t.Fatalf("change: %+v %v", b, err)
	}
	release, err := e.service.ReserveRecording(ctx, "recording", a.Channel.SourceID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if v := e.view(e.session(b.ID)); v.Reason != "recording" {
		t.Fatalf("new session gave way as %q", v.Reason)
	}
	if v, err := m.Status(ctx, e.owner, a.ID); err != nil || v.State != "playing" {
		t.Fatalf("old channel: %+v %v", v, err)
	}
}

// A replaces naming someone else's session, or one that has gone, is
// ignored: the start goes ahead and nothing else ends.
func TestChannelChangeIgnoresOthersSessions(t *testing.T) {
	t.Parallel()
	e := newChangeTest(t, 2, nil)
	m := e.manager
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	a := e.playing(t, ctx, e.channels[0], "a")
	other := e.owner
	other.SignInID = "another-signin"
	started := 0
	for _, replaces := range []string{a.ID, "gone"} {
		v, err := m.StartReplacing(ctx, other, replaces, "x", func() (SessionView, error) {
			started++
			return SessionView{ID: "new"}, nil
		})
		if err != nil || v.ID != "new" || v.Replacing != "" {
			t.Fatalf("replaces %q: %+v %v", replaces, v, err)
		}
	}
	if s := e.session(a.ID); started != 2 || ended(s) || e.view(s).State != "playing" {
		t.Fatalf("starts %d, own session %+v", started, e.view(s))
	}
	// A start refused for a reason a change cannot help keeps the old one.
	if _, err := m.StartReplacing(ctx, e.owner, a.ID, "y", func() (SessionView, error) { return SessionView{}, ErrDisabled }); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	if s := e.session(a.ID); ended(s) {
		t.Fatalf("a refused change ended the old channel: %+v", e.view(s))
	}
	if !crowded(hdhomerun.Busy) || crowded(ErrDisabled) {
		t.Fatal("crowded")
	}
}

// If the player never reads the new channel, the old one ends a little after
// the tune timeout; if the new one is not playing by then, the old plays on.
func TestChannelChangeBound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := &Sessions{}
		pair := func() (next, old *session) {
			mk := func(id string) *session {
				ctx, cancel := context.WithCancel(t.Context())
				t.Cleanup(cancel)
				return &session{ctx: ctx, cancel: cancel, done: make(chan struct{}), read: make(chan struct{}),
					view: SessionView{ID: id, State: "playing", StartedAt: time.Now()}}
			}
			return mk("next"), mk("old")
		}
		next, old := pair()
		go m.awaitChange(next, old, next.view.StartedAt.Add(TuneTimeout+changeGrace))
		state := func(s *session) (string, string) {
			m.mu.Lock()
			defer m.mu.Unlock()
			return s.view.State, s.view.Reason
		}
		time.Sleep(TuneTimeout + changeGrace - time.Millisecond)
		synctest.Wait()
		if st, _ := state(old); st != "playing" {
			t.Fatalf("old ended before the bound: %s", st)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if st, reason := state(old); st != "stopping" || reason != "replaced" {
			t.Fatalf("old at the bound: %s %s", st, reason)
		}

		next, old = pair()
		next.view.State = "failed"
		finished := make(chan struct{})
		go func() { m.awaitChange(next, old, next.view.StartedAt.Add(TuneTimeout+changeGrace)); close(finished) }()
		time.Sleep(TuneTimeout + changeGrace)
		<-finished
		if st, _ := state(old); st != "playing" {
			t.Fatalf("old ended though the new one failed: %s", st)
		}
	})
}
