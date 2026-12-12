package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/events"
)

// shortlistLine is a title on Tonight's shortlist, as the request numbers
// it.
var shortlistLine = regexp.MustCompile(`(?m)^(\d+)\. (.+?) \(`)

// pickByTitle answers a day's picks with the shortlist's titles named, in
// order, and a number that isn't on it and one twice, which are dropped.
func pickByTitle(titles ...string) func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error) {
	return func(_ context.Context, _ ai.Person, _ ai.Feature, r ai.Request) (ai.Reply, error) {
		number := map[string]int{}
		for _, m := range shortlistLine.FindAllStringSubmatch(r.Input, -1) {
			n, _ := strconv.Atoi(m[1])
			number[m[2]] = n
		}
		var picks []map[string]any
		for _, t := range titles {
			if n, ok := number[t]; ok {
				picks = append(picks, map[string]any{"number": n, "reason": "Because you liked a comedy, and this one is " + t + " with a long tail of extra words."})
			}
		}
		if len(picks) > 0 {
			picks = append(picks, map[string]any{"number": 999, "reason": "Not on the list."}, picks[0])
		}
		return aitest.Form(map[string]any{"picks": picks}), nil
	}
}

func homeRowsOf(t *testing.T, srv *testEnv, c *http.Client) []ScreenRow {
	t.Helper()
	var home HomeData
	if r := doJSON(t, c, http.MethodGet, srv.URL+"/api/home?arranged=true", "", &home); r.StatusCode != http.StatusOK {
		t.Fatalf("getHome: %d %s", r.StatusCode, r.Body)
	}
	return home.Rows
}

func tonightRow(rows []ScreenRow) *ScreenRow {
	for i := range rows {
		if rows[i].Tonight != nil {
			return &rows[i]
		}
	}
	return nil
}

// waitForTonight waits for tonight.changed to reach a person.
func waitForTonight(t *testing.T, sub <-chan events.Event, userID int64) {
	t.Helper()
	for {
		ev := waitForEvent(t, sub, TonightChangedEvent)
		if ev.To != nil && ev.To.UserID == userID {
			return
		}
	}
}

