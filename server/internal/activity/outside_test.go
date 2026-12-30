package activity

import (
	"strings"
	"testing"
	"time"
)

func TestPlayedFromOutside(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	tr, c, conn := newTracker(t, noMin())
	ask := func() bool {
		t.Helper()
		found, err := tr.PlayedFromOutside(ctx, 30)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if ask() {
		t.Fatal("no plays, yet from outside")
	}
	// At home and on the tailnet are not outside.
	play(t, tr, c, playOpts{user: 1, item: movie(1, "Heat"), length: time.Minute, ip: "192.168.1.20"})
	play(t, tr, c, playOpts{user: 1, item: movie(1, "Heat"), length: time.Minute, ip: "100.101.102.103"})
	if ask() {
		t.Fatal("plays at home and on the tailnet counted as outside")
	}
	// A play with no address, as one through a proxy that names nobody, is
	// kept as remote, and isn't from outside, running or ended.
	hidden, err := tr.Begin(ctx, Start{UserID: 2, UserName: "bob", RecordHistory: true, Device: DeviceFrom("dev-h", "", "", "", "", "test"),
		Item: movie(3, "Hidden"), DurationMs: time.Hour.Milliseconds(), Stream: Stream{Mode: "direct"}})
	if err != nil {
		t.Fatal(err)
	}
	if ask() {
		t.Fatal("a running play with no address counted as outside")
	}
	c.add(time.Minute)
	if _, err := tr.Heartbeat(ctx, hidden, 2, 0, Report{PositionMs: 60_000, State: StateStopped}); err != nil {
		t.Fatal(err)
	}
	var remote int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_daily WHERE network = 'remote'`).Scan(&remote); err != nil || remote == 0 {
		t.Fatalf("the play with no address isn't in the day's remote total (%d, %v)", remote, err)
	}
	if ask() {
		t.Fatal("an ended play with no address counted as outside")
	}
	// A play from the internet counts while it runs, before it is in the
	// day's totals.
	id, err := tr.Begin(ctx, Start{UserID: 2, UserName: "bob", RecordHistory: true, Device: DeviceFrom("dev-b", "", "", "", "", "test"),
		IP: mustAddr("203.0.113.9"), Item: movie(2, "Ronin"), DurationMs: time.Hour.Milliseconds(), Stream: Stream{Mode: "direct"}})
	if err != nil {
		t.Fatal(err)
	}
	if !ask() {
		t.Fatal("a play from the internet that is running didn't count")
	}
	c.add(time.Minute)
	if _, err := tr.Heartbeat(ctx, id, 2, 0, Report{PositionMs: 60_000, State: StateStopped}); err != nil {
		t.Fatal(err)
	}
	if !ask() {
		t.Fatal("a play from the internet that ended didn't count")
	}
	// 30 days on, it is the 31st day back and no longer counts.
	c.add(30 * 24 * time.Hour)
	if ask() {
		t.Fatal("a play from outside 30 days ago still counted")
	}
	if found, err := tr.PlayedFromOutside(ctx, 31); err != nil || !found {
		t.Fatalf("31 days back = %v, %v; want the play", found, err)
	}

	// Read by keys and indexes alone, without statistics, as the server
	// never runs ANALYZE.
	rows, err := conn.QueryContext(ctx, "EXPLAIN QUERY PLAN "+outsideSQL, "2026-10-01")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(plan, "\n")
	if strings.Contains(strings.ReplaceAll(joined, "SCAN CONSTANT ROW", ""), "SCAN") || !strings.Contains(joined, "activity_daily USING PRIMARY KEY") ||
		!strings.Contains(joined, "plays USING INDEX plays_day_idx (local_day=?)") || !strings.Contains(joined, "plays_open_idx") {
		t.Errorf("plan reads more than it needs:\n%s", joined)
	}
}
