package activity

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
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
	// PlaySwitched is a change of sound, subtitles or quality the viewer
	// chose, with the wait for the new stream.
	PlaySwitched = "switch"
	PlayStopped  = "stop"
	// PlaySettled is, on the bus, a stutter as the play began, which is the
	// start's and no wait.
	PlaySettled = "settle"
)

const (
	// jumpAt is how far a report must be from where playing would have got
	// to for the viewer to have jumped: less than the ten seconds of a skip
	// button, more than a late report is out by.
	jumpAt = 8 * time.Second
	// soonAfter is how soon after a jump or a switch a wait is that one's.
	soonAfter = 10 * time.Second
	// justBefore is how long a wait can have been under way when a jump or a
	// switch is heard of and still be that one's: players may say they are
	// buffering a report before they say where. One that began earlier had
	// another cause, up to there.
	justBefore = 2 * time.Second
	// minWait is the shortest wait anyone would call one: players say they
	// are buffering for a moment at every joint and jump.
	minWait = 500 * time.Millisecond
	// settling is how long after the first picture, and how near where the
	// play began, a wait is still the start settling: players stutter once
	// as they begin, and three of those would make a viewing one that had
	// trouble.
	settling = 10 * time.Second
	// settledMost is how long a play may stutter as it begins, in all, and
	// have that be its start. From there on it waited, as anywhere else: a
	// stall that long is no stutter.
	settledMost = 5 * time.Second
	// MaxPlayEvents bounds what one play tells, so a broken player can't
	// fill the database. Its waits are counted past it. The next event is
	// kept too, but only as the sign that there were more.
	MaxPlayEvents = 500
)

// What counts as trouble: a viewing that waited troubleWaited in all, or
// troubleWaits times. The start is no wait, nor is a switch the viewer
// chose, and a wait straight after a jump counts only from jumpWait: a
// shorter one is what a jump costs.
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

// inTrouble is that condition for a running play.
func (a *along) inTrouble() bool {
	return a.waits > 0 && (a.waits >= troubleWaits || a.waitedMs >= troubleWaited.Milliseconds())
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
	Kind        string    `json:"kind" doc:"start, jump, wait, switch (the viewer changed the sound, the subtitles or the quality) or stop."`
	At          time.Time `json:"at"`
	PositionMs  int64     `json:"positionMs" doc:"Where in the title: for a jump, where it left."`
	ToMs        *int64    `json:"toMs,omitempty" required:"false" doc:"Where a jump landed."`
	WaitedMs    int64     `json:"waitedMs,omitempty" required:"false" doc:"How long a wait lasted; for a switch, the wait for the new stream, absent when the player told of none."`
	AfterJumpMs *int64    `json:"afterJumpMs,omitempty" required:"false" doc:"For a wait straight after a jump, where that landed; absent for any other."`
	Counted     bool      `json:"counted,omitempty" required:"false" doc:"The wait is one of the viewing's waits and waitedMs. A short one straight after a jump isn't."`
	Cause       string    `json:"cause,omitempty" required:"false" enum:"server,connection" doc:"What a wait was down to, as far as the server could tell: server, when the stream it was making was not ahead of the viewer, or connection, when the link was slower than the stream needs. Absent when not known, as for every wait from before this was kept."`
	LinkBps     *int64    `json:"linkBps,omitempty" required:"false" doc:"For a wait, the link's speed then, in bits per second, by the player's own estimate. Absent when not known."`
	NeedsBps    *int64    `json:"needsBps,omitempty" required:"false" doc:"For a wait, what the stream needed then, in bits per second. Absent when not known."`
	// Trouble is set on a wait with which the running play has had trouble,
	// for the play's log on this server; clients aren't sent it.
	Trouble bool `json:"-"`
	// n is its place among the events the play has kept, from 1.
	n int
}

// Waited is how much a play, or a viewing across its sittings, waited.
type Waited struct {
	Waits     *int64 `json:"waits,omitempty" required:"false" doc:"How many times it waited for the server; not the start, nor for a change of sound, subtitles or quality the viewer chose, nor a short wait straight after a jump. Absent when not known, as are the next two: for a play from before this was kept, or whose end the server missed, as in a crash, and for a viewing with one among its plays, unless the others already make trouble."`
	WaitedMs  *int64 `json:"waitedMs,omitempty" required:"false" doc:"How long those waits lasted together."`
	StartupMs *int64 `json:"startupMs,omitempty" required:"false" doc:"From asking to play to the first picture, as the player measured it; across a viewing, its sittings' together. Absent when the player didn't say, in any of them."`
	Trouble   bool   `json:"trouble,omitempty" required:"false" doc:"It waited long or often enough to say so."`
	Cause     string `json:"cause,omitempty" required:"false" enum:"server,connection" doc:"What most of that waiting was down to, as far as the server could tell: server or connection. Absent when it didn't wait, and when most of it has no known cause."`
}

