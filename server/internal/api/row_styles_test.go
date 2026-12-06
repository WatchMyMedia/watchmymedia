package api

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"watchmymedia/server/internal/db"
)

// Where a row's style comes from: the person's choice, else the
// household's, else the built-in one, and a saved style the row can't
// take counts as none.
func TestStyleOf(t *testing.T) {
	t.Parallel()
	movies := rowDef{ID: "movies", Style: RowStylePoster, Styles: titleStyles}
	aired := rowDef{ID: "aired", Style: RowStyleEpisode}
	for _, c := range []struct {
		name             string
		d                rowDef
		household, mine  rowStyles
		wantStyle, wantD string
	}{
		{"built in", movies, nil, nil, RowStylePoster, RowStylePoster},
		{"the household's", movies, rowStyles{"movies": RowStyleWide}, nil, RowStyleWide, RowStyleWide},
		{"the person's over the household's", movies, rowStyles{"movies": RowStyleWide}, rowStyles{"movies": RowStylePoster}, RowStylePoster, RowStyleWide},
		{"the person's alone", movies, nil, rowStyles{"movies": RowStyleWide}, RowStyleWide, RowStylePoster},
		{"another row's choice", movies, rowStyles{"shows": RowStyleWide}, rowStyles{"released": RowStylePoster}, RowStylePoster, RowStylePoster},
		{"a style the row can't take", movies, rowStyles{"movies": "huge"}, rowStyles{"movies": RowStyleEpisode}, RowStylePoster, RowStylePoster},
		{"a row with one style", aired, rowStyles{"aired": RowStyleWide}, rowStyles{"aired": RowStylePoster}, RowStyleEpisode, RowStyleEpisode},
	} {
		style, def := styleOf(c.d, c.household, c.mine)
		if style != c.wantStyle || def != c.wantD {
			t.Errorf("%s: style %q default %q, want %q %q", c.name, style, def, c.wantStyle, c.wantD)
		}
	}
}

// What a save keeps: a style given is saved unless it is the default, a
// row given none or left out keeps its choice, and rows the screen no
// longer has are dropped.
func TestChooseStyles(t *testing.T) {
	t.Parallel()
	c := screenCat{byID: map[string]rowDef{
		"movies":   {ID: "movies", Style: RowStylePoster, Styles: titleStyles},
		"released": {ID: "released", Style: RowStyleWide, Styles: titleStyles},
		"aired":    {ID: "aired", Style: RowStyleEpisode},
	}}
	builtIn := func(d rowDef) string { return d.Style }
	for _, c2 := range []struct {
		name  string
		saved rowStyles
		rows  []RowPlacement
		want  rowStyles
	}{
		{"a choice", nil, []RowPlacement{{ID: "movies", Style: RowStyleWide}}, rowStyles{"movies": RowStyleWide}},
		{"no style keeps the saved one", rowStyles{"movies": RowStyleWide}, []RowPlacement{{ID: "movies"}, {ID: "released"}}, rowStyles{"movies": RowStyleWide}},
		{"left out keeps it", rowStyles{"movies": RowStyleWide}, []RowPlacement{{ID: "released"}}, rowStyles{"movies": RowStyleWide}},
		{"the default is no choice", rowStyles{"movies": RowStyleWide}, []RowPlacement{{ID: "movies", Style: RowStylePoster}}, rowStyles{}},
		{"wide is released's default", nil, []RowPlacement{{ID: "released", Style: RowStyleWide}}, rowStyles{}},
		{"released as posters", nil, []RowPlacement{{ID: "released", Style: RowStylePoster}}, rowStyles{"released": RowStylePoster}},
		{"gone rows and bad styles are dropped", rowStyles{"list:9": RowStyleWide, "aired": RowStyleWide}, nil, rowStyles{}},
	} {
		if got := chooseStyles(c, c2.saved, c2.rows, builtIn); !mapsEqual(got, c2.want) {
			t.Errorf("%s: %v, want %v", c2.name, got, c2.want)
		}
	}
}

