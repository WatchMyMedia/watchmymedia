package activity

import (
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/playback"
)

// sitting is a play to run through the tracker: it starts, plays, waits as
// often as it says with ten seconds of playing after each, and stops.
type sitting struct {
	user    int64
	item    Item
	device  string // the device's key
	name    string // and its name; a browser's when product is the web app's
	product string
	ip      string
	stream  Stream
	// startup is what the player says its start took; 0 doesn't say.
	startup time.Duration
	// stutter is a wait three seconds in, as the play begins.
	stutter time.Duration
	plays   time.Duration
	waits   []time.Duration
	// link is the player's own estimate of its link, 0 for none.
	link int64
	from time.Duration
	// watched is how far in counts as watched to the end; 0 is nowhere.
	watched time.Duration
	// file is the media file played; 0 doesn't say.
	file int64
	// running leaves it going on.
	running bool
}

func watch(t *testing.T, tr *Tracker, c *clock, s sitting) string {
	t.Helper()
	ctx := t.Context()
	names := map[int64]string{1: "ann", 2: "bob", 4: "dee"}
	if s.ip == "" {
		s.ip = "192.168.1.20"
	}
	if s.device == "" {
		s.device = "tv-" + names[s.user]
	}
	if s.stream.Mode == "" {
		s.stream.Mode = "direct"
	}
	id, err := tr.Begin(ctx, Start{UserID: s.user, UserName: names[s.user], RecordHistory: true, Device: DeviceFrom(s.device, s.name, s.product, "", "", ""),
		IP: mustAddr(s.ip), FileID: s.file, Item: s.item, DurationMs: (2 * time.Hour).Milliseconds(), PositionMs: s.from.Milliseconds(), WatchedAtMs: s.watched.Milliseconds(), Stream: s.stream})
	if err != nil {
		t.Fatal(err)
	}
	pos := s.from
	beat := func(state string) {
		t.Helper()
		if _, err := tr.Heartbeat(ctx, id, s.user, s.file, Report{PositionMs: pos.Milliseconds(), State: state, Stalls: -1, StartupMs: s.startup.Milliseconds(), ThroughputBps: s.link}); err != nil {
			t.Fatal(err)
		}
	}
	playing := func(d time.Duration) {
		for left := d; left > 0; left -= 10 * time.Second {
			step := min(10*time.Second, left)
			c.add(step)
			pos += step
			beat(StatePlaying)
		}
	}
	c.add(time.Second)
	beat(StatePlaying)
	if s.stutter > 0 {
		playing(3 * time.Second)
		beat(StateBuffering)
		c.add(s.stutter)
		beat(StatePlaying)
	}
	playing(s.plays)
	for _, w := range s.waits {
		beat(StateBuffering)
		c.add(w)
		beat(StatePlaying)
		playing(10 * time.Second)
	}
	if !s.running {
		beat(StateStopped)
	}
	return id
}

