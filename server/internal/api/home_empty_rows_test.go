package api

import (
	"bytes"
	"net/http"
	"slices"
	"testing"

	"watchmymedia/server/internal/db"
)

// An app that shows several servers' Homes as one fills a row from its
// other servers, but this server left out every built-in row it had
// nothing for, so with nothing in progress here the app got no Continue
// watching row to put another server's in. With emptyRows it gets each row
// the person shows, empty; without it the reply is as it was, so older
// apps draw no blank rows. Rows the person hid stay out either way.
func TestHomeEmptyRows(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	// A TV library with nothing in it yet, so Home offers its rows.
	if _, err := srv.q.UpsertLibrary(t.Context(), db.UpsertLibraryParams{Type: "tv", Name: "TV", Path: "/tv"}); err != nil {
		t.Fatal(err)
	}
	get := func(query string) HomeData {
		var home HomeData
		if res := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/home"+query, "", &home); res.StatusCode != http.StatusOK {
			t.Fatalf("%s -> %d", query, res.StatusCode)
		}
		return home
	}

	// Nothing in progress and nothing aired here: those rows are left out.
	if ids := rowIDs(get("?arranged=true").Rows); slices.Contains(ids, rowContinue) || slices.Contains(ids, rowRecentlyAired) {
		t.Fatalf("empty rows without emptyRows: %v", ids)
	}
	home := get("?arranged=true&emptyRows=true")
	want := []string{rowContinue, rowFollowed, rowRecentlyAddedShows, rowRecentlyAired, rowRecentlyAddedMovies, rowRecentlyReleased}
	if got := rowIDs(home.Rows); !slices.Equal(got, want) {
		t.Fatalf("rows with emptyRows = %v, want %v", got, want)
	}
	byID := map[string]ScreenRow{}
	for _, r := range home.Rows {
		byID[r.ID] = r
	}
	if r := byID[rowContinue]; r.Style != RowStyleContinue || r.Title == "" || len(r.Continue) != 0 {
		t.Errorf("continue = %+v", r)
	}
	if r := byID[rowRecentlyAired]; r.Style != RowStyleEpisode || r.Title == "" || len(r.Episodes) != 0 {
		t.Errorf("recently aired = %+v", r)
	}
	if r := byID[rowRecentlyAddedMovies]; r.SeeAll == nil || r.SeeAll.Sort != "added" {
		t.Errorf("recently added movies' see all = %+v", r.SeeAll)
	}

	// A row the person hid stays out, empty or not.
	if res := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/me/rows/home", `{"rows":[{"id":"recentlyAired","hidden":true}]}`, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("hide recently aired -> %d", res.StatusCode)
	}
	if ids := rowIDs(get("?arranged=true&emptyRows=true").Rows); slices.Contains(ids, rowRecentlyAired) || !slices.Contains(ids, rowContinue) {
		t.Errorf("rows with recently aired hidden: %v", ids)
	}

	// The fixed arrays, for apps that don't arrange rows, don't change.
	plain := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/home", "", nil)
	asked := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/home?emptyRows=true", "", nil)
	if !bytes.Equal(plain.Body, asked.Body) {
		t.Errorf("the unarranged reply changed:\n%s\n%s", plain.Body, asked.Body)
	}
}
