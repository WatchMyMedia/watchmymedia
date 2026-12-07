package watchstate

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
)

// queued is a row waiting to be sent to Plex, as the tests compare them.
type queued struct {
	connection int64
	itemType   string
	itemID     int64
	kind       string
}

// sendTo links the user to a Plex person on a new connection, with the
// admin's switch as given.
func (f *fixture) sendTo(t *testing.T, user int64, on bool) int64 {
	t.Helper()
	var n int64
	if err := f.conn.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM plex_connections`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	machine := fmt.Sprintf("fictional-%d", n+1)
	res, err := f.conn.ExecContext(f.ctx, `INSERT INTO plex_connections (machine_identifier, origin, owner_plex_id) VALUES (?, 'http://plex.test', 701)`, machine)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := f.conn.ExecContext(f.ctx, `INSERT INTO plex_user_links (connection_id, plex_user_id, kind, user_id, send_watched) VALUES (?, 702, 'account', ?, ?)`, id, user, db.BoolInt(on)); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *fixture) queued(t *testing.T, user int64) []queued {
	t.Helper()
	rows, err := f.conn.QueryContext(f.ctx, `SELECT connection_id, item_type, item_id, kind FROM plex_send_queue WHERE user_id = ? AND status = 'waiting' ORDER BY connection_id, item_type, item_id`, user)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []queued
	for rows.Next() {
		var q queued
		if err := rows.Scan(&q.connection, &q.itemType, &q.itemID, &q.kind); err != nil {
			t.Fatal(err)
		}
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *fixture) finish(t *testing.T, user int64, target Target) {
	t.Helper()
	if _, err := f.s.Report(f.ctx, Progress{UserID: user, ItemType: target.ItemType, ItemIDs: []int64{target.ItemID}, FileID: f.file,
		DurationMs: 600_000, Completed: true, Playing: true}); err != nil {
		t.Fatal(err)
	}
}

// Each change in the rules for what is sent to Plex, one at a time: what
// a person does here queues a row, in the change's own transaction, and
// nothing queues for anyone who isn't sending.
func TestMarksMadeHereQueueForPlex(t *testing.T) {
	f := setup(t)
	conn := f.sendTo(t, f.user, true)
	other := f.newUser(t, "not sending")
	f.sendTo(t, other, false)
	nobody := f.newUser(t, "not linked")
	a, b, c := f.movie(t), f.movie(t), f.movie(t)

	// A play's report turning an item watched queues a play; the reports
	// while the credits roll don't.
	f.report(t, f.user, a, 60_000)
	if got := f.queued(t, f.user); len(got) != 0 {
		t.Fatalf("unfinished play queued %v", got)
	}
	f.finish(t, f.user, a)
	f.finish(t, f.user, a)
	if got := f.queued(t, f.user); !slices.Equal(got, []queued{{conn, Movie, a.ItemID, SendPlay}}) {
		t.Fatalf("play queued %v", got)
	}
	// Mark as watched on an item not watched queues a mark; on one
	// already watched, nothing.
	if err := f.s.MarkWatched(f.ctx, f.user, Movie, b.ItemID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkWatched(f.ctx, f.user, Movie, a.ItemID); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); !slices.Equal(got, []queued{{conn, Movie, a.ItemID, SendPlay}, {conn, Movie, b.ItemID, SendMark}}) {
		t.Fatalf("mark queued %v", got)
	}
	// Unwatching drops a row still waiting; a rewatch to the end queues a
	// play again.
	if err := f.s.MarkUnwatched(f.ctx, f.user, Movie, b.ItemID); err != nil {
		t.Fatal(err)
	}
	f.report(t, f.user, a, 10_000)
	f.finish(t, f.user, a)
	if got := f.queued(t, f.user); !slices.Equal(got, []queued{{conn, Movie, a.ItemID, SendPlay}}) {
		t.Fatalf("after unwatch and rewatch %v", got)
	}
	// Nobody else's marks queue: not linked, or linked without sending.
	for _, u := range []int64{other, nobody} {
		if err := f.s.MarkWatched(f.ctx, u, Movie, c.ItemID); err != nil {
			t.Fatal(err)
		}
		f.finish(t, u, b)
		if got := f.queued(t, u); len(got) != 0 {
			t.Fatalf("user %d queued %v", u, got)
		}
	}
	// Hiding from Continue watching, and bringing back, queue nothing.
	before := len(f.queued(t, f.user))
	if err := f.s.Hide(f.ctx, f.user, Movie, a.ItemID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Unhide(f.ctx, f.user, Movie, a.ItemID); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); len(got) != before {
		t.Fatalf("hide queued %v", got)
	}
}

// A season or show marked watched queues a mark for each episode it turns
// watched, and clearing it drops what still waits.
func TestSeasonsAndShowsQueueEachEpisode(t *testing.T) {
	f := setup(t)
	conn := f.sendTo(t, f.user, true)
	show, seasons, eps := f.show(t, 2, 2)
	// One episode watched already: it isn't queued again.
	if err := f.s.MarkWatched(f.ctx, f.user, Episode, eps[0][0].ItemID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.MarkSeason(f.ctx, f.user, seasons[0], true); err != nil {
		t.Fatal(err)
	}
	want := []queued{{conn, Episode, eps[0][0].ItemID, SendMark}, {conn, Episode, eps[0][1].ItemID, SendMark}}
	if got := f.queued(t, f.user); !slices.Equal(got, want) {
		t.Fatalf("season queued %v, want %v", got, want)
	}
	if err := f.s.MarkShow(f.ctx, f.user, show, true); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); len(got) != 4 {
		t.Fatalf("show queued %v", got)
	}
	if err := f.s.MarkSeason(f.ctx, f.user, seasons[1], false); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); !slices.Equal(got, want) {
		t.Fatalf("cleared season left %v", got)
	}
	if err := f.s.MarkShow(f.ctx, f.user, show, false); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); len(got) != 0 {
		t.Fatalf("cleared show left %v", got)
	}
}

// An offline play or mark applied when the device is back queues as it
// would have, with the device's own time; an offline unwatch drops it.
func TestOfflineChangesQueueWithTheirTime(t *testing.T) {
	f := setup(t)
	conn := f.sendTo(t, f.user, true)
	a, b := f.movie(t), f.movie(t)
	at := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	if _, err := f.s.ReportAt(f.ctx, Progress{UserID: f.user, ItemType: Movie, ItemIDs: []int64{a.ItemID}, FileID: f.file, DurationMs: 1, Completed: true}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.MarkAt(f.ctx, f.user, Movie, []int64{b.ItemID}, true, at); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); !slices.Equal(got, []queued{{conn, Movie, a.ItemID, SendPlay}, {conn, Movie, b.ItemID, SendMark}}) {
		t.Fatalf("offline queued %v", got)
	}
	var changed string
	if err := f.conn.QueryRowContext(f.ctx, `SELECT changed_at FROM plex_send_queue WHERE item_id = ?`, a.ItemID).Scan(&changed); err != nil {
		t.Fatal(err)
	}
	if changed != db.FormatTime(at) {
		t.Fatalf("changed at %s, want the device's %s", changed, db.FormatTime(at))
	}
	if _, err := f.s.MarkAt(f.ctx, f.user, Movie, []int64{b.ItemID}, false, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); !slices.Equal(got, []queued{{conn, Movie, a.ItemID, SendPlay}}) {
		t.Fatalf("offline unwatch left %v", got)
	}
}

// What an import does never goes back to Plex: importing, importing with
// checks, undoing and rematches queue nothing.
func TestImportsNeverQueue(t *testing.T) {
	f := setup(t)
	f.sendTo(t, f.user, true)
	a, b, c := f.movie(t), f.movie(t), f.movie(t)
	if got := f.importOne(t, f.user, 7, a); got != Applied {
		t.Fatalf("import %v", got)
	}
	if _, err := f.s.ImportChecked(f.ctx, f.user, 8, []Target{b}, nil, nil); err != nil {
		t.Fatal(err)
	}
	g, _ := f.current(t, f.user, a)
	if _, _, err := f.s.UndoImport(f.ctx, f.user, 7, []UndoTarget{{Target: a, Revision: g.Revision}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Move(f.ctx, Movie, []Move{{From: b.ItemID, To: c.ItemID}}); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t, f.user); len(got) != 0 {
		t.Fatalf("imports queued %v", got)
	}
}

// A person sending to two Plex servers gets a row for each, and a later
// change replaces each waiting one.
func TestEachServerGetsItsOwnRow(t *testing.T) {
	f := setup(t)
	one, two := f.sendTo(t, f.user, true), f.sendTo(t, f.user, true)
	a := f.movie(t)
	if err := f.s.MarkWatched(f.ctx, f.user, Movie, a.ItemID); err != nil {
		t.Fatal(err)
	}
	f.report(t, f.user, a, 1_000)
	f.finish(t, f.user, a)
	if got := f.queued(t, f.user); !slices.Equal(got, []queued{{one, Movie, a.ItemID, SendPlay}, {two, Movie, a.ItemID, SendPlay}}) {
		t.Fatalf("queued %v", got)
	}
}
