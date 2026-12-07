package api

import (
	"database/sql"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/lists"
	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/ratings"
)

// seedHomeLibrary fills the test server's database the way a large
// household library looks: 2,850 movies and 1,100 shows (40,000 episodes on
// TMDB, 14,000 of them on disk), with 116 movie files and 1,300 episode
// files waiting on a match, spread over a hundred folders. A third of those
// folders belong to shows already in the library. Every other movie has a
// trailer file, pending as trailers stay, which
// every count and work list leaves out.
func seedHomeLibrary(tb testing.TB, conn *sql.DB, now time.Time) (tvLibrary int64) {
	tb.Helper()
	ctx := tb.Context()
	r := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // a fixed seed: the same library on every run
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) int64 {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			tb.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	ts := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
	added := func() string { return ts(now.Add(-time.Duration(r.IntN(2*365*24)) * time.Hour)) }
	file := func(lib int64, path, parsed, status string, movieID any, height int) int64 {
		return exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, added_at, match_status, movie_id)
			VALUES (?, ?, ?, ?, 'present', ?, ?, ?, ?, ?)`, lib, path, 1+r.IntN(4<<30), ts(now), parsed, height, added(), status, movieID)
	}

	for i := range 2850 {
		year := 1960 + r.IntN(66)
		rel := fmt.Sprintf("%d-%02d-%02d", year, 1+r.IntN(12), 1+r.IntN(28))
		id := exec(`INSERT INTO movies (library_id, tmdb_id, title, year, release_date, genres, poster_path) VALUES (1, ?, ?, ?, ?, '["Drama"]', '/p.jpg')`,
			100000+i, fmt.Sprintf("Movie %d", i), year, rel)
		file(1, fmt.Sprintf("/m/Movie %d (%d)/Movie %d.mkv", i, year, i), `{"kind":"movie"}`, "matched", id, 1080)
		if i%2 == 0 {
			// Not drawn from r, so the rest of the library stays as it was.
			exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, added_at, extra_kind, extra_of)
				VALUES (1, ?, 150000000, ?, 'present', '{}', 1080, ?, 'trailer', ?)`, fmt.Sprintf("/m/Movie %d (%d)/trailer.mp4", i, year), ts(now), ts(now), id)
		}
	}
	for i := range 116 {
		file(1, fmt.Sprintf("/m/Unknown %d (2001)/Unknown %d.mkv", i, i), fmt.Sprintf(`{"kind":"movie","title":"Unknown %d","year":2001}`, i), "unmatched", nil, 1080)
	}

	tvLibrary = exec(`INSERT INTO libraries (type, name, path) VALUES ('tv', 'TV', '/t')`)
	type ep struct{ id, show, season, number int64 }
	var onDisk []ep
	for s := range 1100 {
		show := exec(`INSERT INTO shows (library_id, tmdb_id, title, status, genres, poster_path) VALUES (?, ?, ?, 'Returning Series', '["Drama"]', '/s.jpg')`,
			tvLibrary, 200000+s, fmt.Sprintf("Show %d", s))
		for season := int64(1); season <= int64(2+r.IntN(3)); season++ {
			count := 8 + r.IntN(8)
			sid := exec(`INSERT INTO seasons (show_id, number, episode_count) VALUES (?, ?, ?)`, show, season, count)
			for n := int64(1); n <= int64(count); n++ {
				air := now.AddDate(0, 0, -r.IntN(20*365)+30).Format("2006-01-02")
				eid := exec(`INSERT INTO episodes (season_id, show_id, number, title, air_date) VALUES (?, ?, ?, ?, ?)`, sid, show, n, fmt.Sprintf("Episode %d", n), air)
				if r.IntN(100) < 36 {
					onDisk = append(onDisk, ep{eid, show, season, n})
				}
			}
		}
	}
	for _, e := range onDisk {
		path := fmt.Sprintf("/t/Show %d/Season %d/Show %d - S%02dE%02d.mkv", e.show-1, e.season, e.show-1, e.season, e.number)
		f := file(tvLibrary, path, fmt.Sprintf(`{"kind":"episode","title":"Show %d","season":%d,"episodes":[%d]}`, e.show-1, e.season, e.number), "matched", nil, 1080)
		exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, e.id, f)
	}
	for i := range 1300 {
		folder := i % 100
		name := fmt.Sprintf("Unknown Show %d", folder)
		if folder < 33 {
			name = fmt.Sprintf("Show %d", folder*30) // a known show's folder: episodes to pick
		}
		path := fmt.Sprintf("/t/%s/Season 9/%s - S09E%02d.mkv", name, name, i)
		file(tvLibrary, path, fmt.Sprintf(`{"kind":"episode","title":%q,"season":9,"episodes":[%d]}`, name, i), "unmatched", nil, 720)
	}

	// Review scores from four sources for nine titles in ten, with each
	// title's lead kept as the server keeps it while scores are on.
	for _, kind := range []string{"movie", "show"} {
		table := map[string]string{"movie": "movies", "show": "shows"}[kind]
		exec(`INSERT INTO title_ratings (media_type, tmdb_id, source, value, score, votes)
			SELECT ?, t.tmdb_id, s.column1, CASE s.column1 WHEN 'imdb' THEN 1 + (t.tmdb_id % 90) / 10.0 ELSE (t.tmdb_id * s.column2) % 100 END,
				CASE s.column1 WHEN 'imdb' THEN 10 + t.tmdb_id % 90 ELSE (t.tmdb_id * s.column2) % 100 END, t.tmdb_id % 5000
			FROM `+table+` t CROSS JOIN (VALUES ('tomatoes', 7), ('popcorn', 11), ('imdb', 0), ('metacritic', 13)) s
			WHERE t.tmdb_id % 10 != 9`, kind)
		exec(`INSERT INTO title_ratings_fetches (media_type, tmdb_id, fetched_at, next_at, lead_source, lead_value)
			SELECT ?, tmdb_id, ?, ?, 'tomatoes', (tmdb_id * 7) % 100 FROM `+table+` WHERE tmdb_id % 10 != 9 GROUP BY tmdb_id`,
			kind, ts(now), ts(now.AddDate(0, 1, 0)))
	}

	// The signed-in admin has watched some of it and is partway through a few.
	for i, e := range onDisk {
		switch {
		case i%7 == 0:
			exec(`INSERT INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES (1, 'episode', ?, 1, ?)`, e.id, added())
		case i%400 == 1:
			exec(`INSERT INTO watch_state (user_id, item_type, item_id, media_file_id, position_ms, duration_ms, updated_at)
				SELECT 1, 'episode', ?, media_file_id, 600000, 2400000, ? FROM episode_files WHERE episode_id = ?`, e.id, added(), e.id)
		}
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
	return tvLibrary
}

