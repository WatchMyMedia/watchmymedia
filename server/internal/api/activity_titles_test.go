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
	rows[0][7] = "then"
	if want := []string{"Plain", "", "movie", "Films, and more", "3", "1", "180", "then", "true", "0", "0", "3", "0", "audio-format", "Living room TV", "1", "1"}; !slices.Equal(rows[0], want) {
		t.Errorf("a row %q\nwant  %q", rows[0], want)
	}
}
