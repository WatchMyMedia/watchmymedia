package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/mdblist/mdblisttest"
	"watchmymedia/server/internal/ratings"
)

// ratingsEnv is listsEnv with the review scores' job in reach, so a test
// runs it when it likes. The titles are seedRowsLibrary's.
type ratingsEnv struct {
	*listsEnv
	job          *ratings.Service
	bus          *events.Bus
	movie, show  int64 // Lantern 0 and Harbour 0
	plain, other int64 // Lantern 1, with no scores, and Harbour 1
}

func newRatingsEnv(t *testing.T) *ratingsEnv {
	t.Helper()
	e := &ratingsEnv{}
	e.listsEnv = newListsEnv(t, func(d *Deps) {
		e.job = ratings.New(ratings.Options{Queries: d.Queries, MDBList: d.Lists.MDBList(), Changed: RatingsChangedPublisher(d.Bus), Fetched: RatingsFetchedPublisher(d.Bus)})
		d.Ratings = e.job
		e.bus = d.Bus
	})
	id := func(table string, tmdbID int) int64 {
		var id int64
		if err := e.conn.QueryRow(`SELECT id FROM `+table+` WHERE tmdb_id = ?`, tmdbID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	e.movie, e.plain, e.show, e.other = id("movies", 9001), id("movies", 9002), id("shows", 9101), id("shows", 9102)
	f := func(v float64) *float64 { return &v }
	e.mdb.Title("movie", 9001,
		mdblisttest.Rating{Source: "tomatoes", Value: f(92), Score: 92, Votes: 312, URL: "https://www.rottentomatoes.com/m/lantern"},
		mdblisttest.Rating{Source: "imdb", Value: f(7.8), Score: 78, Votes: 184210, URL: "https://www.imdb.com/title/tt9000000/"},
		mdblisttest.Rating{Source: "letterboxd", Value: f(4.1), Score: 82, Votes: 900})
	e.mdb.Title("movie", 9002)
	e.mdb.Title("show", 9101, mdblisttest.Rating{Source: "popcorn", Value: f(88), Score: 88, Votes: 5214})
	return e
}

func (e *ratingsEnv) fetch() {
	e.t.Helper()
	if _, err := e.job.RunOnce(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *ratingsEnv) settings(body string) (Settings, reply) {
	e.t.Helper()
	var s Settings
	method := http.MethodPut
	if body == "" {
		method = http.MethodGet
	}
	res := e.admin(method, "/api/settings", body, &s)
	return s, res
}

func (e *ratingsEnv) moviePage(id int64) MovieDetail {
	e.t.Helper()
	var m MovieDetail
	if res := e.admin(http.MethodGet, fmt.Sprintf("/api/movies/%d", id), "", &m); res.StatusCode != http.StatusOK {
		e.t.Fatalf("movie page: %d %s", res.StatusCode, res.Body)
	}
	return m
}

func (e *ratingsEnv) showPage(id int64) ShowDetail {
	e.t.Helper()
	var s ShowDetail
	if res := e.admin(http.MethodGet, fmt.Sprintf("/api/shows/%d", id), "", &s); res.StatusCode != http.StatusOK {
		e.t.Fatalf("show page: %d %s", res.StatusCode, res.Body)
	}
	return s
}

// leads is every card's lead on the movie grid, Home's recently added
// movies and the TV grid, and search's, as title=display, as the admin
// sees them.
func (e *ratingsEnv) leads() []string {
	e.t.Helper()
	return e.leadsAs(e.admin)
}

// leadsAs is leads as get's person sees them.
func (e *ratingsEnv) leadsAs(get func(method, path, body string, out any) reply) []string {
	e.t.Helper()
	var out []string
	add := func(where, title string, r *TitleRating) {
		if r != nil {
			out = append(out, fmt.Sprintf("%s:%s=%s %s", where, title, r.Label, r.Display))
		}
	}
	var grid ItemList
	get(http.MethodGet, "/api/libraries/1/items?sort=title", "", &grid)
	for _, it := range grid.Items {
		add("grid", it.Title, it.LeadRating)
	}
	get(http.MethodGet, fmt.Sprintf("/api/libraries/%d/items?sort=title", e.tv), "", &grid)
	for _, it := range grid.Items {
		add("tv", it.Title, it.LeadRating)
	}
	var home HomeData
	get(http.MethodGet, "/api/home", "", &home)
	for _, it := range home.RecentlyAddedMovies {
		add("home", it.Title, it.LeadRating)
	}
	var found SearchResults
	get(http.MethodGet, "/api/search?q=Lantern%200", "", &found)
	for _, m := range found.Movies {
		add("search", m.Title, m.LeadRating)
	}
	get(http.MethodGet, "/api/search?q=Harbour%200", "", &found)
	for _, s := range found.Shows {
		add("search", s.Title, s.LeadRating)
	}
	slices.Sort(out)
	return out
}

func labels(rs []TitleRating) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Label + " " + r.Display
	}
	return out
}

// TestRatingsWithoutKey keeps scores off with no MDBList key: they can't
// be turned on, pages and cards show none, and MDBList hears nothing.
func TestRatingsWithoutKey(t *testing.T) {
	e := newRatingsEnv(t)
	s, _ := e.settings("")
	if s.RatingsEnabled || !slices.Equal(s.RatingsSources, ratings.DefaultSources) {
		t.Errorf("settings: on %v, sources %v", s.RatingsEnabled, s.RatingsSources)
	}
	if _, res := e.settings(`{"ratingsEnabled":true}`); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("turned on without a key: %d %s", res.StatusCode, res.Body)
	}
	e.fetch()
	if e.mdb.Total() != 0 {
		t.Errorf("%d requests to MDBList without a key", e.mdb.Total())
	}
	if m := e.moviePage(e.movie); m.Ratings != nil {
		t.Errorf("movie page ratings %+v", m.Ratings)
	}
	if l := e.leads(); len(l) != 0 {
		t.Errorf("leads %v", l)
	}
	var o RatingsOverview
	if res := e.admin(http.MethodGet, "/api/rating-sources", "", &o); res.StatusCode != http.StatusOK {
		t.Fatalf("rating sources: %d %s", res.StatusCode, res.Body)
	}
	if len(o.Sources) != len(ratings.All()) || o.Sources[0].Source != "tomatoes" || !o.Sources[0].Chosen || o.Sources[0].Label != "RT" ||
		o.Sources[0].Example.Display != "92%" || o.Sources[0].Example.VotesText != "312 reviews" || o.Sources[0].Note != "" || o.Titles != 8 || o.NextFetchAt != nil {
		t.Errorf("overview %+v", o)
	}
	if res := e.admin(http.MethodPost, fmt.Sprintf("/api/movies/%d/ratings/refresh", e.movie), "", nil); res.StatusCode != http.StatusConflict ||
		!strings.Contains(string(res.Body), "Review scores are off. Turn them on in Settings › Server › Ratings.") {
		t.Errorf("Fetch again while off: %d %s", res.StatusCode, res.Body)
	}
}

