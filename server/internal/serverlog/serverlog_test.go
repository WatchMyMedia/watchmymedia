package serverlog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/settings"
)

// env is a kept log over a database of its own, with a clock the test
// moves and a logger that feeds it.
type env struct {
	*Log
	t       *testing.T
	conn    *sql.DB
	q       *db.Queries
	now     atomic.Int64
	changes atomic.Int64
	limits  *limits
	log     *slog.Logger
	stop    func()
	admin   int64
	byKey   bool // its followers read with the log's key
	with    func(context.Context, *db.Queries) error
}

func start(t *testing.T, limits *limits) *env {
	t.Helper()
	conn, q := dbtest.Open(t)
	u, err := q.CreateUser(t.Context(), db.CreateUserParams{Name: "Rosalind", PasswordHash: "unused", IsAdmin: 1})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, conn: conn, q: q, limits: limits, admin: u.ID}
	e.now.Store(time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC).UnixNano())
	e.again(New())
	return e
}

func (e *env) clock() time.Time             { return time.Unix(0, e.now.Load()).UTC() }
func (e *env) pass(d time.Duration)         { e.now.Add(int64(d)) }
func (e *env) at(d time.Duration) time.Time { return e.clock().Add(d) }

// again runs l over the same database, as a server started again does.
func (e *env) again(l *Log) {
	e.t.Helper()
	if e.stop != nil {
		e.stop()
	}
	e.Log, e.log = l, slog.New(clocked{logline.Wrap(slog.DiscardHandler, l), e.clock})
	ctx, cancel := context.WithCancel(context.WithoutCancel(e.t.Context()))
	if err := l.Start(ctx, Options{Conn: e.conn, Queries: e.q, Settings: settings.New(e.q), Now: e.clock, Log: e.log, limits: e.limits, With: func(ctx context.Context, q *db.Queries) error {
		if e.with == nil {
			return nil
		}
		return e.with(ctx, q)
	},
		Resolve: func(session string) string { return strings.Replace(session, "session", "play", 1) },
		Changed: func() { e.changes.Add(1) }}); err != nil {
		e.t.Fatal(err)
	}
	e.stop = func() { cancel(); <-l.Done() }
	e.t.Cleanup(e.stop)
}

// clocked stamps records with the test's time.
type clocked struct {
	slog.Handler
	now func() time.Time
}

func (c clocked) Handle(ctx context.Context, r slog.Record) error {
	r.Time = c.now()
	return c.Handler.Handle(ctx, r)
}
func (c clocked) WithAttrs(as []slog.Attr) slog.Handler {
	return clocked{c.Handler.WithAttrs(as), c.now}
}

func (e *env) in(p logline.Part) *slog.Logger {
	// logline.In knows only its own handler, so the clock goes outside.
	return slog.New(clocked{logline.In(slog.New(e.log.Handler().(clocked).Handler), logline.Scope{Part: p}).Handler(), e.clock})
}

func (e *env) request(p logline.Part) *slog.Logger {
	return slog.New(clocked{logline.In(slog.New(e.log.Handler().(clocked).Handler), logline.Scope{Part: p, Detailed: true}).Handler(), e.clock})
}

func (e *env) flush() {
	e.t.Helper()
	if err := e.Flush(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

// all are the kept lines, oldest first.
func (e *env) all(f Filter) []Line {
	e.t.Helper()
	e.flush()
	if f.Limit == 0 {
		f.Limit = 1000
	}
	if f.Level == 0 {
		f.Level = slog.LevelDebug
	}
	lines, err := e.Lines(e.t.Context(), f)
	if err != nil {
		e.t.Fatal(err)
	}
	slices.Reverse(lines)
	return lines
}

func texts(lines []Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Text)
	}
	return out
}

func (e *env) on(parts ...logline.Part) Mode {
	e.t.Helper()
	m, err := e.TurnOn(e.t.Context(), parts, e.admin)
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

func TestLinesAreKept(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.in(logline.Playback).Warn("playback segment not ready", "session", "session-1", "segment", 4)
	e.pass(1500 * time.Millisecond)
	e.in(logline.LiveTV).Info("tuned", "channel", "5.1 KXYZ", "user_id", e.admin)
	e.in(logline.Playback).Debug("ffmpeg", "args", "-i x")
	e.request(logline.Library).Info("http", "status", 200)
	lines := e.all(Filter{})
	if len(lines) != 2 {
		t.Fatalf("kept %q", texts(lines))
	}
	l := lines[0]
	if l.ID != 1 || l.Part != logline.Playback || l.Area != logline.AreaServe || l.Level != slog.LevelWarn || l.Source != logline.SourceServer ||
		l.Play != "play-1" || l.Session != "session-1" || l.Text != "playback segment not ready segment=4" || !l.At.Equal(e.at(-1500*time.Millisecond)) {
		t.Errorf("first line: %+v", l)
	}
	if l = lines[1]; l.ID != 2 || l.Channel != "5.1 KXYZ" || l.User != e.admin || l.Part != logline.LiveTV {
		t.Errorf("second line: %+v", l)
	}
	for _, c := range []struct {
		f    Filter
		want []string
	}{
		{Filter{Part: logline.LiveTV}, []string{"tuned channel=5.1 KXYZ"}},
		{Filter{Part: logline.Everything, Limit: 1}, []string{"tuned channel=5.1 KXYZ"}},
		{Filter{Before: 2}, []string{"playback segment not ready segment=4"}},
		{Filter{Level: slog.LevelWarn}, []string{"playback segment not ready segment=4"}},
		{Filter{Level: slog.LevelWarn, Part: logline.LiveTV}, nil},
		{Filter{Level: slog.LevelError}, nil},
		{Filter{Part: logline.Library}, nil},
	} {
		if got := texts(e.all(c.f)); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.f, got, c.want)
		}
	}
}

