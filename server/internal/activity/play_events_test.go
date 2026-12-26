package activity

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// beat is a play's report, or with the state "switch" the viewer changing the
// stream.
type beat struct {
	after time.Duration
	pos   time.Duration
	state string
}

// told runs a play's reports through apply, as Heartbeat does, and tells what
// happened as short words, in the order it was kept, which has to be the one
// it happened in.
func told(t *testing.T, name string, beats []beat, from, duration time.Duration, end time.Duration) (words []string, a along) {
	t.Helper()
	now := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	p := &live{state: StateBuffering, stateAt: now, pos: from.Milliseconds(), durationMs: duration.Milliseconds(), along: along{waitFrom: now, waitPos: from.Milliseconds()}}
	for _, b := range beats {
		now = now.Add(b.after)
		if b.state == "switch" {
			p.along.changed(now, b.pos.Milliseconds())
			continue
		}
		p.apply(now, Report{PositionMs: b.pos.Milliseconds(), State: b.state, Stalls: -1})
	}
	p.along.end(now.Add(end))
	// The start isn't kept, and told of only once it is over.
	events := p.along.untold
	slices.SortStableFunc(events, func(a, b PlayEvent) int { return cmp.Compare(min(a.n, 1), min(b.n, 1)) })
	for i, e := range events {
		at := time.Duration(e.PositionMs) * time.Millisecond
		switch {
		case e.ToMs != nil:
			words = append(words, fmt.Sprintf("%s %v to %v", e.Kind, at, time.Duration(*e.ToMs)*time.Millisecond))
		case e.AfterJumpMs != nil:
			words = append(words, fmt.Sprintf("%s %dms at %v after jump", e.Kind, e.WaitedMs, at))
		default:
			words = append(words, fmt.Sprintf("%s %dms at %v", e.Kind, e.WaitedMs, at))
		}
		if i > 0 {
			if before := events[i-1]; e.At.Before(before.At.Add(time.Duration(before.WaitedMs) * time.Millisecond)) {
				t.Errorf("%s: %q begins before %q is over", name, words[i], words[i-1])
			}
		}
	}
	return words, p.along
}