// TestRatingsOnAndOff turns scores on with a key in one request, shows
// them on pages and cards once fetched, follows the order, and turns them
// off and on again without fetching.
func TestRatingsOnAndOff(t *testing.T) {
	e := newRatingsEnv(t)
	s, res := e.settings(fmt.Sprintf(`{"listsMdblistKey":%q,"ratingsEnabled":true}`, mdblisttest.Key))
	if res.StatusCode != http.StatusOK || !s.RatingsEnabled {
		t.Fatalf("turning on with a key: %d %s", res.StatusCode, res.Body)
	}
	if m := e.moviePage(e.movie); m.Ratings != nil {
		t.Errorf("ratings before any fetch: %+v", m.Ratings)
	}
	if _, err := e.conn.Exec(`UPDATE movies SET rating = 7.4, rating_votes = 1834 WHERE tmdb_id = 9001;
		UPDATE movies SET rating = NULL, rating_votes = NULL WHERE tmdb_id = 9002`); err != nil {
		t.Fatal(err)
	}
	e.fetch()

	m := e.moviePage(e.movie)
	if got := labels(m.Ratings); !slices.Equal(got, []string{"RT 92%", "IMDb 7.8"}) {
		t.Errorf("movie page %v; want RT then IMDb, Letterboxd not chosen", got)
	}
	want := TitleRating{Source: "tomatoes", Label: "RT", Name: "Rotten Tomatoes", Display: "92%", Spoken: "Rotten Tomatoes, 92 percent",
		Score: 92, Votes: 312, VotesText: "312 reviews", URL: "https://www.rottentomatoes.com/m/lantern"}
	if len(m.Ratings) > 0 && m.Ratings[0] != want {
		t.Errorf("RT on the page %+v", m.Ratings[0])
	}
	tmdbWant := TitleRating{Source: "tmdb", Label: "TMDB", Name: "The Movie Database", Display: "7.4", Spoken: "The Movie Database, 7.4 out of 10",
		Score: 74, Votes: 1834, VotesText: "1,834 votes"}
	if m.TMDBRating == nil || *m.TMDBRating != tmdbWant {
		t.Errorf("tmdbRating %+v", m.TMDBRating)
	}
	if p := e.moviePage(e.plain); p.Ratings != nil || p.TMDBRating != nil {
		t.Errorf("a title with no scores: %+v, %+v", p.Ratings, p.TMDBRating)
	}
	if got := labels(e.showPage(e.show).Ratings); !slices.Equal(got, []string{"RT Audience 88%"}) {
		t.Errorf("show page %v", got)
	}
	wantLeads := []string{"grid:Lantern 0=RT 92%", "home:Lantern 0=RT 92%", "search:Harbour 0=RT Audience 88%", "search:Lantern 0=RT 92%", "tv:Harbour 0=RT Audience 88%"}
	if got := e.leads(); !slices.Equal(got, wantLeads) {
		t.Errorf("leads\n got %v\nwant %v", got, wantLeads)
	}

	// The order changes the page and every card.
	if _, res := e.settings(`{"ratingsSources":["imdb","letterboxd","tomatoes"]}`); res.StatusCode != http.StatusOK {
		t.Fatalf("order: %d %s", res.StatusCode, res.Body)
	}
	if got := labels(e.moviePage(e.movie).Ratings); !slices.Equal(got, []string{"IMDb 7.8", "Letterboxd 4.1", "RT 92%"}) {
		t.Errorf("movie page in the new order %v", got)
	}
	if got := e.leads(); !slices.Equal(got, []string{"grid:Lantern 0=IMDb 7.8", "home:Lantern 0=IMDb 7.8", "search:Lantern 0=IMDb 7.8"}) {
		t.Errorf("leads in the new order %v", got)
	}
	for _, bad := range []string{`[]`, `["nope"]`, `["imdb","imdb"]`} {
		if _, res := e.settings(`{"ratingsSources":` + bad + `}`); res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("sources %s saved: %d", bad, res.StatusCode)
		}
	}
	var o RatingsOverview
	e.admin(http.MethodGet, "/api/rating-sources", "", &o)
	var order []string
	for _, src := range o.Sources[:4] {
		order = append(order, fmt.Sprintf("%s:%v:%d", src.Source, src.Chosen, src.Titles))
	}
	if !slices.Equal(order, []string{"imdb:true:1", "letterboxd:true:1", "tomatoes:true:1", "popcorn:false:1"}) {
		t.Errorf("sources %v", order)
	}
	if o.TitlesWithScores != 2 || o.LastFetchAt == nil || o.NextFetchAt == nil || o.RequestsLeft == nil || o.LastError != "" {
		t.Errorf("overview %+v", o)
	}

	// Off: nothing shows, nothing is fetched, the scores stay.
	requests := e.mdb.Total()
	if s, _ := e.settings(`{"ratingsEnabled":false}`); s.RatingsEnabled {
		t.Error("still on")
	}
	if m := e.moviePage(e.movie); m.Ratings != nil || m.TMDBRating == nil || *m.TMDBRating != tmdbWant {
		t.Errorf("off: ratings %+v, TMDB's %+v (TMDB's stays)", m.Ratings, m.TMDBRating)
	}
	if l := e.leads(); len(l) != 0 {
		t.Errorf("off: leads %v", l)
	}
	e.settings(`{"ratingsEnabled":true}`)
	e.fetch()
	if e.mdb.Total() != requests {
		t.Errorf("turning on again sent %d requests", e.mdb.Total()-requests)
	}
	if got := labels(e.moviePage(e.movie).Ratings); len(got) != 3 {
		t.Errorf("on again %v", got)
	}

	// Clearing the key turns scores off.
	if s, _ := e.settings(`{"listsMdblistKey":""}`); s.RatingsEnabled {
		t.Error("on without a key")
	}
}

