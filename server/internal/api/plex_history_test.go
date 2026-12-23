package api

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
)

// Imported history takes the search, days and kind that a person's own
// history does, and says how much there is.
func TestPlexHistoryFilters(t *testing.T) {
	t.Parallel()
	srv, _ := newPlexTestServer(t, func(d *Deps) {
		d.Activity = activity.New(d.Conn, d.Bus, nil, activity.Options{Location: historyZone})
	})
	member, account := securityTestUser(t, srv, "kid")
	add := func(user int64, typ, title, show string, season, episode int64, viewed time.Time) {
		t.Helper()
		if _, err := srv.conn.ExecContext(t.Context(), `INSERT INTO plex_history_events
			(machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, title, show_title, season, episode, viewed_at, imported_at)
			VALUES ('m', 1, ?, 1, ?, 'f', ?, ?, ?, ?, ?, ?, ?)`,
			user, title+show+viewed.String(), typ, title, show, season, episode, db.FormatTime(viewed), db.FormatTime(viewed)); err != nil {
			t.Fatal(err)
		}
	}
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, historyZone) }
	add(1, "movie", "Heat", "", 0, 0, at(1, 9))
	add(1, "episode", "System", "The Bear", 1, 1, at(1, 23))
	add(1, "episode", "Hands", "The Bear", 1, 2, at(2, 9))
	add(1, "episode", "Beef", "The Bear", 2, 1, at(3, 9))
	add(1, "movie", "Bear 100% Country", "", 0, 0, at(4, 9))
	add(account.ID, "movie", "Ronin", "", 0, 0, at(2, 9))
	type list struct {
		Items       []struct{ Title string }
		Next        *int64
		Total       *int64
		TotalCapped bool
	}
	read := func(c *http.Client, query string) (list, []string) {
		t.Helper()
		var l list
		if r := doJSON(t, c, http.MethodGet, srv.URL+"/api/plex-history?"+query, "", &l); r.StatusCode != http.StatusOK {
			t.Fatalf("%s -> %d %s", query, r.StatusCode, r.Body)
		}
		titles := []string{}
		for _, it := range l.Items {
			titles = append(titles, it.Title)
		}
		return l, titles
	}
	for query, want := range map[string][]string{
		"":                      {"Bear 100% Country", "Beef", "Hands", "System", "Heat"},
		"q=bear":                {"Bear 100% Country", "Beef", "Hands", "System"},
		"q=THE+hands":           {"Hands"},
		"q=100%25":              {"Bear 100% Country"},
		"q=bear+s01e02":         {"Hands"},
		"q=s1":                  {"Hands", "System"},
		"q=nothing":             {},
		"type=movie":            {"Bear 100% Country", "Heat"},
		"type=episode&q=system": {"System"},
		"from=2026-12-02":       {"Bear 100% Country", "Beef", "Hands"},
		"to=2026-12-01":         {"System", "Heat"}, // 11 in the evening here is the 2nd in UTC
		"from=2026-12-02&to=2026-12-03&type=episode": {"Beef", "Hands"},
	} {
		l, got := read(srv.client, query)
		if !slices.Equal(got, want) || l.Total == nil || *l.Total != int64(len(want)) || l.TotalCapped {
			t.Errorf("%q = %q (total %s), want %q", query, got, asJSON(t, l.Total), want)
		}
	}
	// A page at a time, the first with how many there are in all.
	first, got := read(srv.client, "q=bear&limit=3")
	if !slices.Equal(got, []string{"Bear 100% Country", "Beef", "Hands"}) || *first.Total != 4 || first.Next == nil {
		t.Fatalf("the first page: %q of %s", got, asJSON(t, first))
	}
	if second, got := read(srv.client, fmt.Sprintf("q=bear&limit=3&before=%d", *first.Next)); !slices.Equal(got, []string{"System"}) || second.Total != nil || second.Next != nil {
		t.Errorf("the second page: %q of %s", got, asJSON(t, second))
	}
	if _, got := read(member, ""); !slices.Equal(got, []string{"Ronin"}) {
		t.Errorf("a member's own: %q", got)
	}
	if r := doJSON(t, member, http.MethodGet, srv.URL+"/api/plex-history?userId=1&q=heat", "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("a member searches another's -> %d", r.StatusCode)
	}
	// Case doesn't matter in any alphabet.
	for title := range foldedSearches {
		add(account.ID, "movie", title, "", 0, 0, at(5, 9))
	}
	for title, typed := range foldedSearches {
		for _, q := range typed {
			if l, got := read(member, "q="+url.QueryEscape(q)); !slices.Equal(got, []string{title}) || *l.Total != 1 {
				t.Errorf("%q finds %q, want %q", q, got, title)
			}
		}
	}
}