// Nothing the server knows to be secret, or a person's, is in what is kept,
// wherever in a record it was.
func TestNothingSecretIsKept(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	const token = "3f9c0a7be1d24c5a8b6f0e9d7c3a5b1f2e4d6c8a0b9f7e5d3c1a2b4d6f8e0a9c"
	// Each as it is logged, and the part of it that must not be kept.
	secrets := map[string]string{"192.168.7.31": "192.168.7.31", "203.0.113.77": "203.0.113.77", "/srv/private-films/a.mkv": "private-films",
		"/api/files/3/stream?profile=private-query": "private-query", token: token, "Rosalind": "rosalind"}
	e.on(logline.Everything)
	log := e.in(logline.Library)
	for s := range secrets {
		log.Info("in a name", s, "x")
		log.Info("in a value", "err", s)
		log.Info("in a sentence", "err", errors.New("open x: "+s+" said no"))
		log.Info("in quotes", "err", `it said "`+s+`" and '`+s+`'`)
		log.Info("in a URL", "err", "Get https://box.invalid/api/files/3/stream?access_token="+s+": refused")
		log.Info("after a word", "err", "value="+s+", "+s+"; ("+s+")")
		log.Debug("in ffmpeg's words", "args", "-headers x="+s+" -i "+s, "session", "session-2")
		log.Error("in its output", "stderr", "one "+s+"\ntwo '"+s+"'")
		if s != "Rosalind" { // the server's own words, which an account may be named after
			log.Info(s + " in the message")
		}
	}
	log.Info("named", "user", "Rosalind", "by", "rosalind", "device_name", "Rosalind's phone", "file", "/srv/private-films/For Rosalind.mkv")
	log.Warn("worker left", "worker", "Rosalind's Mac", "from", "192.168.7.31:5010")
	log.Info("recorded", "recording", "Rosalind at Home", "channel", "Rosalind TV")
	log.Info("asked", "path", logline.As("/api/invites/"+token, func() string { return "/api/invites/{token}" }), "ip", "192.168.7.31")
	if _, err := e.Mark(t.Context(), "Rosalind saw /srv/private-films/a.mkv stop at 192.168.7.31", e.admin); err != nil {
		t.Fatal(err)
	}
	e.flush()

	for _, table := range []string{"log_lines", "log_found"} {
		rows := e.table(table)
		if len(rows) == 0 {
			t.Errorf("%s has nothing", table)
		}
		for _, text := range rows {
			for _, s := range secrets {
				if strings.Contains(strings.ToLower(text), s) {
					t.Errorf("%s keeps %q in %s", table, s, text)
				}
			}
		}
	}
}

// table is every row of a table, each as one string.
func (e *env) table(name string) []string {
	e.t.Helper()
	rows, err := e.conn.QueryContext(e.t.Context(), "SELECT * FROM "+name) //nolint:gosec // a table's name, from a test
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	var all []string
	for rows.Next() {
		row, into := make([]any, len(cols)), make([]any, len(cols))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			e.t.Fatal(err)
		}
		all = append(all, fmt.Sprint(row...))
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return all
}

func TestLimits(t *testing.T) {
	t.Parallel()
	e := start(t, &limits{usual: 10, detailed: 20, outside: 5, near: 100})
	usual, detailed := e.in(logline.Library), e.request(logline.Library)
	e.on(logline.Library)
	for i := range 30 {
		usual.Info("usual", "n", i)
		detailed.Info("detailed", "n", i)
	}
	e.flush()
	e.pass(pruneEvery)
	e.flush()
	count := func() (usual, near, detailed int) {
		for _, l := range e.all(Filter{}) {
			switch {
			case l.Detailed:
				detailed++
			case l.NearMark:
				near++
			default:
				usual++
			}
		}
		return
	}
	if u, _, d := count(); u != 10 || d != 20 {
		t.Fatalf("%d usual lines and %d detailed are kept", u, d)
	}
	if l := e.all(Filter{})[0]; l.Text != "detailed n=10" {
		t.Errorf("the oldest left is %q", l.Text)
	}

	// The lines two minutes either side of a mark outlast the number, but
	// not their time.
	for i := range 5 {
		usual.Info("before", "n", i)
	}
	e.pass(MarkAround - time.Second)
	if _, err := e.Mark(t.Context(), "here", e.admin); err != nil {
		t.Fatal(err)
	}
	e.pass(MarkAround - time.Second)
	usual.Info("after")
	e.flush()
	e.pass(3 * time.Second)
	for i := range 40 {
		usual.Info("later", "n", i)
	}
	e.flush()
	e.pass(pruneEvery)
	e.flush()
	if u, near, _ := count(); u != 10 || near != 5+1+1 {
		t.Errorf("%d usual lines and %d near the mark are kept", u, near)
	}
	if n := len(e.table("log_lines")); int64(n) != sum(e.counts) {
		t.Errorf("%d lines are kept, and %v counted", n, e.counts)
	}
	e.pass(DetailedDays * 24 * time.Hour)
	e.flush()
	if u, near, d := count(); d != 0 || near == 0 || u == 0 {
		t.Errorf("after a week %d usual, %d near the mark and %d detailed lines are kept", u, near, d)
	}
	e.pass((UsualDays - DetailedDays) * 24 * time.Hour)
	e.flush()
	if left := e.all(Filter{}); len(left) != 1 || !strings.HasPrefix(left[0].Text, "detailed logging ended") {
		t.Errorf("after two weeks: %q", texts(left)) // the mode's end was logged just now
	}
	// An id is never used again.
	usual.Info("new")
	if left := e.all(Filter{}); left[len(left)-1].ID < 100 {
		t.Errorf("a new line has id %d", left[len(left)-1].ID)
	}
}

