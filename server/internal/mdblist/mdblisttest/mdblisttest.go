// Package mdblisttest is a fake MDBList API for tests: lists and titles'
// scores a test adds, answered as MDBList answers them, with the key
// checked, a day's quota counted down and every request counted. Point
// mdblist.New at its URL with Key. Titles and IDs in tests are fictional.
package mdblisttest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Key is the API key the fake accepts unless SetKey changes it.
const Key = "mdb-test-key"

// Item is a title on a fake list. TMDB 0 leaves the ids.tmdb out, so the
// title must be found by IMDb or TheTVDB ID.
type Item struct {
	Title     string
	Year      int
	MediaType string // movie or show
	TMDB      int
	IMDb      string
	TVDB      int
}

// List is a fake list.
type List struct {
	ID    int
	User  string
	Slug  string
	Name  string
	Items []Item
	// Refuse, when set, is the status the list is answered with while
	// the key is accepted, as for a list MDBList won't share.
	Refuse int
}

// Rating is one source's score in a title's reply. A nil Value is sent
// as null, as MDBList sends a source it has no score from.
type Rating struct {
	Source string
	Value  *float64
	Score  int
	Votes  int
	URL    string
}

// Server is a fake MDBList.
type Server struct {
	*httptest.Server
	mu       sync.Mutex
	key      string
	lists    []List
	titles   map[string]map[int][]Rating // movie or show, then TMDB ID
	garbled  map[string]map[int]bool     // titles whose entry can't be read
	status   int                         // answer every request with this status when set
	lookups  int                         // answer score lookups with this status when set
	limit    int                         // the day's requests; 0 sends no quota
	used     int
	reset    time.Time
	requests map[string]int
	batches  map[string][][]int64
	total    int
}

// New starts a fake with no lists, no titles and no quota.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{key: Key, titles: map[string]map[int][]Rating{"movie": {}, "show": {}},
		garbled: map[string]map[int]bool{"movie": {}, "show": {}}, requests: map[string]int{}, batches: map[string][][]int64{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// SetKey makes the fake accept another key.
func (s *Server) SetKey(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = key
}

// Add adds or replaces a list.
func (s *Server) Add(l List) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.lists {
		if s.lists[i].ID == l.ID {
			s.lists[i] = l
			return
		}
	}
	s.lists = append(s.lists, l)
}

// Title sets a title's scores; kind is movie or show. A title with none
// is still answered, with an empty ratings list.
func (s *Server) Title(kind string, tmdbID int, ratings ...Rating) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.titles[kind][tmdbID] = ratings
}

// Garble makes the fake answer a lookup with the title in it with an entry
// that can't be read, so the whole reply can't be.
func (s *Server) Garble(kind string, tmdbID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.garbled[kind][tmdbID] = true
}

// FailLookups answers score lookups, and nothing else, with status until
// FailLookups(0).
func (s *Server) FailLookups(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lookups = status
}

// Forget makes the fake not have a title, as for one MDBList lacks.
func (s *Server) Forget(kind string, tmdbID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.titles[kind], tmdbID)
}

// Quota gives the account limit requests a day, counted from none used,
// until reset, when the count starts again. Each reply then carries
// X-RateLimit-Remaining and X-RateLimit-Reset, and a request past the
// limit gets 429 "Daily API limit exceeded!".
func (s *Server) Quota(limit int, reset time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limit, s.used, s.reset = limit, 0, reset
}

// Fail answers every request with status until Fail(0). 429 is the
// day's limit, with a Retry-After of an hour; 503 is a busy MDBList.
func (s *Server) Fail(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// Count is how many requests the fake got for path.
func (s *Server) Count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[path]
}

// Total is how many requests the fake got.
func (s *Server) Total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total
}

