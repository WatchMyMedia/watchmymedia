package serverlog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/logline"
)

// follower reads the log as a client does.
type follower struct {
	mu    sync.Mutex
	lines []Line
	beats int
	got   chan struct{} // a signal for each Send

	allowed atomic.Value // Ending
	why     Ending
	last    int64
	done    chan struct{}
	leave   context.CancelFunc
}

func (e *env) follow(f Follow, send func([]Line) error) *follower {
	e.t.Helper()
	r, err := e.Join(e.byKey)
	if err != nil {
		e.t.Fatal(err)
	}
	ctx, leave := context.WithCancel(e.t.Context())
	w := &follower{got: make(chan struct{}, 10_000), done: make(chan struct{}), leave: leave}
	w.allowed.Store(Ending(""))
	f.Allowed = func(context.Context) Ending { return w.allowed.Load().(Ending) }
	f.Send = func(lines []Line) error {
		w.mu.Lock()
		w.lines = append(w.lines, lines...)
		if len(lines) == 0 {
			w.beats++
		}
		w.mu.Unlock()
		w.got <- struct{}{}
		if send != nil {
			return send(lines)
		}
		return nil
	}
	go func() {
		defer close(w.done)
		defer r.Leave()
		w.why, w.last = r.Follow(ctx, f)
	}()
	e.t.Cleanup(func() { leave(); <-w.done })
	return w
}

func (w *follower) ids() []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	var ids []int64
	for _, l := range w.lines {
		ids = append(ids, l.ID)
	}
	return ids
}

// until waits for the follower to have sent something that makes ok true.
func (w *follower) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	timeout := time.After(20 * time.Second)
	for !ok() {
		select {
		case <-w.got:
		case <-timeout:
			t.Fatal(what)
		}
	}
}

func (w *follower) ended(t *testing.T) (Ending, int64) {
	t.Helper()
	select {
	case <-w.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the reader didn't end")
	}
	return w.why, w.last
}

func upTo(from, to int64) []int64 {
	var ids []int64
	for i := from; i <= to; i++ {
		ids = append(ids, i)
	}
	return ids
}

// Whatever is written while a reader joins, is read once and in order; and
// one that carries on after a line misses none.
func TestFollowHasNoGapAndNoRepeat(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	const each, writers = 400, 3
	for i := range 250 {
		e.log.Info("before", "n", i)
	}
	e.flush()
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			for i := range each {
				e.log.Info("line", "n", i)
				if i%100 == 0 {
					_ = e.Flush(t.Context())
				}
			}
		})
	}
	first := e.follow(Follow{}, nil)
	const newest = 250 + writers*each
	first.until(t, "the first reader didn't get every line", func() bool { return len(first.ids()) > 0 && slices.Max(first.ids()) == newest })
	wg.Wait()
	ids := first.ids()
	if ids[0] > newest-newestFirst+1 || !slices.Equal(ids, upTo(ids[0], newest)) {
		t.Errorf("read %d lines from %d to %d", len(ids), ids[0], ids[len(ids)-1])
	}
	again := e.follow(Follow{After: 777}, nil)
	again.until(t, "the second reader didn't get every line", func() bool { return len(again.ids()) >= newest-777 })
	if got := again.ids(); !slices.Equal(got, upTo(778, newest)) {
		t.Errorf("carried on after 777 with %d lines from %d", len(got), got[0])
	}
	first.leave()
	if why, last := first.ended(t); why != Stopping || last != newest {
		t.Errorf("a reader that left: %s after %d", why, last)
	}
}