func sum(counts map[under]int64) (n int64) {
	for _, c := range counts {
		n += c
	}
	return n
}

// Marking a moment keeps the lines around it, and never costs any: past the
// limit of what is kept beside the others, the oldest are lines like any
// others again, which are kept while there is room.
func TestMarkingOnlyKeeps(t *testing.T) {
	t.Parallel()
	const moments, each = 12, 40
	run := func(lim limits, others int, mark bool) (of [moments]int, all int) {
		e := start(t, &lim)
		log := e.request(logline.Library)
		for m := range moments {
			e.on(logline.Library)
			for range each {
				log.Info("line", "moment", m)
			}
			if mark {
				if _, err := e.Mark(t.Context(), "", e.admin); err != nil {
					t.Fatal(err)
				}
			}
			e.pass(MarkAround + time.Second)
			for range others {
				log.Info("line", "moment", "none")
			}
			e.flush()
			e.pass(pruneEvery)
			log.Info("line", "moment", "none")
			e.flush()
		}
		e.written = 1
		e.pass(pruneEvery)
		e.flush()
		for _, l := range e.all(Filter{Limit: 10_000}) {
			if l.Source == logline.SourceMark || !l.Detailed {
				continue
			}
			all++
			var m int
			if _, err := fmt.Sscanf(l.Text, "line moment=%d", &m); err == nil {
				of[m]++
			}
		}
		return of, all
	}
	// The usual limits, and an evening somebody marks twelve times, each a
	// hundredth of its size.
	small := limits{usual: UsualLines / 100, detailed: DetailedLines / 100, outside: outsideLines / 100, near: nearLines / 100}
	for _, others := range []int{0, 60, 200} {
		before, all := run(small, others, false)
		after, marked := run(small, others, true)
		if marked < all {
			t.Errorf("with %d lines between, %d are kept with the moments marked and %d without", others, marked, all)
		}
		for m := range moments {
			if after[m] < before[m] {
				t.Errorf("with %d lines between, %d lines of moment %d are kept once marked and %d if not", others, after[m], m, before[m])
			}
		}
		if others == 0 && slices.Contains(after[:], 0) {
			t.Errorf("a marked moment lost its lines with room for all: %v", after)
		}
		if others == 200 && (after[moments-1] != each || after[moments-3] != each) {
			t.Errorf("the last marked moments keep %v", after)
		}
	}
}

// The lines near marked moments are not without a limit either.
func TestLimitNearMarks(t *testing.T) {
	t.Parallel()
	e := start(t, &limits{usual: 10, detailed: 10, outside: 10, near: 20})
	e.on(logline.Library)
	for i := range 50 {
		e.in(logline.Library).Info("line", "n", i)
	}
	if _, err := e.Mark(t.Context(), "", e.admin); err != nil {
		t.Fatal(err)
	}
	e.pass(pruneEvery)
	e.in(logline.Library).Info("later")
	e.flush()
	e.flush()
	if got := e.all(Filter{}); len(got) != 20+10 || got[0].Text != "line n=22" || got[8].NearMark || !got[9].NearMark || got[29].NearMark {
		t.Errorf("%d lines are kept, from %q", len(got), got[0].Text)
	}
	if n := len(e.table("log_lines")); int64(n) != sum(e.counts) {
		t.Errorf("%d lines are kept, and %v counted", n, e.counts)
	}
}

// strangers logs as a request that never signed in does, or a signed-in
// one's.
func (e *env) asks(known bool, p logline.Part, path string, status int) {
	ctx, _ := logline.ForRequest(e.t.Context())
	if known {
		logline.Known(ctx)
	}
	h := logline.In(slog.New(e.log.Handler().(clocked).Handler), logline.Scope{Part: p, Few: true}).Handler()
	slog.New(clocked{h, e.clock}).InfoContext(ctx, "http", "method", logline.Own("GET"), "path", logline.As(path, func() string { return path }), "status", status)
}

