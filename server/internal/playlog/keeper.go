// Package playlog keeps the lines the server logs while serving a play,
// for as long as Activity keeps the play, and explains a play from them
// through a model on an admin's request.
//
// The Keeper is a sink of the server's cleaned lines (internal/logline):
// each one at Info or above that names a playback session or a play is
// queued, and written in the background. Taking a line never waits and
// never reads the database: the playback manager logs while holding its
// own lock, so a session is told apart from its play in the keeper's
// goroutine.
package playlog

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/logline"
)

const (
	// MaxLines is the most lines a play keeps: its first keepFirst, and
	// the newest after them.
	MaxLines   = 300
	keepFirst  = 100
	queueSize  = 4096
	batchSize  = 200
	batchEvery = 500 * time.Millisecond
	// orphanAge is how long lines of a play Activity never kept stay.
	orphanAge = 24 * time.Hour
)

// entry is one line on its way to the database.
type entry struct {
	at      time.Time
	level   slog.Level
	area    string
	line    string
	data    string
	session string
	play    string
	code    string // for the kept log (logline.Line.Code)
}

// Options are what the keeper works with once the database is open.
type Options struct {
	Conn    *sql.DB
	Queries *db.Queries
	// Resolve gives a playback session's play, or "".
	Resolve func(session string) string
	Bus     *events.Bus
	Gateway ai.Gateway
	Log     *slog.Logger
	Now     func() time.Time
	// Also is given the lines the keeper writes itself; nil for nobody.
	Also func(*logline.Line)
}

// Keeper writes a play's lines and reads them back.
type Keeper struct {
	ch       chan entry
	attached atomic.Bool
	o        Options

	mu       sync.Mutex
	sessions map[string]string
	order    []string
	flushed  chan struct{}
	kick     chan struct{}
	pending  atomic.Int64
	dropped  atomic.Int64

	// clock times how long a transaction held the write lock: time.Now,
	// but for a test that stops it. Options.Now is the time of day.
	clock func() time.Time
	// wrote, when a test sets it before Start, is told how many lines each
	// transaction that committed wrote; paused, how long the keeper leaves
	// the lock after each, in place of waiting.
	wrote  func(lines int)
	paused func(time.Duration)
}

// NewKeeper makes a keeper that drops lines until Start.
func NewKeeper() *Keeper {
	return &Keeper{ch: make(chan entry, queueSize), sessions: map[string]string{}, flushed: make(chan struct{}, 1), kick: make(chan struct{}, 1), clock: time.Now}
}

// Start begins writing lines and following plays' activity, until ctx
// ends; the channel closes once it has.
func (k *Keeper) Start(ctx context.Context, o Options) <-chan struct{} {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Gateway == nil {
		o.Gateway = ai.Off{}
	}
	k.o = o
	k.attached.Store(true)
	done := make(chan struct{})
	var wg sync.WaitGroup
	if o.Bus != nil {
		ch, cancel := o.Bus.Subscribe()
		wg.Go(func() {
			defer cancel()
			for {
				select {
				case <-ctx.Done():
					return
				case e, ok := <-ch:
					if !ok {
						return
					}
					k.activity(e)
				}
			}
		})
	}
	wg.Go(func() { k.write(ctx) })
	go func() {
		wg.Wait()
		k.attached.Store(false)
		close(done)
	}()
	return done
}

// put hands a line to the writer without waiting; a full queue drops it
// and counts it.
func (k *Keeper) put(e entry) {
	if !k.attached.Load() {
		return
	}
	k.pending.Add(1)
	select {
	case k.ch <- e:
	default:
		k.pending.Add(-1)
		k.dropped.Add(1)
	}
}

// Flush waits until the lines queued so far are written. For tests.
func (k *Keeper) Flush(ctx context.Context) {
	for k.pending.Load() > 0 {
		select {
		case k.kick <- struct{}{}:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-k.flushed:
		case <-time.After(batchEvery):
		}
	}
}

func (k *Keeper) write(ctx context.Context) {
	tick := time.NewTicker(batchEvery)
	defer tick.Stop()
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	var batch []entry
	flush := func() {
		if n := k.dropped.Swap(0); n > 0 {
			k.o.Log.Warn("lines of plays were lost: the server logged faster than they could be kept", logline.CodeKey, logline.CodeLinesLost, "lines", n)
		}
		if len(batch) == 0 {
			return
		}
		n := int64(len(batch))
		if err := k.store(context.WithoutCancel(ctx), batch); err != nil {
			k.o.Log.Warn("could not keep a play's log lines", "lines", len(batch), "err", err)
		}
		batch = batch[:0]
		k.pending.Add(-n)
		select {
		case k.flushed <- struct{}{}:
		default:
		}
	}
	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case e := <-k.ch:
					batch = append(batch, e)
				default:
					flush()
					return
				}
			}
		case e := <-k.ch:
			batch = append(batch, e)
			if len(batch) >= batchSize {
				flush()
			}
		case <-tick.C:
			flush()
		case <-k.kick:
			for len(batch) < batchSize {
				select {
				case e := <-k.ch:
					batch = append(batch, e)
					continue
				default:
				}
				break
			}
			flush()
		case <-prune.C:
			cut := db.FormatTime(k.o.Now().Add(-orphanAge))
			if _, err := k.o.Queries.PruneOrphanPlayLogs(ctx, cut); err != nil && ctx.Err() == nil {
				k.o.Log.Warn("could not prune play log lines", "err", err)
			}
		}
	}
}

