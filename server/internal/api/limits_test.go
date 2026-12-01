package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// leakMarker is in the name, path and picture of every title the limited
// person in limitsWorld can't see, so a reply that gives one away is found
// by its text. heatMarker is the test server's own unmatched file, outside
// that person's folders.
const (
	leakMarker = "zebrahidden"
	heatMarker = "Heat (1995)"
)

// limitsWorld is a library with titles on both sides of one member's limits.
type limitsWorld struct {
	member   *http.Client
	memberID int64

	movieLib, tvLib                    int64
	kidsFolder, tvFolder               int64
	visibleMovie, ratedMovie, outMovie int64 // shown; hidden by the rating; outside the folders
	visibleShow, hiddenShow            int64
	visibleEpisode, hiddenEpisode      int64
	visibleFile, hiddenFile, outFile   int64
	hiddenTMDB, hiddenShowTMDB         int64
}

// seedLimitsWorld adds, beside the test server's unmatched file in /m:
// a kids' folder /k with a PG film and an R film, a film in /m, and a TV
// library /t with a TV-PG show and a TV-MA show. The member watches from /k
// and /t only, with Older kids: they see the PG film and the TV-PG show.
// They have Continue watching, follows and history on both sides.
func seedLimitsWorld(t *testing.T, srv *testEnv) limitsWorld {
	t.Helper()
	ctx := t.Context()
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := srv.conn.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	w := limitsWorld{movieLib: 1, hiddenTMDB: 9602, hiddenShowTMDB: 9702}
	w.kidsFolder = exec(`INSERT INTO library_folders (library_id, path, position) VALUES (1, '/k', 1)`)
	movie := func(tmdb int64, title, rating, path string) (int64, int64) {
		poster := "/vis.jpg"
		if strings.Contains(strings.ToLower(title), leakMarker) {
			poster = "/" + leakMarker + ".jpg"
		}
		id := exec(`INSERT INTO movies (library_id, tmdb_id, title, year, genres, rating, poster_path, backdrop_path, content_rating, overview, credits)
			VALUES (1, ?, ?, 2001, '["Drama"]', 7.1, ?, ?, ?, ?, '{}')`, tmdb, title, poster, poster, rating, title+" overview")
		f := exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, probe, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
			VALUES (1, ?, 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', '{"container":"matroska","durationMs":5000,"video":[{"codec":"h264","width":1920,"height":1080}],"audio":[],"subtitles":[]}',
			1080, 1920, 'h264', 'matroska', 5000, '2026-11-01T10:00:00.000Z', 'matched', ?)`, path, id)
		return id, f
	}
	w.visibleMovie, w.visibleFile = movie(9601, "Lantern Kite", "PG", "/k/Lantern Kite (2001).mkv")
	w.ratedMovie, w.hiddenFile = movie(w.hiddenTMDB, "Zebrahidden Night", "R", "/k/Zebrahidden Night (2001).mkv")
	w.outMovie, w.outFile = movie(9603, "Zebrahidden Shelf", "G", "/m/Zebrahidden Shelf (2001).mkv")

	w.tvLib = exec(`INSERT INTO libraries (type, name, path) VALUES ('tv', 'TV Shows', '/t')`)
	if err := srv.conn.QueryRowContext(ctx, `SELECT id FROM library_folders WHERE library_id = ?`, w.tvLib).Scan(&w.tvFolder); err != nil {
		t.Fatal(err)
	}
	show := func(tmdb int64, title, rating, episode string) (int64, int64) {
		poster := "/vis-show.jpg"
		if strings.Contains(strings.ToLower(title), leakMarker) {
			poster = "/" + leakMarker + "-show.jpg"
		}
		id := exec(`INSERT INTO shows (library_id, tmdb_id, title, year, status, genres, poster_path, backdrop_path, content_rating, overview, credits)
			VALUES (?, ?, ?, 2010, 'Returning Series', '["Comedy"]', ?, ?, ?, ?, '{}')`, w.tvLib, tmdb, title, poster, poster, rating, title+" overview")
		season := exec(`INSERT INTO seasons (show_id, number, name, episode_count) VALUES (?, 1, 'Season 1', 1)`, id)
		ep := exec(`INSERT INTO episodes (season_id, show_id, number, title, overview, air_date) VALUES (?, ?, 1, ?, ?, '2026-11-20')`, season, id, episode, episode+" overview")
		f := exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status)
			VALUES (?, ?, 500, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}', 720, 1280, 'h264', 'matroska', 5000, '2026-11-20T10:00:00.000Z', 'matched')`,
			w.tvLib, "/t/"+title+"/Season 01/S01E01.mkv")
		exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, ep, f)
		return id, ep
	}
	w.visibleShow, w.visibleEpisode = show(9701, "Harbour Lights", "TV-PG", "Pilot")
	w.hiddenShow, w.hiddenEpisode = show(w.hiddenShowTMDB, "Zebrahidden Harbour", "TV-MA", "Zebrahidden Pilot")

	var account Account
	w.member, account = securityTestUser(t, srv, "limited")
	w.memberID = account.ID
	// Continue watching, a finished episode and follows, on both sides.
	for _, m := range []struct {
		typ      string
		item, fi int64
	}{{"movie", w.visibleMovie, w.visibleFile}, {"movie", w.ratedMovie, w.hiddenFile}} {
		exec(`INSERT INTO watch_state (user_id, item_type, item_id, media_file_id, position_ms, duration_ms, updated_at)
			VALUES (?, ?, ?, ?, 60000, 600000, '2026-11-25T10:00:00.000Z')`, w.memberID, m.typ, m.item, m.fi)
	}
	exec(`INSERT INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES (?, 'episode', ?, 1, '2026-11-26T10:00:00.000Z')`, w.memberID, w.hiddenEpisode)
	exec(`INSERT INTO show_follows (user_id, tmdb_id, title) VALUES (?, ?, 'Harbour Lights'), (?, ?, 'Zebrahidden Harbour')`, w.memberID, 9701, w.memberID, w.hiddenShowTMDB)
	seedLimitsRows(t, srv, w)

	seedLimitsTitles(t, srv, w)
	path := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	body := fmt.Sprintf(`{"allFolders":false,"folderIds":[%d,%d],"ratingBand":"olderKids","titles":[]}`, w.kidsFolder, w.tvFolder)
	if r := doJSON(t, srv.client, http.MethodPut, path, body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the member's limits: %d %s", r.StatusCode, r.Body)
	}
	return w
}

