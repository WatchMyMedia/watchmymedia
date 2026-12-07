package ratings

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/mdblist/mdblisttest"
	"watchmymedia/server/internal/tmdb/tmdbtest"
)

func mustDate(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d.Add(12 * time.Hour)
}

// env is a database with libraries, a fake MDBList and a fake TMDB, and a
// Service on a clock the test moves. Titles and IDs are fictional.
type env struct {
	t       *testing.T
	conn    *sql.DB
	q       *db.Queries
	mdb     *mdblisttest.Server
	client  *mdblist.Client
	tmdb    *tmdbtest.Server
	s       *Service
	now     time.Time
	changed int
	fetched int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	conn, q := dbtest.Open(t)
	e := &env{t: t, conn: conn, q: q, mdb: mdblisttest.New(t), tmdb: tmdbtest.New(t), now: mustDate("2026-12-07")}
	e.exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m'), (2, 'movie', '4K', '/m4'), (3, 'tv', 'TV', '/t')`)
	clock := func() time.Time { return e.now }
	e.client = mdblist.New(mdblisttest.Key, mdblist.Options{BaseURL: e.mdb.URL, Limiter: rate.NewLimiter(rate.Inf, 0), Now: clock})
	e.s = New(Options{Queries: q, MDBList: e.client, TMDB: e.tmdb.Client(), Changed: func() { e.changed++ }, Fetched: func() { e.fetched++ }})
	e.s.Now = clock
	// TMDB's own score is checked in its own test.
	e.s.TMDBBatch = 0
	return e
}

func (e *env) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.conn.ExecContext(e.t.Context(), query, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) movie(lib, tmdbID int64, released string) {
	e.t.Helper()
	e.exec(`INSERT INTO movies (library_id, tmdb_id, title, release_date, genres) VALUES (?, ?, ?, ?, '[]')`, lib, tmdbID, fmt.Sprintf("Film %d", tmdbID), released)
}

func (e *env) show(tmdbID int64, firstAired string) {
	e.t.Helper()
	e.exec(`INSERT INTO shows (library_id, tmdb_id, title, first_air_date, genres) VALUES (3, ?, ?, ?, '[]')`, tmdbID, fmt.Sprintf("Show %d", tmdbID), firstAired)
}

