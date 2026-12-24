package serverlog

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"

	"watchmymedia/server/internal/logline"
)

const (
	// appQuiet is how long after its last report an app still counts as
	// sending: three of a paused player's, which come every 30 seconds.
	appQuiet = 90 * time.Second
	// appLines is how many events of one person's apps are kept in a minute,
	// however many times they are signed in: each report full of them, at the
	// quickest an ordinary player reports. All apps' lines together have a
	// limit of their own among the kept ones (AppsLines).
	appLines = 240
	// appsKept bounds the apps told apart.
	appsKept = 500
)

// AppsFull is the line in place of what is left out of a person's.
const AppsFull = "somebody's apps sent more events than are kept in a minute: the others are left out"

// apps are those sending their players' events.
type apps struct {
	mu sync.Mutex
	// last is when each last sent, by its sign-in.
	last map[string]time.Time
	told int // how many pages were last told of
	// taken is how many events came of each person's apps in the minute that
	// began at from.
	from  time.Time
	taken map[int64]int
}

// FromApp keeps what the player of a person's app told of a play in a part
// that detailed logging covers: what each of its events is about, and the
// events, each a record in the server's words that says when it was. app is
// the app's sign-in. One that has nothing to tell counts as sending all the
// same.
func (l *Log) FromApp(ctx context.Context, app string, person int64, p logline.Part, about []slog.Attr, events []slog.Record) {
	room := l.sent(app, person, len(events))
	if len(events) > 0 && room >= 0 {
		lines := logline.In(slog.New(logline.Wrap(slog.DiscardHandler, l)), logline.Scope{Part: p, App: true, Detailed: true}).Handler().
			WithAttrs(append(about, slog.Int64("user_id", person)))
		for _, r := range events[:min(len(events), room)] {
			_ = lines.Handle(ctx, r) // which only passes it on
		}
		if len(events) > room {
			_ = lines.Handle(ctx, slog.NewRecord(events[room].Time, slog.LevelWarn, AppsFull, 0))
		}
	}
	l.tellSending()
}

// sent notes that a person's app sent n events, and returns how many of them
// there is room for; -1 when an earlier report had more than there was
// already.
func (l *Log) sent(app string, person int64, n int) (room int) {
	now := l.Now()
	a := &l.apps
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, known := a.last[app]; !known && len(a.last) >= appsKept {
		maps.DeleteFunc(a.last, func(_ string, last time.Time) bool { return now.Sub(last) > appQuiet })
	}
	if a.last == nil {
		a.last = map[string]time.Time{}
	}
	if _, known := a.last[app]; known || len(a.last) < appsKept {
		a.last[app] = now
	}
	if a.taken == nil || since(now, a.from) >= time.Minute {
		a.from, a.taken = now, map[int64]int{}
	}
	room = appLines - a.taken[person]
	a.taken[person] = min(a.taken[person]+n, appLines+1)
	return room
}

// sending is how many apps send their players' events now.
func (l *Log) sending() int {
	m, on := l.Mode()
	if !on {
		return 0
	}
	now := l.Now()
	l.apps.mu.Lock()
	defer l.apps.mu.Unlock()
	n := 0
	for _, last := range l.apps.last {
		if !last.Before(m.Since) && now.Sub(last) <= appQuiet {
			n++
		}
	}
	return n
}

// tellSending tells of a change when another number of apps send than was
// last told.
func (l *Log) tellSending() {
	n := l.sending()
	l.apps.mu.Lock()
	changed := n != l.apps.told
	l.apps.told = n
	l.apps.mu.Unlock()
	if changed {
		l.changed()
	}
}
