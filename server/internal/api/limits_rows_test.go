package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
)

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
