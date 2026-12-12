package api

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// The library grid's filters by length, cast, several genres, years and
// finished titles, each alone and together.
func TestLibraryFiltersMore(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	seedAskMovies(t, srv)
	show := seedViewingShow(t, srv, 8810, "Tin Lighthouse", "TV-14")
	member, m := securityTestUser(t, srv, "member")
	seedExec(t, srv, `INSERT INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES (?, 'movie', (SELECT id FROM movies WHERE tmdb_id = 7703), 1, '2026-11-01T10:00:00.000Z')`, m.ID)
	titles := func(lib int64, query string) []string {
		t.Helper()
		var got ItemList
		if r := doJSON(t, member, http.MethodGet, fmt.Sprintf("%s/api/libraries/%d/items?sort=title&%s", srv.URL, lib, query), "", &got); r.StatusCode != http.StatusOK {
			t.Fatalf("?%s: %d %s", query, r.StatusCode, r.Body)
		}
		var out []string
		for _, it := range got.Items {
			out = append(out, it.Title)
		}
		return out
	}
	for query, want := range map[string][]string{
		"runtimeMax=100":                  {"Copper Fox", "Night Ferry"},
		"runtimeMin=100":                  {"Velvet Tide"},
		"runtimeMin=90&runtimeMax=100":    {"Copper Fox"},
		"people=501":                      {"Copper Fox", "Night Ferry"},
		"people=501,502":                  nil,
		"genres=Comedy,drama":             {"Velvet Tide"},
		"genres=Comedy":                   {"Copper Fox", "Velvet Tide"},
		"yearFrom=2000":                   {"Copper Fox", "Night Ferry"},
		"yearTo=2000":                     {"Velvet Tide"},
		"yearFrom=2000&yearTo=2010":       {"Copper Fox"},
		"filter=watched":                  {"Night Ferry"},
		"filters=watched":                 {"Night Ferry"},
		"filter=unwatched&runtimeMax=100": {"Copper Fox"},
		"genres=Drama&people=501":         {"Night Ferry"},
		"contentRating=PG&runtimeMax=100": {"Copper Fox"},
		"genre=Comedy&yearFrom=2000":      {"Copper Fox"},
	} {
		if got := titles(1, query); !slices.Equal(got, want) {
			t.Errorf("?%s -> %v, want %v", query, got, want)
		}
	}
	// Without them, the unmatched file is there as before.
	if got := titles(1, ""); len(got) != 4 {
		t.Errorf("no filters -> %v", got)
	}
	// A show's length is its usual episode's.
	if got := titles(show.lib, "runtimeMax=50"); !slices.Equal(got, []string{"Tin Lighthouse"}) {
		t.Errorf("a show of 45-minute episodes under 50 -> %v", got)
	}
	if got := titles(show.lib, "runtimeMax=30"); len(got) != 0 {
		t.Errorf("a show of 45-minute episodes under 30 -> %v", got)
	}
}
