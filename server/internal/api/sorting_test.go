package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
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

// TestSortTitles sets, keeps and clears a movie's sort title: the grid's
// order, sortTitle and letters, the movie's reply, the event, a refresh from
// TMDB, and what is refused.
func TestSortTitles(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ctx := t.Context()
	addSortMovies(t, srv.q, "The Night Desk", "Northbound", "Tidewater")

	grid := func() (sorts []string, ids map[string]int64, letters []LetterOffset) {
		t.Helper()
		var list ItemList
		doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries/1/items?sort=title", "", &list)
		ids = map[string]int64{}
		for _, it := range list.Items {
			sorts = append(sorts, it.SortTitle)
			ids[it.Title] = it.ID
		}
		return sorts, ids, list.Letters
	}
	sorts, ids, _ := grid()
	if want := []string{"Heat (1995).mkv", "Night Desk", "Northbound", "Tidewater"}; !slices.Equal(sorts, want) {
		t.Fatalf("sort titles = %q, want %q", sorts, want)
	}
	desk := ids["The Night Desk"]
	path := fmt.Sprintf("%s/api/movies/%d/sort-title", srv.URL, desk)

	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	var out SortTitleResult
	if res := doJSON(t, srv.client, http.MethodPut, path, `{"sortTitle":"  The Night Desk  "}`, &out); res.StatusCode != http.StatusOK || out.SortTitle != "The Night Desk" {
		t.Fatalf("set -> %d %+v", res.StatusCode, out)
	}
	if e := nextEvent(t, ch, "library.changed"); e.Data != (scanner.LibraryChanged{LibraryID: 1}) {
		t.Errorf("event = %+v, want library.changed for library 1", e)
	}
	sorts, _, letters := grid()
	if want := []string{"Heat (1995).mkv", "Northbound", "The Night Desk", "Tidewater"}; !slices.Equal(sorts, want) {
		t.Errorf("with a sort title = %q, want %q", sorts, want)
	}
	if fmt.Sprint(letters) != fmt.Sprint([]LetterOffset{{"H", 0}, {"N", 1}, {"T", 2}}) {
		t.Errorf("letters = %v", letters)
	}
	var movie map[string]any
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/movies/%d", srv.URL, desk), "", &movie)
	if movie["sortTitle"] != "The Night Desk" {
		t.Errorf("the movie's reply has sortTitle %v", movie["sortTitle"])
	}
	var other map[string]any
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/movies/%d", srv.URL, ids["Northbound"]), "", &other)
	if _, ok := other["sortTitle"]; ok {
		t.Errorf("a movie without one has sortTitle %v", other["sortTitle"])
	}

	// A refresh from TMDB, which rewrites the title, keeps it.
	if _, err := srv.q.UpsertMovie(ctx, db.UpsertMovieParams{LibraryID: 1, TmdbID: 5000, Title: "The Night Desk: Final Edition", Overview: "o", Genres: "[]", Credits: "[]"}); err != nil {
		t.Fatal(err)
	}
	if m, err := srv.q.GetMovie(ctx, desk); err != nil || m.SortTitle != "The Night Desk" || m.Title != "The Night Desk: Final Edition" {
		t.Errorf("after a refresh: %q sorts as %q (%v)", m.Title, m.SortTitle, err)
	}

	// What is refused, and an unknown movie or show.
	for _, c := range []struct {
		path, body string
		code       int
	}{
		{path, fmt.Sprintf(`{"sortTitle":%q}`, strings.Repeat("x", 201)), http.StatusUnprocessableEntity},
		{path, `{"sortTitle":"The Night\nDesk"}`, http.StatusUnprocessableEntity},
		{srv.URL + "/api/movies/999999/sort-title", `{"sortTitle":"x"}`, http.StatusNotFound},
		{srv.URL + "/api/shows/999999/sort-title", `{"sortTitle":"x"}`, http.StatusNotFound},
	} {
		if res := doJSON(t, srv.client, http.MethodPut, c.path, c.body, nil); res.StatusCode != c.code {
			t.Errorf("%s %s -> %d, want %d", c.path, c.body, res.StatusCode, c.code)
		}
	}
	if res := doJSON(t, srv.client, http.MethodPut, path, fmt.Sprintf(`{"sortTitle":%q}`, strings.Repeat("é", 200)), nil); res.StatusCode != http.StatusOK {
		t.Errorf("200 characters -> %d", res.StatusCode)
	}

	// Clearing it sorts the title by the rule again.
	var cleared map[string]any
	if res := doJSON(t, srv.client, http.MethodPut, path, `{"sortTitle":"  "}`, &cleared); res.StatusCode != http.StatusOK || len(cleared) != 0 {
		t.Errorf("clear -> %d %v", res.StatusCode, cleared)
	}
	if sorts, _, _ := grid(); sorts[1] != "Night Desk: Final Edition" {
		t.Errorf("cleared, it sorts as %q", sorts[1])
	}

	// A show's works the same way.
	show, err := srv.q.UpsertShow(ctx, db.UpsertShowParams{LibraryID: 1, TmdbID: 7000, Title: "A Quiet Harbor", Overview: "o", Genres: "[]", Credits: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	if res := doJSON(t, srv.client, http.MethodPut, fmt.Sprintf("%s/api/shows/%d/sort-title", srv.URL, show.ID), `{"sortTitle":"Harbor, A Quiet"}`, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("set a show's -> %d", res.StatusCode)
	}
	if s, err := srv.q.GetShow(ctx, show.ID); err != nil || s.SortTitle != "Harbor, A Quiet" {
		t.Errorf("the show sorts as %q (%v)", s.SortTitle, err)
	}
}