// TestRefreshRatings fetches one title again for an admin, soon.
func TestRefreshRatings(t *testing.T) {
	e := newRatingsEnv(t)
	e.settings(fmt.Sprintf(`{"listsMdblistKey":%q,"ratingsEnabled":true}`, mdblisttest.Key))
	e.fetch()
	f := func(v float64) *float64 { return &v }
	e.mdb.Title("movie", 9001, mdblisttest.Rating{Source: "tomatoes", Value: f(95), Score: 95})
	e.mdb.Title("show", 9102, mdblisttest.Rating{Source: "tomatoes", Value: f(61), Score: 61})
	for path, want := range map[string]int{
		fmt.Sprintf("/api/movies/%d/ratings/refresh", e.movie): http.StatusAccepted,
		fmt.Sprintf("/api/shows/%d/ratings/refresh", e.other):  http.StatusAccepted,
		"/api/movies/99999/ratings/refresh":                    http.StatusNotFound,
		"/api/shows/99999/ratings/refresh":                     http.StatusNotFound,
	} {
		if res := e.admin(http.MethodPost, path, "", nil); res.StatusCode != want {
			t.Errorf("%s: %d; want %d", path, res.StatusCode, want)
		}
	}
	if res := e.asMember(http.MethodPost, fmt.Sprintf("/api/movies/%d/ratings/refresh", e.movie), "", nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("a member fetched again: %d", res.StatusCode)
	}
	if res := e.asMember(http.MethodGet, "/api/rating-sources", "", nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("a member read the sources: %d", res.StatusCode)
	}
	e.fetch()
	if got := labels(e.moviePage(e.movie).Ratings); !slices.Equal(got, []string{"RT 95%"}) {
		t.Errorf("after Fetch again %v", got)
	}
	if got := labels(e.showPage(e.other).Ratings); !slices.Equal(got, []string{"RT 61%"}) {
		t.Errorf("show after Fetch again %v", got)
	}

	// Once MDBList refuses the stored key, Fetch again says what to do.
	e.mdb.SetKey("another-key")
	e.admin(http.MethodPost, fmt.Sprintf("/api/movies/%d/ratings/refresh", e.movie), "", nil)
	if _, err := e.job.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	res := e.admin(http.MethodPost, fmt.Sprintf("/api/movies/%d/ratings/refresh", e.movie), "", nil)
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(res.Body), "MDBList refused the stored key. Enter a new one in Settings › Server › Ratings.") {
		t.Errorf("Fetch again with a refused key: %d %s", res.StatusCode, res.Body)
	}
	var o RatingsOverview
	e.admin(http.MethodGet, "/api/rating-sources", "", &o)
	if o.LastErrorKind != "refused" || o.Fetching || o.LastErrorAt == nil {
		t.Errorf("refused key: kind %q, fetching %v, at %v", o.LastErrorKind, o.Fetching, o.LastErrorAt)
	}
}

