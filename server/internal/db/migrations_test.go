package db

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

// migrateTo opens a fresh database migrated up to version v (0: none).
func migrateTo(t *testing.T, v int64) (*goose.Provider, *Queries) {
	t.Helper()
	conn, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	p, err := migrations(conn)
	if err != nil {
		t.Fatal(err)
	}
	if v > 0 {
		if _, err := p.UpTo(t.Context(), v); err != nil {
			t.Fatal(err)
		}
	}
	return p, New(conn)
}

// insertUser adds an account with raw SQL, for a database at a version
// before the columns CreateUser names today.
func insertUser(t *testing.T, q *Queries, name string, admin int64) int64 {
	t.Helper()
	var id int64
	if err := q.db.QueryRowContext(t.Context(), `INSERT INTO users (id, name, password_hash, is_admin)
		VALUES ((SELECT last_id + 1 FROM account_sequence WHERE singleton = 1), ?, 'x', ?) RETURNING id`, name, admin).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRecordingMigrationKeepsOwnershipWhenAccountsAndRulesGoAway(t *testing.T) {
	t.Parallel()
	provider, q := migrateTo(t, 35)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	user := User{ID: insertUser(t, q, "Casey", 0)}
	var err error
	ruleID := "rule"
	if err = q.PutDVRRule(ctx, PutDVRRuleParams{ID: ruleID, UserID: &user.ID, Kind: "series", SeriesKey: "vane", Data: "{}", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	// Raw SQL for the recording: today's queries name columns later
	// migrations added to the table.
	path := "/fictional-library/Inspector Vane.ts"
	if _, err = q.db.ExecContext(ctx, `INSERT INTO live_tv_recordings (id, rule_id, user_id, source_id, channel_id, number, start_at, end_at, priority, state, section, path, data, created_at, updated_at)
		VALUES ('recording', ?, ?, 'old-tuner', 'old-channel', '7.1', 1, 2, 0, 'done', 'recorded', ?, '{}', 1, 2)`, ruleID, user.ID, path); err != nil {
		t.Fatal(err)
	}
	if err = q.DeleteUser(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	if err = q.DeleteDVRRule(ctx, ruleID); err != nil {
		t.Fatal(err)
	}
	var userID, rule, kept *string
	err = q.db.QueryRowContext(ctx, `SELECT user_id, rule_id, path FROM live_tv_recordings WHERE id = 'recording'`).Scan(&userID, &rule, &kept)
	if err != nil || userID != nil || rule != nil || kept == nil || *kept != path {
		t.Fatalf("ownership lost: user %v rule %v path %v, %v", userID, rule, kept, err)
	}
	if _, err := provider.DownTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListDVRRules(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

// Migration 16 moves files found lately to when they were found, unless they
// were part of the library's first scan, look like a move, or were dated
// within a day of being found anyway.
func TestMigrationAddedWhenFound(t *testing.T) {
	ctx := t.Context()
	p, q := migrateTo(t, 15)
	conn := q.db
	if _, err := conn.ExecContext(ctx, `INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m'), (2, 'tv', 'TV', '/t')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ago := func(d time.Duration) string { return FormatTime(now.Add(-d)) }
	day := 24 * time.Hour
	old := FormatTime(time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC))
	files := []struct {
		lib                 int
		path, status, found string
		added               string
		size                int
		want                string
	}{
		{1, "/m/imported.mkv", "present", ago(60 * day), old, 1, old},       // the library's first scan
		{1, "/m/copied.mkv", "present", ago(3 * day), old, 2, ago(3 * day)}, // found lately with an old date
		{1, "/m/moved.mkv", "present", ago(3 * day), old, 3, old},           // a missing twin: moved
		{1, "/m/gone/moved.mkv", "missing", ago(60 * day), old, 3, old},     // its old place
		{1, "/m/earlier.mkv", "present", ago(20 * day), old, 4, old},        // before the 14 days
		{1, "/m/recent.mkv", "present", ago(2 * day), ago(2*day + time.Hour), 5, ago(2*day + time.Hour)},
		{2, "/t/new-library.mkv", "present", ago(5 * day), old, 6, old}, // a library first scanned lately
		{2, "/t/new-library-2.mkv", "present", ago(5*day - time.Hour), old, 7, old},
	}
	for _, f := range files {
		if _, err := conn.ExecContext(ctx, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, first_seen_at, added_at, last_seen_at)
			VALUES (?, ?, ?, ?, ?, '{}', ?, ?, ?)`, f.lib, f.path, f.size, old, f.status, f.found, f.added, f.found); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.UpTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		var got string
		if err := conn.QueryRowContext(ctx, `SELECT added_at FROM media_files WHERE path = ?`, f.path).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != f.want {
			t.Errorf("%s added %s, want %s", f.path, got, f.want)
		}
	}
}

// Migration 23 gives every existing watch_state row a local guard, drops
// state on items that no longer exist, and from then on deletes state and
// guards with their movie or episode, library deletions included. Down
// leaves watch state as it is.
func TestMigrationWatchGuards(t *testing.T) {
	ctx := t.Context()
	p, q := migrateTo(t, 22)
	conn := q.db
	for _, q := range []string{
		`INSERT INTO users (id, name, password_hash) VALUES (1, 'a', 'x'), (2, 'b', 'x')`,
		`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m'), (2, 'tv', 'TV', '/t')`,
		`INSERT INTO movies (id, library_id, tmdb_id, title) VALUES (10, 1, 100, 'Kept'), (11, 1, 101, 'Unwatched')`,
		`INSERT INTO shows (id, library_id, tmdb_id, title) VALUES (20, 2, 200, 'Show')`,
		`INSERT INTO seasons (id, show_id, number) VALUES (30, 20, 1)`,
		`INSERT INTO episodes (id, season_id, show_id, number) VALUES (40, 30, 20, 1), (41, 30, 20, 2)`,
		`INSERT INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES
			(1, 'movie', 10, 1, '2026-01-01T00:00:00.000Z'),
			(2, 'movie', 10, 0, '2026-01-02T00:00:00.000Z'),
			(1, 'episode', 40, 1, '2026-01-03T00:00:00.000Z'),
			(2, 'episode', 41, 0, '2026-01-04T00:00:00.000Z'),
			(1, 'movie', 99, 1, '2026-01-05T00:00:00.000Z'),
			(1, 'episode', 99, 0, '2026-01-06T00:00:00.000Z')`,
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.UpTo(ctx, 23); err != nil {
		t.Fatal(err)
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := conn.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM watch_state WHERE item_id = 99`); n != 0 {
		t.Errorf("state on items that do not exist: %d rows", n)
	}
	if n := count(`SELECT count(*) FROM watch_state`); n != 4 {
		t.Errorf("watch_state rows = %d, want 4", n)
	}
	// One local guard per remaining row, at the first revision, dated as the row.
	if n := count(`SELECT count(*) FROM watch_state w JOIN watch_guards g USING (user_id, item_type, item_id)
		WHERE g.owner = 'local' AND g.revision = 1 AND g.import_run IS NULL AND g.updated_at = w.updated_at`); n != 4 {
		t.Errorf("backfilled guards = %d, want 4", n)
	}
	if n := count(`SELECT count(*) FROM watch_guards`); n != 4 {
		t.Errorf("guards = %d, want 4", n)
	}
	if n := count(`SELECT last FROM watch_revision`); n != 1 {
		t.Errorf("revision = %d, want 1", n)
	}
	if rev, err := q.NextWatchRevision(ctx); err != nil || rev != 2 {
		t.Errorf("next revision = %d %v", rev, err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO watch_guards (user_id, item_type, item_id, owner, revision) VALUES (1, 'movie', 11, 'import', 2)`); err == nil {
		t.Error("an import guard without its run was accepted")
	}

	// Deleting a movie, or a library (whose shows, seasons and episodes go
	// by cascade), takes its state and guards along.
	if err := q.ClaimWatchGuard(ctx, ClaimWatchGuardParams{UserID: 2, ItemType: "movie", ItemID: 11, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	if err := q.DeleteMovie(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM watch_guards WHERE item_type = 'movie' AND item_id = 11`); n != 0 {
		t.Errorf("guards on the deleted movie: %d", n)
	}
	if err := q.DeleteLibrary(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM watch_state WHERE item_type = 'episode'`) + count(`SELECT count(*) FROM watch_guards WHERE item_type = 'episode'`); n != 0 {
		t.Errorf("state and guards left on a deleted library's episodes: %d", n)
	}

	if _, err := p.DownTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM watch_state`); n != 2 {
		t.Errorf("watch_state after down = %d, want the movie's 2", n)
	}
	if n := count(`SELECT count(*) FROM sqlite_master WHERE name IN ('watch_guards', 'watch_revision', 'watch_state_item_idx', 'movies_delete_watch', 'episodes_delete_watch')`); n != 0 {
		t.Errorf("%d objects left after down", n)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// Migration 25 takes the TMDB API key out of match errors that printed the
// request URL, and leaves other errors alone.
func TestMigrationScrubsTMDBKeys(t *testing.T) {
	ctx := t.Context()
	p, q := migrateTo(t, 24)
	conn := q.db
	if _, err := conn.ExecContext(ctx, `INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m')`); err != nil {
		t.Fatal(err)
	}
	const key = "0123456789abcdef0123456789abcdef"
	cases := []struct{ stored, want string }{
		{
			`tmdb: Get "https://api.themoviedb.org/3/search/movie?api_key=` + key + `&query=Heat&year=1995": dial tcp: lookup api.themoviedb.org: no such host`,
			`tmdb: Get "https://api.themoviedb.org/3/search/movie": dial tcp: lookup api.themoviedb.org: no such host`,
		},
		{
			`tmdb: Get "https://api.themoviedb.org/3/tv/1396?append_to_response=external_ids&api_key=` + key + `": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`,
			`tmdb: Get "https://api.themoviedb.org/3/tv/1396": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`,
		},
		{`request to ?api_key=` + key + ` failed`, `tmdb: request failed`},
		{`no movie on TMDB matches "Heat?" (1995)`, `no movie on TMDB matches "Heat?" (1995)`},
		{`tmdb: unauthorized: check the API key`, `tmdb: unauthorized: check the API key`},
	}
	for i, c := range cases {
		if _, err := conn.ExecContext(ctx, `INSERT INTO media_files (library_id, path, size, mtime, parsed, last_seen_at, match_status, match_error)
			VALUES (1, ?, 1, '2020-01-01T00:00:00.000Z', '{}', '2020-01-01T00:00:00.000Z', 'failed', ?)`, fmt.Sprintf("/m/%d.mkv", i), c.stored); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO media_files (library_id, path, size, mtime, parsed, last_seen_at) VALUES (1, '/m/ok.mkv', 1, '', '{}', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 25); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		var got string
		if err := conn.QueryRowContext(ctx, `SELECT match_error FROM media_files WHERE path = ?`, fmt.Sprintf("/m/%d.mkv", i)).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != c.want || strings.Contains(got, key) {
			t.Errorf("match_error\n%s\nbecame\n%s\nwant\n%s", c.stored, got, c.want)
		}
	}
	var unset *string
	if err := conn.QueryRowContext(ctx, `SELECT match_error FROM media_files WHERE path = '/m/ok.mkv'`).Scan(&unset); err != nil || unset != nil {
		t.Errorf("file without an error now has %v (%v)", unset, err)
	}
}

// Every migration goes down again on a fresh database, and back up.
func TestMigrationsDown(t *testing.T) {
	ctx := t.Context()
	p, _ := migrateTo(t, 0)
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	latest, err := p.GetDBVersion(ctx)
	if err != nil || latest < 1 {
		t.Fatalf("version %d, %v", latest, err)
	}
	// Versions can skip numbers that other work has taken, so step down by
	// what the database says rather than by one.
	for v := latest; v > 0; {
		if _, err := p.Down(ctx); err != nil {
			t.Fatalf("down from %d: %v", v, err)
		}
		if v, err = p.GetDBVersion(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 0 {
		t.Fatalf("version after going down: %d, %v", v, err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// Deleting a library deletes its files, which sets plays, progress and
// problems that point at them to NULL. Without an index on media_file_id
// each file read those tables whole: 4,000 files with 20,000 plays took 10 s.
func TestDeleteLibraryWithPlaysIsFast(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large library")
	}
	files, playsPerFile := 3000, 5
	if raceDetector {
		files = 300
	}
	ctx := t.Context()
	_, q := migrateTo(t, 1<<62)
	err := q.Transaction(ctx, func(q *Queries) error {
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := q.db.ExecContext(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m')`)
		exec(`INSERT INTO users (id, name, password_hash) VALUES (1, 'ann', 'x')`)
		exec(`INSERT INTO history_items (id, item_type, item_id, title) VALUES (1, 'file', 1, 'x')`)
		for i := 1; i <= files; i++ {
			exec(`INSERT INTO media_files (id, library_id, path, size, mtime, parsed, last_seen_at) VALUES (?, 1, ?, 1, '', '{}', '')`, i, fmt.Sprintf("/m/%d.mkv", i))
			exec(`INSERT INTO watch_state (user_id, item_type, item_id, media_file_id) VALUES (1, 'movie', ?, ?)`, i, i)
			exec(`INSERT INTO problems (user_id, item_type, item_id, media_file_id, kind) VALUES (1, 'movie', ?, ?, 'video')`, i, i)
			for j := range playsPerFile {
				exec(`INSERT INTO plays (public_id, user_name, history_item_id, media_file_id, item_type, started_at, last_seen_at, mode, local_day, local_hour, local_weekday)
					VALUES (?, 'ann', 1, ?, 'movie', '', '', 'direct', '2026-01-01', 0, 0)`, fmt.Sprintf("%d-%d", i, j), i)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := q.DeleteLibrary(ctx, 1); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	var left int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM plays WHERE media_file_id IS NOT NULL`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("plays still pointing at files: %d, %v", left, err)
	}
	// About 80 ms with the indexes and 7 s without; the budget leaves room
	// for slow machines.
	if took > 2*time.Second && !raceDetector {
		t.Errorf("deleting a library of %d files with %d plays took %v", files, files*playsPerFile, took)
	}
	t.Logf("deleted %d files with %d plays in %v", files, files*playsPerFile, took)
}

// Migration 28 adds Plex connections. Losing a link, however it happens,
// and losing the admin who authorized the connection, make the
// connection's generation move on so earlier previews are known stale.
func TestMigrationPlexConnections(t *testing.T) {
	ctx := t.Context()
	p, q := migrateTo(t, 1<<62)
	conn := q.db
	admin, err := q.CreateUser(ctx, CreateUserParams{Name: "admin", PasswordHash: "x", IsAdmin: 1})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := q.CreateUser(ctx, CreateUserParams{Name: "viewer", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	movies, err := q.UpsertLibrary(ctx, UpsertLibraryParams{Type: "movie", Name: "Movies", Path: "/m"})
	if err != nil {
		t.Fatal(err)
	}
	ref := "synthetic-ref"
	c, err := q.InsertPlexConnection(ctx, InsertPlexConnectionParams{MachineIdentifier: "synthetic-machine", Origin: "http://192.0.2.10:32400",
		CredentialRef: &ref, OwnerPlexID: 701, HistoryCapability: "unknown", AuthorizedBy: &admin.ID})
	if err != nil {
		t.Fatal(err)
	}
	if c.SyncEnabled != 0 || c.Generation != 1 {
		t.Fatalf("a new connection must start with sync off at generation 1: %+v", c)
	}
	for _, link := range []InsertPlexUserLinkParams{
		{ConnectionID: c.ID, PlexUserID: 701, Kind: "owner", UserID: admin.ID},
		{ConnectionID: c.ID, PlexUserID: 706, Kind: "managed", UserID: viewer.ID},
	} {
		if err := q.InsertPlexUserLink(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.InsertPlexUserLink(ctx, InsertPlexUserLinkParams{ConnectionID: c.ID, PlexUserID: 702, Kind: "account", UserID: viewer.ID}); err == nil {
		t.Error("one local account was linked to two Plex people")
	}
	if err := q.InsertPlexUserLink(ctx, InsertPlexUserLinkParams{ConnectionID: c.ID, PlexUserID: 707, Kind: "friend", UserID: admin.ID}); err == nil {
		t.Error("an unknown kind was accepted")
	}
	if err := q.InsertPlexLibraryLink(ctx, InsertPlexLibraryLinkParams{ConnectionID: c.ID, SectionID: 1, SectionUuid: "u1", LibraryID: movies.ID}); err != nil {
		t.Fatal(err)
	}
	generation := func() int64 {
		t.Helper()
		got, err := q.GetPlexConnection(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Generation
	}
	before := generation()
	if err := q.DeleteUser(ctx, viewer.ID); err != nil {
		t.Fatal(err)
	}
	if links, _ := q.ListPlexUserLinks(ctx, c.ID); len(links) != 1 || generation() <= before {
		t.Fatalf("deleting an account left its link (%d links) or the generation (%d → %d)", len(links), before, generation())
	}
	before = generation()
	if _, err := conn.ExecContext(ctx, "DELETE FROM libraries WHERE id = ?", movies.ID); err != nil {
		t.Fatal(err)
	}
	if links, _ := q.ListPlexLibraryLinks(ctx, c.ID); len(links) != 0 || generation() <= before {
		t.Fatalf("deleting a library left its link or the generation")
	}
	before = generation()
	if err := q.DeleteUser(ctx, admin.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := q.GetPlexConnection(ctx, c.ID)
	if got.AuthorizedBy != nil || got.Generation <= before {
		t.Fatalf("deleting the authorizing admin must pause the connection: %+v", got)
	}
	if err := q.DeletePlexConnection(ctx, c.ID); err != nil {
		t.Fatalf("deleting a connection: %v", err)
	}
	if _, err := p.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// Existing connections acquire a private source epoch without losing mappings
// or watch choices, and the migration can be rolled back without rebuilding the
// rest of the application's database.
func TestMigrationPlexDurableImports(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 34)
	admin := User{ID: insertUser(t, q, "synthetic-admin", 1)}
	if _, err := q.db.ExecContext(ctx, "INSERT INTO plex_connections(machine_identifier,origin,owner_plex_id,authorized_by) VALUES('synthetic-migration-machine','http://192.0.2.10:32400',701,?)", admin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	c, err := q.GetPlexConnectionByMachine(ctx, "synthetic-migration-machine")
	if err != nil || len(c.SourceEpoch) != 32 || c.SyncEnabled != 0 {
		t.Fatalf("migrated connection %+v %v", c, err)
	}
	if _, err := q.db.ExecContext(ctx, "UPDATE users SET is_admin=0 WHERE id=?", admin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.db.ExecContext(ctx, "UPDATE users SET is_admin=1 WHERE id=?", admin.ID); err != nil {
		t.Fatal(err)
	}
	got, err := q.GetPlexConnection(ctx, c.ID)
	if err != nil || got.AuthorizedBy != nil || got.Generation <= c.Generation {
		t.Fatalf("demotion revocation %+v %v", got, err)
	}
	if _, err := p.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM plex_connections WHERE machine_identifier='synthetic-migration-machine'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("down lost existing connection: %d %v", n, err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// Migration 38 adds trailer files. It moves no data:
// files keep their match until the next scan reads their names. A trailer
// lets its movie go when the movie is deleted, and going down removes
// trailer rows, which older servers skip.
func TestMigrationTrailerFiles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 36)
	conn := q.db
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m')`)
	exec(`INSERT INTO movies (id, library_id, tmdb_id, title, genres) VALUES (7, 1, 949, 'Harbor Lights', '[]')`)
	for i, path := range []string{"/m/Harbor Lights (2019)/Harbor Lights (2019).mkv", "/m/Harbor Lights (2019)/trailer.mp4"} {
		exec(`INSERT INTO media_files (id, library_id, path, size, mtime, match_status, movie_id) VALUES (?, 1, ?, 1, '', 'matched', 7)`, i+1, path)
	}
	if _, err := p.UpTo(ctx, 38); err != nil {
		t.Fatal(err)
	}
	var matched int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_files WHERE movie_id = 7 AND extra_kind IS NULL AND extra_of IS NULL`).Scan(&matched); err != nil || matched != 2 {
		t.Fatalf("files as they were: %d, %v", matched, err)
	}
	exec(`INSERT INTO media_files (id, library_id, path, size, mtime, extra_kind, extra_of) VALUES (3, 1, '/m/Harbor Lights (2019)/Trailers/Teaser.mkv', 1, '', 'trailer', 7)`)
	if trailers, err := q.ListMovieTrailerFiles(ctx, new(int64(7))); err != nil || len(trailers) != 1 || trailers[0].ID != 3 {
		t.Fatalf("the movie's trailers: %+v, %v", trailers, err)
	}
	exec(`DELETE FROM movies WHERE id = 7`)
	var of *int64
	if err := conn.QueryRowContext(ctx, `SELECT extra_of FROM media_files WHERE id = 3`).Scan(&of); err != nil || of != nil {
		t.Fatalf("trailer of a deleted movie: %v, %v", of, err)
	}
	if _, err := p.DownTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_files`).Scan(&left); err != nil || left != 2 {
		t.Fatalf("files after going down: %d, %v", left, err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// Movies matched before trailers were kept have none and have never been
// checked, so the trailer job asks TMDB for them first.
func TestMigrationMovieTrailers(t *testing.T) {
	ctx := t.Context()
	p, q := migrateTo(t, 36)
	conn := q.db
	for _, s := range []string{
		`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m')`,
		`INSERT INTO movies (id, library_id, tmdb_id, title, release_date) VALUES (7, 1, 949, 'Heat', '1995-12-15')`,
		`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, first_seen_at, added_at, last_seen_at, movie_id)
		 VALUES (1, '/m/Heat.mkv', 1, 'x', 'present', '{}', 'x', 'x', 'x', 7)`,
	} {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	// On to the newest schema: the queries read columns later migrations
	// added, and none of them touches the trailers.
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m, err := q.GetMovie(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if m.Trailers != "[]" || m.TrailersCheckedAt != nil {
		t.Errorf("trailers %q, checked %v", m.Trailers, m.TrailersCheckedAt)
	}
	now := time.Now()
	due, err := q.ListMoviesForTrailers(ctx, ListMoviesForTrailersParams{OlderBefore: FormatTime(now.Add(-30 * 24 * time.Hour)),
		RecentSince: now.AddDate(0, -6, 0).Format(time.DateOnly), RecentBefore: FormatTime(now.Add(-7 * 24 * time.Hour)), MaxRows: 10})
	if err != nil || len(due) != 1 || due[0].ID != 7 || due[0].TmdbID != 949 {
		t.Errorf("due = %+v, %v", due, err)
	}
}

// Going back below the chosen-poster columns puts TMDB's posters back, so
// an older server never shows a path it cannot serve.
func TestMigrationCustomPosters(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 41)
	conn := q.db
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m'), (2, 'tv', 'TV', '/tv')`)
	exec(`INSERT INTO movies (id, library_id, tmdb_id, title, genres, poster_path) VALUES (7, 1, 949, 'Harbor Lights', '[]', '/tmdb.jpg'), (8, 1, 950, 'Quiet Field', '[]', '/plain.jpg')`)
	exec(`INSERT INTO shows (id, library_id, tmdb_id, title, genres, poster_path) VALUES (3, 2, 77, 'Inspector Vane', '[]', '/show.jpg')`)
	exec(`INSERT INTO seasons (id, show_id, number, name, overview, poster_path, episode_count) VALUES (4, 3, 1, 'Season 1', '', '/season.jpg', 6)`)
	// The generated queries select every column of today's schema, so they
	// run at the latest version, not at 41.
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	custom := "/c-0123456789abcdef01234567.jpg"
	if m, err := q.SetMoviePoster(ctx, SetMoviePosterParams{ID: 7, Path: &custom, Source: "upload"}); err != nil || *m.PosterPath != custom || *m.PosterTmdb != "/tmdb.jpg" {
		t.Fatalf("a chosen poster: %+v, %v", m, err)
	}
	other := "/other.jpg"
	if _, err := q.SetShowPoster(ctx, SetShowPosterParams{ID: 3, Path: &other, Source: "tmdb"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.SetSeasonPoster(ctx, SetSeasonPosterParams{ID: 4, Path: &custom, Source: "url"}); err != nil {
		t.Fatal(err)
	}
	if list, err := q.ListCustomPosters(ctx); err != nil || len(list) != 1 || *list[0] != custom {
		t.Fatalf("pictures in use: %v, %v", list, err)
	}
	// A second choice keeps TMDB's own poster, not the first choice.
	if m, err := q.SetMoviePoster(ctx, SetMoviePosterParams{ID: 7, Path: &other, Source: "tmdb"}); err != nil || *m.PosterTmdb != "/tmdb.jpg" {
		t.Fatalf("a second choice: %+v, %v", m, err)
	}
	if _, err := p.DownTo(ctx, 40); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		`SELECT poster_path FROM movies WHERE id = 7`:  "/tmdb.jpg",
		`SELECT poster_path FROM movies WHERE id = 8`:  "/plain.jpg",
		`SELECT poster_path FROM shows WHERE id = 3`:   "/show.jpg",
		`SELECT poster_path FROM seasons WHERE id = 4`: "/season.jpg",
	} {
		var got string
		if err := conn.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", query, got, err, want)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// The library as it stands when following arrives has arrived already,
// quietly: nobody is told about it.
// Each TMDB episode with a link in any library gets one quiet arrival, on
// the episode row linked first and in the order the files came; an
// unmatched file and a movie's give none. An arrival outlives its episode
// row.
func TestMigrationShowFollows(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 41)
	conn := q.db
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'tv', 'TV', '/tv'), (2, 'movie', 'Movies', '/m'), (5, 'tv', 'TV 4K', '/tv4k')`)
	exec(`INSERT INTO shows (id, library_id, tmdb_id, title, genres) VALUES (3, 1, 77, 'Inspector Vane', '[]'), (6, 5, 77, 'Inspector Vane', '[]')`)
	exec(`INSERT INTO seasons (id, show_id, number, name, overview, episode_count) VALUES (4, 3, 1, 'Season 1', '', 4), (8, 6, 1, 'Season 1', '', 4)`)
	exec(`INSERT INTO episodes (id, season_id, show_id, number, title) VALUES
		(10, 4, 3, 1, 'Low Tide'), (11, 4, 3, 2, 'Neap'), (12, 4, 3, 3, 'Flood'), (13, 4, 3, 4, 'Not Out Yet'),
		(20, 8, 6, 1, 'Low Tide'), (21, 8, 6, 4, 'Not Out Yet')`)
	exec(`INSERT INTO movies (id, library_id, tmdb_id, title, genres) VALUES (7, 2, 949, 'Harbor Lights', '[]')`)
	file := func(id int64, lib int64, path, status, added, matched string) {
		t.Helper()
		var m any
		if matched != "" {
			m = matched
		}
		exec(`INSERT INTO media_files (id, library_id, path, size, mtime, status, added_at, first_seen_at, matched_at)
			VALUES (?, ?, ?, 1, '', ?, ?, '2026-01-01T00:00:00.000Z', ?)`, id, lib, path, status, added, m)
	}
	// E01 has two copies, the older first; E02 one that has gone missing;
	// E03 a file covering it and E02, added before either; E04 none.
	file(100, 1, "/tv/Vane/S01E01.mkv", "present", "2026-03-05T00:00:00.000Z", "2026-03-06T00:00:00.000Z")
	file(101, 1, "/tv/Vane/S01E01.2160p.mkv", "present", "2026-04-01T00:00:00.000Z", "2026-04-02T00:00:00.000Z")
	file(102, 1, "/tv/Vane/S01E02.mkv", "missing", "2026-03-10T00:00:00.000Z", "")
	file(103, 1, "/tv/Vane/S01E02E03.mkv", "present", "2026-02-01T00:00:00.000Z", "2026-02-02T00:00:00.000Z")
	file(104, 1, "/tv/Vane/unmatched.mkv", "present", "2026-03-01T00:00:00.000Z", "")
	file(105, 2, "/m/Harbor Lights.mkv", "present", "2026-03-01T00:00:00.000Z", "2026-03-01T00:00:00.000Z")
	// The 4K library had E01 first, and is the only one with E04.
	file(106, 5, "/tv4k/Vane/S01E01.mkv", "present", "2026-01-15T00:00:00.000Z", "2026-01-16T00:00:00.000Z")
	file(107, 5, "/tv4k/Vane/S01E04.mkv", "present", "2026-05-01T00:00:00.000Z", "2026-05-02T00:00:00.000Z")
	exec(`UPDATE media_files SET movie_id = 7 WHERE id = 105`)
	exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (10, 100), (10, 101), (11, 102), (11, 103), (12, 103), (20, 106), (21, 107)`)
	if _, err := p.UpTo(ctx, 42); err != nil {
		t.Fatal(err)
	}

	rows, err := conn.QueryContext(ctx, `SELECT tmdb_id, season, number, episode_id, arrived_at, quiet FROM episode_arrivals ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var tmdbID, season, number, episode, quiet int64
		var at string
		if err := rows.Scan(&tmdbID, &season, &number, &episode, &at, &quiet); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d S%02dE%02d on %d %s quiet=%d", tmdbID, season, number, episode, at, quiet))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"77 S01E01 on 20 2026-01-15T00:00:00.000Z quiet=1", // in the 4K library first; once, not per library
		"77 S01E02 on 11 2026-02-01T00:00:00.000Z quiet=1", // by the two-episode file, the first to come
		"77 S01E03 on 12 2026-02-01T00:00:00.000Z quiet=1",
		"77 S01E04 on 21 2026-05-01T00:00:00.000Z quiet=1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("arrivals:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A follow keeps to its person; an arrival outlives its episode row
	// and its library.
	exec(`INSERT INTO users (id, name, password_hash) VALUES (5, 'Casey', 'x')`)
	exec(`INSERT INTO show_follows (user_id, tmdb_id, title, since_arrival) VALUES (5, 77, 'Inspector Vane', 3)`)
	exec(`DELETE FROM episodes WHERE id = 12`)
	exec(`DELETE FROM libraries WHERE id = 5`)
	exec(`DELETE FROM users WHERE id = 5`)
	var follows, arrivals, orphans int
	if err := conn.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM show_follows), (SELECT COUNT(*) FROM episode_arrivals),
		(SELECT COUNT(*) FROM episode_arrivals WHERE episode_id IS NULL)`).Scan(&follows, &arrivals, &orphans); err != nil || follows != 0 || arrivals != 4 || orphans != 3 {
		t.Errorf("after deleting: %d follows, %d arrivals (%d without an episode), %v", follows, arrivals, orphans, err)
	}
	if _, err := p.DownTo(ctx, 41); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// Mark show watched used to mark episodes that hadn't aired. Migration 42
// clears those marks, and only those: a mark made here, on an episode no
// library has had a file for, that hadn't aired by the mark's day. An
// aired episode's mark, one with a file in either library, an import's
// mark and progress stay.
func TestMigrationClearsUnairedMarks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 41)
	conn := q.db
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, name, password_hash) VALUES (1, 'Casey', 'x'), (2, 'Robin', 'x')`)
	exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'tv', 'TV', '/tv'), (2, 'tv', 'TV 4K', '/tv4k')`)
	exec(`INSERT INTO shows (id, library_id, tmdb_id, title, genres) VALUES (3, 1, 77, 'Inspector Vane', '[]'), (4, 2, 77, 'Inspector Vane', '[]')`)
	exec(`INSERT INTO seasons (id, show_id, number, name, overview, episode_count) VALUES (5, 3, 1, 'Season 1', '', 7), (6, 4, 1, 'Season 1', '', 7)`)
	exec(`INSERT INTO episodes (id, season_id, show_id, number, title, air_date) VALUES
		(11, 5, 3, 1, 'Here', '2026-01-01'),
		(12, 5, 3, 2, 'Aired, never here', '2026-01-10'),
		(13, 5, 3, 3, 'Aired after the mark', '2026-03-01'),
		(14, 5, 3, 4, 'No date', NULL),
		(15, 5, 3, 5, 'Imported', '2026-03-01'),
		(16, 5, 3, 6, 'In the 4K library', '2026-03-01'),
		(17, 5, 3, 7, 'No date, no guard', ''),
		(26, 6, 4, 6, 'In the 4K library', '2026-03-01')`)
	exec(`INSERT INTO media_files (id, library_id, path, size, mtime, added_at) VALUES (100, 1, '/tv/E01.mkv', 1, '', '2026-01-02T00:00:00.000Z'), (101, 2, '/tv4k/E06.mkv', 1, '', '2026-01-03T00:00:00.000Z')`)
	exec(`INSERT INTO episode_files (episode_id, media_file_id) VALUES (11, 100), (26, 101)`)
	mark := func(user, episode int64, completed int, guard string) {
		t.Helper()
		exec(`INSERT INTO watch_state (user_id, item_type, item_id, position_ms, completed, updated_at) VALUES (?, 'episode', ?, 0, ?, '2026-02-01T12:00:00.000Z')`, user, episode, completed)
		switch guard {
		case "local":
			exec(`INSERT INTO watch_guards (user_id, item_type, item_id, owner, revision) VALUES (?, 'episode', ?, 'local', 1)`, user, episode)
		case "import":
			exec(`INSERT INTO watch_guards (user_id, item_type, item_id, owner, revision, import_run) VALUES (?, 'episode', ?, 'import', 1, 9)`, user, episode)
		}
	}
	for _, ep := range []int64{11, 12, 13, 14, 16} {
		mark(1, ep, 1, "local")
	}
	mark(1, 15, 1, "import")
	mark(1, 17, 1, "")
	mark(2, 13, 0, "local") // progress, not a mark
	if _, err := p.UpTo(ctx, 42); err != nil {
		t.Fatal(err)
	}
	list := func(query string) string {
		t.Helper()
		rows, err := conn.QueryContext(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var user, item int64
			if err := rows.Scan(&user, &item); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%d:%d", user, item))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return strings.Join(out, " ")
	}
	if got, want := list(`SELECT user_id, item_id FROM watch_state ORDER BY user_id, item_id`), "1:11 1:12 1:15 1:16 2:13"; got != want {
		t.Errorf("watch state left: %s, want %s", got, want)
	}
	if got, want := list(`SELECT user_id, item_id FROM watch_guards ORDER BY user_id, item_id`), "1:11 1:12 1:15 1:16 2:13"; got != want {
		t.Errorf("guards left: %s, want %s", got, want)
	}
	if _, err := p.DownTo(ctx, 41); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestMigrationSearchIndex checks that the search index is filled from a
// library that was there before it: every title, its original title and
// the form without hyphens and apostrophes, for tens of thousands of
// episodes at once; that its triggers then follow the tables; and that the
// way down leaves the tables writable. The words themselves are checked
// against the matcher's marks in internal/api (TestSearchIndexWords).
func TestMigrationSearchIndex(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 44)
	conn := q.db
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// found asks the index as search does: for each word, never for a run
	// of words, which the marks between them break.
	found := func(table, words string) (ids []int64) {
		t.Helper()
		rows, err := conn.QueryContext(ctx, fmt.Sprintf(`SELECT rowid FROM %s_search(?) ORDER BY rowid`, table), words)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	count := func(table string) (n int) {
		t.Helper()
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m'), (2, 'tv', 'TV', '/tv')`)
	exec(`INSERT INTO movies (id, library_id, tmdb_id, title, original_title) VALUES
		(7, 1, 949, 'Harbor Lights', NULL), (8, 1, 950, 'Lantern-Man', 'Der Laternen-Mann'), (9, 1, 951, 'Café Soleil', 'Café Soleil')`)
	exec(`INSERT INTO shows (id, library_id, tmdb_id, title) VALUES (3, 2, 77, 'Inspector Vane''s Road')`)
	exec(`INSERT INTO seasons (id, show_id, number) VALUES (4, 3, 1)`)
	// As many episodes as a large library lists: 60,000, a tenth of them
	// with a hyphen to leave out. Under -short, which the race detector's
	// run passes, 3,000: under the detector SQLite's triggers are many
	// times slower, and 60,000 took minutes.
	episodes := int64(60000)
	if testing.Short() {
		episodes = 3000
	}
	exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO episodes (id, season_id, show_id, number, title)
		SELECT i, 4, 3, i, CASE WHEN i % 10 = 0 THEN 'Co-Pilot ' || i ELSE 'Night Ferry ' || i END FROM n`, episodes)

	begin := time.Now()
	if _, err := p.UpTo(ctx, 45); err != nil {
		t.Fatal(err)
	}
	t.Logf("indexed %d episodes in %v", count("episodes"), time.Since(begin).Round(time.Millisecond))
	for _, c := range []struct {
		table, words string
		want         []int64
	}{
		{"movies", `"harbor"`, []int64{7}},
		{"movies", `"lanternman"`, []int64{8}},
		{"movies", `"laternenmann"`, []int64{8}},
		{"movies", `"laternen"`, []int64{8}},
		{"movies", `"cafe" AND "soleil"`, []int64{9}},
		{"shows", `"vanes" AND "road"`, []int64{3}},
		{"episodes", fmt.Sprintf(`"copilot" AND "%d"`, episodes), []int64{episodes}},
		{"episodes", fmt.Sprintf(`"ferry" AND "%d"`, episodes-1), []int64{episodes - 1}},
	} {
		if got := found(c.table, c.words); !slices.Equal(got, c.want) {
			t.Errorf("%s %s found %v, want %v", c.table, c.words, got, c.want)
		}
	}
	if n := count("episodes_search"); int64(n) != episodes {
		t.Errorf("%d episodes in the index", n)
	}
	// The words the index keeps: two unit separators at the start and after
	// each space and line break, and a title with a hyphen a second time
	// without it.
	for id, want := range map[int64]string{
		7: "\x1f\x1fHarbor \x1f\x1fLights\n\x1f\x1f",
		8: "\x1f\x1fLantern-Man\n\x1f\x1fDer \x1f\x1fLaternen-Mann\n\x1f\x1fLanternMan\n\x1f\x1fDer \x1f\x1fLaternenMann",
	} {
		var words string
		if err := conn.QueryRowContext(ctx, `SELECT words FROM movies_search WHERE rowid = ?`, id).Scan(&words); err != nil || words != want {
			t.Errorf("words of movie %d = %q, %v; want %q", id, words, err, want)
		}
	}
	for table, want := range map[string]string{
		"shows WHERE rowid = 3":     "\x1f\x1fInspector \x1f\x1fVane's \x1f\x1fRoad\n\x1f\x1f\n\x1f\x1fInspector \x1f\x1fVanes \x1f\x1fRoad\n\x1f\x1f",
		"episodes WHERE rowid = 10": "\x1f\x1fCo-Pilot \x1f\x1f10\n\x1f\x1fCoPilot \x1f\x1f10",
		"episodes WHERE rowid = 11": "\x1f\x1fNight \x1f\x1fFerry \x1f\x1f11",
	} {
		var words string
		if err := conn.QueryRowContext(ctx, `SELECT words FROM `+strings.Replace(table, " WHERE", "_search WHERE", 1)).Scan(&words); err != nil || words != want {
			t.Errorf("words of %s = %q, %v; want %q", table, words, err, want)
		}
	}

	// The triggers, on the queries of today's schema.
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE movies SET title = 'Harbour Lights' WHERE id = 7`)
	exec(`DELETE FROM movies WHERE id = 9`)
	exec(`DELETE FROM shows WHERE id = 3`) // and its episodes
	if got := found("movies", `"harbor"`); len(got) != 0 {
		t.Errorf("the old title still finds %v", got)
	}
	if got := found("movies", `"harbour"`); !slices.Equal(got, []int64{7}) {
		t.Errorf("the new title finds %v", got)
	}
	if count("movies_search") != 2 || count("shows_search") != 0 || count("episodes_search") != 0 {
		t.Errorf("after deletes the index holds %d movies, %d shows, %d episodes", count("movies_search"), count("shows_search"), count("episodes_search"))
	}

	// Down, and the tables take writes with no index to keep; up again
	// indexes what was written meanwhile.
	if _, err := p.DownTo(ctx, 44); err != nil {
		t.Fatal(err)
	}
	if n := count(`sqlite_master WHERE name LIKE '%\_search%' ESCAPE '\'`); n != 0 {
		t.Errorf("%d tables and triggers of the index left after the way down", n)
	}
	exec(`INSERT INTO movies (id, library_id, tmdb_id, title) VALUES (10, 1, 952, 'Quiet Field')`)
	exec(`UPDATE movies SET title = 'Harbor Lights' WHERE id = 7`)
	if _, err := p.UpTo(ctx, 45); err != nil {
		t.Fatal(err)
	}
	if got := found("movies", `"quiet" AND "field"`); !slices.Equal(got, []int64{10}) {
		t.Errorf("a movie added before the index finds %v", got)
	}
	if got := found("movies", `"harbor"`); !slices.Equal(got, []int64{7}) {
		t.Errorf("a title changed before the index finds %v", got)
	}
}

// Migration 51 copies whether a recording was new or a repeat, and its
// categories, from its listing while the listing is kept, and keeps each
// recording's bytes beside its data.
func TestMigrationRecordingFacts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 46)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := q.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO live_tv_sources (id, device_id, name, address, model, firmware, tuner_count) VALUES ('s', 'd', 'Tuner', 'tuner.test', 'HDHR', '1', 2)`)
	exec(`INSERT INTO live_tv_channels (id, source_id, provider_key, number, name, stream_path, major, minor, last_seen_at) VALUES ('c', 's', 'k', '7.1', 'Seven', '/auto/v7.1', 7, 1, '')`)
	exec(`INSERT INTO live_tv_programmes (id, channel_id, start_at, end_at, title, is_new, is_repeat, categories) VALUES ('kept', 'c', 100, 200, 'Inspector Vane', 0, 1, '["Drama"]')`)
	recording := func(id, programme string, bytes int64) {
		exec(`INSERT INTO live_tv_recordings (id, source_id, channel_id, number, programme_id, start_at, end_at, priority, state, section, data, created_at, updated_at)
			VALUES (?, 's', 'c', '7.1', ?, 100, 200, 1, 'done', 'recorded', ?, 1, 1)`, id, programme, fmt.Sprintf(`{"title":"Inspector Vane","bytes":%d}`, bytes))
	}
	recording("kept", "kept", 4096)
	recording("pruned", "gone", 2048)
	recording("manual", "", 0)
	if _, err := p.UpTo(ctx, 51); err != nil {
		t.Fatal(err)
	}
	type facts struct {
		bytes        int64
		isNew, isRep string
		categories   string
	}
	read := func(id string) facts {
		t.Helper()
		var f facts
		if err := q.db.QueryRowContext(ctx, `SELECT bytes, COALESCE(json_extract(data, '$.new'), 'none'), COALESCE(json_extract(data, '$.repeat'), 'none'), COALESCE(json(json_extract(data, '$.categories')), 'none') FROM live_tv_recordings WHERE id = ?`, id).
			Scan(&f.bytes, &f.isNew, &f.isRep, &f.categories); err != nil {
			t.Fatal(err)
		}
		return f
	}
	if got := read("kept"); got != (facts{4096, "0", "1", `["Drama"]`}) {
		t.Errorf("a recording whose listing is kept: %+v", got)
	}
	if got := read("pruned"); got != (facts{2048, "none", "none", "none"}) {
		t.Errorf("a recording whose listing is gone: %+v", got)
	}
	if got := read("manual"); got != (facts{0, "none", "none", "none"}) {
		t.Errorf("a recording made by time: %+v", got)
	}
	if _, err := p.DownTo(ctx, 46); err != nil {
		t.Fatal(err)
	}
	var data string
	if err := q.db.QueryRowContext(ctx, `SELECT data FROM live_tv_recordings WHERE id = 'kept'`).Scan(&data); err != nil {
		t.Fatal(err)
	}
	if data != `{"title":"Inspector Vane","bytes":4096}` {
		t.Errorf("down left %s", data)
	}
}

// A library from before a library could hold several folders comes up with
// one folder, its own, carrying when it was last scanned and why a scan
// failed. From then on every new library gets its first folder, which
// follows the library's path. Going back leaves the libraries as they were.
func TestMigrationLibraryFolders(t *testing.T) {
	ctx := t.Context()
	p, q := migrateTo(t, 54)
	conn := q.db
	for _, s := range []string{
		`INSERT INTO libraries (id, type, name, path, last_scanned_at) VALUES (1, 'movie', 'Movies', '/media/movies', '2026-11-01T10:00:00.000Z')`,
		`INSERT INTO libraries (id, type, name, path, last_scan_error, last_scan_error_at) VALUES (2, 'tv', 'TV Shows', '/mnt/disk2/tv', 'library root is not accessible', '2026-11-02T10:00:00.000Z')`,
		`INSERT INTO media_files (library_id, path, size, mtime, status, parsed, first_seen_at, added_at, last_seen_at)
		 VALUES (1, '/media/movies/Heat.mkv', 1, 'x', 'present', '{}', 'x', 'x', 'x')`,
	} {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.UpTo(ctx, 55); err != nil {
		t.Fatal(err)
	}
	folders, err := q.ListFolders(ctx)
	if err != nil || len(folders) != 2 {
		t.Fatalf("folders = %+v, %v", folders, err)
	}
	movies, tv := folders[0], folders[1]
	if movies.LibraryID != 1 || movies.Path != "/media/movies" || movies.LastScannedAt == nil || *movies.LastScannedAt != "2026-11-01T10:00:00.000Z" || movies.LastScanError != nil {
		t.Errorf("Movies' folder: %+v", movies)
	}
	if tv.LibraryID != 2 || tv.Path != "/mnt/disk2/tv" || tv.LastScannedAt != nil || tv.LastScanError == nil || tv.LastScanErrorAt == nil {
		t.Errorf("TV Shows' folder: %+v", tv)
	}

	// A library made after it, and one whose path is changed.
	made, err := q.CreateLibrary(ctx, CreateLibraryParams{Type: "movie", Name: "Films", Path: "/media/films"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.UpdateLibrary(ctx, UpdateLibraryParams{Name: "Films", Path: "/media/films-2", ID: made.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.ListLibraryFolders(ctx, made.ID); len(got) != 1 || got[0].Path != "/media/films-2" {
		t.Errorf("a new library's folder after its path changed: %+v", got)
	}

	if _, err := p.DownTo(ctx, 54); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM libraries`).Scan(&n); err != nil || n != 3 {
		t.Errorf("libraries after going back: %d, %v", n, err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_files WHERE library_id = 1`).Scan(&n); err != nil || n != 1 {
		t.Errorf("files after going back: %d, %v", n, err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO libraries (type, name, path) VALUES ('tv', 'More', '/mnt/disk3/tv')`); err != nil {
		t.Errorf("adding a library after going back: %v", err)
	}
}

// Review scores come up empty beside the titles they belong to: movies and
// shows keep TMDB's rating and gain an unknown vote count, a score is kept
// once per title and source, and only movies and shows have them. Going
// back drops the scores and leaves the titles as they were.
func TestMigrationTitleRatings(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 58)
	exec := func(query string, args ...any) error {
		_, err := q.db.ExecContext(ctx, query, args...)
		return err
	}
	must := func(query string, args ...any) {
		t.Helper()
		if err := exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m'), (2, 'tv', 'TV', '/t')`)
	must(`INSERT INTO movies (library_id, tmdb_id, title, genres, rating) VALUES (1, 701, 'Lantern', '[]', 7.4)`)
	must(`INSERT INTO shows (library_id, tmdb_id, title, genres, rating) VALUES (2, 702, 'Harbour', '[]', 8.1)`)
	if _, err := p.UpTo(ctx, 59); err != nil {
		t.Fatal(err)
	}
	var rating float64
	var votes *int64
	if err := q.db.QueryRowContext(ctx, `SELECT rating, rating_votes FROM movies WHERE tmdb_id = 701`).Scan(&rating, &votes); err != nil || rating != 7.4 || votes != nil {
		t.Errorf("movie after up: %v %v %v", rating, votes, err)
	}
	if err := q.db.QueryRowContext(ctx, `SELECT rating, rating_votes FROM shows WHERE tmdb_id = 702`).Scan(&rating, &votes); err != nil || rating != 8.1 || votes != nil {
		t.Errorf("show after up: %v %v %v", rating, votes, err)
	}
	must(`INSERT INTO title_ratings (media_type, tmdb_id, source, value, score) VALUES ('movie', 701, 'tomatoes', 92, 92), ('movie', 701, 'imdb', 7.8, 78)`)
	must(`INSERT INTO title_ratings_fetches (media_type, tmdb_id, fetched_at, lead_source, lead_value) VALUES ('movie', 701, '2026-12-07T12:00:00.000Z', 'tomatoes', 92)`)
	if err := exec(`INSERT INTO title_ratings (media_type, tmdb_id, source, value, score) VALUES ('movie', 701, 'tomatoes', 50, 50)`); err == nil {
		t.Error("a second RT score for one movie")
	}
	if err := exec(`INSERT INTO title_ratings (media_type, tmdb_id, source, value, score) VALUES ('episode', 1, 'imdb', 7, 70)`); err == nil {
		t.Error("a score for an episode")
	}
	if err := exec(`INSERT INTO title_ratings_fetches (media_type, tmdb_id) VALUES ('person', 1)`); err == nil {
		t.Error("a fetch for a person")
	}
	var url string
	var n int64
	if err := q.db.QueryRowContext(ctx, `SELECT url, votes FROM title_ratings WHERE source = 'imdb'`).Scan(&url, &n); err != nil || url != "" || n != 0 {
		t.Errorf("defaults: %q %d %v", url, n, err)
	}
	if _, err := p.DownTo(ctx, 58); err != nil {
		t.Fatal(err)
	}
	if err := exec(`SELECT 1 FROM title_ratings`); err == nil {
		t.Error("scores left after down")
	}
	if err := q.db.QueryRowContext(ctx, `SELECT rating FROM movies WHERE tmdb_id = 701`).Scan(&rating); err != nil || rating != 7.4 {
		t.Errorf("movie after down: %v %v", rating, err)
	}
	if err := exec(`SELECT rating_votes FROM shows`); err == nil {
		t.Error("vote counts left after down")
	}
	if _, err := p.UpTo(ctx, 59); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// Workers' keys are kept by their hashes, one row each, and the workers
// by name, with their settings defaulted; going back removes both.
func TestMigrationWorkers(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 66)
	if _, err := p.UpTo(ctx, 67); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) error {
		_, err := q.db.ExecContext(ctx, query, args...)
		return err
	}
	if err := exec(`INSERT INTO worker_keys (name, hash) VALUES ('cluster', x'01')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO worker_keys (name, hash) VALUES ('again', x'01')`); err == nil {
		t.Error("two keys with one hash")
	}
	if err := exec(`INSERT INTO workers (name, key_id, first_seen, last_seen) VALUES ('node-a', 1, '2026-12-18T10:00:00.000Z', '2026-12-18T10:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	var paused, software int64
	var limit *int64
	var created string
	if err := q.db.QueryRowContext(ctx, `SELECT paused, allow_software, max_plays FROM workers WHERE name = 'node-a'`).Scan(&paused, &software, &limit); err != nil || paused != 0 || software != 0 || limit != nil {
		t.Errorf("a worker's settings by default: %d %d %v %v", paused, software, limit, err)
	}
	if err := q.db.QueryRowContext(ctx, `SELECT created_at FROM worker_keys`).Scan(&created); err != nil || !strings.HasSuffix(created, "Z") {
		t.Errorf("a key's creation: %q %v", created, err)
	}
	if _, err := p.DownTo(ctx, 66); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"workers", "worker_keys"} {
		if err := exec(`SELECT 1 FROM ` + table); err == nil {
			t.Errorf("%s left after going down", table)
		}
	}
	if _, err := p.UpTo(ctx, 67); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// Machines' own keys: the keys and workers that were there stay as they
// were, with no machine, public key, machine ID, install or system, and
// going down takes the columns away again.
func TestMigrationWorkerMachineKeys(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 67)
	exec := func(query string, args ...any) error {
		_, err := q.db.ExecContext(ctx, query, args...)
		return err
	}
	if err := exec(`INSERT INTO worker_keys (name, hash) VALUES ('cluster', x'01')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO workers (name, key_id, first_seen, last_seen) VALUES ('node-a', 1, '2026-12-18T10:00:00.000Z', '2026-12-18T10:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	// Limits of plays at once an earlier server took, up to 64.
	for name, plays := range map[string]int{"many": 64, "most": 16, "few": 5} {
		if err := exec(`INSERT INTO workers (name, key_id, first_seen, last_seen, max_plays) VALUES (?, 1, '2026-12-18T10:00:00.000Z', '2026-12-18T10:00:00.000Z', ?)`, name, plays); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.UpTo(ctx, 68); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]*int64{"many": new(int64(16)), "most": new(int64(16)), "few": new(int64(5)), "node-a": nil} {
		var plays *int64
		if err := q.db.QueryRowContext(ctx, `SELECT max_plays FROM workers WHERE name = ?`, name).Scan(&plays); err != nil ||
			(plays == nil) != (want == nil) || plays != nil && *plays != *want {
			show := func(n *int64) string {
				if n == nil {
					return "NULL"
				}
				return strconv.FormatInt(*n, 10)
			}
			t.Errorf("%s's plays at once: %s, want %s, %v", name, show(plays), show(want), err)
		}
	}
	var machine, machineID *string
	var public []byte
	var install, system, workerMachine string
	if err := q.db.QueryRowContext(ctx, `SELECT machine, public_key, machine_id FROM worker_keys WHERE id = 1`).Scan(&machine, &public, &machineID); err != nil ||
		machine != nil || public != nil || machineID != nil {
		t.Errorf("a key made for files: machine %v, public key %x, machine ID %v, %v", machine, public, machineID, err)
	}
	if err := q.db.QueryRowContext(ctx, `SELECT install, system, machine_id FROM workers WHERE name = 'node-a'`).Scan(&install, &system, &workerMachine); err != nil ||
		install != "" || system != "" || workerMachine != "" {
		t.Errorf("a worker that joined before: %q %q %q %v", install, system, workerMachine, err)
	}
	if err := exec(`INSERT INTO worker_keys (name, hash, machine, public_key, machine_id) VALUES ('mini', x'02', 'mini', x'03', 'm1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 67); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"machine", "public_key", "machine_id"} {
		if err := exec(`SELECT ` + column + ` FROM worker_keys`); err == nil {
			t.Errorf("worker_keys.%s left after going down", column)
		}
	}
	for _, column := range []string{"install", "system", "machine_id"} {
		if err := exec(`SELECT ` + column + ` FROM workers`); err == nil {
			t.Errorf("workers.%s left after going down", column)
		}
	}
	if _, err := p.UpTo(ctx, 68); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// Migration 68 gives the workers keys made before it 30 days to be bound
// to the key pairs they stand for by a worker's proof: it stamps them, and
// no other row, with when that ends. They keep their SHA-256 until bound.
func TestMigrationWorkerKeysBindBy(t *testing.T) {
	t.Parallel()
	provider, q := migrateTo(t, 67)
	ctx := t.Context()
	hash := []byte("0123456789abcdef0123456789abcdef")
	if _, err := q.db.ExecContext(ctx, `INSERT INTO worker_keys (name, hash) VALUES ('cluster', ?)`, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 68); err != nil {
		t.Fatal(err)
	}
	if _, err := q.db.ExecContext(ctx, `INSERT INTO worker_keys (name, hash, machine, public_key) VALUES ('Mac mini', ?, 'Mac mini', ?)`, []byte("machine's hash, 32 bytes long..."), hash); err != nil {
		t.Fatal(err)
	}
	var kept []byte
	var public []byte
	var sharedID, bindBy *string
	err := q.db.QueryRowContext(ctx, `SELECT hash, public_key, shared_id, bind_by FROM worker_keys WHERE name = 'cluster'`).Scan(&kept, &public, &sharedID, &bindBy)
	if err != nil || string(kept) != string(hash) || public != nil || sharedID != nil || bindBy == nil {
		t.Fatalf("a key made before: hash %q public %x named %v bind by %v, %v", kept, public, sharedID, bindBy, err)
	}
	if until := time.Until(ParseTime(*bindBy)); until < 29*24*time.Hour || until > 31*24*time.Hour {
		t.Errorf("bound by %s, %v from now", *bindBy, until)
	}
	var stamped int
	if err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM worker_keys WHERE bind_by IS NOT NULL`).Scan(&stamped); err != nil || stamped != 1 {
		t.Errorf("%d keys stamped, %v", stamped, err)
	}
	if _, err := provider.DownTo(ctx, 67); err != nil {
		t.Fatal(err)
	}
}

// Migration 69 has the files whose seek thumbnails ran out of time tried
// once more, and leaves the thumbnails made and the other failures.
func TestMigrationRetriesTimedOutThumbnails(t *testing.T) {
	t.Parallel()
	provider, q := migrateTo(t, 68)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := q.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m')`)
	for id, r := range map[int]struct{ status, err string }{
		1: {"failed", "sheet 0 took over 30m0s"},
		2: {"failed", "sheet 12 took over 30m0s"},
		3: {"failed", "ffmpeg: Decoding error: Invalid data found when processing input"},
		4: {"done", ""},
	} {
		exec(`INSERT INTO media_files (id, library_id, path, size, mtime, added_at) VALUES (?, 1, ?, 1, '', '2026-12-01T00:00:00.000Z')`, id, fmt.Sprintf("/m/%d.mkv", id))
		exec(`INSERT INTO trickplay (media_file_id, version, algo_version, file_size, file_mtime, tone_map, status, interval_ms, width, height, columns, rows, tiles, sheets, bytes, error)
			VALUES (?, 'v', 1, 1, '', 'sdr', ?, 10000, 0, 0, 10, 10, 0, 0, 0, ?)`, id, r.status, r.err)
	}
	if _, err := provider.UpTo(ctx, 69); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := q.db.QueryRowContext(ctx, `SELECT group_concat(media_file_id, ',') FROM (SELECT media_file_id FROM trickplay ORDER BY media_file_id)`).Scan(&left); err != nil || left != "3,4" {
		t.Errorf("thumbnail rows left for files %s, %v, want 3,4", left, err)
	}
	if _, err := provider.DownTo(ctx, 68); err != nil {
		t.Fatal(err)
	}
}

// Migration 70 says nothing of how an earlier play went, and takes a play's
// events away with it.
func TestMigrationKeepsHowPlaysWent(t *testing.T) {
	t.Parallel()
	provider, q := migrateTo(t, 69)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := q.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO history_items (id, item_type, item_id, title) VALUES (1, 'movie', 1, 'Heat')`)
	exec(`INSERT INTO plays (id, public_id, user_name, history_item_id, item_type, started_at, last_seen_at, mode, local_day, local_hour, local_weekday, group_id, buffering_ms)
		VALUES (1, 'a', 'ann', 1, 'movie', '2026-12-01T20:00:00.000Z', '2026-12-01T21:00:00.000Z', 'direct', '2026-12-01', 20, 2, 1, 9000)`)
	if _, err := provider.UpTo(ctx, 70); err != nil {
		t.Fatal(err)
	}
	var said, events int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(COALESCE(waits, waited_ms, startup_ms, group_waits, group_waited_ms, group_startup_ms)) FROM plays`).Scan(&said); err != nil || said != 0 {
		t.Errorf("%d earlier plays say how they went, %v", said, err)
	}
	exec(`INSERT INTO play_events (play_id, n, kind, at, position_ms, waited_ms) VALUES (1, 1, 'wait', '2026-12-01T20:10:00.000Z', 600000, 9000)`)
	exec(`DELETE FROM plays WHERE id = 1`)
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM play_events`).Scan(&events); err != nil || events != 0 {
		t.Errorf("%d events outlived their play, %v", events, err)
	}
	if _, err := provider.DownTo(ctx, 69); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 70); err != nil {
		t.Fatal(err)
	}
}

// Migration 75 has the history let go of an id once another title has it,
// and not before: not when the title is deleted, nor when one that is there
// is saved again.
func TestMigrationHistoryOfDeletedTitles(t *testing.T) {
	t.Parallel()
	provider, q := migrateTo(t, 75)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := q.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	history := func(when, want string) {
		t.Helper()
		var got string
		if err := q.db.QueryRowContext(ctx, `SELECT group_concat(id || ' ' || item_type || ' ' || item_id || ' ' || COALESCE(movie_id, '-') || ' ' || COALESCE(show_id, '-') || ' ' || title, ', ')
			FROM (SELECT * FROM history_items ORDER BY id)`).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q, want %q (%v)", when, got, want, err)
		}
	}
	movie := func(tmdb int64, title string) {
		t.Helper()
		if _, err := q.UpsertMovie(ctx, UpsertMovieParams{LibraryID: 1, TmdbID: tmdb, Title: title, Genres: "[]", Credits: "{}"}); err != nil {
			t.Fatal(err)
		}
	}
	show := func(tmdb int64, title string) {
		t.Helper()
		if _, err := q.UpsertShow(ctx, UpsertShowParams{LibraryID: 2, TmdbID: tmdb, Title: title, Genres: "[]", Credits: "{}"}); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/m'), (2, 'tv', 'TV', '/tv')`)
	movie(1, "Kept")
	movie(2, "Old")
	show(1, "Old show")
	exec(`INSERT INTO seasons (id, show_id, number) VALUES (1, 1, 1)`)
	exec(`INSERT INTO episodes (id, season_id, show_id, number, title) VALUES (1, 1, 1, 1, 'One')`)
	exec(`INSERT INTO history_items (id, item_type, item_id, movie_id, show_id, title) VALUES
		(11, 'movie', 1, 1, NULL, 'Kept'), (12, 'movie', 2, 2, NULL, 'Old'), (13, 'episode', 1, NULL, 1, 'One'), (14, 'file', 2, NULL, NULL, 'clip')`)
	play := func(id, item, group int64, latest bool, stopped any) {
		t.Helper()
		exec(`INSERT INTO plays (id, public_id, user_name, history_item_id, item_type, show_id, started_at, stopped_at, last_seen_at, mode, local_day, local_hour, local_weekday, group_id, group_latest)
			VALUES (?1, ?1, 'ann', ?2, 'episode', 1, '2026-12-01T20:00:00.000Z', ?3, '', 'direct', '2026-12-01', 20, 2, NULLIF(?4, 0), ?5)`, id, item, stopped, group, latest)
	}
	// One viewing in two sittings, and one still going on.
	play(1, 13, 1, false, "2026-12-01T21:00:00.000Z")
	play(2, 13, 1, true, "2026-12-01T22:00:00.000Z")
	play(3, 13, 0, false, nil)

	const before = "11 movie 1 1 - Kept, 12 movie 2 2 - Old, 13 episode 1 - 1 One, 14 file 2 - - clip"
	movie(2, "Old, renamed")
	show(1, "Old show, renamed")
	exec(`DELETE FROM movies WHERE id = 2`)
	exec(`DELETE FROM shows WHERE id = 1`)
	history("saved again, then deleted", before)

	movie(3, "New")
	show(3, "New show")
	const after = "11 movie 1 1 - Kept, 12 movie -12 - - Old, 13 episode -13 - - One, 14 file 2 - - clip"
	history("with their ids taken", after)
	var ids, shows int
	if err := q.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM movies m, shows s WHERE m.tmdb_id = 3 AND m.id = 2 AND s.tmdb_id = 3 AND s.id = 1), COUNT(show_id) FROM plays`).Scan(&ids, &shows); err != nil || ids != 1 || shows != 0 {
		t.Errorf("the new ones have the old ids: %d; %d plays still name the old show (%v)", ids, shows, err)
	}

	// Nothing is looked for by reading the history or the plays through: a
	// first scan adds every title there is.
	rows, err := q.db.QueryContext(ctx, `SELECT name, sql FROM sqlite_master WHERE type = 'trigger' AND name LIKE '%_leave_old_history'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	triggers := map[string]string{}
	for rows.Next() {
		var name, body string
		if err := rows.Scan(&name, &body); err != nil {
			t.Fatal(err)
		}
		triggers[name] = body
	}
	if err := rows.Err(); err != nil || len(triggers) != 3 {
		t.Fatalf("triggers %v (%v)", triggers, err)
	}
	updates := 0
	for name, body := range triggers {
		_, body, _ = strings.Cut(body, "BEGIN")
		for update := range strings.SplitSeq(strings.TrimSuffix(strings.TrimSpace(body), "END"), ";") {
			if update = strings.TrimSpace(update); update == "" {
				continue
			}
			updates++
			steps := explainWithArgs(t, q.db, strings.ReplaceAll(update, "NEW.id", "1"))
			if len(steps) == 0 || slices.ContainsFunc(steps, func(s string) bool { return strings.HasPrefix(s, "SCAN") }) {
				t.Errorf("%s reads a table through: %q", name, steps)
			}
		}
	}
	if updates != 5 {
		t.Errorf("%d updates in the triggers, want 5", updates)
	}

	if _, err := provider.DownTo(ctx, 74); err != nil {
		t.Fatal(err)
	}
	history("back down", after)
	if _, err := provider.UpTo(ctx, 75); err != nil {
		t.Fatal(err)
	}
}

// An account made before what admins have seen was kept has seen nothing,
// so its admin is shown every feature once; going back drops the columns.
func TestMigrationFeaturesSeen(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, q := migrateTo(t, 76)
	id := insertUser(t, q, "synthetic-admin", 1)
	if _, err := p.UpTo(ctx, 77); err != nil {
		t.Fatal(err)
	}
	seen, err := q.GetFeaturesSeen(ctx, id)
	if err != nil || seen != (GetFeaturesSeenRow{}) {
		t.Fatalf("an account from before has seen %+v (%v)", seen, err)
	}
	if err := q.MarkFeaturesSeen(ctx, MarkFeaturesSeenParams{ID: id, Page: 1, Version: "v3.6.0"}); err != nil {
		t.Fatal(err)
	}
	if seen, _ := q.GetFeaturesSeen(ctx, id); seen != (GetFeaturesSeenRow{FeaturesSeenPage: "v3.6.0"}) {
		t.Errorf("after the page: %+v", seen)
	}
	if err := q.MarkFeaturesSeen(ctx, MarkFeaturesSeenParams{ID: id, SetupStrip: 1, Version: "v3.6.1"}); err != nil {
		t.Fatal(err)
	}
	if seen, _ := q.GetFeaturesSeen(ctx, id); seen != (GetFeaturesSeenRow{FeaturesSeenPage: "v3.6.0", FeaturesSeenSetupStrip: "v3.6.1"}) {
		t.Errorf("after setup's steps: %+v", seen)
	}
	// An account made now has seen the version that made it, but for
	// setup's steps, which it still has to do. CreateUser reads every
	// column of today's users, so the database goes to the latest first.
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	made, err := q.CreateUser(ctx, CreateUserParams{Name: "synthetic-new-admin", PasswordHash: "x", IsAdmin: 1, FeaturesSeenPage: "v3.6.1", FeaturesSeenStrip: "v3.6.1"})
	if err != nil {
		t.Fatal(err)
	}
	if seen, _ := q.GetFeaturesSeen(ctx, made.ID); seen != (GetFeaturesSeenRow{FeaturesSeenPage: "v3.6.1", FeaturesSeenStrip: "v3.6.1"}) {
		t.Errorf("an account made now: %+v", seen)
	}
	if _, err := p.DownTo(ctx, 76); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('users') WHERE name LIKE 'features_seen%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("after going back, %d columns (%v)", n, err)
	}
}

// The timings people saved until now were made on subtitles as they came,
// and a person can have one more for each version the server makes. Going
// back keeps the first and drops the others, which the old server would
// have added to the wrong times.
func TestMigrationSubtitleChecks(t *testing.T) {
	t.Parallel()
	p, q := migrateTo(t, 77)
	ctx := t.Context()
	exec := func(query string, args ...any) error {
		_, err := q.db.ExecContext(ctx, query, args...)
		return err
	}
	must := func(query string, args ...any) {
		t.Helper()
		if err := exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	user := insertUser(t, q, "Casey", 0)
	must(`INSERT INTO libraries (id, type, name, path) VALUES (1, 'movie', 'Movies', '/fictional')`)
	must(`INSERT INTO media_files (id, library_id, path, size, mtime, added_at, parsed, last_seen_at) VALUES (1, 1, '/fictional/The Quiet Station.mkv', 5, 'x', 'x', '{}', 'x')`)
	must(`INSERT INTO downloaded_subtitles (media_file_id, provider, provider_file_id, language, release, path) VALUES (1, 'opensubtitles', '7', 'en', 'r', '/fictional/7.srt')`)
	must(`INSERT INTO subtitle_timing (user_id, file_id, track_key, timing_ms, file_size) VALUES (?, 1, 'd1', 1500, 5), (NULL, 1, 'd1', 900, 5)`, user)
	timings := func() string {
		t.Helper()
		rows, err := q.db.QueryContext(ctx, `SELECT timing_ms FROM subtitle_timing ORDER BY timing_ms`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []int64
		for rows.Next() {
			var ms int64
			if err := rows.Scan(&ms); err != nil {
				t.Fatal(err)
			}
			out = append(out, ms)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(out)
	}

	if _, err := p.UpTo(ctx, 78); err != nil {
		t.Fatal(err)
	}
	var base, fps float64
	if err := q.db.QueryRowContext(ctx, `SELECT max(t.base), max(d.fps) FROM subtitle_timing t, downloaded_subtitles d`).Scan(&base, &fps); err != nil || base != 0 || fps != 0 {
		t.Fatalf("what was kept: base %v, fps %v, %v", base, fps, err)
	}
	must(`INSERT INTO subtitle_timing (user_id, file_id, track_key, base, timing_ms, file_size) VALUES (?, 1, 'd1', 1, 200, 5), (NULL, 1, 'd1', 1, 100, 5)`, user)
	for _, owner := range []any{user, nil} {
		if exec(`INSERT INTO subtitle_timing (user_id, file_id, track_key, base, timing_ms, file_size) VALUES (?, 1, 'd1', 1, 300, 5)`, owner) == nil {
			t.Errorf("a second timing of one version for %v", owner)
		}
	}
	must(`INSERT INTO subtitle_corrections (file_id, track_key, base, speed, shift_ms, subtitle_size, subtitle_mtime) VALUES (1, 'd1', 1, 1.0427, 2000, 1, 1)`)
	must(`INSERT INTO subtitle_checks (file_id, track_key, file_size, subtitle_size, subtitle_mtime, method, answer, base) VALUES (1, 'd1', 5, 1, 1, 1, 'corrected', 1)`)
	if got := timings(); got != "[100 200 900 1500]" {
		t.Errorf("timings = %s", got)
	}

	if _, err := p.DownTo(ctx, 77); err != nil {
		t.Fatal(err)
	}
	if got := timings(); got != "[900 1500]" {
		t.Errorf("timings after going back = %s", got)
	}
	if exec(`INSERT INTO subtitle_timing (user_id, file_id, track_key, timing_ms, file_size) VALUES (NULL, 1, 'd1', 1, 5)`) == nil {
		t.Error("two shared timings for one track after going back")
	}
	if _, err := p.UpTo(ctx, 78); err != nil {
		t.Fatal(err)
	}
	// What was found goes with the file.
	must(`INSERT INTO subtitle_checks (file_id, track_key, file_size, subtitle_size, subtitle_mtime, method, answer) VALUES (1, 'd1', 5, 1, 1, 1, 'not_this')`)
	must(`DELETE FROM media_files WHERE id = 1`)
	var left int
	if err := q.db.QueryRowContext(ctx, `SELECT count(*) FROM subtitle_checks`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d checks left of a file that is gone, %v", left, err)
	}
}
