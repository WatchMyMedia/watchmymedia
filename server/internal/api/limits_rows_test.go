package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
)

// The lists the leak walk reads by id, made with these ids so its paths
// can name them.
const (
	limitsListID           = 9901 // the household's list on Home
	limitsWatchlistID      = 9902 // the member's watchlist
	limitsAdminWatchlistID = 9903 // the admin's own watchlist
)

// limitsRowReads are the walk's reads of what seedLimitsRows makes, which
// it can't make up from the API's description: the new-episode feed from
// its start, the movie library's arranged rows and the lists' pages.
var limitsRowReads = []string{
	"/api/me/new-episodes?after=0",
	"/api/libraries/1/rows?arranged=true",
	fmt.Sprintf("/api/lists/%d", limitsListID),
	fmt.Sprintf("/api/lists/%d/entries", limitsListID),
	fmt.Sprintf("/api/lists/%d/entries?mediaType=movie&sort=title", limitsListID),
	fmt.Sprintf("/api/lists/%d", limitsWatchlistID),
	fmt.Sprintf("/api/lists/%d/entries", limitsWatchlistID),
	fmt.Sprintf("/api/lists/%d/entries", limitsAdminWatchlistID),
}

// seedLimitsRows adds to limitsWorld, before the member's limits are saved,
// what rows are made of, on both sides of the limits:
//
//   - a household list on Home holding the hidden film and show, the
//     visible film, a film the library doesn't have and one TMDB couldn't
//     find;
//   - the member's watchlist, with the hidden film, a film the library
//     doesn't have and the visible film;
//   - a second episode of the hidden show, which the member hasn't
//     finished, and new arrivals for it and for the visible show, both of
//     which the member follows;
//   - the admin's own rows (Continue watching, a follow, a watchlist) with
//     the hidden film and show, which seeing the server as the member
//     leaves out.
func seedLimitsRows(t *testing.T, srv *testEnv, w limitsWorld) {
	t.Helper()
	ctx := t.Context()
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := srv.conn.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	one := func(q string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := srv.conn.QueryRowContext(ctx, q, args...).Scan(&id); err != nil {
			t.Fatal(q, err)
		}
		return id
	}
	now := time.Now()
	at := func(d time.Duration) string { return db.FormatTime(now.Add(-d)) }
	admin := one(`SELECT id FROM users WHERE name = 'admin'`)

	// A household list on Home.
	exec(`INSERT INTO media_lists (id, owner_id, created_by, screen, name, source_kind, params, media_type, fetched_at)
		VALUES (?, NULL, ?, 'home', 'Weekend picks', 'import', '{"format":"lines"}', 'all', ?)`, limitsListID, admin, at(time.Hour))
	for _, e := range []struct {
		rank      int
		mediaType string
		tmdb      any
		title     string
		poster    string
	}{
		{1, "movie", w.hiddenTMDB, "Zebrahidden Night", "/" + leakMarker + ".jpg"},
		{2, "tv", w.hiddenShowTMDB, "Zebrahidden Harbour", "/" + leakMarker + "-show.jpg"},
		{3, "movie", int64(9601), "Lantern Kite", "/vis.jpg"},
		{4, "movie", int64(9998), "Zebrahidden Missing", "/" + leakMarker + "-missing.jpg"},
		{5, "movie", nil, "Zebrahidden Unknown", ""},
	} {
		exec(`INSERT INTO media_list_entries (list_id, rank, media_type, tmdb_id, title, year, poster_path) VALUES (?, ?, ?, ?, ?, 2001, NULLIF(?, ''))`,
			limitsListID, e.rank, e.mediaType, e.tmdb, e.title, e.poster)
	}

	// Watchlists: the member's, and the admin's own.
	watchlist := func(id, owner int64, name string, entries ...[3]any) {
		exec(`INSERT INTO media_lists (id, owner_id, created_by, screen, name, source_kind, media_type, entry_limit, remove_watched, fetched_at)
			VALUES (?, ?, ?, 'home', ?, 'watchlist', 'all', 500, 1, ?)`, id, owner, owner, name, at(time.Hour))
		for i, e := range entries {
			exec(`INSERT INTO media_list_entries (list_id, rank, media_type, tmdb_id, title, year, poster_path, added_at) VALUES (?, ?, 'movie', ?, ?, 2001, ?, ?)`,
				id, i+1, e[0], e[1], e[2], at(time.Duration(i+1)*time.Hour))
		}
	}
	watchlist(limitsWatchlistID, w.memberID, "Watchlist",
		[3]any{w.hiddenTMDB, "Zebrahidden Night", "/" + leakMarker + ".jpg"},
		[3]any{int64(9997), "Zebrahidden Wish", "/" + leakMarker + "-wish.jpg"},
		[3]any{int64(9601), "Lantern Kite", "/vis.jpg"})
	watchlist(limitsAdminWatchlistID, admin, "Admin's picks",
		[3]any{w.hiddenTMDB, "Zebrahidden Night", "/" + leakMarker + ".jpg"})

	// A second episode of the hidden show, and what arrived this hour.
	season := one(`SELECT id FROM seasons WHERE show_id = ?`, w.hiddenShow)
	second := exec(`INSERT INTO episodes (season_id, show_id, number, title, overview, air_date) VALUES (?, ?, 2, 'Zebrahidden Second', 'Zebrahidden Second overview', '2026-11-21')`,
		season, w.hiddenShow)
	f := exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status)
		VALUES (?, '/t/Zebrahidden Harbour/Season 01/S01E02.mkv', 500, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}', 720, 1280, 'h264', 'matroska', 5000, ?, 'matched')`,
		w.tvLib, at(time.Hour))
	exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, second, f)
	exec(`INSERT INTO episode_arrivals (tmdb_id, season, number, episode_id, arrived_at, quiet) VALUES (?, 1, 2, ?, ?, 0), (?, 1, 1, ?, ?, 0)`,
		w.hiddenShowTMDB, second, at(time.Hour), int64(9701), w.visibleEpisode, at(50*time.Minute))

	// The admin's own rows.
	exec(`INSERT INTO watch_state (user_id, item_type, item_id, media_file_id, position_ms, duration_ms, updated_at)
		VALUES (?, 'movie', ?, ?, 60000, 600000, ?)`, admin, w.ratedMovie, w.hiddenFile, at(time.Hour))
	exec(`INSERT INTO show_follows (user_id, tmdb_id, title) VALUES (?, ?, 'Zebrahidden Harbour')`, admin, w.hiddenShowTMDB)
}