// TestHomeSpeed times the home screen and the library pages over a large
// seeded library against budgets at the median: the home screen is the
// first thing every client loads. `go test` (CI) fails only at five times
// the budget, since shared runners are slow and noisy; WMM_HOME_STRICT=1
// (make bench) holds each page to its budget.
func TestHomeSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large library")
	}
	if raceEnabled {
		t.Skip("the race detector makes timings meaningless")
	}
	var conn *sql.DB
	var scores *ratings.Service
	srv := newTestServerWith(t, func(d *Deps) {
		conn = d.Conn
		// The list job runs, as on a server, so library lists' items are
		// cached until the library changes.
		d.Lists = lists.New(lists.Options{Queries: d.Queries, Conn: d.Conn, TMDB: d.TMDB, Bus: d.Bus})
		go d.Lists.Run(t.Context())
		// Review scores are on, so pages read them; their job doesn't run.
		scores = ratings.New(ratings.Options{Queries: d.Queries, MDBList: mdblist.New("bench-key", mdblist.Options{BaseURL: "http://127.0.0.1:9"})})
		d.Ratings = scores
	})
	begin := time.Now()
	tv := seedHomeLibrary(t, conn, time.Now())
	seedHomeLists(t, conn, tv)
	watchlists := seedHomeWatchlists(t, conn, time.Now())
	t.Logf("seeded in %v", time.Since(begin).Round(time.Millisecond))
	checkWatchlistPlans(t, conn, watchlists)
	checkRatingPlans(t, conn, tv)
	strict := os.Getenv("WMM_HOME_STRICT") == "1"

	// Turning scores on rewrites every title's lead in one statement; it
	// tells no one here, so no list is fetched again while pages are timed.
	start := time.Now()
	if err := scores.SetEnabled(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	report(t, strict, "scores on", time.Since(start), 250*time.Millisecond)

	var show, movie int64
	if err := conn.QueryRowContext(t.Context(), `SELECT id FROM shows WHERE library_id = ? ORDER BY id LIMIT 1`, tv).Scan(&show); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRowContext(t.Context(), `SELECT id FROM movies WHERE library_id = 1 ORDER BY id LIMIT 1`).Scan(&movie); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		path   string
		budget time.Duration
	}{
		{"home", "/api/home", 150 * time.Millisecond},
		{"home arranged", "/api/home?arranged=true", 150 * time.Millisecond},
		{"home layout", "/api/me/rows/home", 50 * time.Millisecond},
		{"tv rows", fmt.Sprintf("/api/libraries/%d/rows", tv), 150 * time.Millisecond},
		{"tv items", fmt.Sprintf("/api/libraries/%d/items?sort=added&limit=60", tv), 150 * time.Millisecond},
		{"tv unmatched", fmt.Sprintf("/api/libraries/%d/unmatched", tv), 100 * time.Millisecond},
		{"show", fmt.Sprintf("/api/shows/%d", show), 10 * time.Millisecond},
		{"movie", fmt.Sprintf("/api/movies/%d", movie), 10 * time.Millisecond},
		{"movie items", "/api/libraries/1/items?sort=added&limit=60", 150 * time.Millisecond},
		{"movie rows", "/api/libraries/1/rows", 100 * time.Millisecond},
		{"movie rows arranged", "/api/libraries/1/rows?arranged=true", 100 * time.Millisecond},
		{"libraries", "/api/libraries", 50 * time.Millisecond},
		{"watchlists", "/api/me/watchlists", 50 * time.Millisecond},
		{"watchlist page", fmt.Sprintf("/api/lists/%d/entries", watchlists[0]), 50 * time.Millisecond},
	}
	for _, c := range cases {
		median := medianOf(t, func() { getOK(t, srv.client, srv.URL+c.path) })
		report(t, strict, c.name, median, c.budget)
	}

	// The web app's Home screen asks for these together (the page, and the
	// header's libraries, server and activity), so they queue on the one
	// database connection: the burst has a budget of its own.
	for _, home := range []string{"/api/home", "/api/home?arranged=true"} {
		burst := []string{home, "/api/libraries", "/api/server", "/api/activity"}
		median := medianOf(t, func() {
			var wg sync.WaitGroup
			for _, p := range burst {
				wg.Go(func() { getOK(t, srv.client, srv.URL+p) })
			}
			wg.Wait()
		})
		name := "home burst"
		if home != "/api/home" {
			name = "arranged burst"
		}
		report(t, strict, name, median, 150*time.Millisecond)
	}
	// The arranged Home drew every list row, the watchlists' among them.
	var home HomeData
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/home?arranged=true", "", &home)
	lists := 0
	for _, r := range home.Rows {
		if r.ListID != 0 && len(r.Items) == rowItems {
			lists++
		}
	}
	if lists != 13+len(watchlists) {
		t.Errorf("Home drew %d full list rows of %d", lists, 13+len(watchlists))
	}

	// Continue watching with each show's next episode: the admin finished
	// an episode of 500 shows within the window, and 200 shows' next
	// seasons arrived in it.
	seedNextUp(t, conn, tv, time.Now())
	for _, c := range []struct {
		name, path string
		budget     time.Duration
	}{
		{"home next up", "/api/home?nextUp=true", 150 * time.Millisecond},
		{"home arranged next up", "/api/home?arranged=true&nextUp=true", 150 * time.Millisecond},
		{"continue next up", "/api/watch/continue?nextUp=true", 50 * time.Millisecond},
	} {
		median := medianOf(t, func() { getOK(t, srv.client, srv.URL+c.path) })
		report(t, strict, c.name, median, c.budget)
	}
	var cw ContinueList
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/watch/continue?nextUp=true", "", &cw)
	next := 0
	for _, it := range cw.Items {
		if it.Next {
			next++
		}
	}
	if len(cw.Items) != homeRowLength || next == 0 {
		t.Errorf("Continue watching with next episodes: %d cards, %d of them next", len(cw.Items), next)
	}

	// Each change of the scores' order rewrites every lead in one
	// statement too.
	reorder := medianOf(t, func() {
		order := slices.Clone(ratings.DefaultSources)
		if scores.Sources()[0] == order[0] {
			slices.Reverse(order)
		}
		if err := scores.SetSources(t.Context(), order); err != nil {
			t.Fatal(err)
		}
	})
	report(t, strict, "score order", reorder, 250*time.Millisecond)
}

