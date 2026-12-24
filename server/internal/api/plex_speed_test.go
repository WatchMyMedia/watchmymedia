package api

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/watchstate"
)

// TestPlexHistorySpeed times a long imported history. Its newest page is asked
// for over and over, so that costs what the page does, however long it is.
func TestPlexHistorySpeed(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("seeds a long history; timing budgets require an uninstrumented run")
	}
	srv, _ := newPlexTestServer(t, nil)
	if _, err := srv.conn.ExecContext(t.Context(), `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20000)
		INSERT INTO plex_history_events (machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, title, show_title, season, episode, viewed_at, imported_at)
		SELECT 'm', 1, 1, 1, i, 'f', 'episode', 'Winter ' || i, 'The Show ' || (i % 300), 1, i % 20, strftime('%Y-%m-%dT%H:%M:%fZ', '2026-12-01', '-' || i || ' hours'), '2026-12-01T00:00:00Z' FROM n`); err != nil {
		t.Fatal(err)
	}
	strict := os.Getenv("WMM_HOME_STRICT") == "1"
	for _, c := range []struct {
		name, query string
		budget      time.Duration
	}{
		{"newest page", "", 3 * time.Millisecond},
		{"a title word", "?q=winter", 40 * time.Millisecond},
		{"no match", "?q=summer", 40 * time.Millisecond},
	} {
		page := func() { getOK(t, srv.client, srv.URL+"/api/plex-history"+c.query) }
		page() // the first counts them
		report(t, strict, c.name, medianOf(t, page), c.budget)
	}
}

// TestPlexImportHomeSpeed exercises the browser's real Home request burst
// while the same database accepts import batches. Reading must not wait for a
// background write transaction, and importing must not overwhelm page latency.
// Its name ends in Speed so that CI runs it with the other speed budgets, one
// package at a time, and not beside every package's tests: as
// TestHomeSpeedDuringPlexImport it ran in the main step and failed its
// budget on a busy Windows runner.
func TestPlexImportHomeSpeed(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("seeds a large library; timing budgets require an uninstrumented run")
	}
	var conn *sql.DB
	srv := newTestServerWith(t, func(d *Deps) { conn = d.Conn })
	seedHomeLibrary(t, conn, time.Now())
	// Every browser reads this before it can start an import. The first call
	// creates a server ID; subsequent page loads are reads of that saved ID.
	getOK(t, srv.client, srv.URL+"/api/server")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	movies, err := srv.q.ListMovies(ctx, db.ListMoviesParams{LibraryID: 1, Limit: 3000})
	if err != nil {
		t.Fatal(err)
	}
	targets := make([]watchstate.Target, len(movies))
	for i, row := range movies {
		m := row.Movie
		targets[i] = watchstate.Target{ItemType: watchstate.Movie, ItemID: m.ID, Identity: watchstate.Identity{LibraryID: m.LibraryID, TMDBID: m.TmdbID}}
	}
	if len(targets) != 2850 {
		t.Fatalf("import workload has %d movies, want 2850", len(targets))
	}
	watch := watchstate.New(srv.q, nil)
	entered := make(chan struct{})
	release := make(chan struct{})
	var unblockOnce sync.Once
	unblock := func() { unblockOnce.Do(func() { close(release) }) }
	defer unblock()
	done := make(chan error, 1)
	go func() {
		for offset := 0; offset < len(targets); offset += 100 {
			check := func(*db.Queries) error { return nil }
			if offset == 0 {
				check = func(*db.Queries) error {
					close(entered)
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
			}
			outcomes, err := watch.ImportChecked(ctx, 1, 1, targets[offset:min(offset+100, len(targets))], check, nil)
			if err != nil {
				done <- err
				return
			}
			for _, outcome := range outcomes {
				if outcome != watchstate.Applied {
					done <- fmt.Errorf("import workload did not write its mark: %s", outcome)
					return
				}
			}
		}
		done <- nil
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("import stopped before its first transaction: %v", err)
	}
	burst := func() {
		var wg sync.WaitGroup
		for _, path := range []string{"/api/home", "/api/libraries", "/api/server", "/api/activity"} {
			wg.Go(func() { getOK(t, srv.client, srv.URL+path) })
		}
		wg.Wait()
	}
	strict := os.Getenv("WMM_HOME_STRICT") == "1"
	// These bursts complete before the worker can release its write lock.
	report(t, strict, "writer held", medianOf(t, burst), 150*time.Millisecond)
	unblock()
	report(t, strict, "import burst", medianOf(t, burst), 150*time.Millisecond)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
