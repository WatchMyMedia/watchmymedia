package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
)

// What was watched of each title names every person, so it is an admin's:
// not a member's, not an admin's who is seeing the server as one, and not
// anyone's who hasn't signed in.
func TestTitlesAreAnAdmins(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	out := http.DefaultClient
	for _, path := range []string{"/stats/titles", "/stats/titles.csv", "/stats/titles/movie/1", "/stats/titles/show/1"} {
		for who, tc := range map[string]struct {
			c      *http.Client
			status int
			header []string
		}{
			"a member":                     {e.member, http.StatusForbidden, nil},
			"an admin seeing it as one":    {e.client, http.StatusForbidden, []string{viewAsHeader, itoa(e.memberID)}},
			"someone who hasn't signed in": {out, http.StatusUnauthorized, nil},
		} {
			if r := doJSON(t, tc.c, http.MethodGet, e.URL+"/api"+path, "", nil, tc.header...); r.StatusCode != tc.status {
				t.Errorf("%s asking for %s -> %d %s, want %d", who, path, r.StatusCode, r.Body, tc.status)
			}
		}
	}
	for path, status := range map[string]int{
		"/stats/titles": http.StatusOK, "/stats/titles.csv": http.StatusOK,
		"/stats/titles?filter=gone": http.StatusUnprocessableEntity, "/stats/titles?sort=weight": http.StatusUnprocessableEntity,
		"/stats/titles?kind=file": http.StatusUnprocessableEntity, "/stats/titles?limit=501": http.StatusUnprocessableEntity,
		"/stats/titles.csv?filter=gone": http.StatusUnprocessableEntity, "/stats/titles/file/1": http.StatusUnprocessableEntity,
	} {
		if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api"+path, "", nil); r.StatusCode != status {
			t.Errorf("%s -> %d %s, want %d", path, r.StatusCode, r.Body, status)
		}
	}
}

// addMovie puts a movie with one file in a library.
func (e *historyEnv) addMovie(lib db.Library, tmdbID int64, title string) db.Movie {
	e.t.Helper()
	return seedMovie(e.t, e.testEnv, lib, tmdbID, title, seedFile(e.t, e.testEnv, lib, filepath.Join(lib.Path, fmt.Sprint(tmdbID, ".mkv"))))
}

func titlesOf(list activity.TitleList) []string {
	out := []string{}
	for _, l := range list.Items {
		out = append(out, l.Title)
	}
	return out
}