// Opening Home makes the day's picks in the background, once; the row
// then carries each card's reason and when they were made, and the list
// routes leave it alone.
func TestTonight(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	seedViewingShow(t, srv, 8820, "Brass Comet", "TV-14")
	member, m := securityTestUser(t, srv, "member")
	seedExec(t, srv, `INSERT INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES (?, 'movie', (SELECT id FROM movies WHERE tmdb_id = 7702), 1, ?)`,
		m.ID, db0(time.Now().Add(-48*time.Hour)))
	g.Respond(pickByTitle("Night Ferry", "Copper Fox"))
	sub, stop := srv.bus.Subscribe()
	defer stop()

	if row := tonightRow(homeRowsOf(t, srv, member)); row != nil {
		t.Errorf("a Tonight row before any picks: %+v", row)
	}
	waitForTonight(t, sub, m.ID)
	calls := g.CallsFor(ai.Tonight)
	if len(calls) != 1 {
		t.Fatalf("%d calls, want 1", len(calls))
	}
	in := calls[0].Request.Input
	finished, shortlist, _ := strings.Cut(in, "Shortlist:")
	if !strings.Contains(finished, "Velvet Tide (1995)") || strings.Contains(shortlist, "Velvet Tide") {
		t.Errorf("finished titles and the shortlist:\n%s", in)
	}
	for _, want := range []string{"Copper Fox", "Night Ferry", "Brass Comet"} {
		if !strings.Contains(shortlist, want) {
			t.Errorf("the shortlist left out %s:\n%s", want, in)
		}
	}

	row := tonightRow(homeRowsOf(t, srv, member))
	if row == nil {
		t.Fatal("no Tonight row after the picks")
	}
	var titles, reasons []string
	for _, it := range row.Items {
		titles, reasons = append(titles, it.Title), append(reasons, it.Reason)
	}
	if !slices.Equal(titles, []string{"Night Ferry", "Copper Fox"}) {
		t.Errorf("picks: %v", titles)
	}
	for _, r := range reasons {
		if !strings.HasPrefix(r, "Because you liked a comedy") || len(strings.Fields(r)) > tonightReasonWords || !strings.HasSuffix(r, "…") {
			t.Errorf("reason %q", r)
		}
	}
	today := time.Now().Format(time.DateOnly)
	if row.Tonight.State != "on" || row.Tonight.Day != today || row.Tonight.PickedAt == nil || row.SeeAll != nil ||
		row.Source == nil || row.Source.Kind != "tonight" || row.Style != RowStyleWide || !strings.Contains(row.Subtitle, "the last 1 you finished") {
		t.Errorf("row: %+v %+v", row, row.Tonight)
	}
	if n := len(g.CallsFor(ai.Tonight)); n != 1 {
		t.Errorf("Home opened again made the picks again: %d calls", n)
	}

	var got Tonight
	if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/me/tonight", "", &got); r.StatusCode != http.StatusOK {
		t.Fatalf("getTonight: %d %s", r.StatusCode, r.Body)
	}
	if got.State != "on" || got.ListID != row.ListID || len(got.Picks) != 2 || got.Picks[0].Reason == "" {
		t.Errorf("getTonight: %+v", got)
	}

	// Edit rows places it; the list routes don't change it.
	var layout RowLayout
	doJSON(t, member, http.MethodGet, srv.URL+"/api/me/rows/home", "", &layout)
	if !slices.ContainsFunc(layout.Rows, func(e RowLayoutEntry) bool { return e.ListID == row.ListID && e.Shown }) {
		t.Errorf("layout: %+v", layout.Rows)
	}
	listPath := fmt.Sprintf("%s/api/lists/%d", srv.URL, row.ListID)
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		if r := doJSON(t, member, method, listPath, `{"name":"Mine"}`, nil); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s the Tonight list: %d %s", method, r.StatusCode, r.Body)
		}
	}
	var mine MediaListsOutput
	doJSON(t, member, http.MethodGet, srv.URL+"/api/lists", "", &mine.Body)
	if slices.ContainsFunc(mine.Body.Items, func(l MediaList) bool { return l.ID == row.ListID }) {
		t.Errorf("listMediaLists has the Tonight list")
	}
}

func db0(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// A call that fails keeps the last picks and says why.
func TestTonightFailure(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	member, m := securityTestUser(t, srv, "member")
	g.Fail(ai.Tonight, &ai.Error{Reason: ai.ReasonProvider, Key: &ai.Key{Whose: ai.Server, Provider: ai.Anthropic}, Detail: "Anthropic didn't answer in time"})
	sub, stop := srv.bus.Subscribe()
	defer stop()
	homeRowsOf(t, srv, member)
	waitForTonight(t, sub, m.ID)
	var got Tonight
	doJSON(t, member, http.MethodGet, srv.URL+"/api/me/tonight", "", &got)
	if got.State != "stale" || got.Failure == nil || got.Failure.Reason != "provider" || got.Failure.Detail != "Anthropic didn't answer in time" || len(got.Picks) != 0 {
		t.Errorf("after a failure: %+v %+v", got, got.Failure)
	}
	// Not tried again the same day.
	homeRowsOf(t, srv, member)
	if n := len(g.CallsFor(ai.Tonight)); n != 1 {
		t.Errorf("%d calls, want 1", n)
	}
}

// Off and never answered, Home offers it after Continue watching; Not
// now takes the offer away for good.
func TestTonightOffer(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	member, m := securityTestUser(t, srv, "member")
	g.Fail(ai.Tonight, ai.ErrTurnedOff)
	rows := homeRowsOf(t, srv, member)
	row := tonightRow(rows)
	if row == nil || row.ID != rowTonight || row.Style != RowStyleOffer || row.Tonight.State != "offer" || len(row.Items) != 0 {
		t.Fatalf("the offer: %+v", rows)
	}
	var got Tonight
	if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/me/tonight", "", &got); r.StatusCode != http.StatusOK || got.State != "offer" {
		t.Errorf("getTonight: %d %+v", r.StatusCode, got)
	}
	// The person's switch is the keys area's; until it is built the
	// route says so, and nothing changes.
	r := doJSON(t, member, http.MethodPut, srv.URL+"/api/me/tonight", `{"on":false}`, nil)
	if r.StatusCode != http.StatusNotImplemented && r.StatusCode != http.StatusOK {
		t.Errorf("setTonight: %d %s", r.StatusCode, r.Body)
	}
	if err := turnTonight(auth.WithUser(t.Context(), auth.User{ID: m.ID}), viewingDeps(srv), auth.User{ID: m.ID}, false); err != nil {
		t.Fatal(err)
	}
	if row := tonightRow(homeRowsOf(t, srv, member)); row != nil {
		t.Errorf("the offer after Not now: %+v", row)
	}
	got = Tonight{}
	doJSON(t, member, http.MethodGet, srv.URL+"/api/me/tonight", "", &got)
	if got.State != "off" {
		t.Errorf("getTonight after Not now: %+v", got)
	}
	if n := len(g.CallsFor(ai.Tonight)); n != 0 {
		t.Errorf("%d calls with Tonight off", n)
	}

	// Someone who can't have it at all is refused, and offered nothing.
	g.Fail(ai.Tonight, ai.ErrNoAccess)
	if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/me/tonight", "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("getTonight without access: %d", r.StatusCode)
	}
}