// noMarker fails when a reply names a hidden title.
func noMarker(t *testing.T, what string, body []byte) {
	t.Helper()
	if strings.Contains(strings.ToLower(string(body)), leakMarker) {
		t.Errorf("%s gives a hidden title away: %.400s", what, body)
	}
}

// Home's rows and Continue watching are cut to size in SQL, so hiding
// titles leaves them as full as before rather than short: here the newest
// films and shows, and the films last played, are the hidden ones.
func TestLimitsRowsStayFull(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ctx := t.Context()
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := srv.conn.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	now := time.Now()
	ago := func(d time.Duration) string { return db.FormatTime(now.Add(-d)) }
	tv := exec(`INSERT INTO libraries (type, name, path) VALUES ('tv', 'TV Shows', '/t')`)
	member, account := securityTestUser(t, srv, "limited")
	admin := int64(1)

	// 25 PG films, then 6 R films added and released after them.
	movie := func(i int, title, rating string, added time.Duration) (int64, int64) {
		id := exec(`INSERT INTO movies (library_id, tmdb_id, title, year, release_date, genres, poster_path, content_rating, overview, credits)
			VALUES (1, ?, ?, 2001, ?, '[]', '/p.jpg', ?, '', '{}')`, 1000+i, title, fmt.Sprintf("2001-01-%02d", i%28+1), rating)
		f := exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
			VALUES (1, ?, 100, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', 1080, 1920, 'h264', 'matroska', 600000, ?, 'matched', ?)`,
			"/m/"+title+".mkv", ago(added), id)
		return id, f
	}
	var visible, hidden [][2]int64
	for i := range 25 {
		id, f := movie(i, fmt.Sprintf("Lantern Film %02d", i), "PG", time.Duration(48+i)*time.Hour)
		visible = append(visible, [2]int64{id, f})
	}
	for i := range 6 {
		id, f := movie(100+i, fmt.Sprintf("Zebrahidden Film %d", i), "R", time.Duration(i+1)*time.Hour)
		hidden = append(hidden, [2]int64{id, f})
	}
	// Continue watching: the 25 visible films played, then the hidden ones
	// later, for the member and the admin alike.
	for _, user := range []int64{account.ID, admin} {
		for i, m := range append(append([][2]int64{}, visible...), hidden...) {
			exec(`INSERT INTO watch_state (user_id, item_type, item_id, media_file_id, position_ms, duration_ms, updated_at)
				VALUES (?, 'movie', ?, ?, 60000, 600000, ?)`, user, m[0], m[1], ago(time.Duration(100-i)*time.Minute))
		}
	}
	// 22 TV-PG shows, then 5 TV-MA shows whose episodes aired and came
	// after theirs.
	show := func(i int, title, rating string, d time.Duration) {
		id := exec(`INSERT INTO shows (library_id, tmdb_id, title, year, status, genres, poster_path, content_rating, overview, credits)
			VALUES (?, ?, ?, 2010, 'Returning Series', '[]', '/s.jpg', ?, '', '{}')`, tv, 2000+i, title, rating)
		season := exec(`INSERT INTO seasons (show_id, number, name, episode_count) VALUES (?, 1, 'Season 1', 1)`, id)
		ep := exec(`INSERT INTO episodes (season_id, show_id, number, title, overview, air_date) VALUES (?, ?, 1, ?, '', ?)`,
			season, id, title+" pilot", now.Add(-d).UTC().Format(time.DateOnly))
		f := exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status)
			VALUES (?, ?, 100, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}', 720, 1280, 'h264', 'matroska', 600000, ?, 'matched')`,
			tv, "/t/"+title+"/S01E01.mkv", ago(d))
		exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, ep, f)
	}
	for i := range 22 {
		show(i, fmt.Sprintf("Harbour Show %02d", i), "TV-PG", time.Duration(3+i)*24*time.Hour)
	}
	for i := range 5 {
		show(100+i, fmt.Sprintf("Zebrahidden Show %d", i), "TV-MA", time.Duration(i+1)*time.Hour)
	}
	limits := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, account.ID)
	if r := doJSON(t, srv.client, http.MethodPut, limits, `{"allFolders":true,"ratingBand":"olderKids","titles":[]}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the member's limits: %d %s", r.StatusCode, r.Body)
	}

	var home HomeData
	r := doJSON(t, member, http.MethodGet, srv.URL+"/api/home", "", &home)
	noMarker(t, "the member's Home", r.Body)
	for name, n := range map[string]int{"recently added movies": len(home.RecentlyAddedMovies), "recently released": len(home.RecentlyReleased),
		"recently added shows": len(home.RecentlyAddedShows), "recently aired": len(home.RecentlyAired), "continue watching": len(home.ContinueWatching)} {
		if n != homeRowLength {
			t.Errorf("the member's %s has %d items, want a full row of %d", name, n, homeRowLength)
		}
	}
	if home.Totals.Movies != 25 || home.Totals.Shows != 22 {
		t.Errorf("the member's totals count %d movies and %d shows, want the 25 and 22 they can see", home.Totals.Movies, home.Totals.Shows)
	}
	var cw ContinueList
	r = doJSON(t, member, http.MethodGet, srv.URL+"/api/watch/continue", "", &cw)
	noMarker(t, "the member's Continue watching", r.Body)
	if len(cw.Items) != 20 {
		t.Errorf("the member's Continue watching has %d items, want 20", len(cw.Items))
	}
	var arranged HomeData
	r = doJSON(t, member, http.MethodGet, srv.URL+"/api/home?arranged=true", "", &arranged)
	noMarker(t, "the member's arranged Home", r.Body)
	for _, row := range arranged.Rows {
		if n := len(row.Items) + len(row.Episodes) + len(row.Continue); n != homeRowLength {
			t.Errorf("the member's arranged row %s has %d items, want %d", row.ID, n, homeRowLength)
		}
	}
	var rows LibraryRows
	r = doJSON(t, member, http.MethodGet, fmt.Sprintf("%s/api/libraries/%d/rows", srv.URL, tv), "", &rows)
	noMarker(t, "the member's TV rows", r.Body)
	if len(rows.RecentlyAdded) != 20 || len(rows.RecentlyAired) != 20 {
		t.Errorf("the member's TV rows hold %d added and %d aired, want 20 each", len(rows.RecentlyAdded), len(rows.RecentlyAired))
	}

	// The admin sees everything; seeing as the member, what the member
	// sees, without the admin's own Continue watching or anyone's.
	home = HomeData{}
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/home", "", &home)
	if len(home.ContinueWatching) != 20 || !strings.Contains(home.ContinueWatching[0].Title, "Zebrahidden") || home.Totals.Movies != 31 {
		t.Errorf("the admin's own Home: %d in Continue watching, first %q, %d movies", len(home.ContinueWatching), home.ContinueWatching[0].Title, home.Totals.Movies)
	}
	as := []string{viewAsHeader, strconv.FormatInt(account.ID, 10)}
	home = HomeData{}
	r = doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/home", "", &home, as...)
	noMarker(t, "Home seen as the member", r.Body)
	if len(home.ContinueWatching) != 0 || len(home.RecentlyAddedMovies) != homeRowLength || home.Totals.Movies != 25 {
		t.Errorf("Home seen as the member: %d in Continue watching (want none), %d recently added, %d movies",
			len(home.ContinueWatching), len(home.RecentlyAddedMovies), home.Totals.Movies)
	}
	arranged = HomeData{}
	r = doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/home?arranged=true", "", &arranged, as...)
	noMarker(t, "arranged Home seen as the member", r.Body)
	for _, row := range arranged.Rows {
		if row.ID == rowContinue || row.ID == rowFollowed {
			t.Errorf("Home seen as the member has the admin's own row %s", row.ID)
		}
	}
	cw = ContinueList{}
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/watch/continue", "", &cw, as...)
	if len(cw.Items) != 0 {
		t.Errorf("Continue watching seen as the member has %d of the admin's items", len(cw.Items))
	}
}

// Follows are kept by TMDB id: the follow of a show the person can't see,
// and what arrived for it, are absent; a show that has left the library is
// still listed, unless the person gets nothing from outside the library.
func TestLimitsFollows(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	if _, err := srv.conn.ExecContext(t.Context(), `INSERT INTO show_follows (user_id, tmdb_id, title) VALUES (?, 9799, 'Long Gone')`, w.memberID); err != nil {
		t.Fatal(err)
	}
	follows := func(c *http.Client, header ...string) []string {
		var out FollowList
		r := doJSON(t, c, http.MethodGet, srv.URL+"/api/me/follows", "", &out, header...)
		noMarker(t, "the follows", r.Body)
		var titles []string
		for _, f := range out.Follows {
			titles = append(titles, f.Title)
		}
		slices.Sort(titles)
		return titles
	}
	// Older kids is a rating limit: the show that left goes too.
	if got := follows(w.member); !slices.Equal(got, []string{"Harbour Lights"}) {
		t.Errorf("the member's follows: %v", got)
	}
	var feed NewEpisodes
	r := doJSON(t, w.member, http.MethodGet, srv.URL+"/api/me/new-episodes?after=0", "", &feed)
	noMarker(t, "the member's feed", r.Body)
	if len(feed.Shows) != 1 || feed.Shows[0].Show.TMDBID != 9701 {
		t.Errorf("the member's feed: %s", r.Body)
	}
	var home HomeData
	r = doJSON(t, w.member, http.MethodGet, srv.URL+"/api/home?arranged=true", "", &home)
	noMarker(t, "the member's Home", r.Body)
	found := false
	for _, row := range home.Rows {
		if row.ID == rowFollowed {
			found = len(row.Episodes) == 1 && row.Episodes[0].EpisodeID == w.visibleEpisode
		}
	}
	if !found {
		t.Errorf("the member's followed row doesn't hold just the visible show's episode: %v", rowIDs(home.Rows))
	}

	// Folders only: the show that left stays, the hidden one doesn't.
	limits := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	body := fmt.Sprintf(`{"allFolders":false,"folderIds":[%d],"titles":[],"version":1}`, w.kidsFolder)
	if r := doJSON(t, srv.client, http.MethodPut, limits, body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving folders only: %d %s", r.StatusCode, r.Body)
	}
	if got := follows(w.member); !slices.Equal(got, []string{"Long Gone"}) {
		t.Errorf("the member's follows with the TV folder left out: %v", got)
	}

	// Seeing as the member shows none of the admin's.
	if got := follows(srv.client, viewAsHeader, strconv.FormatInt(w.memberID, 10)); len(got) != 0 {
		t.Errorf("follows seen as the member: %v", got)
	}

	// Following or unfollowing a show the member can't see answers as for
	// one that doesn't exist.
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		hidden := doJSON(t, w.member, method, fmt.Sprintf("%s/api/shows/%d/follow", srv.URL, w.hiddenShow), "", nil)
		missing := doJSON(t, w.member, method, srv.URL+"/api/shows/999999/follow", "", nil)
		if hidden.StatusCode != missing.StatusCode || string(hidden.Body) != string(missing.Body) {
			t.Errorf("%s follow: a hidden show answers %d %s, a missing one %d %s", method, hidden.StatusCode, hidden.Body, missing.StatusCode, missing.Body)
		}
	}
}

// A list or watchlist holds, for someone with limits, only what they can
// see: a hidden library title is left out (never shown as missing), its
// counts leave it out, and with a rating limit nothing from outside the
// library is on it at all.
func TestLimitsLists(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	entries := func(c *http.Client, id int64, header ...string) (MediaListEntries, []string) {
		var out MediaListEntries
		doJSON(t, c, http.MethodGet, fmt.Sprintf("%s/api/lists/%d/entries", srv.URL, id), "", &out, header...)
		var titles []string
		for _, e := range out.Items {
			titles = append(titles, fmt.Sprintf("%d %s", e.Rank, e.Title))
		}
		return out, titles
	}
	listRows := func(c *http.Client) map[string][]string {
		var home HomeData
		doJSON(t, c, http.MethodGet, srv.URL+"/api/home?arranged=true", "", &home)
		out := map[string][]string{}
		for _, r := range home.Rows {
			if strings.HasPrefix(r.ID, listRowPrefix) {
				for _, it := range r.Items {
					out[r.ID] = append(out[r.ID], it.Title)
				}
				out[r.ID] = append(out[r.ID], r.Subtitle)
			}
		}
		return out
	}
	watchlists := func(c *http.Client, header ...string) []Watchlist {
		var out WatchlistList
		doJSON(t, c, http.MethodGet, srv.URL+"/api/me/watchlists", "", &out, header...)
		return out.Items
	}

	// Older kids: only the visible film, everywhere.
	out, titles := entries(w.member, limitsListID)
	if !slices.Equal(titles, []string{"1 Lantern Kite"}) || out.Total != 1 || out.InLibrary != 1 {
		t.Errorf("the list's page with a rating limit: %v, total %d, in library %d", titles, out.Total, out.InLibrary)
	}
	var list MediaList
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/lists/%d", srv.URL, limitsListID), "", &list)
	if list.Entries != 1 || list.InLibrary != 1 || list.NotFound != 0 {
		t.Errorf("the list with a rating limit counts %d entries, %d in the library, %d not found", list.Entries, list.InLibrary, list.NotFound)
	}
	_, titles = entries(w.member, limitsWatchlistID)
	if !slices.Equal(titles, []string{"1 Lantern Kite"}) {
		t.Errorf("the watchlist's page with a rating limit: %v", titles)
	}
	if wl := watchlists(w.member); len(wl) != 1 || wl[0].Titles != 1 || wl[0].InLibrary != 1 || !slices.Equal(wl[0].Posters, []string{"/vis.jpg"}) {
		t.Errorf("the watchlist with a rating limit: %+v", wl)
	}
	// The watchlist's one title is in Continue watching, which Home's
	// watchlist rows leave out, so its row isn't drawn.
	rows := listRows(w.member)
	if got := rows[listRowID(limitsListID)]; len(got) != 2 || got[0] != "Lantern Kite" || !strings.HasPrefix(got[1], "1 of 1 ") {
		t.Errorf("the list's row with a rating limit: %v", got)
	}
	var preview MediaListPreview
	doJSON(t, w.member, http.MethodPost, srv.URL+"/api/lists/preview", `{"mediaType":"movie","source":{"kind":"library","libraryId":1,"sort":"title"}}`, &preview)
	if preview.Total != 1 || len(preview.Items) != 1 || preview.Items[0].Title != "Lantern Kite" {
		t.Errorf("a library list's preview with a rating limit: %+v", preview)
	}

	// No rating limit, the hidden film hidden by name: titles outside the
	// library are on the list again, the hidden film still isn't.
	limits := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	body := fmt.Sprintf(`{"allFolders":false,"folderIds":[%d,%d],"titles":[{"type":"movie","tmdbId":%d,"allow":false}],"version":1}`, w.kidsFolder, w.tvFolder, w.hiddenTMDB)
	if r := doJSON(t, srv.client, http.MethodPut, limits, body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving a name rule: %d %s", r.StatusCode, r.Body)
	}
	out, titles = entries(w.member, limitsListID)
	if want := []string{"1 Zebrahidden Harbour", "2 Lantern Kite", "3 Zebrahidden Missing", "4 Zebrahidden Unknown"}; !slices.Equal(titles, want) || out.InLibrary != 2 {
		t.Errorf("the list's page with a name rule: %v (in library %d), want %v", titles, out.InLibrary, want)
	}
	list = MediaList{}
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/lists/%d", srv.URL, limitsListID), "", &list)
	if list.Entries != 4 || list.InLibrary != 2 || list.NotFound != 1 {
		t.Errorf("the list with a name rule counts %d entries, %d in the library, %d not found", list.Entries, list.InLibrary, list.NotFound)
	}
	_, titles = entries(w.member, limitsWatchlistID)
	if !slices.Equal(titles, []string{"1 Zebrahidden Wish", "2 Lantern Kite"}) {
		t.Errorf("the watchlist's page with a name rule: %v", titles)
	}
	if wl := watchlists(w.member); len(wl) != 1 || wl[0].Titles != 2 || wl[0].InLibrary != 1 || len(wl[0].Posters) != 2 || slices.Contains(wl[0].Posters, "/"+leakMarker+".jpg") {
		t.Errorf("the watchlist with a name rule: %+v", wl)
	}

	// The admin sees their own watchlist, and not while seeing as the member.
	if _, titles = entries(srv.client, limitsAdminWatchlistID); !slices.Equal(titles, []string{"1 Zebrahidden Night"}) {
		t.Errorf("the admin's own watchlist: %v", titles)
	}
	as := []string{viewAsHeader, strconv.FormatInt(w.memberID, 10)}
	if r := doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/lists/%d/entries", srv.URL, limitsAdminWatchlistID), "", nil, as...); r.StatusCode != http.StatusNotFound {
		t.Errorf("the admin's watchlist seen as the member: %d", r.StatusCode)
	}
	if wl := watchlists(srv.client, as...); len(wl) != 0 {
		t.Errorf("watchlists seen as the member: %+v", wl)
	}
	var all MediaListsOutput
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/lists", "", &all.Body, as...)
	for _, l := range all.Body.Items {
		if l.Owner == "me" {
			t.Errorf("lists seen as the member include the admin's own %q", l.Name)
		}
	}
}

// Requests offer someone with limits nothing they can't see: a hidden
// library title isn't a search result, isn't looked up or asked for, and
// leaves their own requests; with a rating limit TMDB's titles, which come
// without ratings, aren't offered at all.
func TestLimitsRequests(t *testing.T) {
	t.Parallel()
	tmdb := withTMDB(t)
	srv := newTestServerWith(t, func(d *Deps) { tmdb(d); withIntegrations(d) })
	harborLights(t, srv) // Heat (1995), TMDB 949, in the movie library's /m
	member, account := securityTestUser(t, srv, "limited")
	var tvFolder int64
	if err := srv.conn.QueryRowContext(t.Context(), `SELECT f.id FROM library_folders f JOIN libraries l ON l.id = f.library_id WHERE l.type = 'tv'`).Scan(&tvFolder); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ user, tmdbID int64 }{{account.ID, 949}, {account.ID, 950}, {1, 950}} {
		if _, err := srv.q.CreateRequest(t.Context(), db.CreateRequestParams{UserID: r.user, MediaType: "movie", TmdbID: r.tmdbID, Title: "Heat", Seasons: "[]"}); err != nil {
			t.Fatal(err)
		}
	}
	limits := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, account.ID)
	save := func(body string) {
		t.Helper()
		var st UserLimitsState
		doJSON(t, srv.client, http.MethodGet, limits, "", &st)
		version := int64(0)
		if st.Limits != nil {
			version = st.Limits.Version
		}
		body = strings.Replace(body, "}", fmt.Sprintf(`,"version":%d}`, version), 1)
		if r := doJSON(t, srv.client, http.MethodPut, limits, body, nil); r.StatusCode != http.StatusOK {
			t.Fatalf("saving %s: %d %s", body, r.StatusCode, r.Body)
		}
	}
	tmdbIDs := func(path string, header ...string) []int64 {
		var out struct {
			Items []struct {
				TMDBID int64 `json:"tmdbId"`
			} `json:"items"`
		}
		doJSON(t, srv.client, http.MethodGet, srv.URL+path, "", &out, header...)
		if len(header) == 0 {
			out.Items = nil
			doJSON(t, member, http.MethodGet, srv.URL+path, "", &out)
		}
		var ids []int64
		for _, it := range out.Items {
			ids = append(ids, it.TMDBID)
		}
		return ids
	}

	// The movie library's folder left out: Heat (1995) is hidden.
	save(fmt.Sprintf(`{"allFolders":false,"folderIds":[%d],"titles":[]}`, tvFolder))
	if got := tmdbIDs("/api/requests/search?q=heat"); !slices.Equal(got, []int64{950}) {
		t.Errorf("search with Heat (1995) hidden: %v", got)
	}
	if got := tmdbIDs("/api/requests/mine"); !slices.Equal(got, []int64{950}) {
		t.Errorf("the member's requests with Heat (1995) hidden: %v", got)
	}
	hidden := doJSON(t, member, http.MethodGet, srv.URL+"/api/requests/lookup?mediaType=movie&tmdbId=949", "", nil)
	missing := doJSON(t, member, http.MethodGet, srv.URL+"/api/requests/lookup?mediaType=movie&tmdbId=12345", "", nil)
	if hidden.StatusCode != http.StatusNotFound || string(hidden.Body) != string(missing.Body) {
		t.Errorf("looking up a hidden title: %d %s; one TMDB lacks: %d %s", hidden.StatusCode, hidden.Body, missing.StatusCode, missing.Body)
	}
	if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/requests/lookup?mediaType=movie&tmdbId=603", "", nil); r.StatusCode != http.StatusOK {
		t.Errorf("looking up a title the library lacks: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/requests", `{"mediaType":"movie","tmdbId":949}`, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("asking for a hidden title: %d %s", r.StatusCode, r.Body)
	}

	// A rating limit: nothing from TMDB, and of their requests only the one
	// for Heat (1995), which has no rating and so is theirs to see.
	save(`{"allFolders":true,"ratingBand":"teens","titles":[]}`)
	if got := tmdbIDs("/api/requests/search?q=heat"); len(got) != 0 {
		t.Errorf("search with a rating limit: %v", got)
	}
	if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/requests/lookup?mediaType=movie&tmdbId=603", "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("looking up with a rating limit: %d %s", r.StatusCode, r.Body)
	}
	if got := tmdbIDs("/api/requests/mine"); !slices.Equal(got, []int64{949}) {
		t.Errorf("the member's requests with a rating limit: %v", got)
	}
	var options RequestOptions
	doJSON(t, member, http.MethodGet, srv.URL+"/api/requests/options", "", &options)
	if options.Movies || options.Shows {
		t.Errorf("requesting is still offered with a rating limit: %+v", options)
	}
	if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/requests", `{"mediaType":"movie","tmdbId":603}`, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("asking for a title outside the library with a rating limit: %d %s", r.StatusCode, r.Body)
	}

	// Seeing as the member leaves out the admin's own requests.
	if got := tmdbIDs("/api/requests/mine", viewAsHeader, strconv.FormatInt(account.ID, 10)); len(got) != 0 {
		t.Errorf("requests seen as the member: %v", got)
	}
}

// A write about a title the person can't see, by its id, answers as one
// about a title that doesn't exist, and changes nothing of theirs.
func TestLimitsWritesByID(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	same := func(what, method, hidden, missing, body string) {
		t.Helper()
		h := doJSON(t, w.member, method, srv.URL+hidden, body, nil)
		m := doJSON(t, w.member, method, srv.URL+missing, body, nil)
		if h.StatusCode != m.StatusCode || string(h.Body) != string(m.Body) {
			t.Errorf("%s: a hidden title answers %d %s, a missing one %d %s", what, h.StatusCode, h.Body, m.StatusCode, m.Body)
		}
	}
	movie, episode, show := strconv.FormatInt(w.ratedMovie, 10), strconv.FormatInt(w.hiddenEpisode, 10), strconv.FormatInt(w.hiddenShow, 10)
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		same(method+" a film's mark", method, "/api/watch/movie/"+movie+"/watched", "/api/watch/movie/999999/watched", "")
		same(method+" an episode's mark", method, "/api/watch/episode/"+episode+"/watched", "/api/watch/episode/999999/watched", "")
		same(method+" a season's marks", method, "/api/shows/"+show+"/seasons/1/watched", "/api/shows/999999/seasons/1/watched", "")
		same(method+" a show's marks", method, "/api/shows/"+show+"/watched", "/api/shows/999999/watched", "")
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		same(method+" Continue watching", method, "/api/watch/movie/"+movie+"/hidden", "/api/watch/movie/999999/hidden", "")
	}
	same("a show's tracks", http.MethodPut, "/api/shows/"+show+"/tracks", "/api/shows/999999/tracks", `{"subtitlesOff":true}`)
	same("forgetting a show's tracks", http.MethodDelete, "/api/shows/"+show+"/tracks", "/api/shows/999999/tracks", "")
	same("a progress report", http.MethodPut, fmt.Sprintf("/api/files/%d/progress", w.hiddenFile), "/api/files/999999/progress", `{"positionMs":1000}`)

	// The hidden film's place in Continue watching and the hidden episode's
	// watched mark are as they were.
	var hidden, completed sql.NullInt64
	if err := srv.conn.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM watch_state WHERE user_id = ?1 AND item_type = 'movie' AND item_id = ?2 AND hidden_at IS NULL AND position_ms = 60000),
		(SELECT completed FROM watch_state WHERE user_id = ?1 AND item_type = 'episode' AND item_id = ?3)`, w.memberID, w.ratedMovie, w.hiddenEpisode).Scan(&hidden, &completed); err != nil {
		t.Fatal(err)
	}
	if hidden.Int64 != 1 || completed.Int64 != 1 {
		t.Errorf("the member's state of hidden titles changed: film's place kept %d, episode finished %d", hidden.Int64, completed.Int64)
	}
	// What they can see still takes writes.
	if r := doJSON(t, w.member, http.MethodPost, fmt.Sprintf("%s/api/watch/movie/%d/watched", srv.URL, w.visibleMovie), "", nil); r.StatusCode != http.StatusNoContent {
		t.Errorf("marking the visible film: %d %s", r.StatusCode, r.Body)
	}
}

