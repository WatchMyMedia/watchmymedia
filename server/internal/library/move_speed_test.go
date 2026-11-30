package library

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// seedLarge fills two libraries of a type with titles, files, watch state,
// history and a Plex run's scope, every title of one also in the other: the
// most a move has to fold.
func seedLarge(w world, typ string, titles, episodes, people int) (from, to int64) {
	w.t.Helper()
	a, b := w.library(typ, "One", "/one"), w.library(typ, "Two", "/two")
	tx, err := w.conn.BeginTx(w.ctx, nil)
	w.must(err)
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) {
		w.t.Helper()
		if _, err := tx.ExecContext(w.ctx, q, args...); err != nil {
			w.t.Fatal(err)
		}
	}
	for u := 1; u <= people; u++ {
		exec(`INSERT INTO users (id, name, password_hash) VALUES (?, ?, 'x')`, u, fmt.Sprintf("person-%d", u))
	}
	exec(`INSERT INTO plex_connections (id, machine_identifier, origin, owner_plex_id) VALUES (1, 'm', 'http://plex.test', 1)`)
	exec(`INSERT INTO plex_sync_runs (id, connection_id, generation, machine_identifier, source_epoch, status, started_at) VALUES (1, 1, 1, 'm', 'e', 'complete', '2026-01-01')`)
	file, item := 0, 0
	for _, lib := range []struct {
		id   int64
		root string
	}{{a.ID, "/one"}, {b.ID, "/two"}} {
		for n := 1; n <= titles; n++ {
			if typ == TypeMovie {
				item++
				file++
				exec(`INSERT INTO movies (id, library_id, tmdb_id, title) VALUES (?, ?, ?, 'x')`, item, lib.id, n)
				exec(`INSERT INTO media_files (id, library_id, path, size, mtime, parsed, first_seen_at, added_at, last_seen_at, movie_id, match_status)
					VALUES (?, ?, ?, 1, 'x', '{}', 'x', 'x', 'x', ?, 'matched')`, file, lib.id, fmt.Sprintf("%s/%d.mkv", lib.root, n), item)
				marks(exec, "movie", item, n, people, lib.id)
				continue
			}
			show := int(lib.id)*1_000_000 + n
			exec(`INSERT INTO shows (id, library_id, tmdb_id, title) VALUES (?, ?, ?, 'x')`, show, lib.id, n)
			exec(`INSERT INTO seasons (id, show_id, number) VALUES (?, ?, 1)`, show, show)
			for e := 1; e <= episodes; e++ {
				item++
				file++
				exec(`INSERT INTO episodes (id, season_id, show_id, number, title) VALUES (?, ?, ?, ?, 'x')`, item, show, show, e)
				exec(`INSERT INTO media_files (id, library_id, path, size, mtime, parsed, first_seen_at, added_at, last_seen_at, match_status)
					VALUES (?, ?, ?, 1, 'x', '{}', 'x', 'x', 'x', 'matched')`, file, lib.id, fmt.Sprintf("%s/%d/%d.mkv", lib.root, n, e))
				exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (?, ?)`, item, file)
				marks(exec, "episode", item, n*100+e, people, lib.id)
			}
		}
	}
	w.must(tx.Commit())
	return a.ID, b.ID
}

// marks gives an item a mark from one person in three, a history entry
// with a play for one in five, and a row in a Plex run's scope.
func marks(exec func(string, ...any), itemType string, id, n, people int, library int64) {
	if n%3 == 0 {
		exec(`INSERT INTO watch_state (user_id, item_type, item_id, position_ms, duration_ms, completed, updated_at) VALUES (?, ?, ?, 1, 2, ?, ?)`,
			1+n%people, itemType, id, n%2, fmt.Sprintf("2026-01-%02d", 1+n%28))
	}
	if n%5 == 0 {
		exec(`INSERT INTO history_items (id, item_type, item_id, library_id, title) VALUES (?, ?, ?, ?, 'x')`, id, itemType, id, library)
		exec(`INSERT INTO plays (public_id, user_id, user_name, history_item_id, library_id, item_type, started_at, last_seen_at, mode, local_day, local_hour, local_weekday)
			VALUES (?, 1, 'x', ?, ?, ?, '2026-01-01', '2026-01-01', 'direct', '2026-01-01', 0, 0)`, fmt.Sprintf("p%d", id), id, library, itemType)
	}
	exec(`INSERT INTO plex_run_scope (run_id, user_id, plex_user_id, kind, section_id, section_uuid, remote_key, fingerprint, item_type, item_id, library_id, tmdb_id, season, episode, category)
		VALUES (1, 1, 1, 'watched', 1, 'u', ?, 'f', ?, ?, ?, ?, 0, 0, 'c')`, fmt.Sprintf("k%d-%s", id, itemType), itemType, id, library, n)
}

// Combining two libraries holds the database's write lock for as long as it
// takes, and so does asking what it would do, while a write elsewhere gives
// up after five seconds. With WMM_LIBRARY_STRICT (make bench) two movie
// libraries as large as the largest real one, every film in both, and two
// TV libraries with ten thousand episodes in both, are each combined inside
// four seconds; a plain run combines half as much with more room, for
// slower machines. Following each fold through a table with no index by
// item took 17 s for the shows before those tables were read once each.
func TestMoveSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large library")
	}
	movies, shows, budget := 1500, 200, 8*time.Second
	if os.Getenv("WMM_LIBRARY_STRICT") != "" {
		movies, shows, budget = 3000, 400, 4*time.Second
	}
	for _, c := range []struct {
		name             string
		typ              string
		titles, episodes int
	}{{"movies", TypeMovie, movies, 0}, {"shows", TypeTV, shows, 25}} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			from, to := seedLarge(w, c.typ, c.titles, c.episodes, 6)
			folders, err := w.q.ListLibraryFolders(w.ctx, from)
			w.must(err)
			ids := []int64{folders[0].ID}

			start := time.Now()
			plan, err := PlanMove(w.ctx, w.q, to, ids)
			w.must(err)
			asked := time.Since(start)
			start = time.Now()
			done, err := Move(w.ctx, w.q, to, ids)
			w.must(err)
			moved := time.Since(start)
			if plan.InBoth != int64(c.titles) || done.InBoth != plan.InBoth || done.Files != plan.Files {
				t.Errorf("plan %+v, done %+v", plan, done)
			}
			t.Logf("%s: asked in %v, moved in %v (%d titles in both, %d files)", c.name, asked.Round(time.Millisecond), moved.Round(time.Millisecond), done.InBoth, done.Files)
			if asked > budget || moved > budget {
				t.Errorf("asking took %v and moving %v, over %v", asked, moved, budget)
			}
		})
	}
}
