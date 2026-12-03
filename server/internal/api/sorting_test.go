package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/settings"
)

// addSortMovies adds matched movies with these titles to library 1.
func addSortMovies(t *testing.T, q *db.Queries, titles ...string) {
	t.Helper()
	ctx := t.Context()
	now := db.FormatTime(time.Now())
	for i, title := range titles {
		m, err := q.UpsertMovie(ctx, db.UpsertMovieParams{LibraryID: 1, TmdbID: int64(5000 + i), Title: title, Overview: "o", Genres: "[]", Credits: "[]"})
		if err != nil {
			t.Fatal(err)
		}
		f, err := q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: 1, Path: fmt.Sprintf("/m/sort-%d.mkv", i), Size: 1, Mtime: now, AddedAt: now,
			Parsed: `{"kind":"movie"}`, LastSeenAt: now, SeenInScan: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.SetMediaFileMatch(ctx, db.SetMediaFileMatchParams{MatchStatus: "matched", MovieID: &m.ID, ID: f.ID}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSortArticles turns Leave out The, A and An off and on: the order and
// sortTitle of a library's items, its A–Z letters, the stored setting and
// the event that has clients read again.
func TestSortArticles(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	addSortMovies(t, srv.q, "The Night Desk", "Northbound", "Tidewater", "A Quiet Harbor", "Marigold")

	page := func() (titles, sorts []string, letters []LetterOffset, etag string) {
		t.Helper()
		var list ItemList
		res := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries/1/items?sort=title", "", &list)
		for _, it := range list.Items {
			if it.Kind == "movie" {
				titles = append(titles, it.Title)
				sorts = append(sorts, it.SortTitle)
			}
		}
		return titles, sorts, list.Letters, res.Header.Get("ETag")
	}
	setting := func() bool {
		t.Helper()
		var s Settings
		doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings", "", &s)
		return s.SortSkipArticles
	}

	if !setting() {
		t.Fatal("Leave out The, A and An is off by default")
	}
	titles, sorts, letters, onTag := page()
	if want := []string{"Marigold", "The Night Desk", "Northbound", "A Quiet Harbor", "Tidewater"}; !slices.Equal(titles, want) {
		t.Errorf("order with articles left out = %q, want %q", titles, want)
	}
	if want := []string{"Marigold", "Night Desk", "Northbound", "Quiet Harbor", "Tidewater"}; !slices.Equal(sorts, want) {
		t.Errorf("sort titles = %q, want %q", sorts, want)
	}
	if fmt.Sprint(letters) != fmt.Sprint([]LetterOffset{{"H", 0}, {"M", 1}, {"N", 2}, {"Q", 4}, {"T", 5}}) {
		// The fixture's unmatched "Heat (1995).mkv" is first, under H.
		t.Errorf("letters = %v", letters)
	}

	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	var s Settings
	if res := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", `{"sortSkipArticles":false}`, &s); res.StatusCode != http.StatusOK || s.SortSkipArticles {
		t.Fatalf("turning off -> %d, %v", res.StatusCode, s.SortSkipArticles)
	}
	if e := nextEvent(t, ch, "library.changed"); e.Data != (scanner.LibraryChanged{}) || e.To != nil {
		t.Errorf("event = %+v, want library.changed for every library and everyone", e)
	}
	if v, err := srv.q.GetSetting(t.Context(), settings.KeySortSkipArticles); err != nil || v != "0" {
		t.Errorf("stored setting = %q, %v", v, err)
	}
	titles, sorts, letters, offTag := page()
	if want := []string{"A Quiet Harbor", "Marigold", "Northbound", "The Night Desk", "Tidewater"}; !slices.Equal(titles, want) || !slices.Equal(sorts, want) {
		t.Errorf("order with articles kept = %q, sort titles %q, want %q", titles, sorts, want)
	}
	if fmt.Sprint(letters) != fmt.Sprint([]LetterOffset{{"A", 0}, {"H", 1}, {"M", 2}, {"N", 3}, {"T", 4}}) {
		t.Errorf("letters with articles kept = %v", letters)
	}
	if onTag == "" || onTag == offTag {
		t.Errorf("the page's ETag didn't change: %q, %q", onTag, offTag)
	}

	// Saving another setting, or the same value again, changes nothing and
	// sends nothing.
	doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", `{"backupKeep":3}`, &s)
	doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", `{"sortSkipArticles":false}`, &s)
	if s.SortSkipArticles {
		t.Error("saving another setting turned it on")
	}
	select {
	case e := <-ch:
		if e.Type == "library.changed" {
			t.Errorf("saving it unchanged sent %+v", e)
		}
	case <-time.After(50 * time.Millisecond):
	}

	doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", `{"sortSkipArticles":true}`, &s)
	if _, sorts, _, _ := page(); !s.SortSkipArticles || sorts[1] != "Night Desk" {
		t.Errorf("on again: %v, %q", s.SortSkipArticles, sorts)
	}
}

// A server whose setting is off starts with it off.
func TestSortArticlesReadAtStart(t *testing.T) {
	t.Parallel()
	srv := newTestServerWith(t, func(d *Deps) {
		if err := d.Settings.Set(context.Background(), settings.KeySortSkipArticles, "0"); err != nil {
			t.Fatal(err)
		}
	})
	addSortMovies(t, srv.q, "The Night Desk", "Northbound")
	var list ItemList
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries/1/items?sort=title", "", &list)
	var sorts []string
	for _, it := range list.Items {
		sorts = append(sorts, it.SortTitle)
	}
	if want := []string{"Heat (1995).mkv", "Northbound", "The Night Desk"}; !slices.Equal(sorts, want) {
		t.Errorf("sort titles = %q, want %q", sorts, want)
	}
}

// nextEvent waits for the next event of a type on ch.
func nextEvent(t *testing.T, ch <-chan events.Event, kind string) events.Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e := <-ch:
			if e.Type == kind {
				return e
			}
		case <-timeout:
			t.Fatalf("no %s event", kind)
			return events.Event{}
		}
	}
}