// seedNextUp moves one finished episode of each of 500 shows into the last
// 16 weeks, and gives 200 shows an announced arrival of a next season's
// first episode within them, so Continue watching weighs 600-odd shows.
func seedNextUp(tb testing.TB, conn *sql.DB, tv int64, now time.Time) {
	tb.Helper()
	ctx := tb.Context()
	if _, err := conn.ExecContext(ctx, `UPDATE watch_state SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', ?, '-' || (item_id % 100) || ' days')
		WHERE user_id = 1 AND item_type = 'episode' AND completed = 1 AND item_id IN (
			SELECT MIN(w.item_id) FROM watch_state w JOIN episodes e ON e.id = w.item_id
			WHERE w.user_id = 1 AND w.completed = 1 GROUP BY e.show_id ORDER BY e.show_id LIMIT 500)`, db.FormatTime(now)); err != nil {
		tb.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO episode_arrivals (tmdb_id, season, number, episode_id, arrived_at, quiet)
		SELECT s.tmdb_id, se.number, e.number, e.id, strftime('%Y-%m-%dT%H:%M:%fZ', ?, '-' || (s.id % 60) || ' days'), 0
		FROM shows s JOIN seasons se ON se.show_id = s.id AND se.number = 2 JOIN episodes e ON e.season_id = se.id AND e.number = 1
		WHERE s.library_id = ? ORDER BY s.id DESC LIMIT 200`, db.FormatTime(now), tv); err != nil {
		tb.Fatal(err)
	}
}

// seedHomeWatchlists gives the admin five watchlists of 500 titles: half
// of them missing from the library, the rest movies and shows it has,
// first among them the shows the admin is partway through, which Home's
// Continue watching shows.
func seedHomeWatchlists(tb testing.TB, conn *sql.DB, now time.Time) []int64 {
	tb.Helper()
	ctx := tb.Context()
	playing := func() []int64 {
		rows, err := conn.QueryContext(ctx, `SELECT DISTINCT s.tmdb_id FROM watch_state w JOIN episodes e ON e.id = w.item_id JOIN shows s ON s.id = e.show_id
			WHERE w.user_id = 1 AND w.item_type = 'episode' AND w.position_ms > 0 AND w.completed = 0 ORDER BY s.tmdb_id`)
		if err != nil {
			tb.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				tb.Fatal(err)
			}
			out = append(out, id)
		}
		if err := rows.Err(); err != nil {
			tb.Fatal(err)
		}
		return out
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) int64 {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			tb.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	stamp := db.FormatTime(now)
	var ids []int64
	for k := range 5 {
		id := exec(`INSERT INTO media_lists (owner_id, created_by, screen, name, source_kind, media_type, entry_limit, remove_watched, fetched_at)
			VALUES (1, 1, 'home', ?, 'watchlist', 'all', 500, 1, ?)`, fmt.Sprintf("Watchlist %d", k), stamp)
		ids = append(ids, id)
		shows := slices.Clone(playing[:min(len(playing), 10)])
		for s := 0; len(shows) < 125; s++ {
			if tmdbID := int64(200000 + (k*89+s*7)%1100); !slices.Contains(shows, tmdbID) {
				shows = append(shows, tmdbID)
			}
		}
		for r := range 500 {
			kind, tmdbID := "movie", int64(900000+k*1000+r) // not in the library
			switch r % 4 {
			case 1:
				tmdbID = int64(100000 + (k*211+r*3)%2850)
			case 3:
				kind, tmdbID = "tv", shows[r/4]
			}
			exec(`INSERT INTO media_list_entries (list_id, rank, media_type, tmdb_id, title, poster_path, added_at) VALUES (?, ?, ?, ?, 'x', '/p.jpg', ?)`,
				id, -r, kind, tmdbID, db.FormatTime(now.Add(-time.Duration(r)*time.Minute)))
		}
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
	return ids
}

// checkWatchlistPlans checks the plans without statistics of the queries
// watchlists read on every screen, and those a finished title runs: they
// look titles up by their TMDB id and lists by their owner, never reading
// a whole table of the library or of list entries.
func checkWatchlistPlans(t *testing.T, conn *sql.DB, watchlists []int64) {
	t.Helper()
	ctx, owner := t.Context(), int64(1)
	tmdbIDs := []int64{200001, 200002}
	saved := []*int64{&tmdbIDs[0], &tmdbIDs[1]}
	for _, c := range []struct {
		name string
		run  func(*db.Queries)
	}{
		{"watchlists' movies", func(q *db.Queries) { _, _ = q.ListMediaListMovieRanks(ctx, watchlists) }},
		{"watchlists' shows", func(q *db.Queries) { _, _ = q.ListMediaListShowRanks(ctx, watchlists) }},
		{"watchlisted", func(q *db.Queries) { _, _ = q.ListWatchlistEntries(ctx, &owner) }},
		{"holding", func(q *db.Queries) {
			_, _ = q.ListWatchlistsHolding(ctx, db.ListWatchlistsHoldingParams{MediaType: "tv", TmdbID: &tmdbIDs[0], OwnerID: &owner})
		}},
		{"leaving", func(q *db.Queries) {
			_, _ = q.ListLeavingWatchlistEntries(ctx, db.ListLeavingWatchlistEntriesParams{MediaType: "tv", OwnerID: &owner, TmdbIds: saved})
		}},
		{"finished shows", func(q *db.Queries) {
			_, _ = q.ListFinishedShows(ctx, db.ListFinishedShowsParams{UserID: owner, TmdbIds: tmdbIDs})
		}},
	} {
		p := &planner{DB: conn, tb: t}
		c.run(db.New(p))
		t.Logf("%s plan:\n%s", c.name, p.plan)
		for _, bad := range []string{"SCAN movies", "SCAN m\n", "SCAN shows", "SCAN s\n", "SCAN episodes", "SCAN ep\n", "SCAN media_files", "SCAN f\n",
			"SCAN media_list_entries", "SCAN e\n", "SCAN media_lists", "SCAN l\n", "SCAN watch_state", "SCAN w\n"} {
			if strings.Contains(p.plan+"\n", bad) {
				t.Errorf("%s plan reads a whole table (%q)", c.name, strings.TrimSpace(bad))
			}
		}
	}
}

// checkRatingPlans checks the plans without statistics of the queries
// that read review scores: every card query, search's titles and a page's
// scores find a title's lead or scores by its primary key, one lookup a
// title, never reading the scores' tables whole.
func checkRatingPlans(t *testing.T, conn *sql.DB, tv int64) {
	t.Helper()
	ctx := t.Context()
	ids := []int64{1, 2, 3}
	tmdbIDs := []int64{100001, 100002}
	for _, c := range []struct {
		name string
		run  func(*db.Queries)
	}{
		{"movie cards", func(q *db.Queries) { _, _ = q.ListMovieItems(ctx, 1) }},
		{"show cards", func(q *db.Queries) { _, _ = q.ListShowItems(ctx, tv) }},
		{"recent movies", func(q *db.Queries) {
			_, _ = q.ListRecentlyAddedMovieItems(ctx, db.ListRecentlyAddedMovieItemsParams{LibraryID: 1, Limit: 20})
		}},
		{"movie cards by id", func(q *db.Queries) { _, _ = q.ListMovieCardsByIDs(ctx, ids) }},
		{"show cards by id", func(q *db.Queries) { _, _ = q.ListShowCardsByIDs(ctx, ids) }},
		{"movie cards by TMDB id", func(q *db.Queries) { _, _ = q.ListMovieItemsByTMDB(ctx, tmdbIDs) }},
		{"searched movies", func(q *db.Queries) { _, _ = q.ListMoviesByIDs(ctx, ids) }},
		{"searched shows", func(q *db.Queries) { _, _ = q.ListShowsByIDs(ctx, ids) }},
		{"a page's scores", func(q *db.Queries) {
			_, _ = q.ListTitleRatings(ctx, db.ListTitleRatingsParams{MediaType: "movie", TmdbID: 100001})
		}},
	} {
		p := &planner{DB: conn, tb: t}
		c.run(db.New(p))
		t.Logf("%s plan:\n%s", c.name, p.plan)
		if strings.Contains(p.plan, "SCAN rf") || strings.Contains(p.plan, "SCAN title_ratings") {
			t.Errorf("%s plan reads the scores whole", c.name)
		}
		if c.name != "a page's scores" && !strings.Contains(p.plan, "SEARCH rf USING PRIMARY KEY (media_type=? AND tmdb_id=?)") {
			t.Errorf("%s plan doesn't find the lead by its key", c.name)
		}
	}
}

// seedHomeLists makes Home's layout as full as a household might: ten
// household lists of 250 entries each, two thirds of them movies in the
// library and the rest shows, and three library lists (unwatched movies,
// dramas by title, continuing shows by last aired).
func seedHomeLists(tb testing.TB, conn *sql.DB, tvLibrary int64) {
	tb.Helper()
	ctx := tb.Context()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	list := func(name, kind, mediaType, params string) int64 {
		res, err := tx.ExecContext(ctx, `INSERT INTO media_lists (screen, name, source_kind, params, media_type, entry_limit) VALUES ('home', ?, ?, ?, ?, 250)`, name, kind, params, mediaType)
		if err != nil {
			tb.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	for k := range 10 {
		id := list(fmt.Sprintf("List %d", k), "import", "all", `{"format":"lines"}`)
		for r := 1; r <= 250; r++ {
			kind, tmdbID := "movie", 100000+(k*131+r*7)%2850
			if r%3 == 0 {
				kind, tmdbID = "tv", 200000+(k*97+r)%1100
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO media_list_entries (list_id, rank, media_type, tmdb_id, title) VALUES (?, ?, ?, ?, 'x')`, id, r, kind, tmdbID); err != nil {
				tb.Fatal(err)
			}
		}
	}
	list("Unwatched", "library", "movie", `{"libraryId":1,"filter":"unwatched"}`)
	list("Dramas", "library", "movie", `{"libraryId":1,"genre":"Drama","sort":"title"}`)
	list("Continuing", "library", "tv", fmt.Sprintf(`{"libraryId":%d,"filter":"continuing","sort":"aired"}`, tvLibrary))
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
}

// medianOf runs fn five times and returns the median time.
func medianOf(t *testing.T, fn func()) time.Duration {
	t.Helper()
	var times []time.Duration
	for range 5 {
		start := time.Now()
		fn()
		times = append(times, time.Since(start))
	}
	slices.Sort(times)
	return times[len(times)/2]
}

// report logs a median against its budget and fails over it: at the budget
// with strict, at five times it otherwise.
func report(t *testing.T, strict bool, name string, median, budget time.Duration) {
	t.Helper()
	limit := budget * 5
	if strict {
		limit = budget
	}
	t.Logf("%-14s median %6.1f ms  (budget %v)", name, float64(median.Microseconds())/1000, budget)
	if median > limit {
		t.Errorf("%s: median %v over %v", name, median, limit)
	}
}

func getOK(t *testing.T, c *http.Client, url string) {
	res, err := c.Get(url)
	if err != nil {
		t.Error(err)
		return
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("%s -> %d", url, res.StatusCode)
	}
}
