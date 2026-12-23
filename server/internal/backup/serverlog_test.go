package backup

import (
	"testing"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/settings"
)

// The log's key, the hour it reads in and the kept lines are the running
// server's: an archive has none of them, and a server restored from it
// still gives its new lines higher ids.
func TestArchiveLeavesOutTheServersLog(t *testing.T) {
	dir := t.TempDir()
	conn := dbtest.OpenPath(t, dir+"/watchmymedia.db")
	q := db.New(conn)
	ctx := t.Context()
	u, err := q.CreateUser(ctx, db.CreateUserParams{Name: "alex", PasswordHash: "unused", IsAdmin: 1})
	if err != nil {
		t.Fatal(err)
	}
	const at = "2026-12-01T20:00:00.000Z"
	run, err := q.StartLogRun(ctx, db.StartLogRunParams{Parts: "[]", StartedAt: at, StartedBy: &u.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.PutLogKey(ctx, db.PutLogKeyParams{TokenHash: "fictional-hash", Hint: "abcd", Name: "Mac", RunID: run.ID, UserID: u.ID, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.PutLogFound(ctx, db.PutLogFoundParams{RunID: run.ID, Kind: "mark", FirstAt: at, LastAt: at, Lines: "[1]"}); err != nil {
		t.Fatal(err)
	}
	line := db.AddLogLineParams{At: at, Part: "library", Area: "library", Source: "server", Text: "a line"}
	for range 3 {
		if _, err := q.AddLogLine(ctx, line); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.New(q).Set(ctx, settings.KeyDetailedLog, `[{"run":1}]`); err != nil {
		t.Fatal(err)
	}

	_, restored := archivedDatabase(t, conn, dir)
	for _, table := range []string{"log_key", "log_runs", "log_found", "log_lines"} {
		var n int
		if err := restored.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil || n != 0 { //nolint:gosec // the names above
			t.Errorf("%s has %d rows, %v", table, n, err)
		}
	}
	rq := db.New(restored)
	if v, _ := settings.New(rq).Get(ctx, settings.KeyDetailedLog, ""); v != "" {
		t.Errorf("detailed logging is on in the archive: %q", v)
	}
	if id, err := rq.AddLogLine(ctx, line); err != nil || id != 4 {
		t.Errorf("the next line has id %d, %v", id, err)
	}
}