// playOf is the play a line belongs to: its own, or its session's.
func (k *Keeper) playOf(e entry) string {
	if e.play != "" {
		return e.play
	}
	if e.session == "" {
		return ""
	}
	k.mu.Lock()
	p, ok := k.sessions[e.session]
	k.mu.Unlock()
	if ok {
		return p
	}
	if k.o.Resolve != nil {
		p = k.o.Resolve(e.session)
	}
	if p == "" {
		return ""
	}
	k.mu.Lock()
	k.sessions[e.session] = p
	k.order = append(k.order, e.session)
	if len(k.order) > 1024 {
		delete(k.sessions, k.order[0])
		k.order = k.order[1:]
	}
	k.mu.Unlock()
	return p
}

// linesPerTx is the most lines one transaction writes. The lines are
// nobody's wait, while a play's own writes (Activity's start, its reports)
// wait for the write lock for db.BusyTimeout and then fail: a batch of 200
// in one transaction held it for 0.4 s under the race detector on a busy
// Mac, and a play's write waited up to 3.6 s for its turn. 25 held it for
// 16 ms, and none waited over 94 ms. That is the likely cause of a play's
// start that failed with "database is locked" in CI's race job; the
// failure itself was never made to happen on the Mac.
//
// A connection waiting for the lock looks again only every 100 ms or so
// (SQLite's busy handler), so a backlog written in transactions back to
// back would still keep it out: after each, the keeper leaves the lock
// free for as long as it held it, and for minPause at least.
const linesPerTx = 25

// minPause is the least the write lock is left free after a transaction.
// On Windows the clock Go reads moves in steps, of 15.6 ms unless a
// program asked for shorter ones, so a hold of up to a whole step can
// measure as nothing, and most are shorter: 25 lines take 0.2 to 3 ms. 16
// ms is the longest hold the clock can miss, so the lock is still free for
// as long as it was held, whatever the clock said. It costs nobody a wait:
// the lines are written in the background, and the whole queue's take 2.7 s
// longer, at a shutdown that gives them 15.
const minPause = 16 * time.Millisecond

// store writes a batch of lines, linesPerTx at a time.
func (k *Keeper) store(ctx context.Context, batch []entry) error {
	var lines []line
	for _, e := range batch {
		if p := k.playOf(e); p != "" {
			lines = append(lines, line{p, e})
		}
	}
	for len(lines) > 0 {
		chunk := lines[:min(len(lines), linesPerTx)]
		lines = lines[len(chunk):]
		// Each is a transaction of its own, safe to try again whole.
		var held time.Duration
		if err := db.RetryBusy(ctx, time.Minute, func() (err error) {
			held, err = k.storeLines(ctx, chunk)
			return err
		}); err != nil {
			return err
		}
		k.yield(held)
	}
	return nil
}

// yield leaves the write lock to others for as long as the keeper held it,
// as far as the clock could tell, and for minPause at least.
func (k *Keeper) yield(held time.Duration) {
	pause := max(held, minPause)
	if k.paused != nil {
		k.paused(pause)
		return
	}
	time.Sleep(pause)
}

// line is a log line and the play it is kept for.
type line struct {
	play string
	e    entry
}

