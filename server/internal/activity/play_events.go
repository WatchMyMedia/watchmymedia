package activity

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"watchmymedia/server/internal/db"
)

// What happened along a play: where it jumped and where the player waited
// for the server, told from its reports. They are kept with the play, and
// its waits are what says whether it had trouble.

// The kinds of a play's events.
const (
	// PlayStarted is, on the bus, the wait for the first picture.
	PlayStarted = "start"
	PlayJumped  = "jump"
	PlayWaited  = "wait"
	PlayStopped = "stop"
)

const (
	// jumpAt is how far a report must be from where playing would have got
	// to for the viewer to have jumped: less than the ten seconds of a skip
	// button, more than a late report is out by.
	jumpAt = 8 * time.Second
	// afterJump is how soon after a jump a wait is the jump's.
	afterJump = 10 * time.Second
	// minWait is the shortest wait anyone would call one: players say they
	// are buffering for a moment at every joint and jump.
	minWait = 500 * time.Millisecond
	// maxPlayEvents bounds what one play keeps, so a broken player can't
	// fill the database. Its waits are counted past it.
	maxPlayEvents = 500
)

// What counts as trouble: a viewing that waited troubleWaited in all, or
// troubleWaits times. The start is no wait, and one straight after a jump
// counts only from jumpWait: a shorter one is what a jump costs.
const (
	troubleWaits  = 3
	troubleWaited = 5 * time.Second
	jumpWait      = 5 * time.Second
)

// troubled is the condition, for a play's or a viewing's count of waits and
// their length, that it had trouble. The first term is the one the index
// of plays that waited is kept by.
func troubled(waits, waitedMs string) string {
	return fmt.Sprintf("(%[1]s > 0 AND (%[1]s >= %[2]d OR %[3]s >= %[4]d))", waits, troubleWaits, waitedMs, troubleWaited.Milliseconds())
}

// playTroubled and viewingTroubled are that for a play (p) by itself, and for
// the viewing whose newest play it is.
var (
	playTroubled    = troubled("p.waits", "p.waited_ms")
	viewingTroubled = troubled("p.group_waits", "p.group_waited_ms")
)

// PlayEvent is one thing that happened along a play.
type PlayEvent struct {
	PlayID      int64     `json:"playId" doc:"The sitting it belongs to: an item's id."`
	Kind        string    `json:"kind" doc:"start, jump, wait or stop."`
	At          time.Time `json:"at"`
	PositionMs  int64     `json:"positionMs" doc:"Where in the title: for a jump, where it left."`
	ToMs        *int64    `json:"toMs,omitempty" required:"false" doc:"Where a jump landed."`
	WaitedMs    int64     `json:"waitedMs,omitempty" required:"false" doc:"How long a wait lasted."`
	AfterJumpMs *int64    `json:"afterJumpMs,omitempty" required:"false" doc:"For a wait straight after a jump, where that landed; absent for any other."`
	Counted     bool      `json:"counted,omitempty" required:"false" doc:"The wait is one of the viewing's waits and waitedMs. A short one straight after a jump isn't."`
	// n is its place among the play's kept events, from 1; 0 when the play
	// has as many as it keeps.
	n int
}

// Waited is how much a play, or a viewing across its sittings, waited.
type Waited struct {
	Waits     *int64 `json:"waits,omitempty" required:"false" doc:"How many times it waited for the server; not the start, nor a short wait straight after a jump. Absent for a play from before this was kept, as are the next two."`
	WaitedMs  *int64 `json:"waitedMs,omitempty" required:"false" doc:"How long those waits lasted together."`
	StartupMs *int64 `json:"startupMs,omitempty" required:"false" doc:"From asking to play to the first picture, as the player measured it; across a viewing, its sittings' together. Absent when the player didn't say."`
	Trouble   bool   `json:"trouble,omitempty" required:"false" doc:"It waited long or often enough to say so."`
}

// along follows a running play from report to report.
type along struct {
	// opened is set once the first picture has shown: the wait for it is
	// the start's.
	opened bool
	// waitFrom is when the wait under way began, zero without one, and
	// waitPos where.
	waitFrom time.Time
	waitPos  int64
	// The last jump, and where it landed.
	jumpedAt time.Time
	landed   int64
	// The waits that count, and how many events are kept.
	waits    int64
	waitedMs int64
	kept     int
}

