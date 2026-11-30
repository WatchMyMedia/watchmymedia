package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// limitsTitlesCollection is the TMDB collection seedLimitsTitles makes.
const limitsTitlesCollection = 501

// seedLimitsTitles gives limitsWorld what the browse, search and title
// routes show beyond its titles, without adding a title, a folder or a
// rating the other limits tests count: a collection of the visible film and
// the R film, a version of the visible film outside the member's folders,
// a person in titles on both sides and one only in hidden titles, and More
// like this pointing from the visible titles at hidden ones. It runs before
// the member's limits are saved, which decides what they see.
func seedLimitsTitles(t *testing.T, srv *testEnv, w limitsWorld) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := srv.conn.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatal(q, err)
		}
	}
	// The R film has no release date, so it comes first in the collection
	// and gives it its picture, unless the member's view leaves it out.
	exec(`UPDATE movies SET collection_id = ?, collection_name = 'Kite Collection',
		release_date = CASE id WHEN ? THEN '2001-06-01' END WHERE id IN (?, ?)`,
		limitsTitlesCollection, w.visibleMovie, w.visibleMovie, w.ratedMovie)
	exec(`INSERT INTO tmdb_collections (id, name, parts, fetched_at) VALUES (?, 'Kite Collection', ?, '2026-11-01T00:00:00.000Z')`,
		limitsTitlesCollection, `[{"id":9601,"title":"Lantern Kite","release_date":"2001-06-01"},{"id":9690,"title":"Glass Kite","release_date":"2004-01-01"}]`)
	exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
		VALUES (1, '/m/Lantern Kite (2001) zebrahidden cut.mkv', 2000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', 1080, 1920, 'h264', 'matroska', 5000,
		'2026-11-02T10:00:00.000Z', 'matched', ?)`, w.visibleMovie)
	exec(`INSERT INTO movie_cast (movie_id, billing, person_id, name, character) VALUES
		(?, 0, 1, 'Ada Reel', 'Kite Flyer'), (?, 0, 1, 'Ada Reel', 'Zebrahidden Guard'), (?, 1, 2, 'Bo Hale', 'Zebrahidden Thief')`,
		w.visibleMovie, w.ratedMovie, w.ratedMovie)
	exec(`INSERT INTO show_cast (show_id, billing, person_id, name, character) VALUES (?, 0, 1, 'Ada Reel', 'Zebrahidden Captain')`, w.hiddenShow)
	exec(`UPDATE movies SET related_checked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, w.visibleMovie)
	exec(`UPDATE shows SET related_checked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, w.visibleShow)
	exec(`INSERT INTO movie_tags (movie_id, kind, value, rank) VALUES (?, 'rec', '9603', 0)`, w.visibleMovie)
	exec(`INSERT INTO show_tags (show_id, kind, value, rank) VALUES (?, 'rec', ?, 0)`, w.visibleShow, strconv.FormatInt(w.hiddenShowTMDB, 10))
}

// titleReads are the reads of the visible titles' pages and of what
// seedLimitsTitles adds, which the walk of the spec, filling in hidden ids,
// doesn't make.
func (w limitsWorld) titleReads() []string {
	return []string{
		fmt.Sprintf("/api/movies/%d", w.visibleMovie),
		fmt.Sprintf("/api/movies/%d/related", w.visibleMovie),
		fmt.Sprintf("/api/shows/%d", w.visibleShow),
		fmt.Sprintf("/api/shows/%d/related", w.visibleShow),
		fmt.Sprintf("/api/shows/%d/seasons/1", w.visibleShow),
		fmt.Sprintf("/api/libraries/%d/collections", w.movieLib),
		fmt.Sprintf("/api/libraries/%d/collections/%d", w.movieLib, limitsTitlesCollection),
		fmt.Sprintf("/api/libraries/%d/files", w.movieLib),
		fmt.Sprintf("/api/libraries/%d/files?q=zebrahidden", w.movieLib),
		"/api/people/1",
		"/api/people/2",
		"/api/search?q=kite",
		"/api/search?q=harbour",
	}
}

// relimit saves the member's limits again, so titles added since are
// decided on. extra adds fields to the world's limits.
func relimit(t *testing.T, srv *testEnv, w limitsWorld, extra string) {
	t.Helper()
	base := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	var st UserLimitsState
	doJSON(t, srv.client, http.MethodGet, base, "", &st)
	body := fmt.Sprintf(`{"allFolders":false,"folderIds":[%d,%d],"ratingBand":"olderKids","titles":[],"version":%d%s}`,
		w.kidsFolder, w.tvFolder, st.Limits.Version, extra)
	if r := doJSON(t, srv.client, http.MethodPut, base, body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the member's limits again: %d %s", r.StatusCode, r.Body)
	}
}

// addTitlesMovie adds a movie in the movie library with one file.
func addTitlesMovie(t *testing.T, srv *testEnv, tmdb int64, title, rating, path string) int64 {
	t.Helper()
	ctx := t.Context()
	poster := "/vis.jpg"
	if strings.Contains(strings.ToLower(title), leakMarker) {
		poster = "/" + leakMarker + ".jpg"
	}
	res, err := srv.conn.ExecContext(ctx, `INSERT INTO movies (library_id, tmdb_id, title, year, genres, rating, poster_path, backdrop_path, content_rating, overview, credits)
		VALUES (1, ?, ?, 2003, '["Drama"]', 6.5, ?, ?, ?, '', '{}')`, tmdb, title, poster, poster, rating)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := srv.conn.ExecContext(ctx, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
		VALUES (1, ?, 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', 1080, 1920, 'h264', 'matroska', 5000, '2026-11-01T10:00:00.000Z', 'matched', ?)`, path, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Pages and counts cut to size stay full with titles hidden, and only the
// member's titles are counted, faceted or found.
func TestLimitsTitlesPagesStayFull(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	// Five hidden films that sort, and match a search for "a", before
	// every visible one, and four more visible films; two of them and one
	// hidden film in a collection.
	for i := range 5 {
		addTitlesMovie(t, srv, int64(9800+i), fmt.Sprintf("Aa Zebrahidden %d", i), "R", fmt.Sprintf("/k/Aa Zebrahidden %d.mkv", i))
	}
	var kites []int64
	for i := range 4 {
		kites = append(kites, addTitlesMovie(t, srv, int64(9810+i), fmt.Sprintf("Ab Kite %d", i), "G", fmt.Sprintf("/k/Ab Kite %d.mkv", i)))
	}
	hiddenInSaga := addTitlesMovie(t, srv, 9820, "Ab Zebrahidden Saga", "R", "/k/Ab Zebrahidden Saga.mkv")
	if _, err := srv.conn.ExecContext(t.Context(), `UPDATE movies SET collection_id = 777, collection_name = 'Kite Saga' WHERE id IN (?, ?, ?)`, kites[0], kites[1], hiddenInSaga); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.conn.ExecContext(t.Context(), `INSERT INTO tmdb_collections (id, name, parts, fetched_at) VALUES (777, 'Kite Saga', '[{"id":9810,"title":"Ab Kite 0"},{"id":9811,"title":"Ab Kite 1"},{"id":9820,"title":"The saga hidden here"}]', '2026-11-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	relimit(t, srv, w, "")
	const visible = 5 // Lantern Kite and Ab Kite 0 to 3

	for _, page := range []struct{ limit, offset, want int64 }{{2, 0, 2}, {2, 4, 1}, {10, 0, visible}} {
		var got MovieList
		doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/libraries/1/movies?limit=%d&offset=%d", srv.URL, page.limit, page.offset), "", &got)
		if got.Total != visible || int64(len(got.Items)) != page.want {
			t.Errorf("movies page %d+%d: %d items of %d, want %d of %d", page.offset, page.limit, len(got.Items), got.Total, page.want, visible)
		}
		for _, m := range got.Items {
			if strings.Contains(strings.ToLower(m.Title), leakMarker) {
				t.Errorf("movies page %d+%d lists %s", page.offset, page.limit, m.Title)
			}
		}
	}

	var items ItemList
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries/1/items?limit=2&sort=title", "", &items)
	if items.Total != visible || len(items.Items) != 2 || items.Totals.Items != visible || items.Totals.Unmatched != 0 {
		t.Errorf("items: %d of %d, totals %+v", len(items.Items), items.Total, items.Totals)
	}
	if slices.Contains(items.Facets.ContentRatings, "R") || items.ContentRatingCounts["R"] != 0 {
		t.Errorf("the hidden films' rating is a facet: %v %v", items.Facets.ContentRatings, items.ContentRatingCounts)
	}

	var shows ShowList
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries/"+strconv.FormatInt(w.tvLib, 10)+"/shows?limit=1", "", &shows)
	if shows.Total != 1 || len(shows.Items) != 1 || shows.Items[0].ID != w.visibleShow {
		t.Errorf("shows: %+v", shows)
	}

	// Search's few results are the member's best few, not fewer, though
	// the hidden films match better.
	var found SearchResults
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/search?q=a&limit=3", "", &found)
	if len(found.Movies) != 3 {
		t.Errorf("search for a, 3 at most: %d movies", len(found.Movies))
	}
	for _, m := range found.Movies {
		if strings.Contains(strings.ToLower(m.Title), leakMarker) {
			t.Errorf("search found %s", m.Title)
		}
	}

	// The collection has two films for the member, and its hidden film is
	// one to request, as on a server without it.
	var cols LibraryCollections
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries/1/collections", "", &cols)
	if len(cols.Items) != 1 || cols.Items[0].ID != 777 || cols.Items[0].Count != 2 {
		t.Errorf("collections: %+v", cols.Items)
	}
	var col LibraryCollectionDetail
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries/1/collections/777", "", &col)
	if len(col.Movies) != 2 || len(col.Missing) != 1 || col.Missing[0].TMDBID != 9820 || col.Missing[0].MovieID != 0 || col.Missing[0].State == "available" {
		t.Errorf("the collection: %d films, missing %+v", len(col.Movies), col.Missing)
	}
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries/1/collections/777", "", &col)
	if len(col.Movies) != 3 || len(col.Missing) != 0 {
		t.Errorf("the admin's collection: %d films, missing %+v", len(col.Movies), col.Missing)
	}
	if r := doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/libraries/1/collections/%d", srv.URL, limitsTitlesCollection), "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("a collection of one film the member can see: %d", r.StatusCode)
	}
	var movie MovieDetail
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/movies/%d", srv.URL, kites[0]), "", &movie)
	if movie.Collection == nil || movie.Collection.Have != 2 {
		t.Errorf("Ab Kite 0's collection: %+v", movie.Collection)
	}
}

// A film with a version inside the member's limits and one outside offers
// the first only, and the library's counts are of the files they can see.
func TestLimitsTitlesVersions(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)

	var movie MovieDetail
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/movies/%d", srv.URL, w.visibleMovie), "", &movie)
	if len(movie.Files) != 1 || movie.Files[0].ID != w.visibleFile || movie.FileCount != 1 {
		t.Errorf("the member's versions: %d files, fileCount %d", len(movie.Files), movie.FileCount)
	}
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/movies/%d", srv.URL, w.visibleMovie), "", &movie)
	if len(movie.Files) != 2 {
		t.Fatalf("the admin's versions: %d files", len(movie.Files))
	}
	var hiddenCopy int64
	for _, f := range movie.Files {
		if f.ID != w.visibleFile {
			hiddenCopy = f.ID
		}
	}

	var list MovieList
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries/1/movies", "", &list)
	if len(list.Items) != 1 || list.Items[0].FileCount != 1 {
		t.Errorf("the member's movies: %+v", list.Items)
	}

	// The hidden copy answers as a file that doesn't exist.
	hidden := doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/files/%d", srv.URL, hiddenCopy), "", nil)
	missing := doJSON(t, w.member, http.MethodGet, srv.URL+"/api/files/999999", "", nil)
	if hidden.StatusCode != missing.StatusCode || string(hidden.Body) != string(missing.Body) {
		t.Errorf("the hidden copy: %d %s; a missing file: %d %s", hidden.StatusCode, hidden.Body, missing.StatusCode, missing.Body)
	}

	// The files list, a page at a time, and the library's counts.
	var files MediaFileList
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries/1/files?limit=1", "", &files)
	if files.Total != 1 || len(files.Items) != 1 || files.Items[0].ID != w.visibleFile {
		t.Errorf("the member's files: %d of %d", len(files.Items), files.Total)
	}
	var libs LibraryList
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries?folderCounts=true", "", &libs)
	for _, l := range libs.Items {
		if l.FileCount != 1 || l.UnmatchedCount != 0 || l.PendingCount != 0 {
			t.Errorf("the member's library %s: %d files, %d unmatched, %d pending", l.Name, l.FileCount, l.UnmatchedCount, l.PendingCount)
		}
		var inFolders int64
		for _, f := range l.Folders {
			inFolders += deref(f.FileCount)
		}
		if inFolders != 1 {
			t.Errorf("the member's library %s has %d files by folder", l.Name, inFolders)
		}
	}
	var lib Library
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries/1", "", &lib)
	if lib.FileCount != 5 {
		t.Errorf("the admin's movie library: %d files, want 5", lib.FileCount)
	}

	// A person in hidden titles only is not in the library for the member.
	hidden = doJSON(t, w.member, http.MethodGet, srv.URL+"/api/people/2", "", nil)
	missing = doJSON(t, w.member, http.MethodGet, srv.URL+"/api/people/999999", "", nil)
	if hidden.StatusCode != http.StatusNotFound || string(hidden.Body) != string(missing.Body) {
		t.Errorf("a person in hidden titles only: %d %s; one in none: %s", hidden.StatusCode, hidden.Body, missing.Body)
	}
	var person PersonDetail
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/people/1", "", &person)
	if len(person.Movies) != 1 || len(person.Shows) != 0 {
		t.Errorf("the member's person page: %+v", person)
	}
}

// An episode whose only file is above the member's quality is missing for
// them: not counted, without files, not found and offered no file.
func TestLimitsTitlesEpisodes(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	ctx := t.Context()
	var season int64
	if err := srv.conn.QueryRowContext(ctx, `SELECT season_id FROM episodes WHERE id = ?`, w.visibleEpisode).Scan(&season); err != nil {
		t.Fatal(err)
	}
	res, err := srv.conn.ExecContext(ctx, `INSERT INTO episodes (season_id, show_id, number, title, overview, air_date) VALUES (?, ?, 2, 'Lighthouse', '', '2026-11-21')`, season, w.visibleShow)
	if err != nil {
		t.Fatal(err)
	}
	tall, _ := res.LastInsertId()
	res, err = srv.conn.ExecContext(ctx, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status)
		VALUES (?, '/t/Harbour Lights/Season 01/S01E02 zebrahidden 2160p.mkv', 900, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}', 2160, 3840, 'hevc', 'matroska', 5000, '2026-11-21T10:00:00.000Z', 'matched')`, w.tvLib)
	if err != nil {
		t.Fatal(err)
	}
	tallFile, _ := res.LastInsertId()
	if _, err := srv.conn.ExecContext(ctx, `INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, tall, tallFile); err != nil {
		t.Fatal(err)
	}
	relimit(t, srv, w, `,"maxQuality":"1080p"`)

	var show ShowDetail
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/shows/%d", srv.URL, w.visibleShow), "", &show)
	if show.EpisodeCount != 1 || show.FileCount != 1 || len(show.Seasons) != 1 || show.Seasons[0].AvailableCount != 1 || show.Quality != "720p" {
		t.Errorf("the member's show: %d episodes, %d files, seasons %+v, quality %s", show.EpisodeCount, show.FileCount, show.Seasons, show.Quality)
	}
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/shows/%d", srv.URL, w.visibleShow), "", &show)
	if show.EpisodeCount != 2 || show.FileCount != 2 {
		t.Errorf("the admin's show: %d episodes, %d files", show.EpisodeCount, show.FileCount)
	}

	var page SeasonDetail
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/shows/%d/seasons/1", srv.URL, w.visibleShow), "", &page)
	if len(page.Episodes) != 2 || page.AvailableCount != 1 {
		t.Fatalf("the member's season: %d episodes, %d available", len(page.Episodes), page.AvailableCount)
	}
	for _, e := range page.Episodes {
		if e.ID == tall && (e.HasFile || len(e.Files) != 0) {
			t.Errorf("the 4K episode has files for the member: %+v", e.Files)
		}
	}

	var shows ShowList
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/libraries/%d/shows", srv.URL, w.tvLib), "", &shows)
	if len(shows.Items) != 1 || shows.Items[0].EpisodeCount != 1 {
		t.Errorf("the member's shows: %+v", shows.Items)
	}

	var found SearchResults
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/search?q=lighthouse", "", &found)
	if len(found.Episodes) != 0 {
		t.Errorf("search found the 4K episode for the member: %+v", found.Episodes)
	}
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/search?q=lighthouse", "", &found)
	if len(found.Episodes) != 1 || found.Episodes[0].FileID != tallFile {
		t.Errorf("the admin's search: %+v", found.Episodes)
	}
}

// More like this leaves out what the member can't see before it is cut to
// its most, so forty hidden titles ranked first don't empty it.
func TestLimitsTitlesRelatedStaysFull(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	ctx := t.Context()
	rec := func(tmdb int64, rank int) {
		t.Helper()
		if _, err := srv.conn.ExecContext(ctx, `INSERT INTO movie_tags (movie_id, kind, value, rank) VALUES (?, 'rec', ?, ?)`, w.visibleMovie, strconv.FormatInt(tmdb, 10), rank); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 40 {
		addTitlesMovie(t, srv, int64(9900+i), fmt.Sprintf("Zebrahidden Like %d", i), "R", fmt.Sprintf("/k/Zebrahidden Like %d.mkv", i))
		rec(int64(9900+i), i)
	}
	for i := range 3 {
		addTitlesMovie(t, srv, int64(9950+i), fmt.Sprintf("Kite Like %d", i), "PG", fmt.Sprintf("/k/Kite Like %d.mkv", i))
		rec(int64(9950+i), 40+i)
	}
	// Rated higher on TMDB, the hidden ones win every tie.
	if _, err := srv.conn.ExecContext(ctx, `UPDATE movies SET rating = 9 WHERE title LIKE 'Zebrahidden Like %'`); err != nil {
		t.Fatal(err)
	}
	relimit(t, srv, w, "")

	var rows RelatedRows
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/movies/%d/related", srv.URL, w.visibleMovie), "", &rows)
	var similar []BrowseItem
	for _, r := range rows.Rows {
		if r.ID == "similar" {
			similar = r.Items
		}
		if r.ID == "collection" {
			t.Errorf("the member's collection row: %+v", r.Items)
		}
	}
	if len(similar) != 3 {
		t.Fatalf("the member's More like this: %d titles, want the 3 they can see", len(similar))
	}
	b, _ := json.Marshal(rows)
	if strings.Contains(strings.ToLower(string(b)), leakMarker) {
		t.Errorf("the member's related rows give a hidden title away: %s", b)
	}
}
