package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/playlog"
)

// historyEnv is a server whose plays run on a clock of the test's own, five
// hours behind UTC, so a day is the server's and not UTC's.
type historyEnv struct {
	*testEnv
	t       *testing.T
	tracker *activity.Tracker
	log     *playlog.Keeper
	now     atomic.Int64
	// member is an account beside the admin's, and how it is signed in.
	member   *http.Client
	memberID int64
}

var historyZone = time.FixedZone("UTC-5", -5*3600)

func newHistoryEnv(t *testing.T, c activity.Config, adjust ...func(*Deps)) *historyEnv {
	t.Helper()
	e := &historyEnv{t: t, log: playlog.NewKeeper()}
	e.at(time.Date(2026, 12, 20, 20, 0, 0, 0, historyZone))
	e.testEnv = newTestServerWith(t, func(d *Deps) {
		e.tracker = activity.New(d.Conn, d.Bus, nil, activity.Options{Config: c, Location: historyZone, Now: e.time})
		d.Activity = e.tracker
		d.AI.Matching.PlayLog = e.log
		for _, a := range adjust {
			a(d)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := e.log.Start(ctx, playlog.Options{Conn: d.Conn, Queries: d.Queries, Bus: d.Bus, Log: slog.New(slog.DiscardHandler)})
		t.Cleanup(func() { cancel(); <-done })
	})
	c2, account := securityTestUser(t, e.testEnv, "kid")
	e.member, e.memberID = c2, account.ID
	return e
}

func (e *historyEnv) time() time.Time       { return time.Unix(0, e.now.Load()) }
func (e *historyEnv) at(when time.Time)     { e.now.Store(when.UnixNano()) }
func (e *historyEnv) after(d time.Duration) { e.now.Add(int64(d)) }

// logged waits until the only play so far has this many waits in its log:
// those lines, its start and the wait for its first picture.
func (e *historyEnv) logged(waits int) {
	e.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		e.log.Flush(e.t.Context())
		var lines int
		if err := e.conn.QueryRowContext(e.t.Context(), `SELECT COALESCE(MAX(next_n), 1) - 1 FROM play_log_plays`).Scan(&lines); err != nil {
			e.t.Fatal(err)
		}
		if lines >= waits+2 {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("the log has %d lines after %d waits", lines, waits)
		}
	}
}

// get reads a route as someone, expecting it to answer.
func (e *historyEnv) get(c *http.Client, path string, out any) reply {
	e.t.Helper()
	if out != nil { // what an earlier reply left would stand in for a field this one leaves out
		reflect.ValueOf(out).Elem().SetZero()
	}
	r := doJSON(e.t, c, http.MethodGet, e.URL+"/api"+path, "", out)
	if r.StatusCode != http.StatusOK {
		e.t.Fatalf("%s -> %d %s", path, r.StatusCode, r.Body)
	}
	return r
}

func filmItem(id int64, title string) activity.Item {
	return activity.Item{Type: "movie", ItemID: id, MovieID: &id, Title: title}
}

func episodeItem(id, show int64, showTitle, title string) activity.Item {
	season := int64(1)
	return activity.Item{Type: "episode", ItemID: id, EpisodeID: &id, ShowID: &show, ShowTitle: showTitle, Title: title, SeasonNumber: &season, EpisodeNumber: &id}
}

// sitting is a running play.
type sitting struct {
	e    *historyEnv
	id   string
	user int64
	pos  time.Duration
}

// start begins a play and shows its first picture after two seconds.
func (e *historyEnv) start(user int64, item activity.Item, from time.Duration, s activity.Stream) *sitting {
	e.t.Helper()
	return e.startAt("192.168.1.20", user, item, from, s)
}

// startAt is start for a play from an address.
func (e *historyEnv) startAt(ip string, user int64, item activity.Item, from time.Duration, s activity.Stream) *sitting {
	e.t.Helper()
	if s.Mode == "" {
		s.Mode = "direct"
	}
	id, err := e.tracker.Begin(e.t.Context(), activity.Start{UserID: user, UserName: fmt.Sprint("person ", user), RecordHistory: true, Item: item,
		Device: activity.DeviceFrom(fmt.Sprint("tv-", user), "Living room TV", "", "", "", ""), IP: netip.MustParseAddr(ip),
		DurationMs: (2 * time.Hour).Milliseconds(), PositionMs: from.Milliseconds(), Stream: s})
	if err != nil {
		e.t.Fatal(err)
	}
	p := &sitting{e: e, id: id, user: user, pos: from}
	e.after(2 * time.Second)
	p.report(activity.StatePlaying, 1500)
	return p
}

func (p *sitting) report(state string, startupMs int64) {
	p.e.t.Helper()
	if _, err := p.e.tracker.Heartbeat(p.e.t.Context(), p.id, p.user, 0, activity.Report{PositionMs: p.pos.Milliseconds(), State: state, StartupMs: startupMs, Stalls: -1}); err != nil {
		p.e.t.Fatal(err)
	}
}

// watch plays on, reporting as players do.
func (p *sitting) watch(d time.Duration) *sitting {
	for d > 0 {
		step := min(d, 10*time.Second)
		d -= step
		p.pos += step
		p.e.after(step)
		p.report(activity.StatePlaying, 0)
	}
	return p
}

// wait stops for the server where it is, then plays on.
func (p *sitting) wait(d time.Duration) *sitting {
	p.report(activity.StateBuffering, 0)
	p.e.after(d)
	p.report(activity.StatePlaying, 0)
	return p
}

// jump moves, waiting for the server there.
func (p *sitting) jump(to, wait time.Duration) *sitting {
	p.pos = to
	return p.wait(wait)
}

func (p *sitting) stop() { p.report(activity.StateStopped, 0) }

// seen are the titles of a page of history.
func seen(page activity.Page) []string {
	out := []string{}
	for _, r := range page.Items {
		out = append(out, r.Item.Title)
	}
	return out
}

