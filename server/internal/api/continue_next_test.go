package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
)

// nextUpWorld is a TV library with one show, Harbor Lights, for Continue
// watching's next episodes. Episodes are added one at a time, each with a
// present 1080p file of 42 minutes found a month ago unless a test says
// otherwise, so nothing is New by accident.
type nextUpWorld struct {
	t      *testing.T
	srv    *testEnv
	lib    int64
	userID int64
	shows  map[string]*nextUpShow
}

type nextUpShow struct {
	id, tmdb int64
	title    string
	seasons  map[int64]int64
	eps      map[[2]int64]int64 // (season, number): episode
	files    map[[2]int64]int64 // (season, number): its newest file
}

const nextUpEpisodeMs = 42 * 60_000

func newNextUpWorld(t *testing.T) *nextUpWorld {
	t.Helper()
	srv := newTestServer(t)
	w := &nextUpWorld{t: t, srv: srv, shows: map[string]*nextUpShow{}}
	w.lib = w.exec(`INSERT INTO libraries (type, name, path) VALUES ('tv', 'TV Shows', '/t')`)
	if err := srv.conn.QueryRowContext(t.Context(), `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&w.userID); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *nextUpWorld) exec(q string, args ...any) int64 {
	w.t.Helper()
	res, err := w.srv.conn.ExecContext(w.t.Context(), q, args...)
	if err != nil {
		w.t.Fatal(q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

// show is the show of that title, added the first time it is named.
func (w *nextUpWorld) show(title string) *nextUpShow {
	if s, ok := w.shows[title]; ok {
		return s
	}
	s := &nextUpShow{title: title, tmdb: int64(5000 + len(w.shows)), seasons: map[int64]int64{}, eps: map[[2]int64]int64{}, files: map[[2]int64]int64{}}
	s.id = w.exec(`INSERT INTO shows (library_id, tmdb_id, title, genres, poster_path, backdrop_path, content_rating, credits)
		VALUES (?, ?, ?, '[]', '/poster.jpg', '/backdrop.jpg', 'TV-14', '{}')`, w.lib, s.tmdb, title)
	w.shows[title] = s
	return s
}

// harbor is the show most tests use.
func (w *nextUpWorld) harbor() *nextUpShow { return w.show("Harbor Lights") }

// episode adds S<season>E<number> of s with no file.
func (w *nextUpWorld) episode(s *nextUpShow, season, number int64) int64 {
	w.t.Helper()
	k := [2]int64{season, number}
	if id, ok := s.eps[k]; ok {
		return id
	}
	sid, ok := s.seasons[season]
	if !ok {
		sid = w.exec(`INSERT INTO seasons (show_id, number, name) VALUES (?, ?, ?)`, s.id, season, fmt.Sprintf("Season %d", season))
		s.seasons[season] = sid
	}
	s.eps[k] = w.exec(`INSERT INTO episodes (season_id, show_id, number, title, still_path, runtime_min) VALUES (?, ?, ?, ?, '/still.jpg', 44)`,
		sid, s.id, number, fmt.Sprintf("Episode %d", number))
	return s.eps[k]
}

// present adds episodes of s, each with a 1080p file found a month ago.
func (w *nextUpWorld) present(s *nextUpShow, season int64, numbers ...int64) {
	w.t.Helper()
	for _, n := range numbers {
		w.version(s, season, n, 1080, time.Now().AddDate(0, -1, 0))
	}
}

// version adds a file of S<season>E<number> at this height, found at
// added.
func (w *nextUpWorld) version(s *nextUpShow, season, number, height int64, added time.Time) int64 {
	w.t.Helper()
	ep := w.episode(s, season, number)
	f := w.exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, probe, height, width, video_codec, container, duration_ms, added_at, match_status)
		VALUES (?, ?, 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}',
		'{"container":"matroska","durationMs":2520000,"video":[{"codec":"h264","width":1920,"height":1080}],"audio":[],"subtitles":[]}',
		?, 1920, 'h264', 'matroska', ?, ?, 'matched')`,
		w.lib, fmt.Sprintf("/t/%s/S%02dE%02d.%dp.mkv", s.title, season, number, height), height, nextUpEpisodeMs, db.FormatTime(added))
	w.exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, ep, f)
	s.files[[2]int64{season, number}] = f
	return f
}