func TestWhatHappensAlongAPlay(t *testing.T) {
	t.Parallel()
	const s, m = time.Second, time.Minute
	for name, tc := range map[string]struct {
		beats []beat
		from  time.Duration
		end   time.Duration
		want  []string
		waits int64
		ms    int64
	}{
		"the wait for the first picture is the start's": {
			beats: []beat{{2 * s, 0, StateBuffering}, {4 * s, 0, StatePlaying}, {10 * s, 10 * s, StatePlaying}},
			want:  []string{"start 6000ms at 0s"},
		},
		"starting where it was left is no jump": {
			from: 40 * m, beats: []beat{{2 * s, 40 * m, StatePlaying}, {10 * s, 40*m + 10*s, StatePlaying}},
			want: []string{"start 2000ms at 40m0s"},
		},
		"nor is a player that starts somewhere else": {
			from: 40 * m, beats: []beat{{2 * s, 20 * m, StatePlaying}, {10 * s, 20*m + 10*s, StatePlaying}},
			want: []string{"start 2000ms at 20m0s"}, // where its picture came, which is where it began
		},
		"a skip button is a jump": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StatePlaying}, {5 * s, 25 * s, StatePlaying}, {5 * s, 20 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "jump 15s to 25s", "jump 30s to 20s"},
		},
		"a report a few seconds out is not": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 4 * s, StatePlaying}, {10 * s, 20 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s"},
		},
		"nor a computer that slept": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StatePlaying}, {90 * s, 15 * s, StatePlaying}, {90 * s, 100 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s"},
		},
		"a wait where it plays counts": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {3 * s, 10 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "wait 3000ms at 10s"}, waits: 1, ms: 3000,
		},
		"a moment's doesn't": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {499 * time.Millisecond, 10 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s"},
		},
		"a jump's short wait is told and not counted": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 30 * m, StateBuffering}, {4999 * time.Millisecond, 30 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "jump 10s to 30m0s", "wait 4999ms at 30m0s after jump"},
		},
		"a jump's long one counts": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 30 * m, StateBuffering}, {5 * s, 30 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "jump 10s to 30m0s", "wait 5000ms at 30m0s after jump"}, waits: 1, ms: 5000,
		},
		"jumping on while waiting is one wait, at the last landing": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {s, 30 * m, StateBuffering}, {s, 60 * m, StateBuffering}, {2 * s, 60 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "jump 10s to 30m0s", "jump 30m0s to 1h0m0s", "wait 4000ms at 1h0m0s after jump"},
		},
		"stalls ended by skipping ahead count": {
			beats: []beat{{s, 0, StatePlaying},
				{10 * s, 10 * s, StateBuffering}, {4 * s, 40 * s, StatePlaying},
				{15 * s, 55 * s, StateBuffering}, {4 * s, 85 * s, StatePlaying},
				{15 * s, 100 * s, StateBuffering}, {4 * s, 130 * s, StatePlaying}},
			want: []string{"start 1000ms at 0s", "wait 4000ms at 10s", "jump 10s to 40s", "wait 4000ms at 55s", "jump 55s to 1m25s",
				"wait 4000ms at 1m40s", "jump 1m40s to 2m10s"}, waits: 3, ms: 12_000,
		},
		"a long stall jumped out of is two waits": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {10 * s, 10 * s, StateBuffering}, {10 * s, 30 * m, StateBuffering}, {3 * s, 30 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "wait 20000ms at 10s", "jump 10s to 30m0s", "wait 3000ms at 30m0s after jump"}, waits: 1, ms: 20_000,
		},
		"buffering two seconds before the jump is heard of is the jump's": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {2 * s, 30 * m, StateBuffering}, {2 * s, 30 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "jump 10s to 30m0s", "wait 4000ms at 30m0s after jump"},
		},
		"and a moment more is a wait of its own": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {2001 * time.Millisecond, 30 * m, StateBuffering}, {2 * s, 30 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "wait 2001ms at 10s", "jump 10s to 30m0s", "wait 2000ms at 30m0s after jump"}, waits: 1, ms: 2001,
		},
		"a scrub that waits all along is only jumps": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * m, StateBuffering}, {s, 20 * m, StateBuffering}, {s, 30 * m, StateBuffering}, {s, 40 * m, StateBuffering},
				{s, 50 * m, StateBuffering}, {s, 60 * m, StateBuffering}, {s, 60 * m, StatePlaying}},
			want: []string{"start 1000ms at 0s", "jump 10s to 10m0s", "jump 10m0s to 20m0s", "jump 20m0s to 30m0s", "wait 3000ms at 30m0s after jump", "jump 30m0s to 40m0s",
				"jump 40m0s to 50m0s", "jump 50m0s to 1h0m0s", "wait 3000ms at 1h0m0s after jump"},
		},
		"a change the viewer chose is no wait, however long": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, "switch"}, {s, 10 * s, StateBuffering}, {6 * s, 10 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "switch 6000ms at 10s"},
		},
		"nor when the player waits before the server hears of the change": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {s, 10 * s, "switch"}, {6 * s, 10 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "switch 7000ms at 10s"},
		},
		"a stall the viewer changes the quality for counts up to there": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}, {6 * s, 10 * s, "switch"}, {4 * s, 10 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "wait 6000ms at 10s", "switch 4000ms at 10s"}, waits: 1, ms: 6000,
		},
		"the next wait after a change is the server's": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, "switch"}, {s, 10 * s, StateBuffering}, {2 * s, 10 * s, StatePlaying}, {3 * s, 13 * s, StateBuffering}, {5 * s, 13 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "switch 2000ms at 10s", "wait 5000ms at 13s"}, waits: 1, ms: 5000,
		},
		"a change with no wait told, and one long after": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, "switch"}, {10 * s, 20 * s, StatePlaying}, {10 * s, 30 * s, StateBuffering}, {5 * s, 30 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "switch 0ms at 10s", "wait 5000ms at 30s"}, waits: 1, ms: 5000,
		},
		"one change after another": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, "switch"}, {s, 10 * s, StateBuffering}, {s, 10 * s, "switch"}, {3 * s, 10 * s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "switch 0ms at 10s", "switch 4000ms at 10s"},
		},
		"a jump while a change opens": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, "switch"}, {0, 10 * s, StateBuffering}, {4 * s, 30 * m, StateBuffering}, {4 * s, 30 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "switch 4000ms at 10s", "jump 10s to 30m0s", "wait 4000ms at 30m0s after jump"},
		},
		"a change before the first picture is the start's": {
			beats: []beat{{2 * s, 0, StateBuffering}, {s, 0, "switch"}, {4 * s, 0, StatePlaying}},
			want:  []string{"start 7000ms at 0s"},
		},
		"left just after a change": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, "switch"}, {s, 10 * s, StateBuffering}},
			end:   8 * s,
			want:  []string{"start 1000ms at 0s", "switch 8000ms at 10s"},
		},
		"long after a jump, a wait is its own": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 30 * m, StatePlaying}, {11 * s, 30*m + 11*s, StateBuffering}, {s, 30*m + 11*s, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "jump 10s to 30m0s", "wait 1000ms at 30m11s"}, waits: 1, ms: 1000,
		},
		"moving while paused is a jump": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StatePaused}, {30 * s, 50 * m, StatePaused}, {s, 50 * m, StatePlaying}},
			want:  []string{"start 1000ms at 0s", "jump 10s to 50m0s"},
		},
		"a jump leaves from inside the title": {
			beats: []beat{{s, 119 * m, StatePlaying}, {10 * s, 119*m + 55*s, StatePlaying}, {10 * s, m, StatePlaying}},
			from:  119 * m,
			want:  []string{"start 1000ms at 1h59m0s", "jump 1h59m10s to 1h59m55s", "jump 2h0m0s to 1m0s"},
		},
		"the end of the title is no jump": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 120 * m, StateStopped}},
			want:  []string{"start 1000ms at 0s"},
		},
		"left while it waited": {
			beats: []beat{{s, 0, StatePlaying}, {10 * s, 10 * s, StateBuffering}},
			end:   8 * s,
			want:  []string{"start 1000ms at 0s", "wait 8000ms at 10s"}, waits: 1, ms: 8000,
		},
		"left before it started": {
			beats: []beat{{10 * s, 0, StateBuffering}},
			end:   20 * s,
			want:  []string{"start 30000ms at 0s"},
		},
	} {
		got, a := told(t, name, tc.beats, tc.from, 2*time.Hour, tc.end)
		if !slices.Equal(got, tc.want) || a.waits != tc.waits || a.waitedMs != tc.ms {
			t.Errorf("%s: %q, %d waits of %d ms; want %q, %d of %d", name, got, a.waits, a.waitedMs, tc.want, tc.waits, tc.ms)
		}
	}
}