func mapsEqual(a, b rowStyles) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A person draws a row of titles as wide cards, on Home and on a library's
// screen, and a list too. The choice stays where the row moves and when a
// save says nothing of it, as an older app's save doesn't; one equal to
// the default is kept as no choice. A row that is drawn one way refuses a
// style. The household's choice is everyone's default until they choose,
// and the resets forget the choices with the order.
func TestRowStyles(t *testing.T) {
	t.Parallel()
	e := newListsEnv(t, nil)
	entry := func(l RowLayout, id string) RowLayoutEntry {
		t.Helper()
		for _, r := range l.Rows {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("no row %s in %v", id, layoutIDs(l))
		return RowLayoutEntry{}
	}
	styleOn := func(rows []ScreenRow, id string) string {
		t.Helper()
		for _, r := range rows {
			if r.ID == id {
				return r.Style
			}
		}
		t.Fatalf("no row %s in %v", id, rowIDs(rows))
		return ""
	}
	home := func(as func(string, string, string, any) reply) []ScreenRow {
		var h HomeData
		as(http.MethodGet, "/api/home?arranged=true", "", &h)
		return h.Rows
	}
	setting := func(key string) string {
		v, _ := e.q.GetSetting(t.Context(), key)
		return v
	}
	savedStyles := func(userID int64, key string) (string, bool) {
		v, err := e.q.GetUserPreference(t.Context(), db.GetUserPreferenceParams{UserID: userID, Key: key})
		return v, err == nil
	}

	var l RowLayout
	e.admin(http.MethodGet, "/api/me/rows/home", "", &l)
	if r := entry(l, rowRecentlyAddedMovies); r.Style != RowStylePoster || !slices.Equal(r.Styles, titleStyles) || r.DefaultStyle != RowStylePoster || r.Title != "Movies · Recently added" {
		t.Errorf("recently added movies = %+v", r)
	}
	if r := entry(l, rowRecentlyReleased); r.Style != RowStyleWide || r.DefaultStyle != RowStyleWide {
		t.Errorf("recently released = %+v", r)
	}
	for _, id := range []string{rowContinue, rowFollowed, rowRecentlyAired} {
		if r := entry(l, id); r.Styles != nil || r.DefaultStyle != "" {
			t.Errorf("%s offers styles: %+v", id, r)
		}
	}
	if r := entry(l, rowRecentlyAired); r.Title != "TV Shows · Recently aired" {
		t.Errorf("recently aired's title = %q", r.Title)
	}

	e.admin(http.MethodPut, "/api/me/rows/home", `{"rows":[{"id":"recentlyAddedMovies","style":"wide"},{"id":"continue"}]}`, &l)
	if r := entry(l, rowRecentlyAddedMovies); r.Style != RowStyleWide || r.DefaultStyle != RowStylePoster {
		t.Errorf("after choosing wide = %+v", r)
	}
	if s := styleOn(home(e.admin), rowRecentlyAddedMovies); s != RowStyleWide {
		t.Errorf("Home draws it %q", s)
	}
	if raw, _ := savedStyles(1, "rows.home"); raw != `[{"id":"recentlyAddedMovies"},{"id":"continue"}]` {
		t.Errorf("the saved order = %s", raw)
	}
	// An older app's save names no style, and a save can leave the row out.
	for _, body := range []string{`{"rows":[{"id":"continue"},{"id":"recentlyAddedMovies","hidden":false}]}`, `{"rows":[{"id":"continue"}]}`} {
		e.admin(http.MethodPut, "/api/me/rows/home", body, &l)
		if r := entry(l, rowRecentlyAddedMovies); r.Style != RowStyleWide {
			t.Errorf("after %s: %+v", body, r)
		}
	}
	// Back to posters, the default: nothing is kept.
	e.admin(http.MethodPut, "/api/me/rows/home", `{"rows":[{"id":"recentlyAddedMovies","style":"poster"}]}`, &l)
	if r := entry(l, rowRecentlyAddedMovies); r.Style != RowStylePoster {
		t.Errorf("after choosing posters = %+v", r)
	}
	if raw, ok := savedStyles(1, "rows.home.styles"); ok {
		t.Errorf("styles kept for the default: %s", raw)
	}
	for _, body := range []string{`{"rows":[{"id":"recentlyAired","style":"wide"}]}`, `{"rows":[{"id":"continue","style":"poster"}]}`,
		`{"rows":[{"id":"recentlyAddedMovies","style":"huge"}]}`} {
		if res := e.admin(http.MethodPut, "/api/me/rows/home", body, nil); res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("PUT %s = %d", body, res.StatusCode)
		}
	}

	// A list drawn wide, and a library's row.
	var list MediaList
	if res := e.admin(http.MethodPost, "/api/lists", `{"name":"Mine","mediaType":"all","screen":"home","source":{"kind":"import","text":"tt9000001\ntt9000003"}}`, &list); res.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", res.StatusCode, res.Body)
	}
	listID := fmt.Sprintf("list:%d", list.ID)
	e.admin(http.MethodGet, "/api/me/rows/home", "", &l)
	if r := entry(l, listID); r.Style != RowStylePoster || !slices.Equal(r.Styles, titleStyles) {
		t.Errorf("the list = %+v", r)
	}
	e.admin(http.MethodPut, "/api/me/rows/home", fmt.Sprintf(`{"rows":[{"id":%q,"style":"wide"}]}`, listID), nil)
	if s := styleOn(home(e.admin), listID); s != RowStyleWide {
		t.Errorf("the list is drawn %q", s)
	}
	e.admin(http.MethodPut, "/api/me/rows/library-1", `{"rows":[{"id":"recentlyAdded","style":"wide"},{"id":"recentlyReleased","style":"poster"}]}`, nil)
	var lr LibraryRows
	e.admin(http.MethodGet, "/api/libraries/1/rows?arranged=true", "", &lr)
	if a, r := styleOn(lr.Rows, rowRecentlyAdded), styleOn(lr.Rows, rowRecentlyReleased); a != RowStyleWide || r != RowStylePoster {
		t.Errorf("library 1 draws recently added %q, recently released %q", a, r)
	}
	if s := styleOn(home(e.admin), rowRecentlyAddedMovies); s != RowStylePoster {
		t.Errorf("a library's choice reached Home: %q", s)
	}

	// The household's: the member follows it until they choose; the
	// admin, who chose nothing for that row, follows it too.
	e.admin(http.MethodPut, "/api/rows/defaults/home", `{"rows":[{"id":"recentlyAddedShows","style":"wide"},{"id":"recentlyReleased","style":"wide"}]}`, &l)
	if r := entry(l, rowRecentlyAddedShows); r.Style != RowStyleWide || r.DefaultStyle != RowStylePoster {
		t.Errorf("the household's layout = %+v", r)
	}
	if raw := setting("rows.default.home.styles"); raw != `{"recentlyAddedShows":"wide"}` {
		t.Errorf("the household's styles = %s", raw)
	}
	e.asMember(http.MethodGet, "/api/me/rows/home", "", &l)
	if r := entry(l, rowRecentlyAddedShows); r.Style != RowStyleWide || r.DefaultStyle != RowStyleWide {
		t.Errorf("the member's = %+v", r)
	}
	if s := styleOn(home(e.admin), rowRecentlyAddedShows); s != RowStyleWide {
		t.Errorf("the admin's Home draws it %q", s)
	}
	e.asMember(http.MethodPut, "/api/me/rows/home", `{"rows":[{"id":"recentlyAddedShows","style":"poster"}]}`, &l)
	if r := entry(l, rowRecentlyAddedShows); r.Style != RowStylePoster || r.DefaultStyle != RowStyleWide {
		t.Errorf("the member's choice = %+v", r)
	}
	if res := e.asMember(http.MethodPut, "/api/rows/defaults/home", `{"rows":[{"id":"recentlyAddedShows","style":"poster"}]}`, nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("a member set the household's style: %d", res.StatusCode)
	}

	// The resets forget the styles with the order.
	e.asMember(http.MethodDelete, "/api/me/rows/home", "", &l)
	if r := entry(l, rowRecentlyAddedShows); r.Style != RowStyleWide {
		t.Errorf("the member after their reset = %+v", r)
	}
	e.admin(http.MethodDelete, "/api/rows/defaults/home", "", nil)
	e.asMember(http.MethodGet, "/api/me/rows/home", "", &l)
	if r := entry(l, rowRecentlyAddedShows); r.Style != RowStylePoster || r.DefaultStyle != RowStylePoster {
		t.Errorf("the member after the household's reset = %+v", r)
	}
	if raw := setting("rows.default.home.styles"); raw != "" {
		t.Errorf("the household's styles after its reset = %s", raw)
	}

	// Deleting a library forgets the styles chosen on it.
	key := fmt.Sprintf("rows.library.%d.styles", e.tv)
	e.admin(http.MethodPut, fmt.Sprintf("/api/me/rows/library-%d", e.tv), `{"rows":[{"id":"recentlyAdded","style":"wide"}]}`, nil)
	if _, ok := savedStyles(1, key); !ok {
		t.Fatal("no styles saved for the TV library")
	}
	e.admin(http.MethodDelete, fmt.Sprintf("/api/libraries/%d", e.tv), "", nil)
	if _, ok := savedStyles(1, key); ok {
		t.Error("a deleted library's styles are kept")
	}
}