// finish plays S<season>E<number> of s to its end, as a player reports it.
func (w *nextUpWorld) finish(s *nextUpShow, season, number int64) {
	w.t.Helper()
	w.progress(s, season, number, nextUpEpisodeMs)
}

// progress reports a position in S<season>E<number>'s file.
func (w *nextUpWorld) progress(s *nextUpShow, season, number, positionMs int64) {
	w.t.Helper()
	body := fmt.Sprintf(`{"positionMs":%d,"durationMs":%d}`, positionMs, nextUpEpisodeMs)
	url := fmt.Sprintf("%s/api/files/%d/progress", w.srv.URL, s.files[[2]int64{season, number}])
	if r := doJSON(w.t, w.srv.client, http.MethodPut, url, body, nil); r.StatusCode != http.StatusOK {
		w.t.Fatalf("progress on S%dE%d: %d %s", season, number, r.StatusCode, r.Body)
	}
}

// imported marks S<season>E<number> watched by an import, as Plex sync
// does: now, owned by the import.
func (w *nextUpWorld) imported(s *nextUpShow, season, number int64) {
	w.t.Helper()
	ep := w.episode(s, season, number)
	w.exec(`INSERT INTO watch_state (user_id, item_type, item_id, position_ms, completed) VALUES (?, 'episode', ?, 0, 1)`, w.userID, ep)
	w.exec(`INSERT INTO watch_guards (user_id, item_type, item_id, owner, revision, import_run) VALUES (?, 'episode', ?, 'import', 1, 1)`, w.userID, ep)
}

// at moves the person's state on S<season>E<number> to t, as if it had
// been saved then.
func (w *nextUpWorld) at(s *nextUpShow, season, number int64, t time.Time) {
	w.t.Helper()
	w.exec(`UPDATE watch_state SET updated_at = ? WHERE user_id = ? AND item_type = 'episode' AND item_id = ?`, db.FormatTime(t), w.userID, s.eps[[2]int64{season, number}])
}

// arrive records S<season>E<number>'s arrival at t; quiet for an old file
// found.
func (w *nextUpWorld) arrive(s *nextUpShow, season, number int64, t time.Time, quiet bool) {
	w.t.Helper()
	w.exec(`INSERT INTO episode_arrivals (tmdb_id, season, number, episode_id, arrived_at, quiet) VALUES (?, ?, ?, ?, ?, ?)`,
		s.tmdb, season, number, s.eps[[2]int64{season, number}], db.FormatTime(t), db.BoolInt(quiet))
}

// cards is Continue watching as an app that asks for next episodes reads it.
func (w *nextUpWorld) cards() []ContinueItem {
	w.t.Helper()
	return continueList(w.t, w.srv.client, w.srv.URL+"/api/watch/continue?nextUp=true")
}

func continueList(t *testing.T, c *http.Client, url string) []ContinueItem {
	t.Helper()
	var list ContinueList
	if r := doJSON(t, c, http.MethodGet, url, "", &list); r.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d %s", url, r.StatusCode, r.Body)
	}
	return list.Items
}

// card is s's card on Continue watching, if any; there is never more than
// one.
func (w *nextUpWorld) card(s *nextUpShow) (ContinueItem, bool) {
	w.t.Helper()
	var out []ContinueItem
	for _, it := range w.cards() {
		if it.ShowID != nil && *it.ShowID == s.id {
			out = append(out, it)
		}
	}
	if len(out) > 1 {
		w.t.Errorf("%s has %d cards: %+v", s.title, len(out), out)
	}
	if len(out) == 0 {
		return ContinueItem{}, false
	}
	return out[0], true
}

