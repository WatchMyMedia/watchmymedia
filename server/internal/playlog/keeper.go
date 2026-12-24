// Package playlog keeps the lines the server logs while serving a play,
// for as long as Activity keeps the play, and explains a play from them
// through a model on an admin's request.
//
// The server's logger is wrapped by Handler: every record goes on to the
// log as before, and a copy of each one at Info or above that names a
// playback session or a play is queued for the Keeper, which writes it in
// the background. The handler never waits and never reads the database:
// the playback manager logs while holding its own lock, so a session is
// told apart from its play in the keeper's goroutine.
package playlog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
)

// The areas of a line.
const (
	AreaPlay    = "play"
	AreaDecide  = "decide"
	AreaConvert = "convert"
	AreaSeek    = "seek"
	AreaServe   = "serve"
	AreaQuality = "quality"
	AreaFFmpeg  = "ffmpeg"
)

const (
	// MaxLines is the most lines a play keeps: its first keepFirst, and
	// the newest after them.
	MaxLines  = 300
	keepFirst = 100
	// ffmpegLines is how many lines of the converter's own output a
	// record keeps.
	ffmpegLines = 12
	queueSize   = 4096
	batchSize   = 200
	batchEvery  = 500 * time.Millisecond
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
}

// NewKeeper makes a keeper that drops lines until Start.
func NewKeeper() *Keeper {
	return &Keeper{ch: make(chan entry, queueSize), sessions: map[string]string{}, flushed: make(chan struct{}, 1), kick: make(chan struct{}, 1)}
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

// queue hands a line to the writer without waiting; a full queue drops it.
func (k *Keeper) queue(e entry) {
	if !k.attached.Load() {
		return
	}
	k.pending.Add(1)
	select {
	case k.ch <- e:
	default:
		k.pending.Add(-1)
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

// store writes a batch of lines in one transaction.
func (k *Keeper) store(ctx context.Context, batch []entry) error {
	type line struct {
		play string
		e    entry
	}
	var lines []line
	for _, e := range batch {
		if p := k.playOf(e); p != "" {
			lines = append(lines, line{p, e})
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return db.RetryBusy(ctx, time.Minute, func() error {
		tx, err := k.o.Conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		q := k.o.Queries.WithTx(tx)
		for _, l := range lines {
			row, err := q.StartPlayLog(ctx, db.StartPlayLogParams{Play: l.play, StartedAt: db.FormatTime(l.e.at)})
			if err != nil {
				return err
			}
			var data *string
			if l.e.data != "" {
				data = &l.e.data
			}
			if err := q.AddPlayLogLine(ctx, db.AddPlayLogLineParams{Play: l.play, N: row.NextN, At: db.FormatTime(l.e.at), Level: int64(l.e.level), Area: l.e.area, Line: l.e.line, Data: data}); err != nil {
				return err
			}
			kept := row.Kept + 1
			if kept > MaxLines {
				n, err := q.FirstPlayLogLineAfter(ctx, db.FirstPlayLogLineAfterParams{Play: l.play, N: keepFirst})
				if err != nil {
					return err
				}
				if n > 0 {
					if err := q.DeletePlayLogLine(ctx, db.DeletePlayLogLineParams{Play: l.play, N: n}); err != nil {
						return err
					}
					kept--
				}
			}
			if err := q.SetPlayLogCount(ctx, db.SetPlayLogCountParams{NextN: row.NextN + 1, Kept: kept, Play: l.play}); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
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
	add := func(at time.Time, level slog.Level, area, line, data string) {
		k.queue(entry{at: at, level: level, area: area, line: line, data: data, play: e.PlayID})
	}
	if ev.Type == "activity.started" {
		add(k.o.Now(), slog.LevelInfo, AreaPlay, "play started at "+position(e.PositionMs), "")
	}
	// Activity tells of these within seconds, so each says when it was: a
	// wait when it was over.
	for _, a := range e.Along {
		over := a.At.Add(time.Duration(a.WaitedMs) * time.Millisecond)
		switch a.Kind {
		case activity.PlayJumped:
			add(a.At, slog.LevelInfo, AreaSeek, fmt.Sprintf("jumped from %s to %s", position(a.PositionMs), position(*a.ToMs)), "")
			continue
		case activity.PlaySwitched:
			line := "the viewer changed the stream at " + position(a.PositionMs)
			if a.WaitedMs > 0 {
				line += fmt.Sprintf(", which took %s", seconds(a.WaitedMs))
			}
			add(over, slog.LevelInfo, AreaPlay, line, "")
			continue
		}
		line := fmt.Sprintf("waited %s at %s", seconds(a.WaitedMs), position(a.PositionMs))
		if a.AfterJumpMs != nil {
			line += ", after a jump to " + position(*a.AfterJumpMs)
		}
		data, _ := json.Marshal(wait{PositionMs: a.PositionMs, WaitedMs: a.WaitedMs, AfterSeekMs: a.AfterJumpMs})
		add(over, slog.LevelWarn, AreaPlay, line, string(data))
	}
	if ev.Type == "activity.stopped" {
		line := "play stopped at " + position(e.PositionMs)
		if e.Reason != "" {
			line += ": " + e.Reason
		}
		if e.Message != "" {
			line += " (" + cleanText(e.Message) + ")"
		}
		add(k.o.Now(), slog.LevelInfo, AreaPlay, line, "")
	}
}

// wait is a line's data when the player waited for the server.
type wait struct {
	PositionMs  int64  `json:"positionMs"`
	WaitedMs    int64  `json:"waitedMs"`
	AfterSeekMs *int64 `json:"afterSeekMs,omitempty"`
}

// position is a place in a title, "1:02:03" or "2:03".
func position(ms int64) string {
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func seconds(ms int64) string {
	return fmt.Sprintf("%.1f s", float64(ms)/1000)
}

// areaOf says what wrote a line, from its message.
func areaOf(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "seek"):
		return AreaSeek
	case strings.Contains(m, "ladder"), strings.Contains(m, "quality"), strings.Contains(m, "rung"):
		return AreaQuality
	case strings.Contains(m, "segment"), strings.Contains(m, "playlist"), strings.Contains(m, "stalled"), strings.Contains(m, "connection"):
		return AreaServe
	case strings.Contains(m, "session started"), strings.Contains(m, "decision"), strings.Contains(m, "playback start"):
		return AreaDecide
	case strings.Contains(m, "run"), strings.Contains(m, "ffmpeg"), strings.Contains(m, "transcod"), strings.Contains(m, "encoder"), strings.Contains(m, "init"):
		return AreaConvert
	}
	return AreaPlay
}