func (e *env) on() {
	e.t.Helper()
	if err := e.s.SetEnabled(e.t.Context(), true); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) run() bool {
	e.t.Helper()
	more, err := e.s.RunOnce(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	return more
}

// scores is a title's stored scores as source=value, in source order.
func (e *env) scores(kind string, tmdbID int64) string {
	e.t.Helper()
	rows, err := e.q.ListTitleRatings(e.t.Context(), db.ListTitleRatingsParams{MediaType: kind, TmdbID: tmdbID})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%s=%g", r.Source, r.Value))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// lead is a title's lead as source=value, or "".
func (e *env) lead(kind string, tmdbID int64) string {
	e.t.Helper()
	var src sql.NullString
	var v sql.NullFloat64
	err := e.conn.QueryRowContext(e.t.Context(), `SELECT lead_source, lead_value FROM title_ratings_fetches WHERE media_type = ? AND tmdb_id = ?`, kind, tmdbID).Scan(&src, &v)
	if err != nil && err != sql.ErrNoRows {
		e.t.Fatal(err)
	}
	if !src.Valid {
		return ""
	}
	return fmt.Sprintf("%s=%g", src.String, v.Float64)
}

func rt(v float64) mdblisttest.Rating {
	return mdblisttest.Rating{Source: "tomatoes", Value: new(v), Score: int(v), Votes: 100}
}

func imdb(v float64) mdblisttest.Rating {
	return mdblisttest.Rating{Source: "imdb", Value: new(v), Score: int(v * 10), Votes: 5000}
}

// TestFetchBatches fetches every title in lookups of 100 of one kind,
// newest first, a title in two libraries once, then nothing until due.
func TestFetchBatches(t *testing.T) {
	e := newEnv(t)
	for i := range int64(230) {
		e.movie(1, 1000+i, fmt.Sprintf("%d-01-01", 1990+i%30))
		e.mdb.Title("movie", int(1000+i), rt(float64(50+i%50)), imdb(7))
	}
	e.movie(2, 1000, "1990-01-01") // the same film in 4K
	e.show(500, "2026-11-20")
	e.show(501, "2019-01-01")
	e.mdb.Title("show", 500, imdb(8.5))
	e.mdb.Title("show", 501, rt(70))
	e.on()
	e.changed, e.fetched = 0, 0

	if more := e.run(); more {
		t.Error("titles left after a run that fetched them all")
	}
	movies := e.mdb.Batches("movie")
	if len(movies) != 3 || len(movies[0]) != 100 || len(movies[1]) != 100 || len(movies[2]) != 30 {
		t.Fatalf("movie lookups %v; want 100, 100, 30", lens(movies))
	}
	seen := map[int64]bool{}
	for _, id := range slices.Concat(movies...) {
		if seen[id] {
			t.Errorf("movie %d asked for twice", id)
		}
		seen[id] = true
	}
	if first := movies[0][0]; (first-1000)%30 != 29 {
		t.Errorf("first movie asked for is %d; want one of the newest", first)
	}
	if shows := e.mdb.Batches("show"); len(shows) != 1 || !slices.Equal(shows[0], []int64{500, 501}) {
		t.Errorf("show lookups %v; want [500 501], newest first", shows)
	}
	if e.mdb.Count("/user") != 1 {
		t.Errorf("/user asked %d times; want once, for the day's quota", e.mdb.Count("/user"))
	}
	if got := e.scores("movie", 1000); got != "imdb=7 tomatoes=50" {
		t.Errorf("movie 1000 scores %q", got)
	}
	if got := e.lead("movie", 1000); got != "tomatoes=50" {
		t.Errorf("movie 1000 lead %q", got)
	}
	if got := e.lead("show", 500); got != "imdb=8.5" {
		t.Errorf("show 500 leads with %q; want IMDb, its only chosen score", got)
	}
	if e.fetched != 1 || e.changed != 0 {
		t.Errorf("clients told of new scores %d times and of every card %d; want new scores once a run", e.fetched, e.changed)
	}

	// Cards read the lead in the same query.
	e.exec(`INSERT INTO media_files (library_id, movie_id, path, size, mtime, status, parsed, height, added_at, match_status)
		SELECT 1, id, '/m/' || tmdb_id || '.mkv', 100, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', 1080, '2020-01-01T00:00:00.000Z', 'matched'
		FROM movies WHERE library_id = 1 AND tmdb_id IN (1000, 1001)`)
	items, err := e.q.ListMovieItems(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(items, func(r db.ListMovieItemsRow) bool { return r.TmdbID == 1000 })
	if i < 0 || items[i].LeadSource == nil || *items[i].LeadSource != "tomatoes" || *items[i].LeadValue != 50 || len(items) != 2 {
		t.Fatalf("cards %+v", items)
	}

	// Nothing is due a day later: nothing is sent.
	total := e.mdb.Total()
	e.now = e.now.Add(day)
	e.run()
	if e.mdb.Total() != total {
		t.Errorf("%d requests with nothing due", e.mdb.Total()-total)
	}
	// Two days on, the new show is due again, and only it.
	e.now = e.now.Add(day + time.Minute)
	e.run()
	if shows := e.mdb.Batches("show"); len(shows) != 2 || !slices.Equal(shows[1], []int64{500}) {
		t.Errorf("show lookups %v; want the new show again after 2 days", shows)
	}
}

func lens(b [][]int64) []int {
	out := make([]int, len(b))
	for i := range b {
		out[i] = len(b[i])
	}
	return out
}

// TestMissingAndDropped keeps a missing title's scores and asks again in
// 30 days, and drops a score its source no longer gives.
func TestMissingAndDropped(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.movie(1, 11, "2001-01-01")
	e.movie(1, 12, "2001-01-01")
	e.mdb.Title("movie", 10, rt(90), imdb(8))
	e.mdb.Title("movie", 12, rt(60))
	e.on()
	e.run()
	if e.scores("movie", 11) != "" || e.lead("movie", 11) != "" {
		t.Error("a title MDBList lacks has scores")
	}
	var missing int
	var next string
	if err := e.conn.QueryRow(`SELECT missing, next_at FROM title_ratings_fetches WHERE media_type = 'movie' AND tmdb_id = 11`).Scan(&missing, &next); err != nil {
		t.Fatal(err)
	}
	if missing != 1 || !db.ParseTime(next).Equal(e.now.Add(missingAgain)) {
		t.Errorf("missing title: missing %d, next %s", missing, next)
	}

	// A month on: RT drops film 10's score, MDBList finds 11, and loses 12.
	e.mdb.Title("movie", 10, imdb(8))
	e.mdb.Title("movie", 11, imdb(6.5))
	e.mdb.Forget("movie", 12)
	e.now = e.now.Add(missingAgain + time.Minute)
	e.run()
	if got, lead := e.scores("movie", 10), e.lead("movie", 10); got != "imdb=8" || lead != "imdb=8" {
		t.Errorf("film 10 after RT dropped it: %q, lead %q", got, lead)
	}
	if got := e.scores("movie", 11); got != "imdb=6.5" {
		t.Errorf("film 11 once found: %q", got)
	}
	if got, lead := e.scores("movie", 12), e.lead("movie", 12); got != "tomatoes=60" || lead != "tomatoes=60" {
		t.Errorf("film 12 MDBList lost kept %q, lead %q; want its old scores", got, lead)
	}
}

// TestUnknownSourceKept stores a source the server doesn't word without
// showing it, and reads scores sent on another scale.
func TestUnknownSourceKept(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.mdb.Title("movie", 10,
		mdblisttest.Rating{Source: "newsite", Value: new(4.0), Score: 80},
		mdblisttest.Rating{Source: "letterboxd", Value: new(8.2), Score: 82},
		mdblisttest.Rating{Source: "metacritic", Value: nil, Score: 0})
	e.on()
	e.run()
	if got := e.scores("movie", 10); got != "letterboxd=4.1 newsite=4" {
		t.Errorf("stored %q", got)
	}
	if got := e.lead("movie", 10); got != "" {
		t.Errorf("lead %q from sources not chosen", got)
	}
	rs, err := e.s.ForTitle(t.Context(), "movie", 10, "2001-01-01")
	if err != nil || len(rs) != 0 {
		t.Errorf("page shows %+v, %v; want nothing until chosen", rs, err)
	}
	if err := e.s.SetSources(t.Context(), []string{"letterboxd", "imdb"}); err != nil {
		t.Fatal(err)
	}
	rs, _ = e.s.ForTitle(t.Context(), "movie", 10, "2001-01-01")
	if len(rs) != 1 || rs[0].Display != "4.1" || e.lead("movie", 10) != "letterboxd=4.1" {
		t.Errorf("page shows %+v, lead %q", rs, e.lead("movie", 10))
	}
}

// TestReserve spends at most half of what is left today above the reserve
// kept for lists, stops below it, and starts again when the day resets.
func TestReserve(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.mdb.Title("movie", 10, rt(90))
	e.s.Requests = 1000
	reset := e.now.UTC().Truncate(day).Add(day)
	for _, c := range []struct{ limit, want int }{
		{1000, 499}, // half of the 999 left after asking /user
		{350, 149},  // down to the reserve
		{250, 49},
	} {
		e.mdb.Quota(c.limit, reset)
		e.client.SetKey("")
		e.client.SetKey(mdblisttest.Key)
		got, err := e.s.budget(t.Context(), e.now)
		if err != nil || got != c.want {
			t.Errorf("budget with %d a day = %d, %v; want %d", c.limit, got, err, c.want)
		}
	}

	e.mdb.Quota(150, reset)
	e.client.SetKey("")
	e.client.SetKey(mdblisttest.Key)
	e.on()
	total := e.mdb.Total()
	e.run()
	if e.mdb.Total() != total+1 || len(e.mdb.Batches("movie")) != 0 {
		t.Fatalf("below the reserve: %d requests, lookups %v; want /user alone", e.mdb.Total()-total, e.mdb.Batches("movie"))
	}
	o, err := e.s.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(o.LastError, "kept for lists") || o.LastErrorKind != KindLimit || o.NextFetchAt == nil || !o.NextFetchAt.Equal(reset) {
		t.Errorf("overview %q (%s), next %v; want kept for lists until %v", o.LastError, o.LastErrorKind, o.NextFetchAt, reset)
	}
	if o.RequestsLeft == nil || *o.RequestsLeft != 149 || o.RequestsPerDay != 150 || o.Fetching {
		t.Errorf("requests left %v of %d, fetching %v", o.RequestsLeft, o.RequestsPerDay, o.Fetching)
	}
	e.now = e.now.Add(time.Hour)
	e.run()
	if e.mdb.Total() != total+1 {
		t.Error("asked MDBList again before the day reset")
	}

	// After midnight UTC the day starts again.
	e.now = reset.Add(time.Minute)
	e.mdb.Quota(1000, reset.Add(day))
	e.run()
	if len(e.mdb.Batches("movie")) != 1 || e.scores("movie", 10) != "tomatoes=90" {
		t.Errorf("after the reset: lookups %v, scores %q", e.mdb.Batches("movie"), e.scores("movie", 10))
	}
	if o, _ := e.s.Overview(t.Context()); o.LastError != "" || o.LastErrorKind != "" || o.LastErrorAt != nil {
		t.Errorf("error %q (%s) at %v after a fetch that worked", o.LastError, o.LastErrorKind, o.LastErrorAt)
	}
}

// TestDailyLimit pauses on a 429 until Retry-After, without logging it as
// a failure, and fetches once it has passed.
func TestDailyLimit(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.mdb.Title("movie", 10, rt(90))
	e.on()
	e.mdb.Fail(http.StatusTooManyRequests)
	e.run()
	o, _ := e.s.Overview(t.Context())
	if !strings.Contains(o.LastError, "daily limit") || o.LastErrorKind != KindLimit || o.NextFetchAt == nil || !o.NextFetchAt.Equal(e.now.Add(time.Hour)) {
		t.Errorf("overview %q (%s), next %v; want the daily limit until an hour on", o.LastError, o.LastErrorKind, o.NextFetchAt)
	}
	if o.LastErrorAt == nil || !o.LastErrorAt.Equal(e.now) {
		t.Errorf("stopped at %v, want %v", o.LastErrorAt, e.now)
	}
	total := e.mdb.Total()
	e.now = e.now.Add(30 * time.Minute)
	e.mdb.Fail(0)
	e.run()
	if e.mdb.Total() != total {
		t.Error("asked MDBList again before Retry-After")
	}
	e.now = e.now.Add(31 * time.Minute)
	e.run()
	if e.scores("movie", 10) != "tomatoes=90" {
		t.Error("no scores after the limit passed")
	}

	// A 429 in the middle of a run keeps what was fetched before it, and
	// an admin's Fetch again waits for the next run.
	e.movie(1, 11, "2001-01-01")
	e.mdb.Title("movie", 10, rt(42))
	if err := e.s.Refresh("movie", 10, "2001-01-01"); err != nil {
		t.Fatal(err)
	}
	e.mdb.Fail(http.StatusTooManyRequests)
	e.run()
	if e.scores("movie", 10) != "tomatoes=90" || e.scores("movie", 11) != "" {
		t.Error("a refused lookup changed scores")
	}
	e.mdb.Fail(0)
	e.now = e.now.Add(2 * time.Hour)
	e.run()
	if e.scores("movie", 10) != "tomatoes=42" {
		t.Errorf("Fetch again lost to the limit: %q", e.scores("movie", 10))
	}
}

// TestRefusedKey stops on a refused key, tries it again after 6 hours,
// and at once when an admin saves a key.
func TestRefusedKey(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.mdb.Title("movie", 10, rt(90))
	e.on()
	e.mdb.SetKey("another-key")
	e.run()
	o, _ := e.s.Overview(t.Context())
	if o.LastError != "MDBList refused the key" || o.LastErrorKind != KindRefused || !e.client.Refused() {
		t.Errorf("overview %q (%s), refused %v", o.LastError, o.LastErrorKind, e.client.Refused())
	}
	if err := e.s.Refresh("movie", 10, "2001-01-01"); !errors.Is(err, ErrKeyRefused) {
		t.Errorf("Fetch again with a refused key = %v", err)
	}
	total := e.mdb.Total()
	e.now = e.now.Add(time.Hour)
	e.run()
	if e.mdb.Total() != total {
		t.Error("asked MDBList again with a refused key")
	}
	e.client.SetKey("another-key")
	if err := e.s.KeyChanged(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.run()
	if e.scores("movie", 10) != "tomatoes=90" || e.client.Refused() {
		t.Errorf("a new key fetched %q, refused %v", e.scores("movie", 10), e.client.Refused())
	}
	// Clearing the key turns scores off.
	e.client.SetKey("")
	if err := e.s.KeyChanged(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e.s.Enabled() || e.lead("movie", 10) != "" {
		t.Error("scores still on without a key")
	}
}

// TestOffAndOn sends MDBList nothing while scores are off, clears every
// lead and keeps the scores, and turns them on again without fetching.
func TestOffAndOn(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.movie(1, 11, "2001-01-01")
	e.mdb.Title("movie", 10, rt(90), imdb(7))
	e.mdb.Title("movie", 11, imdb(6))
	e.run()
	if e.mdb.Total() != 0 {
		t.Fatalf("%d requests to MDBList with scores off", e.mdb.Total())
	}
	if rs, _ := e.s.ForTitle(t.Context(), "movie", 10, ""); rs != nil {
		t.Error("a page shows scores while they are off")
	}
	if err := e.s.Refresh("movie", 10, ""); !errors.Is(err, ErrOff) {
		t.Errorf("Refresh while off: %v", err)
	}

	e.on()
	e.run()
	if e.lead("movie", 10) != "tomatoes=90" || e.lead("movie", 11) != "imdb=6" {
		t.Fatalf("leads %q %q", e.lead("movie", 10), e.lead("movie", 11))
	}
	if err := e.s.SetEnabled(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if e.lead("movie", 10) != "" || e.lead("movie", 11) != "" || e.scores("movie", 10) != "imdb=7 tomatoes=90" {
		t.Error("off left a lead or lost the scores")
	}
	total := e.mdb.Total()
	e.on()
	e.run()
	if e.mdb.Total() != total {
		t.Error("turning scores on again fetched what was stored")
	}
	if e.lead("movie", 10) != "tomatoes=90" || e.lead("movie", 11) != "imdb=6" {
		t.Errorf("leads back %q %q", e.lead("movie", 10), e.lead("movie", 11))
	}

	// The order changes every lead in one go.
	if err := e.s.SetSources(t.Context(), []string{"imdb", "tomatoes"}); err != nil {
		t.Fatal(err)
	}
	if e.lead("movie", 10) != "imdb=7" || e.lead("movie", 11) != "imdb=6" {
		t.Errorf("after the order changed: %q %q", e.lead("movie", 10), e.lead("movie", 11))
	}
	rs, _ := e.s.ForTitle(t.Context(), "movie", 10, "")
	if len(rs) != 2 || rs[0].Source != "imdb" || rs[1].Source != "tomatoes" {
		t.Errorf("page order %+v", rs)
	}
	if err := e.s.SetSources(t.Context(), []string{"metacritic"}); err != nil {
		t.Fatal(err)
	}
	if e.lead("movie", 10) != "" {
		t.Error("a lead from a source no longer chosen")
	}
	if err := e.s.SetSources(t.Context(), nil); err == nil {
		t.Error("no sources at all saved")
	}

	// A restart reads the switch and the order back.
	again := New(Options{Queries: e.q, MDBList: e.client})
	if err := again.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !again.Enabled() || !slices.Equal(again.Sources(), []string{"metacritic"}) {
		t.Errorf("after a restart: on %v, sources %v", again.Enabled(), again.Sources())
	}
	// Without a key, the switch reads as off.
	off := New(Options{Queries: e.q, MDBList: mdblist.New("", mdblist.Options{})})
	if err := off.Load(t.Context()); err != nil || off.Enabled() {
		t.Errorf("on without a key: %v, %v", off.Enabled(), err)
	}
	if err := off.SetEnabled(t.Context(), true); !errors.Is(err, ErrNoKey) {
		t.Errorf("turned on without a key: %v", err)
	}
}

// TestWanted fetches a title a page asks for first, in a lookup of its
// own, and one an admin asks for again though it isn't due.
func TestWanted(t *testing.T) {
	e := newEnv(t)
	for i := range int64(5) {
		e.movie(1, 10+i, "2001-01-01")
		e.mdb.Title("movie", int(10+i), rt(float64(80+i)))
	}
	e.on()
	if rs, err := e.s.ForTitle(t.Context(), "movie", 13, "2001-01-01"); err != nil || rs != nil {
		t.Fatalf("a title never fetched shows %+v, %v", rs, err)
	}
	e.run()
	b := e.mdb.Batches("movie")
	if len(b) != 2 || !slices.Equal(b[0], []int64{13}) || len(b[1]) != 4 {
		t.Fatalf("lookups %v; want the page's title first", b)
	}
	rs, _ := e.s.ForTitle(t.Context(), "movie", 13, "2001-01-01")
	if len(rs) != 1 || rs[0].Display != "83%" {
		t.Errorf("page shows %+v", rs)
	}

	// A title fetched and missing isn't asked again for its page.
	e.movie(1, 20, "2001-01-01")
	e.run()
	e.s.ForTitle(t.Context(), "movie", 20, "")
	e.run()
	if n := len(e.mdb.Batches("movie")); n != 3 {
		t.Errorf("%d lookups; a missing title was asked again for its page", n)
	}
	// An admin's Fetch again asks though it isn't due.
	e.mdb.Title("movie", 10, rt(55))
	if err := e.s.Refresh("movie", 10, "2001-01-01"); err != nil {
		t.Fatal(err)
	}
	e.run()
	if got := e.scores("movie", 10); got != "tomatoes=55" {
		t.Errorf("after Fetch again: %q", got)
	}
}

// TestTMDBScores refreshes TMDB's own score and vote count with review
// scores off, on the same schedule, and keeps a score TMDB lost.
func TestTMDBScores(t *testing.T) {
	e := newEnv(t)
	e.s.TMDBBatch = 200
	e.movie(1, 10, "2001-01-01")
	e.movie(2, 10, "2001-01-01")
	e.movie(1, 11, "2001-01-01")
	e.show(30, "2001-01-01")
	e.exec(`UPDATE movies SET rating = 6.1`)
	e.tmdb.JSON("/movie/10", map[string]any{"id": 10, "vote_average": 7.25, "vote_count": 1834})
	e.tmdb.JSON("/tv/30", map[string]any{"id": 30, "vote_average": 8.5, "vote_count": 40})
	e.run()
	if e.mdb.Total() != 0 {
		t.Error("MDBList asked with review scores off")
	}
	rows, err := e.conn.Query(`SELECT library_id, tmdb_id, rating, rating_votes FROM movies ORDER BY library_id, tmdb_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var lib, id int64
		var rating sql.NullFloat64
		var votes sql.NullInt64
		if err := rows.Scan(&lib, &id, &rating, &votes); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d/%d %g %d", lib, id, rating.Float64, votes.Int64))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"1/10 7.25 1834", "1/11 6.1 0", "2/10 7.25 1834"}; !slices.Equal(got, want) {
		t.Errorf("movies %v; want %v", got, want)
	}
	var showVotes int64
	if err := e.conn.QueryRow(`SELECT rating_votes FROM shows WHERE tmdb_id = 30`).Scan(&showVotes); err != nil || showVotes != 40 {
		t.Errorf("show votes %d, %v", showVotes, err)
	}
	var next string
	if err := e.conn.QueryRow(`SELECT tmdb_next_at FROM title_ratings_fetches WHERE media_type = 'movie' AND tmdb_id = 11`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	if !db.ParseTime(next).Equal(e.now.Add(missingAgain)) {
		t.Errorf("a title TMDB lacks is due %s", next)
	}
	calls := e.tmdb.Total()
	e.now = e.now.Add(7 * day)
	e.run()
	if e.tmdb.Total() != calls {
		t.Error("TMDB asked again before a month passed")
	}
	e.now = e.now.Add(24 * day)
	e.run()
	if e.tmdb.Total() != calls+3 {
		t.Errorf("%d TMDB requests a month on; want 3", e.tmdb.Total()-calls)
	}
}

// TestSweep deletes the scores of titles no library holds.
func TestSweep(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.movie(1, 11, "2001-01-01")
	e.mdb.Title("movie", 10, rt(90))
	e.mdb.Title("movie", 11, rt(80))
	e.on()
	e.run()
	e.exec(`DELETE FROM movies WHERE tmdb_id = 11`)
	e.now = e.now.Add(sweepEvery)
	e.run()
	var n int
	if err := e.conn.QueryRow(`SELECT (SELECT COUNT(*) FROM title_ratings WHERE tmdb_id = 11) + (SELECT COUNT(*) FROM title_ratings_fetches WHERE tmdb_id = 11)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows left for a title no library holds, %v", n, err)
	}
	if e.scores("movie", 10) != "tomatoes=90" {
		t.Error("the sweep took a title still held")
	}
}

// TestOverview lists the chosen sources first, with how many titles have
// each.
func TestOverview(t *testing.T) {
	e := newEnv(t)
	e.movie(1, 10, "2001-01-01")
	e.movie(1, 11, "2001-01-01")
	e.movie(1, 12, "2001-01-01")
	e.mdb.Title("movie", 10, rt(90), imdb(7))
	e.mdb.Title("movie", 11, imdb(6))
	e.on()
	e.run()
	if err := e.s.SetSources(t.Context(), []string{"imdb", "letterboxd"}); err != nil {
		t.Fatal(err)
	}
	o, err := e.s.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if o.Titles != 3 || o.TitlesWithScores != 2 || o.LastFetchAt == nil || len(o.Sources) != len(sources) {
		t.Errorf("overview %+v", o)
	}
	var order []string
	for _, s := range o.Sources[:3] {
		order = append(order, fmt.Sprintf("%s:%v:%d", s.Example.Source, s.Chosen, s.Titles))
	}
	if want := []string{"imdb:true:2", "letterboxd:true:0", "tomatoes:false:1"}; !slices.Equal(order, want) {
		t.Errorf("sources %v; want %v", order, want)
	}
	if o.NextFetchAt == nil || !o.NextFetchAt.After(e.now) {
		t.Errorf("next fetch %v", o.NextFetchAt)
	}
	// Film 12 is missing; every title was fetched in the one run, and is
	// due again in a month, together.
	if o.TitlesMissing != 1 || o.LastFetchTitles != 2 || o.NextFetchTitles != 3 || o.Fetching || o.RequestsPerDay != 1000 || o.LastErrorKind != "" {
		t.Errorf("missing %d, last fetch %d, next %d, fetching %v, a day %d, kind %q",
			o.TitlesMissing, o.LastFetchTitles, o.NextFetchTitles, o.Fetching, o.RequestsPerDay, o.LastErrorKind)
	}

	// Fetch again for one title: the last fetch is that title alone.
	e.mdb.Title("movie", 11, imdb(6.4))
	if err := e.s.Refresh("movie", 11, "2001-01-01"); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Minute)
	e.run()
	if o, _ := e.s.Overview(t.Context()); o.LastFetchTitles != 1 {
		t.Errorf("last fetch after Fetch again: %d titles", o.LastFetchTitles)
	}
}

// TestFetching says a fetch is under way while titles are left for the
// next run, and not while an error holds fetching back.
func TestFetching(t *testing.T) {
	e := newEnv(t)
	for id := int64(1); id <= 101; id++ {
		e.movie(1, id, "2001-01-01")
	}
	e.s.Requests = 1
	e.on()
	if !e.run() {
		t.Fatal("one lookup fetched 101 titles")
	}
	e.s.setNextRun(e.now.Add(e.s.Delay))
	o, err := e.s.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !o.Fetching || o.NextFetchAt == nil || !o.NextFetchAt.Equal(e.now.Add(e.s.Delay)) || o.NextFetchTitles != 1 {
		t.Errorf("titles left: fetching %v, next %v for %d", o.Fetching, o.NextFetchAt, o.NextFetchTitles)
	}

	e.mdb.Fail(http.StatusServiceUnavailable)
	e.now = e.now.Add(e.s.Delay)
	if _, err := e.s.RunOnce(t.Context()); err == nil {
		t.Error("no error from a busy MDBList")
	}
	o, _ = e.s.Overview(t.Context())
	if o.Fetching || o.LastErrorKind != KindUnreachable || !strings.Contains(o.LastError, "Couldn't reach MDBList") {
		t.Errorf("MDBList down: fetching %v, %q (%s)", o.Fetching, o.LastError, o.LastErrorKind)
	}

	e.mdb.Fail(0)
	e.now = e.now.Add(e.s.Delay)
	if e.run() {
		t.Error("titles left after every title was fetched")
	}
	o, _ = e.s.Overview(t.Context())
	if o.Fetching || o.LastErrorKind != "" || o.LastFetchTitles != 0 || o.TitlesMissing != 101 {
		t.Errorf("done: fetching %v, kind %q, last fetch %d, missing %d", o.Fetching, o.LastErrorKind, o.LastFetchTitles, o.TitlesMissing)
	}
}
