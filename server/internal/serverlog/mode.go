package serverlog

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/settings"
)

// Detailed logging is on for an hour from when it is turned on or an hour
// is added, to a day ahead at most, so nobody leaves it on.
const (
	onFor     = time.Hour
	longestOn = 24 * time.Hour
)

// UsualParts are the parts detailed logging covers when none are chosen:
// what somebody watching sees go wrong.
var UsualParts = []logline.Part{logline.Playback, logline.LiveTV}

// Mode is detailed logging while it is on. It is kept in the settings with
// its end, so a server that restarts inside the hour carries on.
type Mode struct {
	// Run numbers the times it was turned on.
	Run   int64          `json:"run"`
	Parts []logline.Part `json:"parts"`
	Since time.Time      `json:"since"`
	Until time.Time      `json:"until"`
	// After is the newest line before it was turned on.
	After int64 `json:"after"`
}

// Ends is when it turns itself off, by which the settings keep it.
func (m Mode) Ends() time.Time { return m.Until }

func (m *Mode) covers(p logline.Part) bool {
	return slices.Contains(m.Parts, logline.Everything) || slices.Contains(m.Parts, p)
}

// Mode is detailed logging now; ok is false while it is off.
func (l *Log) Mode() (m Mode, ok bool) {
	on := l.mode.Load()
	if on == nil || !on.Until.After(l.Now()) {
		return Mode{}, false
	}
	return *on, true
}

// Now is the time by the log's clock.
func (l *Log) Now() time.Time {
	if l.o.Now == nil {
		return time.Now()
	}
	return l.o.Now()
}

// TurnOn turns detailed logging on for an hour, for parts or, with none,
// UsualParts. Turned on while it is on, it covers parts from now on and
// lasts an hour at least; what it found so far stays.
func (l *Log) TurnOn(ctx context.Context, parts []logline.Part, by int64) (Mode, error) {
	if len(parts) == 0 {
		parts = UsualParts
	}
	covered := []logline.Part{logline.Everything}
	if !slices.Contains(parts, logline.Everything) {
		covered = slices.DeleteFunc(slices.Clone(logline.Parts), func(p logline.Part) bool { return !slices.Contains(parts, p) })
	}
	var on Mode
	err := l.run(ctx, func() error {
		now := l.o.Now().UTC()
		text, _ := json.Marshal(covered)
		if m := l.mode.Load(); m != nil {
			return l.set(&on, func(ctx context.Context, q *db.Queries) error {
				on = *m
				on.Parts, on.Until = covered, latest(on.Until, now.Add(onFor))
				return q.SetLogRunParts(ctx, db.SetLogRunPartsParams{Parts: string(text), ID: on.Run})
			})
		}
		if l.over != nil {
			return errors.New("the end of the last time detailed logging was on can't be saved")
		}
		if err := l.set(&on, func(ctx context.Context, q *db.Queries) error {
			run, err := q.StartLogRun(ctx, db.StartLogRunParams{Parts: string(text), StartedAt: db.FormatTime(now), StartedBy: &by, AfterLine: l.newest.Load(), Salt: rand.Text()})
			on = Mode{Run: run.ID, Parts: covered, Since: now, Until: now.Add(onFor), After: run.AfterLine}
			return err
		}); err != nil {
			return err
		}
		l.finder = newFinder()
		return nil
	})
	return on, err
}

// During runs fn with detailed logging on, which can't end before fn does,
// or returns ErrOff. What must not outlive it is made here.
func (l *Log) During(ctx context.Context, fn func(Mode) error) error {
	return l.run(ctx, func() error {
		m, on := l.Mode()
		if !on {
			return ErrOff
		}
		return fn(m)
	})
}

// AddHour moves detailed logging's end an hour on, to a day ahead at most.
func (l *Log) AddHour(ctx context.Context) (Mode, error) {
	var on Mode
	err := l.run(ctx, func() error {
		m := l.mode.Load()
		if m == nil {
			return ErrOff
		}
		on = *m
		on.Until = latest(on.Until, earliest(on.Until.Add(onFor), l.o.Now().UTC().Add(longestOn)))
		return l.set(&on, nil)
	})
	return on, err
}

// TurnOff ends detailed logging now, and the log's key with it. It reports
// whether it was on.
func (l *Log) TurnOff(ctx context.Context) (was bool, err error) {
	err = l.run(ctx, func() error {
		if was = l.mode.Load() != nil; was {
			l.end(l.o.Now())
		}
		return nil
	})
	return was, err
}