// Somebody who never signed in can't push the server's own lines out, nor
// make the database grow: what they ask for again and again is counted.
func TestFloodFromOutside(t *testing.T) {
	t.Parallel()
	e := start(t, &limits{usual: 20, detailed: 1000, outside: 30, near: 100})
	e.log.Info("server listening")
	e.asks(true, logline.Library, "/api/shows", 500)
	for range 25_000 {
		e.asks(false, logline.Library, "/api/shows", 401)
	}
	for i := range 5000 { // each somewhere else, to be told apart
		e.asks(false, logline.Library, fmt.Sprintf("/api/p%d", i), 404)
	}
	e.flush()
	e.pass(time.Minute)
	e.flush()
	lines := e.all(Filter{})
	if most := fewKinds*(fewKept+1) + 10; len(lines) > most {
		t.Errorf("%d lines of 30,000 are kept in a minute, over %d", len(lines), most)
	}
	if !slices.ContainsFunc(lines, func(l Line) bool {
		return l.Text == "and more like the last ones within a minute: http GET /api/shows 401 times=24997" && l.Outside && l.Part == logline.Library
	}) {
		t.Errorf("nothing says how many more there were: %q", texts(lines))
	}
	// Minute after minute.
	for range 20 {
		for i := range 200 {
			e.asks(false, logline.Library, fmt.Sprintf("/api/p%d", i), 404)
		}
		e.flush()
		e.pass(time.Minute)
	}
	e.flush()
	e.flush()
	lines = e.all(Filter{})
	var left []string
	from := 0
	for _, l := range lines {
		if l.Outside {
			from++
		} else {
			left = append(left, l.Text)
		}
	}
	if !slices.Equal(left, []string{"server listening", "http method=GET path=/api/shows status=500"}) {
		t.Errorf("of the others' lines there is left %q", left)
	}
	if most := 30 + 2*fewKinds*(fewKept+1) + pruneAfter; from > most {
		t.Errorf("%d of theirs are kept", from)
	}
	e.pass(pruneEvery)
	e.asks(false, logline.Library, "/api/shows", 401)
	e.flush()
	if n := e.counts[under{outside, 0}]; n != 30 {
		t.Errorf("%d of theirs are kept past the limit", n)
	}

	// While detailed logging covers the part each is kept, under a limit of
	// their own.
	e.on(logline.Library)
	for range 10 {
		e.asks(false, logline.Library, "/api/again", 401)
		e.asks(false, logline.Playback, "/api/again", 401)
	}
	e.flush()
	if n := e.counts[under{outside + detailed, 0}]; n != 10-fewKept || e.counts[under{detailed, 0}] != 0 {
		t.Errorf("%d of 10 are kept as detailed lines, and %v in all", n, e.counts)
	}
}

// Whoever finds the server while somebody records what goes wrong can't push
// that out, however fast they ask: a run's lines, and what the server says
// meanwhile, are all still there.
func TestFloodDuringDetailedLogging(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on()
	for i := range 300 {
		e.asks(true, logline.Playback, "/api/playback/{session}/v00001.m4s", 200)
		e.in(logline.Playback).Debug("ffmpeg", "n", i)
	}
	e.in(logline.Playback).Warn("playback segment not ready", "session", "s1")
	e.flush()
	for minute := range 12 {
		for i := range 10_000 {
			e.asks(false, logline.Playback, "/api/playback/{session}/index.m3u8", 401)
			if i%2000 == 0 { // somebody watches meanwhile
				e.in(logline.Playback).Debug("meanwhile", "minute", minute)
			}
		}
		e.pass(time.Minute)
		e.flush()
	}
	e.pass(pruneEvery)
	e.in(logline.Playback).Info("later")
	e.flush()
	e.flush()
	ours, meanwhile := 0, 0
	for _, l := range e.all(Filter{Limit: 200_000}) {
		if l.Outside {
			continue
		}
		if ours++; strings.HasPrefix(l.Text, "meanwhile") {
			meanwhile++
		}
	}
	if ours != 1+300+300+1+12*5+1 || meanwhile != 12*5 { // the first says it was turned on
		t.Errorf("%d lines that are no stranger's are left, %d of them meanwhile", ours, meanwhile)
	}
	if n := e.dropped.Load(); n != 0 {
		t.Errorf("%d lines were lost", n)
	}
	for u, n := range e.counts {
		if u.depth >= outside && n > outsideLines {
			t.Errorf("%d of theirs are kept of depth %d", n, u.depth)
		}
	}
	if said := e.all(Filter{Limit: 200_000}); !slices.ContainsFunc(said, func(l Line) bool { return strings.HasPrefix(l.Text, noRoomOutside+" lines=") }) {
		t.Error("nothing says how many more there were")
	}
	// Nor can they have the queue to themselves: with nobody writing, half of
	// it stays for the server's own.
	l := New()
	for range queueSize {
		l.Take(&logline.Line{Outside: true, Level: slog.LevelWarn, Msg: "x"})
	}
	if n := len(l.ch); n > queueSize/2 {
		t.Errorf("a stranger's lines fill %d of %d", n, queueSize)
	}
}

// counting is a database that counts what it is asked.
type counting struct {
	*sql.DB
	asked atomic.Int64
}

func (c *counting) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.asked.Add(1)
	return c.DB.ExecContext(ctx, q, args...)
}

func (c *counting) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.asked.Add(1)
	return c.DB.QueryContext(ctx, q, args...)
}

func (c *counting) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	c.asked.Add(1)
	return c.DB.QueryRowContext(ctx, q, args...)
}

func (c *counting) BeginTx(ctx context.Context, o *sql.TxOptions) (*sql.Tx, error) {
	c.asked.Add(1)
	return c.DB.BeginTx(ctx, o)
}