// A history row and a viewing say how a play waited and whether that was
// trouble, and trouble=true keeps exactly the rows marked.
func TestHistoryTellsHowPlaysWaited(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	const minute, second = time.Minute, time.Second
	type want struct {
		waits, waitedMs int64
		trouble         bool
	}
	wants := map[string]want{}
	id := int64(0)
	play := func(title string, w want, along func(p *sitting)) {
		id++
		p := e.start(1, filmItem(id, title), 0, activity.Stream{}).watch(minute)
		along(p)
		p.watch(minute).stop()
		e.after(minute)
		wants[title] = w
	}
	play("Smooth", want{}, func(*sitting) {})
	play("One short wait", want{1, 2000, false}, func(p *sitting) { p.wait(2 * second) })
	play("One long wait", want{1, 5000, true}, func(p *sitting) { p.wait(5 * second) })
	play("Three short waits", want{3, 3000, true}, func(p *sitting) {
		for range 3 {
			p.wait(second).watch(minute)
		}
	})
	play("Waited only after jumps", want{}, func(p *sitting) {
		for i := range 4 {
			p.jump(time.Duration(i+1)*20*minute, 4*second).watch(minute)
		}
	})
	play("Skipped with the button", want{}, func(p *sitting) {
		for range 4 {
			p.jump(p.pos+10*second, second).watch(minute)
		}
	})
	play("Waited long after a jump", want{1, 6000, true}, func(p *sitting) { p.jump(40*minute, 6*second) })
	play("A blink", want{}, func(p *sitting) { p.wait(300 * time.Millisecond) })
	play("Stalls ended by skipping ahead", want{3, 12_000, true}, func(p *sitting) {
		for range 3 {
			p.report(activity.StateBuffering, 0)
			p.e.after(4 * second)
			p.pos += 30 * second
			p.report(activity.StatePlaying, 0)
			p.watch(minute)
		}
	})
	// Before any of this was kept, whatever happened.
	play("Before", want{}, func(p *sitting) { p.wait(30 * second) })
	e.forgetWaits("Before")
	// Two sittings, each with too little to say, that together had trouble.
	e.start(1, filmItem(99, "In two sittings"), 0, activity.Stream{}).watch(minute).wait(3 * second).watch(minute).stop()
	e.after(minute)
	e.start(1, filmItem(99, "In two sittings"), 2*minute, activity.Stream{}).watch(minute).wait(3 * second).watch(minute).stop()
	wants["In two sittings"] = want{2, 6000, true}

	var all activity.Page
	e.get(e.client, "/history", &all)
	if len(all.Items) != len(wants) {
		t.Fatalf("history has %q", seen(all))
	}
	var marked []string
	for _, r := range all.Items {
		w := wants[r.Item.Title]
		if r.Item.Title == "Before" {
			if r.Waits != nil || r.WaitedMs != nil || r.StartupMs != nil || r.Trouble {
				t.Errorf("a play from before: %+v", r.Waited)
			}
			continue
		}
		startup := int64(1500) * r.GroupCount
		if r.Waits == nil || r.WaitedMs == nil || r.StartupMs == nil || *r.Waits != w.waits || *r.WaitedMs != w.waitedMs || *r.StartupMs != startup || r.Trouble != w.trouble {
			t.Errorf("%s: %s, want %+v and %d ms to start", r.Item.Title, asJSON(t, r.Waited), w, startup)
		}
		if r.Trouble {
			marked = append(marked, r.Item.Title)
		}
	}
	if len(marked) != 5 {
		t.Errorf("marked %q", marked)
	}
	var trouble activity.Page
	e.get(e.client, "/history?trouble=true", &trouble)
	if !slices.Equal(seen(trouble), marked) || trouble.Total != int64(len(marked)) {
		t.Errorf("trouble=true has %q (total %d), want %q", seen(trouble), trouble.Total, marked)
	}
	if csv := string(e.get(e.client, "/history.csv?trouble=true", nil).Body); strings.Count(csv, "\n") != len(marked)+1 || strings.Contains(csv, "Smooth") {
		t.Errorf("the export of trouble=true:\n%s", csv)
	}
	// Sitting by sitting, neither half of the last viewing had trouble.
	var every activity.Page
	e.get(e.client, "/history?trouble=true&grouped=false", &every)
	if !slices.Equal(seen(every), slices.DeleteFunc(slices.Clone(marked), func(s string) bool { return s == "In two sittings" })) {
		t.Errorf("trouble=true, every play: %q", seen(every))
	}
	var viewing struct {
		Items []activity.HistoryRow `json:"items"`
		activity.Waited
	}
	e.get(e.client, fmt.Sprintf("/history/%d", all.Items[0].GroupID), &viewing)
	if len(viewing.Items) != 2 || *viewing.Waits != 2 || *viewing.WaitedMs != 6000 || *viewing.StartupMs != 3000 || !viewing.Trouble ||
		*viewing.Items[0].WaitedMs != 3000 || viewing.Items[0].Trouble || viewing.Items[1].Trouble {
		t.Errorf("the viewing: %s", asJSON(t, viewing))
	}
	// Without one of its sittings, a viewing has the other's.
	if r := doJSON(t, e.client, http.MethodDelete, e.URL+"/api/history", fmt.Sprintf(`{"ids":[%d]}`, viewing.Items[0].ID), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("delete -> %d %s", r.StatusCode, r.Body)
	}
	e.get(e.client, "/history?movie=99", &all)
	if r := all.Items[0]; *r.Waits != 1 || *r.WaitedMs != 3000 || r.Trouble {
		t.Errorf("after deleting a sitting: %s", asJSON(t, r.Waited))
	}
}

// forgetWaits makes a title's plays so far ones from before anything of how
// they waited was kept.
func (e *historyEnv) forgetWaits(title string) {
	e.t.Helper()
	for _, q := range []string{
		`UPDATE plays SET waits = NULL, waited_ms = NULL, startup_ms = NULL, group_waits = NULL, group_waited_ms = NULL, group_startup_ms = NULL WHERE history_item_id = (SELECT id FROM history_items WHERE title = ?)`,
		`DELETE FROM play_events WHERE play_id IN (SELECT p.id FROM plays p JOIN history_items h ON h.id = p.history_item_id WHERE h.title = ?)`,
	} {
		if _, err := e.conn.ExecContext(e.t.Context(), q, title); err != nil {
			e.t.Fatal(err)
		}
	}
}

// A title begun before waits were kept and picked up after has waited nobody
// knows how much, unless what is known is trouble already.
func TestAViewingKnownInPart(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	const minute, second = time.Minute, time.Second
	resumed := func(id int64, title string, along func(p *sitting)) {
		t.Helper()
		e.start(1, filmItem(id, title), 0, activity.Stream{}).watch(minute).wait(minute).watch(minute).stop()
		e.forgetWaits(title)
		e.after(minute)
		p := e.start(1, filmItem(id, title), 2*minute, activity.Stream{}).watch(minute)
		along(p)
		p.watch(minute).stop()
		e.after(minute)
	}
	resumed(1, "Smooth since", func(*sitting) {})
	resumed(2, "One short wait since", func(p *sitting) { p.wait(3 * second) })
	resumed(3, "Trouble since", func(p *sitting) { p.wait(8 * second) })
	const unknown, trouble = `{}`, `{"waits":1,"waitedMs":8000,"trouble":true}`
	want := map[string]string{"Smooth since": unknown, "One short wait since": unknown, "Trouble since": trouble}
	var page activity.Page
	e.get(e.client, "/history", &page)
	if len(page.Items) != len(want) {
		t.Fatalf("history has %q", seen(page))
	}
	for _, r := range page.Items {
		var viewing struct {
			Items []activity.HistoryRow `json:"items"`
			activity.Waited
		}
		e.get(e.client, fmt.Sprintf("/history/%d", r.GroupID), &viewing)
		if w := want[r.Item.Title]; r.GroupCount != 2 || asJSON(t, r.Waited) != w || asJSON(t, viewing.Waited) != w {
			t.Errorf("%s: %d sittings, row %s and viewing %s, want %s", r.Item.Title, r.GroupCount, asJSON(t, r.Waited), asJSON(t, viewing.Waited), w)
		}
		// Each sitting still says what it knows.
		if first, newest := viewing.Items[0], viewing.Items[1]; first.Waits != nil || newest.Waits == nil || *newest.StartupMs != 1500 {
			t.Errorf("%s: its sittings say %s and %s", r.Item.Title, asJSON(t, first.Waited), asJSON(t, newest.Waited))
		}
	}
	e.get(e.client, "/history?trouble=true", &page)
	if !slices.Equal(seen(page), []string{"Trouble since"}) {
		t.Errorf("trouble=true has %q", seen(page))
	}
}

