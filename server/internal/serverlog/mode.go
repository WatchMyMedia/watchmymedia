package serverlog

import (
	"context"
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
	if on == nil || !on.Until.After(l.now()) {
		return Mode{}, false
	}
	return *on, true
}

func (l *Log) now() time.Time {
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
			on = *m
			on.Parts, on.Until = covered, latest(on.Until, now.Add(onFor))
			if err := l.o.Queries.SetLogRunParts(context.Background(), db.SetLogRunPartsParams{Parts: string(text), ID: on.Run}); err != nil {
				return err
			}
			return l.set(&on)
		}
		run, err := l.o.Queries.StartLogRun(context.Background(), db.StartLogRunParams{Parts: string(text), StartedAt: db.FormatTime(now), StartedBy: &by, AfterLine: l.newest.Load()})
		if err != nil {
			return err
		}
		on = Mode{Run: run.ID, Parts: covered, Since: now, Until: now.Add(onFor), After: run.AfterLine}
		if err := l.set(&on); err != nil {
			l.closeRun(run.ID, now)
			return err
		}
		l.finder = newFinder()
		return nil
	})
	return on, err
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
		return l.set(&on)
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

// set keeps m in the settings and starts going by it.
func (l *Log) set(m *Mode) error {
	if err := settings.SetLasting(context.Background(), l.o.Settings, settings.KeyDetailedLog, l.o.Now(), []Mode{*m}); err != nil {
		return err
	}
	l.mode.Store(m)
	l.ends.Reset(max(m.Until.Sub(l.o.Now()), 0))
	l.changed()
	return nil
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
	l.closeRun(m.Run, at)
	if err := l.o.Settings.Set(context.Background(), settings.KeyDetailedLog, ""); err != nil {
		l.o.Log.Error("detailed logging's end could not be saved; it is off", "err", err)
	}
	l.tell()
	l.changed()
}

// closeRun ends run as of at, and the key that was made for it.
func (l *Log) closeRun(run int64, at time.Time) {
	ctx := context.Background()
	text := db.FormatTime(at)
	if err := db.RetryBusy(ctx, time.Minute, func() error {
		return l.o.Queries.EndLogRun(ctx, db.EndLogRunParams{EndedAt: &text, ID: run})
	}); err != nil {
		l.o.Log.Error("the end of detailed logging could not be saved", "err", err)
	}
	if _, err := l.o.Queries.DeleteLogKey(ctx); err != nil {
		// It is refused all the same: it reads only during its own run.
		l.o.Log.Error("the log's key could not be deleted; it no longer works", "err", err)
	}
}

// resume takes detailed logging up again after a restart inside its hour,
// and closes what ended while the server was off.
func (l *Log) resume(ctx context.Context) error {
	now := l.o.Now()
	standing, ended, err := settings.GetLasting[Mode](ctx, l.o.Settings, settings.KeyDetailedLog, now)
	if err != nil && !errors.Is(err, settings.ErrUnreadable) {
		return err
	}
	var on *Mode
	if len(standing) > 0 {
		on = &standing[0]
	}
	open, err := l.o.Queries.ListOpenLogRuns(ctx)
	if err != nil {
		return err
	}
	for _, r := range open {
		if on != nil && r.ID == on.Run {
			continue
		}
		at := now
		if len(ended) > 0 && ended[0].Run == r.ID {
			at = ended[0].Until
		}
		l.closeRun(r.ID, at)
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