// An episode the person can't see makes nothing New: a show whose newest
// episode is in a folder they can't watch from isn't New for them.
func TestLimitsNewBadge(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ctx := t.Context()
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := srv.conn.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	tv := exec(`INSERT INTO libraries (type, name, path) VALUES ('tv', 'TV Shows', '/t')`)
	var folder int64
	if err := srv.conn.QueryRowContext(ctx, `SELECT id FROM library_folders WHERE library_id = ?`, tv).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO library_folders (library_id, path, position) VALUES (?, '/t2', 1)`, tv)
	show := exec(`INSERT INTO shows (library_id, tmdb_id, title, year, status, genres, content_rating, overview, credits)
		VALUES (?, 9701, 'Harbour Lights', 2010, 'Returning Series', '[]', 'TV-PG', '', '{}')`, tv)
	season := exec(`INSERT INTO seasons (show_id, number, name, episode_count) VALUES (?, 1, 'Season 1', 2)`, show)
	for i, path := range []string{"/t/Harbour Lights/S01E01.mkv", "/t2/Harbour Lights/S01E02.mkv"} {
		ep := exec(`INSERT INTO episodes (season_id, show_id, number, title, overview, air_date) VALUES (?, ?, ?, 'Episode', '', '2026-01-01')`, season, show, i+1)
		added := db.FormatTime(time.Now().Add(-30 * 24 * time.Hour))
		if i == 1 {
			added = db.FormatTime(time.Now().Add(-time.Hour))
		}
		f := exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status)
			VALUES (?, ?, 100, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}', 720, 1280, 'h264', 'matroska', 600000, ?, 'matched')`, tv, path, added)
		exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, ep, f)
	}
	member, account := securityTestUser(t, srv, "limited")
	limits := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, account.ID)
	if r := doJSON(t, srv.client, http.MethodPut, limits, fmt.Sprintf(`{"allFolders":false,"folderIds":[%d],"titles":[]}`, folder), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the member's limits: %d %s", r.StatusCode, r.Body)
	}
	card := func(c *http.Client) BrowseItem {
		t.Helper()
		var out ItemList
		doJSON(t, c, http.MethodGet, fmt.Sprintf("%s/api/libraries/%d/items", srv.URL, tv), "", &out)
		for _, it := range out.Items {
			if it.ID == show {
				return it
			}
		}
		t.Fatalf("no card for the show: %+v", out.Items)
		return BrowseItem{}
	}
	if c := card(srv.client); !c.IsNew || c.NewEpisodeCount != 1 {
		t.Errorf("the admin's card: new %v, %d new episodes; want new with 1", c.IsNew, c.NewEpisodeCount)
	}
	if c := card(member); c.IsNew || c.NewEpisodeCount != 0 {
		t.Errorf("the member's card: new %v, %d new episodes; want neither", c.IsNew, c.NewEpisodeCount)
	}
	var home HomeData
	doJSON(t, member, http.MethodGet, srv.URL+"/api/home", "", &home)
	if len(home.RecentlyAddedShows) != 1 || home.RecentlyAddedShows[0].IsNew || home.RecentlyAddedShows[0].Subtitle != "S01E01" {
		t.Errorf("the member's recently added shows: %+v", home.RecentlyAddedShows)
	}
}