// The list keeps to what it is asked for, says its figures once, and gives
// every title in the order the library has them by name.
func TestTitlesList(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	films, kids := newLibrary(t, e.testEnv, "movie", "Films"), newLibrary(t, e.testEnv, "movie", "Kids")
	harbor := e.addMovie(films, 1, "A Quiet Harbor")
	e.addMovie(films, 2, "The Night Desk")
	e.addMovie(films, 3, "Marigold")
	tide := e.addMovie(kids, 4, "Tidewater")
	picture := activity.Stream{Mode: "transcode", Quality: "original", Reasons: []string{"client cannot decode hevc video"}}
	for range 3 {
		e.start(e.memberID, filmItem(tide.ID, tide.Title), 0, picture).watch(time.Minute).stop()
		e.after(time.Minute)
	}
	e.start(1, filmItem(harbor.ID, harbor.Title), 0, activity.Stream{}).watch(5 * time.Minute).stop()
	// What a member may watch is between them and the library: an admin's
	// list has it all, with what the member watched before.
	if r := doJSON(t, e.client, http.MethodPut, fmt.Sprintf("%s/api/users/%d/limits", e.URL, e.memberID),
		fmt.Sprintf(`{"allFolders":true,"titles":[{"type":"movie","tmdbId":%d,"allow":false}]}`, tide.TmdbID), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("limiting the member: %d %s", r.StatusCode, r.Body)
	}

	for name, tc := range map[string]struct {
		query string
		want  []string
	}{
		"as it comes":                 {"", []string{"Tidewater", "A Quiet Harbor"}},
		"the most time first":         {"?sort=time", []string{"A Quiet Harbor", "Tidewater"}},
		"the least time first":        {"?sort=time&order=asc", []string{"Tidewater", "A Quiet Harbor"}},
		"never watched, by name":      {"?filter=never&sort=title", []string{"Marigold", "The Night Desk"}},
		"never watched, from Z":       {"?filter=never&sort=title&order=desc", []string{"The Night Desk", "Marigold"}},
		"one library":                 {fmt.Sprint("?library=", kids.ID), []string{"Tidewater"}},
		"some words of it":            {"?q=har%20qui&days=0", []string{"A Quiet Harbor"}},
		"shows":                       {"?kind=show", []string{}},
		"converted every time":        {"?filter=converted", []string{"Tidewater"}},
		"left by everyone":            {"?filter=left", []string{"Tidewater"}},
		"not in a year":               {"?filter=year", []string{}},
		"of a period with nothing in": {"?days=1&filter=left&library=" + fmt.Sprint(films.ID), []string{}},
	} {
		var list activity.TitleList
		e.get(e.client, "/stats/titles"+tc.query, &list)
		if got := titlesOf(list); !slices.Equal(got, tc.want) || list.Total != int64(len(tc.want)) || list.Figures == nil {
			t.Errorf("%s: %v of %d with figures %+v, want %v", name, got, list.Total, list.Figures, tc.want)
		}
	}

	var list activity.TitleList
	e.get(e.client, "/stats/titles?filter=converted", &list)
	if f, want := *list.Figures, (activity.TitleFigures{Titles: 4, Watched: 2, Never: 2, NeverBytes: 2, ConvertedEveryTime: 1}); f != want {
		t.Errorf("figures %+v, want %+v", f, want)
	}
	if l := list.Items[0]; l.Viewings != 3 || l.PictureConverted != 3 || l.People != 1 || l.Reason == nil || l.Reason.Reason != "video-format" ||
		l.Reason.Mostly == nil || l.Reason.Mostly.Device == nil || l.Reason.Mostly.Device.Name != "Living room TV" {
		t.Errorf("the line converted every time: %+v, reason %+v", l, l.Reason)
	}

	// Page by page, and a cursor with another order is refused.
	var paged []string
	next := "/stats/titles?filter=never&sort=title&limit=1"
	e.get(e.client, next, &list)
	paged = append(paged, titlesOf(list)...)
	cursor := list.NextCursor
	e.get(e.client, next+"&cursor="+cursor, &list)
	paged = append(paged, titlesOf(list)...)
	if !slices.Equal(paged, []string{"Marigold", "The Night Desk"}) || list.NextCursor != "" || list.Figures != nil || list.Total != 2 {
		t.Errorf("page by page: %v, then %+v", paged, list)
	}
	if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api/stats/titles?filter=never&sort=size&cursor="+cursor, "", nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a cursor of another order: %d %s", r.StatusCode, r.Body)
	}
}

// The export has the list's own titles in its order, all of them, and a
// title that looks like a formula stays text.
func TestTitlesExport(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	films := newLibrary(t, e.testEnv, "movie", "Films, and more")
	for i, title := range []string{"=1+1", "+44", "-5 degrees", "@home", " =2+2", "One, \"two\"\nthree", "Plain"} {
		m := e.addMovie(films, int64(i+1), title)
		if title == "Plain" {
			sound := activity.Stream{Mode: "audio", Quality: "original", Reasons: []string{"client cannot decode dts audio"}}
			for range 3 {
				e.start(e.memberID, filmItem(m.ID, title), 0, sound).watch(time.Minute).stop()
				e.after(time.Minute)
			}
		}
	}
	read := func(query string) [][]string {
		t.Helper()
		r := e.get(e.client, "/stats/titles.csv"+query, nil)
		if ct, cd := r.Header.Get("Content-Type"), r.Header.Get("Content-Disposition"); ct != "text/csv; charset=utf-8" || !strings.HasPrefix(cd, `attachment; filename="watchmymedia-titles-`) || !strings.HasSuffix(cd, `.csv"`) {
			t.Errorf("sent as %q, %q", ct, cd)
		}
		rows, err := csv.NewReader(strings.NewReader(string(r.Body))).ReadAll()
		if err != nil || len(rows) == 0 || !slices.Equal(rows[0], titleColumns) {
			t.Fatalf("%q: %v", r.Body, err)
		}
		return rows[1:]
	}
	var got []string
	for _, row := range read("?filter=never&sort=title&days=0") {
		if got = append(got, row[0]); row[2] != "movie" || row[3] != "Films, and more" || row[4] != "0" || row[7] != "" || row[8] != "false" || row[16] != "1" {
			t.Errorf("a row: %q", row)
		}
	}
	if want := []string{"' =2+2", "'+44", "'-5 degrees", "'=1+1", "'@home", "'One, \"two\"\nthree"}; !slices.Equal(got, want) {
		t.Errorf("titles %q, want %q", got, want)
	}
	rows := read("?filter=converted")
	if len(rows) != 1 {
		t.Fatalf("converted every time: %q", rows)
	}
	if last, err := time.Parse(time.RFC3339, rows[0][7]); err != nil || last.After(e.time()) {
		t.Errorf("last watched %q: %v", rows[0][7], err)
	}
	// The file is the list, read to its end: the same address without its
	// cursor, a page's size in it or not.
	for _, query := range []string{"filter=never&days=30&sort=size&order=desc", "filter=never&days=30&sort=last&order=asc", "filter=watched&days=0&sort=viewings&order=desc", "filter=never&days=7&sort=title&order=desc&kind=movie&q=e"} {
		var lines, saved []string
		for cursor, page := "", 0; ; page++ {
			var list activity.TitleList
			e.get(e.client, "/stats/titles?limit=2&"+query+"&cursor="+cursor, &list)
			if int64(page) > list.Total {
				t.Fatalf("%s: more pages than titles: %q", query, lines)
			}
			for _, l := range list.Items {
				lines = append(lines, csvCells(titleCells(l))[0])
			}
			if cursor = list.NextCursor; cursor == "" {
				break
			}
		}
		for _, row := range read("?limit=2&" + query) {
			saved = append(saved, row[0])
		}
		if len(lines) == 0 || !slices.Equal(lines, saved) {
			t.Errorf("%s: the list is %q and the file %q", query, lines, saved)
		}
	}
	rows[0][7] = "then"
	if want := []string{"Plain", "", "movie", "Films, and more", "3", "1", "180", "then", "true", "0", "0", "3", "0", "audio-format", "Living room TV", "1", "1"}; !slices.Equal(rows[0], want) {
		t.Errorf("a row %q\nwant  %q", rows[0], want)
	}
}

