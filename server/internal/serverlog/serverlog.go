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
// What somebody who never signed in has the server log is kept apart from
// both, so that they can't push the rest out, and so is what the apps'
// players tell (apps.go). Of lines that say the same again and again a few a
// minute are kept and the others counted (few.go).
//
// Whoever a line's values name is taken out of it as it is written: people
// and the server itself for good, and the machines that convert so that the
// log's key can be told something else in their place (logline.Names).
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
	"maps"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/settings"
)

// How long the lines of each depth are kept, and how many at most, the
// oldest going first.
const (
	UsualDays     = 14
	UsualLines    = 20_000
	DetailedDays  = 7
	DetailedLines = 100_000
	// AppsLines are the most kept of what the apps' players tell, which is
	// detailed logging's and beside its others: however many apps send, and
	// however much, they push out each other's lines and nobody else's.
	AppsLines = 20_000
	// outsideLines are the most kept of those a stranger caused, of each
	// depth and as long as its others, and the most that detailed logging
	// takes of them in a minute.
	outsideLines = 5000
	// The lines within MarkAround of a marked moment don't count to the
	// others' number, up to nearLines of them of each depth: past that the
	// oldest count again.
	MarkAround = 2 * time.Minute
	nearLines  = 20_000
)

const (
	queueSize  = 4096
	batchSize  = 200
	batchEvery = 500 * time.Millisecond
	// pruneEvery and pruneAfter are how often lines past their number are
	// deleted while some are written: every so long, and sooner after so
	// many new ones, which is what the limits are gone over by in between.
	// Those past their time are looked for once in ageEvery. A server that
	// logs nothing reads and writes nothing for it, so its disk can sleep.
	pruneEvery = 10 * time.Minute
	pruneAfter = 5000
	ageEvery   = 24 * time.Hour
	// deleteSome is how many lines one statement deletes, so nothing else
	// waits long to write.
	deleteSome = 2000
	// namesKept bounds the names of deleted accounts, and of machines, that
	// are still looked for.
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
	// With writes what else goes with each batch of lines, in its
	// transaction, so that nothing has the disk woken for it alone.
	With func(ctx context.Context, q *db.Queries) error
	// Changed is told when the mode, the key or what was found changes.
	Changed func()
	Log     *slog.Logger
	Now     func() time.Time
	// limits stands in for the kept lengths in tests; nil is the real ones.
	limits *limits
}

type limits struct{ usual, detailed, apps, outside, near int64 }

// Log is the kept log. It takes lines from the moment it is made, and
// writes them once it is started.
type Log struct {
	ch      chan *logline.Line
	dropped atomic.Int64
	// mode is detailed logging while it is on; nil is off. Every record
	// below Info asks it, so it is read without a lock.
	mode   atomic.Pointer[Mode]
	newest atomic.Int64
	few    few
	apps   apps
	do     chan func()
	done   chan struct{}
	o      Options

	mu      sync.Mutex
	wake    chan struct{} // closed when there is something new to read
	readers []*Reader     // the oldest first
	running bool

	// What follows belongs to the writer's goroutine.
	batch    []*logline.Line
	ends     *time.Timer
	plays    map[string]string // sessions' plays, once known
	order    []string
	names    logline.Names // of the three below
	named    bool          // they were made
	people   map[string]bool
	servers  map[string]bool      // what this one is and was called
	machines map[string]time.Time // machines' names, and when each was last noted
	markedAt time.Time
	markFrom int64           // the first line of the time before it
	counts   map[under]int64 // nil until they are counted
	pruned   time.Time
	aged     time.Time
	fewSince time.Time
	written  int // since pruned
	failing  bool
	finder   *finder
	over     *over // a run whose end isn't saved yet
}

// under is what one limit is on: the lines of a depth, and those of them
// near a marked moment apart.
type under struct{ depth, near int64 }

// The depths, as the database has them: a stranger's lines are outside more,
// and an app's fromApp more.
const (
	usual    = 0
	detailed = 1
	outside  = 2
	fromApp  = 4
)

func (l *Line) under() under {
	u := under{usual, db.BoolInt(l.NearMark)}
	if l.Detailed {
		u.depth += detailed
	}
	if l.Outside {
		u.depth += outside
	}
	if l.Source == logline.SourceApp {
		u.depth += fromApp
	}
	return u
}

// New makes a log that keeps lines waiting until Start.
func New() *Log {
	return &Log{ch: make(chan *logline.Line, queueSize), do: make(chan func()), done: make(chan struct{}), wake: make(chan struct{}),
		plays: map[string]string{}, people: map[string]bool{}, servers: map[string]bool{}, machines: map[string]time.Time{}, ends: stopped()}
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
	return l.Covers(s.Part)
}

// Covers reports whether detailed logging is on for a part: what only it
// needs is made, or asked of an app, while this is true.
func (l *Log) Covers(p logline.Part) bool {
	m := l.mode.Load()
	return m != nil && m.covers(p)
}

