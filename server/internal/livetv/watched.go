package livetv

import (
	"time"

	"watchmymedia/server/internal/activity"
)

// viewing is one person's watching of one channel, which may take several
// sessions: a new quality, or a player that starts the channel again, goes
// on with it. It is what a channel's total for the day is counted from, and
// says nothing of who it was; it is forgotten soon after it ends.
type viewing struct {
	last time.Time // when it was last heard of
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

// viewingLocked is a sign-in's viewing of a channel: the one it had if that
// was heard of within terminalRetention, else a new one. The caller holds
// m.mu.
func (m *Sessions) viewingLocked(signIn, channel string, now time.Time) *viewing {
	for k, v := range m.viewings {
		if now.Sub(v.last) > terminalRetention {
			delete(m.viewings, k)
		}
	}
	k := viewingKey{signIn, channel}
	v := m.viewings[k]
	if v == nil {
		v = &viewing{}
		m.viewings[k] = v
	}
	v.last = now
	return v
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
		s.watchedTo = at
	}
}

// watchedLocked adds the time s has played since it was last asked to its
// viewing, and has it counted once the viewing is long enough. goesOn is
// false when s is paused or over from now on. The caller holds m.mu.
func (m *Sessions) watchedLocked(s *session, now time.Time, goesOn bool) {
	v := s.viewing
	if v == nil {
		return
	}
	if !s.watchedTo.IsZero() && now.After(s.watchedTo) {
		v.held += now.Sub(s.watchedTo)
	}
	s.watchedTo = time.Time{}
	if goesOn {
		s.watchedTo = now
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
// until it was last heard from. The caller holds m.mu.
func (m *Sessions) overLocked(s *session) {
	if s.view.State != "failed" {
		s.view.State = "stopped"
	}
	s.endedAt = time.Now()
	until := s.endedAt
	if s.view.Reason == "lease_expired" {
		until = s.view.LastSeenAt
	}
	m.watchedLocked(s, until, false)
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
