package playback

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// fakeSession is a session with no ffmpeg behind it: stopping it closes
// done at once. A VOD one has a running run and one piece on disk.
func fakeSession(t *testing.T, m *Manager, id string, vod bool, last time.Time) *Session {
	t.Helper()
	done := make(chan struct{})
	s := &Session{ID: id, Dir: filepath.Join(t.TempDir(), id), done: done}
	s.cancel = sync.OnceFunc(func() { close(done) })
	s.last.Store(last.UnixNano())
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if vod {
		v := &vodState{m: m, s: s, ctx: context.Background(), bounds: gridPlan(60e6, 6e6)}
		r := &vodRun{done: make(chan struct{})}
		r.cancel = sync.OnceFunc(func() { close(r.done) })
		piece := filepath.Join(s.Dir, "r1-00000.m4s")
		if err := os.WriteFile(piece, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		v.run, v.pieces = r, []*vodPiece{{start: 0, end: 6e6, file: piece, run: r}}
		v.live.Store(1)
		s.vod = v
	}
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	return s
}

// hasRun reports whether the VOD session has a run, under its lock.
func hasRun(s *Session) bool {
	s.vod.mu.Lock()
	defer s.vod.mu.Unlock()
	return s.vod.run != nil
}

func registered(m *Manager, id string) bool {
	_, ok := m.Get(id)
	return ok
}

// waitRemoved waits, in a synctest bubble, until the folders of every
// session the manager stopped are removed or given up on. Neither Stop nor
// Run waits for that. A folder that can't be removed at once, as happens
// on Windows while something else has a file in it open, is tried again
// after a sleep, and time in a bubble moves only while its test runs: a
// test that returns first fails with "blocked goroutines remain".
func waitRemoved(m *Manager) {
	for {
		m.mu.Lock()
		n := len(m.removing)
		m.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// eventuallyLimit is how long eventually waits. Most of what tests wait
// for is ffmpeg converting: a run that pauses 36 s ahead took over 5 s on
// a Windows runner busy with the package's other tests. A test that passes
// stops waiting as soon as the condition holds, so the limit only sets how
// long a real failure takes to show.
const eventuallyLimit = 30 * time.Second

// eventually waits until ok holds, and fails the test with what if it
// doesn't within eventuallyLimit.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	eventuallyWithin(t, eventuallyLimit, what, ok)
}

// eventuallyWithin is eventually with a limit of its own.
func eventuallyWithin(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); !ok(); {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// eventuallyWhile is eventually for what takes as long as converting does,
// which on a busy machine has no fixed limit: it waits for as long as made
// grows, and fails once made has stood still for eventuallyLimit. So a slow
// run passes and a stuck one fails, saying how far it got.
func eventuallyWhile(t *testing.T, what string, made func() int64, ok func() bool) {
	t.Helper()
	for last, since := int64(-1), time.Now(); !ok(); time.Sleep(10 * time.Millisecond) {
		if now := made(); now != last {
			last, since = now, time.Now()
		} else if time.Since(since) > eventuallyLimit {
			t.Fatalf("%s: it made %d ms, and nothing more for %v", what, last, eventuallyLimit)
		}
	}
}

func TestReapOnce(t *testing.T) {
	t.Parallel()
	now := time.Now()
	m := NewManager("ffmpeg", t.TempDir(), Capabilities{}, time.Minute, 8, slog.New(slog.DiscardHandler))
	fresh := fakeSession(t, m, "fresh", false, now.Add(-30*time.Second))
	idle := fakeSession(t, m, "idle", false, now.Add(-2*time.Minute))
	vodFresh := fakeSession(t, m, "vod-fresh", true, now.Add(-30*time.Second))
	vodIdle := fakeSession(t, m, "vod-idle", true, now.Add(-2*time.Minute))
	vodOld := fakeSession(t, m, "vod-old", true, now.Add(-VODKeep-time.Minute))
	// A session whose lock is held (a request reading, or a bug) is passed
	// over rather than waited for.
	vodBusy := fakeSession(t, m, "vod-busy", true, now.Add(-2*time.Minute))
	vodBusy.vod.mu.Lock()
	defer vodBusy.vod.mu.Unlock()

	reaped := make(chan struct{})
	go func() {
		m.reapOnce(now)
		close(reaped)
	}()
	select {
	case <-reaped:
	case <-time.After(5 * time.Second):
		t.Fatal("reapOnce waited on a busy session")
	}

	if !registered(m, fresh.ID) || registered(m, idle.ID) {
		t.Errorf("event sessions: fresh kept %v, idle kept %v", registered(m, fresh.ID), registered(m, idle.ID))
	}
	eventually(t, "the idle session's folder was not removed", func() bool {
		_, err := os.Stat(idle.Dir)
		return os.IsNotExist(err)
	})
	// An idle VOD session stays, without ffmpeg or pieces.
	if !registered(m, vodIdle.ID) || vodIdle.vod.run != nil || len(vodIdle.vod.pieces) != 0 {
		t.Errorf("idle VOD session: registered %v, run %v, pieces %d", registered(m, vodIdle.ID), vodIdle.vod.run, len(vodIdle.vod.pieces))
	}
	eventually(t, "the paused session's pieces were not deleted", func() bool {
		_, err := os.Stat(filepath.Join(vodIdle.Dir, "r1-00000.m4s"))
		return os.IsNotExist(err)
	})
	if vodFresh.vod.run == nil {
		t.Error("a VOD session in use was paused")
	}
	if registered(m, vodOld.ID) {
		t.Error("a VOD session unused for longer than VODKeep is still there")
	}
	if !registered(m, vodBusy.ID) || vodBusy.vod.run == nil {
		t.Error("the busy session was touched")
	}
}

// The janitor looks again under the session's lock: a request after the
// tick keeps its run.
func TestSuspendIdleChecksAgain(t *testing.T) {
	t.Parallel()
	now := time.Now()
	m := NewManager("ffmpeg", t.TempDir(), Capabilities{}, time.Minute, 8, slog.New(slog.DiscardHandler))
	s := fakeSession(t, m, "s", true, now.Add(-2*time.Minute))
	s.Touch() // a request since the tick
	if s.vod.suspendIdle(now, m.idle) || s.vod.run == nil {
		t.Error("a session used since the tick was paused")
	}
	s.last.Store(now.Add(-2 * time.Minute).UnixNano())
	if !s.vod.suspendIdle(now, m.idle) || s.vod.run != nil {
		t.Error("an idle session was not paused")
	}
}

// Run reaps on its ticker and, when its context ends, stops every session
// and returns.
func TestRunReapsOnItsTicker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewManager("ffmpeg", t.TempDir(), Capabilities{}, time.Minute, 8, slog.New(slog.DiscardHandler))
		s := fakeSession(t, m, "s", false, time.Now())
		v := fakeSession(t, m, "v", true, time.Now())
		ctx, cancel := context.WithCancel(t.Context())
		ran := make(chan struct{})
		go func() {
			m.Run(ctx)
			close(ran)
		}()
		time.Sleep(55 * time.Second) // ticks at 10s … 50s
		synctest.Wait()
		if !registered(m, s.ID) || !hasRun(v) {
			t.Fatal("reaped before the idle timeout")
		}
		time.Sleep(20 * time.Second) // the tick at 70s
		synctest.Wait()
		if registered(m, s.ID) || hasRun(v) {
			t.Errorf("after the idle timeout: event session kept %v, VOD run %v", registered(m, s.ID), hasRun(v))
		}
		cancel()
		<-ran
		if registered(m, v.ID) {
			t.Error("Run returned with a session left")
		}
		select {
		case <-v.done:
		default:
			t.Error("Run returned before the session stopped")
		}
		waitRemoved(m)
	})
}