// Take queues a line without waiting; a full queue counts it as lost. One
// that says again what a few have said this minute is counted, and kept only
// as detailed logging keeps lines. A stranger's have room for so many a
// minute there, and never more than half the queue.
func (l *Log) Take(line *logline.Line) {
	if line.Few && !line.Detailed && !l.few.first(line) {
		if !l.Covers(line.Part) {
			return
		}
		again := *line
		again.Detailed = true
		line = &again
	}
	if line.Outside && (len(l.ch) >= cap(l.ch)/2 || line.Detailed && !l.few.room()) {
		l.few.leave(line)
		return
	}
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
		o.limits = &limits{usual: UsualLines, detailed: DetailedLines, apps: AppsLines, outside: outsideLines, near: nearLines}
	}
	l.o = o
	l.few.most(o.limits.outside)
	l.servers[settings.DefaultServerName()] = true
	machines, err := o.Queries.ListLogMachines(ctx)
	if err != nil {
		return err
	}
	for _, m := range machines {
		l.machines[m.Name] = db.ParseTime(m.SeenAt)
	}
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

// keepTime acts on the times that have come: detailed logging's end, the
// minute's count of lines that said the same, and the limits.
func (l *Log) keepTime() {
	now := l.o.Now()
	if m := l.mode.Load(); m != nil && !m.Until.After(now) {
		l.end(m.Until)
		l.o.Log.Info("detailed logging ended: its time was up", "parts", m.Parts, "since", m.Since)
	}
	l.finish()
	l.tellSending()
	if since(now, l.fewSince) >= time.Minute {
		l.fewSince = now
		if more := l.few.turn(now); len(more) > 0 {
			l.keep(more)
		}
	}
	old := since(now, l.aged) >= ageEvery
	if l.written >= pruneAfter || (l.written > 0 || old) && since(now, l.pruned) >= pruneEvery {
		l.pruned, l.written = now, 0
		if err := l.prune(now, old); err != nil {
			l.written = 1 // there is still something to do
			l.o.Log.Warn("old lines of the log could not be deleted; trying again in ten minutes", "err", err)
		}
	}
}

// since is how long ago at was, and for ever when the clock has gone back
// past it.
func since(now, at time.Time) time.Duration {
	if now.Before(at) {
		return math.MaxInt64
	}
	return now.Sub(at)
}

