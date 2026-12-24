package serverlog

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"slices"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/logline"
)

const (
	// Readers is how many may follow the log at once.
	Readers = 2
	// newestFirst is how many lines a reader starts with, unless it says
	// which line it had last.
	newestFirst = 200
	// readSome is how many lines are read for a reader at a time.
	readSome = 500
	// tooFar is how many lines behind the newest a reader that had caught
	// up may fall before it is dropped.
	tooFar = 2000
	// BeatEvery is how often a reader is sent an empty line when nothing
	// is logged, so its connection stays up.
	BeatEvery = 15 * time.Second
	// MaxNote is the most characters a marked moment's note has.
	MaxNote = 200
)

var (
	// ErrReaders refuses one reader too many.
	ErrReaders = errors.New("two readers follow the log already")
	// ErrNotRead is what a reader's Send returns when the lines are to
	// blame and not the connection.
	ErrNotRead = errors.New("the log could not be read")
)

// Line is a line as it is kept.
type Line struct {
	ID int64
	logline.Line
	// NearMark is set within MarkAround of a marked moment.
	NearMark bool
	// around is a mark's first line: the first of the time before it.
	around int64
}

func (l *Line) row() db.AddLogLineParams {
	r := db.AddLogLineParams{At: db.FormatTime(l.At), Level: int64(l.Level), Part: string(l.Part), Area: l.Area, Source: l.Source,
		Depth: l.under().depth, NearMark: db.BoolInt(l.NearMark), Play: l.Play, Session: l.Session, Channel: l.Channel,
		Recording: l.Recording, Machine: l.Machine, Text: l.Text}
	if l.User != 0 {
		r.UserID = &l.User
	}
	if l.Data != "" {
		r.Data = &l.Data
	}
	return r
}

// plain has no machine's name marked in the line, for whoever may know them.
func (l *Line) plain() {
	l.Text, l.Channel, l.Recording, l.Data = logline.Marked(l.Text, nil), logline.Marked(l.Channel, nil), logline.Marked(l.Recording, nil), logline.MarkedData(l.Data, nil)
}

func lineFromRow(r db.LogLine) Line {
	l := Line{ID: r.ID, NearMark: r.NearMark != 0, At: db.ParseTime(r.At), Level: slog.Level(r.Level), Part: logline.Part(r.Part),
		Area: r.Area, Source: r.Source, Detailed: r.Depth&detailed != 0, Outside: r.Depth&outside != 0, Play: r.Play, Session: r.Session, Channel: r.Channel,
		Recording: r.Recording, Machine: r.Machine, Text: r.Text}
	if r.UserID != nil {
		l.User = *r.UserID
	}
	if r.Data != nil {
		l.Data = *r.Data
	}
	return l
}

func linesFromRows(rows []db.LogLine) []Line {
	lines := make([]Line, len(rows))
	for i, r := range rows {
		lines[i] = lineFromRow(r)
	}
	return lines
}

// inPart reports whether the line is one a reader of part p wants: every
// line for Everything or "", and a marked moment whatever the part.
func (l *Line) inPart(p logline.Part) bool {
	return p == "" || p == logline.Everything || l.Part == p || l.Source == logline.SourceMark
}

// Filter chooses lines for a page of them.
type Filter struct {
	// After and Before are the ids to read lines between; 0 is no bound.
	After, Before int64
	// Usual leaves out what is kept only because detailed logging was on.
	Usual bool
	// Part is one part; "" or Everything is every one.
	Part logline.Part
	// Level is the least level, slog.LevelDebug for every one.
	Level slog.Level
	// Found is a found thing's id, for its lines alone; 0 is every line.
	Found int64
	Limit int
}

// has reports whether k is one of the lines f chooses, but for Found and Limit.
func (f *Filter) has(k *Line) bool {
	return k.ID > f.After && k.ID < f.Before && k.Level >= f.Level && k.inPart(f.Part) && (!f.Usual || !k.Detailed)
}

