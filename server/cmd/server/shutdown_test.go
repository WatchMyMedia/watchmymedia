package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/serverlog"
	"watchmymedia/server/internal/settings"
)

// closer stands in for the workers server or the database, noting when
// it is closed and holding Close until hold is closed.
type closer struct {
	name  string
	hold  chan struct{}
	order chan string
}

func (c closer) Close() {
	c.order <- c.name + " closing"
	if c.hold != nil {
		<-c.hold
	}
	c.order <- c.name + " closed"
}

type database struct{ closer }

func (d database) Close() error {
	d.closer.Close()
	return nil
}

// serve closes the database only once the workers server's Close has
// returned: it waits for what it still writes, a left worker's record,
// which a closed database would refuse. Activity and then the kept log stop
// in between, so the log has that worker's line. And with none made (serve
// returned before), the database still closes.
func TestDatabaseClosesAfterTheWorkersServer(t *testing.T) {
	order := make(chan string, 8)
	hold := make(chan struct{})
	last := &lastToClose{workers: closer{name: "workers", hold: hold, order: order}, plays: closer{name: "plays", order: order}.Close, log: closer{name: "log", order: order}.Close, database: database{closer{name: "database", order: order}}}
	closed := make(chan struct{})
	go func() {
		last.close()
		close(closed)
	}()
	if got := <-order; got != "workers closing" {
		t.Fatalf("first: %s", got)
	}
	select {
	case got := <-order:
		t.Fatalf("while the workers server was closing: %s", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(hold)
	<-closed
	for _, want := range []string{"workers closed", "plays closing", "plays closed", "log closing", "log closed", "database closing", "database closed"} {
		if got := <-order; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	alone := &lastToClose{database: database{closer{name: "database", order: order}}}
	alone.close()
	if got := <-order; got != "database closing" {
		t.Errorf("with no workers server: %s", got)
	}
}

// opened is a database and a second connection to it, as another writer or
// what is left once the first has closed.
func opened(t *testing.T) (conn, other *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wmm.db")
	for _, c := range []**sql.DB{&conn, &other} {
		var err error
		if *c, err = db.Open(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = (*c).Close() })
	}
	if err := db.Migrate(t.Context(), conn); err != nil {
		t.Fatal(err)
	}
	return conn, other
}

// closeWhileBusy closes last while other holds the database, so that what is
// written last takes a while, and fails unless that was waited for.
func closeWhileBusy(t *testing.T, last *lastToClose, other *sql.DB) {
	t.Helper()
	writing, err := other.BeginTx(t.Context(), nil) // takes the write lock
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() { defer close(closed); last.close() }()
	select {
	case <-closed:
		t.Error("the database closed before the last write to it")
	case <-time.After(300 * time.Millisecond):
	}
	if err := writing.Rollback(); err != nil {
		t.Fatal(err)
	}
	<-closed
	if last.database.(*sql.DB).PingContext(t.Context()) == nil {
		t.Error("the database is still open")
	}
}

// What a play has done since its last write, and how it waited, is in the
// database after a stop, however long that write takes.
func TestStopWaitsForActivity(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	conn, other := opened(t)
	if _, err := conn.ExecContext(ctx, `INSERT INTO users (id, name, password_hash, is_admin) VALUES (1, 'ann', '', 0)`); err != nil {
		t.Fatal(err)
	}
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC).UnixMilli())
	o := activity.Options{Now: func() time.Time { return time.UnixMilli(clock.Load()) }, Config: activity.DefaultConfig()}
	const s = time.Second
	play := func(tr *activity.Tracker) (id string, beat func(after, pos time.Duration, state string)) {
		t.Helper()
		id, err := tr.Begin(ctx, activity.Start{UserID: 1, UserName: "ann", RecordHistory: true, IP: netip.MustParseAddr("127.0.0.1"),
			Item: activity.Item{Type: "file", Title: "Lantern Bay"}, DurationMs: 3_600_000, Stream: activity.Stream{Mode: "direct"}})
		if err != nil {
			t.Fatal(err)
		}
		return id, func(after, pos time.Duration, state string) {
			t.Helper()
			clock.Add(after.Milliseconds())
			if _, err := tr.Heartbeat(ctx, id, 1, 0, activity.Report{State: state, PositionMs: pos.Milliseconds(), Stalls: -1, StartupMs: 1200}); err != nil {
				t.Fatal(err)
			}
		}
	}
	quiet := slog.New(slog.DiscardHandler)
	left, beat := play(activity.New(conn, nil, quiet, o))
	beat(s, 0, activity.StatePlaying)

	tracker := activity.New(conn, events.NewBus(), quiet, o)
	last := &lastToClose{plays: runTracker(ctx, tracker), database: conn, told: quiet}
	// It is up once it has closed the play an earlier server left open.
	for by := time.Now().Add(20 * s); ; time.Sleep(time.Millisecond) {
		var open int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM plays WHERE public_id = ? AND stopped_at IS NULL`, left).Scan(&open); err != nil {
			t.Fatal(err)
		} else if open == 0 {
			break
		}
		if time.Now().After(by) {
			t.Fatal("the play left open was not closed")
		}
	}
	id, beat := play(tracker)
	beat(s, 0, activity.StatePlaying)
	beat(20*s, 20*s, activity.StateBuffering)
	beat(2*s, 20*s, activity.StatePlaying)
	beat(5*s, 600*s, activity.StatePlaying) // a jump, which waits for the next write
	// Live TV counts what its sessions played as it ends them, just before.
	tracker.CountLive(activity.LiveCount{ChannelID: "seven", Number: "7.1", Name: "Harbor 7", At: o.Now(), Watched: 5 * time.Minute, Viewing: true})
	closeWhileBusy(t, last, other)

	var watched int64
	if err := other.QueryRowContext(ctx, `SELECT played_ms FROM live_tv_daily WHERE channel_id = 'seven' AND viewings = 1`).Scan(&watched); err != nil || watched != 300_000 {
		t.Errorf("%d ms are kept of five minutes watched live: %v", watched, err)
	}
	var waits, waited, startup sql.NullInt64
	var jumps int
	if err := other.QueryRowContext(ctx, `SELECT p.waits, p.waited_ms, p.startup_ms,
		(SELECT count(*) FROM play_events WHERE play_id = p.id AND kind = 'jump')
		FROM plays p WHERE p.public_id = ?`, id).Scan(&waits, &waited, &startup, &jumps); err != nil {
		t.Fatal(err)
	}
	if waits.Int64 != 1 || waited.Int64 != 2000 || startup.Int64 != 1200 || jumps != 1 {
		t.Errorf("the play was left with waits %v of %v ms, a start of %v ms and %d jumps", waits, waited, startup, jumps)
	}
}

// So are the last lines of the kept log.
func TestStopWaitsForTheLog(t *testing.T) {
	t.Parallel()
	conn, other := opened(t)
	kept, q := serverlog.New(), db.New(conn)
	log := slog.New(logline.Wrap(slog.DiscardHandler, kept))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if err := kept.Start(ctx, serverlog.Options{Conn: conn, Queries: q, Settings: settings.New(q), Log: log}); err != nil {
		t.Fatal(err)
	}
	log.Info("the last line")
	closeWhileBusy(t, &lastToClose{log: func() { stop(); <-kept.Done() }, database: conn, told: log}, other)
	var n int
	if err := other.QueryRowContext(t.Context(), `SELECT count(*) FROM log_lines WHERE text = 'the last line'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the log has its last line %d times: %v", n, err)
	}
}

// A last write that never ends holds the stop for a while only, and is told
// of; what comes after it still gets its turn.
func TestStuckWriteDoesNotHoldTheStop(t *testing.T) {
	t.Parallel()
	order := make(chan string, 8)
	stuck := make(chan struct{})
	defer close(stuck)
	var told strings.Builder
	last := &lastToClose{plays: closer{name: "plays", hold: stuck, order: order}.Close, log: closer{name: "log", order: order}.Close,
		database: database{closer{name: "database", order: order}}, within: 50 * time.Millisecond, told: slog.New(slog.NewTextHandler(&told, nil))}
	closed := make(chan struct{})
	go func() { defer close(closed); last.close() }()
	select {
	case <-closed:
	case <-time.After(20 * time.Second):
		t.Fatal("a write that is stuck held the stop")
	}
	if got := told.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "Activity did not stop in time") {
		t.Errorf("told %q", told.String())
	}
	for _, want := range []string{"plays closing", "log closing", "log closed", "database closing", "database closed"} {
		if got := <-order; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}
