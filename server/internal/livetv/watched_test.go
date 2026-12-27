package livetv

import (
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/livetv/hdhomerun"
)

// counting keeps sessions without a tuner, and what they count.
type counting struct {
	*Sessions
	got []activity.LiveCount
	at  time.Time
}

func newCounting() *counting {
	c := &counting{at: time.Date(2026, 10, 29, 20, 0, 0, 0, time.UTC)}
	c.Sessions = &Sessions{viewings: map[viewingKey]*viewing{}, opts: SessionOptions{
		Count:   func(n activity.LiveCount) { c.got = append(c.got, n) },
		MinPlay: func() time.Duration { return 2 * time.Minute },
	}}
	return c
}

// plays is a session of channel that has just started playing.
func (c *counting) plays(signIn, channel string) *session {
	s := &session{owner: Owner{SignInID: signIn}, ready: make(chan struct{})}
	s.view = SessionView{Channel: Channel{ID: channel, Number: "7.1", Name: "Harbor 7"}, State: "starting", LastSeenAt: c.at}
	c.playingNowLocked(s, c.at)
	return s
}

// beats has s report every ten seconds for as long as d.
func (c *counting) beats(s *session, d time.Duration, paused bool) {
	for ; d > 0; d -= 10 * time.Second {
		c.at = c.at.Add(10 * time.Second)
		c.heardLocked(s, c.at, paused, false)
	}
}

// ends stops s now, or at its last report when its player went quiet.
func (c *counting) ends(s *session, reason string) {
	s.view.Reason = reason
	until := c.at
	if reason == "lease_expired" {
		until = s.view.LastSeenAt
	}
	c.watchedLocked(s, until, false)
}

// totals adds up what was counted, and clears it.
func (c *counting) totals() (viewings, refused int, watched time.Duration) {
	for _, n := range c.got {
		if n.Viewing {
			viewings++
		}
		if n.Refused {
			refused++
		}
		watched += n.Watched
	}
	c.got = nil
	return viewings, refused, watched
}

func (c *counting) want(t *testing.T, what string, viewings int, watched time.Duration) {
	t.Helper()
	if v, r, w := c.totals(); v != viewings || r != 0 || w != watched {
		t.Errorf("%s: %d viewings of %v and %d refused, want %d of %v", what, v, w, r, viewings, watched)
	}
}

func TestAViewingCountsOnceItIsLongEnough(t *testing.T) {
	c := newCounting()
	s := c.plays("tv", "seven")
	c.beats(s, 110*time.Second, false)
	c.want(t, "just under two minutes", 0, 0)
	c.beats(s, 10*time.Second, false)
	c.want(t, "two minutes", 1, 2*time.Minute)
	c.beats(s, 10*time.Minute, false)
	c.want(t, "the ten after", 0, 10*time.Minute)
	c.at = c.at.Add(4 * time.Second)
	c.ends(s, "stopped")
	c.want(t, "the rest, as it stops", 0, 4*time.Second)

	passing := c.plays("tv", "nine")
	c.beats(passing, time.Minute, false)
	c.ends(passing, "replaced")
	c.want(t, "a channel passed over", 0, 0)
}

func TestPausedAndQuietTimeIsNotWatched(t *testing.T) {
	c := newCounting()
	s := c.plays("tv", "seven")
	c.beats(s, 3*time.Minute, false)
	c.beats(s, 4*time.Minute, true)
	c.beats(s, time.Minute, false)
	// The report that pauses says it played until then; the one that plays
	// again says nothing of the ten seconds before it.
	c.want(t, "three minutes, a pause, one more", 1, 4*time.Minute)
	c.at = c.at.Add(Lease + 5*time.Second)
	c.ends(s, "lease_expired")
	c.want(t, "a player that went quiet", 0, 0)
}

func TestAnotherSessionGoesOnWithTheSameViewing(t *testing.T) {
	c := newCounting()
	s := c.plays("tv", "seven")
	c.beats(s, time.Minute, false)
	c.ends(s, "stopped")
	c.at = c.at.Add(20 * time.Second)
	s = c.plays("tv", "seven")
	c.beats(s, time.Minute, false)
	c.want(t, "a minute in each of two qualities", 1, 2*time.Minute)
	c.ends(s, "stopped")

	c.at = c.at.Add(terminalRetention + time.Second)
	s = c.plays("tv", "seven")
	c.beats(s, 2*time.Minute, false)
	c.want(t, "the channel again, later", 1, 2*time.Minute)
	other := c.plays("phone", "seven")
	c.beats(other, 2*time.Minute, false)
	c.want(t, "the same channel on another device", 1, 2*time.Minute)
	if len(c.viewings) != 2 {
		t.Errorf("%d viewings are remembered, want the two still going", len(c.viewings))
	}
}

