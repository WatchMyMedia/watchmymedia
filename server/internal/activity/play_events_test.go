package activity

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// along runs a play's reports through follow, as Heartbeat does, and tells
// what happened as short words.
type beat struct {
	after time.Duration
	pos   time.Duration
	state string
}

func told(beats []beat, from, duration time.Duration, end time.Duration) (words []string, a along) {
	now := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	p := &live{state: StateBuffering, stateAt: now, pos: from.Milliseconds(), durationMs: duration.Milliseconds(), along: along{waitFrom: now, waitPos: from.Milliseconds()}}
	say := func(events []PlayEvent) {
		for _, e := range events {
			at := time.Duration(e.PositionMs) * time.Millisecond
			switch {
			case e.ToMs != nil:
				words = append(words, fmt.Sprintf("%s %v to %v", e.Kind, at, time.Duration(*e.ToMs)*time.Millisecond))
			case e.AfterJumpMs != nil:
				words = append(words, fmt.Sprintf("%s %dms at %v after jump", e.Kind, e.WaitedMs, at))
			default:
				words = append(words, fmt.Sprintf("%s %dms at %v", e.Kind, e.WaitedMs, at))
			}
		}
	}
	for _, b := range beats {
		now = now.Add(b.after)
		_, happened := p.apply(now, Report{PositionMs: b.pos.Milliseconds(), State: b.state, Stalls: -1})
		say(happened)
	}
	say(p.along.endWait(now.Add(end)))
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
			want: []string{"start 2000ms at 40m0s"},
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
		got, a := told(tc.beats, tc.from, 2*time.Hour, tc.end)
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
	events, err := tr.Events(ctx, rows)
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
