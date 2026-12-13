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
	// A pick from the last time that the person never started.
	seedExec(t, srv, `INSERT INTO ai_tonight_picks (user_id, rank, media_type, tmdb_id, reason) VALUES (?, 1, 'movie', 7703, 'Before.')`, m.ID)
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
	if !strings.Contains(finished, "- Velvet Tide (1995) · movie · Comedy, Drama · 2 days ago\n") || strings.Contains(shortlist, "Velvet Tide") {
		t.Errorf("finished titles and the shortlist:\n%s", in)
	}
	if !strings.Contains(shortlist, "Brass Comet (2012) · show · Drama, Mystery · 2 seasons · rated 7.8 · TV-14") {
		t.Errorf("a show's line:\n%s", in)
	}
	ferry := ""
	for _, line := range shortlistLine.FindAllStringSubmatch(in, -1) {
		if line[2] == "Night Ferry" {
			ferry = line[1]
		}
	}
	if ferry == "" || !strings.Contains(in, "\nPicked for them last time and not started since: "+ferry+"\n") {
		t.Errorf("last time's pick, number %s, isn't named as one:\n%s", ferry, in)
	}
	if schema := string(calls[0].Request.Schema); ai.CheckSchema(calls[0].Request.Schema) != nil || !strings.Contains(schema, `"required":["taste","picks"`) ||
		strings.Index(schema, `"taste":{`) > strings.Index(schema, `"picks":{`) {
		t.Errorf("the form asks for the taste before the picks: %s", schema)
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
	// The address's name starts in lower case; a detail reaches the app
	// as a whole sentence all the same.
	g.Fail(ai.Tonight, &ai.Error{Reason: ai.ReasonProvider, Key: &ai.Key{Whose: ai.Server, Provider: ai.Compatible}, Detail: "this server's own model didn't answer in time"})
	sub, stop := srv.bus.Subscribe()
	defer stop()
	homeRowsOf(t, srv, member)
	waitForTonight(t, sub, m.ID)
	var got Tonight
	doJSON(t, member, http.MethodGet, srv.URL+"/api/me/tonight", "", &got)
	if got.State != "stale" || got.Failure == nil || got.Failure.Reason != "provider" || got.Failure.Detail != "This server's own model didn't answer in time." || len(got.Picks) != 0 {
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
	// Not now. The route turns the person's switch first, which is the
	// core's and not behind this stand-in Gateway: TestTonightSwitch asks
	// the route itself, on the real one.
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

// The shortlist is mostly what is most like what the person finished
// lately, and keeps a third for everything else, a kind at a time, their
// watchlist and what is new first: a run of one kind doesn't leave only
// that kind to pick from.
func TestTonightShortlistSpread(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	old := now.Add(-400 * 24 * time.Hour)
	var items []BrowseItem
	id := int64(0)
	add := func(n int, kind, title string, rating float64, genres ...string) {
		for i := range n {
			id++
			items = append(items, BrowseItem{Kind: kind, ID: id, TMDBID: id, Title: fmt.Sprintf("%s %d", title, i+1), Genres: genres, Rating: rating, AddedAt: old})
		}
	}
	add(300, "movie", "Stand-up", 8.5, "Comedy")
	add(20, "movie", "Western", 7.0, "Western")
	add(20, "show", "Thriller", 6.5, "Thriller", "Drama")
	add(3, "movie", "Plain", 5.0)
	wanted := BrowseItem{Kind: "movie", ID: 9001, TMDBID: 9001, Title: "On the watchlist", Genres: []string{"Western"}, Rating: 3.0, AddedAt: old, Watchlisted: true}
	fresh := BrowseItem{Kind: "show", ID: 9002, TMDBID: 9002, Title: "Just added", Genres: []string{"Thriller"}, Rating: 3.0, AddedAt: now.Add(-24 * time.Hour)}
	items = append(items, wanted, fresh)
	finished := []BrowseItem{{Kind: "movie", ID: 8000, TMDBID: 8000, Title: "A special", Genres: []string{"Comedy"}}}
	got := tonightShortlistOf(items, finished, []time.Time{now.Add(-24 * time.Hour)}, now)
	if len(got) != tonightShortlist {
		t.Fatalf("%d on the shortlist, want %d", len(got), tonightShortlist)
	}
	count := map[string]int{}
	for i, it := range got {
		count[tonightKind(it)]++
		if i < tonightLike && tonightKind(it) != "movie comedy" {
			t.Fatalf("number %d is %s, among those most like what they finished", i+1, it.Title)
		}
	}
	if count["movie comedy"] > tonightLike+15 || count["movie western"] < 15 || count["show thriller"] < 15 || count["movie"] != 3 {
		t.Errorf("the shortlist's kinds: %v", count)
	}
	// What the person asked for and what is new come first of their kind,
	// whatever their score.
	at := func(title string) int {
		return slices.IndexFunc(got, func(it BrowseItem) bool { return it.Title == title })
	}
	if w, f := at("On the watchlist"), at("Just added"); w < tonightLike || w > tonightLike+4 || f < tonightLike || f > tonightLike+4 {
		t.Errorf("the watchlist title is number %d and the new one %d, want just after %d", w+1, f+1, tonightLike)
	}
	// With nothing finished there is no taste to keep to: the best first.
	if got := tonightShortlistOf(items, nil, nil, now); len(got) != tonightShortlist || tonightKind(got[0]) != "movie comedy" || tonightKind(got[tonightShortlist-1]) != "movie comedy" {
		t.Errorf("with nothing finished: %s to %s", got[0].Title, got[len(got)-1].Title)
	}
}

// What a day's request says of each title: when it was watched and
// whether a show is still going, what on the shortlist is new or asked
// for, and which of last time's picks weren't started.
func TestTonightInput(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.Local)
	one, none := int64(1), int64(0)
	watched := []tonightWatched{
		{item: BrowseItem{Kind: "show", Title: "Brass Comet", Year: 2012, Genres: []string{"Drama"}}, at: now.Add(-3 * time.Hour), left: &one},
		{item: BrowseItem{Kind: "show", Title: "Glass Orchard", Year: 2019}, at: now.Add(-20 * 24 * time.Hour), left: &none},
		{item: BrowseItem{Kind: "movie", Title: "Velvet Tide", Year: 1995}, at: now.Add(-100 * 24 * time.Hour)},
	}
	shortlist := []BrowseItem{
		{Kind: "movie", Title: "Copper Fox", Year: 2001, Genres: []string{"Comedy"}, RuntimeMin: 95, Rating: 7, ContentRating: "PG", Watchlisted: true, AddedAt: now.Add(-time.Hour), Overview: "A fox."},
		{Kind: "show", Title: "Night Ferry", SeasonCount: 1, AddedAt: now.Add(-48 * time.Hour)},
		{Kind: "movie", Title: "Old Film", AddedAt: now.Add(-900 * time.Hour)},
	}
	got := tonightInput(now, true, watched, shortlist, []int{2, 3})
	want := "Today: Saturday 12 December 2026, evening\n\nWatched lately, newest first:\n" +
		"- Brass Comet (2012) · show · Drama · today · still watching, 1 episode left\n" +
		"- Glass Orchard (2019) · show · 2 weeks ago · finished all of it\n" +
		"- Velvet Tide (1995) · movie · 3 months ago\n" +
		"\nShortlist:\n" +
		"1. Copper Fox (2001) · movie · Comedy · 95 min · rated 7.0 · PG · on their watchlist · A fox.\n" +
		"2. Night Ferry · show · 1 season · new in the library\n" +
		"3. Old Film · movie\n" +
		"\nPicked for them last time and not started since: 2, 3\n"
	if got != want {
		t.Errorf("the request:\n%s\nwant:\n%s", got, want)
	}
	for _, part := range []string{"taste", "picks", "reason", "asks", "no more than five picks share their first genre", "never more than twelve", "bring back three of them at most"} {
		if !strings.Contains(tonightInstructions, part) {
			t.Errorf("the instructions don't say %q", part)
		}
	}
}