// A title's page is there for as long as the server has something of it, and
// says the same as before once its library is combined with another.
func TestATitlesOwnPage(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	films, uhd := newLibrary(t, e.testEnv, "movie", "Films"), newLibrary(t, e.testEnv, "movie", "Films 4K")
	one, two := e.addMovie(films, 7, "Marigold"), e.addMovie(uhd, 7, "Marigold")
	for _, m := range []db.Movie{one, two} {
		e.start(e.memberID, filmItem(m.ID, m.Title), 0, activity.Stream{}).watch(time.Minute).stop()
		e.after(time.Minute)
	}
	page := func(id int64) (d activity.TitleDetail) {
		t.Helper()
		e.get(e.client, fmt.Sprint("/stats/titles/movie/", id), &d)
		return d
	}
	if d := page(one.ID); d.Title != "Marigold" || d.Viewings != 1 || len(d.Watchers) != 1 || d.Watchers[0].User.ID != e.memberID || d.Watchers[0].Stopped == nil || len(d.Files) != 1 || d.KnownFrom != "2026-12-20" {
		t.Errorf("the page: %+v", d)
	}
	var list activity.TitleList
	e.get(e.client, "/stats/titles", &list)
	if len(list.Items) != 2 {
		t.Errorf("a film in two libraries: %d lines", len(list.Items))
	}

	if r := doJSON(t, e.client, http.MethodPost, fmt.Sprintf("%s/api/libraries/%d/folders/move", e.URL, films.ID), fmt.Sprintf(`{"folders":[%d]}`, firstFolder(t, e.testEnv, uhd).ID), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("combining them: %d %s", r.StatusCode, r.Body)
	}
	e.get(e.client, "/stats/titles", &list)
	if len(list.Items) != 1 || list.Items[0].ID != one.ID || list.Items[0].Viewings != 2 || list.Items[0].FileCount != 2 || list.Items[0].Library != "Films" {
		t.Errorf("once combined: %+v", list.Items)
	}
	if d := page(one.ID); d.Viewings != 2 || len(d.Files) != 2 {
		t.Errorf("its page then: %+v", d)
	}
	// A show the library never had, or has no more, answers from the
	// history, whose filters find the viewings its figures count.
	lamp := episodeItem(5, 9, "Harbor Lights", "The lamp")
	e.start(e.memberID, lamp, 0, activity.Stream{}).watch(time.Minute).wait(10 * time.Second).watch(time.Minute).stop()
	e.after(time.Minute)
	e.start(1, lamp, 0, activity.Stream{}).watch(time.Minute).stop()
	var show activity.TitleDetail
	e.get(e.client, "/stats/titles/show/9", &show)
	if !show.Gone || show.Title != "Harbor Lights" || show.LibraryID != 0 || len(show.Seasons) != 1 {
		t.Fatalf("a show that is not in the library: %+v", show)
	}
	if ep := show.Seasons[0].Episodes[0]; ep.Viewings != 2 || ep.Troubled != 1 || show.Troubled != 1 {
		t.Errorf("its episode: %+v", ep)
	}
	for query, want := range map[string]int64{"episode=5": 2, "episode=5&trouble=true": 1, "show=9&trouble=true": 1, "episode=6&trouble=true": 0} {
		var page activity.Page
		if e.get(e.client, "/history?"+query, &page); page.Total != want {
			t.Errorf("history of %s: %d viewings, want %d", query, page.Total, want)
		}
	}
	for _, path := range []string{"movie/99999", "show/1", fmt.Sprint("movie/", two.ID)} {
		if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api/stats/titles/"+path, "", nil); r.StatusCode != http.StatusNotFound || !strings.Contains(string(r.Body), "title not found") {
			t.Errorf("%s: %d %s", path, r.StatusCode, r.Body)
		}
	}
}