// A search ignores case and accents in people's and devices' names too.
func TestHistorySearchFindsPeopleAndDevices(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	e.start(1, filmItem(1, "Élite"), 0, activity.Stream{}).watch(time.Minute).stop()
	e.start(e.memberID, filmItem(2, "Heat"), 0, activity.Stream{}).watch(time.Minute).stop()
	for _, q := range []string{`UPDATE users SET name = 'Émile' WHERE id = 2`, `UPDATE devices SET name = 'Телевизор' WHERE user_id = 2`} {
		if _, err := e.conn.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{"heat", "émile", "EMILE", "ÉM", "em", "телевизор", "ТЕ"} {
		var page activity.Page
		e.get(e.client, "/history?q="+url.QueryEscape(q), &page)
		if !slices.Equal(seen(page), []string{"Heat"}) || page.Total != 1 {
			t.Errorf("%q finds %q (total %d)", q, seen(page), page.Total)
		}
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type viewingEvents struct {
	Items  []activity.HistoryRow `json:"items"`
	Events []activity.PlayEvent  `json:"events"`
	Cut    *bool                 `json:"eventsCut"`
}

// What happened along a viewing is there for an admin and for the person
// whose viewing it is, sitting by sitting, and for nobody else.
func TestViewingEvents(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	const minute, second = time.Minute, time.Second
	heat := filmItem(1, "Heat")
	e.start(e.memberID, heat, 0, activity.Stream{}).watch(minute).jump(30*minute, 2*second).watch(minute).wait(3 * second).watch(minute).stop()
	e.after(minute)
	// Left while it waited: the wait is told, and the viewing ends there.
	// Before that, the player said it was waiting a moment before it said it
	// had jumped.
	p := e.start(e.memberID, heat, 32*minute, activity.Stream{}).watch(minute)
	p.report(activity.StateBuffering, 0)
	e.after(second)
	p.pos = 50 * minute
	p.report(activity.StateBuffering, 0)
	e.after(second)
	p.report(activity.StatePlaying, 0)
	p.watch(minute)
	p.report(activity.StateBuffering, 0)
	e.after(7 * second)
	p.stop()

	var page activity.Page
	e.get(e.member, "/history", &page)
	if len(page.Items) != 1 || page.Items[0].GroupCount != 2 {
		t.Fatalf("history = %s", asJSON(t, page))
	}
	path := fmt.Sprintf("/history/%d", page.Items[0].GroupID)
	var own viewingEvents
	e.get(e.member, path, &own)
	first, second2 := own.Items[0].ID, own.Items[1].ID
	ms := func(d time.Duration) int64 { return d.Milliseconds() }
	want := []activity.PlayEvent{
		{PlayID: first, Kind: "start"},
		{PlayID: first, Kind: "jump", PositionMs: ms(minute), ToMs: new(ms(30 * minute))},
		{PlayID: first, Kind: "wait", PositionMs: ms(30 * minute), WaitedMs: 2000, AfterJumpMs: new(ms(30 * minute))},
		{PlayID: first, Kind: "wait", PositionMs: ms(31 * minute), WaitedMs: 3000, Counted: true},
		{PlayID: first, Kind: "stop", PositionMs: ms(32 * minute)},
		{PlayID: second2, Kind: "start", PositionMs: ms(32 * minute)},
		{PlayID: second2, Kind: "jump", PositionMs: ms(33 * minute), ToMs: new(ms(50 * minute))},
		{PlayID: second2, Kind: "wait", PositionMs: ms(50 * minute), WaitedMs: 2000, AfterJumpMs: new(ms(50 * minute))},
		{PlayID: second2, Kind: "wait", PositionMs: ms(51 * minute), WaitedMs: 7000, Counted: true},
		{PlayID: second2, Kind: "stop", PositionMs: ms(51 * minute)},
	}
	got := slices.Clone(own.Events)
	last := time.Time{}
	for i := range got {
		if got[i].At.Before(last) {
			t.Errorf("event %d is out of order: %s", i, asJSON(t, own.Events))
		}
		last, got[i].At = got[i].At, time.Time{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events = %s\nwant %s", asJSON(t, got), asJSON(t, want))
	}
	var admins viewingEvents
	e.get(e.client, path, &admins)
	if len(admins.Events) != len(want) {
		t.Errorf("the admin reads %d events", len(admins.Events))
	}

	// Someone else's viewing isn't there, events and all.
	e.start(1, filmItem(2, "Ronin"), 0, activity.Stream{}).watch(minute).wait(6 * second).stop()
	e.get(e.client, "/history?movie=2", &page)
	r := doJSON(t, e.member, http.MethodGet, fmt.Sprintf("%s/api/history/%d", e.URL, page.Items[0].GroupID), "", nil)
	if r.StatusCode != http.StatusNotFound || strings.Contains(string(r.Body), "events") || strings.Contains(string(r.Body), "Ronin") {
		t.Errorf("another person's viewing -> %d %s", r.StatusCode, r.Body)
	}
	e.get(e.member, "/history?trouble=true&user=1", &page)
	if !slices.Equal(seen(page), []string{"Heat"}) {
		t.Errorf("a member's trouble, asking for another's: %q", seen(page))
	}
}

// A server that keeps no activity has lists of nothing, not no lists.
func TestViewingWithoutActivity(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	r := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/history/1", "", nil)
	if body := string(r.Body); r.StatusCode != http.StatusOK || !strings.Contains(body, `"items":[]`) || !strings.Contains(body, `"events":[]`) {
		t.Errorf("a viewing -> %d %s", r.StatusCode, body)
	}
}

// A play's log lines keep its first and newest; its events and its count of
// waits go on.
func TestEventsOutliveTheLogsLimit(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	const waits = 350
	p := e.start(1, filmItem(1, "Heat"), 0, activity.Stream{})
	for i := range waits {
		p.watch(10 * time.Second).wait(time.Second)
		if i%20 == 19 || i == waits-1 { // the event bus drops what the log hasn't caught up with
			e.logged(i + 1)
		}
	}
	p.stop()
	var page activity.Page
	e.get(e.client, "/history", &page)
	var v viewingEvents
	e.get(e.client, fmt.Sprintf("/history/%d", page.Items[0].GroupID), &v)
	if *page.Items[0].Waits != waits || len(v.Events) != waits+2 || v.Cut != nil {
		t.Errorf("%d waits and %d events, want %d and %d, all of them (cut: %s)", *page.Items[0].Waits, len(v.Events), waits, waits+2, asJSON(t, v.Cut))
	}
	var l PlayLog
	e.get(e.client, fmt.Sprintf("/history/plays/%d/log?all=true", page.Items[0].ID), &l)
	if l.Total != playlog.MaxLines {
		t.Errorf("the log keeps %d lines, want it full at %d", l.Total, playlog.MaxLines)
	}
}

// A player that never stops waiting fills only so much of the database, and
// a viewing that has more than is kept says so: a sitting of it is enough.
func TestAViewingSaysWhenEventsAreLeftOut(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	for i, tc := range []struct {
		waits []int // in each sitting
		told  int   // events, each sitting's start and stop among them
		cut   bool
	}{
		{[]int{3}, 5, false},
		{[]int{500}, 502, false},
		{[]int{501}, 502, true},
		{[]int{700}, 502, true},
		{[]int{300, 300}, 604, false}, // no sitting has more than its own 500
		{[]int{501, 2}, 506, true},
	} {
		total := 0
		id, at := int64(i+1), time.Duration(0)
		for _, waits := range tc.waits {
			p := e.start(1, filmItem(id, "Heat"), at, activity.Stream{})
			p.watch(10 * time.Second) // a wait sooner than that is the start's
			for range waits {
				p.watch(5 * time.Second).wait(time.Second)
			}
			at = p.pos // the next goes on from there
			p.stop()
			e.after(time.Minute)
			total += waits
		}
		var page activity.Page
		e.get(e.client, fmt.Sprintf("/history?movie=%d", id), &page)
		var v viewingEvents
		e.get(e.client, fmt.Sprintf("/history/%d", page.Items[0].GroupID), &v)
		if len(v.Items) != len(tc.waits) || len(v.Events) != tc.told || (v.Cut != nil) != tc.cut || tc.cut && !*v.Cut {
			t.Errorf("%d waits: %d sittings, %d events, cut %s; want %d, cut %t", tc.waits, len(v.Items), len(v.Events), asJSON(t, v.Cut), tc.told, tc.cut)
		}
		// The count goes on past them.
		if *page.Items[0].Waits != int64(total) {
			t.Errorf("%d waits are counted as %d", tc.waits, *page.Items[0].Waits)
		}
	}
}

// Each day of a page has the whole day's totals, under the page's filters
// and whichever page of it this is.
func TestHistoryDayTotals(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{})
	day := func(d, hour int) time.Time { return time.Date(2026, 12, d, hour, 0, 0, 0, historyZone) }
	play := func(when time.Time, user int64, item activity.Item, s activity.Stream, minutes int, wait time.Duration) {
		e.at(when)
		p := e.start(user, item, 0, s).watch(time.Duration(minutes) * time.Minute)
		if wait > 0 {
			p.wait(wait)
		}
		p.stop()
	}
	sound := activity.Stream{Mode: "audio", Quality: "original", Reasons: []string{"client cannot decode dts audio"}}
	// 11 in the evening on the 10th is the 11th in UTC.
	play(day(10, 9), 1, filmItem(1, "Heat"), activity.Stream{}, 1, 0)
	play(day(10, 23), 1, episodeItem(5, 9, "The Bear", "System"), activity.Stream{}, 2, 0)
	play(day(12, 9), 1, filmItem(2, "Ronin"), sound, 3, 6*time.Second)
	library, thief := int64(1), filmItem(3, "Thief")
	thief.LibraryID = &library
	play(day(12, 12), e.memberID, thief, activity.Stream{}, 4, 0)
	play(day(12, 23), 1, filmItem(4, "Collateral"), activity.Stream{}, 5, 0)

	type total struct {
		day   string
		plays int64
		min   int64
	}
	read := func(c *http.Client, query string) (activity.Page, []total) {
		t.Helper()
		var p activity.Page
		e.get(c, "/history?dayTotals=true"+query, &p)
		var out []total
		for _, d := range p.Days {
			out = append(out, total{d.Day, d.Plays, d.PlayedMs / 60_000})
		}
		return p, out
	}
	newest, _ := read(e.client, "")
	e.at(day(13, 0)) // for days=2, which is that day and the one before
	for query, want := range map[string][]total{
		fmt.Sprintf("&device=%d", newest.Items[0].Device.ID): {{"2026-12-12", 2, 8}, {"2026-12-10", 2, 3}},
		"&library=1":                     {{"2026-12-12", 1, 4}},
		"&episode=5":                     {{"2026-12-10", 1, 2}},
		"&days=2":                        {{"2026-12-12", 3, 12}},
		"&from=2026-12-10&to=2026-12-11": {{"2026-12-10", 2, 3}},
		"":                               {{"2026-12-12", 3, 12}, {"2026-12-10", 2, 3}},
		"&limit=1":                       {{"2026-12-12", 3, 12}},
		"&user=1":                        {{"2026-12-12", 2, 8}, {"2026-12-10", 2, 3}},
		"&type=episode":                  {{"2026-12-10", 1, 2}},
		"&mode=audio":                    {{"2026-12-12", 1, 3}},
		"&network=local&limit=2":         {{"2026-12-12", 3, 12}},
		"&from=2026-12-11":               {{"2026-12-12", 3, 12}},
		"&to=2026-12-10":                 {{"2026-12-10", 2, 3}},
		"&show=9":                        {{"2026-12-10", 1, 2}},
		"&movie=3":                       {{"2026-12-12", 1, 4}},
		"&completed=true":                nil,
		"&trouble=true":                  {{"2026-12-12", 1, 3}},
		"&reason=audio-format":           {{"2026-12-12", 1, 3}},
		"&reason=subtitles":              nil,
		"&q=heat":                        {{"2026-12-10", 1, 1}},
		"&q=the":                         {{"2026-12-10", 1, 2}},
		"&q=living":                      {{"2026-12-12", 3, 12}, {"2026-12-10", 2, 3}},
		"&q=living&user=1&grouped=false": {{"2026-12-12", 2, 8}, {"2026-12-10", 2, 3}},
	} {
		if _, got := read(e.client, query); !slices.Equal(got, want) {
			t.Errorf("dayTotals%s = %v, want %v", query, got, want)
		}
	}
	// A member's days are of their own viewings.
	if _, got := read(e.member, ""); !slices.Equal(got, []total{{"2026-12-12", 1, 4}}) {
		t.Errorf("a member's days: %v", got)
	}
	// Two a page: the 12th runs over the first page's edge, and both pages
	// say all of it. Each row says which day it is on.
	first, got := read(e.client, "&limit=2")
	if !slices.Equal(got, []total{{"2026-12-12", 3, 12}}) || first.Items[0].Day != "2026-12-12" {
		t.Errorf("the first page: %v, on %q", got, first.Items[0].Day)
	}
	second, got := read(e.client, "&limit=2&cursor="+first.NextCursor)
	if !slices.Equal(got, []total{{"2026-12-12", 3, 12}, {"2026-12-10", 2, 3}}) || second.Items[1].Item.Title != "System" || second.Items[1].Day != "2026-12-10" {
		t.Errorf("the second page: %v, its last %s on %q", got, second.Items[1].Item.Title, second.Items[1].Day)
	}
	// The days are the statistics' own.
	var series activity.Series
	e.at(day(12, 23))
	e.get(e.client, "/stats/series?days=3&split=type", &series)
	sums := map[string]int64{}
	for _, l := range series.Lines {
		for i, v := range l.Values {
			sums[series.Buckets[i]] += v
		}
	}
	if sums["2026-12-10"] != 2 || sums["2026-12-11"] != 0 || sums["2026-12-12"] != 3 {
		t.Errorf("the statistics' days: %v", sums)
	}
	// Unasked for, they are not worked out.
	var plain activity.Page
	if r := e.get(e.client, "/history", &plain); plain.Days != nil || strings.Contains(string(r.Body), `"days"`) {
		t.Errorf("days without asking: %s", r.Body)
	}
}

// A viewing is under one day, the one its newest sitting started on, and the
// rows of a day come to what its total says, whichever filters they are
// under and however many pages they take.
func TestADaysRowsComeToItsTotal(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	day := func(d, hour, minute int) time.Time {
		return time.Date(2026, 12, d, hour, minute, 0, 0, historyZone)
	}
	e.at(day(10, 20, 0))
	e.start(1, filmItem(1, "Heat"), 0, activity.Stream{}).watch(5 * time.Minute).stop()
	e.at(day(10, 23, 50)) // ends on the 11th
	e.start(1, filmItem(2, "Ronin"), 0, activity.Stream{Mode: "audio"}).watch(30 * time.Minute).stop()
	e.at(day(11, 22, 0)) // picked up on the 12th
	e.start(1, filmItem(3, "Thief"), 0, activity.Stream{}).watch(10 * time.Minute).stop()
	e.at(day(12, 9, 0))
	e.start(1, filmItem(3, "Thief"), 10*time.Minute, activity.Stream{}).watch(20 * time.Minute).stop()
	for i := range 5 {
		e.at(day(12, 10+i, 0))
		e.start([]int64{1, e.memberID}[i%2], filmItem(int64(10+i), "Collateral"), 0, activity.Stream{Mode: "audio"}).watch(time.Minute).stop()
	}
	e.at(day(13, 0, 0).Add(-time.Second))

	for _, tc := range []struct {
		query string
		want  []activity.DayTotal
	}{
		{"", []activity.DayTotal{{Day: "2026-12-12", Plays: 6, PlayedMs: 35 * 60_000}, {Day: "2026-12-10", Plays: 2, PlayedMs: 35 * 60_000}}},
		{"&mode=audio", []activity.DayTotal{{Day: "2026-12-12", Plays: 5, PlayedMs: 5 * 60_000}, {Day: "2026-12-10", Plays: 1, PlayedMs: 30 * 60_000}}},
		{"&q=thief", []activity.DayTotal{{Day: "2026-12-12", Plays: 1, PlayedMs: 30 * 60_000}}},
		{fmt.Sprintf("&user=%d", e.memberID), []activity.DayTotal{{Day: "2026-12-12", Plays: 2, PlayedMs: 2 * 60_000}}},
		{"&grouped=false", []activity.DayTotal{{Day: "2026-12-12", Plays: 6, PlayedMs: 25 * 60_000}, {Day: "2026-12-11", Plays: 1, PlayedMs: 10 * 60_000}, {Day: "2026-12-10", Plays: 2, PlayedMs: 35 * 60_000}}},
	} {
		for _, limit := range []int{1, 2, 4, 50} {
			said, rows := map[string]activity.DayTotal{}, map[string]activity.DayTotal{}
			for cursor, pages := "", 0; pages == 0 || cursor != ""; pages++ {
				var p activity.Page
				e.get(e.client, fmt.Sprintf("/history?dayTotals=true&limit=%d%s&cursor=%s", limit, tc.query, cursor), &p)
				cursor = p.NextCursor
				if p.Today != "2026-12-12" {
					t.Fatalf("today is %q", p.Today)
				}
				for _, d := range p.Days {
					if before, ok := said[d.Day]; ok && before != d {
						t.Errorf("%s by %d: %+v on one page and %+v on the next", tc.query, limit, before, d)
					}
					said[d.Day] = d
				}
				for _, r := range p.Items {
					if _, ok := said[r.Day]; !ok || r.Day != r.StartedAt.In(historyZone).Format(time.DateOnly) {
						t.Errorf("%s by %d: %s is on %s, which has no total", tc.query, limit, r.StartedAt, r.Day)
					}
					sum := rows[r.Day]
					rows[r.Day] = activity.DayTotal{Day: r.Day, Plays: sum.Plays + 1, PlayedMs: sum.PlayedMs + r.PlayedMs}
				}
			}
			want := map[string]activity.DayTotal{}
			for _, d := range tc.want {
				want[d.Day] = d
			}
			if !maps.Equal(said, want) || !maps.Equal(rows, want) {
				t.Errorf("%s by %d: totals %v, rows %v, want %v", tc.query, limit, said, rows, want)
			}
		}
	}
}

// By plays, the hours people watch count each viewing once, on the hour it
// began, and so as many as the figure above them.
func TestHoursCountViewings(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	// Begun on Thursday the 10th at 23:00, picked up twice on Friday.
	pos := time.Duration(0)
	for _, at := range []time.Time{
		time.Date(2026, 12, 10, 23, 0, 0, 0, historyZone),
		time.Date(2026, 12, 11, 9, 0, 0, 0, historyZone),
		time.Date(2026, 12, 11, 21, 0, 0, 0, historyZone),
	} {
		e.at(at)
		e.start(1, filmItem(1, "Heat"), pos, activity.Stream{}).watch(10 * time.Minute).stop()
		pos += 10 * time.Minute
	}
	e.at(time.Date(2026, 12, 11, 9, 30, 0, 0, historyZone))
	e.start(e.memberID, filmItem(2, "Ronin"), 0, activity.Stream{}).watch(5 * time.Minute).stop()
	e.at(time.Date(2026, 12, 12, 12, 0, 0, 0, historyZone))
	const thursday, friday = 4, 5
	read := func(c *http.Client, query string) (cells map[[2]int]int64, sum int64) {
		t.Helper()
		var h activity.Heatmap
		e.get(c, "/stats/heatmap?"+query, &h)
		cells = map[[2]int]int64{}
		for day, hours := range h.Values {
			for hour, v := range hours {
				if v != 0 {
					cells[[2]int{day, hour}] = v
					sum += v
				}
			}
		}
		return cells, sum
	}
	const min10 = 10 * 60_000
	for query, want := range map[string]map[[2]int]int64{
		"days=30&by=plays": {{thursday, 23}: 1, {friday, 9}: 1},
		"days=0&by=plays":  {{thursday, 23}: 1, {friday, 9}: 1},
		// The cards count it in these two days, though it began before them.
		"days=2&by=plays":         {{thursday, 23}: 1, {friday, 9}: 1},
		"days=30&by=plays&user=1": {{thursday, 23}: 1},
		"days=30&by=time":         {{thursday, 23}: min10, {friday, 9}: min10 + min10/2, {friday, 21}: min10},
		"days=2&by=time":          {{friday, 9}: min10 + min10/2, {friday, 21}: min10},
	} {
		cells, sum := read(e.client, query)
		var c activity.Cards
		e.get(e.client, "/stats/cards?"+query, &c)
		figure := c.Plays
		if strings.Contains(query, "time") {
			figure = c.PlayedMs
		}
		if !maps.Equal(cells, want) || sum != figure {
			t.Errorf("%s: %v, %d in all; want %v and the cards' %d", query, cells, sum, want, figure)
		}
	}
	if cells, _ := read(e.member, "days=30&by=plays"); !maps.Equal(cells, map[[2]int]int64{{friday, 9}: 1}) {
		t.Errorf("a member's hours: %v", cells)
	}
}

// A period before the server's own history says nothing: it isn't sent to be
// compared with. One before a person's own does, that they watched nothing.
func TestNoPeriodBeforeHistoryBegan(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 20, 20, 0, 0, 0, historyZone)
	for ago, want := range map[int]bool{58: false, 59: true, 60: true} { // 30 days, today among them, and the 30 before
		t.Run(fmt.Sprint(ago, " days ago"), func(t *testing.T) {
			t.Parallel()
			e := newHistoryEnv(t, activity.Config{})
			read := func(who string, c *http.Client, days int) *activity.Totals {
				t.Helper()
				var cards activity.Cards
				r := e.get(c, fmt.Sprintf("/stats/cards?days=%d&compare=true", days), &cards)
				if sent := strings.Contains(string(r.Body), `"previous"`); sent != (cards.Previous != nil) {
					t.Errorf("%s, %d days: %s", who, days, r.Body)
				}
				return cards.Previous
			}
			e.at(now)
			if got := read("nobody has watched", e.client, 30); got != nil {
				t.Errorf("without any history: %s", asJSON(t, got))
			}
			e.at(now.AddDate(0, 0, -ago))
			e.start(1, filmItem(1, "A film"), 0, activity.Stream{}).watch(10 * time.Minute).stop()
			e.at(now.Add(-time.Hour))
			e.start(e.memberID, filmItem(2, "Another"), 0, activity.Stream{}).watch(10 * time.Minute).stop()
			e.at(now)
			if got := read("everyone", e.client, 30); (got != nil) != want || want && ago < 60 && got.Plays != 1 {
				t.Errorf("the 30 days before: %s, want them %t", asJSON(t, got), want)
			}
			// The member's own history begins today, the server's doesn't.
			if got := read("the member", e.member, 30); (got != nil) != want || want && *got != (activity.Totals{}) {
				t.Errorf("the member's 30 days before: %s, want them %t", asJSON(t, got), want)
			}
			if got := read("everyone", e.client, 365); got != nil {
				t.Errorf("the year before: %s", asJSON(t, got))
			}
			if got := read("everyone", e.client, 7); got == nil || *got != (activity.Totals{}) {
				t.Errorf("the week before: %s", asJSON(t, got))
			}
		})
	}
}

// The cards say what a period came to, and with compare=true what the same
// number of days before it did.
func TestStatsAgainstThePeriodBefore(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{})
	now := e.time()
	play := func(ago time.Duration, user int64, mode string, minutes int) {
		e.at(now.Add(-ago))
		e.start(user, filmItem(int64(ago/time.Hour)+user, "A film"), 0, activity.Stream{Mode: mode}).watch(time.Duration(minutes) * time.Minute).stop()
	}
	const day = 24 * time.Hour
	// In the days a period of each length ends with, then in those before it.
	play(1*day, 1, "direct", 10)
	play(1*day, e.memberID, "transcode", 20)
	play(8*day, 1, "remux", 30)
	play(20*day, 1, "audio", 40)
	play(45*day, e.memberID, "direct", 50)
	play(100*day, 1, "transcode", 60)
	play(400*day, e.memberID, "remux", 70)
	play(900*day, 1, "direct", 80)
	e.at(now)
	totals := func(plays, minutes, watchers, original, originalMinutes int64) activity.Totals {
		return activity.Totals{Plays: plays, PlayedMs: minutes * 60_000, Watchers: watchers, OriginalPlays: original, OriginalMs: originalMinutes * 60_000}
	}
	for days, want := range map[int][2]activity.Totals{
		7:   {totals(2, 30, 2, 1, 10), totals(1, 30, 1, 1, 30)},
		30:  {totals(4, 100, 2, 2, 40), totals(1, 50, 1, 1, 50)},
		90:  {totals(5, 150, 2, 3, 90), totals(1, 60, 1, 0, 0)},
		365: {totals(6, 210, 2, 3, 90), totals(1, 70, 1, 1, 70)},
	} {
		var c activity.Cards
		e.get(e.client, fmt.Sprintf("/stats/cards?days=%d&compare=true", days), &c)
		if c.Totals != want[0] || c.Previous == nil || *c.Previous != want[1] || c.People != 2 {
			t.Errorf("%d days: %+v of %d people against %s, want %+v against %+v", days, c.Totals, c.People, asJSON(t, c.Previous), want[0], want[1])
		}
		// The period before is that period's own, asked for then.
		e.at(now.Add(-time.Duration(days) * day))
		var then activity.Cards
		e.get(e.client, fmt.Sprintf("/stats/cards?days=%d", days), &then)
		e.at(now)
		var later activity.Cards
		e.get(e.client, fmt.Sprintf("/stats/cards?days=%d", 2*days), &later)
		if later.Plays != want[0].Plays+want[1].Plays || later.PlayedMs != want[0].PlayedMs+want[1].PlayedMs {
			t.Errorf("%d days and those before come to %+v", days, later.Totals)
		}
	}
	none := func(what, query string, c *http.Client) activity.Cards {
		t.Helper()
		var out activity.Cards
		if r := e.get(c, "/stats/cards?"+query, &out); out.Previous != nil || strings.Contains(string(r.Body), `"previous"`) {
			t.Errorf("%s has a period before: %s", what, asJSON(t, out.Previous))
		}
		return out
	}
	none("all time", "days=0&compare=true", e.client)
	none("a page that didn't ask", "days=7", e.client)
	// One person's figures are out of nobody.
	var mine activity.Cards
	e.get(e.member, "/stats/cards?days=30&compare=true", &mine)
	if mine.Totals != totals(1, 20, 1, 0, 0) || *mine.Previous != totals(1, 50, 1, 1, 50) || mine.People != 0 {
		t.Errorf("a member's: %s", asJSON(t, mine))
	}
	// Where plays are kept for less than twice the period, those of the one
	// before are not all there to compare with.
	e.tracker.SetConfig(activity.Config{RetentionDays: 59}) // from the first of 60 days, today among them
	var month activity.Cards
	if e.get(e.client, "/stats/cards?days=30&compare=true", &month); month.Previous == nil {
		t.Error("the 30 days before are kept, and missing")
	}
	e.tracker.SetConfig(activity.Config{RetentionDays: 58})
	none("a period before the kept one", "days=30&compare=true", e.client)
	var week activity.Cards
	e.get(e.client, "/stats/cards?days=7&compare=true", &week)
	if week.Previous == nil {
		t.Error("the week before is kept, and missing")
	}
}

// A number of days is today and the ones before it on the server's calendar,
// from midnight, wherever it is asked for: so a period's total is the sum of
// its days, and the period before ends where it begins.
func TestDaysAreTheSameEverywhere(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{})
	now := e.time() // 20 December, 8 in the evening
	midnight := func(daysAgo int) time.Time {
		return time.Date(2026, 12, 20-daysAgo, 0, 0, 0, 0, historyZone)
	}
	type watched struct {
		at      time.Time
		user    int64
		minutes int64
	}
	var plays []watched
	play := func(at time.Time) {
		w := watched{at, []int64{1, e.memberID}[len(plays)%2], int64(1 + len(plays)%7)}
		plays = append(plays, w)
		e.at(at)
		e.start(w.user, filmItem(int64(len(plays)), "A film"), 0, activity.Stream{Mode: "transcode"}).watch(time.Duration(w.minutes) * time.Minute).stop()
	}
	periods := []int{1, 7, 30, 90, 365}
	// The first minute of each period and of the one before it, and the last
	// minute before each.
	for _, days := range periods {
		for _, first := range []time.Time{midnight(days - 1), midnight(2*days - 1)} {
			play(first)
			play(first.Add(-time.Minute))
		}
	}
	play(now.Add(-time.Hour))
	play(now.Add(-24 * time.Hour))
	// One still running is in none of them until it ends.
	e.at(now.Add(-10 * time.Minute))
	running := e.start(1, filmItem(99, "Now"), 0, activity.Stream{}).watch(5 * time.Minute)
	e.at(now)

	// count totals the plays from one moment until another.
	count := func(user int64, from, before time.Time) (n, ms int64) {
		for _, w := range plays {
			if !w.at.Before(from) && w.at.Before(before) && (user == 0 || user == w.user) {
				n, ms = n+1, ms+w.minutes*60_000
			}
		}
		return n, ms
	}
	sum := func(rows ...[]int64) (n int64) {
		for _, r := range rows {
			for _, v := range r {
				n += v
			}
		}
		return n
	}
	for _, days := range periods {
		n, ms := count(0, midnight(days-1), now)
		before, beforeMs := count(0, midnight(2*days-1), midnight(days-1))
		var c activity.Cards
		e.get(e.client, fmt.Sprintf("/stats/cards?days=%d&compare=true&conversions=true", days), &c)
		if c.Plays != n || c.PlayedMs != ms || c.Previous == nil || c.Previous.Plays != before || c.Previous.PlayedMs != beforeMs {
			t.Errorf("%d days: %d plays, %d ms against %s; want %d, %d against %d, %d", days, c.Plays, c.PlayedMs, asJSON(t, c.Previous), n, ms, before, beforeMs)
		}
		var by, on int64
		for _, u := range c.TopUsers {
			by += u.Plays
		}
		for _, d := range c.TopDevices {
			on += d.Plays
		}
		if c.Conversions.Plays != n || by != n || on != n {
			t.Errorf("%d days: %d converted, %d by the people and %d on the devices, want %d", days, c.Conversions.Plays, by, on, n)
		}
		var both activity.Cards
		if e.get(e.client, fmt.Sprintf("/stats/cards?days=%d", 2*days), &both); both.Plays != n+before || both.PlayedMs != ms+beforeMs {
			t.Errorf("%d days and those before come to %d plays, %d ms, want %d, %d", days, both.Plays, both.PlayedMs, n+before, ms+beforeMs)
		}
		for by, want := range map[string]int64{"plays": n, "time": ms} {
			for _, bucket := range []string{"day", "month"} {
				var s activity.Series
				e.get(e.client, fmt.Sprintf("/stats/series?days=%d&by=%s&bucket=%s", days, by, bucket), &s)
				var got int64
				for _, l := range s.Lines {
					got += sum(l.Values)
				}
				if got != want || bucket == "day" && (len(s.Buckets) != days || s.Buckets[0] != midnight(days-1).Format(time.DateOnly)) {
					t.Errorf("%d days of %s by %s: %d over %d from %s, want %d", days, by, bucket, got, len(s.Buckets), s.Buckets[0], want)
				}
			}
			var h activity.Heatmap
			if e.get(e.client, fmt.Sprintf("/stats/heatmap?days=%d&by=%s", days, by), &h); sum(h.Values...) != want {
				t.Errorf("%d days of %s by the hour: %d, want %d", days, by, sum(h.Values...), want)
			}
		}
		var page activity.Page
		if e.get(e.client, fmt.Sprintf("/history?days=%d&limit=500", days), &page); int64(page.Total) != n || page.PlayedMs != ms {
			t.Errorf("the history of %d days: %d, %d ms, want %d, %d", days, page.Total, page.PlayedMs, n, ms)
		}
	}

	var list struct{ Items []activity.UserSummary }
	e.get(e.client, "/activity/users", &list)
	for _, u := range list.Items {
		var d activity.UserDetail
		e.get(e.client, fmt.Sprintf("/activity/users/%d", u.User.ID), &d)
		for i, from := range []time.Time{now.Add(-24 * time.Hour), midnight(6), midnight(29), {}} { // the last day in hours
			n, ms := count(u.User.ID, from, now)
			if w := d.Windows[i]; w.Plays != n || w.PlayedMs != ms {
				t.Errorf("%s, %s: %d plays, %d ms, want %d, %d", u.User.Name, w.Label, w.Plays, w.PlayedMs, n, ms)
			}
		}
		if *u.Last30Days != d.Windows[2] {
			t.Errorf("%s in the list: %+v, want %+v", u.User.Name, *u.Last30Days, d.Windows[2])
		}
	}

	// It counts once it ends, and at midnight the periods move on with nobody
	// watching anything.
	running.stop()
	today, _ := count(0, midnight(0), now)
	for when, want := range map[time.Time]int64{now: today + 1, midnight(-1).Add(-time.Second): today + 1, midnight(-1): 0} {
		e.at(when)
		var c activity.Cards
		if e.get(e.client, "/stats/cards?days=1", &c); c.Plays != want {
			t.Errorf("at %s, today has %d plays, want %d", when, c.Plays, want)
		}
	}
}

