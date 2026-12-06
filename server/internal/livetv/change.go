package livetv

import (
	"context"
	"errors"
	"time"

	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/upload"
)

// changeGrace is how long past the tune timeout a channel change keeps the
// channel being left when the new one plays but the player never reads it,
// so a player that goes quiet holds a second tuner only briefly.
const changeGrace = 10 * time.Second

// StartReplacing changes channel in one request (API level 42). start starts
// the new session as an ordinary start would, and replaces names the
// caller's own session being left.
//
// When that session is playing and a tuner and a conversion are both free,
// the new session starts first and the old one keeps playing, so the player
// keeps a picture while the new channel tunes. The old one ends when the
// player first reads the new one's media; if the new one plays and is never
// read, changeGrace past the tune timeout; and not at all if the new one
// fails or is stopped first, so the viewer keeps the channel they had. The
// reply names it in replacing while it plays. When nothing is free, the old
// session ends first and its tuner is released before the new one starts,
// as when a client stops one session and starts another.
//
// A viewer has at most two sessions in a change. A further change while one
// is starting ends the one starting, not the one playing. A replaces that
// names someone else's session, or one that has ended, is ignored, and a
// retry of a request already started answers as before and ends nothing.
func (m *Sessions) StartReplacing(ctx context.Context, owner Owner, replaces, requestID string, start func() (SessionView, error)) (SessionView, error) {
	if replaces == "" || owner.SignInID == "" || requestID == "" || len(requestID) > 64 {
		return start()
	}
	done, err := m.changeTurn(ctx, owner.SignInID)
	if err != nil {
		return SessionView{}, err
	}
	defer done()
	m.mu.Lock()
	_, retry := m.requests[owner.SignInID+"/"+requestID]
	m.mu.Unlock()
	if retry {
		return start()
	}
	keep, leave := m.changing(owner, replaces)
	m.end(leave)
	if keep == nil {
		return start()
	}
	if !m.overlapFree(keep) {
		m.end([]*session{keep})
		return start()
	}
	v, err := start()
	if crowded(err) {
		// A tuner or a slot filled between the check and the start.
		m.end([]*session{keep})
		return start()
	}
	if err != nil {
		return v, err
	}
	return m.overlap(v, keep), nil
}

// changing finds the session a change keeps playing while the new one
// starts, and those it ends first: of the session named, the one it is
// replacing and any replacing it, it keeps the one on the player's screen if
// that is playing, and ends the rest.
func (m *Sessions) changing(owner Owner, replaces string) (keep *session, leave []*session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	named := m.items[replaces]
	if named == nil || named.owner.SignInID != owner.SignInID || named.owner.UserID != owner.UserID ||
		named.parentID != "" || !named.endedAt.IsZero() {
		return nil, nil
	}
	keep = named
	if old := named.replacing; old != nil && playingLocked(old) && !named.changeRead {
		// The player hasn't read the named session yet, so it still shows
		// the one that session is replacing.
		keep = old
	}
	for _, s := range m.items {
		if s == keep || !s.endedAt.IsZero() || s.owner.SignInID != owner.SignInID {
			continue
		}
		if s == named || s == named.replacing || s.replacing != nil && (s.replacing == named || s.replacing == named.replacing) {
			leave = append(leave, s)
		}
	}
	if !playingLocked(keep) {
		// Still tuning, or already ending: nothing on screen to keep.
		return nil, append(leave, keep)
	}
	return keep, leave
}

// overlapFree reports whether keep can play on beside the new session: it is
// playing, and a conversion could start now without waiting for a slot. The
// start itself says whether a tuner is free.
func (m *Sessions) overlapFree(keep *session) bool {
	m.mu.Lock()
	playing := playingLocked(keep)
	m.mu.Unlock()
	return playing && m.playback.LiveSlotFree()
}

// overlap records that the new session in v replaces keep, and watches for
// the moment keep can end.
func (m *Sessions) overlap(v SessionView, keep *session) SessionView {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.items[v.ID]
	if next == nil || next == keep || m.closed {
		return v
	}
	next.replacing = keep
	next.read = make(chan struct{})
	deadline := next.view.StartedAt.Add(TuneTimeout + changeGrace)
	m.wg.Go(func() { m.awaitChange(next, keep, deadline) })
	return m.viewLocked(next, time.Now())
}

// awaitChange ends old once the player has read next, or at deadline if
// next plays and is never read. If next fails or is stopped first, or old
// ends anyway, it leaves old alone.
func (m *Sessions) awaitChange(next, old *session, deadline time.Time) {
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-next.read:
	case <-timer.C:
		m.mu.Lock()
		playing := playingLocked(next)
		m.mu.Unlock()
		if !playing {
			return
		}
	case <-next.done:
		return
	case <-old.done:
		return
	}
	m.stop(old, "replaced")
}

// end stops sessions and waits until their tuners are released.
func (m *Sessions) end(items []*session) {
	for _, s := range items {
		m.stop(s, "replaced")
	}
	for _, s := range items {
		<-s.done
		awaitSourceRelease(s)
	}
}

// playingLocked reports whether s is playing and not ending. The caller
// holds m.mu.
func playingLocked(s *session) bool {
	return s.endedAt.IsZero() && s.view.State == "playing" && s.ctx.Err() == nil
}

// crowded reports a start refused for want of a tuner, a conversion, disk
// or upload: one a change can make room for by ending the old session first.
func crowded(err error) bool {
	return errors.Is(err, hdhomerun.Busy) || errors.Is(err, playback.ErrTooManySessions) ||
		errors.Is(err, playback.ErrStorageBudget) || errors.Is(err, upload.ErrLimit)
}

// changeTurn lets one change at a time run for a sign-in, so two quick picks
// cannot both keep the same session. done gives the turn back.
type changeTurn struct {
	held  chan struct{}
	users int
}

func (m *Sessions) changeTurn(ctx context.Context, signIn string) (done func(), err error) {
	m.mu.Lock()
	if m.turns == nil {
		m.turns = map[string]*changeTurn{}
	}
	t := m.turns[signIn]
	if t == nil {
		t = &changeTurn{held: make(chan struct{}, 1)}
		m.turns[signIn] = t
	}
	t.users++
	m.mu.Unlock()
	leave := func() {
		m.mu.Lock()
		if t.users--; t.users == 0 {
			delete(m.turns, signIn)
		}
		m.mu.Unlock()
	}
	select {
	case t.held <- struct{}{}:
		return func() { <-t.held; leave() }, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}