// A play that stops reporting while it waits ends with what it waited until
// its last report, and one too short to keep leaves no events.
func TestEventsOfPlaysThatEndByThemselves(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	ctx := t.Context()
	id, err := tr.Begin(ctx, Start{UserID: 1, UserName: "ann", RecordHistory: true, Item: movie(1, "Heat"), IP: mustAddr("192.168.1.5"), Stream: Stream{Mode: "direct"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []beat{{time.Second, 0, StatePlaying}, {10 * time.Second, 10 * time.Second, StateBuffering}, {6 * time.Second, 10 * time.Second, StateBuffering}} {
		c.add(b.after)
		if _, err := tr.Heartbeat(ctx, id, 1, 0, Report{PositionMs: b.pos.Milliseconds(), State: b.state, Stalls: -1}); err != nil {
			t.Fatal(err)
		}
	}
	c.add(Timeout + time.Minute)
	tr.reap(ctx)
	r, ok := readRow(t, conn, id)
	if !ok || r.reason != EndTimeout {
		t.Fatalf("row = %+v", r)
	}
	rows, err := tr.Group(ctx, r.groupID, 0)
	if err != nil || len(rows) != 1 || *rows[0].Waits != 1 || *rows[0].WaitedMs != 6000 || rows[0].StartupMs != nil || !rows[0].Trouble {
		t.Fatalf("the play = %+v, %v", rows, err)
	}
	events, _, err := tr.Events(ctx, rows)
	if err != nil || len(events) != 3 || events[1].Kind != PlayWaited || events[1].WaitedMs != 6000 || events[2].Kind != PlayStopped {
		t.Errorf("events = %+v, %v", events, err)
	}
	// Deleting it takes its events along.
	if _, err := tr.Delete(ctx, []int64{r.id}, nil); err != nil {
		t.Fatal(err)
	}
	tr.SetConfig(DefaultConfig())
	short, err := tr.Begin(ctx, Start{UserID: 1, UserName: "ann", RecordHistory: true, Item: movie(1, "Heat"), IP: mustAddr("192.168.1.5"), Stream: Stream{Mode: "direct"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []beat{{time.Second, 0, StatePlaying}, {10 * time.Second, time.Hour, StatePlaying}, {time.Second, time.Hour, StateStopped}} {
		c.add(b.after)
		if _, err := tr.Heartbeat(ctx, short, 1, 0, Report{PositionMs: b.pos.Milliseconds(), State: b.state, Stalls: -1}); err != nil {
			t.Fatal(err)
		}
	}
	var left int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM play_events`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d events are left of plays that are gone (%v)", left, err)
	}
}

// begin starts a play and shows its first picture.
func begin(t *testing.T, tr *Tracker, c *clock, s Stream) string {
	t.Helper()
	id, err := tr.Begin(t.Context(), Start{UserID: 1, UserName: "ann", RecordHistory: true, Item: movie(1, "Heat"), IP: mustAddr("192.168.1.5"), Stream: s, DurationMs: (4 * time.Hour).Milliseconds()})
	if err != nil {
		t.Fatal(err)
	}
	report(t, t.Context(), tr, c, id, beat{time.Second, 0, StatePlaying})
	return id
}

func report(t *testing.T, ctx context.Context, tr *Tracker, c *clock, id string, beats ...beat) {
	t.Helper()
	for _, b := range beats {
		c.add(b.after)
		if _, err := tr.Heartbeat(ctx, id, 1, 0, Report{PositionMs: b.pos.Milliseconds(), State: b.state, Stalls: -1}); err != nil {
			t.Fatal(err)
		}
	}
}

// kept is a finished play and the kinds of what happened along it.
func kept(t *testing.T, tr *Tracker, conn *sql.DB, id string) (HistoryRow, []string) {
	t.Helper()
	r, ok := readRow(t, conn, id)
	if !ok {
		t.Fatal("the play isn't in history")
	}
	rows, err := tr.Group(t.Context(), r.groupID, 0)
	if err != nil {
		t.Fatal(err)
	}
	events, _, err := tr.Events(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, e.Kind)
	}
	return rows[0], kinds
}

// What happens along a play is kept though the request that told of it is
// gone, or the database wouldn't take it then.
func TestEventsOutliveAFailedWrite(t *testing.T) {
	t.Parallel()
	const s = time.Second
	tr, c, conn := newTracker(t, noMin())
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	id := begin(t, tr, c, Stream{Mode: "direct"})
	report(t, gone, tr, c, id, beat{10 * s, 10 * s, StateBuffering}, beat{6 * s, 10 * s, StatePlaying})
	saved := func(when string, want int) {
		t.Helper()
		var n int
		if err := conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM play_events`).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d events, %v; want %d", when, n, err, want)
		}
	}
	saved("told by a request that is gone", 1)
	again := refuse(t, conn, "INSERT ON play_events")
	report(t, t.Context(), tr, c, id, beat{10 * s, 20 * s, StateBuffering}, beat{4 * s, 20 * s, StatePlaying})
	saved("while they can't be saved", 1)
	again()
	report(t, t.Context(), tr, c, id, beat{30 * s, 50 * s, StatePlaying})
	saved("once they can", 2)
	// And so has the last write a play gets.
	again = refuse(t, conn, "INSERT ON play_events")
	report(t, t.Context(), tr, c, id, beat{10 * s, 60 * s, StateBuffering}, beat{3 * s, 60 * s, StatePlaying})
	again()
	report(t, gone, tr, c, id, beat{s, 61 * s, StateStopped})
	if r, kinds := kept(t, tr, conn, id); *r.Waits != 3 || *r.WaitedMs != 13_000 || !slices.Equal(kinds, []string{"start", "wait", "wait", "wait", "stop"}) {
		t.Errorf("the play has %d waits of %d ms, and events %q", *r.Waits, *r.WaitedMs, kinds)
	}
}

// refuse makes the database refuse one kind of write, until the function it
// returns is called.
func refuse(t *testing.T, conn *sql.DB, write string) (again func()) {
	t.Helper()
	exec := func(q string) {
		t.Helper()
		if _, err := conn.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TRIGGER full BEFORE ` + write + ` BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	return func() { t.Helper(); exec(`DROP TRIGGER full`) }
}

// written says that something was logged.
type written chan struct{}

func (w written) Write(b []byte) (int, error) { w <- struct{}{}; return len(b), nil }

// alone keeps every sitting apart.
func alone() Config {
	cfg := noMin()
	cfg.Group = false
	return cfg
}

// running runs a tracker as the server does once it is up, and returns what
// stops it.
func running(t *testing.T, tr *Tracker) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { tr.watch(ctx); close(done) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

// restarted is a tracker on the same database, as after a restart, that has
// closed what the last one left open.
func restarted(t *testing.T, conn *sql.DB, c *clock) *Tracker {
	t.Helper()
	tr := New(conn, nil, quiet(), Options{Config: alone(), Location: time.UTC, Now: c.now})
	if err := tr.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	return tr
}

// The end of a play the database doesn't take is written once it does, off
// the request that ended it. One it never takes is closed at the next start,
// not known to have waited or not.
func TestAPlaysEndIsTriedAgain(t *testing.T) {
	t.Parallel()
	const s = time.Second
	tr, c, conn := newTracker(t, alone())
	tr.pause = 10 * time.Millisecond
	gaveUp := make(written, 1)
	tr.log = slog.New(slog.NewTextHandler(gaveUp, &slog.HandlerOptions{Level: slog.LevelError}))
	running(t, tr)
	play := func() string {
		t.Helper()
		id := begin(t, tr, c, Stream{Mode: "direct"})
		report(t, t.Context(), tr, c, id, beat{10 * s, 10 * s, StateBuffering}, beat{6 * s, 10 * s, StatePlaying}, beat{10 * s, 20 * s, StateStopped})
		return id
	}
	left := func() (n int) {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return len(tr.unfinished)
	}
	closed := func(id string) bool { r, _ := readRow(t, conn, id); return r.stopped.Valid }

	again := refuse(t, conn, "UPDATE OF stopped_at ON plays")
	id := play()
	if closed(id) || left() != 1 {
		t.Fatalf("a play the database refused is closed, or forgotten (%d left)", left())
	}
	again()
	for deadline := time.Now().Add(20 * time.Second); !closed(id); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still not finished")
		}
	}
	if r, kinds := kept(t, tr, conn, id); r.EndReason != EndStopped || !r.StoppedAt.Equal(c.now()) || r.Waits == nil || *r.Waits != 1 || *r.WaitedMs != 6000 || !slices.Equal(kinds, []string{"start", "wait", "stop"}) {
		t.Errorf("tried again: %+v, and events %q", r, kinds)
	}

	c.add(time.Hour)
	again = refuse(t, conn, "UPDATE OF stopped_at ON plays")
	id = play()
	select {
	case <-gaveUp:
	case <-time.After(20 * time.Second):
		t.Fatal("still trying")
	}
	again()
	if closed(id) || left() != 0 {
		t.Fatal("a play given up is closed, or still to be tried")
	}
	// It had waited 6 s, but how much more nobody can say.
	if r, _ := kept(t, restarted(t, conn, c), conn, id); r.EndReason != EndTimeout || r.Waits != nil || r.WaitedMs != nil || r.StartupMs != nil || r.Trouble {
		t.Errorf("never finished: %+v", r)
	}
}

// A server that stops in order writes what its plays have done since their
// last write, jumps included, and how they waited. A crash loses that.
func TestWhatAStopAndACrashLeave(t *testing.T) {
	t.Parallel()
	const s, m = time.Second, time.Minute
	for name, crash := range map[string]bool{"a stop": false, "a crash": true} {
		tr, c, conn := newTracker(t, alone())
		stop := func() {}
		if !crash {
			stop = running(t, tr)
		}
		id := begin(t, tr, c, Stream{Mode: "direct"})
		report(t, t.Context(), tr, c, id, beat{10 * s, 10 * s, StateBuffering}, beat{2 * s, 10 * s, StatePlaying}, // written
			beat{5 * s, 40 * m, StatePlaying}, beat{5 * s, 80 * m, StatePlaying}) // not yet
		// And one whose end the database hasn't taken so far.
		again := refuse(t, conn, "UPDATE OF stopped_at ON plays")
		ended := begin(t, tr, c, Stream{Mode: "direct"})
		report(t, t.Context(), tr, c, ended, beat{s, 80 * m, StateStopped})
		again()
		stop()
		c.add(m)
		after := restarted(t, conn, c)
		r, kinds := kept(t, after, conn, id)
		want := []string{"start", "wait", "jump", "jump", "stop"}
		if crash {
			want = []string{"start", "wait", "stop"}
		}
		if (r.Waits == nil) != crash || !crash && (*r.Waits != 1 || *r.WaitedMs != 2000) || !slices.Equal(kinds, want) {
			t.Errorf("%s left %+v, and events %q; want %q", name, r.Waited, kinds, want)
		}
		if r, _ := kept(t, after, conn, ended); (r.Waits == nil) != crash || (r.EndReason == EndStopped) == crash {
			t.Errorf("%s left the play that had ended as %+v (%s)", name, r.Waited, r.EndReason)
		}
	}
}

// Whatever a player reports, events are numbered in the order they happened,
// so that is the order to read them in: a machine's clock can be put back.
func TestEventsAreKeptInTheOrderTheyHappen(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(9, 10)) //nolint:gosec // G404: a fixed seed, so every run plays the same
	states := []string{StatePlaying, StatePlaying, StateBuffering, StateBuffering, StatePaused, "switch"}
	for i := range 3000 {
		beats := []beat{{time.Second, 0, StatePlaying}}
		for range 30 {
			beats = append(beats, beat{time.Duration(r.IntN(13_000)) * time.Millisecond, time.Duration(r.IntN(4)) * 20 * time.Minute, states[r.IntN(len(states))]})
		}
		told(t, fmt.Sprint("play ", i), beats, 0, 2*time.Hour, 0) // checks it
	}

	tr, c, conn := newTracker(t, noMin())
	id := begin(t, tr, c, Stream{Mode: "direct"})
	report(t, t.Context(), tr, c, id, beat{10 * time.Second, time.Hour, StatePlaying}, beat{time.Second, time.Hour, StateBuffering}, beat{10 * time.Second, time.Hour, StatePlaying}, beat{time.Second, time.Hour, StateStopped})
	if _, err := conn.ExecContext(t.Context(), `UPDATE play_events SET at = '2026-01-01T00:00:00.000Z' WHERE kind = 'wait'`); err != nil {
		t.Fatal(err)
	}
	if _, kinds := kept(t, tr, conn, id); !slices.Equal(kinds, []string{"start", "jump", "wait", "stop"}) {
		t.Errorf("with the clock put back in between, events are %q", kinds)
	}
}

// A play is saved every half minute, and at once when it stops or starts or
// has waited: not each time the viewer moves along it.
func TestSeekingIsNotSavedEachTime(t *testing.T) {
	t.Parallel()
	const s = time.Second
	tr, c, conn := newTracker(t, noMin())
	ch, cancel := tr.bus.Subscribe()
	defer cancel()
	for _, q := range []string{`CREATE TABLE saves (n INTEGER)`, `CREATE TRIGGER saved AFTER UPDATE ON plays BEGIN INSERT INTO saves VALUES (1); END`} {
		if _, err := conn.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	id := begin(t, tr, c, Stream{Mode: "direct"})
	during := func(beats int, next func(i int) beat) (saves, told int) {
		t.Helper()
		if _, err := conn.ExecContext(t.Context(), `DELETE FROM saves`); err != nil {
			t.Fatal(err)
		}
		for len(ch) > 0 {
			<-ch
		}
		for i := range beats {
			report(t, t.Context(), tr, c, id, next(i))
		}
		if err := conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM saves`).Scan(&saves); err != nil {
			t.Fatal(err)
		}
		return saves, len(ch)
	}
	pos := time.Duration(0)
	if saves, _ := during(360, func(int) beat { pos += 10 * s; return beat{10 * s, pos, StatePlaying} }); saves != 120 {
		t.Errorf("an hour of playing was saved %d times", saves)
	}
	seek := func(i int) beat { return beat{s, time.Duration(i%2+1) * 90 * time.Minute, StatePlaying} }
	if saves, told := during(60, seek); saves != 2 || told != 12 {
		t.Errorf("a minute of seeking was saved %d times and told of %d", saves, told)
	}
	// Past the events a play keeps, too.
	during(600, seek)
	if saves, told := during(60, seek); saves != 2 || told != 12 {
		t.Errorf("a minute of seeking later was saved %d times and told of %d", saves, told)
	}
	var events int
	if err := conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM play_events`).Scan(&events); err != nil || events != MaxPlayEvents+1 {
		t.Errorf("%d events were kept (%v), want %d and one more", events, err, MaxPlayEvents)
	}
}

// Automatic changes the quality by itself: what that makes the viewer wait
// counts. What they pick while it does is theirs.
func TestAutomaticsOwnChangeIsAWait(t *testing.T) {
	t.Parallel()
	const s = time.Second
	tr, c, conn := newTracker(t, noMin())
	auto := Stream{Mode: "direct", Quality: "auto", Step: "original", Choice: Choice{Known: true, Quality: "auto", Audio: 1}}
	id := begin(t, tr, c, auto)
	report(t, t.Context(), tr, c, id, beat{10 * s, 10 * s, StatePlaying})
	auto.Mode, auto.Step = "transcode", "720"
	if err := tr.Continue(t.Context(), id, 1, 0, auto, (4 * time.Hour).Milliseconds(), 0); err != nil {
		t.Fatal(err)
	}
	report(t, t.Context(), tr, c, id, beat{0, 10 * s, StateBuffering}, beat{6 * s, 10 * s, StatePlaying}, beat{20 * s, 30 * s, StatePlaying})
	auto.Choice.Quality = "720"
	if err := tr.Continue(t.Context(), id, 1, 0, auto, (4 * time.Hour).Milliseconds(), 0); err != nil {
		t.Fatal(err)
	}
	report(t, t.Context(), tr, c, id, beat{0, 30 * s, StateBuffering}, beat{7 * s, 30 * s, StatePlaying}, beat{s, 31 * s, StateStopped})
	if r, kinds := kept(t, tr, conn, id); *r.Waits != 1 || *r.WaitedMs != 6000 || !slices.Equal(kinds, []string{"start", "wait", "switch", "stop"}) {
		t.Errorf("%d waits of %d ms, and events %q", *r.Waits, *r.WaitedMs, kinds)
	}
}

// A running play is in trouble when the database will say that it was.
func TestTroubleIsOneRule(t *testing.T) {
	t.Parallel()
	_, _, conn := newTracker(t, noMin())
	edge := troubleWaited.Milliseconds()
	yes := 0
	for waits := range int64(troubleWaits + 2) {
		for _, ms := range []int64{0, 1, edge - 1, edge, edge + 1} {
			var kept bool
			if err := conn.QueryRowContext(t.Context(), "SELECT "+troubled("n", "ms")+" FROM (SELECT ? AS n, ? AS ms)", waits, ms).Scan(&kept); err != nil {
				t.Fatal(err)
			}
			if a := (&along{waits: waits, waitedMs: ms}); a.inTrouble() != kept {
				t.Errorf("%d waits of %d ms are trouble: %v running, %v kept", waits, ms, a.inTrouble(), kept)
			}
			if kept {
				yes++
			}
		}
	}
	if yes == 0 {
		t.Error("nothing is trouble")
	}
}
