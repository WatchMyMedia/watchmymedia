package playback

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"watchmymedia/server/internal/logline"
)

// SlowStart is how long a file play may take to start before the log says
// which steps took the time. Starts of 25–45 s were seen with every slot free
// and nothing in the log to say why. A Live TV tune waits for some seconds
// of media first, so it allows that much more.
const SlowStart = 3 * time.Second

// recentStarts is how many finished starts the manager keeps for the
// streaming fixture's metrics.
const recentStarts = 32

// StartTiming records how long each step of starting a play takes. Each step
// lasts from the previous mark, or the start, to its own; a step marked
// again adds to its time. It is safe for concurrent use, and a nil
// *StartTiming ignores everything, so code marks steps without checking.
type StartTiming struct {
	mu    sync.Mutex
	now   func() time.Time
	began time.Time
	last  time.Time
	steps []StartTimingStep
	done  bool
}

// StartTimingStep is one step of a start and how long it took.
type StartTimingStep struct {
	Name string `json:"name"`
	Ms   int64  `json:"ms"`
	took time.Duration
}

// StartRecord is a finished start, as the streaming fixture reports it.
type StartRecord struct {
	At      time.Time         `json:"at"`
	Kind    string            `json:"kind"`
	Mode    string            `json:"mode,omitempty"`
	TotalMs int64             `json:"totalMs"`
	Steps   []StartTimingStep `json:"steps"`
	Failed  bool              `json:"failed"`
}

// NewStartTiming starts timing now; now nil means time.Now, whose readings
// carry the monotonic clock.
func NewStartTiming(now func() time.Time) *StartTiming {
	if now == nil {
		now = time.Now
	}
	t := now()
	return &StartTiming{now: now, began: t, last: t}
}

type startTimingKey struct{}

// WithStartTiming carries t to the steps a start calls.
func WithStartTiming(ctx context.Context, t *StartTiming) context.Context {
	return context.WithValue(ctx, startTimingKey{}, t)
}

// StartTimingFrom is the timing ctx carries, or nil.
func StartTimingFrom(ctx context.Context) *StartTiming {
	t, _ := ctx.Value(startTimingKey{}).(*StartTiming)
	return t
}

// MarkStart ends the step named step of the start ctx is timing, if any.
func MarkStart(ctx context.Context, step string) { StartTimingFrom(ctx).Mark(step) }

// Mark ends the step named step at this moment.
func (t *StartTiming) Mark(step string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return
	}
	now := t.now()
	took := max(now.Sub(t.last), 0)
	t.last = now
	if i := slices.IndexFunc(t.steps, func(s StartTimingStep) bool { return s.Name == step }); i >= 0 {
		t.steps[i].took += took
		return
	}
	t.steps = append(t.steps, StartTimingStep{Name: step, took: took})
}

// Finish ends the timing, naming the time since the last mark rest when
// there is any, and returns the total and the steps. Marks after it are
// ignored; finishing again returns the same.
func (t *StartTiming) Finish() (time.Duration, []StartTimingStep) {
	if t == nil {
		return 0, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.done {
		t.done = true
		if rest := t.now().Sub(t.last); rest >= time.Millisecond {
			t.steps = append(t.steps, StartTimingStep{Name: "rest", took: rest})
		}
	}
	steps := slices.Clone(t.steps)
	for i := range steps {
		steps[i].Ms = steps[i].took.Milliseconds()
	}
	return t.total(), steps
}

func (t *StartTiming) total() time.Duration {
	var d time.Duration
	for _, s := range t.steps {
		d += s.took
	}
	return d
}

// Log finishes the timing and writes it: a warning naming every step's
// milliseconds when the start took slow or longer, otherwise a debug line.
// attrs say which start it was; failed says it ended in an error.
func (t *StartTiming) Log(log *slog.Logger, slow time.Duration, kind, mode string, failed bool, attrs ...any) StartRecord {
	total, steps := t.Finish()
	rec := StartRecord{At: time.Now(), Kind: kind, Mode: mode, TotalMs: total.Milliseconds(), Steps: steps, Failed: failed}
	if t == nil || log == nil || total < slow && !log.Enabled(context.Background(), slog.LevelDebug) {
		return rec
	}
	group := make([]any, 0, 2*len(steps))
	for _, s := range steps {
		group = append(group, s.Name, s.Ms)
	}
	attrs = append([]any{"kind", kind, "mode", mode, "failed", failed, "total_ms", rec.TotalMs}, attrs...)
	attrs = append(attrs, slog.Group("steps_ms", group...))
	if total >= slow {
		log.Warn("slow playback start", append([]any{logline.CodeKey, logline.CodeSlowStart}, attrs...)...)
	} else {
		log.Debug("playback start timing", attrs...)
	}
	return rec
}

// startLog keeps the latest finished starts.
type startLog struct {
	mu   sync.Mutex
	recs []StartRecord
}

func (l *startLog) add(r StartRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.recs) == recentStarts {
		l.recs = slices.Delete(l.recs, 0, 1)
	}
	l.recs = append(l.recs, r)
}

func (l *startLog) recent() []StartRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.recs)
}

// RecordStart keeps a finished start for RecentStarts.
func (m *Manager) RecordStart(r StartRecord) { m.starts.add(r) }

// RecentStarts is the latest finished starts, oldest first: file plays and
// Live TV alike.
func (m *Manager) RecentStarts() []StartRecord { return m.starts.recent() }