// Lines is a page of the kept lines, newest first.
func (l *Log) Lines(ctx context.Context, f Filter) ([]Line, error) {
	q, limit := l.o.Queries, int64(f.Limit)
	if f.Before <= 0 {
		f.Before = math.MaxInt64
	}
	part := f.Part
	if part == logline.Everything {
		part = ""
	}
	var rows []db.LogLine
	var err error
	switch {
	case f.Found != 0:
		return l.foundLines(ctx, f)
	case f.Level >= slog.LevelWarn:
		rows, err = q.ListLogWarningsBefore(ctx, db.ListLogWarningsBeforeParams{After: f.After, Before: f.Before, Level: int64(f.Level), Part: string(part), Usual: db.BoolInt(f.Usual), Count: limit})
	case f.Usual:
		rows, err = q.ListUsualLogLinesBefore(ctx, db.ListUsualLogLinesBeforeParams{After: f.After, Before: f.Before, Level: int64(f.Level), Part: string(part), Count: limit})
	case part != "":
		rows, err = q.ListLogLinesOfPartBefore(ctx, db.ListLogLinesOfPartBeforeParams{Part: string(part), After: f.After, Before: f.Before, Level: int64(f.Level), Count: limit})
		if err != nil {
			return nil, err
		}
		var marks []db.LogLine
		marks, err = q.ListLogMarksBefore(ctx, db.ListLogMarksBeforeParams{After: f.After, Before: f.Before, Count: limit})
		rows = append(rows, marks...)
		slices.SortFunc(rows, func(a, b db.LogLine) int { return cmp.Compare(b.ID, a.ID) })
		rows = rows[:min(len(rows), f.Limit)]
	default:
		rows, err = q.ListLogLinesBefore(ctx, db.ListLogLinesBeforeParams{After: f.After, Before: f.Before, Level: int64(f.Level), Count: limit})
	}
	return linesFromRows(rows), err
}

// foundLines is a page of a found thing's lines: the ones it names, or for
// a marked moment every line around it.
func (l *Log) foundLines(ctx context.Context, f Filter) ([]Line, error) {
	row, err := l.o.Queries.GetLogFound(ctx, f.Found)
	if err != nil {
		return nil, err
	}
	return l.linesOf(ctx, foundFromRow(row), f)
}

// LinesOf is the newest lines of a found thing, limit of them at most.
func (l *Log) LinesOf(ctx context.Context, t Found, limit int) ([]Line, error) {
	return l.linesOf(ctx, t, Filter{Before: math.MaxInt64, Level: slog.LevelDebug, Limit: limit})
}

func (l *Log) linesOf(ctx context.Context, t Found, f Filter) ([]Line, error) {
	if t.Kind != Marked {
		rows, err := l.o.Queries.ListLogLinesByID(ctx, t.Lines)
		lines := slices.DeleteFunc(linesFromRows(rows), func(k Line) bool { return !f.has(&k) })
		return lines[:min(len(lines), f.Limit)], err
	}
	if len(t.Lines) != 2 {
		return nil, nil
	}
	f.Found, f.After, f.Before = 0, max(f.After, t.Lines[0]-1), min(f.Before, t.Lines[1]+1)
	return l.Lines(ctx, f)
}

// Mark adds a line that marks this moment, with a note of MaxNote
// characters at most, and keeps the lines around it beside the others.
func (l *Log) Mark(ctx context.Context, note string, by int64) (Line, error) {
	var marked Line
	err := l.run(ctx, func() error {
		if l.mode.Load() == nil {
			return ErrOff
		}
		now := l.o.Now()
		bg := context.Background()
		from, err := l.o.Queries.FirstLogLineSince(bg, db.FormatTime(now.Add(-MarkAround)))
		if err != nil {
			return err
		}
		l.markedAt, l.markFrom = now, from
		l.counts = nil // lines go from under one limit to another
		kept := l.keep([]*logline.Line{{At: now, Level: slog.LevelInfo, Part: logline.Everything, Area: logline.AreaMarked,
			Source: logline.SourceMark, User: by, Text: logline.Clean(note)}})
		if len(kept) == 0 {
			return errors.New("the mark could not be kept")
		}
		marked = kept[0]
		return l.o.Queries.KeepLogLinesNearMark(bg, from)
	})
	return marked, err
}

// Run is a time detailed logging was on, and how much it found.
type Run struct {
	Parts          []logline.Part
	Started, Ended time.Time
	Found          int
}