// playNext is the episode the show page's Play next names, "" for none.
func (w *nextUpWorld) playNext(s *nextUpShow) string {
	w.t.Helper()
	var got ShowDetail
	if r := doJSON(w.t, w.srv.client, http.MethodGet, fmt.Sprintf("%s/api/shows/%d", w.srv.URL, s.id), "", &got); r.StatusCode != http.StatusOK {
		w.t.Fatalf("show: %d", r.StatusCode)
	}
	if got.NextEpisode == nil {
		return ""
	}
	return fmt.Sprintf("S%dE%d", got.NextEpisode.SeasonNumber, got.NextEpisode.EpisodeNumber)
}

func cardCode(it ContinueItem) string {
	kind := "next"
	if !it.Next {
		kind = "resume"
	}
	return fmt.Sprintf("%s S%dE%d", kind, it.SeasonNumber, it.EpisodeNumber)
}

// Which episode Continue watching offers next, for what a person does, and
// that the show page's Play next names the same one.
func TestContinueWatchingNextEpisode(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		name  string
		setup func(w *nextUpWorld, s *nextUpShow)
		want  string // "next S3E4", "resume S3E2", or "" for no card
		page  string // the show page's Play next, when it isn't the card's
	}{
		{"finishing S3 E3 with E4 here offers E4", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 3, 1, 2, 3, 4, 5)
			w.finish(s, 3, 3)
		}, "next S3E4", ""},
		{"after a finale, the next season's first episode", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 3, 9, 10)
			w.present(s, 4, 1)
			w.finish(s, 3, 10)
		}, "next S4E1", ""},
		{"after a finale with the next season not here, nothing", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 3, 9, 10)
			w.episode(s, 4, 1)
			w.finish(s, 3, 10)
		}, "", "S3E9"},
		{"a skipped episode is not offered", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3, 4, 5, 6)
			w.finish(s, 1, 1)
			w.finish(s, 1, 2)
			w.finish(s, 1, 5)
		}, "next S1E6", ""},
		{"skipped and then finished to the end, nothing; the page starts at the skipped one", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3, 4)
			w.finish(s, 1, 1)
			w.finish(s, 1, 2)
			w.finish(s, 1, 4)
		}, "", "S1E3"},
		{"rewatching an early episode doesn't pull it back", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2)
			w.present(s, 3, 3, 4)
			w.finish(s, 3, 3)
			w.finish(s, 1, 2)
		}, "next S3E4", ""},
		{"a missing episode is skipped", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 2, 3, 5)
			w.episode(s, 2, 4)
			w.finish(s, 2, 3)
		}, "next S2E5", ""},
		{"a special changes nothing and is never offered", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 0, 1, 2)
			w.present(s, 1, 1, 2, 3)
			w.finish(s, 1, 2)
			w.finish(s, 0, 1)
		}, "next S1E3", ""},
		{"a file holding two episodes finishes both", func(w *nextUpWorld, s *nextUpShow) {
			f := w.version(s, 1, 1, 1080, now.AddDate(0, -1, 0))
			w.exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, w.episode(s, 1, 2), f)
			w.present(s, 1, 3)
			w.finish(s, 1, 1)
		}, "next S1E3", ""},
		{"an episode in progress is the show's one card", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3, 4)
			w.progress(s, 1, 2, 600_000)
			w.finish(s, 1, 3)
		}, "resume S1E2", ""},
		{"the window's last day still counts", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2)
			w.finish(s, 1, 1)
			w.at(s, 1, 1, now.Add(-nextUpWindow+24*time.Hour))
		}, "next S1E2", ""},
		{"past the window, nothing; the page still offers it", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2)
			w.finish(s, 1, 1)
			w.at(s, 1, 1, now.Add(-nextUpWindow-24*time.Hour))
		}, "", "S1E2"},
		{"a new season's first episode comes back a year on", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2)
			w.finish(s, 1, 2)
			w.at(s, 1, 2, now.AddDate(-1, 0, 0))
			w.present(s, 2, 1)
			w.arrive(s, 2, 1, now.Add(-time.Hour), false)
		}, "next S2E1", ""},
		{"a premiere found quietly, as an old file, doesn't", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2)
			w.finish(s, 1, 2)
			w.at(s, 1, 2, now.AddDate(-1, 0, 0))
			w.present(s, 2, 1)
			w.arrive(s, 2, 1, now.Add(-time.Hour), true)
		}, "", "S2E1"},
		{"a regular episode arriving past the window doesn't", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3)
			w.finish(s, 1, 2)
			w.at(s, 1, 2, now.AddDate(-1, 0, 0))
			w.arrive(s, 1, 3, now.Add(-time.Hour), false)
		}, "", "S1E3"},
		{"imports start nothing", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3, 4)
			w.imported(s, 1, 1)
			w.imported(s, 1, 2)
		}, "", "S1E3"},
		{"a play after imports goes on from the furthest", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3, 4)
			w.imported(s, 1, 1)
			w.imported(s, 1, 2)
			w.finish(s, 1, 3)
		}, "next S1E4", ""},
		{"marking a season watched starts at the next one", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2)
			w.present(s, 2, 1, 2)
			url := fmt.Sprintf("%s/api/shows/%d/seasons/1/watched", w.srv.URL, s.id)
			if r := doJSON(w.t, w.srv.client, http.MethodPost, url, "", nil); r.StatusCode != http.StatusNoContent {
				w.t.Fatalf("mark season: %d", r.StatusCode)
			}
		}, "next S2E1", ""},
		{"a finished episode played again is a Resume card", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3)
			w.finish(s, 1, 1)
			w.finish(s, 1, 2)
			w.progress(s, 1, 1, 300_000)
		}, "resume S1E1", ""},
		{"and finished again, the next is as before", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2, 3)
			w.finish(s, 1, 1)
			w.finish(s, 1, 2)
			w.progress(s, 1, 1, 300_000)
			w.finish(s, 1, 1)
		}, "next S1E3", ""},
		{"nothing watched, nothing offered", func(w *nextUpWorld, s *nextUpShow) {
			w.present(s, 1, 1, 2)
		}, "", "S1E1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newNextUpWorld(t)
			s := w.harbor()
			tc.setup(w, s)
			got := ""
			c, ok := w.card(s)
			if ok {
				got = cardCode(c)
			}
			if got != tc.want {
				t.Errorf("card = %q, want %q", got, tc.want)
			}
			page := tc.page
			if page == "" && ok {
				page = fmt.Sprintf("S%dE%d", c.SeasonNumber, c.EpisodeNumber)
			}
			if p := w.playNext(s); p != page {
				t.Errorf("Play next = %q, want %q", p, page)
			}
		})
	}
}