// along follows a running play from report to report.
type along struct {
	// opened is set once the first picture has shown: the wait for it is
	// the start's. openedAt is when it showed and openedPos where, and
	// settledMs how long the play stuttered straight after, which is the
	// start's too.
	opened    bool
	openedAt  time.Time
	openedPos int64
	settledMs int64
	// midway is set for a play taken up from a report, after the server had
	// lost it: its player was showing the picture already, so no wait is its
	// start settling.
	midway bool
	// now is what the server holds of the play at its newest report, and
	// seen what the wait under way has, from when it began.
	now, seen conditions
	// waitFrom is when the wait under way began, zero without one, and
	// waitPos where.
	waitFrom time.Time
	waitPos  int64
	// The last jump, and where it landed.
	jumpedAt time.Time
	landed   int64
	// switched is the last switch, until the wait for it is over or none
	// has come.
	switched *PlayEvent
	// The waits that count, how much of them each cause had, and how many
	// events are kept.
	waits        int64
	waitedMs     int64
	serverMs     int64
	connectionMs int64
	kept         int
	// The events not yet in the database, and those not yet on the bus.
	unsaved []PlayEvent
	untold  []PlayEvent
}

// follow takes what happened between a play's last report and this one. It
// runs before the report is taken.
func (p *live) follow(now time.Time, r Report) {
	a := &p.along
	stop := r.State == StateStopped || r.State == StateClosed
	pos := r.PositionMs
	if pos < 0 {
		pos = p.pos
	}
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
		at := a.interrupt(now, pos)
		a.settle()
		a.jumpedAt, a.landed = at, pos
		a.keep(PlayEvent{Kind: PlayJumped, At: at, PositionMs: from, ToMs: new(pos)})
	}
	switch {
	case stop:
	case r.State != StateBuffering:
		// The first picture shows where the player says it is. That is where
		// the play began: it was asked for from the top of a file whatever
		// place it resumes at, and a stream may start some seconds early.
		if !a.opened {
			a.waitPos = pos
		}
		a.endWait(now)
	case a.waitFrom.IsZero():
		a.wait(now, pos)
	}
	if s := a.switched; s != nil && now.Sub(s.At) > soonAfter && (a.waitFrom.IsZero() || !a.waitFor(s.At)) {
		a.settle()
	}
}

// changed takes a switch: the viewer chose other sound, subtitles or another
// quality at pos. Before the first picture it is part of the start.
func (a *along) changed(now time.Time, pos int64) {
	if !a.opened {
		return
	}
	at := a.interrupt(now, pos)
	a.settle()
	a.switched = &PlayEvent{Kind: PlaySwitched, At: at, PositionMs: pos}
}

// interrupt is a jump or a switch coming in the middle of a wait, if there is
// one, and says when it came. A wait that has only just begun is its own,
// from that wait's beginning. An older one ends here, and what is left of it
// is a wait at pos.
func (a *along) interrupt(now time.Time, pos int64) time.Time {
	at := now
	switch {
	case a.waitFrom.IsZero():
	case !a.opened:
		a.waitPos = pos
	case now.Sub(a.waitFrom) <= justBefore:
		at, a.waitPos = a.waitFrom, pos
	default:
		a.endWait(now)
		a.wait(now, pos)
	}
	return at
}

// wait begins a wait at pos, under the conditions the play is in.
func (a *along) wait(now time.Time, pos int64) {
	a.waitFrom, a.waitPos, a.seen = now, pos, a.now
}

// note takes what the server holds of the play at a report, before the
// report is followed.
func (a *along) note(c conditions) {
	a.now = c
	if !a.waitFrom.IsZero() {
		a.seen = a.seen.during(c)
	}
}

// waitFor says whether the wait under way is that for a jump or a switch.
func (a *along) waitFor(at time.Time) bool {
	return !at.IsZero() && a.waitFrom.Sub(at) <= soonAfter
}

// settle keeps a switch no wait was told for.
func (a *along) settle() {
	if a.switched != nil {
		a.keep(*a.switched)
		a.switched = nil
	}
}

// endWait ends the wait under way and keeps it, if there is one worth
// telling.
func (a *along) endWait(now time.Time) {
	if a.waitFrom.IsZero() {
		return
	}
	e := PlayEvent{Kind: PlayWaited, At: a.waitFrom, PositionMs: a.waitPos, WaitedMs: now.Sub(a.waitFrom).Milliseconds()}
	defer func() { a.waitFrom = time.Time{} }()
	if !a.opened {
		a.opened, a.openedAt, a.openedPos = true, now, a.waitPos
		e.Kind = PlayStarted
		a.untold = append(a.untold, e)
		return
	}
	if e.WaitedMs < minWait.Milliseconds() {
		return
	}
	if a.settles(e) {
		a.settledMs += e.WaitedMs
		e.Kind = PlaySettled
		a.untold = append(a.untold, e)
		return
	}
	if a.switched != nil && a.waitFor(a.switched.At) {
		a.switched.WaitedMs = e.WaitedMs
		a.settle()
		return
	}
	if a.waitFor(a.jumpedAt) {
		e.AfterJumpMs = new(a.landed)
	}
	e.Cause = a.seen.cause()
	if a.seen.measured() {
		e.LinkBps, e.NeedsBps = new(a.seen.linkBps), new(a.seen.needsBps)
	}
	e.Counted = e.counts()
	if e.Counted {
		a.waits++
		a.waitedMs += e.WaitedMs
		switch e.Cause {
		case CauseServer:
			a.serverMs += e.WaitedMs
		case CauseConnection:
			a.connectionMs += e.WaitedMs
		}
		e.Trouble = a.inTrouble()
	}
	a.keep(e)
}

