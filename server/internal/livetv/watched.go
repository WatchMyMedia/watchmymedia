package livetv

import (
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/livetv/hdhomerun"
)

// quietAfter is the most a report adds to a viewing, twice what players
// report at, as for a play: a player that went quiet wasn't seen to play.
const quietAfter = 20 * time.Second

// viewing is one person's watching of one channel, which may take several
// sessions: a new quality, or a player that starts the channel again, goes
// on with it. It is what a channel's total for the day is counted from, and
// says nothing of who it was; it is forgotten soon after it ends.
type viewing struct {
	last time.Time // when it was last heard of
	// sessions are those of it that aren't over, and playing those of them
	// that play now. Two at once, as while one quality takes over from
	// another, are watched once: they share to, up to when the time it
	// played has been added.
	sessions, playing int
	to                time.Time
	// held is time watched and not counted: a viewing has to be MinPlay
	// long before any of it is, so a channel passed over never shows.
	held    time.Duration
	counted bool
	// refused is when every tuner was last in use for it, so trying again
	// and again is one time.
	refused time.Time
}

// viewingKey is a sign-in, which is a person on a device, and a channel.
type viewingKey struct{ signIn, channel string }

// viewingLocked is a sign-in's viewing of a channel: the one it has or had
// if that was heard of within terminalRetention, else a new one. The caller
// holds m.mu.
func (m *Sessions) viewingLocked(signIn, channel string, now time.Time) *viewing {
	m.forgetLocked(now)
	k := viewingKey{signIn, channel}
	v := m.viewings[k]
	if v == nil {
		v = &viewing{}
		m.viewings[k] = v
	}
	v.last = now
	return v
}

// forgetLocked drops the viewings that have been over for terminalRetention.
// The caller holds m.mu.
func (m *Sessions) forgetLocked(now time.Time) {
	for k, v := range m.viewings {
		if v.sessions == 0 && now.Sub(v.last) > terminalRetention {
			delete(m.viewings, k)
		}
	}
}

// counts says whether what a session plays is somebody watching: not the
// outputs an Automatic session or several viewers are fed from, and not
// someone whose history isn't recorded.
func (m *Sessions) counts(s *session) bool {
	return m.opts.Count != nil && !s.producer && s.parentID == "" && !s.owner.Unrecorded
}

// playingNowLocked marks s as playing from at. The caller holds m.mu.
func (m *Sessions) playingNowLocked(s *session, at time.Time) {
	s.view.State, s.view.ReadyAt = "playing", &at
	close(s.ready)
	if m.counts(s) {
		s.viewing = m.viewingLocked(s.owner.SignInID, s.view.Channel.ID, at)
		s.viewing.sessions++
		m.watchedLocked(s, at, !s.view.Paused)
	}
}

// watchedLocked adds the time s has played until now to its viewing, and has
// it counted once the viewing is long enough. goesOn is whether s plays from
// now on: false when it is paused or over. The caller holds m.mu.
func (m *Sessions) watchedLocked(s *session, now time.Time, goesOn bool) {
	v := s.viewing
	if v == nil {
		return
	}
	if now.After(v.to) && (s.watching || v.playing == 0) {
		if s.watching {
			v.held += min(now.Sub(v.to), quietAfter)
		}
		v.to = now
	}
	if goesOn != s.watching {
		s.watching = goesOn
		if goesOn {
			v.playing++
		} else {
			v.playing--
		}
	}
	if now.After(v.last) {
		v.last = now
	}
	if v.held == 0 || !v.counted && m.opts.MinPlay != nil && v.held < m.opts.MinPlay() {
		return
	}
	n := liveCount(s.view.Channel, now)
	n.Watched, n.Viewing = v.held, !v.counted
	v.held, v.counted = 0, true
	m.opts.Count(n)
}

// overLocked marks s as over. A session whose player went quiet was watched
// until it was last heard from, and one that never played because every tuner
// was in use was refused. The caller holds m.mu.
func (m *Sessions) overLocked(s *session, now time.Time) {
	if s.view.State != "failed" {
		s.view.State = "stopped"
	}
	s.endedAt = now
	if s.viewing == nil {
		if s.view.Reason == string(hdhomerun.Busy) && m.counts(s) {
			m.refusedLocked(s.owner, s.view.Channel, now)
		}
		return
	}
	until := now
	if s.view.Reason == "lease_expired" {
		until = s.view.LastSeenAt
	}
	m.watchedLocked(s, until, false)
	s.viewing.sessions--
	s.viewing = nil
}

// Refused counts a channel that owner chose and that didn't start because
// every tuner was in use.
func (m *Sessions) Refused(owner Owner, channel Channel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refusedLocked(owner, channel, time.Now())
}

func (m *Sessions) refusedLocked(owner Owner, channel Channel, now time.Time) {
	if m.opts.Count == nil || owner.Unrecorded {
		return
	}
	v := m.viewingLocked(owner.SignInID, channel.ID, now)
	again := !v.refused.IsZero() && now.Sub(v.refused) <= terminalRetention
	v.refused = now
	if again {
		return
	}
	n := liveCount(channel, now)
	n.Refused = true
	m.opts.Count(n)
}

func liveCount(c Channel, at time.Time) activity.LiveCount {
	return activity.LiveCount{ChannelID: c.ID, Number: c.Number, Name: c.Name, At: at}
}