// TestRatingsOverview says how the fetch went: titles MDBList has no
// entry for, the last fetch's titles, the next fetch's and the key's
// daily allowance, with fetching and titlesMissing always in the reply.
func TestRatingsOverview(t *testing.T) {
	e := newRatingsEnv(t)
	res := e.admin(http.MethodGet, "/api/rating-sources", "", nil)
	for _, field := range []string{`"fetching":false`, `"titlesMissing":0`} {
		if !strings.Contains(string(res.Body), field) {
			t.Errorf("reply while off lacks %s: %s", field, res.Body)
		}
	}
	for _, field := range []string{"requestsPerDay", "lastFetchTitles", "nextFetchTitles", "lastErrorKind", "lastErrorAt"} {
		if strings.Contains(string(res.Body), `"`+field+`"`) {
			t.Errorf("reply while off has %s: %s", field, res.Body)
		}
	}

	e.settings(fmt.Sprintf(`{"listsMdblistKey":%q,"ratingsEnabled":true}`, mdblisttest.Key))
	e.fetch()
	var o RatingsOverview
	e.admin(http.MethodGet, "/api/rating-sources", "", &o)
	// MDBList has entries for three of the eight titles, two with scores;
	// every title is due again together, the newest soonest.
	if o.TitlesMissing != 5 || o.LastFetchTitles != 2 || o.RequestsPerDay != 1000 || o.Fetching || o.LastErrorKind != "" ||
		o.NextFetchAt == nil || o.NextFetchTitles < 1 {
		t.Errorf("after a fetch: missing %d, last fetch %d, a day %d, fetching %v, kind %q, next %v for %d",
			o.TitlesMissing, o.LastFetchTitles, o.RequestsPerDay, o.Fetching, o.LastErrorKind, o.NextFetchAt, o.NextFetchTitles)
	}
}