func TestWhatAWaitIsDownTo(t *testing.T) {
	t.Parallel()
	ms := func(d time.Duration) *int64 { return new(d.Milliseconds()) }
	for name, tc := range map[string]struct {
		c    conditions
		want string
	}{
		"the player has asked for all that is made":    {conditions{making: true, lead: ms(500 * time.Millisecond)}, CauseServer},
		"and its link measures slow then too":          {conditions{making: true, lead: ms(0), linkBps: 3e6, needsBps: 8e6}, CauseServer},
		"made well ahead, over a slow link":            {conditions{making: true, lead: ms(40 * time.Second), linkBps: 3e6, needsBps: 8e6}, CauseConnection},
		"how far ahead isn't known, and it runs slow":  {conditions{making: true, speed: 0.6}, CauseServer},
		"nor is it known, and it runs fast":            {conditions{making: true, speed: 1.4, linkBps: 20e6, needsBps: 8e6}, ""},
		"a file sent as it is, over a slow link":       {conditions{linkBps: 3e6, needsBps: 8e6}, CauseConnection},
		"a file sent as it is, over a fast one":        {conditions{linkBps: 20e6, needsBps: 8e6}, ""},
		"all of the stream is made":                    {conditions{lead: ms(0), speed: 0.5}, ""},
		"nothing is known":                             {conditions{}, ""},
		"only what the stream needs is":                {conditions{needsBps: 8e6}, ""},
		"it was behind when the wait began, not after": {conditions{making: true, lead: ms(0)}.during(conditions{making: true, lead: ms(time.Minute), linkBps: 3e6, needsBps: 8e6}), CauseServer},
		"the link was slow only as it ended":           {conditions{linkBps: 20e6, needsBps: 8e6}.during(conditions{linkBps: 2e6, needsBps: 8e6}), CauseConnection},
	} {
		if got := tc.c.cause(); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// The slowest link a wait saw is the one kept.
	if c := (conditions{linkBps: 6e6, needsBps: 8e6}).during(conditions{linkBps: 2e6, needsBps: 8e6}).during(conditions{linkBps: 9e6, needsBps: 8e6}); c.linkBps != 2e6 {
		t.Errorf("a wait kept a link of %d", c.linkBps)
	}
	for name, tc := range map[string]struct {
		server, connection, waited int64
		want                       string
	}{
		"mostly the server's":      {6000, 1000, 8000, CauseServer},
		"mostly the connection's":  {1000, 6000, 8000, CauseConnection},
		"as much of each":          {3000, 3000, 6000, ""},
		"mostly of no known cause": {2000, 1000, 9000, ""},
		"as much known as not":     {4000, 0, 8000, CauseServer},
		"it didn't wait":           {0, 0, 0, ""},
	} {
		if got := mostly(tc.server, tc.connection, tc.waited); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// What the server holds at a report: a stream made to the end has nothing
// left to be late with, and the link is only what the player measured just
// now, and not under the server's own upload limit. What the server sent
// says nothing of the link.
func TestConditionsAtAReport(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	p := &live{startedAt: now.Add(-time.Minute), durationMs: (2 * time.Hour).Milliseconds(), stream: Stream{Mode: "transcode", Stream: MediaInfo{Bitrate: 8e6}}}
	for s := range int64(10) {
		p.rate.add(now.Unix()-s, 250_000) // 2 Mb/s sent
	}
	p.auto.throughput = 3e6 // said some time ago
	age := func(d time.Duration) *int64 { return new(d.Milliseconds()) }
	lead := int64(0)
	if c := p.conditions(now, Report{State: StateBuffering}, making{on: true, lead: &lead, madeTo: new(time.Hour.Milliseconds())}); c.cause() != CauseServer || c.linkBps != 0 || c.needsBps != 8e6 {
		t.Errorf("a conversion with nothing ahead: %+v", c)
	}
	if c := p.conditions(now, Report{State: StateBuffering, ThroughputBps: 3e6}, making{on: true, lead: &lead, madeTo: new(p.durationMs)}); c.making || c.cause() != CauseConnection {
		t.Errorf("made to the end of the title: %+v", c)
	}
	// A file's disk that held it back, or a player that had asked for
	// nothing, sends as little as a slow link does.
	if c := p.conditions(now, Report{State: StateBuffering}, making{}); c.linkBps != 0 || c.cause() != "" {
		t.Errorf("what was sent, or an estimate from before, is taken for the link: %+v", c)
	}
	if c := p.conditions(now, Report{State: StatePlaying, ThroughputBps: 5e6}, making{}); c.linkBps != 5e6 || c.cause() != CauseConnection {
		t.Errorf("the player's own estimate: %+v", c)
	}
	if c := p.conditions(now, Report{State: StatePlaying, ThroughputBps: 5e6, ThroughputAgeMs: age(10 * time.Second)}, making{}); c.cause() != CauseConnection {
		t.Errorf("an estimate ten seconds old: %+v", c)
	}
	if c := p.conditions(now, Report{State: StatePlaying, ThroughputBps: 5e6, ThroughputAgeMs: age(10 * time.Minute)}, making{}); c.linkBps != 0 || c.cause() != "" {
		t.Errorf("an estimate ten minutes old: %+v", c)
	}
	if c := p.conditions(now, Report{State: StateBuffering, ThroughputBps: 9e18}, making{}); c.linkBps != linkMost {
		t.Errorf("an estimate no link has: %+v", c)
	}
	p.pacedUntil = now.Add(time.Minute)
	if c := p.conditions(now, Report{State: StateBuffering, ThroughputBps: 5e6}, making{}); c.linkBps != 0 || c.cause() != "" {
		t.Errorf("under the server's own upload limit: %+v", c)
	}
	// However big the numbers a player sends, the slowest link is kept.
	if c := (conditions{linkBps: 3e6, needsBps: 8e6}).during(conditions{linkBps: 9e18, needsBps: 8e6}); c.linkBps != 3e6 || c.cause() != CauseConnection {
		t.Errorf("after an estimate no link has: %+v", c)
	}
}

// maker stands in for the session that makes a play's stream.
type fakeMaker struct {
	finished bool
	prep     playback.Preparation
	asked    int
}

func (f *fakeMaker) Finished() bool                    { return f.finished }
func (f *fakeMaker) Machine() string                   { return "den" }
func (f *fakeMaker) Progress() (float64, int64)        { return 2, 0 }
func (f *fakeMaker) Preparation() playback.Preparation { f.asked++; return f.prep }

// A play's reports read its session: a wait while the player has asked for
// all that is made is this server's, how far ahead the stream is made is
// asked only while the play waits, and the machine that made it is kept.
func TestAWaitForTheStreamBeingMade(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	ctx := t.Context()
	f := &fakeMaker{}
	tr.madeBy = func(id string) (maker, bool) { return f, id == "s1" }
	made := func(to, lead time.Duration) {
		f.prep = playback.Preparation{RequestedEndMs: new((to - lead).Milliseconds()), LeadMs: new(lead.Milliseconds())}
	}
	const length = 2 * time.Hour
	id, err := tr.Begin(ctx, Start{UserID: 1, UserName: "ann", RecordHistory: true, Device: DeviceFrom("tv", "Bedroom TV", "", "", "", ""), IP: mustAddr("192.168.1.20"),
		Item: movie(1, "Harbor Lights"), DurationMs: length.Milliseconds(), Stream: Stream{Mode: "transcode", SessionID: "s1", Stream: MediaInfo{Bitrate: 8e6}}})
	if err != nil {
		t.Fatal(err)
	}
	pos := time.Duration(0)
	beat := func(after time.Duration, state string, link int64) {
		t.Helper()
		c.add(after)
		if state == StatePlaying {
			pos += after
		}
		if _, err := tr.Heartbeat(ctx, id, 1, 0, Report{PositionMs: pos.Milliseconds(), State: state, Stalls: -1, ThroughputBps: link}); err != nil {
			t.Fatal(err)
		}
	}
	made(time.Minute, time.Minute)
	c.add(time.Second)
	if _, err := tr.Heartbeat(ctx, id, 1, 0, Report{State: StatePlaying, Stalls: -1}); err != nil {
		t.Fatal(err)
	}
	asked := f.asked
	for range 6 {
		beat(10*time.Second, StatePlaying, 0)
	}
	if f.asked != asked {
		t.Errorf("a play that didn't wait had its stream's lead read %d times", f.asked-asked)
	}
	// The player has asked for all that is made; then it is made well
	// ahead, over a slow link; then made to the end, with nothing measured.
	made(pos+time.Second, time.Second)
	beat(0, StateBuffering, 0)
	beat(6*time.Second, StatePlaying, 0)
	beat(10*time.Second, StatePlaying, 0)
	made(pos+time.Minute, time.Minute)
	beat(0, StateBuffering, 3e6)
	beat(6*time.Second, StatePlaying, 3e6)
	beat(10*time.Second, StatePlaying, 0)
	made(length, 0)
	beat(0, StateBuffering, 0)
	beat(6*time.Second, StatePlaying, 0)
	beat(10*time.Second, StatePlaying, 0)
	beat(0, StateStopped, 0)
	if f.asked == asked {
		t.Error("a play that waited never had its stream's lead read")
	}

	r, _ := kept(t, tr, conn, id)
	rows, err := tr.Group(ctx, r.GroupID, 0)
	if err != nil || rows[0].Detail == nil || rows[0].Detail.Machine != "den" {
		t.Fatalf("the machine that made it: %+v, %v", rows[0].Detail, err)
	}
	events, _, err := tr.Events(ctx, rows)
	if err != nil {
		t.Fatal(err)
	}
	var causes []string
	for _, e := range events {
		if e.Kind == PlayWaited {
			causes = append(causes, e.Cause)
		}
	}
	if !slices.Equal(causes, []string{CauseServer, CauseConnection, ""}) {
		t.Errorf("the waits were down to %q", causes)
	}
	// A third each: no cause has more than the others.
	if *r.Waits != 3 || r.Cause != "" {
		t.Errorf("the sitting: %+v", r.Waited)
	}
	if p, err := tr.Playback(ctx, PlaybackQuery{Days: 1, Server: true}); err != nil || len(p.Server.Machines) != 1 || p.Server.Machines[0] != (MachinePlays{Machine: "den", Plays: 1}) {
		t.Errorf("the machines that converted: %+v, %v", p.Server, err)
	}
}

// A wait is kept with its cause and the two rates it was told from, its
// sitting and its viewing with the cause most of their waiting had, and the
// history can be kept to one.
func TestAWaitKeepsItsCause(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	ctx := t.Context()
	wide := Stream{Mode: "direct", Stream: MediaInfo{Bitrate: 8e6}}
	slow := watch(t, tr, c, sitting{user: 1, item: movie(1, "Harbor Lights"), stream: wide, plays: time.Minute, waits: []time.Duration{4 * time.Second, 3 * time.Second}, link: 3e6})
	c.add(time.Hour)
	fast := watch(t, tr, c, sitting{user: 1, item: movie(2, "Paper Kites"), stream: wide, plays: time.Minute, waits: []time.Duration{6 * time.Second}, link: 20e6})
	c.add(time.Hour)
	// A viewing in two sittings: most of its waiting was over a slow link.
	watch(t, tr, c, sitting{user: 2, item: movie(3, "Signal Hill"), stream: wide, plays: time.Minute, waits: []time.Duration{6 * time.Second}, link: 3e6})
	c.add(time.Minute)
	again := watch(t, tr, c, sitting{user: 2, item: movie(3, "Signal Hill"), stream: wide, from: 70 * time.Second, plays: time.Minute, waits: []time.Duration{2 * time.Second}, link: 20e6})

	r, events := kept(t, tr, conn, slow)
	if r.Cause != CauseConnection || r.Viewing.Cause != CauseConnection || *r.Waits != 2 || *r.WaitedMs != 7000 {
		t.Errorf("over a slow link: %+v", r.Waited)
	}
	if !slices.Equal(events, []string{"start", "wait", "wait", "stop"}) {
		t.Errorf("events = %q", events)
	}
	rows, err := tr.Group(ctx, r.GroupID, 0)
	if err != nil {
		t.Fatal(err)
	}
	along, _, err := tr.Events(ctx, rows)
	if err != nil || along[1].Cause != CauseConnection || along[1].LinkBps == nil || *along[1].LinkBps != 3e6 || *along[1].NeedsBps != 8e6 {
		t.Errorf("the wait = %+v, %v", along[1], err)
	}
	if r, _ := kept(t, tr, conn, fast); r.Cause != "" || r.Viewing.Cause != "" || !r.Trouble {
		t.Errorf("over a fast one: %+v", r.Waited)
	}
	r, _ = kept(t, tr, conn, again)
	if rows, err := tr.Group(ctx, r.GroupID, 0); err != nil || len(rows) != 2 || rows[0].Cause != CauseConnection || rows[1].Cause != "" ||
		rows[1].Viewing.Cause != CauseConnection || *rows[1].Viewing.WaitedMs != 8000 {
		t.Errorf("the viewing in two sittings: %+v, %v", rows, err)
	}

	for name, tc := range map[string]struct {
		f    Filter
		want []string
	}{
		"the connection":             {Filter{Cause: CauseConnection}, []string{"Signal Hill", "Harbor Lights"}},
		"the connection, by sitting": {Filter{Cause: CauseConnection, Ungrouped: true}, []string{"Signal Hill", "Harbor Lights"}},
		"the connection, one person": {Filter{Cause: CauseConnection, UserID: 1}, []string{"Harbor Lights"}},
		"with trouble too":           {Filter{Cause: CauseConnection, Trouble: true, Q: "harbor"}, []string{"Harbor Lights"}},
		"this server":                {Filter{Cause: CauseServer}, nil},
	} {
		page, err := tr.History(ctx, tc.f)
		if got := titles(page); err != nil || !equal(got, tc.want) {
			t.Errorf("%s: %q, %v; want %q", name, got, err, tc.want)
		}
	}

	// A viewing with a sitting from before waits were kept doesn't say how
	// it waited, so it says no cause either.
	if _, err := conn.ExecContext(ctx, `UPDATE plays SET waits = NULL, waited_ms = NULL WHERE public_id = (
			SELECT public_id FROM plays WHERE history_item_id = (SELECT history_item_id FROM plays WHERE public_id = ?) ORDER BY id LIMIT 1)`, again); err != nil {
		t.Fatal(err)
	}
	c.add(time.Minute)
	last := watch(t, tr, c, sitting{user: 2, item: movie(3, "Signal Hill"), stream: wide, from: 140 * time.Second, plays: time.Minute, waits: []time.Duration{time.Second}, link: 3e6})
	r, _ = kept(t, tr, conn, last)
	if rows, err := tr.Group(ctx, r.GroupID, 0); err != nil || len(rows) != 3 || rows[2].Cause != CauseConnection || rows[2].Viewing.Waits != nil || rows[2].Viewing.Cause != "" {
		t.Errorf("a viewing whose waits aren't all known: %+v, %v", rows, err)
	}

	// A wait from before causes were kept has none, and no rates.
	var first int64
	if err := conn.QueryRowContext(ctx, `SELECT id FROM plays WHERE public_id = ?`, fast).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO play_events (play_id, n, kind, at, position_ms, waited_ms) VALUES (?, 9, 'wait', '2026-10-29T21:00:00.000Z', 5000, 2000)`, first); err != nil {
		t.Fatal(err)
	}
	rows, _ = tr.Group(ctx, first, 0)
	along, _, err = tr.Events(ctx, rows)
	if old := along[len(along)-2]; err != nil || old.WaitedMs != 2000 || old.Cause != "" || old.LinkBps != nil || old.NeedsBps != nil {
		t.Errorf("a wait from before = %+v, %v", old, err)
	}
}

// A stutter as a play begins is the start's: it is no wait, and it adds to
// how long the play took to start. The same wait a minute in counts.
func TestAStutterAsAPlayBegins(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	begins := watch(t, tr, c, sitting{user: 1, item: movie(1, "Harbor Lights"), startup: 1500 * time.Millisecond, stutter: 700 * time.Millisecond, plays: time.Minute})
	c.add(time.Hour)
	later := watch(t, tr, c, sitting{user: 1, item: movie(2, "Paper Kites"), startup: 1500 * time.Millisecond, plays: time.Minute, waits: []time.Duration{700 * time.Millisecond}})
	c.add(time.Hour)
	untimed := watch(t, tr, c, sitting{user: 1, item: movie(3, "Signal Hill"), stutter: 700 * time.Millisecond, plays: time.Minute})

	if r, events := kept(t, tr, conn, begins); *r.Waits != 0 || *r.WaitedMs != 0 || r.StartupMs == nil || *r.StartupMs != 2200 || !slices.Equal(events, []string{"start", "stop"}) {
		t.Errorf("as it begins: %+v, events %q", r.Waited, events)
	}
	if r, events := kept(t, tr, conn, later); *r.Waits != 1 || *r.WaitedMs != 700 || *r.StartupMs != 1500 || !slices.Equal(events, []string{"start", "wait", "stop"}) {
		t.Errorf("a minute in: %+v, events %q", r.Waited, events)
	}
	// A start the player didn't time is not known, whatever came after it.
	if r, _ := kept(t, tr, conn, untimed); *r.Waits != 0 || r.StartupMs != nil {
		t.Errorf("a start not timed: %+v", r.Waited)
	}
}

// Where a start ends: a resumed play starts where its picture came, a stall
// is no stutter, a jump's wait is the jump's, and a play taken up from a
// report has no start.
func TestWhereAStartEnds(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	ctx := t.Context()
	ch, cancel := tr.bus.Subscribe()
	defer cancel()
	type step struct {
		after, pos time.Duration
		state      string
	}
	const (
		s    = time.Second
		half = 30 * time.Minute
	)
	item := int64(0)
	run := func(start Start, steps ...step) (HistoryRow, []string) {
		t.Helper()
		item++
		start.UserID, start.UserName, start.RecordHistory, start.Item = 1, "ann", true, movie(item, "Harbor Lights")
		start.IP, start.DurationMs, start.Stream = mustAddr("192.168.1.20"), (2 * time.Hour).Milliseconds(), Stream{Mode: "direct"}
		id, err := tr.Begin(ctx, start)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range append(steps, step{0, steps[len(steps)-1].pos, StateStopped}) {
			c.add(st.after)
			if _, err := tr.Heartbeat(ctx, id, 1, 0, Report{PositionMs: st.pos.Milliseconds(), State: st.state, Stalls: -1, StartupMs: 1500}); err != nil {
				t.Fatal(err)
			}
		}
		c.add(time.Hour)
		return kept(t, tr, conn, id)
	}
	check := func(name string, r HistoryRow, waits, waitedMs, startupMs int64) {
		t.Helper()
		if *r.Waits != waits || *r.WaitedMs != waitedMs || *r.StartupMs != startupMs {
			t.Errorf("%s: %d waits of %d ms and a start of %d ms; want %d, %d and %d", name, *r.Waits, *r.WaitedMs, *r.StartupMs, waits, waitedMs, startupMs)
		}
	}

	// A file is asked for from its top wherever it is resumed.
	r, _ := run(Start{}, step{s, half, StatePlaying}, step{3 * s, half + 3*s, StatePlaying}, step{0, half + 3*s, StateBuffering},
		step{700 * time.Millisecond, half + 3*s, StatePlaying}, step{10 * s, half + 13*s, StatePlaying})
	check("resumed half an hour in", r, 0, 0, 2200)
	var settled int
	for len(ch) > 0 {
		if u, ok := (<-ch).Data.(Updated); ok {
			for _, e := range u.Along {
				if e.Kind == PlaySettled && e.WaitedMs == 700 {
					settled++
				}
			}
		}
	}
	if settled != 1 {
		t.Errorf("the start's stutter was told of %d times", settled)
	}
	// A player that reports from the top before it resumes.
	r, _ = run(Start{}, step{0, 0, StateBuffering}, step{s, half, StatePlaying}, step{3 * s, half + 3*s, StatePlaying}, step{0, half + 3*s, StateBuffering},
		step{700 * time.Millisecond, half + 3*s, StatePlaying}, step{10 * s, half + 13*s, StatePlaying})
	check("resumed after a report from the top", r, 0, 0, 2200)
	// A stream that starts some seconds before the place asked for.
	r, _ = run(Start{PositionMs: half.Milliseconds()}, step{s, half - 11*s, StatePlaying}, step{3 * s, half - 8*s, StatePlaying}, step{0, half - 8*s, StateBuffering},
		step{700 * time.Millisecond, half - 8*s, StatePlaying}, step{10 * s, half + 2*s, StatePlaying})
	check("a stream that starts early", r, 0, 0, 2200)

	r, _ = run(Start{}, step{s, 0, StatePlaying}, step{2 * s, 2 * s, StatePlaying}, step{0, 2 * s, StateBuffering}, step{6 * s, 2 * s, StatePlaying}, step{10 * s, 12 * s, StatePlaying})
	check("a stall of six seconds", r, 1, 6000, 1500)
	r, _ = run(Start{}, step{s, 0, StatePlaying}, step{2 * s, 2 * s, StatePlaying}, step{0, 2 * s, StateBuffering}, step{30 * s, 2 * s, StateBuffering})
	check("a stall the viewer gave up on", r, 1, 30_000, 1500)
	// Two seconds three times: the third makes six, which is no stutter.
	r, _ = run(Start{}, step{s, 0, StatePlaying}, step{2 * s, 2 * s, StatePlaying}, step{0, 2 * s, StateBuffering}, step{2 * s, 2 * s, StatePlaying},
		step{s, 3 * s, StatePlaying}, step{0, 3 * s, StateBuffering}, step{2 * s, 3 * s, StatePlaying},
		step{s, 4 * s, StatePlaying}, step{0, 4 * s, StateBuffering}, step{2 * s, 4 * s, StatePlaying}, step{10 * s, 14 * s, StatePlaying})
	check("three stutters of two seconds", r, 1, 2000, 5500)
	// Ten seconds after the picture came, the start is over.
	r, _ = run(Start{}, step{s, 0, StatePlaying}, step{9 * s, 9 * s, StatePlaying}, step{0, 9 * s, StateBuffering}, step{s, 9 * s, StatePlaying}, step{10 * s, 19 * s, StatePlaying})
	check("a stutter nine seconds in", r, 0, 0, 2500)
	r, _ = run(Start{}, step{s, 0, StatePlaying}, step{10 * s, 10 * s, StatePlaying}, step{0, 10 * s, StateBuffering}, step{s, 10 * s, StatePlaying}, step{10 * s, 20 * s, StatePlaying})
	check("a stutter ten seconds in", r, 1, 1000, 1500)

	// The wait where a jump landed is the jump's: it isn't the start's, and
	// under five seconds it isn't counted.
	r, kinds := run(Start{}, step{s, 0, StatePlaying}, step{3 * s, half, StateBuffering}, step{2 * s, half, StatePlaying}, step{10 * s, half + 10*s, StatePlaying})
	check("a jump three seconds in", r, 0, 0, 1500)
	if !slices.Equal(kinds, []string{PlayStarted, PlayJumped, PlayWaited, PlayStopped}) {
		t.Errorf("a jump three seconds in was kept as %q", kinds)
	}

	stutter := []step{{s, half, StatePlaying}, {3 * s, half + 3*s, StatePlaying}, {0, half + 3*s, StateBuffering}, {700 * time.Millisecond, half + 3*s, StatePlaying}, {10 * s, half + 13*s, StatePlaying}}
	r, _ = run(Start{Continues: "gone", Midway: true, PositionMs: half.Milliseconds()}, stutter...)
	check("taken up from a report", r, 1, 700, 1500)
	// One asked for again gets a new stream, and waits for its picture.
	r, _ = run(Start{Continues: "gone", PositionMs: half.Milliseconds()}, stutter...)
	check("asked for again after it ended", r, 0, 0, 2200)
}

// The playback statistics against plays counted by hand: a period with
// none, one play, several, one person's, and the period before.
func TestPlaybackFigures(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	ctx := t.Context()
	got := func(q PlaybackQuery) PlaybackStats {
		t.Helper()
		p, err := tr.Playback(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := got(PlaybackQuery{Days: 7, Server: true}); p.Viewings != 0 || p.StartMs != nil || p.Previous != nil || len(p.Days) != 7 || p.Days[6].Day != "2026-10-29" ||
		*p.Days[6].Peak != 0 || len(p.Devices)+len(p.Networks)+len(p.Sent) != 0 || p.Server.Peak.Count != 0 || len(p.Server.Machines) != 0 {
		t.Fatalf("with no plays: %+v", p)
	}

	// Twenty days ago, so the history covers the period before the last seven
	// days, and ten days ago, in it.
	c.add(-20 * 24 * time.Hour)
	watch(t, tr, c, sitting{user: 1, item: movie(8, "Open Water"), plays: 2 * time.Minute})
	c.add(10*24*time.Hour - 2*time.Minute - time.Second)
	watch(t, tr, c, sitting{user: 1, item: movie(9, "Low Tide"), startup: 4 * time.Second, plays: 2 * time.Minute})
	c.add(10*24*time.Hour - 2*time.Minute - time.Second)

	wide := Stream{Mode: "direct", Stream: MediaInfo{Bitrate: 8e6}}
	watch(t, tr, c, sitting{user: 1, item: movie(1, "Harbor Lights"), startup: time.Second, plays: 5 * time.Minute})
	if p := got(PlaybackQuery{Days: 7, Server: true}); p.Viewings != 1 || p.Known != 1 || p.Troubled != 0 || p.Original != 1 || p.PlayedMs != 300_000 || *p.StartMs != 1000 || *p.SlowStartMs != 1000 ||
		p.Server.Peak.Count != 1 || len(p.Devices) != 1 || p.Devices[0].Device.Name != "Unknown device" || p.Devices[0].User.Name != "ann" ||
		p.Previous == nil || p.Previous.Viewings != 1 || *p.Previous.StartMs != 4000 {
		t.Fatalf("with one play: %+v, before %+v", p, p.Previous)
	}

	// The next day: bob away from home, over a slow link, twice in one
	// viewing; ann's TV converting, with one long wait of no known cause.
	c.add(24 * time.Hour)
	watch(t, tr, c, sitting{user: 2, item: movie(2, "Paper Kites"), ip: "203.0.113.7", stream: wide, startup: 2 * time.Second, plays: time.Minute, waits: []time.Duration{4 * time.Second, 3 * time.Second}, link: 3e6})
	c.add(time.Minute)
	watch(t, tr, c, sitting{user: 2, item: movie(2, "Paper Kites"), ip: "203.0.113.7", stream: wide, startup: 3 * time.Second, from: 80 * time.Second, plays: time.Minute, link: 3e6})
	c.add(time.Hour)
	watch(t, tr, c, sitting{user: 1, item: movie(3, "Signal Hill"), stream: Stream{Mode: "transcode"}, startup: 10 * time.Second, plays: time.Minute, waits: []time.Duration{6 * time.Second}})
	if _, err := conn.ExecContext(ctx, `UPDATE plays SET machine = 'den', bytes_sent = 4000 WHERE mode = 'transcode'`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE plays SET bytes_sent = 1000 WHERE network = 'remote'`); err != nil {
		t.Fatal(err)
	}
	tr.version.Add(1)

	p := got(PlaybackQuery{Days: 7, Server: true})
	// Three viewings in four sittings; starts of 1, 2, 3 and 10 s.
	if p.Viewings != 3 || p.Known != 3 || p.Troubled != 2 || p.Original != 2 || p.WaitedMs != 13_000 || p.Starts != 4 || *p.StartMs != 2000 || *p.SlowStartMs != 10_000 {
		t.Errorf("the figures = %+v", p.Played)
	}
	if p.PlayedMs != (5*60+70+70+70)*1000 {
		t.Errorf("time played = %d", p.PlayedMs)
	}
	today, yesterday := p.Days[6], p.Days[5]
	if today.Day != "2026-10-30" || today.Viewings != 2 || today.Troubled != 2 || today.Connection != 1 || today.Server != 0 || *today.Peak != 1 ||
		yesterday.Viewings != 1 || yesterday.Troubled != 0 || *yesterday.Peak != 1 || *p.Days[0].Peak != 0 {
		t.Errorf("the days = %+v, %+v", yesterday, today)
	}
	part := func(parts []PlaybackPart, key string) Played {
		for _, x := range parts {
			if x.Key == key {
				return x.Played
			}
		}
		return Played{Viewings: -1}
	}
	if away, home := part(p.Networks, "remote"), part(p.Networks, "local"); away.Viewings != 1 || away.Troubled != 1 || *away.StartMs != 2000 || *away.SlowStartMs != 3000 || home.Viewings != 2 || home.Troubled != 1 {
		t.Errorf("by network: away %+v, home %+v", away, home)
	}
	if original, video := part(p.Sent, "original"), part(p.Sent, "video"); original.Viewings != 2 || original.Troubled != 1 || video.Viewings != 1 || video.Troubled != 1 || part(p.Sent, "audio").Viewings != -1 {
		t.Errorf("by how it was sent: %+v, %+v", original, video)
	}
	if len(p.Devices) != 2 || p.Devices[0].User.Name != "ann" || p.Devices[0].Viewings != 2 || *p.Devices[0].SlowStartMs != 10_000 || p.Devices[1].User.Name != "bob" || p.Devices[1].Troubled != 1 {
		t.Errorf("by device: %+v", p.Devices)
	}
	if s := p.Server; s.BytesSent.Remote != 2000 || s.BytesSent.Local != 4000 || len(s.Machines) != 1 || s.Machines[0] != (MachinePlays{Machine: "den", Plays: 1}) || s.Peak.Count != 1 {
		t.Errorf("the server's part: %+v", s)
	}
	if p.Previous == nil || p.Previous.Viewings != 1 || p.Previous.Troubled != 0 || p.KeptFrom != "" {
		t.Errorf("the period before: %+v, kept from %q", p.Previous, p.KeptFrom)
	}

	// One person's own, which has no part of the server's.
	if mine := got(PlaybackQuery{Days: 7, UserID: 2}); mine.Viewings != 1 || mine.Troubled != 1 || mine.Starts != 2 || mine.Server != nil || mine.Days[6].Peak != nil ||
		len(mine.Devices) != 1 || mine.Previous == nil || mine.Previous.Viewings != 0 {
		t.Errorf("bob's own: %+v", mine)
	}
	// A person with limits reads only what they may see: here one title of
	// the three they watched.
	if _, err := conn.ExecContext(ctx, `INSERT INTO user_visible_titles (user_id, kind, item_id) VALUES (1, 'movie', 1)`); err != nil {
		t.Fatal(err)
	}
	limited := &Visible{UserID: 1}
	if p := got(PlaybackQuery{Days: 7, UserID: 1, Visible: limited}); p.Viewings != 1 || p.Troubled != 0 || p.PlayedMs != 300_000 || len(p.Devices) != 1 || p.Server != nil {
		t.Errorf("with limits: %+v", p.Played)
	}
	if h, err := tr.Heatmap(ctx, HeatmapQuery{Days: 7, ByTime: true, UserID: 1, Visible: limited}); err != nil || h.Max == 0 || h.Values[5][21] != 0 {
		t.Errorf("hours with limits = %+v, %v", h.Values, err)
	}
	if sr, err := tr.Series(ctx, SeriesQuery{Days: 7, Split: "mode", UserID: 1, Visible: limited}); err != nil || len(sr.Lines) != 1 || sr.Lines[0].Key != "direct" {
		t.Errorf("a series with limits = %+v, %v", sr.Lines, err)
	}

	// With history kept for three days, the figures say from when they are.
	tr.SetConfig(Config{Group: true, RetentionDays: 3})
	if p := got(PlaybackQuery{Days: 7}); p.KeptFrom != "2026-10-27" || p.Previous != nil {
		t.Errorf("kept for three days: from %q, before %+v", p.KeptFrom, p.Previous)
	}
	if p := got(PlaybackQuery{Days: 2}); p.KeptFrom != "" {
		t.Errorf("a period inside what is kept says it is kept from %q", p.KeptFrom)
	}
}

// Two plays at once make a peak of two on their day, one of them converted.
func TestPlaybackPeak(t *testing.T) {
	t.Parallel()
	tr, c, _ := newTracker(t, noMin())
	ctx := t.Context()
	start := func(user int64, mode string) string {
		id, err := tr.Begin(ctx, Start{UserID: user, UserName: "x", RecordHistory: true, Item: movie(user, "Thief"), IP: mustAddr("192.168.1.5"), Stream: Stream{Mode: mode}})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = tr.Heartbeat(ctx, id, user, 0, Report{State: StatePlaying})
		return id
	}
	x := start(1, "direct")
	c.add(time.Minute)
	y := start(2, "transcode")
	c.add(time.Minute)
	_, _ = tr.Heartbeat(ctx, x, 1, 0, Report{State: StateStopped})
	_, _ = tr.Heartbeat(ctx, y, 2, 0, Report{State: StateStopped})
	p, err := tr.Playback(ctx, PlaybackQuery{Days: 2, Server: true})
	if err != nil || p.Server.Peak.Count != 2 || *p.Server.Peak.Converted != 1 || *p.Days[1].Peak != 2 || *p.Days[0].Peak != 0 {
		t.Errorf("peak = %+v, days %+v, %v", p.Server, p.Days, err)
	}
}

// The list of devices has one line for each device with a viewing in the
// history, a person's browsers of one name and kind on one line, and a
// device's row goes once nothing is left of it and it hasn't been seen.
func TestDevices(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, DefaultConfig())
	ctx := t.Context()
	web := func(key string, item int64, plays time.Duration, waits ...time.Duration) {
		watch(t, tr, c, sitting{user: 1, item: movie(item, "Harbor Lights"), device: key, name: "Chrome on Android", product: webProduct, startup: time.Second, plays: plays, waits: waits})
		c.add(time.Hour)
	}
	web("browser-1", 1, 5*time.Minute)
	web("browser-2", 2, 5*time.Minute, 6*time.Second)
	web("browser-3", 3, time.Minute) // too short to keep
	watch(t, tr, c, sitting{user: 1, item: movie(4, "Paper Kites"), device: "tv", name: "Bedroom TV", product: "WatchMyMedia", ip: "203.0.113.7", startup: 3 * time.Second, plays: 5 * time.Minute,
		stream: Stream{Mode: "transcode", Quality: "original", Reasons: []string{"client cannot decode dts audio"}}})
	c.add(time.Hour)
	watch(t, tr, c, sitting{user: 2, item: movie(5, "Signal Hill"), device: "phone", name: "Chrome on Android", product: webProduct, startup: time.Second, plays: 5 * time.Minute})

	var rows int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM devices`).Scan(&rows); err != nil || rows != 5 {
		t.Fatalf("%d device rows, %v", rows, err)
	}
	list, err := tr.Devices(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("devices = %+v, %v", list, err)
	}
	phone, tv, browsers := list[0], list[1], list[2]
	if phone.User.Name != "bob" || phone.Browsers != nil || phone.Viewings != 1 || phone.Last30Days.Viewings != 1 {
		t.Errorf("bob's phone = %+v", phone)
	}
	if tv.Device.Name != "Bedroom TV" || tv.Network != "remote" || tv.Last30Days.Original != 0 || *tv.Last30Days.StartMs != 3000 {
		t.Errorf("the TV = %+v", tv)
	}
	if len(browsers.Browsers) != 2 || browsers.Viewings != 2 || browsers.Last30Days.Viewings != 2 || browsers.Last30Days.Troubled != 1 || browsers.Last30Days.Original != 2 ||
		browsers.Browsers[0].Last30Days.Troubled != 1 || browsers.Browsers[1].Last30Days.Troubled != 0 || browsers.Browsers[1].Last30Days.Viewings != 1 ||
		!browsers.LastPlayedAt.Equal(browsers.Browsers[0].LastPlayedAt) || !browsers.FirstSeenAt.Equal(browsers.Browsers[1].FirstSeenAt) {
		t.Errorf("ann's browsers = %+v", browsers)
	}

	d, err := tr.Device(ctx, tv.Device.ID)
	if err != nil || d.Conversions.Plays != 1 || len(d.Conversions.Reasons) != 1 || d.Conversions.Reasons[0].Reason != "audio-format" ||
		len(d.Addresses) != 1 || d.Addresses[0].IP != "203.0.113.7" || d.Addresses[0].Network != "remote" || d.Addresses[0].Viewings != 1 {
		t.Errorf("the TV's page = %+v, %v", d, err)
	}
	if _, err := tr.Device(ctx, 9999); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a device that isn't there: %v", err)
	}
	// Who played from an address: at home, three of ann's and one of bob's,
	// the newest first. The play too short to keep isn't one.
	home, err := tr.Address(ctx, mustAddr("::ffff:192.168.1.20"))
	if err != nil || home.IP != "192.168.1.20" || home.Network != "local" || home.Viewings != 3 || len(home.Seen) != 3 ||
		home.Seen[0].User.Name != "bob" || home.Seen[0].Device.Name != "Chrome on Android" || home.Seen[0].Viewings != 1 ||
		!home.FirstAt.Before(home.LastAt) || !home.LastAt.Equal(home.Seen[0].LastAt) {
		t.Errorf("the address at home = %+v, %v", home, err)
	}
	if away, err := tr.Address(ctx, mustAddr("203.0.113.7")); err != nil || away.Network != "remote" || away.Viewings != 1 || len(away.Seen) != 1 || away.Seen[0].Device.Name != "Bedroom TV" {
		t.Errorf("the address away = %+v, %v", away, err)
	}
	if _, err := tr.Address(ctx, mustAddr("203.0.113.8")); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("an address nothing came from: %v", err)
	}

	// Nothing goes while it was seen lately; after, only what has no play.
	if n, err := tr.tidyDevices(ctx); err != nil || n != 0 {
		t.Errorf("tidied %d devices seen today, %v", n, err)
	}
	c.add(deviceUnseen + time.Hour)
	if n, err := tr.tidyDevices(ctx); err != nil || n != 1 {
		t.Errorf("tidied %d devices, %v; want the one with nothing kept", n, err)
	}
	left, err := readAll(ctx, conn, func(rows *sql.Rows, key *string) error { return rows.Scan(key) }, `SELECT device_key FROM devices ORDER BY 1`)
	if err != nil || !slices.Equal(left, []string{"browser-1", "browser-2", "phone", "tv"}) {
		t.Errorf("devices left = %q, %v", left, err)
	}
	// Those are still listed, with nothing in the last 30 days.
	if list, err := tr.Devices(ctx); err != nil || len(list) != 3 || list[0].Last30Days.Viewings != 0 || list[0].Viewings != 1 {
		t.Errorf("devices 90 days on = %+v, %v", list, err)
	}
}

// TestAddressViewings checks that a viewing counts at every address a
// sitting of it came from, that History narrowed to an address lists the
// viewings counted there and no address that only starts the same, and
// that people whose accounts are gone stay apart.
func TestAddressViewings(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	ctx := t.Context()
	at := func(user int64, item int64, ip string, from time.Duration) {
		play(t, tr, c, playOpts{user: user, item: movie(item, "Harbor Lights"), from: from, length: 10 * time.Minute, ip: ip})
		c.add(time.Hour)
	}
	at(1, 1, "192.168.1.2", 0)
	at(2, 2, "192.168.1.20", 0)
	at(2, 3, "192.168.1.21", 0)
	// Begun away, finished at home.
	at(1, 9, "203.0.113.7", 0)
	at(1, 9, "192.168.1.2", 10*time.Minute)
	// A link-local address keeps its zone.
	at(2, 11, "fe80::1%en0", 0)

	listed := func(f Filter) int {
		t.Helper()
		f.Limit = 50
		h, err := tr.History(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if h.Total != int64(len(h.Items)) {
			t.Errorf("%+v: a total of %d for %d rows", f, h.Total, len(h.Items))
		}
		return len(h.Items)
	}
	for ip, want := range map[string]int64{"192.168.1.2": 2, "203.0.113.7": 1, "192.168.1.20": 1, "fe80::1%en0": 1} {
		a, err := tr.Address(ctx, mustAddr(ip))
		if err != nil || a.Viewings != want || a.IP != ip {
			t.Errorf("%s = %+v, %v; want %d viewings", ip, a, err, want)
		}
		if got := listed(Filter{IP: ip}); int64(got) != want {
			t.Errorf("history at %s lists %d viewings, the address counts %d", ip, got, want)
		}
	}
	// The viewing begun away is one row, found at both its addresses; its two sittings are found one at each.
	if n := listed(Filter{IP: "203.0.113.7", Ungrouped: true}); n != 1 {
		t.Errorf("%d plays from the address away, want the first sitting alone", n)
	}
	if n := listed(Filter{IP: "192.168.1.2", Ungrouped: true}); n != 2 {
		t.Errorf("%d plays from 192.168.1.2, want 2", n)
	}
	if n := listed(Filter{IP: "192.168.1.2", UserID: 2}); n != 0 {
		t.Errorf("%d of bob's viewings at ann's address", n)
	}
	away, err := tr.Address(ctx, mustAddr("203.0.113.7"))
	if err != nil || len(away.Seen) != 1 || away.Seen[0].User.Name != "ann" || !away.FirstAt.Equal(away.LastAt) {
		t.Errorf("the address a viewing began at = %+v, %v", away, err)
	}

	// Two people whose accounts went before their plays went with them.
	at(1, 21, "198.51.100.9", 0)
	at(2, 22, "198.51.100.9", 0)
	if _, err := conn.ExecContext(ctx, `UPDATE plays SET user_id = NULL, device_id = NULL WHERE ip = '198.51.100.9'`); err != nil {
		t.Fatal(err)
	}
	gone, err := tr.Address(ctx, mustAddr("198.51.100.9"))
	if err != nil || gone.Viewings != 2 || len(gone.Seen) != 2 || gone.Seen[0].User.Name != "bob" || gone.Seen[1].User.Name != "ann" || gone.Seen[0].Viewings != 1 || gone.Seen[0].Device != nil {
		t.Errorf("two people who are gone = %+v, %v", gone, err)
	}
}

// Time is counted in the hours it was watched in.
func TestHoursWatched(t *testing.T) {
	t.Parallel()
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 10, day, hour, minute, 0, 0, time.UTC) }
	for name, tc := range map[string]struct {
		from, to time.Time
		played   time.Duration
		want     map[[2]int]time.Duration // weekday and hour
	}{
		"three hours from nine in the evening": {at(29, 21, 0), at(30, 0, 0), 3 * time.Hour,
			map[[2]int]time.Duration{{4, 21}: time.Hour, {4, 22}: time.Hour, {4, 23}: time.Hour}},
		"over midnight, from half past": {at(29, 23, 30), at(30, 0, 30), time.Hour,
			map[[2]int]time.Duration{{4, 23}: 30 * time.Minute, {5, 0}: 30 * time.Minute}},
		"with a pause, evenly": {at(29, 20, 0), at(29, 22, 0), time.Hour,
			map[[2]int]time.Duration{{4, 20}: 30 * time.Minute, {4, 21}: 30 * time.Minute}},
		"left paused overnight, from its start": {at(29, 20, 0), at(30, 8, 0), 90 * time.Minute,
			map[[2]int]time.Duration{{4, 20}: time.Hour, {4, 21}: 30 * time.Minute}},
		"within the hour": {at(29, 20, 10), at(29, 20, 40), 30 * time.Minute, map[[2]int]time.Duration{{4, 20}: 30 * time.Minute}},
	} {
		var cells [7][24]float64
		spread(&cells, tc.from, tc.to, tc.played)
		for wd := range cells {
			for hr, v := range cells[wd] {
				if want := tc.want[[2]int{wd, hr}]; int64(v+0.5) != want.Milliseconds() {
					t.Errorf("%s: weekday %d at %d has %v, want %v", name, wd, hr, time.Duration(v)*time.Millisecond, want)
				}
			}
		}
	}

	// From the plays: 25 minutes from 20:50 are ten in one hour and fifteen
	// in the next, to within the second the play took to start, and a
	// library's hours are only its own.
	tr, c, _ := newTracker(t, noMin())
	ctx := t.Context()
	near := func(got int64, want time.Duration) bool {
		return max(got-want.Milliseconds(), want.Milliseconds()-got) < 1000
	}
	c.add(50*time.Minute - time.Second)
	in := movie(1, "Harbor Lights")
	in.LibraryID = new(int64(7))
	watch(t, tr, c, sitting{user: 1, item: in, plays: 25 * time.Minute})
	watch(t, tr, c, sitting{user: 2, item: movie(2, "Paper Kites"), plays: 10 * time.Minute})
	h, err := tr.Heatmap(ctx, HeatmapQuery{Days: 7, ByTime: true})
	if err != nil || !near(h.Values[4][20], 10*time.Minute) || !near(h.Values[4][21], 25*time.Minute) || h.Max != h.Values[4][21] {
		t.Errorf("hours = %v, %v", h.Values[4], err)
	}
	if h, err := tr.Heatmap(ctx, HeatmapQuery{Days: 7, ByTime: true, LibraryID: 7}); err != nil || !near(h.Values[4][20], 10*time.Minute) || !near(h.Values[4][21], 15*time.Minute) {
		t.Errorf("one library's hours = %v, %v", h.Values[4], err)
	}
	if h, err := tr.Heatmap(ctx, HeatmapQuery{Days: 7, LibraryID: 7}); err != nil || h.Values[4][20] != 1 || h.Max != 1 {
		t.Errorf("one library's viewings by hour = %v, %v", h.Values[4], err)
	}
	s, err := tr.Series(ctx, SeriesQuery{Days: 2, Split: "type", ByTime: true, LibraryID: 7})
	if err != nil || len(s.Lines) != 1 || s.Lines[0].Key != "movie" || s.Lines[0].Values[1] != 25*60_000 {
		t.Errorf("one library's series = %+v, %v", s, err)
	}
	if all, err := tr.Series(ctx, SeriesQuery{Days: 2, Split: "type", ByTime: true}); err != nil || all.Lines[0].Values[1] != 35*60_000 {
		t.Errorf("everyone's series = %+v, %v", all, err)
	}
}

// The cards leave out what a page doesn't draw when told to, say from when
// their lists are when history is kept for less than the period, and say
// what a reason mostly comes from.
func TestCardsForThePage(t *testing.T) {
	t.Parallel()
	tr, c, _ := newTracker(t, noMin())
	ctx := t.Context()
	dts := Stream{Mode: "audio", Quality: "original", Reasons: []string{"client cannot decode dts audio"}}
	boost := Stream{Mode: "audio", Quality: "original", Reasons: []string{"dialogue boosted"}}
	for i := range int64(3) {
		watch(t, tr, c, sitting{user: 1, item: movie(i+1, "Harbor Lights"), device: "tv", name: "Bedroom TV", product: "WatchMyMedia", stream: dts, plays: time.Minute})
		c.add(time.Minute)
	}
	watch(t, tr, c, sitting{user: 2, item: movie(4, "Paper Kites"), device: "phone", name: "Phone", product: "WatchMyMedia", stream: dts, plays: time.Minute})
	c.add(time.Minute)
	for i := range int64(2) {
		watch(t, tr, c, sitting{user: 2, item: movie(i+5, "Signal Hill"), device: []string{"phone", "tablet"}[i], name: "Phone", product: "WatchMyMedia", stream: boost, plays: time.Minute})
		c.add(time.Minute)
	}

	cards, err := tr.Cards(ctx, StatsQuery{Days: 30, Conversions: true})
	if err != nil || cards.Peak.All.Count != 1 || len(cards.Recent) != 6 || cards.KeptFrom != "" {
		t.Fatalf("cards = %+v, %v", cards, err)
	}
	why := map[string]*ReasonSource{}
	for _, r := range cards.Conversions.Reasons {
		why[r.Reason] = r.Mostly
	}
	if m := why["audio-format"]; m == nil || m.Kind != "device" || m.Device.Name != "Bedroom TV" || m.User.Name != "ann" || m.Plays != 3 {
		t.Errorf("the device's sound mostly comes from %+v", m)
	}
	if m := why["sound-settings"]; len(why) != 2 || m == nil || m.Kind != "user" || m.User.Name != "bob" || m.Device != nil || m.Plays != 2 {
		t.Errorf("a person's setting mostly comes from %+v (%d reasons)", m, len(why))
	}
	// One person's reasons are their own: nothing says whose.
	mine, err := tr.Cards(ctx, StatsQuery{Days: 30, UserID: 2, Conversions: true})
	if err != nil || len(mine.Conversions.Reasons) != 2 || mine.Conversions.Reasons[0].Mostly != nil {
		t.Errorf("bob's reasons = %+v, %v", mine.Conversions, err)
	}
	lean, err := tr.Cards(ctx, StatsQuery{Days: 30, NoPeak: true, NoRecent: true})
	if err != nil || lean.Peak.All.Count != 0 || len(lean.Recent) != 0 || lean.Plays != 6 {
		t.Errorf("cards without the peak and the newest = %+v, %v", lean, err)
	}
	tr.SetConfig(Config{Group: true, RetentionDays: 10})
	if cards, err := tr.Cards(ctx, StatsQuery{Days: 30}); err != nil || cards.KeptFrom != "2026-10-19" {
		t.Errorf("kept for ten days: from %q, %v", cards.KeptFrom, err)
	}
	if cards, err := tr.Cards(ctx, StatsQuery{Days: 7}); err != nil || cards.KeptFrom != "" {
		t.Errorf("seven days of ten kept say they are kept from %q, %v", cards.KeptFrom, err)
	}
	if cards, err := tr.Cards(ctx, StatsQuery{}); err != nil || cards.KeptFrom != "2026-10-19" {
		t.Errorf("all time of ten days kept: from %q, %v", cards.KeptFrom, err)
	}
}