// While nothing is logged the database is left alone, on or off, so a small
// server's disk can sleep; and the limits are held once lines come again.
func TestIdleLogLeavesTheDiskAlone(t *testing.T) {
	t.Parallel()
	conn, _ := dbtest.Open(t)
	c := &counting{DB: conn}
	e := &env{t: t, conn: conn, q: db.New(c), limits: &limits{usual: 10, detailed: 10, outside: 10, near: 10}}
	u, err := e.q.CreateUser(t.Context(), db.CreateUserParams{Name: "Rosalind", PasswordHash: "unused", IsAdmin: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.admin = u.ID
	e.now.Store(time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC).UnixNano())
	e.again(New())
	for i := range 50 {
		e.log.Info("line", "n", i)
	}
	e.flush()
	hour := func(what string) {
		t.Helper()
		before := c.asked.Load()
		for range 59 {
			e.pass(time.Minute)
			e.flush()
		}
		if n := c.asked.Load() - before; n != 0 {
			t.Errorf("an hour of nothing, %s, asked the database %d times", what, n)
		}
	}
	e.pass(pruneEvery) // for the lines above
	e.flush()
	hour("off")
	e.on()
	hour("on")
	e.pass(ageEvery) // which is when old lines are looked for
	before := c.asked.Load()
	e.flush()
	if c.asked.Load() == before {
		t.Error("old lines are not looked for after a day")
	}
	e.flush() // the line that says detailed logging ended
	e.pass(pruneEvery)
	e.flush()
	hour("a day later")
	if n := len(e.table("log_lines")); n > 11 {
		t.Errorf("%d lines are kept", n)
	}
}

// Whose play a line is of is asked for before the database is held: the
// answer may wait for playback, which may be waiting to write.
func TestPlaysAreFoundBeforeWriting(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.stop()
	l := New()
	log := slog.New(logline.Wrap(slog.DiscardHandler, l))
	ctx, cancel := context.WithCancel(t.Context())
	var asked atomic.Int64
	if err := l.Start(ctx, Options{Conn: e.conn, Queries: e.q, Settings: settings.New(e.q), Log: log, Resolve: func(string) string {
		asked.Add(1)
		soon, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := e.q.SetSetting(soon, db.SetSettingParams{Key: "x", Value: "y"}); err != nil {
			t.Errorf("nobody else could write meanwhile: %v", err)
		}
		return "p1"
	}}); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); <-l.Done() }()
	log.Warn("playback segment not ready", "session", "s1")
	if err := l.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lines, err := l.Lines(t.Context(), Filter{Limit: 1}); err != nil || len(lines) != 1 || lines[0].Play != "p1" || asked.Load() != 1 {
		t.Errorf("kept %+v, %v; asked %d times", lines, err, asked.Load())
	}
}

