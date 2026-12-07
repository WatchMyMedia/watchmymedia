package mdblist_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/mdblist/mdblisttest"
)

func client(url, key string, now func() time.Time) *mdblist.Client {
	return mdblist.New(key, mdblist.Options{BaseURL: url, Limiter: rate.NewLimiter(rate.Inf, 0), Now: now})
}

// A key is checked with /user, and a refused one says so; a redirect to
// another host is refused, and the key never shows in an error.
func TestVerify(t *testing.T) {
	t.Parallel()
	fake := mdblisttest.New(t)
	c := client(fake.URL, mdblisttest.Key, nil)
	if err := c.Verify(t.Context(), mdblisttest.Key); err != nil {
		t.Errorf("Verify = %v", err)
	}
	if err := c.Verify(t.Context(), "wrong-key"); !errors.Is(err, mdblist.ErrKey) {
		t.Errorf("Verify(wrong) = %v", err)
	}
	if _, err := client(fake.URL, "", nil).Scores(t.Context(), "movie", []int64{1}); !errors.Is(err, mdblist.ErrNoKey) {
		t.Errorf("no key = %v", err)
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the redirect was followed to %s", r.URL)
	}))
	defer other.Close()
	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path+"?"+r.URL.RawQuery, http.StatusFound)
	}))
	defer moved.Close()
	err := mdblist.New("secret-key", mdblist.Options{BaseURL: moved.URL}).Verify(t.Context(), "secret-key")
	if err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Errorf("redirect = %v", err)
	}
}

// Titles' scores come back by TMDB ID: RT's audience score under one name
// whichever MDBList sends, sources with no score left out, and titles
// MDBList lacks left out. A key MDBList refuses, as /user confirms, is
// remembered.
func TestScores(t *testing.T) {
	t.Parallel()
	fake := mdblisttest.New(t)
	fake.Title("movie", 11,
		mdblisttest.Rating{Source: "tomatoes", Value: new(92.0), Score: 92, Votes: 312, URL: "https://www.rottentomatoes.com/m/lantern"},
		mdblisttest.Rating{Source: "tomatoesaudience", Value: new(88.0), Score: 88, Votes: 5214},
		mdblisttest.Rating{Source: "imdb", Value: new(7.8), Score: 78, Votes: 184210},
		mdblisttest.Rating{Source: "metacritic", Score: 0},
	)
	fake.Title("movie", 12)
	c := client(fake.URL, mdblisttest.Key, nil)
	got, err := c.Scores(t.Context(), "movie", []int64{11, 12, 13})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].TMDBID != 11 || got[1].TMDBID != 12 || len(got[1].Scores) != 0 {
		t.Fatalf("titles = %+v", got)
	}
	var sources []string
	for _, s := range got[0].Scores {
		sources = append(sources, s.Source)
	}
	if strings.Join(sources, ",") != "tomatoes,popcorn,imdb" {
		t.Errorf("sources = %v", sources)
	}
	if s := got[0].Scores[0]; *s.Value != 92 || *s.Score != 92 || s.Votes != 312 || s.URL != "https://www.rottentomatoes.com/m/lantern" {
		t.Errorf("RT = %+v", s)
	}
	if b := fake.Batches("movie"); len(b) != 1 || len(b[0]) != 3 {
		t.Errorf("batches = %v", b)
	}
	if _, err := c.Scores(t.Context(), "movie", make([]int64, mdblist.MaxBatch+1)); err == nil {
		t.Error("a lookup past MaxBatch was sent")
	}
	if _, err := c.Scores(t.Context(), "season", []int64{1}); err == nil {
		t.Error("a lookup of an unknown kind was sent")
	}
	fake.SetKey("renewed-key")
	if _, err := c.Scores(t.Context(), "show", []int64{1}); !errors.Is(err, mdblist.ErrKey) || !c.Refused() {
		t.Errorf("a refused key = %v, refused %v", err, c.Refused())
	}
}