// Turning Tonight off takes its row, picks and list away.
func TestTonightTurnedOff(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	member, m := securityTestUser(t, srv, "member")
	g.Respond(pickByTitle("Copper Fox"))
	sub, stop := srv.bus.Subscribe()
	defer stop()
	homeRowsOf(t, srv, member)
	waitForTonight(t, sub, m.ID)
	if tonightRow(homeRowsOf(t, srv, member)) == nil {
		t.Fatal("no row")
	}
	if err := turnTonight(auth.WithUser(t.Context(), auth.User{ID: m.ID}), viewingDeps(srv), auth.User{ID: m.ID}, false); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = srv.conn.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM media_lists WHERE source_kind = 'tonight') + (SELECT COUNT(*) FROM ai_tonight_picks)`).Scan(&n)
	if n != 0 {
		t.Errorf("%d lists and picks left", n)
	}
	var answered int
	_ = srv.conn.QueryRowContext(t.Context(), `SELECT answered FROM ai_tonight WHERE user_id = ?`, m.ID).Scan(&answered)
	if answered != 1 {
		t.Errorf("answered = %d", answered)
	}
}

// What a person can't watch is never on their shortlist, in what they
// finished as sent, or among their picks.
func TestTonightLimits(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	w := seedLimitsWorld(t, srv)
	g.Respond(pickByTitle("Lantern Kite", "Zebrahidden Night", "Harbour Lights"))
	sub, stop := srv.bus.Subscribe()
	defer stop()
	homeRowsOf(t, srv, w.member)
	waitForTonight(t, sub, w.memberID)
	for _, c := range g.CallsFor(ai.Tonight) {
		if strings.Contains(strings.ToLower(c.Request.Input), leakMarker) {
			t.Errorf("the request named a hidden title:\n%s", c.Request.Input)
		}
	}
	r := doJSON(t, w.member, http.MethodGet, srv.URL+"/api/me/tonight", "", nil)
	if strings.Contains(strings.ToLower(string(r.Body)), leakMarker) {
		t.Errorf("getTonight gave a hidden title away: %s", r.Body)
	}
}

// viewingDeps are the services a test calls the viewers' functions with
// directly, on the test server's database and bus.
func viewingDeps(srv *testEnv) Deps {
	d := Deps{Queries: srv.q, Conn: srv.conn, Bus: srv.bus}
	d.AI.Viewing = AIViewingDeps{state: newViewingState(context.Background())}
	return d
}