// What a next episode's card carries, where it goes on the row, and that
// only an app that asks gets one.
func TestContinueWatchingNextEpisodeCard(t *testing.T) {
	t.Parallel()
	w := newNextUpWorld(t)
	now := time.Now()
	harbor := w.harbor()
	w.present(harbor, 3, 3)
	w.finish(harbor, 3, 3)
	w.at(harbor, 3, 3, now.Add(-2*time.Hour))
	// E4 arrived after they caught up: New, and first on the row.
	w.version(harbor, 3, 4, 1080, now.Add(-time.Hour))
	w.arrive(harbor, 3, 4, now.Add(-time.Hour), false)
	// Another show they finished an episode of more recently than E4's
	// arrival has no file length: TMDB's runtime stands in.
	tide := w.show("Tide Tables")
	w.present(tide, 1, 1)
	w.episode(tide, 1, 2)
	f := w.exec(`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, added_at, match_status) VALUES (?, '/t/Tide Tables/S01E02.mkv', 1, '2020-01-01T00:00:00.000Z', 'present', '{}', ?, 'matched')`,
		w.lib, db.FormatTime(now.AddDate(0, -1, 0)))
	w.exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, tide.eps[[2]int64{1, 2}], f)
	w.finish(tide, 1, 1)
	w.at(tide, 1, 1, now.Add(-90*time.Minute))
	// A movie they are partway through, between the two.
	movie, err := w.srv.q.GetMediaFileByPath(t.Context(), "/m/Heat (1995).mkv")
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.srv.q.UpsertMovie(t.Context(), db.UpsertMovieParams{LibraryID: movie.LibraryID, TmdbID: 949, Title: "Heat", Genres: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.srv.q.SetMediaFileMatch(t.Context(), db.SetMediaFileMatchParams{MatchStatus: "matched", MovieID: &m.ID, ID: movie.ID}); err != nil {
		t.Fatal(err)
	}
	w.exec(`INSERT INTO watch_state (user_id, item_type, item_id, media_file_id, position_ms, duration_ms, updated_at) VALUES (?, 'movie', ?, ?, 600000, 5000000, ?)`,
		w.userID, m.ID, movie.ID, db.FormatTime(now.Add(-80*time.Minute)))

	items := w.cards()
	var order []string
	for _, it := range items {
		order = append(order, it.Title)
	}
	if fmt.Sprint(order) != "[Harbor Lights Heat Tide Tables]" {
		t.Fatalf("row = %v, want Harbor Lights (arrived), Heat, Tide Tables", order)
	}
	c := items[0]
	if !c.Next || !c.IsNew || c.Kind != "episode" || c.PositionMs != 0 || c.DurationMs != nextUpEpisodeMs || c.FileID != harbor.files[[2]int64{3, 4}] ||
		c.EpisodeID == nil || *c.EpisodeID != harbor.eps[[2]int64{3, 4}] || c.Subtitle != "S03E04 Episode 4" || c.StillPath != "/still.jpg" ||
		c.ContentRating != "TV-14" || c.TMDBID != harbor.tmdb {
		t.Errorf("next card = %+v", c)
	}
	if !c.UpdatedAt.After(now.Add(-61*time.Minute)) || !c.UpdatedAt.Before(now.Add(-59*time.Minute)) {
		t.Errorf("placed at %v, want E4's arrival an hour ago", c.UpdatedAt)
	}
	if tc := items[2]; !tc.Next || tc.IsNew || tc.DurationMs != 44*60_000 {
		t.Errorf("runtime card = %+v", tc)
	}
	if items[1].Next || items[1].IsNew {
		t.Errorf("movie card = %+v", items[1])
	}

	// Without nextUp, today's row: the movie alone.
	old := continueList(t, w.srv.client, w.srv.URL+"/api/watch/continue")
	if len(old) != 1 || old[0].Kind != "movie" {
		t.Errorf("row for an older app = %+v", old)
	}
	// Home agrees, fixed and arranged, and asks the same way.
	for _, q := range []string{"?nextUp=true", "?nextUp=true&arranged=true", "", "?arranged=true"} {
		var home HomeData
		if r := doJSON(t, w.srv.client, http.MethodGet, w.srv.URL+"/api/home"+q, "", &home); r.StatusCode != http.StatusOK {
			t.Fatalf("home%s: %d", q, r.StatusCode)
		}
		got := home.ContinueWatching
		for _, r := range home.Rows {
			if r.ID == rowContinue {
				got = r.Continue
			}
		}
		want := old
		if q == "?nextUp=true" || q == "?nextUp=true&arranged=true" {
			want = items
		}
		if len(got) != len(want) {
			t.Errorf("home%s has %d cards, want %d", q, len(got), len(want))
			continue
		}
		for i := range got {
			if got[i].Title != want[i].Title || got[i].Next != want[i].Next || got[i].FileID != want[i].FileID {
				t.Errorf("home%s card %d = %+v, want %+v", q, i, got[i], want[i])
			}
		}
	}
}

// The row holds 20 cards, newest first, shows and movies mixed.
func TestContinueWatchingNextEpisodeRowLength(t *testing.T) {
	t.Parallel()
	w := newNextUpWorld(t)
	now := time.Now()
	for i := range 25 {
		s := w.show(fmt.Sprintf("Show %02d", i))
		w.present(s, 1, 1, 2)
		w.finish(s, 1, 1)
		w.at(s, 1, 1, now.Add(-time.Duration(i)*time.Minute))
	}
	items := w.cards()
	if len(items) != homeRowLength {
		t.Fatalf("%d cards, want %d", len(items), homeRowLength)
	}
	for i, it := range items {
		if want := fmt.Sprintf("Show %02d", i); it.Title != want || !it.Next {
			t.Errorf("card %d = %s (next %v), want %s", i, it.Title, it.Next, want)
		}
	}
}

// Removing a next episode's card takes the show off the row until one of
// its episodes is played here; Undo puts it back. A new episode arriving
// or an import doesn't.
func TestRemoveNextEpisodeFromContinueWatching(t *testing.T) {
	t.Parallel()
	w := newNextUpWorld(t)
	harbor, tide := w.harbor(), w.show("Tide Tables")
	w.present(harbor, 1, 1, 2, 3, 4)
	w.present(tide, 1, 1, 2)
	w.finish(harbor, 1, 2)
	w.finish(tide, 1, 1)
	hidden := func(s *nextUpShow, season, number int64) string {
		return fmt.Sprintf("%s/api/watch/episode/%d/hidden", w.srv.URL, s.eps[[2]int64{season, number}])
	}
	send := func(method, url string) {
		t.Helper()
		if r := doJSON(t, w.srv.client, method, url, "", nil); r.StatusCode != http.StatusNoContent {
			t.Fatalf("%s %s: %d", method, url, r.StatusCode)
		}
	}
	shown := func(s *nextUpShow) string {
		t.Helper()
		if c, ok := w.card(s); ok {
			return cardCode(c)
		}
		return ""
	}

	ch, cancel := w.srv.bus.Subscribe()
	defer cancel()
	send(http.MethodPut, hidden(harbor, 1, 3))
	if e := <-ch; e.Type != "watch.changed" {
		t.Errorf("event %q", e.Type)
	}
	if got := shown(harbor); got != "" {
		t.Errorf("removed show still on the row: %s", got)
	}
	if got := shown(tide); got != "next S1E2" {
		t.Errorf("the other show = %q", got)
	}
	if p := w.playNext(harbor); p != "S1E3" {
		t.Errorf("the show page's Play next = %q after Remove", p)
	}

	send(http.MethodDelete, hidden(harbor, 1, 3))
	if got := shown(harbor); got != "next S1E3" {
		t.Errorf("Undo = %q", got)
	}

	send(http.MethodPut, hidden(harbor, 1, 3))
	w.present(harbor, 1, 5)
	w.arrive(harbor, 1, 5, time.Now(), false)
	w.imported(harbor, 1, 1)
	if got := shown(harbor); got != "" {
		t.Errorf("an arrival or an import brought the show back: %s", got)
	}
	// A play of one of its episodes, a rewatch here, brings it back.
	w.finish(harbor, 1, 1)
	if got := shown(harbor); got != "next S1E3" {
		t.Errorf("after a play = %q", got)
	}

	// An episode they finished, or one with nothing finished before it,
	// takes nothing off.
	cove := w.show("Quiet Cove")
	w.present(cove, 1, 1)
	send(http.MethodPut, hidden(tide, 1, 1))
	send(http.MethodPut, hidden(cove, 1, 1))
	var n int64
	if err := w.srv.conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM continue_hidden_shows`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d shows taken off (%v), want none", n, err)
	}
	// Marking the next one watched from the card's menu offers the one after.
	send(http.MethodPut, hidden(harbor, 1, 3))
	if r := doJSON(t, w.srv.client, http.MethodPost, fmt.Sprintf("%s/api/watch/episode/%d/watched", w.srv.URL, harbor.eps[[2]int64{1, 3}]), "", nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("mark: %d", r.StatusCode)
	}
	if got := shown(harbor); got != "next S1E4" {
		t.Errorf("after marking the next watched = %q", got)
	}
}

// Combining two libraries keeps a removal on the show kept.
func TestFoldKeepsRemovedNextEpisodeShow(t *testing.T) {
	t.Parallel()
	w := newNextUpWorld(t)
	harbor := w.harbor()
	w.present(harbor, 1, 1, 2)
	w.finish(harbor, 1, 1)
	other := w.exec(`INSERT INTO shows (library_id, tmdb_id, title, genres, credits) VALUES (?, ?, 'Harbor Lights', '[]', '{}')`, w.lib, harbor.tmdb+100)
	w.exec(`INSERT INTO continue_hidden_shows (user_id, show_id, hidden_at) VALUES (?, ?, '2026-11-01T00:00:00.000Z')`, w.userID, other)
	if err := w.srv.q.FoldContinueHiddenShows(t.Context(), db.FoldContinueHiddenShowsParams{FromID: other, ToID: harbor.id}); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.card(harbor); ok {
		t.Error("the folded show's removal didn't carry over")
	}
}

// For a person with limits, next is worked out among the episodes they can
// see, in a version they may play, and nothing of a hidden one shows.
func TestContinueWatchingNextEpisodeInLimits(t *testing.T) {
	t.Parallel()
	w := newNextUpWorld(t)
	harbor := w.harbor()
	w.present(harbor, 1, 1, 2)
	// E3 is only in 4K, above the member's quality; E4 is in 1080p, and
	// in 4K as well.
	w.version(harbor, 1, 3, 2160, time.Now().AddDate(0, -1, 0))
	w.exec(`UPDATE episodes SET title = 'Zebrahidden' WHERE id = ?`, harbor.eps[[2]int64{1, 3}])
	w.present(harbor, 1, 4)
	hd := harbor.files[[2]int64{1, 4}]
	w.version(harbor, 1, 4, 2160, time.Now().AddDate(0, -1, 0))

	member, account := securityTestUser(t, w.srv, "limited")
	base := fmt.Sprintf("%s/api/users/%d/limits", w.srv.URL, account.ID)
	if r := doJSON(t, w.srv.client, http.MethodPut, base, `{"allFolders":true,"folderIds":[],"maxQuality":"1080p","titles":[]}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving limits: %d %s", r.StatusCode, r.Body)
	}
	finish := func(season, number int64) {
		t.Helper()
		url := fmt.Sprintf("%s/api/files/%d/progress", w.srv.URL, harbor.files[[2]int64{season, number}])
		body := fmt.Sprintf(`{"positionMs":%d,"durationMs":%d}`, nextUpEpisodeMs, nextUpEpisodeMs)
		if r := doJSON(t, member, http.MethodPut, url, body, nil); r.StatusCode != http.StatusOK {
			t.Fatalf("progress: %d %s", r.StatusCode, r.Body)
		}
	}
	finish(1, 2)

	items := continueList(t, member, w.srv.URL+"/api/watch/continue?nextUp=true")
	if len(items) != 1 || cardCode(items[0]) != "next S1E4" || items[0].FileID != hd {
		t.Fatalf("member's row = %+v, want next S1E4 in the 1080p file %d", items, hd)
	}
	if r := doJSON(t, member, http.MethodGet, w.srv.URL+"/api/watch/continue?nextUp=true", "", nil); strings.Contains(strings.ToLower(string(r.Body)), leakMarker) {
		t.Errorf("the hidden episode leaked: %s", r.Body)
	}
	var page ShowDetail
	doJSON(t, member, http.MethodGet, fmt.Sprintf("%s/api/shows/%d", w.srv.URL, harbor.id), "", &page)
	if page.NextEpisode == nil || page.NextEpisode.EpisodeNumber != 4 || page.NextEpisode.FileID != hd {
		t.Errorf("member's Play next = %+v, want S1E4 in %d", page.NextEpisode, hd)
	}
	// The player's Up next after E2 skips E3 too, and plays E4 in 1080p.
	res, err := member.Post(fmt.Sprintf("%s/api/files/%d/playback", w.srv.URL, harbor.files[[2]int64{1, 2}]), "application/json",
		strings.NewReader(`{"profile":{"containers":["mkv"],"videoCodecs":["h264"],"audioCodecs":["aac"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var d playback.Decision
	if err := json.NewDecoder(res.Body).Decode(&d); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("playback: %d %v", res.StatusCode, err)
	}
	if d.NextEpisode == nil || d.NextEpisode.EpisodeNumber != 4 || d.NextEpisode.FileID != hd {
		t.Errorf("Up next = %+v, want S1E4 in %d", d.NextEpisode, hd)
	}
}

// While Continue watching offers a show's next episode, New from shows you
// follow leaves that episode out and the banner leaves the show out, so
// Home doesn't offer it twice; an app that doesn't ask for next episodes
// sees both as before.
func TestNextEpisodeNotRepeatedOnHome(t *testing.T) {
	t.Parallel()
	w := newNextUpWorld(t)
	now := time.Now()
	harbor, tide := w.harbor(), w.show("Tide Tables")
	w.present(harbor, 1, 1)
	w.finish(harbor, 1, 1)
	for _, s := range []*nextUpShow{harbor, tide} {
		w.version(s, 1, 2, 1080, now.Add(-time.Hour))
		w.arrive(s, 1, 2, now.Add(-time.Hour), false)
		// Aired this week: the banner's new episodes.
		w.exec(`UPDATE episodes SET air_date = ? WHERE id = ?`, now.UTC().AddDate(0, 0, -1).Format(time.DateOnly), s.eps[[2]int64{1, 2}])
		w.exec(`INSERT INTO show_follows (user_id, tmdb_id, title) VALUES (?, ?, ?)`, w.userID, s.tmdb, s.title)
	}
	harborNext := harbor.eps[[2]int64{1, 2}]
	for _, nextUp := range []bool{false, true} {
		var home HomeData
		url := fmt.Sprintf("%s/api/home?arranged=true&nextUp=%v", w.srv.URL, nextUp)
		if r := doJSON(t, w.srv.client, http.MethodGet, url, "", &home); r.StatusCode != http.StatusOK {
			t.Fatalf("home: %d", r.StatusCode)
		}
		var onContinue, onFollowed bool
		for _, r := range home.Rows {
			for _, c := range r.Continue {
				onContinue = onContinue || c.EpisodeID != nil && *c.EpisodeID == harborNext
			}
			if r.ID == rowFollowed {
				for _, e := range r.Episodes {
					onFollowed = onFollowed || e.EpisodeID == harborNext
				}
			}
		}
		heroHarbor := home.Hero != nil && home.Hero.ShowID != nil && *home.Hero.ShowID == harbor.id
		if onContinue != nextUp || onFollowed == nextUp || heroHarbor == nextUp {
			t.Errorf("nextUp %v: on Continue watching %v, on New from shows you follow %v, the banner's %v", nextUp, onContinue, onFollowed, heroHarbor)
		}
		if home.Hero == nil || home.Hero.Kind != "episode" {
			t.Errorf("nextUp %v: banner %+v, want a new episode", nextUp, home.Hero)
		}
	}
}