// eventTypes are the types of the events published while do runs, in order.
func (e *ratingsEnv) eventTypes(do func()) []string {
	e.t.Helper()
	ch, cancel := e.bus.Subscribe()
	defer cancel()
	do()
	var out []string
	for {
		select {
		case ev := <-ch:
			out = append(out, ev.Type)
		default:
			return out
		}
	}
}

// TestRatingsEvents tells clients of new scores with ratings.changed, which
// the jobs that read library.changed don't, and of every card's lead
// changing (scores on or off, their order) with library.changed.
func TestRatingsEvents(t *testing.T) {
	e := newRatingsEnv(t)
	got := e.eventTypes(func() { e.settings(fmt.Sprintf(`{"listsMdblistKey":%q,"ratingsEnabled":true}`, mdblisttest.Key)) })
	if !slices.Contains(got, "library.changed") || slices.Contains(got, RatingsChangedEvent) {
		t.Errorf("turning scores on published %v", got)
	}
	if got := e.eventTypes(e.fetch); !slices.Equal(got, []string{RatingsChangedEvent}) {
		t.Errorf("a fetch published %v; want ratings.changed alone", got)
	}
	if got := e.eventTypes(e.fetch); len(got) != 0 {
		t.Errorf("a fetch with nothing due published %v", got)
	}
	got = e.eventTypes(func() { e.settings(`{"ratingsSources":["imdb","tomatoes"]}`) })
	if !slices.Contains(got, "library.changed") || slices.Contains(got, RatingsChangedEvent) {
		t.Errorf("a new order published %v", got)
	}
}

// TestRefreshWhilePaused answers Fetch again with the pause's sentence while
// fetching waits out MDBList's daily limit, and queues nothing.
func TestRefreshWhilePaused(t *testing.T) {
	e := newRatingsEnv(t)
	e.settings(fmt.Sprintf(`{"listsMdblistKey":%q,"ratingsEnabled":true}`, mdblisttest.Key))
	e.mdb.Fail(http.StatusTooManyRequests)
	e.fetch()
	var o RatingsOverview
	e.admin(http.MethodGet, "/api/rating-sources", "", &o)
	if o.LastErrorKind != "limit" {
		t.Fatalf("after a 429: %q (%s)", o.LastError, o.LastErrorKind)
	}
	res := e.admin(http.MethodPost, fmt.Sprintf("/api/movies/%d/ratings/refresh", e.movie), "", nil)
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(res.Body), o.LastError+".") {
		t.Errorf("Fetch again while paused: %d %s; want 409 %q", res.StatusCode, res.Body, o.LastError+".")
	}
}

// TestRatingsLeadsWithLimits gives a member with limits the same leads on
// cards and in search as the admin, less the titles hidden from them:
// their screens read cards through other queries.
func TestRatingsLeadsWithLimits(t *testing.T) {
	e := newRatingsEnv(t)
	e.settings(fmt.Sprintf(`{"listsMdblistKey":%q,"ratingsEnabled":true}`, mdblisttest.Key))
	e.fetch()
	limits := `{"allFolders":true,"titles":[{"type":"show","tmdbId":9101,"allow":false}]}`
	if res := e.admin(http.MethodPut, fmt.Sprintf("/api/users/%d/limits", e.memberID), limits, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("limits: %d %s", res.StatusCode, res.Body)
	}
	admin := e.leads()
	want := slices.DeleteFunc(slices.Clone(admin), func(l string) bool { return strings.Contains(l, "Harbour 0") })
	if len(want) == len(admin) || len(want) == 0 {
		t.Fatalf("admin's leads %v; want some for Harbour 0 and some others", admin)
	}
	if got := e.leadsAs(e.asMember); !slices.Equal(got, want) {
		t.Errorf("a member with limits\n got %v\nwant %v", got, want)
	}
}