func TestFollowStartsWithTheNewest(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	for i := range 300 {
		e.in(logline.Parts[i%2]).Info("before", "n", i)
	}
	e.flush()
	w := e.follow(Follow{}, nil)
	w.until(t, "nothing came", func() bool { return len(w.ids()) == newestFirst })
	if got := w.ids(); !slices.Equal(got, upTo(101, 300)) {
		t.Errorf("starts with %d lines from %d", len(got), got[0])
	}
	w.leave()
	w.ended(t)

	// One part's lines, with the moments marked whatever the part.
	e.on(logline.Library)
	part := e.follow(Follow{Part: logline.LiveTV, After: 1}, nil)
	part.until(t, "the part's lines didn't come", func() bool { return len(part.ids()) == 150 })
	e.in(logline.Playback).Info("another part's")
	if _, err := e.Mark(t.Context(), "here", e.admin); err != nil {
		t.Fatal(err)
	}
	e.in(logline.LiveTV).Info("its own")
	e.flush()
	part.until(t, "the part's new line didn't come", func() bool { return len(part.ids()) == 152 })
	part.mu.Lock()
	defer part.mu.Unlock()
	if got := texts(part.lines[150:]); !slices.Equal(got, []string{"here", "its own"}) {
		t.Errorf("read %q", got)
	}
}

// A line before the reader's last one, from a database since put back, is
// read as new.
func TestFollowAfterALineThatNeverCame(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.log.Info("one")
	e.flush()
	w := e.follow(Follow{After: 5000, Beat: time.Millisecond}, nil)
	w.until(t, "no sign that the connection is up", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.beats > 0 })
	e.log.Info("two")
	e.flush()
	w.until(t, "the new line didn't come", func() bool { return len(w.ids()) == 1 })
}

func TestFollowEnds(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.log.Info("one")
	e.flush()
	a, b := e.follow(Follow{}, nil), e.follow(Follow{}, nil)
	if _, err := e.Join(false); !errors.Is(err, ErrReaders) {
		t.Errorf("a third reader: %v", err)
	}
	// Leave to read is asked again when something may have changed it.
	a.until(t, "nothing came", func() bool { return len(a.ids()) == 1 })
	a.allowed.Store(KeyEnded)
	e.KeyChanged()
	if why, last := a.ended(t); why != KeyEnded || last != 1 {
		t.Errorf("ended %s after %d", why, last)
	}
	if r, err := e.Join(false); err != nil {
		t.Errorf("no place after one left: %v", err)
	} else {
		r.Leave()
		r.Leave() // gives back one place, once
	}
	b.allowed.Store(ModeEnded)
	e.on()
	if _, err := e.TurnOff(t.Context()); err != nil {
		t.Fatal(err)
	}
	if why, _ := b.ended(t); why != ModeEnded {
		t.Errorf("ended %s", why)
	}
	gone := e.follow(Follow{}, func([]Line) error { return errors.New("connection reset") })
	if why, _ := gone.ended(t); why != Stopping {
		t.Errorf("one whose connection went: %s", why)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.readers) != 0 {
		t.Errorf("%d places are still taken", len(e.readers))
	}
}