// The names of the machines in lines are kept as long as the lines may be,
// for what is told in their place.
func TestMachinesNamesAreKept(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	log := e.in(logline.Workers)
	names := func() string {
		t.Helper()
		e.flush()
		machines, err := e.q.ListLogMachines(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, m := range machines {
			names = append(names, m.Name)
		}
		slices.Sort(names)
		return strings.Join(names, ", ")
	}
	log.Info("worker renamed", "worker", "Attic", "new_worker", "Attic Mac")
	log.Info("worker left", "worker", "Rosalind's NAS")
	log.Info("worker left", "worker", "loft.local")
	if got := names(); got != "Attic, Attic Mac, Rosalind's NAS, loft.local" {
		t.Errorf("noted %s", got)
	}
	if last := e.all(Filter{}); last[2].Machine != "loft.local" {
		t.Errorf("a machine is called %q", last[2].Machine)
	}
	e.pass(UsualDays * 24 * time.Hour)
	log.Info("worker joined", "worker", "Attic Mac")
	e.flush()
	e.pass(2 * 24 * time.Hour)
	e.flush()
	if got := names(); got != "Attic Mac" {
		t.Errorf("two weeks later: %s", got)
	}
}

// Names are taken out of what values say, and nothing else: not from the
// server's own words, what values are called, a request's method, route and
// status, or a code. An account or a machine may be called as any of them is.
func TestNamesAreInValuesOnly(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	for _, name := range []string{"api", "playback", "200", "Ada  Lovelace", "warn"} {
		if _, err := e.q.CreateUser(t.Context(), db.CreateUserParams{Name: name, PasswordHash: "unused"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"path", "GET", "http", "server", "Cellar", "Rosalind's Mac"} {
		if _, err := e.q.RecordWorkerJoin(t.Context(), db.RecordWorkerJoinParams{Name: name, Now: db.FormatTime(e.clock()), Capabilities: "{}"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.q.SetSetting(t.Context(), db.SetSettingParams{Key: "server.name", Value: "The Lovelace’s House at home"}); err != nil {
		t.Fatal(err)
	}
	log := e.in(logline.Workers)
	log.Info("http", "method", logline.Own("GET"), "path", logline.As("/api/playback/1", func() string { return "/api/playback/{session}" }), "status", 200, "api", "x")
	log.Info("the server says http of a path", "state", "server", "err", errors.New("http2: server sent GOAWAY to Ada Lovelace"))
	log.Info("announcing on the local network", "service", "The Lovelace's House at home", "port", 27587)
	log.Info("a", "err", "The Lovelace's House at home, THE LOVELACE’S HOUSE AT HOME and /srv/the lovelace's house at home.mkv")
	log.Info("worker joined", "worker", "server", "from", "192.168.1.5")
	log.Info("worker left", "worker", "Rosalind's Mac", "err", "cellar is gone, and so is rosalind's mac")
	want := []string{
		"http method=GET path=/api/playback/{session} status=200 api=x",
		"the server says http of a path state=server err=http2: server sent GOAWAY to someone",
		"announcing on the local network port=27587",
		"a err=this server, this server and this server.mkv",
		"worker joined worker=server from=at home",
		"worker left worker=someone's Mac err=Cellar is gone, and so is someone's Mac",
	}
	lines := e.all(Filter{})
	var got []string
	for _, l := range lines {
		got = append(got, logline.Marked(l.Text, nil))
	}
	if !slices.Equal(got, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// What a reader is told of a machine instead is in each place it is, and
	// in no other.
	var told []string
	for _, l := range lines {
		told = append(told, logline.Marked(l.Text, func(name string) string { return "<" + name + ">" }))
	}
	want[4], want[5] = "worker joined worker=<server> from=at home", "worker left worker=<someone's Mac> err=<Cellar> is gone, and so is <someone's Mac>"
	if !slices.Equal(told, want) {
		t.Errorf("told\n%s\nwant\n%s", strings.Join(told, "\n"), strings.Join(want, "\n"))
	}

	// They are looked for once they are nobody's, as after a restart.
	if _, err := e.conn.ExecContext(t.Context(), "DELETE FROM workers"); err != nil {
		t.Fatal(err)
	}
	e.again(New())
	e.in(logline.Workers).Info("a", "err", "rosalind's mac said so")
	if l := e.all(Filter{}); logline.Marked(l[len(l)-1].Text, func(string) string { return "it" }) != "a err=it said so" {
		t.Errorf("after a restart: %q", l[len(l)-1].Text)
	}
}

// What the queue has no room for is counted, and the log says how many.
func TestLostLinesAreCounted(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	l := New()
	before := slog.New(logline.Wrap(slog.DiscardHandler, l))
	for range queueSize + 7 {
		before.Info("early")
	}
	e.again(l)
	lost := e.all(Filter{Level: slog.LevelWarn})
	if len(lost) != 1 || lost[0].Text != LinesLost+" lines=7" {
		t.Errorf("said %q", texts(lost))
	}
	if n, _ := e.State(t.Context()); n.Newest != queueSize+1 {
		t.Errorf("%d lines are kept", n.Newest)
	}
}

// A database that can't be written loses lines, and is said to once: the
// log must not fill itself with its own trouble.
func TestLinesThatCannotBeWritten(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	rename := func(from, to string) {
		t.Helper()
		if _, err := e.conn.ExecContext(t.Context(), "ALTER TABLE "+from+" RENAME TO "+to); err != nil {
			t.Fatal(err)
		}
	}
	rename("log_lines", "gone")
	for range 3 {
		e.log.Info("not kept")
		e.flush()
	}
	rename("gone", "log_lines")
	e.log.Info("kept")
	// The writer may have come round by itself before the last line did.
	got := texts(e.all(Filter{}))
	slices.Sort(got)
	if len(got) != 2 || got[0] != "kept" || !strings.HasPrefix(got[1], LinesLost) || got[1] == LinesLost+" lines=0" {
		t.Errorf("kept %q", got)
	}
}

func TestDetailedLogging(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	play, library := e.in(logline.Playback), e.in(logline.Library)
	if _, ok := e.Mode(); ok || play.Enabled(t.Context(), slog.LevelDebug) {
		t.Fatal("it is on before anybody turned it on")
	}
	if _, err := e.AddHour(t.Context()); !errors.Is(err, ErrOff) {
		t.Errorf("an hour added to nothing: %v", err)
	}
	if _, err := e.Mark(t.Context(), "", e.admin); !errors.Is(err, ErrOff) {
		t.Errorf("a mark while it is off: %v", err)
	}
	m := e.on()
	if !slices.Equal(m.Parts, UsualParts) || !m.Until.Equal(e.at(time.Hour)) || e.changes.Load() == 0 {
		t.Errorf("turned on: %+v, %d changes told", m, e.changes.Load())
	}
	if !play.Enabled(t.Context(), slog.LevelDebug) || library.Enabled(t.Context(), slog.LevelDebug) {
		t.Error("it covers other parts than it was asked to")
	}
	play.Debug("a step")
	library.Debug("a step elsewhere")
	e.request(logline.Playback).Info("http", "status", 200)
	if got := e.all(Filter{}); len(got) != 2 || !got[0].Detailed || !got[1].Detailed || got[0].Level != slog.LevelDebug {
		t.Errorf("kept %q", texts(got))
	}
	// Turned on again it covers what is asked for now, and never less time.
	if m, _ = e.AddHour(t.Context()); !m.Until.Equal(e.at(2 * time.Hour)) {
		t.Errorf("an hour more: %v", m.Until)
	}
	m = e.on(logline.Library, logline.SignIn)
	if !slices.Equal(m.Parts, []logline.Part{logline.Library, logline.SignIn}) || !m.Until.Equal(e.at(2*time.Hour)) || play.Enabled(t.Context(), slog.LevelDebug) {
		t.Errorf("turned on for other parts: %+v", m)
	}
	if m = e.on(logline.Library, logline.Everything); !slices.Equal(m.Parts, []logline.Part{logline.Everything}) || !play.Enabled(t.Context(), slog.LevelDebug) {
		t.Errorf("turned on for everything: %+v", m)
	}
	for range 30 {
		if m, _ = e.AddHour(t.Context()); m.Until.After(e.at(24 * time.Hour)) {
			t.Fatalf("it lasts to %v, over a day ahead", m.Until)
		}
	}
	if !m.Until.Equal(e.at(24 * time.Hour)) {
		t.Errorf("after many hours more it ends %v", m.Until)
	}
	if was, err := e.TurnOff(t.Context()); !was || err != nil || play.Enabled(t.Context(), slog.LevelDebug) {
		t.Errorf("turned off: %v, %v", was, err)
	}
	if was, err := e.TurnOff(t.Context()); was || err != nil {
		t.Errorf("turned off twice: %v, %v", was, err)
	}

	// Its hour ends it.
	e.on()
	e.pass(time.Hour)
	if _, ok := e.Mode(); ok {
		t.Error("it is on past its end")
	}
	if last := e.all(Filter{}); !strings.HasPrefix(last[len(last)-1].Text, "detailed logging ended: its time was up") {
		// The line is written after the end it tells of.
		if last = e.all(Filter{}); !strings.HasPrefix(last[len(last)-1].Text, "detailed logging ended: its time was up") {
			t.Errorf("nothing says it ended: %q", texts(last))
		}
	}
	s, err := e.State(t.Context())
	if err != nil || s.Mode != nil || s.Last == nil || !s.Last.Ended.Equal(s.Last.Started.Add(time.Hour)) || !slices.Equal(s.Last.Parts, UsualParts) {
		t.Errorf("state after its end: %+v %+v, %v", s, s.Last, err)
	}
}

func TestDetailedLoggingOutlastsARestart(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	m := e.on(logline.Workers)
	e.in(logline.Workers).Info("worker left", "worker", "attic", "reason", "it stopped answering", logline.CodeKey, logline.CodeWorkerLeft)
	if _, err := e.Mark(t.Context(), "", e.admin); err != nil {
		t.Fatal(err)
	}
	e.pass(time.Minute)
	e.again(New())
	if on, ok := e.Mode(); !ok || on.Run != m.Run || !on.Until.Equal(m.Until) || !e.in(logline.Workers).Enabled(t.Context(), slog.LevelDebug) {
		t.Fatalf("after a restart: %+v, %v", on, ok)
	}
	e.in(logline.Workers).Info("worker left", "worker", "attic", "reason", "it stopped answering", logline.CodeKey, logline.CodeWorkerLeft)
	if last := e.all(Filter{}); !last[len(last)-1].NearMark {
		t.Error("the mark before the restart is forgotten")
	}
	if things, on, err := e.Found(t.Context()); err != nil || !on || len(things) != 2 || things[0].Times != 2 {
		t.Errorf("found across a restart: %+v, %v, %v", things, on, err)
	}
	// Off past its hour, the server ends it as of then.
	e.stop()
	e.pass(2 * time.Hour)
	e.again(New())
	s, err := e.State(t.Context())
	if err != nil || s.Mode != nil || s.Last == nil || !s.Last.Ended.Equal(m.Until) || s.Last.Found != 2 {
		t.Errorf("after two hours off: %+v, last %+v, %v", s, s.Last, err)
	}
	if _, on, _ := e.Found(t.Context()); on {
		t.Error("what an ended run found is shown as now")
	}
}

// refuse has the database refuse a statement until the function it returns
// is called.
func (e *env) refuse(when string) (allow func()) {
	e.t.Helper()
	exec := func(q string) {
		e.t.Helper()
		if _, err := e.conn.ExecContext(e.t.Context(), q); err != nil {
			e.t.Fatal(err)
		}
	}
	exec("CREATE TRIGGER refused BEFORE " + when + " BEGIN SELECT RAISE(ABORT, 'no'); END")
	return func() { e.t.Helper(); exec("DROP TRIGGER refused") }
}

func (e *env) makeKey(run int64) {
	e.t.Helper()
	if err := e.q.PutLogKey(e.t.Context(), db.PutLogKeyParams{TokenHash: "hash", Hint: "abcd", Name: "laptop", RunID: run, UserID: e.admin, CreatedAt: db.FormatTime(e.clock())}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) keys() int { e.t.Helper(); return len(e.table("log_key")) }

// An end that can't be saved ends it all the same, and is saved whole once
// it can be: its run, the setting and the key go together or not at all.
func TestEndIsSavedWhole(t *testing.T) {
	t.Parallel()
	for name, when := range map[string]string{"the run": "UPDATE OF ended_at ON log_runs", "the setting": "DELETE ON settings", "the key": "DELETE ON log_key"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := start(t, nil)
			m := e.on()
			e.makeKey(m.Run)
			allow := e.refuse(when)
			if was, err := e.TurnOff(t.Context()); !was || err != nil {
				t.Fatalf("turned off: %v, %v", was, err)
			}
			if _, on := e.Mode(); on {
				t.Error("it is on")
			}
			open, err := e.q.ListOpenLogRuns(t.Context())
			setting, _ := settings.New(e.q).Get(t.Context(), settings.KeyDetailedLog, "")
			if err != nil || len(open) != 1 || setting == "" || e.keys() != 1 {
				t.Errorf("half of its end is saved: %d runs open, setting %q, %d keys, %v", len(open), setting, e.keys(), err)
			}
			if _, err := e.TurnOn(t.Context(), nil, e.admin); err == nil {
				t.Error("turned on over an end that isn't saved")
			}
			if err := e.During(t.Context(), func(Mode) error { return nil }); !errors.Is(err, ErrOff) {
				t.Errorf("a key could be made: %v", err)
			}
			allow()
			e.pass(time.Minute)
			e.flush()
			open, err = e.q.ListOpenLogRuns(t.Context())
			setting, _ = settings.New(e.q).Get(t.Context(), settings.KeyDetailedLog, "")
			if err != nil || len(open) != 0 || setting != "" || e.keys() != 0 {
				t.Errorf("a minute later: %d runs open, setting %q, %d keys, %v", len(open), setting, e.keys(), err)
			}
			if s, err := e.State(t.Context()); err != nil || s.Last == nil || !s.Last.Ended.Equal(m.Since) {
				t.Errorf("the run ended %+v, %v", s.Last, err)
			}
		})
	}
}

// What is left of a run that ended doesn't turn it on again, nor leave its
// key: only a run the database has open goes on after a restart.
func TestEndedRunIsNotTakenUp(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	m := e.on()
	if _, err := e.TurnOff(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetLasting(t.Context(), settings.New(e.q), settings.KeyDetailedLog, e.clock(), []Mode{m}); err != nil {
		t.Fatal(err)
	}
	e.makeKey(m.Run)
	e.again(New())
	if on, ok := e.Mode(); ok {
		t.Errorf("on again: %+v", on)
	}
	if left, _ := settings.New(e.q).Get(t.Context(), settings.KeyDetailedLog, ""); left != "" || e.keys() != 0 {
		t.Errorf("left: setting %q, %d keys", left, e.keys())
	}
	// One that goes on keeps its key.
	m = e.on()
	e.makeKey(m.Run)
	e.again(New())
	if on, ok := e.Mode(); !ok || on.Run != m.Run || e.keys() != 1 {
		t.Errorf("after a restart inside its hour: %+v, %v, %d keys", on, ok, e.keys())
	}
}

// What is made during a run is made while it is on by the clock, whether or
// not the writer has come round to ending it.
func TestDuring(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	m := e.on()
	ran := 0
	during := func() error {
		return e.During(t.Context(), func(on Mode) error {
			if ran++; on.Run != m.Run {
				t.Errorf("during run %d", on.Run)
			}
			return nil
		})
	}
	if err := during(); err != nil || ran != 1 {
		t.Errorf("while it is on: %v, ran %d times", err, ran)
	}
	e.pass(time.Hour)
	if err := during(); !errors.Is(err, ErrOff) || ran != 1 {
		t.Errorf("past its end: %v, ran %d times", err, ran)
	}
}

// Nor can it end while something is made that must not outlive it.
func TestDuringHoldsTheEndOff(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on()
	off := make(chan struct{})
	if err := e.During(t.Context(), func(Mode) error {
		go func() {
			defer close(off)
			if _, err := e.TurnOff(t.Context()); err != nil {
				t.Error(err)
			}
		}()
		select {
		case <-off:
			t.Error("it was turned off meanwhile")
		case <-time.After(100 * time.Millisecond): // long enough for it to be, were nothing in the way
		}
		if _, on := e.Mode(); !on {
			t.Error("it is off meanwhile")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	<-off
	if _, on := e.Mode(); on {
		t.Error("it stays on after")
	}
}

func TestStoppedLog(t *testing.T) {
	t.Parallel()
	if err := New().Flush(t.Context()); !errors.Is(err, ErrStopped) {
		t.Errorf("before it starts: %v", err)
	}
	if _, err := New().Join(false); !errors.Is(err, ErrStopped) {
		t.Errorf("following before it starts: %v", err)
	}
	e := start(t, nil)
	e.log.Info("the last line")
	e.stop()
	if _, err := e.TurnOn(t.Context(), nil, e.admin); !errors.Is(err, ErrStopped) {
		t.Errorf("after it stopped: %v", err)
	}
	if n, _ := e.q.NewestLogLine(t.Context()); n != 1 {
		t.Error("the last line is lost")
	}
	e.log.Info("nobody is there") // must not wait
}

// Everything at once, for the race detector.
func TestLogConcurrently(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			log := e.in(logline.Parts[i])
			for n := range 100 {
				log.Info("line", "n", n, "session", fmt.Sprint("session-", i))
				log.Debug("step", "n", n)
			}
		})
		wg.Go(func() {
			for range 5 {
				_, _ = e.TurnOn(t.Context(), nil, e.admin)
				_, _ = e.Mark(t.Context(), "", e.admin)
				_, _ = e.State(t.Context())
				_, _, _ = e.Found(t.Context())
				_, _ = e.TurnOff(t.Context())
			}
		})
	}
	wg.Wait()
	e.flush()
}

// BenchmarkKeep is writing a batch of 200 lines, with and without rules to
// run on them.
func BenchmarkKeep(b *testing.B) {
	for _, on := range []bool{false, true} {
		b.Run(map[bool]string{false: "off", true: "on"}[on], func(b *testing.B) {
			conn, q := dbtest.Open(b)
			l := New()
			ctx, cancel := context.WithCancel(b.Context())
			if err := l.Start(ctx, Options{Conn: conn, Queries: q, Settings: settings.New(q), Log: slog.New(slog.DiscardHandler)}); err != nil {
				b.Fatal(err)
			}
			defer func() { cancel(); <-l.Done() }()
			if on {
				u, err := q.CreateUser(ctx, db.CreateUserParams{Name: "Robin", PasswordHash: "unused", IsAdmin: 1})
				if err != nil {
					b.Fatal(err)
				}
				if _, err := l.TurnOn(ctx, []logline.Part{logline.Everything}, u.ID); err != nil {
					b.Fatal(err)
				}
			}
			log := slog.New(logline.Wrap(slog.DiscardHandler, l))
			for b.Loop() {
				for i := range batchSize {
					log.Info("http", "method", "GET", "path", "/api/shows/12", "status", 200, "bytes", 18234, "dur", "1.2ms", "n", i)
				}
				if err := l.Flush(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