// leakExempt are the reads the leak test leaves out, each with its reason.
var leakExempt = map[string]string{
	"events":                  "a stream that doesn't end; scan and match progress, which carry paths, are checked for members in their own test",
	"getPairing":              "a pairing code's page, about a device, not titles",
	"getPlexSignIn":           "Plex's sign-in, about an account, not titles",
	"getHealth":               "says the server is up",
	"getAuthStatus":           "about the person signed in",
	"getMe":                   "about the person signed in",
	"listSessions":            "the person's own sign-ins",
	"listPasskeys":            "the person's own passkeys",
	"getPlaybackCapabilities": "what the server can convert, not titles",
}

// leakOps lists every read in the API's own description that a member may
// call, as operation id and path.
func leakOps(t *testing.T, h huma.API) [][2]string {
	t.Helper()
	var out [][2]string
	for path, item := range h.OpenAPI().Paths {
		op := item.Get
		if op == nil || op.Metadata[adminOnly] == true {
			continue
		}
		if _, ok := leakExempt[op.OperationID]; ok {
			continue
		}
		out = append(out, [2]string{op.OperationID, path})
	}
	slices.SortFunc(out, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	return out
}

// fillPath puts ids into a path's parameters: a hidden title's where the
// path is about one, nonexistent ids when missing is true.
func (w limitsWorld) fillPath(path string, missing bool) string {
	hidden := map[string]int64{"/api/movies/": w.ratedMovie, "/api/shows/": w.hiddenShow, "/api/files/": w.hiddenFile, "/api/episodes/": w.hiddenEpisode}
	out := path
	for prefix, id := range hidden {
		if strings.HasPrefix(path, prefix+"{id}") {
			if missing {
				id = 999999
			}
			out = strings.Replace(out, "{id}", strconv.FormatInt(id, 10), 1)
		}
	}
	out = strings.ReplaceAll(out, "{number}", "1")
	out = strings.ReplaceAll(out, "{screen}", "home")
	if strings.HasPrefix(path, "/api/libraries/{id}") {
		out = strings.Replace(out, "{id}", strconv.FormatInt(w.movieLib, 10), 1)
	}
	return pathParam.ReplaceAllString(out, "1")
}

// aboutTitle reports whether a path names one title or file by id.
func aboutTitle(path string) bool {
	for _, p := range []string{"/api/movies/{id}", "/api/shows/{id}", "/api/files/{id}", "/api/episodes/{id}"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// extraReads are reads the spec walk can't make up: queries that name what
// is hidden, and media routes outside the spec.
func (w limitsWorld) extraReads() []string {
	return []string{
		"/api/search?q=" + leakMarker,
		"/api/search?q=zebra",
		"/api/requests/search?q=" + leakMarker,
		fmt.Sprintf("/api/movies?tmdbId=%d", w.hiddenTMDB),
		fmt.Sprintf("/api/shows?tmdbId=%d", w.hiddenShowTMDB),
		fmt.Sprintf("/api/libraries/%d/items", w.tvLib),
		fmt.Sprintf("/api/libraries/%d/items?sort=added", w.movieLib),
		fmt.Sprintf("/api/libraries/%d/movies", w.movieLib),
		fmt.Sprintf("/api/libraries/%d/shows", w.tvLib),
		fmt.Sprintf("/api/libraries/%d/files", w.tvLib),
		fmt.Sprintf("/api/libraries/%d/unmatched", w.movieLib),
		fmt.Sprintf("/api/libraries/%d/rows", w.tvLib),
		"/api/home?arranged=true",
		fmt.Sprintf("/api/requests/lookup?type=movie&tmdbId=%d", w.hiddenTMDB),
		limitsRowReads[0], limitsRowReads[1], limitsRowReads[2], limitsRowReads[3], limitsRowReads[4], limitsRowReads[5], limitsRowReads[6], limitsRowReads[7],
	}
}

// knownLeaks are reads that still give hidden titles away, while the routes
// are being changed one group at a time. Each is removed as its route is
// fixed; the test fails both for a leak not listed here and for a route
// listed here that no longer leaks, so the list stays true. It is empty
// before limits can be set from the web.
var knownLeaks = map[string]bool{}

// The leak test: a member with limits walks every read in the API's own
// description, and an admin seeing the server as them does the same, and
// no reply holds a hidden title's name, path or picture. A read about one
// hidden title or file answers as one that doesn't exist does. A route
// added later is covered without anyone remembering, unless it is left out
// by name in leakExempt with its reason.
func TestLimitsLeak(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	asMember := []string{viewAsHeader, strconv.FormatInt(w.memberID, 10)}
	leaked := map[string]bool{}
	check := func(who string, c *http.Client, header []string) {
		for _, op := range leakOps(t, srv.api) {
			id, path := op[0], op[1]
			got := doJSON(t, c, http.MethodGet, srv.URL+w.fillPath(path, false), "", nil, header...)
			body := strings.ToLower(string(got.Body))
			if strings.Contains(body, leakMarker) || strings.Contains(body, strings.ToLower(heatMarker)) {
				leaked[id] = true
				if !knownLeaks[id] {
					t.Errorf("%s: %s (GET %s) gives a hidden title away: %d %.300s", who, id, path, got.StatusCode, got.Body)
				}
				continue
			}
			if aboutTitle(path) && got.StatusCode < 300 {
				missing := doJSON(t, c, http.MethodGet, srv.URL+w.fillPath(path, true), "", nil, header...)
				if missing.StatusCode != got.StatusCode {
					leaked[id] = true
					if !knownLeaks[id] {
						t.Errorf("%s: %s (GET %s) answers %d for a hidden title and %d for one that doesn't exist", who, id, path, got.StatusCode, missing.StatusCode)
					}
				}
			}
		}
		for _, path := range append(w.extraReads(), w.titleReads()...) {
			got := doJSON(t, c, http.MethodGet, srv.URL+path, "", nil, header...)
			body := strings.ToLower(string(got.Body))
			if strings.Contains(body, leakMarker) || strings.Contains(body, strings.ToLower(heatMarker)) {
				leaked[path] = true
				if !knownLeaks[path] {
					t.Errorf("%s: GET %s gives a hidden title away: %d %.300s", who, path, got.StatusCode, got.Body)
				}
			}
		}
		// Media served outside the spec: a hidden file's stream, subtitles
		// and seek thumbnails are refused as a missing file's are.
		for _, suffix := range []string{"/stream", "/trickplay/index.json"} {
			hidden := doJSON(t, c, http.MethodGet, fmt.Sprintf("%s/api/files/%d%s", srv.URL, w.hiddenFile, suffix), "", nil, header...)
			missing := doJSON(t, c, http.MethodGet, fmt.Sprintf("%s/api/files/999999%s", srv.URL, suffix), "", nil, header...)
			key := "file" + suffix
			if hidden.StatusCode != missing.StatusCode {
				leaked[key] = true
				if !knownLeaks[key] {
					t.Errorf("%s: GET /api/files/{hidden}%s answers %d, and %d for a file that doesn't exist", who, suffix, hidden.StatusCode, missing.StatusCode)
				}
			}
		}
	}
	check("member", w.member, nil)
	check("admin seeing as the member", srv.client, asMember)
	for id := range knownLeaks {
		if !leaked[id] {
			t.Errorf("%s no longer leaks: take it out of knownLeaks", id)
		}
	}
	// The walk read something: the visible film is there.
	var home map[string]any
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/search?q=lantern", "", &home)
	if b, _ := json.Marshal(home); !strings.Contains(string(b), "Lantern Kite") {
		t.Errorf("search for the visible film found nothing: %s", b)
	}
}

func TestLimitsRoutes(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	base := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)

	var st UserLimitsState
	if r := doJSON(t, srv.client, http.MethodGet, base, "", &st); r.StatusCode != http.StatusOK {
		t.Fatalf("get: %d %s", r.StatusCode, r.Body)
	}
	if st.Limits == nil || st.Limits.RatingBand != "olderKids" || st.Limits.Version != 1 || st.Limits.SavedBy != "admin" {
		t.Fatalf("limits read back as %+v", st.Limits)
	}
	if st.Visible.Movies != 1 || st.Visible.Shows != 1 || st.Library.Movies != 3 || st.Library.Shows != 2 {
		t.Errorf("visible %+v of %+v, want 1 movie and 1 show of 3 and 2", st.Visible, st.Library)
	}
	if !slices.Equal(st.Limits.MovieRatings, []string{"G", "PG"}) {
		t.Errorf("Older kids allows movies %v", st.Limits.MovieRatings)
	}
	undecided := 0
	for _, f := range st.Folders {
		if f.Undecided {
			undecided++
		}
	}
	if undecided != 0 || st.UndecidedFolders != 0 {
		t.Errorf("the folders left unticked were decided on when the limits were saved: %d undecided (%d)", undecided, st.UndecidedFolders)
	}

	// A dry run says what each band would leave and changes nothing.
	var check LimitsCheck
	body := fmt.Sprintf(`{"allFolders":false,"folderIds":[%d,%d],"ratingBand":"teens","titles":[{"type":"movie","tmdbId":%d,"allow":false}]}`, w.kidsFolder, w.tvFolder, 9601)
	if r := doJSON(t, srv.client, http.MethodPost, base+"/check", body, &check); r.StatusCode != http.StatusOK {
		t.Fatalf("check: %d %s", r.StatusCode, r.Body)
	}
	if check.AfterFolders.Movies != 2 || check.Visible.Movies != 0 || len(check.Bands) != 4 || len(check.Qualities) != 5 {
		t.Errorf("check: after folders %+v, visible %+v, %d bands, %d qualities", check.AfterFolders, check.Visible, len(check.Bands), len(check.Qualities))
	}
	if check.Stops.ContinueWatching != 1 {
		t.Errorf("hiding the PG film would take it out of Continue watching; the R one is out already: check says %d", check.Stops.ContinueWatching)
	}
	// Limits that change nothing stop nothing, though an R film the
	// person can't see is in their Continue watching.
	var same LimitsCheck
	doJSON(t, srv.client, http.MethodPost, base+"/check", fmt.Sprintf(`{"allFolders":false,"folderIds":[%d,%d],"ratingBand":"olderKids","titles":[]}`, w.kidsFolder, w.tvFolder), &same)
	if same.Stops != (LimitStops{}) {
		t.Errorf("limits as they are would stop %+v", same.Stops)
	}
	if slices.ContainsFunc(check.Problems, func(p LimitProblem) bool { return p.Code == "nothingVisible" }) {
		t.Errorf("no movies and one show isn't nothing: %+v", check.Problems)
	}
	doJSON(t, srv.client, http.MethodGet, base, "", &st)
	if st.Limits.Version != 1 {
		t.Error("a check changed the limits")
	}

	// One title by name, from the title's own page.
	r := doJSON(t, srv.client, http.MethodPut, base+"/titles", fmt.Sprintf(`{"type":"movie","tmdbId":%d,"rule":"allow"}`, w.hiddenTMDB), &st)
	if r.StatusCode != http.StatusOK || st.Visible.Movies != 2 || len(st.Limits.Titles) != 1 || st.Limits.Titles[0].Title != "Zebrahidden Night" {
		t.Fatalf("allowing an R film by name: %d, visible %+v, titles %+v", r.StatusCode, st.Visible, st.Limits.Titles)
	}
	var viewers TitleViewersOutput
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/movies/%d/viewers", srv.URL, w.ratedMovie), "", &viewers.Body)
	reasons := map[string]string{}
	for _, v := range viewers.Body.Items {
		reasons[v.Name] = v.Reason
	}
	if reasons["admin"] != "admin" || reasons["limited"] != "allowedByName" {
		t.Errorf("who can watch the R film: %v", reasons)
	}
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/movies/%d/viewers", srv.URL, w.outMovie), "", &viewers.Body)
	for _, v := range viewers.Body.Items {
		if v.Name == "limited" && (v.CanWatch || v.Reason != "folders") {
			t.Errorf("a film outside the member's folders: %+v", v)
		}
	}

	// The Users list says it in a line.
	var users UserList
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/users", "", &users)
	for _, u := range users.Items {
		if u.ID == w.memberID && (u.Limits == nil || u.Limits.Movies != 2 || u.Limits.RatingBand != "olderKids" || u.Limits.UndecidedFolders != 0) {
			t.Errorf("the Users list's line: %+v", u.Limits)
		}
		if u.IsAdmin && u.Limits != nil {
			t.Error("an admin shows limits")
		}
	}

	// Admins can't be limited, and members can't read or set limits.
	if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/users/1/limits", `{"allFolders":true,"titles":[]}`, nil); r.StatusCode != http.StatusConflict {
		t.Errorf("limiting an admin: %d", r.StatusCode)
	}
	if r := doJSON(t, w.member, http.MethodGet, base, "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("a member reading limits: %d", r.StatusCode)
	}

	// Seeing as someone is for an admin's reads.
	as := []string{viewAsHeader, strconv.FormatInt(w.memberID, 10)}
	if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/me/preferences", `{}`, nil, as...); r.StatusCode != http.StatusForbidden {
		t.Errorf("a write while seeing as someone: %d", r.StatusCode)
	}
	if r := doJSON(t, w.member, http.MethodGet, srv.URL+"/api/home", "", nil, viewAsHeader, "1"); r.StatusCode != http.StatusForbidden {
		t.Errorf("a member seeing as the admin: %d", r.StatusCode)
	}
	if r := doJSON(t, srv.client, http.MethodGet, base, "", nil, as...); r.StatusCode != http.StatusForbidden {
		t.Errorf("admin settings while seeing as someone: %d", r.StatusCode)
	}

	// The highest quality reaches the apps.
	doJSON(t, srv.client, http.MethodPut, base, fmt.Sprintf(`{"allFolders":true,"maxQuality":"720p","titles":[],"version":%d}`, st.Limits.Version), nil)
	var me struct {
		MaxQuality string `json:"maxQuality"`
	}
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/auth/me", "", &me)
	if me.MaxQuality != "720p" {
		t.Errorf("auth/me's maxQuality %q, want 720p", me.MaxQuality)
	}

	// Removing gives everything back.
	if r := doJSON(t, srv.client, http.MethodDelete, base, "", nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("remove: %d", r.StatusCode)
	}
	st = UserLimitsState{}
	doJSON(t, srv.client, http.MethodGet, base, "", &st)
	if st.Limits != nil || st.Visible.Movies != 3 {
		t.Errorf("after removing: %+v, visible %+v", st.Limits, st.Visible)
	}
	me.MaxQuality = ""
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/auth/me", "", &me)
	if me.MaxQuality != "" {
		t.Error("the quality outlived the limits")
	}
}

