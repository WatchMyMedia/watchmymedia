package livetv

import (
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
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
	return c.starts(Owner{SignInID: signIn}, channel, false)
}

func (c *counting) starts(owner Owner, channel string, paused bool) *session {
	s := &session{owner: owner, ready: make(chan struct{})}
	s.view = SessionView{Channel: Channel{ID: channel, Number: "7.1", Name: "Harbor 7"}, State: "starting", LastSeenAt: c.at, Paused: paused}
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

// ends has s over now, for reason.
func (c *counting) ends(s *session, reason string) {
	s.view.Reason = reason
	c.overLocked(s, c.at)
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

func TestSilenceCountsForTwoReportsAtMost(t *testing.T) {
	c := newCounting()
	s := c.plays("tv", "seven")
	c.beats(s, 2*time.Minute, false)
	c.want(t, "two minutes", 1, 2*time.Minute)
	c.at = c.at.Add(59 * time.Second)
	c.heardLocked(s, c.at, true, false)
	c.want(t, "a report after 59 seconds without one", 0, quietAfter)
	c.beats(s, 10*time.Second, false)
	c.want(t, "playing again", 0, 0)
	// It read its media for hours and never said it was there.
	c.at = c.at.Add(3 * time.Hour)
	s.view.LastSeenAt = c.at
	c.ends(s, "lease_expired")
	c.want(t, "hours of reading alone", 0, quietAfter)
}

func TestAPauseBeforeTheChannelIsReadyIsNotWatched(t *testing.T) {
	c := newCounting()
	s := c.starts(Owner{SignInID: "tv"}, "seven", true)
	c.beats(s, time.Minute, true)
	c.beats(s, 130*time.Second, false)
	c.want(t, "a minute paused from the start, then playing", 1, 2*time.Minute)
}

// A change of quality keeps the old session playing until the new one is
// read, and a person can have the channel in two tabs.
func TestTwoSessionsAtOnceAreWatchedOnce(t *testing.T) {
	c := newCounting()
	old := c.plays("tv", "seven")
	c.beats(old, time.Minute, false)
	c.at = c.at.Add(5 * time.Second)
	next := c.plays("tv", "seven")
	for range 6 {
		c.at = c.at.Add(5 * time.Second)
		c.heardLocked(old, c.at, false, false)
		c.at = c.at.Add(5 * time.Second)
		c.heardLocked(next, c.at, false, false)
	}
	c.want(t, "two minutes and five seconds of clock, less than two of sessions added up", 1, 125*time.Second)
	// One pausing leaves the other playing, and one ending too.
	c.at = c.at.Add(5 * time.Second)
	c.heardLocked(old, c.at, true, false)
	c.beats(next, 20*time.Second, false)
	c.ends(old, "replaced")
	c.beats(next, 20*time.Second, false)
	c.want(t, "the one left playing", 0, 45*time.Second)
	c.heardLocked(next, c.at, true, false)
	c.at = c.at.Add(time.Minute)
	c.ends(next, "stopped")
	c.want(t, "nothing playing", 0, 0)

	short := newCounting()
	a, b := short.plays("tv", "seven"), short.plays("tv", "seven")
	for range 6 {
		short.at = short.at.Add(10 * time.Second)
		short.heardLocked(a, short.at, false, false)
		short.heardLocked(b, short.at, false, false)
	}
	short.want(t, "a minute in two tabs isn't two minutes", 0, 0)
}

func TestViewingsAreForgotten(t *testing.T) {
	c := newCounting()
	s := c.plays("tv", "seven")
	c.beats(s, 2*time.Minute, false)
	c.refusedLocked(Owner{SignInID: "phone"}, Channel{ID: "nine"}, c.at)
	c.totals()
	// A session that is still there keeps its viewing, however quiet.
	c.at = c.at.Add(terminalRetention + time.Second)
	c.sweep(c.at)
	if len(c.viewings) != 1 {
		t.Fatalf("%d viewings are remembered, want the one still going", len(c.viewings))
	}
	next := c.plays("tv", "seven")
	c.beats(next, time.Minute, false)
	// Its first report is the first of the viewing since the silence.
	c.want(t, "another session of it", 0, quietAfter+50*time.Second)
	c.ends(s, "stopped")
	c.ends(next, "stopped")
	c.sweep(c.at.Add(terminalRetention))
	if len(c.viewings) != 1 {
		t.Fatal("forgotten while the person could still come back to it")
	}
	c.sweep(c.at.Add(terminalRetention + time.Second))
	if len(c.viewings) != 0 {
		t.Errorf("%d viewings are remembered after all are over", len(c.viewings))
	}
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

// A session that ends for want of a tuner is a refusal if it never played.
func TestASessionThatFindsNoTunerIsRefused(t *testing.T) {
	c := newCounting()
	busy := func(s *session) { c.ends(s, string(hdhomerun.Busy)) }
	waiting := func(owner Owner) *session {
		return &session{owner: owner, view: SessionView{Channel: Channel{ID: "seven"}, State: "starting"}, ready: make(chan struct{})}
	}
	busy(waiting(Owner{SignInID: "tv"}))
	if v, r, w := c.totals(); v != 0 || r != 1 || w != 0 {
		t.Errorf("%d viewings of %v and %d refused, want one refused", v, w, r)
	}
	busy(waiting(Owner{SignInID: "phone", Unrecorded: true}))
	child := waiting(Owner{SignInID: "tablet"})
	child.parentID = "automatic"
	busy(child)
	busy(c.plays("laptop", "seven"))
	c.want(t, "someone not recorded, an output of a session, and one that had played", 0, 0)
}

// TestSessionsCountWhatTheyPlay is the same on a real session. Those fed
// from a shared source, and Automatic, are in the recorder's tests.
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
	hdhrtest.Watch()
	if _, err := m.Heartbeat(t.Context(), e.owner, v.ID, false, false); err != nil {
		t.Fatal(err)
	}
	hdhrtest.Watch()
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
}
