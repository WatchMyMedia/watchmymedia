package serverlog

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"watchmymedia/server/internal/logline"
)

const (
	// appQuiet is how long after its last report an app still counts as
	// sending: three of a paused player's, which come every 30 seconds.
	appQuiet = 90 * time.Second
	// appLines is how many of one app's events are kept in a minute: each
	// report full of them, at the quickest an ordinary player reports.
	appLines = 240
	// appsKept bounds the apps told apart.
	appsKept = 500
)

// AppsFull is the line in place of what is left out of an app's events.
const AppsFull = "an app sent more events than are kept in a minute: the others are left out"

// apps are those sending their players' events, by their sign-ins.
type apps struct {
	mu   sync.Mutex
	by   map[string]*app
	told int // how many pages were last told of
}

type app struct {
	last time.Time
	// Of the minute that began at from, how many of its events were taken.
	from  time.Time
	taken int
}

// FromApp keeps what an app's player told of a play in a part: what each of
// its events is about, and the events, each a record in the server's words
// that says when it was. An app that has nothing to tell counts as sending all
// the same. It does nothing while detailed logging doesn't cover the part.
func (l *Log) FromApp(ctx context.Context, app string, p logline.Part, about []slog.Attr, events []slog.Record) {
	if !l.Covers(p) {
		return
	}
	room := l.sent(app, len(events))
	if len(events) > 0 && room >= 0 {
		lines := logline.In(slog.New(logline.Wrap(slog.DiscardHandler, l)), logline.Scope{Part: p, App: true, Detailed: true}).Handler().WithAttrs(about)
		for _, r := range events[:min(len(events), room)] {
			_ = lines.Handle(ctx, r) // which only passes it on
		}
		if len(events) > room {
			_ = lines.Handle(ctx, slog.NewRecord(events[room].Time, slog.LevelWarn, AppsFull, 0))
		}
	}
	l.tellSending()
}

// sent notes that an app sent n events, and returns how many of them there
// is room for; -1 when an earlier report had more than there was already.
func (l *Log) sent(name string, n int) (room int) {
	now := l.Now()
	l.apps.mu.Lock()
	defer l.apps.mu.Unlock()
	a := l.apps.by[name]
	if a == nil {
		if len(l.apps.by) >= appsKept {
			for other, was := range l.apps.by {
				if now.Sub(was.last) > appQuiet {
					delete(l.apps.by, other)
				}
			}
			if len(l.apps.by) >= appsKept {
				return -1
			}
		}
		if l.apps.by == nil {
			l.apps.by = map[string]*app{}
		}
		a = &app{}
		l.apps.by[name] = a
	}
	a.last = now
	if since(now, a.from) >= time.Minute {
		a.from, a.taken = now, 0
	}
	room = appLines - a.taken
	a.taken = min(a.taken+n, appLines+1)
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
	for _, a := range l.apps.by {
		if !a.last.Before(m.Since) && now.Sub(a.last) <= appQuiet {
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