// A deleted film's viewings stay in the history by its name. When its id
// goes to another film they open nothing, on the page and in the file, and
// someone who may not watch everything is not shown them as the new one's.
func TestHistoryOfAFilmWhoseIDIsTaken(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	films := newLibrary(t, e.testEnv, "movie", "Films")
	e.addMovie(films, 1, "Marigold")
	old := e.addMovie(films, 2, "Tidewater")
	e.start(e.memberID, filmItem(old.ID, old.Title), 0, activity.Stream{}).watch(time.Minute).stop()
	e.after(time.Minute)
	if r := doJSON(t, e.client, http.MethodPut, fmt.Sprintf("%s/api/users/%d/limits", e.URL, e.memberID),
		`{"allFolders":true,"titles":[{"type":"movie","tmdbId":1,"allow":false}]}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("limiting the member: %d %s", r.StatusCode, r.Body)
	}
	if err := e.q.DeleteMovie(t.Context(), old.ID); err != nil {
		t.Fatal(err)
	}
	taker := e.addMovie(films, 3, "The Night Desk")
	if taker.ID != old.ID {
		t.Fatalf("the new film has id %d, want the old one's %d", taker.ID, old.ID)
	}

	var page activity.Page
	r := e.get(e.client, "/history", &page)
	if len(page.Items) != 1 || page.Items[0].Item.Title != "Tidewater" || page.Items[0].Item.MovieID != nil || strings.Contains(string(r.Body), `"movieId"`) {
		t.Errorf("history: %s", r.Body)
	}
	if e.get(e.client, fmt.Sprint("/history?movie=", taker.ID), &page); page.Total != 0 {
		t.Errorf("the new film's history has %d viewings", page.Total)
	}
	if e.get(e.member, "/history", &page); page.Total != 0 {
		t.Errorf("a member with limits is shown %+v", page.Items)
	}
	rows, err := csv.NewReader(strings.NewReader(string(e.get(e.client, "/history.csv", nil).Body))).ReadAll()
	if err != nil || len(rows) != 2 || !slices.Contains(rows[1], "Tidewater") {
		t.Errorf("the history's file: %q (%v)", rows, err)
	}
	var list activity.TitleList
	if e.get(e.client, "/stats/titles?filter=never&sort=title", &list); !slices.Equal(titlesOf(list), []string{"Marigold", "The Night Desk"}) {
		t.Errorf("never watched: %v", titlesOf(list))
	}
	var title activity.TitleDetail
	if e.get(e.client, fmt.Sprint("/stats/titles/movie/", taker.ID), &title); title.Title != "The Night Desk" || title.Viewings != 0 || len(title.Watchers) != 0 {
		t.Errorf("its page: %+v", title)
	}
}

// An export stops at its limit, and has the first titles of its order.
func TestTitlesExportStopsAtItsLimit(t *testing.T) { //nolint:paralleltest // lowers the limit every export has
	limit := maxExportedTitles
	defer func() { maxExportedTitles = limit }()
	maxExportedTitles = 2
	e := newHistoryEnv(t, activity.Config{Group: true})
	films := newLibrary(t, e.testEnv, "movie", "Films")
	for i, title := range []string{"Marigold", "Tidewater", "A Quiet Harbor"} {
		e.addMovie(films, int64(i+1), title)
	}
	rows, err := csv.NewReader(strings.NewReader(string(e.get(e.client, "/stats/titles.csv?filter=never&sort=title&order=desc", nil).Body))).ReadAll()
	if err != nil || len(rows) != 3 || rows[1][0] != "Tidewater" || rows[2][0] != "A Quiet Harbor" {
		t.Errorf("two of three titles: %q (%v)", rows, err)
	}
}