// The list of people says of each what their own page does.
func TestPeopleInOneRequest(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	_, third := securityTestUser(t, e.testEnv, "newcomer")
	now := e.time()
	play := func(ago int, user int64, item activity.Item, device string, minutes int) {
		t.Helper()
		e.at(now.AddDate(0, 0, -ago))
		id, err := e.tracker.Begin(t.Context(), activity.Start{UserID: user, UserName: "x", RecordHistory: true, Item: item, DurationMs: 7_200_000,
			Device: activity.DeviceFrom(device, device, "", "", "", ""), IP: netip.MustParseAddr("192.168.1.20"), Stream: activity.Stream{Mode: "direct"}})
		if err != nil {
			t.Fatal(err)
		}
		p := &sitting{e: e, id: id, user: user}
		p.report(activity.StatePlaying, 0)
		p.watch(time.Duration(minutes) * time.Minute).stop()
	}
	play(90, 1, filmItem(1, "Heat"), "Laptop", 100)
	play(31, 1, filmItem(1, "Heat"), "Laptop", 100)
	// What the admin plays most often isn't what they watch longest.
	for i := range 3 {
		play(25-i, 1, filmItem(3, "Thief"), "Phone", 3)
	}
	play(20, 1, episodeItem(5, 9, "The Bear", "System"), "Laptop", 20)
	play(19, 1, episodeItem(6, 9, "The Bear", "Hands"), "Laptop", 40)
	play(10, 1, filmItem(2, "Ronin"), "Laptop", 15)
	play(8, 1, filmItem(4, "Collateral"), "Laptop", 1)
	play(50, e.memberID, filmItem(2, "Ronin"), "Tablet", 30)
	e.at(now)

	var people struct {
		Items []activity.UserSummary `json:"items"`
	}
	raw := string(e.get(e.client, "/activity/users", &people).Body)
	if len(people.Items) != 3 {
		t.Fatalf("people = %s", raw)
	}
	for _, p := range people.Items {
		// Their own page says the same of them, and more.
		var own activity.UserDetail
		e.get(e.client, fmt.Sprintf("/activity/users/%d", p.User.ID), &own)
		if list, page := asJSON(t, p.Habits), asJSON(t, own.Habits); list != page {
			t.Errorf("%s: the list says %s, their page %s", p.User.Name, list, page)
		}
		if p.Last30Days == nil || *p.Last30Days != own.Windows[2] || p.Last30Days.Days != 30 {
			t.Errorf("%s: last 30 days %s, their page's window %+v", p.User.Name, asJSON(t, p.Last30Days), own.Windows[2])
		}
		for _, all := range [][]activity.StatItem{own.TopShows, own.TopMovies} {
			if !slices.IsSortedFunc(all, func(a, b activity.StatItem) int { return int(b.PlayedMs - a.PlayedMs) }) {
				t.Errorf("%s's favourites aren't by time watched: %s", p.User.Name, asJSON(t, all))
			}
		}
		if (p.LastPlayed == nil) != (own.LastPlayed == nil) || p.LastPlayed != nil && p.LastPlayed.ID != own.LastPlayed.ID {
			t.Errorf("%s: last played %s, their page says %s", p.User.Name, asJSON(t, p.LastPlayed), asJSON(t, own.LastPlayed))
		}
		titles := []string{}
		for _, s := range p.TopTitles {
			titles = append(titles, s.Title)
		}
		want, device := []string{}, ""
		switch p.User.ID {
		case 1:
			want, device = []string{"The Bear", "Ronin", "Thief"}, "Laptop"
		case e.memberID: // nothing in the last 30 days
			if p.LastPlayed == nil || p.LastPlayed.Item.Title != "Ronin" || own.TopMovies[0].Title != "Ronin" {
				t.Errorf("the member last played %s", asJSON(t, p.LastPlayed))
			}
		case third.ID:
			if *p.Last30Days != (activity.Window{Label: "Last 30 days", Days: 30}) {
				t.Errorf("the newcomer's last 30 days: %+v", p.Last30Days)
			}
		}
		got := ""
		if p.TopDevice != nil {
			got = p.TopDevice.Title
		}
		if !slices.Equal(titles, want) || got != device {
			t.Errorf("%s watches %q on %q, want %q on %q", p.User.Name, titles, got, want, device)
		}
	}
	if top := people.Items; top[0].TopTitles[0].ShowID == nil || *top[0].TopTitles[0].ShowID != 9 || top[0].TopTitles[0].PlayedMs != 3_600_000 || top[0].TopTitles[1].MovieID == nil {
		t.Errorf("the admin's titles: %s", asJSON(t, top[0].TopTitles))
	}
	if r := doJSON(t, e.member, http.MethodGet, e.URL+"/api/activity/users", "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("a member reads the list of people -> %d", r.StatusCode)
	}
}