func TestOnlyPeopleWhoseHistoryIsRecordedCount(t *testing.T) {
	c := newCounting()
	feed := &session{producer: true, ready: make(chan struct{})}
	child := &session{parentID: "automatic", ready: make(chan struct{})}
	private := &session{owner: Owner{SignInID: "tv", Unrecorded: true}, ready: make(chan struct{})}
	for _, s := range []*session{feed, child, private} {
		c.playingNowLocked(s, c.at)
		c.beats(s, 5*time.Minute, false)
		c.ends(s, "stopped")
	}
	c.refusedLocked(private.owner, Channel{ID: "seven"}, c.at)
	c.want(t, "what feeds others, and someone not recorded", 0, 0)
	if len(c.viewings) != 0 {
		t.Errorf("%d viewings are remembered, want none", len(c.viewings))
	}
}

func TestTryingAgainIsOneRefusal(t *testing.T) {
	c := newCounting()
	seven, nine := Channel{ID: "seven", Number: "7.1", Name: "Harbor 7"}, Channel{ID: "nine", Number: "9.1", Name: "City 9"}
	refused := func(owner Owner, ch Channel, want int) {
		t.Helper()
		c.refusedLocked(owner, ch, c.at)
		if v, r, w := c.totals(); v != 0 || r != want || w != 0 {
			t.Errorf("%s: %d refused with %d viewings of %v, want %d alone", ch.Name, r, v, w, want)
		}
	}
	tv := Owner{SignInID: "tv"}
	refused(tv, seven, 1)
	for range 4 {
		c.at = c.at.Add(time.Minute)
		refused(tv, seven, 0)
	}
	refused(tv, nine, 1)
	refused(Owner{SignInID: "phone"}, seven, 1)
	c.at = c.at.Add(terminalRetention + time.Second)
	refused(tv, seven, 1)
}

// TestSessionsCountWhatTheyPlay is the same on real sessions: each of the
// kinds a session runs as counts one viewing, and a channel started while
// every tuner is in use is refused.
func TestSessionsCountWhatTheyPlay(t *testing.T) {
	t.Parallel()
	counted := make(chan activity.LiveCount, 100)
	e := newLiveTest(t, true, 2)
	m := e.manager
	m.opts.Count = func(n activity.LiveCount) { counted <- n }
	m.opts.MinPlay = func() time.Duration { return 0 }
	v, err := m.Start(t.Context(), e.owner, e.channels[0].ID, "480", "one", "test")
	if err != nil {
		t.Fatal(err)
	}
	if v, err = m.WaitReady(t.Context(), e.owner, v.ID); err != nil || v.State != "playing" {
		t.Fatalf("ready=%+v err=%v", v, err)
	}
	if _, err := m.Heartbeat(t.Context(), e.owner, v.ID, false, false); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(e.owner, v.ID); err != nil {
		t.Fatal(err)
	}
	var got []activity.LiveCount
	for len(counted) > 0 {
		got = append(got, <-counted)
	}
	// Once for the report and once for the end.
	if len(got) != 2 || !got[0].Viewing || got[1].Viewing || got[0].Watched <= 0 || got[1].Watched <= 0 {
		t.Fatalf("counted %+v", got)
	}
	ch := e.channels[0]
	if slices.ContainsFunc(got, func(n activity.LiveCount) bool {
		return n.ChannelID != ch.ID || n.Name != ch.Name || n.Number != ch.Number || n.Refused || n.At.IsZero()
	}) {
		t.Errorf("counted %+v on %+v", got, ch)
	}

	m.fail(&session{owner: e.owner, view: SessionView{State: "starting", Channel: ch}, cancel: func() {}}, string(hdhomerun.Busy))
	if n := <-counted; !n.Refused || n.ChannelID != ch.ID || n.Viewing || n.Watched != 0 {
		t.Errorf("a session that found every tuner in use counted %+v", n)
	}
}
