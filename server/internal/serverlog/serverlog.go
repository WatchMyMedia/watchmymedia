// Package serverlog keeps the server's own log, cleaned (internal/logline),
// so an admin can read it wherever the server runs, and an assistant can
// follow it with a key that reads nothing else.
//
// There are two depths. The usual log is always kept: Info and above, less
// an ordinary request's own line. Detailed logging adds Debug lines and
// every request's for the parts of the server it covers, for an hour at a
// time (mode.go); while it is on, rules look for what went wrong in the
// lines as they are kept (found.go). Readers follow the lines from the
// database as they are written (read.go), so none is ever waited for.
//
// One goroutine owns the writing, the mode and what was found. Taking a
// line is putting a pointer in a bounded queue: a package that logs never
// waits here, and what doesn't fit is counted and said.
package serverlog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/settings"
)

// How long the lines of each depth are kept, and how many at most, the
// oldest going first. The lines within MarkAround of a marked moment are
// kept for their time however many there are.
const (
	UsualDays     = 14
	UsualLines    = 20_000
	DetailedDays  = 7
	DetailedLines = 100_000
	MarkAround    = 2 * time.Minute
)

const (
	queueSize  = 4096
	batchSize  = 200
	batchEvery = 500 * time.Millisecond
	// pruneEvery and pruneAfter are how often old lines are deleted: every
	// so long, and sooner after so many new ones. The limits are gone over
	// by that much in between, and nothing is counted as a line is written.
	pruneEvery = 10 * time.Minute
	pruneAfter = 5000
	// deleteSome is how many lines one statement deletes, so nothing else
	// waits long to write.
	deleteSome = 2000
	// namesKept bounds the names of deleted accounts still looked for.
	namesKept = 1000
)

// LinesLost is what the log says when it lost some.
const LinesLost = "lines of the log were lost: the server logged faster than they could be kept"

var (
	// ErrStopped is a call on a log that isn't being written: not started
	// yet, or stopping with the server.
	ErrStopped = errors.New("the server's log isn't being kept now")
	// ErrOff is a call that needs detailed logging on.
	ErrOff = errors.New("detailed logging is off")
)

// Options are what the log works with once the database is open.
type Options struct {
	Conn     *sql.DB
	Queries  *db.Queries
	Settings *settings.Store
	// Resolve gives a playback session's play, or "".
	Resolve func(session string) string
	// Changed is told when the mode, the key or what was found changes.
	Changed func()
	Log     *slog.Logger
	Now     func() time.Time
	// limits stands in for the kept lengths in tests; nil is the real ones.
	limits *limits
}

type limits struct{ usual, detailed int64 }

// Log is the kept log. It takes lines from the moment it is made, and
// writes them once it is started.
type Log struct {
	ch      chan *logline.Line
	dropped atomic.Int64
	// mode is detailed logging while it is on; nil is off. Every record
	// below Info asks it, so it is read without a lock.
	mode   atomic.Pointer[Mode]
	newest atomic.Int64
	do     chan func()
	done   chan struct{}
	o      Options

	mu      sync.Mutex
	wake    chan struct{} // closed when there is something new to read
	readers int
	running bool

	// What follows belongs to the writer's goroutine.
	batch    []*logline.Line
	ends     *time.Timer
	plays    map[string]string // sessions' plays, once known
	order    []string
	names    []string
	named    map[string]bool
	markedAt time.Time
	markFrom int64 // the first line of the time before it
	pruned   time.Time
	written  int // since pruned
	failing  bool
	finder   *finder
}

// New makes a log that keeps lines waiting until Start.
func New() *Log {
	return &Log{ch: make(chan *logline.Line, queueSize), do: make(chan func()), done: make(chan struct{}), wake: make(chan struct{}),
		plays: map[string]string{}, named: map[string]bool{}, ends: stopped()}
}

// stopped is a timer that hasn't been set.
func stopped() *time.Timer {
	t := time.NewTimer(time.Hour)
	t.Stop()
	return t
}

// Wants makes the log a sink of the server's lines (logline.Sink): the
// usual ones always, and the rest while detailed logging covers their part.
func (l *Log) Wants(level slog.Level, s logline.Scope) bool {
	if level >= slog.LevelInfo && !s.Detailed {
		return true
	}
	m := l.mode.Load()
	return m != nil && m.covers(s.Part)
}

// Take queues a line without waiting; a full queue counts it as lost.
func (l *Log) Take(line *logline.Line) {
	select {
	case l.ch <- line:
	default:
		l.dropped.Add(1)
	}
}