// MDBList's reply may name a title's TMDB ID as tmdbid, tmdb_id, ids.tmdb
// or id, and send numbers as strings.
func TestScoresReadEveryIDField(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"tmdbid": 1, "ratings": [{"source": "imdb", "value": "7.1", "score": 71, "votes": "1200"}]},
			{"tmdb_id": "2", "ratings": [{"source": "letterboxd", "value": 8.2, "score": 82, "votes": null}]},
			{"ids": {"tmdb": 3}, "ratings": null}, {"id": 4}, {"title": "no id"}]`))
	}))
	defer srv.Close()
	got, err := client(srv.URL, "k", nil).Scores(t.Context(), "movie", []int64{1, 2, 3, 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("titles = %+v", got)
	}
	for i, g := range got {
		if g.TMDBID != int64(i+1) {
			t.Errorf("title %d has TMDB ID %d", i, g.TMDBID)
		}
	}
	if s := got[0].Scores[0]; *s.Value != 7.1 || s.Votes != 1200 {
		t.Errorf("a number as a string = %+v", s)
	}
	if s := got[1].Scores[0]; *s.Value != 8.2 || s.Votes != 0 {
		t.Errorf("letterboxd = %+v", s)
	}
}

// The day's quota comes from each reply's headers, counts down with each
// request, and is set outright by /user. Past the reset it is unknown.
func TestQuota(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	fake := mdblisttest.New(t)
	fake.Title("movie", 1)
	c := client(fake.URL, mdblisttest.Key, clock)
	if _, ok := c.Quota(); ok {
		t.Error("a quota before any reply")
	}
	reset := now.Add(9 * time.Hour)
	fake.Quota(10, reset)
	if _, err := c.Scores(t.Context(), "movie", []int64{1}); err != nil {
		t.Fatal(err)
	}
	if q, ok := c.Quota(); !ok || q.Remaining != 9 || !q.Reset.Equal(reset) {
		t.Errorf("after one request = %+v %v", q, ok)
	}
	if got := c.PerDay(); got != 10 {
		t.Errorf("requests a day from the headers = %d", got)
	}
	q, err := c.Usage(t.Context())
	if err != nil || q.Remaining != 8 || !q.Reset.Equal(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Usage = %+v, %v", q, err)
	}
	now = now.Add(10 * time.Hour)
	if _, ok := c.Quota(); ok {
		t.Error("a quota past its reset")
	}
	c.SetKey("another-key")
	if _, ok := c.Quota(); ok || c.PerDay() != 0 {
		t.Error("another key kept the old account's quota")
	}

	// A reply without the headers leaves the allowance to /user.
	quiet := mdblisttest.New(t)
	c = client(quiet.URL, mdblisttest.Key, clock)
	if _, err := c.Usage(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := c.PerDay(); got != 1000 {
		t.Errorf("requests a day from /user = %d", got)
	}
}

// A request MDBList never answers isn't counted against the quota, so a
// network that is down doesn't spend the day's count.
func TestQuotaUnanswered(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	fake := mdblisttest.New(t)
	fake.Title("movie", 1)
	fake.Quota(10, now.Add(9*time.Hour))
	c := client(fake.URL, mdblisttest.Key, clock)
	if _, err := c.Scores(t.Context(), "movie", []int64{1}); err != nil {
		t.Fatal(err)
	}
	fake.Close()
	for range 3 {
		if _, err := c.Scores(t.Context(), "movie", []int64{1}); err == nil {
			t.Fatal("a closed server answered")
		}
	}
	if q, ok := c.Quota(); !ok || q.Remaining != 9 {
		t.Errorf("quota after requests nobody answered = %+v %v; want 9 left", q, ok)
	}
}

// MDBList turns requests away three ways: 429 for the day's limit, until
// its Retry-After; 429 for a while; and a 200 saying the limit was reached.
func TestLimits(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	fake := mdblisttest.New(t)
	c := client(fake.URL, mdblisttest.Key, clock)
	fake.Fail(http.StatusTooManyRequests)
	_, err := c.Scores(t.Context(), "movie", []int64{1})
	if e, ok := errors.AsType[*mdblist.LimitError](err); !ok || !e.Daily || e.RetryAfter != time.Hour {
		t.Errorf("daily limit = %v", err)
	}
	if q, ok := c.Quota(); !ok || q.Remaining != 0 || !q.Reset.Equal(now.Add(time.Hour)) {
		t.Errorf("quota after the daily limit = %+v %v", q, ok)
	}

	replies := []func(w http.ResponseWriter){
		func(w http.ResponseWriter) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error": "Too many requests"}`))
		},
		func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`{"response": false, "error": "API Limit Reached!"}`))
		},
	}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { replies[n](w) }))
	defer srv.Close()
	c = client(srv.URL, "k", clock)
	_, err = c.Scores(t.Context(), "movie", []int64{1})
	if e, ok := errors.AsType[*mdblist.LimitError](err); !ok || e.Daily || e.RetryAfter != 30*time.Second {
		t.Errorf("a short limit = %v", err)
	}
	n++
	_, err = c.Scores(t.Context(), "movie", []int64{1})
	if e, ok := errors.AsType[*mdblist.LimitError](err); !ok || !e.Daily || e.RetryAfter != 9*time.Hour {
		t.Errorf("a limit reached in a 200 = %v", err)
	}
}