// The reasons count the converted plays only, a sound setting among them,
// and the history kept to one of them has just the plays it counted.
func TestHistoryByReasonAgreesWithTheStatistics(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	now := e.time()
	boosted := playback.AudioEffects{Dialogue: playback.EffectHigh}.Reasons()
	streams := []struct {
		title  string
		ago    int
		stream activity.Stream
	}{
		{"Direct", 1, activity.Stream{Mode: "direct"}},
		{"Repackaged", 1, activity.Stream{Mode: "remux", Reasons: []string{"client cannot play the mkv container"}}},
		{"Boosted", 1, activity.Stream{Mode: "audio", Reasons: boosted}},
		{"Boosted in a Matroska", 2, activity.Stream{Mode: "audio", Reasons: append([]string{"client cannot play the mkv container"}, boosted...)}},
		{"Boosted, and DTS", 3, activity.Stream{Mode: "audio", Reasons: append([]string{"client cannot decode dts audio"}, boosted...)}},
		{"VP9", 4, activity.Stream{Mode: "transcode", Reasons: []string{"client cannot decode vp9 video", "3840x2160 exceeds the client's 1920x1080"}}},
		{"Smaller", 5, activity.Stream{Mode: "transcode", Quality: "720", Reasons: []string{"1920x1080 exceeds the client's 1280x720"}}},
		{"Automatic", 20, activity.Stream{Mode: "transcode", Quality: "auto", Step: "480", Reasons: []string{"bitrate 8000 kb/s exceeds the client's 1500 kb/s"}}},
		{"Burned in", 60, activity.Stream{Mode: "transcode", Reasons: []string{"subtitle burn-in requested"}}},
		{"Unsaid", 60, activity.Stream{Mode: "transcode"}},
	}
	for i, s := range streams {
		e.at(now.AddDate(0, 0, -s.ago).Add(-time.Duration(i) * time.Hour))
		user := int64(1)
		if i%3 == 2 {
			user = e.memberID
		}
		e.start(user, filmItem(int64(i+1), s.title), 0, s.stream).watch(time.Minute).stop()
	}
	e.at(now)
	counted := map[string]bool{}
	for _, days := range []int{0, 7, 30, 90} {
		for who, c := range map[string]*http.Client{"admin": e.client, "member": e.member} {
			var cards activity.Cards
			e.get(c, fmt.Sprintf("/stats/cards?days=%d&conversions=true", days), &cards)
			if cards.Conversions.Plays != cards.Plays-cards.OriginalPlays {
				t.Errorf("%s, %d days: %d converted of %d, and %d played as they are", who, days, cards.Conversions.Plays, cards.Plays, cards.OriginalPlays)
			}
			stats := map[string]int64{}
			for _, r := range cards.Conversions.Reasons {
				stats[r.Reason] = r.Plays
				counted[r.Reason] = true
			}
			for _, kind := range playback.ReasonKinds {
				var page activity.Page
				e.get(c, fmt.Sprintf("/history?days=%d&reason=%s", days, kind), &page)
				if page.Total != stats[kind] || int64(len(page.Items)) != stats[kind] {
					t.Errorf("%s, %d days: %s has %d plays in the history (%q), and the statistics count %d", who, days, kind, page.Total, seen(page), stats[kind])
				}
				csv := string(e.get(c, fmt.Sprintf("/history.csv?days=%d&reason=%s", days, kind), nil).Body)
				if n := int64(strings.Count(csv, "\n") - 1); n != stats[kind] {
					t.Errorf("%s, %d days: the export of %s has %d plays, not %d", who, days, kind, n, stats[kind])
				}
			}
		}
	}
	for _, kind := range []string{playback.ReasonSoundSettings, playback.ReasonAudioFormat, playback.ReasonVideoFormat, playback.ReasonResolution, playback.ReasonSmaller, playback.ReasonSubtitles, playback.ReasonOther} {
		if !counted[kind] {
			t.Errorf("no play counted as %s", kind)
		}
	}
	var page activity.Page
	e.get(e.client, "/history?reason=sound-settings", &page)
	if !slices.Equal(seen(page), []string{"Boosted", "Boosted in a Matroska"}) {
		t.Errorf("converted for a sound setting: %q", seen(page))
	}
	e.get(e.client, "/history?reason=container&grouped=false", &page)
	if !slices.Equal(seen(page), []string{"Boosted in a Matroska"}) {
		t.Errorf("a file type as one of a conversion's reasons: %q", seen(page))
	}
}

// The reasons a history can be kept to are the ones the statistics list.
func TestHistoryTakesEveryReason(t *testing.T) {
	t.Parallel()
	f, _ := reflect.TypeFor[HistoryInput]().FieldByName("Reason")
	if got, want := f.Tag.Get("enum"), ","+strings.Join(playback.ReasonKinds, ","); got != want {
		t.Errorf("reason takes %q, want %q", got, want)
	}
}