// set keeps m in the settings, in one transaction with what first writes of
// its run, and starts going by it.
func (l *Log) set(m *Mode, first func(context.Context, *db.Queries) error) error {
	ctx := context.Background()
	if err := l.o.Queries.Transaction(ctx, func(q *db.Queries) error {
		if first != nil {
			if err := first(ctx, q); err != nil {
				return err
			}
		}
		return settings.SetLasting(ctx, settings.New(q), settings.KeyDetailedLog, l.o.Now(), []Mode{*m})
	}); err != nil {
		return err
	}
	l.mode.Store(m)
	l.ends.Reset(max(m.Until.Sub(l.o.Now()), 0))
	l.changed()
	return nil
}

// over is a run that has ended, and when.
type over struct {
	run   int64
	at    time.Time
	tried bool
}

// end turns detailed logging off, as of at: the lines so far are kept with
// what was found in them, the key goes, and the readers that came with it
// are told.
func (l *Log) end(at time.Time) {
	m := l.mode.Swap(nil)
	if m == nil {
		return
	}
	l.finder = nil
	l.ends.Stop()
	l.over = &over{run: m.Run, at: at}
	l.finish()
	l.tell()
	l.changed()
}

// finish saves the end of a run that is over: its time, the setting that
// would have it go on after a restart, and the key made for it, all or none
// of them. It is tried again each time the writer looks at the clock until
// it works. Until then the key is refused all the same, by the mode, which
// is off (Mode).
func (l *Log) finish() {
	if l.over == nil {
		return
	}
	ctx := context.Background()
	if err := db.RetryBusy(ctx, time.Minute, func() error {
		return l.o.Queries.Transaction(ctx, func(q *db.Queries) error { return closeRuns(ctx, q, l.over.at, l.over.run, 0) })
	}); err != nil {
		if !l.over.tried {
			l.over.tried = true
			l.o.Log.Error("the end of detailed logging could not be saved; it is off, and saving it is tried again each minute", "err", err)
		}
		return
	}
	l.over = nil
}

// closeRuns ends run as of at, and whatever is there of any run but on: the
// key, and with none on, the setting.
func closeRuns(ctx context.Context, q *db.Queries, at time.Time, run, on int64) error {
	if run != 0 {
		text := db.FormatTime(at)
		if err := q.EndLogRun(ctx, db.EndLogRunParams{EndedAt: &text, ID: run}); err != nil {
			return err
		}
	}
	if on == 0 {
		if err := settings.New(q).Set(ctx, settings.KeyDetailedLog, ""); err != nil {
			return err
		}
	}
	return q.DeleteLogKeyOfOtherRuns(ctx, on)
}

// resume takes detailed logging up again after a restart inside its hour,
// and closes what ended while the server was off. A run is taken up only
// while the database has it open: one that ended stays so, whatever else is
// left of it.
func (l *Log) resume(ctx context.Context) error {
	now := l.o.Now()
	standing, ended, err := settings.GetLasting[Mode](ctx, l.o.Settings, settings.KeyDetailedLog, now)
	if err != nil && !errors.Is(err, settings.ErrUnreadable) {
		return err
	}
	open, err := l.o.Queries.ListOpenLogRuns(ctx)
	if err != nil {
		return err
	}
	var on *Mode
	if len(standing) > 0 && slices.ContainsFunc(open, func(r db.LogRun) bool { return r.ID == standing[0].Run }) {
		on = &standing[0]
	}
	if err := l.o.Queries.Transaction(ctx, func(q *db.Queries) error {
		goes := int64(0)
		if on != nil {
			goes = on.Run
		}
		for _, r := range open {
			if r.ID == goes {
				continue
			}
			at := now
			if len(ended) > 0 && ended[0].Run == r.ID {
				at = ended[0].Until
			}
			if err := closeRuns(ctx, q, at, r.ID, goes); err != nil {
				return err
			}
		}
		return closeRuns(ctx, q, now, 0, goes)
	}); err != nil {
		return err
	}
	if on == nil {
		return nil
	}
	if l.finder, err = l.found(ctx, on.Run); err != nil {
		return err
	}
	// A moment marked just before the restart still keeps the lines after
	// it.
	last, err := l.o.Queries.LastLogMark(ctx)
	if err != nil {
		return err
	}
	l.markedAt = db.ParseTime(last)
	l.mode.Store(on)
	l.ends.Reset(on.Until.Sub(now))
	return nil
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