// A person added with limits has them from their first moment.
func TestCreateUserWithLimits(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	var u Account
	r := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/users", `{"name":"kid","password":"synthetic-password","limits":{"allFolders":true,"ratingBand":"littleKids","hideUnrated":true,"titles":[]}}`, &u)
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	var st UserLimitsState
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/users/%d/limits", srv.URL, u.ID), "", &st)
	if st.Limits == nil || st.Limits.RatingBand != "littleKids" || !st.Limits.HideUnrated {
		t.Errorf("limits made with the account: %+v", st.Limits)
	}
	if r := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/users", `{"name":"boss","password":"synthetic-password","isAdmin":true,"limits":{"allFolders":true,"titles":[]}}`, nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an admin with limits: %d", r.StatusCode)
	}
	var n int
	if err := srv.conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM users WHERE name = 'boss'`).Scan(&n); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("the refused admin was made anyway")
	}
}

// A person with limits sees only the folders they can watch from in a
// library's reply, and no scan errors: a folder's name can say what's in it.
func TestLimitsLibraryFolders(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	var libs struct {
		Items []Library `json:"items"`
	}
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/libraries", "", &libs)
	for _, lib := range libs.Items {
		for _, f := range lib.Folders {
			if f.Path == "/m" {
				t.Errorf("library %s names /m, a folder the member can't watch from", lib.Name)
			}
		}
		if lib.ID == w.movieLib && (lib.Path != "/k" || len(lib.Folders) != 1) {
			t.Errorf("the movie library for the member: path %q, %d folders, want /k alone", lib.Path, len(lib.Folders))
		}
	}
	var admin Library
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/libraries/%d", srv.URL, w.movieLib), "", &admin)
	if admin.Path != "/m" || len(admin.Folders) != 2 {
		t.Errorf("the admin's movie library: path %q, %d folders", admin.Path, len(admin.Folders))
	}
}

// A film last played in a version above the person's quality resumes, from
// Continue watching, in a version they can play.
func TestLimitsContinueInAPlayableVersion(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	ctx := t.Context()
	res, err := srv.conn.ExecContext(ctx, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
		VALUES (1, '/k/Lantern Kite (2001) 2160p.mkv', 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', 2160, 3840, 'hevc', 'matroska', 5000, '2026-11-01T10:00:00.000Z', 'matched', ?)`, w.visibleMovie)
	if err != nil {
		t.Fatal(err)
	}
	uhd, _ := res.LastInsertId()
	if _, err := srv.conn.ExecContext(ctx, `UPDATE watch_state SET media_file_id = ? WHERE user_id = ? AND item_type = 'movie' AND item_id = ?`, uhd, w.memberID, w.visibleMovie); err != nil {
		t.Fatal(err)
	}
	var st UserLimitsState
	base := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	doJSON(t, srv.client, http.MethodGet, base, "", &st)
	body := fmt.Sprintf(`{"allFolders":false,"folderIds":[%d,%d],"ratingBand":"olderKids","maxQuality":"1080p","titles":[],"version":%d}`, w.kidsFolder, w.tvFolder, st.Limits.Version)
	if r := doJSON(t, srv.client, http.MethodPut, base, body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving: %d %s", r.StatusCode, r.Body)
	}
	var cw struct {
		Items []ContinueItem `json:"items"`
	}
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/watch/continue", "", &cw)
	found := false
	for _, it := range cw.Items {
		if it.MovieID != nil && *it.MovieID == w.visibleMovie {
			found = true
			if it.FileID != w.visibleFile {
				t.Errorf("Continue watching resumes file %d, want the 1080p version %d", it.FileID, w.visibleFile)
			}
		}
	}
	if !found {
		t.Errorf("the film left Continue watching: %+v", cw.Items)
	}
}