// Nobody is sent anything before their leave to read is looked at.
func TestFollowAsksFirst(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.log.Info("one")
	e.flush()
	r, err := e.Join(false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Leave()
	why, last := r.Follow(t.Context(), Follow{Allowed: func(context.Context) Ending { return ModeEnded }, Send: func(lines []Line) error {
		t.Errorf("sent %q", texts(lines))
		return nil
	}})
	if why != ModeEnded || last != 0 {
		t.Errorf("ended %s after %d", why, last)
	}
}

// A reader with a key takes the oldest place held with it when there is no
// other: whoever held it may be gone without the server knowing.
func TestReaderReplacesItsOwn(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.log.Info("one")
	e.flush()
	e.byKey = true
	stuck := make(chan struct{})
	defer close(stuck)
	first := e.follow(Follow{}, func([]Line) error { <-stuck; return nil })
	first.until(t, "nothing came", func() bool { return len(first.ids()) == 1 })
	second := e.follow(Follow{}, nil)
	second.until(t, "nothing came", func() bool { return len(second.ids()) == 1 })
	if _, err := e.Join(false); !errors.Is(err, ErrReaders) {
		t.Errorf("an admin took a place: %v", err)
	}
	third := e.follow(Follow{}, nil)
	third.until(t, "nothing came", func() bool { return len(third.ids()) == 1 })
	fourth := e.follow(Follow{}, nil)
	if why, last := second.ended(t); why != Replaced || last != 1 {
		t.Errorf("the second ended %s after %d", why, last)
	}
	e.log.Info("two")
	e.flush()
	for _, w := range []*follower{third, fourth} {
		w.until(t, "the new line didn't come", func() bool { return len(w.ids()) == 2 })
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.readers) != Readers {
		t.Errorf("%d places are taken", len(e.readers))
	}
}

// Lines that can't be read end the reader as that, and not as the server
// stopping; it carries on after the last line it did get.
func TestFollowThatCannotRead(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.log.Info("one")
	e.flush()
	n := 0
	w := e.follow(Follow{}, func([]Line) error {
		if n++; n == 2 {
			return fmt.Errorf("%w: disk", ErrNotRead)
		}
		return nil
	})
	w.until(t, "nothing came", func() bool { return len(w.ids()) == 1 })
	e.log.Info("two")
	e.flush()
	if why, last := w.ended(t); why != Failed || last != 1 {
		t.Errorf("ended %s after %d", why, last)
	}

	// The lines themselves can't be, while it waits for them and to begin with.
	w = e.follow(Follow{}, nil)
	w.until(t, "nothing came", func() bool { return len(w.ids()) == 2 })
	if _, err := e.conn.ExecContext(t.Context(), "ALTER TABLE log_lines RENAME TO elsewhere"); err != nil {
		t.Fatal(err)
	}
	e.CheckReaders()
	if why, last := w.ended(t); why != Failed || last != 2 {
		t.Errorf("ended %s after %d", why, last)
	}
	if why, _ := e.follow(Follow{}, nil).ended(t); why != Failed {
		t.Errorf("ended %s before it began", why)
	}
}

// A reader that can't keep up is dropped, and the log never waited for it.
func TestSlowReaderIsDropped(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.log.Info("one")
	e.flush()
	stuck := make(chan struct{})
	n := 0
	w := e.follow(Follow{}, func([]Line) error {
		if n++; n == 2 {
			<-stuck
		}
		return nil
	})
	w.until(t, "nothing came", func() bool { return len(w.ids()) == 1 })
	e.log.Info("two")
	e.flush()
	w.until(t, "the second didn't come", func() bool { return len(w.ids()) == 2 })
	for i := range tooFar + 10 {
		e.log.Info("while it is stuck", "n", i)
		if i%1000 == 999 {
			e.flush()
		}
	}
	e.flush() // which a wait for the reader would never let end
	close(stuck)
	if why, last := w.ended(t); why != TooSlow || last != 2 {
		t.Errorf("ended %s after %d", why, last)
	}
}

func TestSince(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	since := func() []string {
		var got []string
		if err := e.Since(t.Context(), e.at(-time.Hour), func(lines []Line) error { got = append(got, texts(lines)...); return nil }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := since(); len(got) != 0 {
		t.Errorf("an empty log has %q", got)
	}
	e.log.Info("too old")
	e.flush()
	e.pass(time.Minute)
	for i := range readSome + 5 {
		e.log.Info("in the hour", "n", i)
	}
	e.flush()
	e.pass(time.Hour)
	if got := since(); len(got) != readSome+5 || got[0] != "in the hour n=0" || got[len(got)-1] != fmt.Sprintf("in the hour n=%d", readSome+4) {
		t.Errorf("%d lines in the last hour", len(got))
	}
	stop := errors.New("gone")
	if err := e.Since(t.Context(), e.at(-time.Hour), func([]Line) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("a reader that went: %v", err)
	}
}

// A page has the newest of the lines asked for, whatever is asked for
// together, and going back from page to page until one ends at what there is
// already misses none and has none twice.
func TestPagesOfLines(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on(logline.Everything)
	parts := []logline.Part{logline.Playback, logline.Library, logline.Everything}
	for i := range 90 {
		switch {
		case i%30 == 17:
			if _, err := e.Mark(t.Context(), fmt.Sprint("mark ", i), e.admin); err != nil {
				t.Fatal(err)
			}
		default:
			e.Take(&logline.Line{At: e.clock(), Part: parts[i%3], Source: logline.SourceServer, Text: fmt.Sprint("line ", i),
				Level: []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelInfo, slog.LevelWarn, slog.LevelError}[i%5], Detailed: i%5 == 0 || i%7 == 0, Outside: i%11 == 0})
		}
		e.pass(5 * time.Second)
	}
	every := e.all(Filter{})
	if len(every) != 90 {
		t.Fatalf("%d lines", len(every))
	}
	slices.Reverse(every)
	things := e.found()
	var mark Found
	for _, f := range things {
		if f.Kind == Marked {
			mark = f
		}
	}
	around := func(k *Line) bool { return k.ID >= mark.Lines[0] && k.ID <= mark.Lines[1] }
	ids := func(lines []Line) (ids []int64) {
		for _, l := range lines {
			ids = append(ids, l.ID)
		}
		return ids
	}
	tried := 0
	for _, part := range append(parts, "") {
		for _, level := range []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError} {
			for _, usual := range []bool{false, true} {
				for _, found := range []int64{0, mark.ID} {
					for _, after := range []int64{0, 1, 40, 71, 89, 90, 500} {
						for _, before := range []int64{0, 1, 41, 72, 91} {
							f := Filter{After: after, Before: before, Usual: usual, Part: part, Level: level, Found: found, Limit: 1000}
							var want []Line
							for _, k := range every {
								if k.ID > after && (before == 0 || k.ID < before) && k.Level >= level && !(usual && k.Detailed) && (found == 0 || around(&k)) &&
									(part == "" || part == logline.Everything || k.Part == part || k.Source == logline.SourceMark) {
									want = append(want, k)
								}
							}
							got, err := e.Lines(t.Context(), f)
							if err != nil {
								t.Fatal(err)
							}
							if !slices.Equal(ids(got), ids(want)) {
								t.Fatalf("%+v: %v, want %v", f, ids(got), ids(want))
							}
							f.Limit = 7
							var paged []Line
							for {
								page, err := e.Lines(t.Context(), f)
								if err != nil {
									t.Fatal(err)
								}
								if len(page) == 0 {
									break
								}
								paged = append(paged, page...)
								f.Before = page[len(page)-1].ID
							}
							if !slices.Equal(ids(paged), ids(want)) {
								t.Fatalf("%+v page by page: %v, want %v", f, ids(paged), ids(want))
							}
							tried += len(want)
						}
					}
				}
			}
		}
	}
	if tried == 0 {
		t.Error("nothing was asked for")
	}
}

func TestMark(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on()
	e.in(logline.Library).Info("long before")
	e.pass(MarkAround + time.Second)
	e.in(logline.Library).Info("just before")
	l, err := e.Mark(t.Context(), "", e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if l.Text != "" || l.Source != logline.SourceMark || l.Area != logline.AreaMarked || l.User != e.admin || l.ID != 3 {
		t.Errorf("marked %+v", l)
	}
	e.in(logline.Library).Warn("just after")
	e.flush()
	things, on, err := e.Found(t.Context())
	if err != nil || !on || len(things) != 1 || things[0].Kind != Marked || things[0].Count() != 3 {
		t.Fatalf("found %+v, %v, %v", things, on, err)
	}
	if got := texts(e.all(Filter{Found: things[0].ID})); !slices.Equal(got, []string{"just before", "", "just after"}) {
		t.Errorf("around the mark: %q", got)
	}
	if got := texts(e.all(Filter{Found: things[0].ID, Limit: 1, Before: 4})); !slices.Equal(got, []string{""}) {
		t.Errorf("a page of it: %q", got)
	}
	if _, err := e.Lines(t.Context(), Filter{Found: 999, Limit: 10}); err == nil {
		t.Error("something never found has lines")
	}
	long := strings.Repeat("x", 3*MaxNote)
	if l, err = e.Mark(t.Context(), long, e.admin); err != nil || l.Text != long {
		t.Errorf("a long note is the caller's to refuse: %v", err)
	}
}