// flush writes the batch, and looks in it for what went wrong while
// detailed logging is on.
func (l *Log) flush() {
	if n := l.dropped.Swap(0); n > 0 {
		l.batch = append(l.batch, logline.Line{At: l.o.Now(), Level: slog.LevelWarn, Part: logline.Everything, Area: logline.AreaServer,
			Source: logline.SourceServer, Code: logline.CodeLinesLost}.Saying(fmt.Sprintf("%s lines=%d", LinesLost, n)))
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
	kept := make([]Line, len(lines))
	for i, line := range lines {
		k := &kept[i]
		k.Line, k.around = *line, l.markFrom
		k.At = k.At.UTC().Truncate(time.Millisecond)
		// Asked for before anything is written: playback may hold its own
		// lock, and nobody else can write while this does.
		k.Play = l.playOf(line)
		k.NearMark = line.Source == logline.SourceMark || !l.markedAt.IsZero() && absolute(k.At.Sub(l.markedAt)) <= MarkAround
	}
	var noted []string
	err := db.RetryBusy(ctx, time.Minute, func() error {
		return l.o.Queries.Transaction(ctx, func(q *db.Queries) error {
			if err := l.learnNames(ctx, q, lines); err != nil {
				return err
			}
			for i, line := range lines {
				k := &kept[i]
				k.Text, k.Data = line.Nameless(l.names), line.Data
				if k.Data != "" {
					k.Data = l.names.HideData(k.Data)
				}
				// A worker or a recording may be called after somebody.
				k.Channel, k.Recording, k.Machine = l.names.Hide(line.Channel), l.names.Hide(line.Recording), logline.Marked(l.names.Machine(line.Machine), nil)
				var err error
				if k.ID, err = q.AddLogLine(ctx, k.row()); err != nil {
					return err
				}
			}
			var err error
			if noted, err = l.noteMachines(ctx, q, lines); err != nil {
				return err
			}
			if l.o.With != nil {
				return l.o.With(ctx, q)
			}
			return nil
		})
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
	m := l.mode.Load()
	finds := m != nil && l.finder != nil
	var marked []Line
	if finds {
		marked = slices.Clone(kept)
	}
	for i := range kept {
		if l.counts != nil {
			l.counts[kept[i].under()]++
		}
		kept[i].plain() // for the rules, and whoever marks a moment
	}
	for _, m := range noted {
		l.machines[m] = l.o.Now()
	}
	if finds {
		l.look(m, kept, marked)
	}
	l.tell()
	return kept
}

// noteMachines keeps the names of the machines lines are about for as long
// as lines may have them, writing each once a day, and returns those it did.
func (l *Log) noteMachines(ctx context.Context, q *db.Queries, lines []*logline.Line) (noted []string, err error) {
	now := l.o.Now()
	for _, line := range lines {
		for _, m := range line.Machines {
			if last, known := l.machines[m]; !known || since(now, last) < ageEvery || slices.Contains(noted, m) {
				continue
			}
			if err := q.SawLogMachine(ctx, db.SawLogMachineParams{Name: m, SeenAt: db.FormatTime(now)}); err != nil {
				return nil, err
			}
			noted = append(noted, m)
		}
	}
	return noted, nil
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

// learnNames keeps the names to leave out of lines up to date: of people, of
// the machines that convert and those lines are about, and this server's own,
// with what each was called before.
func (l *Log) learnNames(ctx context.Context, q *db.Queries, lines []*logline.Line) error {
	rows, err := q.ListLogNames(ctx)
	if err != nil {
		return err
	}
	known := len(l.people) + len(l.servers) + len(l.machines)
	machine := func(name string) {
		if _, ok := l.machines[name]; !ok && name != "" && len(l.machines) < namesKept {
			l.machines[name] = time.Time{}
		}
	}
	for _, r := range rows {
		switch {
		case r.Kind == "machine":
			machine(r.Name)
		case r.Kind == "server" && len(l.servers) < namesKept:
			l.servers[r.Name] = true
		case r.Kind == "person" && len(l.people) < namesKept:
			l.people[r.Name] = true
		}
	}
	for _, line := range lines {
		for _, m := range line.Machines {
			machine(m)
		}
	}
	if !l.named || len(l.people)+len(l.servers)+len(l.machines) > known {
		l.named = true
		l.names = logline.NamesOf(slices.Sorted(maps.Keys(l.people)), slices.Sorted(maps.Keys(l.machines)), slices.Sorted(maps.Keys(l.servers)))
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

// prune deletes the lines past their number and, with old, those past their
// time: the oldest under each limit, so only those that go are read.
func (l *Log) prune(now time.Time, old bool) error {
	ctx, q := context.Background(), l.o.Queries
	if l.counts == nil {
		rows, err := q.CountLogLines(ctx)
		if err != nil {
			return err
		}
		l.counts = map[under]int64{}
		for _, r := range rows {
			l.counts[under{r.Depth, r.NearMark}] = r.Lines
		}
	}
	limits := l.o.limits
	for _, d := range []struct {
		depth, lines int64
		days         int
	}{{usual, limits.usual, UsualDays}, {detailed, limits.detailed, DetailedDays}, {fromApp + detailed, limits.apps, DetailedDays},
		{outside + usual, limits.outside, UsualDays}, {outside + detailed, limits.outside, DetailedDays}} {
		rest, near := under{d.depth, 0}, under{d.depth, 1}
		for _, u := range []under{rest, near} {
			if !old || l.counts[u] == 0 {
				continue
			}
			first, err := q.FirstLogLineKept(ctx, db.FirstLogLineKeptParams{Depth: u.depth, NearMark: u.near, At: db.FormatTime(now.AddDate(0, 0, -d.days))})
			if err != nil {
				return err
			}
			if first == 0 {
				first = l.newest.Load() + 1 // every one is too old
			}
			if err := l.deleteLines(ctx, u, first, l.counts[u]); err != nil {
				return err
			}
		}
		// Marking a moment only ever keeps lines: those there is no more room
		// for beside the others are among them again, as if nobody had.
		if err := l.some(l.counts[near]-limits.near, func(n int64) (int64, error) {
			n, err := q.ForgetLogMarks(ctx, db.ForgetLogMarksParams{Depth: d.depth, Limit: n})
			l.counts[near] -= n
			l.counts[rest] += n
			return n, err
		}); err != nil {
			return err
		}
		if err := l.deleteLines(ctx, rest, math.MaxInt64, l.counts[rest]-d.lines); err != nil {
			return err
		}
	}
	if !old {
		return nil
	}
	then := db.FormatTime(now.AddDate(0, 0, -UsualDays))
	if err := db.RetryBusy(ctx, time.Minute, func() error { return q.PruneLogRuns(ctx, &then) }); err != nil {
		return err
	}
	// A name is noted once a day, so one may be of a line a day younger.
	then = db.FormatTime(now.AddDate(0, 0, -UsualDays-1))
	if err := db.RetryBusy(ctx, time.Minute, func() error { return q.PruneLogMachines(ctx, then) }); err != nil {
		return err
	}
	l.aged = now
	return nil
}

// deleteLines deletes the oldest lines under a limit, those before an id and
// so many at most.
func (l *Log) deleteLines(ctx context.Context, u under, before, most int64) error {
	return l.some(most, func(n int64) (int64, error) {
		n, err := l.o.Queries.DeleteLogLinesBefore(ctx, db.DeleteLogLinesBeforeParams{Depth: u.depth, NearMark: u.near, ID: before, Limit: n})
		l.counts[u] -= n
		return n, err
	})
}

// some has fn change so many lines at most, some at a time, until it finds no
// more of them.
func (l *Log) some(most int64, fn func(n int64) (int64, error)) error {
	for most > 0 {
		n, did := min(most, deleteSome), int64(0)
		if err := db.RetryBusy(context.Background(), time.Minute, func() (err error) {
			did, err = fn(n)
			return err
		}); err != nil {
			return err
		}
		if most -= did; did < n {
			return nil
		}
	}
	return nil
}

func absolute(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