// A folder added after someone's folders were chosen stays undecided, and
// kept back, until an admin decides: saving another part of their limits
// with what was read back doesn't decide it, and saving the folders does.
func TestLimitsNewFolderStaysUndecided(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	base := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	read := func() UserLimitsState {
		t.Helper()
		var st UserLimitsState
		doJSON(t, srv.client, http.MethodGet, base, "", &st)
		return st
	}
	if st := read(); st.UndecidedFolders != 0 {
		t.Fatalf("right after choosing folders: %d undecided", st.UndecidedFolders)
	}
	res, err := srv.conn.ExecContext(t.Context(), `INSERT INTO library_folders (library_id, path, position) VALUES (1, '/docs', 2)`)
	if err != nil {
		t.Fatal(err)
	}
	added, _ := res.LastInsertId()
	st := read()
	if st.UndecidedFolders != 1 || !slices.Equal(st.Limits.UndecidedFolderIDs, []int64{added}) {
		t.Fatalf("a folder added later: %d undecided, ids %v", st.UndecidedFolders, st.Limits.UndecidedFolderIDs)
	}
	// Another part saved with what was read back.
	l := *st.Limits
	l.RatingBand = "teens"
	body, _ := json.Marshal(l)
	if r := doJSON(t, srv.client, http.MethodPut, base, string(body), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the rating: %d %s", r.StatusCode, r.Body)
	}
	if st = read(); st.UndecidedFolders != 1 {
		t.Errorf("saving the rating decided the new folder: %d undecided", st.UndecidedFolders)
	}
	// The folders saved: the new one is decided, unticked.
	l = *st.Limits
	l.UndecidedFolderIDs = []int64{}
	body, _ = json.Marshal(l)
	if r := doJSON(t, srv.client, http.MethodPut, base, string(body), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the folders: %d %s", r.StatusCode, r.Body)
	}
	st = read()
	if st.UndecidedFolders != 0 || slices.Contains(st.Limits.FolderIDs, added) {
		t.Errorf("after saving the folders: %d undecided, ticked %v", st.UndecidedFolders, st.Limits.FolderIDs)
	}
	// A folder that's gone can't be ticked.
	l = *st.Limits
	l.FolderIDs = append(l.FolderIDs, 999)
	body, _ = json.Marshal(l)
	if r := doJSON(t, srv.client, http.MethodPut, base, string(body), nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("ticking a folder that doesn't exist: %d %s", r.StatusCode, r.Body)
	}
}