// follow tells what happened between a play's last report and this one. It
// runs before the report is taken.
func (p *live) follow(now time.Time, r Report) []PlayEvent {
	a := &p.along
	stop := r.State == StateStopped || r.State == StateClosed
	pos := r.PositionMs
	if pos < 0 {
		pos = p.pos
	}
	var out []PlayEvent
	// Where the play can have got to by itself. One that went quiet, as on a
	// computer that slept, may have stopped anywhere on the way. A player
	// stops at the end of a title it is done with, which is no jump.
	from, to := p.pos, p.pos
	if elapsed := now.Sub(p.stateAt); p.state == StatePlaying {
		to += elapsed.Milliseconds()
		if elapsed <= 2*playInterval {
			from = to
		}
	}
	if p.reported && !stop && (pos < from-jumpAt.Milliseconds() || pos > to+jumpAt.Milliseconds()) {
		if p.durationMs > 0 {
			from = min(from, p.durationMs)
		}
		a.jumpedAt, a.landed, a.waitPos = now, pos, pos
		out = append(out, a.keep(PlayEvent{Kind: PlayJumped, At: now, PositionMs: from, ToMs: new(pos)}))
	}
	switch {
	case stop:
	case r.State != StateBuffering:
		out = append(out, a.endWait(now)...)
	case a.waitFrom.IsZero():
		a.waitFrom, a.waitPos = now, pos
	}
	return out
}

// endWait ends the wait under way, if there is one worth telling.
func (a *along) endWait(now time.Time) []PlayEvent {
	if a.waitFrom.IsZero() {
		return nil
	}
	e := PlayEvent{Kind: PlayWaited, At: a.waitFrom, PositionMs: a.waitPos, WaitedMs: now.Sub(a.waitFrom).Milliseconds()}
	a.waitFrom = time.Time{}
	if !a.opened {
		a.opened = true
		e.Kind = PlayStarted
		return []PlayEvent{e}
	}
	if e.WaitedMs < minWait.Milliseconds() {
		return nil
	}
	if !a.jumpedAt.IsZero() && e.At.Sub(a.jumpedAt) <= afterJump {
		e.AfterJumpMs = new(a.landed)
	}
	e.Counted = e.counts()
	if e.Counted {
		a.waits++
		a.waitedMs += e.WaitedMs
	}
	return []PlayEvent{a.keep(e)}
}

// counts says whether a wait counts towards trouble.
func (e PlayEvent) counts() bool {
	return e.Kind == PlayWaited && (e.AfterJumpMs == nil || e.WaitedMs >= jumpWait.Milliseconds())
}

// keep numbers an event the play keeps.
func (a *along) keep(e PlayEvent) PlayEvent {
	if a.kept < maxPlayEvents {
		a.kept++
		e.n = a.kept
	}
	return e
}

// saveEvents writes a play's new events. One that raced the play's end and
// found it dropped as too short has nothing to be kept with.
func saveEvents(ctx context.Context, x execer, row int64, events []PlayEvent) error {
	for _, e := range events {
		if e.n == 0 {
			continue
		}
		if _, err := x.ExecContext(ctx, `
			INSERT INTO play_events (play_id, n, kind, at, position_ms, to_ms, waited_ms, after_jump_ms)
			SELECT id, ?, ?, ?, ?, ?, ?, ? FROM plays WHERE id = ?
			ON CONFLICT DO NOTHING`,
			e.n, e.Kind, db.FormatTime(e.At), e.PositionMs, e.ToMs, e.WaitedMs, e.AfterJumpMs, row); err != nil {
			return err
		}
	}
	return nil
}

// Events are what happened along the sittings of a viewing (Group), in
// order, each sitting's between its start and its stop.
func (t *Tracker) Events(ctx context.Context, sittings []HistoryRow) ([]PlayEvent, error) {
	ids := make([]int64, len(sittings))
	for i, s := range sittings {
		ids[i] = s.ID
	}
	kept, err := readAll(ctx, t.db, func(rows *sql.Rows, e *PlayEvent) error {
		var at string
		if err := rows.Scan(&e.PlayID, &e.Kind, &at, &e.PositionMs, &e.ToMs, &e.WaitedMs, &e.AfterJumpMs); err != nil {
			return err
		}
		e.At, e.Counted = db.ParseTime(at), e.counts()
		return nil
	}, `
		SELECT e.play_id, e.kind, e.at, e.position_ms, e.to_ms, e.waited_ms, e.after_jump_ms
		FROM json_each(?) j CROSS JOIN play_events e ON e.play_id = j.value
		ORDER BY j.key, e.n`, jsonText(ids))
	if err != nil {
		return nil, err
	}
	out := make([]PlayEvent, 0, len(kept)+2*len(sittings))
	for _, s := range sittings {
		out = append(out, PlayEvent{PlayID: s.ID, Kind: PlayStarted, At: s.StartedAt, PositionMs: s.Detail.StartPositionMs})
		for len(kept) > 0 && kept[0].PlayID == s.ID {
			out, kept = append(out, kept[0]), kept[1:]
		}
		out = append(out, PlayEvent{PlayID: s.ID, Kind: PlayStopped, At: s.StoppedAt, PositionMs: s.PositionMs})
	}
	return out, nil
}
