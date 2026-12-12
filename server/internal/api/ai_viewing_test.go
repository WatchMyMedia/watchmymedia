package api

import (
	"fmt"
	"strconv"
	"testing"

	"watchmymedia/server/internal/ai/aitest"
)

// futureMarker is in every summary, title and line of text past the place
// the viewers' tests ask from, so a request that sends one is found by its
// text.
const futureMarker = "zebrafuture"

// newViewingServer is a test server whose AI features all answer from a
// stand-in Gateway.
func newViewingServer(t *testing.T) (*testEnv, *aitest.Gateway) {
	t.Helper()
	g := aitest.New()
	srv := newTestServerWith(t, func(d *Deps) { d.AI.Gateway = g })
	return srv, g
}

// seedExec runs a statement on the test server's database and returns the
// row it inserted.
func seedExec(t *testing.T, srv *testEnv, q string, args ...any) int64 {
	t.Helper()
	res, err := srv.conn.ExecContext(t.Context(), q, args...)
	if err != nil {
		t.Fatal(q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

// viewingShow is a show seeded for the viewers' tests.
type viewingShow struct {
	lib, show, tmdb int64
	// episodes are by season and number; specials are season 0.
	episodes map[[2]int64]int64
	files    map[[2]int64]int64
}

// seedViewingShow adds a TV library at /tv-<tmdb> with a show of two
// seasons of three episodes and a special, each with a summary and a file.
// Summaries from S2E2 on carry futureMarker.
func seedViewingShow(t *testing.T, srv *testEnv, tmdb int64, title, rating string) viewingShow {
	t.Helper()
	v := viewingShow{tmdb: tmdb, episodes: map[[2]int64]int64{}, files: map[[2]int64]int64{}}
	folder := "/tv-" + strconv.FormatInt(tmdb, 10)
	v.lib = seedExec(t, srv, `INSERT INTO libraries (type, name, path) VALUES ('tv', ?, ?)`, title+" shows", folder)
	v.show = seedExec(t, srv, `INSERT INTO shows (library_id, tmdb_id, title, year, status, genres, rating, poster_path, content_rating, overview, credits)
		VALUES (?, ?, ?, 2012, 'Ended', '["Drama","Mystery"]', 7.8, '/show.jpg', ?, 'A show.', '{}')`, v.lib, tmdb, title, rating)
	for season := int64(0); season <= 2; season++ {
		sid := seedExec(t, srv, `INSERT INTO seasons (show_id, number, name, episode_count) VALUES (?, ?, ?, 3)`, v.show, season, fmt.Sprintf("Season %d", season))
		last := int64(3)
		if season == 0 {
			last = 1
		}
		for n := int64(1); n <= last; n++ {
			summary := fmt.Sprintf("Summary of S%dE%d: the lighthouse keeper looks for the lost key.", season, n)
			if season == 0 || season > 2 || (season == 2 && n >= 2) {
				summary = fmt.Sprintf("Summary of S%dE%d: %s reveal.", season, n, futureMarker)
			}
			ep := seedExec(t, srv, `INSERT INTO episodes (season_id, show_id, number, title, overview, air_date, runtime_min) VALUES (?, ?, ?, ?, ?, '2012-01-01', 45)`,
				sid, v.show, n, fmt.Sprintf("Episode %d-%d", season, n), summary)
			f := seedExec(t, srv, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status)
				VALUES (?, ?, 500, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"episode"}', 720, 1280, 'h264', 'matroska', 2700000, '2026-11-20T10:00:00.000Z', 'matched')`,
				v.lib, fmt.Sprintf("%s/%s/Season %02d/S%02dE%02d.mkv", folder, title, season, season, n))
			seedExec(t, srv, `INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, ep, f)
			v.episodes[[2]int64{season, n}], v.files[[2]int64{season, n}] = ep, f
		}
	}
	return v
}

// finish marks episodes finished for a person, the last one latest.
func (v viewingShow) finish(t *testing.T, srv *testEnv, userID int64, eps ...[2]int64) {
	t.Helper()
	for i, e := range eps {
		seedExec(t, srv, `INSERT INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES (?, 'episode', ?, 1, ?)`,
			userID, v.episodes[e], fmt.Sprintf("2026-11-%02dT20:00:00.000Z", 10+i))
	}
}