// Batches are the TMDB IDs each score lookup of kind sent, in order.
func (s *Server) Batches(kind string) [][]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.batches[kind])
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests[r.URL.Path]++
	s.total++
	key, status, all := s.key, s.status, append([]List(nil), s.lists...)
	over := false
	if s.limit > 0 {
		s.used++
		over = s.used > s.limit
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(s.limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(max(0, s.limit-s.used)))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(s.reset.Unix(), 10))
	}
	limit, used := s.limit, s.used
	s.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "3600")
		reply(status, map[string]string{"error": "Daily API limit exceeded!"})
		return
	}
	if status != 0 {
		reply(status, map[string]string{"error": http.StatusText(status)})
		return
	}
	if over {
		reply(http.StatusTooManyRequests, map[string]string{"error": "Daily API limit exceeded!"})
		return
	}
	path := strings.Trim(r.URL.Path, "/")
	if r.URL.Query().Get("apikey") != key {
		// MDBList answers an unknown key with 403 on /user and 401 on lists.
		code := http.StatusUnauthorized
		if path == "user" {
			code = http.StatusForbidden
		}
		reply(code, map[string]string{"error": "Invalid API key"})
		return
	}
	if path == "user" {
		if limit == 0 {
			limit = 1000
		}
		reply(http.StatusOK, map[string]any{"user_id": 3, "username": "tester", "api_requests": limit, "api_requests_count": used})
		return
	}
	if kind, ok := strings.CutPrefix(path, "tmdb/"); ok && r.Method == http.MethodPost {
		s.scores(w, r, kind, reply)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 || parts[0] != "lists" {
		reply(http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}
	parts = parts[1:]
	items := false
	if parts[len(parts)-1] == "items" {
		items, parts = true, parts[:len(parts)-1]
	}
	var found *List
	for i, l := range all {
		if (len(parts) == 1 && strconv.Itoa(l.ID) == parts[0]) || (len(parts) == 2 && l.User == parts[0] && l.Slug == parts[1]) {
			found = &all[i]
		}
	}
	if found == nil {
		reply(http.StatusNotFound, map[string]string{"error": "List not found"})
		return
	}
	if found.Refuse != 0 {
		reply(found.Refuse, map[string]string{"error": http.StatusText(found.Refuse)})
		return
	}
	if !items {
		reply(http.StatusOK, []any{map[string]any{"id": found.ID, "user_name": found.User, "slug": found.Slug, "name": found.Name, "mediatype": "movie", "items": len(found.Items)}})
		return
	}
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		n = 1000
	}
	movies, shows := []any{}, []any{}
	for i, it := range found.Items {
		if i == n {
			break
		}
		v := map[string]any{"id": it.TMDB, "rank": i + 1, "title": it.Title, "release_year": it.Year, "mediatype": it.MediaType,
			"imdb_id": it.IMDb, "tvdb_id": nil, "adult": 0}
		ids := map[string]any{"mdblist": fmt.Sprintf("m%d", i), "imdb": it.IMDb, "tvdb": nil}
		if it.TVDB > 0 {
			v["tvdb_id"], ids["tvdb"] = it.TVDB, it.TVDB
		}
		if it.TMDB > 0 {
			ids["tmdb"] = it.TMDB
			v["poster"] = fmt.Sprintf("https://image.tmdb.org/t/p/w342/p%d.jpg", it.TMDB)
		}
		v["ids"] = ids
		if it.MediaType == "show" {
			shows = append(shows, v)
		} else {
			movies = append(movies, v)
		}
	}
	reply(http.StatusOK, map[string]any{"movies": movies, "shows": shows})
}

// scores answers POST /tmdb/{movie,show}/ with {"ids": [...]}: a list of
// the titles it has, each with its ids and ratings, shaped as MDBList
// answered one on 2026-12-08.
func (s *Server) scores(w http.ResponseWriter, r *http.Request, kind string, reply func(int, any)) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if (kind != "movie" && kind != "show") || json.NewDecoder(r.Body).Decode(&in) != nil {
		reply(http.StatusBadRequest, map[string]string{"error": "Bad request"})
		return
	}
	s.mu.Lock()
	s.batches[kind] = append(s.batches[kind], in.IDs)
	if status := s.lookups; status != 0 {
		s.mu.Unlock()
		reply(status, map[string]string{"error": http.StatusText(status)})
		return
	}
	out := []any{}
	for _, id := range in.IDs {
		if s.garbled[kind][int(id)] {
			out = append(out, map[string]any{"ids": map[string]any{"tmdb": id}, "ratings": "unreadable"})
			continue
		}
		ratings, ok := s.titles[kind][int(id)]
		if !ok {
			continue
		}
		rs := []any{}
		for _, rt := range ratings {
			var v any
			if rt.Value != nil {
				v = *rt.Value
			}
			// MDBList sends IMDb's url as a number (seen 2026-12-08).
			var link any = rt.URL
			if rt.Source == "imdb" && rt.URL == "" {
				link = 246
			}
			rs = append(rs, map[string]any{"source": rt.Source, "value": v, "score": rt.Score, "votes": rt.Votes, "url": link})
		}
		// id is MDBList's own for the title, not TMDB's.
		out = append(out, map[string]any{"id": 900000 + id, "title": fmt.Sprintf("Title %d", id), "type": kind,
			"ids": map[string]any{"tmdb": id, "imdb": fmt.Sprintf("tt%07d", id)}, "ratings": rs, "score": 70, "score_average": 70})
	}
	s.mu.Unlock()
	reply(http.StatusOK, out)
}