// State is detailed logging as a page about it shows it.
type State struct {
	// Mode is nil while it is off.
	Mode *Mode
	// Lines are kept since it was turned on.
	Lines int64
	Found int
	// Apps are how many send their players' events now.
	Apps int
	// Last is the newest run that has ended, nil when there is none.
	Last *Run
	// Newest is the newest line's id.
	Newest int64
}

func partsFrom(text string) []logline.Part {
	var parts []logline.Part
	_ = json.Unmarshal([]byte(text), &parts)
	return parts
}

// State reads what the log is doing now.
func (l *Log) State(ctx context.Context) (State, error) {
	s := State{Newest: l.newest.Load()}
	q := l.o.Queries
	if m, ok := l.Mode(); ok {
		s.Mode, s.Lines, s.Apps = &m, s.Newest-m.After, l.sending()
		n, err := q.CountLogFound(ctx, m.Run)
		if err != nil {
			return s, err
		}
		s.Found = int(n)
	}
	last, err := q.LastEndedLogRun(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	n, err := q.CountLogFound(ctx, last.ID)
	if err != nil {
		return s, err
	}
	s.Last = &Run{Parts: partsFrom(last.Parts), Started: db.ParseTime(last.StartedAt), Found: int(n)}
	if last.EndedAt != nil {
		s.Last.Ended = db.ParseTime(*last.EndedAt)
	}
	return s, nil
}

// Found is what the rules found while detailed logging is on, or the last
// time it was: errors first, then warnings, then marks, and the newest
// first within each. on is false for what an ended run found.
func (l *Log) Found(ctx context.Context) (things []Found, on bool, err error) {
	run, err := l.o.Queries.LastLogRun(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rows, err := l.o.Queries.ListLogFound(ctx, run.ID)
	if err != nil {
		return nil, false, err
	}
	for _, r := range rows {
		things = append(things, foundFromRow(r))
	}
	slices.SortFunc(things, worst)
	return things, run.EndedAt == nil, nil
}

// Since gives fn the lines kept since at, oldest first, some at a time.
func (l *Log) Since(ctx context.Context, at time.Time, fn func([]Line) error) error {
	from, err := l.o.Queries.FirstLogLineSince(ctx, db.FormatTime(at))
	if err != nil {
		return err
	}
	for after := from - 1; ; {
		lines, err := l.after(ctx, after)
		if err != nil || len(lines) == 0 {
			return err
		}
		if err := fn(lines); err != nil {
			return err
		}
		after = lines[len(lines)-1].ID
	}
}

func (l *Log) after(ctx context.Context, id int64) ([]Line, error) {
	rows, err := l.o.Queries.ListLogLinesAfter(ctx, db.ListLogLinesAfterParams{ID: id, Limit: readSome})
	return linesFromRows(rows), err
}

// Ending is why a reader's reply ended.
type Ending string

const (
	// ModeEnded: detailed logging ended, and the reader's key with it.
	ModeEnded Ending = "detailed-logging-ended"
	// KeyEnded: the key was ended, or its maker is no longer an admin.
	KeyEnded Ending = "key-ended"
	// SignedOut: the reader's own sign-in ended, or may no longer read.
	SignedOut Ending = "signed-out"
	// Replaced: another reader with the same key took this one's place.
	Replaced Ending = "replaced"
	// TooSlow: the reader fell too far behind.
	TooSlow Ending = "too-slow"
	// Stopping: the server is stopping.
	Stopping Ending = "server-stopping"
	// Failed: the log couldn't be read.
	Failed Ending = "failed"
)

// Endings is every reason.
var Endings = []Ending{ModeEnded, KeyEnded, SignedOut, Replaced, TooSlow, Stopping, Failed}

// Reader is a place among Readers. Leave gives it back.
type Reader struct {
	l     *Log
	byKey bool
	// replaced closes when another takes the place.
	replaced chan struct{}
}

// Join takes a place to follow the log, or returns ErrReaders. When none is
// free, a reader with the log's key, of which there is one, takes the oldest
// place that a reader with it holds: one whose connection died, as when a
// laptop is closed, would hold it until the network says so.
func (l *Log) Join(byKey bool) (*Reader, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.running {
		return nil, ErrStopped
	}
	if len(l.readers) >= Readers {
		i := slices.IndexFunc(l.readers, func(r *Reader) bool { return byKey && r.byKey })
		if i < 0 {
			return nil, ErrReaders
		}
		close(l.readers[i].replaced)
		l.readers = slices.Delete(l.readers, i, i+1)
	}
	r := &Reader{l: l, byKey: byKey, replaced: make(chan struct{})}
	l.readers = append(l.readers, r)
	return r, nil
}

// Leave gives the reader's place back, unless another has it.
func (r *Reader) Leave() {
	r.l.mu.Lock()
	defer r.l.mu.Unlock()
	r.l.readers = slices.DeleteFunc(r.l.readers, func(o *Reader) bool { return o == r })
}

// Follow is how a reader follows the log.
type Follow struct {
	// After is the line the reader had last, 0 to start with the newest.
	After int64
	Part  logline.Part
	// Send gives the reader lines, or none to show that the connection is
	// up. An error ends the following: nobody is there, or with ErrNotRead
	// there was nothing to give.
	Send func([]Line) error
	// Allowed says why the reader may not read on, "" while it may.
	Allowed func(context.Context) Ending
	// Beat stands in for BeatEvery in tests.
	Beat time.Duration
}

// Follow sends the reader each line as it is kept until something ends it,
// and returns why and the last line it came to, to carry on after.
//
// Lines are read from the database each time some were written, by id, so
// none is missed or sent twice and nothing is held for a slow reader: the
// log goes on without it, and once it is tooFar behind it is dropped.
func (r *Reader) Follow(ctx context.Context, f Follow) (why Ending, last int64) {
	l := r.l
	if f.Beat == 0 {
		f.Beat = BeatEvery
	}
	send := func(lines []Line) error {
		lines = slices.DeleteFunc(lines, func(k Line) bool { return !k.inPart(f.Part) })
		if len(lines) == 0 {
			return nil
		}
		return f.Send(lines)
	}
	if why := f.Allowed(ctx); why != "" {
		return ended(ctx, why), f.After
	}
	// A line past the newest is from before a restored database.
	last = l.newest.Load()
	if f.After > 0 {
		last = min(last, f.After)
	} else {
		newest, err := l.Lines(ctx, Filter{Part: f.Part, Level: slog.LevelDebug, Limit: newestFirst})
		if err != nil {
			return ended(ctx, Failed), 0
		}
		if len(newest) > 0 {
			last = max(last, newest[0].ID)
		}
		slices.Reverse(newest)
		if err := send(newest); err != nil {
			return unsent(ctx, err), 0
		}
	}
	beat := time.NewTicker(f.Beat)
	defer beat.Stop()
	caughtUp := false
	for {
		select {
		case <-r.replaced:
			return ended(ctx, Replaced), last
		default:
		}
		l.mu.Lock()
		wake := l.wake
		l.mu.Unlock()
		if why := f.Allowed(ctx); why != "" {
			return ended(ctx, why), last
		}
		lines, err := l.after(ctx, last)
		if err != nil {
			return ended(ctx, Failed), last
		}
		n := len(lines)
		// It has caught up once there is no more to read, whatever comes
		// while this much is sent.
		caughtUp = caughtUp || n < readSome
		if n > 0 {
			was := last
			last = lines[n-1].ID
			if err := send(lines); err != nil {
				return unsent(ctx, err), was
			}
			if caughtUp && l.newest.Load()-last > tooFar {
				return TooSlow, last
			}
			if n == readSome {
				continue
			}
		}
		select {
		case <-ctx.Done():
			return Stopping, last
		case <-r.replaced: // said at the top
		case <-wake:
		case <-beat.C:
			if err := f.Send(nil); err != nil {
				return Stopping, last
			}
		}
	}
}

// unsent is why a reader ends whose Send returned err.
func unsent(ctx context.Context, err error) Ending {
	if errors.Is(err, ErrNotRead) {
		return ended(ctx, Failed)
	}
	return Stopping
}

// ended is why, unless the request itself was ended under it.
func ended(ctx context.Context, why Ending) Ending {
	if ctx.Err() != nil {
		return Stopping
	}
	return why
}