// Start takes up where the server stopped, and writes lines until ctx
// ends; Done then closes. Detailed logging whose hour isn't over is on
// again.
func (l *Log) Start(ctx context.Context, o Options) error {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.limits == nil {
		o.limits = &limits{UsualLines, DetailedLines}
	}
	l.o = o
	newest, err := o.Queries.NewestLogLine(ctx)
	if err != nil {
		return err
	}
	l.newest.Store(newest)
	if err := l.resume(ctx); err != nil {
		return err
	}
	l.mu.Lock()
	l.running = true
	l.mu.Unlock()
	go l.write(ctx)
	return nil
}

// Done closes once the writer has written its last line.
func (l *Log) Done() <-chan struct{} { return l.done }

// run runs fn between two batches, after every line queued so far is
// written, and returns its error. It is how everything but taking a line
// reaches the writer's state.
func (l *Log) run(ctx context.Context, fn func() error) error {
	l.mu.Lock()
	running := l.running
	l.mu.Unlock()
	if !running {
		return ErrStopped
	}
	reply := make(chan error, 1)
	select {
	case l.do <- func() { reply <- fn() }:
	case <-l.done:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
	// Once taken it runs to its end, which a caller that has gone away
	// must not cut short.
	return <-reply
}

// Flush waits until the lines queued so far are written, and the times
// that have come are acted on.
func (l *Log) Flush(ctx context.Context) error { return l.run(ctx, func() error { return nil }) }

func (l *Log) write(ctx context.Context) {
	defer close(l.done)
	soon := stopped()
	defer soon.Stop()
	defer l.ends.Stop()
	minute := time.NewTicker(time.Minute)
	defer minute.Stop()
	for {
		select {
		case <-ctx.Done():
			l.drain()
			l.flush()
			return
		case line := <-l.ch:
			l.batch = append(l.batch, line)
			if len(l.batch) == 1 {
				soon.Reset(batchEvery)
			}
			if len(l.batch) >= batchSize {
				l.flush()
			}
		case <-soon.C:
			l.flush()
		case fn := <-l.do:
			l.drain()
			l.flush()
			l.keepTime()
			fn()
		case <-l.ends.C:
			l.flush()
			l.keepTime()
		case <-minute.C:
			l.keepTime()
		}
	}
}

// drain moves what is queued now into the batch.
func (l *Log) drain() {
	for range len(l.ch) {
		l.batch = append(l.batch, <-l.ch)
	}
}

// keepTime acts on the times that have come: detailed logging's end, and
// the limits.
func (l *Log) keepTime() {
	now := l.o.Now()
	if m := l.mode.Load(); m != nil && !m.Until.After(now) {
		l.end(m.Until)
		l.o.Log.Info("detailed logging ended: its time was up", "parts", m.Parts, "since", m.Since)
	}
	if now.Sub(l.pruned) >= pruneEvery || now.Before(l.pruned) || l.written >= pruneAfter {
		l.pruned, l.written = now, 0
		if err := l.prune(now); err != nil {
			l.o.Log.Warn("old lines of the log could not be deleted; trying again in ten minutes", "err", err)
		}
	}
}

// flush writes the batch, and looks in it for what went wrong while
// detailed logging is on.
func (l *Log) flush() {
	if n := l.dropped.Swap(0); n > 0 {
		l.batch = append(l.batch, &logline.Line{At: l.o.Now(), Level: slog.LevelWarn, Part: logline.Everything, Area: logline.AreaServer,
			Source: logline.SourceServer, Msg: LinesLost, Text: fmt.Sprintf("%s lines=%d", LinesLost, n)})
	}
	for left := l.batch; len(left) > 0; {
		n := min(len(left), batchSize)
		l.keep(left[:n])
		left = left[n:]
	}
	clear(l.batch)
	l.batch = l.batch[:0]
	if l.written >= pruneAfter {
		l.keepTime()
	}
}

// keep writes lines in one transaction and tells readers. It returns the
// lines as they were kept, or none when they could not be, which is logged
// once until it works again: the line saying so has to be kept too.
func (l *Log) keep(lines []*logline.Line) []Line {
	ctx := context.Background()
	var kept []Line
	err := db.RetryBusy(ctx, time.Minute, func() error {
		kept = kept[:0]
		tx, err := l.o.Conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		q := l.o.Queries.WithTx(tx)
		if err := l.learnNames(ctx, q); err != nil {
			return err
		}
		for _, line := range lines {
			k := Line{Line: *line, around: l.markFrom}
			k.At = k.At.UTC().Truncate(time.Millisecond)
			k.Text = line.Nameless(l.names)
			// A worker or a recording may be called after somebody.
			k.Channel, k.Recording, k.Machine = logline.Unnamed(line.Channel, l.names), logline.Unnamed(line.Recording, l.names), logline.Unnamed(line.Machine, l.names)
			k.Play = l.playOf(line)
			k.NearMark = line.Source == logline.SourceMark || !l.markedAt.IsZero() && absolute(k.At.Sub(l.markedAt)) <= MarkAround
			id, err := q.AddLogLine(ctx, k.row())
			if err != nil {
				return err
			}
			k.ID = id
			kept = append(kept, k)
		}
		return tx.Commit()
	})
	if err != nil {
		l.dropped.Add(int64(len(lines)))
		if !l.failing {
			l.failing = true
			l.o.Log.Error("the log's lines could not be kept", "lines", len(lines), "err", err)
		}
		return nil
	}
	l.failing = false
	if len(kept) == 0 {
		return nil
	}
	l.newest.Store(kept[len(kept)-1].ID)
	l.written += len(kept)
	if m := l.mode.Load(); m != nil && l.finder != nil {
		l.look(m, kept)
	}
	l.tell()
	return kept
}

// tell wakes the readers.
func (l *Log) tell() {
	l.mu.Lock()
	close(l.wake)
	l.wake = make(chan struct{})
	l.mu.Unlock()
}

// CheckReaders has each reader's leave to read checked again now, as when
// somebody was signed out.
func (l *Log) CheckReaders() { l.tell() }

// KeyChanged says the log's key was made or ended: a reader with one that
// ended stops.
func (l *Log) KeyChanged() {
	l.tell()
	l.changed()
}

// changed says the mode, the key or what was found changed.
func (l *Log) changed() {
	if l.o.Changed != nil {
		l.o.Changed()
	}
}

// learnNames keeps the names to leave out of lines up to date, with those
// of accounts since deleted.
func (l *Log) learnNames(ctx context.Context, q *db.Queries) error {
	now, err := q.ListUserNames(ctx)
	if err != nil {
		return err
	}
	for _, n := range now {
		if !l.named[n] && len(l.names) < namesKept {
			l.named[n] = true
			l.names = append(l.names, n)
		}
	}
	return nil
}

// playOf is the play a line is about: its own, or its session's, which is
// remembered for the lines after the session ends.
func (l *Log) playOf(line *logline.Line) string {
	if line.Play != "" || line.Session == "" {
		return line.Play
	}
	if p, ok := l.plays[line.Session]; ok {
		return p
	}
	if l.o.Resolve == nil {
		return ""
	}
	p := l.o.Resolve(line.Session)
	if p == "" {
		return ""
	}
	l.plays[line.Session] = p
	l.order = append(l.order, line.Session)
	if len(l.order) > 1024 {
		delete(l.plays, l.order[0])
		l.order = l.order[1:]
	}
	return p
}

// prune deletes what is past its time or its number, each by the lines'
// ids: the oldest go first, so only those that go are read.
func (l *Log) prune(now time.Time) error {
	ctx := context.Background()
	q := l.o.Queries
	for _, d := range []struct {
		detailed, count int64
		days            int
	}{{0, l.o.limits.usual, UsualDays}, {1, l.o.limits.detailed, DetailedDays}} {
		first, err := q.FirstLogLineKept(ctx, db.FirstLogLineKeptParams{Detailed: d.detailed, At: db.FormatTime(now.AddDate(0, 0, -d.days))})
		if err != nil {
			return err
		}
		if first == 0 {
			first = l.newest.Load() + 1 // every line of this depth is too old
		}
		if err := deleteLines(ctx, func() (int64, error) {
			return q.DeleteLogLinesBefore(ctx, db.DeleteLogLinesBeforeParams{Detailed: d.detailed, ID: first, Limit: deleteSome})
		}); err != nil {
			return err
		}
		over, err := q.LogLineOverCount(ctx, db.LogLineOverCountParams{Detailed: d.detailed, Offset: d.count})
		if err != nil {
			return err
		}
		if over == 0 {
			continue
		}
		if err := deleteLines(ctx, func() (int64, error) {
			return q.DeleteLogLinesOverCount(ctx, db.DeleteLogLinesOverCountParams{Detailed: d.detailed, ID: over, Limit: deleteSome})
		}); err != nil {
			return err
		}
	}
	old := db.FormatTime(now.AddDate(0, 0, -UsualDays))
	return db.RetryBusy(ctx, time.Minute, func() error { return q.PruneLogRuns(ctx, &old) })
}

// deleteLines runs a delete of deleteSome lines at most until one deletes
// fewer.
func deleteLines(ctx context.Context, some func() (int64, error)) error {
	for {
		var n int64
		if err := db.RetryBusy(ctx, time.Minute, func() (err error) { n, err = some(); return err }); err != nil || n < deleteSome {
			return err
		}
	}
}

func absolute(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