// StopAll returns once the folders of the sessions it stopped, and of
// those stopped before, are deleted, a deletion Windows refused at first
// included: whoever deletes the transcode folder after it then deletes it
// alone. Before, it returned once their ffmpeg had exited, and a test's
// folder was deleted while a session's deletion was under way, which
// Windows refuses ("The directory is not empty").
func TestStopAllWaitsForFolders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewManager("ffmpeg", t.TempDir(), Capabilities{}, time.Minute, 8, slog.New(slog.DiscardHandler))
		earlier := fakeSession(t, m, "earlier", false, time.Now())
		open := fakeSession(t, m, "open", true, time.Now())
		var tries atomic.Int32
		m.removeOnce = func(dir string) error {
			if tries.Add(1) <= 2 {
				return errors.New("a file in it is open") // as Windows refuses
			}
			return m.RemoveOutputDir(dir)
		}
		m.Stop(earlier.ID)
		m.StopAll()
		for _, s := range []*Session{earlier, open} {
			if _, err := os.Stat(s.Dir); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s's folder is there once StopAll returned: %v", s.ID, err)
			}
		}
		if tries.Load() != 4 {
			t.Errorf("deleted in %d tries, want 4", tries.Load())
		}
	})
}

// heldMachine runs nothing: each run's Wait returns once stop is closed,
// as a run on a worker that is slow to stop does.
type heldMachine struct{ stop chan struct{} }

func (h *heldMachine) Name() string { return "held" }
func (h *heldMachine) Run(context.Context, Job) (Process, error) {
	return heldRun{h.stop}, nil
}

type heldRun struct{ stop chan struct{} }

func (r heldRun) Wait() error { <-r.stop; return nil }
func (heldRun) Tail() string  { return "" }

// A session ends, and its folder is deleted, only once every run it
// launched has stopped writing there, one stopped before for an idle
// player included. It used to wait for its current run alone, and with
// none (paused) its folder was deleted while the stopped run still wrote.
func TestSessionEndWaitsForStoppedRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewManager("ffmpeg", t.TempDir(), Capabilities{}, time.Minute, 8, slog.New(slog.DiscardHandler))
		s := fakeSession(t, m, "s", true, time.Now())
		machine := &heldMachine{stop: make(chan struct{})}
		v := s.vod
		v.mu.Lock()
		v.machine = machine
		r := &vodRun{n: 1, done: make(chan struct{})}
		if err := v.launchLocked(r, v.spec, func() {}); err != nil {
			v.mu.Unlock()
			t.Fatal(err)
		}
		v.run = r
		v.suspendLocked() // paused for an idle player: it has no run now
		v.mu.Unlock()
		ended := make(chan struct{})
		go func() {
			v.waitStopped()
			close(ended)
		}()
		synctest.Wait()
		select {
		case <-ended:
			t.Fatal("the session ended while a run it stopped could still write into its folder")
		default:
		}
		close(machine.stop)
		synctest.Wait()
		select {
		case <-ended:
		default:
			t.Fatal("the session didn't end once its run had stopped")
		}
	})
}
