package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
)

// bulkEnv is listsEnv (movies 9001-9005, the admin partway through 9002)
// with a show of its own: a special, three episodes in season 1, and in
// season 2 two aired episodes and a third that hasn't aired and has no
// file.
type bulkEnv struct {
	*listsEnv
	show     int64
	special  int64
	s1, s2   []int64
	movieIDs map[int64]int64 // by TMDB id
}

func newBulkEnv(t *testing.T) *bulkEnv {
	t.Helper()
	e := &bulkEnv{listsEnv: newListsEnv(t, nil), movieIDs: map[int64]int64{}}
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := e.conn.ExecContext(t.Context(), q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	e.show = exec(`INSERT INTO shows (library_id, tmdb_id, title, year, status, genres) VALUES (?, 9201, 'Lighthouse', 2015, 'Returning Series', '[]')`, e.tv)
	episode := func(season, number int64, aired string, file bool) int64 {
		var seasonID int64
		if err := e.conn.QueryRowContext(t.Context(), `SELECT id FROM seasons WHERE show_id = ? AND number = ?`, e.show, season).Scan(&seasonID); errors.Is(err, sql.ErrNoRows) {
			seasonID = exec(`INSERT INTO seasons (show_id, number, episode_count) VALUES (?, ?, 3)`, e.show, season)
		} else if err != nil {
			t.Fatal(err)
		}
		ep := exec(`INSERT INTO episodes (season_id, show_id, number, title, air_date) VALUES (?, ?, ?, ?, ?)`, seasonID, e.show, number, fmt.Sprintf("S%dE%d", season, number), aired)
		if file {
			f := exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, added_at, match_status)
				VALUES (?, ?, 500, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}', 720, '2021-01-01T10:00:00.000Z', 'matched')`,
				e.tv, fmt.Sprintf("/t/Lighthouse/S%02dE%02d.mkv", season, number))
			exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, ep, f)
		}
		return ep
	}
	e.special = episode(0, 1, "2016-12-24", true)
	for n := int64(1); n <= 3; n++ {
		e.s1 = append(e.s1, episode(1, n, fmt.Sprintf("2015-01-0%d", n), true))
	}
	e.s2 = append(e.s2, episode(2, 1, "2016-01-01", true), episode(2, 2, "2016-01-08", false), episode(2, 3, "", false))
	rows, err := e.conn.QueryContext(t.Context(), `SELECT tmdb_id, id FROM movies`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var tmdb, id int64
		if err := rows.Scan(&tmdb, &id); err != nil {
			t.Fatal(err)
		}
		e.movieIDs[tmdb] = id
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *bulkEnv) state(user int64, itemType string, id int64) *db.WatchState {
	e.t.Helper()
	w, err := e.q.GetWatchState(e.t.Context(), db.GetWatchStateParams{UserID: user, ItemType: itemType, ItemID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return &w
}

// sendToPlex links the admin to a Plex person with sending on.
func (e *bulkEnv) sendToPlex() {
	e.t.Helper()
	res, err := e.conn.ExecContext(e.t.Context(), `INSERT INTO plex_connections (machine_identifier, origin, owner_plex_id) VALUES ('fictional-1', 'http://plex.test', 701)`)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := e.conn.ExecContext(e.t.Context(), `INSERT INTO plex_user_links (connection_id, plex_user_id, kind, user_id, send_watched) VALUES (?, 702, 'account', 1, 1)`, id); err != nil {
		e.t.Fatal(err)
	}
}

// waitingSends are the admin's marks waiting to go to Plex, as type/id.
func (e *bulkEnv) waitingSends() []string {
	e.t.Helper()
	rows, err := e.conn.QueryContext(e.t.Context(), `SELECT item_type, item_id FROM plex_send_queue WHERE user_id = 1 AND status = 'waiting' ORDER BY item_type, item_id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var typ string
		var id int64
		if err := rows.Scan(&typ, &id); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s/%d", typ, id))
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func idsJSON(ids ...int64) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = fmt.Sprint(id)
	}
	return "[" + strings.Join(s, ",") + "]"
}

// watchChanges are the watch.changed events the bus has for the admin
// since ch was subscribed.
func watchChanges(ch <-chan events.Event) []WatchChanged {
	var out []WatchChanged
	for {
		select {
		case ev := <-ch:
			if ev.Type == "watch.changed" {
				out = append(out, ev.Data.(WatchChanged))
			}
		default:
			return out
		}
	}
}

// Movies and a show marked in one call: one revision for all of it, one
// event an item type, a send to Plex for each item it turned watched, and
// the show's episodes as marking the show takes them.
func TestBulkMarkIsOneChange(t *testing.T) {
	t.Parallel()
	e := newBulkEnv(t)
	m1, m2 := e.movieIDs[9001], e.movieIDs[9003]
	if res := e.admin(http.MethodPost, fmt.Sprintf("/api/watch/movie/%d/watched", m2), "", nil); res.StatusCode != http.StatusNoContent {
		t.Fatal(res.StatusCode)
	}
	e.sendToPlex()
	ch, stop := e.bus.Subscribe()
	defer stop()
	var got BulkWatchResult
	body := fmt.Sprintf(`{"action":"watched","movies":%s,"shows":[%d]}`, idsJSON(m1, m2), e.show)
	if res := e.admin(http.MethodPost, "/api/watch/bulk", body, &got); res.StatusCode != http.StatusOK {
		t.Fatalf("bulk -> %d %s", res.StatusCode, res.Body)
	}
	// The special, season 1 and season 2's two aired episodes; the third
	// hasn't aired and has no file.
	marked := append([]int64{e.special}, append(slices.Clone(e.s1), e.s2[:2]...)...)
	if got.Movies != 2 || got.Shows != 1 || got.Episodes != len(marked) || got.Changed != 1+len(marked) || got.Skipped != 0 || got.Undo == "" || got.UndoUntil == nil {
		t.Fatalf("reply = %+v", got)
	}
	changes := watchChanges(ch)
	if len(changes) != 2 || changes[0].ItemType != "movie" || changes[1].ItemType != "episode" {
		t.Fatalf("events = %+v, want one for movies and one for episodes", changes)
	}
	revisions := map[int64]bool{}
	items := [][2]any{{"movie", m1}, {"movie", m2}}
	for _, id := range marked {
		items = append(items, [2]any{"episode", id})
	}
	for _, it := range items {
		typ, id := it[0].(string), it[1].(int64)
		if w := e.state(1, typ, id); w == nil || w.Completed != 1 {
			t.Errorf("%s %d not watched: %+v", typ, id, w)
		}
		g, err := e.q.GetWatchGuard(t.Context(), db.GetWatchGuardParams{UserID: 1, ItemType: typ, ItemID: id})
		if err != nil {
			t.Fatalf("%s %d: %v", typ, id, err)
		}
		revisions[g.Revision] = true
	}
	if len(revisions) != 1 {
		t.Errorf("guards carry revisions %v, want the change's one", revisions)
	}
	if w := e.state(1, "episode", e.s2[2]); w != nil {
		t.Errorf("an unaired episode with no file was marked: %+v", w)
	}
	want := []string{fmt.Sprintf("movie/%d", m1)}
	for _, id := range marked {
		want = append(want, fmt.Sprintf("episode/%d", id))
	}
	slices.Sort(want)
	sends := e.waitingSends()
	slices.Sort(sends)
	if !slices.Equal(sends, want) {
		t.Errorf("sends to Plex = %v, want %v (none for a movie already watched)", sends, want)
	}

	// Undo puts every row back and drops the sends before they go.
	var undone UndoResult
	if res := e.admin(http.MethodPost, "/api/watch/bulk/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), &undone); res.StatusCode != http.StatusOK {
		t.Fatalf("undo -> %d %s", res.StatusCode, res.Body)
	}
	if undone.Restored != 2+len(marked) || undone.Kept != 0 {
		t.Errorf("undo = %+v", undone)
	}
	if w := e.state(1, "movie", m1); w != nil {
		t.Errorf("movie still marked after undo: %+v", w)
	}
	if w := e.state(1, "movie", m2); w == nil || w.Completed != 1 {
		t.Errorf("a movie watched before lost its mark: %+v", w)
	}
	if sends := e.waitingSends(); len(sends) != 0 {
		t.Errorf("sends left after undo: %v", sends)
	}
	// It is good once.
	res := e.admin(http.MethodPost, "/api/watch/bulk/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), nil)
	if res.StatusCode != http.StatusGone || !strings.Contains(string(res.Body), "undo-expired") {
		t.Errorf("second undo -> %d %s", res.StatusCode, res.Body)
	}
}

// Undo puts back a place partway through exactly, and leaves a row that
// changed after the mark as it is now.
func TestBulkUndoRestoresExactlyWhatWasThere(t *testing.T) {
	t.Parallel()
	e := newBulkEnv(t)
	partway, other := e.movieIDs[9002], e.movieIDs[9005]
	before := e.state(1, "movie", partway)
	if before == nil || before.PositionMs == 0 || before.Completed != 0 {
		t.Fatalf("fixture: %+v", before)
	}
	var got BulkWatchResult
	e.admin(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"watched","movies":%s}`, idsJSON(partway, other)), &got)
	if got.Changed != 2 {
		t.Fatalf("reply = %+v", got)
	}
	// Played on another device since: that one stays as it is now.
	if res := e.admin(http.MethodDelete, fmt.Sprintf("/api/watch/movie/%d/watched", other), "", nil); res.StatusCode != http.StatusNoContent {
		t.Fatal(res.StatusCode)
	}
	if res := e.admin(http.MethodPost, fmt.Sprintf("/api/watch/movie/%d/watched", other), "", nil); res.StatusCode != http.StatusNoContent {
		t.Fatal(res.StatusCode)
	}
	var undone UndoResult
	e.admin(http.MethodPost, "/api/watch/bulk/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), &undone)
	if undone.Restored != 1 || undone.Kept != 1 {
		t.Errorf("undo = %+v", undone)
	}
	after := e.state(1, "movie", partway)
	if after == nil || after.PositionMs != before.PositionMs || after.DurationMs != before.DurationMs || after.Completed != before.Completed ||
		after.UpdatedAt != before.UpdatedAt || after.MediaFileID == nil || *after.MediaFileID != *before.MediaFileID || after.HiddenAt != nil {
		t.Errorf("after undo = %+v, want %+v", after, before)
	}
	if w := e.state(1, "movie", other); w == nil || w.Completed != 1 {
		t.Errorf("the row changed since was undone: %+v", w)
	}
}

// Mark watched up to here: the episode and every aired one before it in
// numbered seasons, earlier seasons included, specials left out. A preview
// counts and changes nothing.
func TestBulkMarkThrough(t *testing.T) {
	t.Parallel()
	e := newBulkEnv(t)
	var preview BulkWatchResult
	body := fmt.Sprintf(`{"action":"watched","through":%d,"preview":true}`, e.s2[1])
	e.admin(http.MethodPost, "/api/watch/bulk", body, &preview)
	if preview.Episodes != 5 || preview.Changed != 0 || preview.Undo != "" {
		t.Fatalf("preview = %+v", preview)
	}
	if w := e.state(1, "episode", e.s1[0]); w != nil {
		t.Fatalf("preview marked: %+v", w)
	}
	var got BulkWatchResult
	e.admin(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"watched","through":%d}`, e.s2[1]), &got)
	if got.Episodes != 5 || got.Changed != 5 {
		t.Fatalf("reply = %+v", got)
	}
	for _, id := range append(slices.Clone(e.s1), e.s2[:2]...) {
		if w := e.state(1, "episode", id); w == nil || w.Completed != 1 {
			t.Errorf("episode %d not marked", id)
		}
	}
	for _, id := range []int64{e.special, e.s2[2]} {
		if w := e.state(1, "episode", id); w != nil {
			t.Errorf("episode %d marked: %+v", id, w)
		}
	}
	// A special marks only itself.
	e.admin(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"watched","through":%d}`, e.special), &got)
	if got.Episodes != 1 {
		t.Errorf("special = %+v", got)
	}
	// through goes alone.
	if res := e.admin(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"watched","through":%d,"movies":[1]}`, e.special), nil); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("through with a list -> %d", res.StatusCode)
	}
}

// What a person can't see is skipped without saying it exists, and nothing
// is written for it; neither is anything for an id that isn't here.
func TestBulkSkipsWhatThePersonCantSee(t *testing.T) {
	t.Parallel()
	e := newBulkEnv(t)
	hidden, seen := e.movieIDs[9001], e.movieIDs[9003]
	if res := e.admin(http.MethodPut, fmt.Sprintf("/api/users/%d/limits/titles", e.memberID), `{"type":"movie","tmdbId":9001,"rule":"hide"}`, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("hide -> %d %s", res.StatusCode, res.Body)
	}
	var got BulkWatchResult
	res := e.asMember(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"watched","movies":%s,"shows":[%d]}`, idsJSON(hidden, seen, 999999, seen), 999998), &got)
	if res.StatusCode != http.StatusOK || got.Movies != 1 || got.Shows != 0 || got.Skipped != 4 {
		t.Fatalf("bulk -> %d %+v %s", res.StatusCode, got, res.Body)
	}
	if w := e.state(e.memberID, "movie", hidden); w != nil {
		t.Errorf("a hidden movie was marked: %+v", w)
	}
	if w := e.state(e.memberID, "movie", seen); w == nil || w.Completed != 1 {
		t.Errorf("a movie they see wasn't marked: %+v", w)
	}
	// Another person's undo is too late for this one.
	if res := e.admin(http.MethodPost, "/api/watch/bulk/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), nil); res.StatusCode != http.StatusGone {
		t.Errorf("someone else's undo -> %d", res.StatusCode)
	}
	// More than a selection holds is refused whole.
	many := make([]int64, maxSelection+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	res = e.asMember(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"watched","episodes":%s}`, idsJSON(many...)), nil)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(res.Body), "selection-too-large") {
		t.Errorf("too many -> %d %s", res.StatusCode, res.Body)
	}
}

// Taking several off Continue watching keeps their places, and Undo puts
// them back on.
func TestBulkHideAndUndo(t *testing.T) {
	t.Parallel()
	e := newBulkEnv(t)
	partway := e.movieIDs[9002]
	var got BulkWatchResult
	e.admin(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"hide","movies":%s,"shows":[%d]}`, idsJSON(partway, e.movieIDs[9005]), e.show), &got)
	if got.Movies != 2 || got.Changed != 1 || got.Skipped != 1 || got.Undo == "" {
		t.Fatalf("hide = %+v", got)
	}
	w := e.state(1, "movie", partway)
	if w == nil || w.HiddenAt == nil || w.PositionMs == 0 {
		t.Fatalf("after hide = %+v", w)
	}
	e.admin(http.MethodPost, "/api/watch/bulk/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), nil)
	if w := e.state(1, "movie", partway); w == nil || w.HiddenAt != nil {
		t.Errorf("after undo = %+v", w)
	}
}