// storeLines writes lines in one transaction, and says how long it held
// the write lock, which can measure as nothing (minPause): each play's count is read once and written once,
// whatever number of its lines are there.
func (k *Keeper) storeLines(ctx context.Context, lines []line) (time.Duration, error) {
	tx, err := k.o.Conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	began := k.clock()
	defer func() { _ = tx.Rollback() }()
	q := k.o.Queries.WithTx(tx)
	type count struct{ next, kept int64 }
	counts := map[string]*count{}
	var plays []string
	for _, l := range lines {
		c := counts[l.play]
		if c == nil {
			row, err := q.StartPlayLog(ctx, db.StartPlayLogParams{Play: l.play, StartedAt: db.FormatTime(l.e.at)})
			if err != nil {
				return 0, err
			}
			c = &count{next: row.NextN, kept: row.Kept}
			counts[l.play] = c
			plays = append(plays, l.play)
		}
		var data *string
		if l.e.data != "" {
			data = &l.e.data
		}
		if err := q.AddPlayLogLine(ctx, db.AddPlayLogLineParams{Play: l.play, N: c.next, At: db.FormatTime(l.e.at), Level: int64(l.e.level), Area: l.e.area, Line: l.e.line, Data: data}); err != nil {
			return 0, err
		}
		c.next++
		c.kept++
		if c.kept > MaxLines {
			n, err := q.FirstPlayLogLineAfter(ctx, db.FirstPlayLogLineAfterParams{Play: l.play, N: keepFirst})
			if err != nil {
				return 0, err
			}
			if n > 0 {
				if err := q.DeletePlayLogLine(ctx, db.DeletePlayLogLineParams{Play: l.play, N: n}); err != nil {
					return 0, err
				}
				c.kept--
			}
		}
	}
	for _, p := range plays {
		c := counts[p]
		if err := q.SetPlayLogCount(ctx, db.SetPlayLogCountParams{NextN: c.next, Kept: c.kept, Play: p}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if k.wrote != nil {
		k.wrote(len(lines))
	}
	return k.clock().Sub(began), nil
}

// activity writes a play's start, waits, seeks and stop from Activity's
// events.
func (k *Keeper) activity(ev events.Event) {
	var e activity.ActivityEvent
	switch d := ev.Data.(type) {
	case activity.Started:
		e = activity.ActivityEvent(d)
	case activity.Updated:
		e = activity.ActivityEvent(d)
	case activity.Stopped:
		e = activity.ActivityEvent(d)
	default:
		return
	}
	if e.PlayID == "" {
		return
	}
	add := func(at time.Time, level slog.Level, area, code, line, data string) {
		k.queue(entry{at: at, level: level, area: area, line: line, data: data, play: e.PlayID, code: code})
	}
	if ev.Type == "activity.started" {
		add(k.o.Now(), slog.LevelInfo, AreaPlay, "", "play started at "+logline.Position(e.PositionMs), "")
	}
	// Activity tells of these within seconds, so each says when it was: a
	// wait when it was over.
	for _, a := range e.Along {
		over := a.At.Add(time.Duration(a.WaitedMs) * time.Millisecond)
		switch a.Kind {
		case activity.PlayJumped:
			add(a.At, slog.LevelInfo, AreaSeek, "", fmt.Sprintf("jumped from %s to %s", logline.Position(a.PositionMs), logline.Position(*a.ToMs)), "")
			continue
		case activity.PlaySwitched:
			line := "the viewer changed the stream at " + logline.Position(a.PositionMs)
			if a.WaitedMs > 0 {
				line += fmt.Sprintf(", which took %s", seconds(a.WaitedMs))
			}
			add(over, slog.LevelInfo, AreaPlay, "", line, "")
			continue
		}
		line := fmt.Sprintf("waited %s at %s", seconds(a.WaitedMs), logline.Position(a.PositionMs))
		if a.AfterJumpMs != nil {
			line += ", after a jump to " + logline.Position(*a.AfterJumpMs)
		}
		// Activity says which waits count, and when they are trouble. The
		// wait for the first picture is how every play starts, and a stutter
		// straight after it is the start settling: neither is a warning.
		code, startupMs, level := "", int64(0), slog.LevelWarn
		switch {
		case a.Kind == activity.PlayStarted:
			code, startupMs, level = logline.CodeFirstPicture, e.StartupMs, slog.LevelInfo
			line = fmt.Sprintf("first picture after %s, at %s", seconds(cmp.Or(startupMs, a.WaitedMs)), logline.Position(a.PositionMs))
		case a.Kind == activity.PlaySettled:
			level = slog.LevelInfo
			line = fmt.Sprintf("stuttered for %s as it began, at %s", seconds(a.WaitedMs), logline.Position(a.PositionMs))
		case a.Trouble:
			code = logline.CodeTrouble
		case a.Counted:
			code = logline.CodeWaited
		}
		data, _ := json.Marshal(struct {
			wait
			// StartupMs is how long the player says the start took.
			StartupMs int64 `json:"startupMs,omitempty"`
		}{wait{PositionMs: a.PositionMs, WaitedMs: a.WaitedMs, AfterSeekMs: a.AfterJumpMs}, startupMs})
		add(over, level, AreaPlay, code, line, string(data))
	}
	if ev.Type == "activity.stopped" {
		line := "play stopped at " + logline.Position(e.PositionMs)
		if e.Reason != "" {
			line += ": " + e.Reason
		}
		if e.Message != "" {
			line += " (" + logline.Clean(e.Message) + ")"
		}
		add(k.o.Now(), slog.LevelInfo, AreaPlay, "", line, "")
	}
}

// wait is a line's data when the player waited for the server.
type wait struct {
	PositionMs  int64  `json:"positionMs"`
	WaitedMs    int64  `json:"waitedMs"`
	AfterSeekMs *int64 `json:"afterSeekMs,omitempty"`
}

func seconds(ms int64) string {
	return fmt.Sprintf("%.1f s", float64(ms)/1000)
}