// settles says a wait is the start settling: it began soon after the first
// picture and near where the play began, with no jump since the picture came
// and no switch of the viewer's waiting for its stream, and with it the
// start has stuttered for less than settledMost in all.
func (a *along) settles(e PlayEvent) bool {
	near := e.PositionMs - a.openedPos
	return !a.midway && !a.jumpedAt.After(a.openedAt) && a.switched == nil && e.At.Sub(a.openedAt) < settling &&
		near > -settling.Milliseconds() && near < settling.Milliseconds() && a.settledMs+e.WaitedMs < settledMost.Milliseconds()
}

// end is the play ending: one left while it waited has waited.
func (a *along) end(now time.Time) {
	a.endWait(now)
	a.settle()
}

// counts says whether a wait counts towards trouble.
func (e PlayEvent) counts() bool {
	return e.Kind == PlayWaited && (e.AfterJumpMs == nil || e.WaitedMs >= jumpWait.Milliseconds())
}

// keep numbers an event and keeps it, to be saved and told of. Past the most
// a play keeps, an event is neither. Events are kept in the order they
// happened: anything that comes while a switch waits for its stream settles
// that first.
func (a *along) keep(e PlayEvent) {
	if a.kept > MaxPlayEvents {
		return
	}
	a.kept++
	e.n = a.kept
	a.unsaved = append(a.unsaved, e)
	a.untold = append(a.untold, e)
}

// saved lets go of the events a write has put in the database.
func (a *along) saved(events []PlayEvent) {
	if len(events) > 0 {
		last := events[len(events)-1].n
		a.unsaved = slices.DeleteFunc(a.unsaved, func(e PlayEvent) bool { return e.n <= last })
	}
}

// saveEvents writes a play's new events, and leaves those that another write
// has put there first. One that raced the play's end and found it dropped as
// too short has nothing to be kept with.
func saveEvents(ctx context.Context, x execer, row int64, events []PlayEvent) error {
	for _, e := range events {
		if _, err := x.ExecContext(ctx, `
			INSERT INTO play_events (play_id, n, kind, at, position_ms, to_ms, waited_ms, after_jump_ms, cause, link_bps, needs_bps)
			SELECT id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM plays WHERE id = ?
			ON CONFLICT DO NOTHING`,
			e.n, e.Kind, db.FormatTime(e.At), e.PositionMs, e.ToMs, e.WaitedMs, e.AfterJumpMs, e.Cause, e.LinkBps, e.NeedsBps, row); err != nil {
			return err
		}
	}
	return nil
}

// Events are what happened along the sittings of a viewing (Group), oldest
// first, each sitting's between its start and its stop, and whether any of
// them had more than are kept. Within a sitting they are in the order they
// were kept, which holds even when the machine's clock was put back.
func (t *Tracker) Events(ctx context.Context, sittings []HistoryRow) (out []PlayEvent, cut bool, err error) {
	ids := make([]int64, len(sittings))
	for i, s := range sittings {
		ids[i] = s.ID
	}
	kept, err := readAll(ctx, t.db, func(rows *sql.Rows, e *PlayEvent) error {
		var at string
		if err := rows.Scan(&e.PlayID, &e.n, &e.Kind, &at, &e.PositionMs, &e.ToMs, &e.WaitedMs, &e.AfterJumpMs, &e.Cause, &e.LinkBps, &e.NeedsBps); err != nil {
			return err
		}
		e.At, e.Counted = db.ParseTime(at), e.counts()
		return nil
	}, `
		SELECT e.play_id, e.n, e.kind, e.at, e.position_ms, e.to_ms, e.waited_ms, e.after_jump_ms, e.cause, e.link_bps, e.needs_bps
		FROM json_each(?) j CROSS JOIN play_events e ON e.play_id = j.value
		ORDER BY j.key, e.n`, jsonText(ids))
	if err != nil {
		return nil, false, err
	}
	out = make([]PlayEvent, 0, len(kept)+2*len(sittings))
	for _, s := range sittings {
		out = append(out, PlayEvent{PlayID: s.ID, Kind: PlayStarted, At: s.StartedAt, PositionMs: s.Detail.StartPositionMs})
		for ; len(kept) > 0 && kept[0].PlayID == s.ID; kept = kept[1:] {
			if kept[0].n > MaxPlayEvents {
				cut = true
			} else {
				out = append(out, kept[0])
			}
		}
		out = append(out, PlayEvent{PlayID: s.ID, Kind: PlayStopped, At: s.StoppedAt, PositionMs: s.PositionMs})
	}
	return out, cut, nil
}