// A title the person finishes leaves a watchlist that removes what is
// watched, and Undo puts it back where it was.
func TestBulkUndoPutsBackWatchlistEntries(t *testing.T) {
	t.Parallel()
	e := newBulkEnv(t)
	var w Watchlist
	e.admin(http.MethodPost, "/api/me/watchlists", `{"name":"Watchlist"}`, &w)
	e.admin(http.MethodPut, fmt.Sprintf("/api/me/watchlists/%d/titles/movie/9001", w.ID), "", nil)
	e.admin(http.MethodPut, fmt.Sprintf("/api/me/watchlists/%d/titles/movie/9003", w.ID), "", nil)
	// Saved a moment ago: a mark now comes after it.
	time.Sleep(5 * time.Millisecond)
	var got BulkWatchResult
	e.admin(http.MethodPost, "/api/watch/bulk", fmt.Sprintf(`{"action":"watched","movies":%s}`, idsJSON(e.movieIDs[9001])), &got)
	titles := func() []int64 {
		var page MediaListEntries
		e.admin(http.MethodGet, fmt.Sprintf("/api/lists/%d/entries?limit=250", w.ID), "", &page)
		var out []int64
		for _, it := range page.Items {
			out = append(out, it.TMDBID)
		}
		return out
	}
	if got := titles(); !slices.Equal(got, []int64{9003}) {
		t.Fatalf("after the mark the watchlist holds %v", got)
	}
	e.admin(http.MethodPost, "/api/watch/bulk/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), nil)
	if got := titles(); !slices.Equal(got, []int64{9003, 9001}) {
		t.Errorf("after undo the watchlist holds %v", got)
	}
}

// Several titles saved to a watchlist go on in the order sent, the rest
// once it is full counted, and Undo takes them off; several taken off go
// back at their places.
func TestBulkWatchlist(t *testing.T) {
	t.Parallel()
	e := newWatchlistsEnv(t)
	w := e.watchlist("Weekend", "movie/9001")
	var got WatchlistBulkResult
	body := `{"action":"add","titles":[{"mediaType":"movie","tmdbId":9003},{"mediaType":"tv","tmdbId":9101},{"mediaType":"movie","tmdbId":9001},{"mediaType":"movie","tmdbId":9003},{"mediaType":"movie","tmdbId":424242}]}`
	if res := e.admin(http.MethodPost, fmt.Sprintf("/api/me/watchlists/%d/titles/bulk", w.ID), body, &got); res.StatusCode != http.StatusOK {
		t.Fatalf("add -> %d %s", res.StatusCode, res.Body)
	}
	if got.Changed != 2 || got.Already != 1 || got.Skipped != 2 || got.DidNotFit != 0 || got.Watchlist.Titles != 3 || got.Undo == "" {
		t.Fatalf("add = %+v", got)
	}
	order := func() []int64 {
		var page MediaListEntries
		e.admin(http.MethodGet, fmt.Sprintf("/api/lists/%d/entries?limit=250", w.ID), "", &page)
		var out []int64
		for _, it := range page.Items {
			out = append(out, it.TMDBID)
		}
		return out
	}
	if got := order(); !slices.Equal(got, []int64{9003, 9101, 9001}) {
		t.Errorf("order = %v, want the two sent, in the order sent, before what was there", got)
	}
	var undone UndoResult
	e.admin(http.MethodPost, "/api/me/watchlists/titles/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), &undone)
	if undone.Restored != 2 || !slices.Equal(order(), []int64{9001}) {
		t.Errorf("undo = %+v, order %v", undone, order())
	}
	// A watch token isn't a watchlist's.
	if res := e.admin(http.MethodPost, "/api/watch/bulk/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), nil); res.StatusCode != http.StatusGone {
		t.Errorf("watchlist token at the watch undo -> %d", res.StatusCode)
	}

	// Taken off, then put back where they were.
	e.admin(http.MethodPost, fmt.Sprintf("/api/me/watchlists/%d/titles/bulk", w.ID), `{"action":"add","titles":[{"mediaType":"movie","tmdbId":9003},{"mediaType":"movie","tmdbId":9004}]}`, &got)
	before := order()
	e.admin(http.MethodPost, fmt.Sprintf("/api/me/watchlists/%d/titles/bulk", w.ID), `{"action":"remove","titles":[{"mediaType":"movie","tmdbId":9001},{"mediaType":"movie","tmdbId":9004},{"mediaType":"tv","tmdbId":9102}]}`, &got)
	if got.Changed != 2 || got.Already != 1 || !slices.Equal(order(), []int64{9003}) {
		t.Fatalf("remove = %+v, order %v", got, order())
	}
	e.admin(http.MethodPost, "/api/me/watchlists/titles/undo", fmt.Sprintf(`{"undo":%q}`, got.Undo), &undone)
	if undone.Restored != 2 || !slices.Equal(order(), before) {
		t.Errorf("undo = %+v, order %v, want %v", undone, order(), before)
	}

	// Full: what comes after the 500th is counted and left off.
	if _, err := e.conn.ExecContext(t.Context(), `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO media_list_entries (list_id, rank, media_type, tmdb_id, title, added_at)
		SELECT ?, 100000 + i, 'movie', 500000 + i, 'Filler', '2020-01-01T00:00:00.000Z' FROM n`, 499-len(before), w.ID); err != nil {
		t.Fatal(err)
	}
	e.admin(http.MethodPost, fmt.Sprintf("/api/me/watchlists/%d/titles/bulk", w.ID), `{"action":"add","titles":[{"mediaType":"movie","tmdbId":9002},{"mediaType":"movie","tmdbId":9005},{"mediaType":"tv","tmdbId":9103}]}`, &got)
	if got.Changed != 1 || got.DidNotFit != 2 || got.Watchlist.Titles != 500 {
		t.Errorf("full = %+v", got)
	}
	// Someone else's watchlist isn't found.
	if res := e.asRobin(http.MethodPost, fmt.Sprintf("/api/me/watchlists/%d/titles/bulk", w.ID), `{"action":"add","titles":[]}`, nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("robin -> %d", res.StatusCode)
	}
}

// Several titles' rules for a person are saved together, by admins only.
func TestSetUserLimitTitles(t *testing.T) {
	t.Parallel()
	e := newBulkEnv(t)
	var st UserLimitsState
	body := `{"titles":[{"type":"movie","tmdbId":9001,"rule":"hide"},{"type":"show","tmdbId":9201,"rule":"hide"},{"type":"movie","tmdbId":9002,"rule":"allow"}]}`
	if res := e.admin(http.MethodPut, fmt.Sprintf("/api/users/%d/limits/titles/bulk", e.memberID), body, &st); res.StatusCode != http.StatusOK {
		t.Fatalf("set -> %d %s", res.StatusCode, res.Body)
	}
	if st.Limits == nil || len(st.Limits.Titles) != 3 || st.Limits.Version != 1 {
		t.Fatalf("limits = %+v", st.Limits)
	}
	// What they hide is gone for the member at once.
	if res := e.asMember(http.MethodGet, fmt.Sprintf("/api/movies/%d", e.movieIDs[9001]), "", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("hidden movie -> %d", res.StatusCode)
	}
	body = `{"titles":[{"type":"movie","tmdbId":9001,"rule":"clear"},{"type":"show","tmdbId":9201,"rule":"clear"}]}`
	e.admin(http.MethodPut, fmt.Sprintf("/api/users/%d/limits/titles/bulk", e.memberID), body, &st)
	if st.Limits == nil || len(st.Limits.Titles) != 1 || st.Limits.Version != 2 {
		t.Errorf("after clearing = %+v", st.Limits)
	}
	if res := e.asMember(http.MethodPut, fmt.Sprintf("/api/users/%d/limits/titles/bulk", e.memberID), body, nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("member -> %d", res.StatusCode)
	}
	if res := e.admin(http.MethodPut, "/api/users/1/limits/titles/bulk", body, nil); res.StatusCode != http.StatusConflict {
		t.Errorf("admin limited -> %d", res.StatusCode)
	}
}
