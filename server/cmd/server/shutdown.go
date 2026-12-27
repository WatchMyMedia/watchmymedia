package main

import (
	"context"
	"io"
	"log/slog"
	"time"

	"watchmymedia/server/internal/activity"
)

// lastWithin is how long serve gives what it closes last, all of it
// together: more than what Activity gives its own last writes (ten seconds
// for the plays, then two for what was watched live). A write that is
// stuck, on a disk that has gone, doesn't hold the server for longer.
const lastWithin = 14 * time.Second

// lastToClose is what serve closes after everything else, in this order:
// the workers server, once there is one, which returns only when what it
// still writes (each worker's record saying when it left) is written,
// Activity, once it has written what its plays have done since their last
// write, the kept log, so it has the lines of all that stopping, and then
// the database, which would refuse any of those writes.
type lastToClose struct {
	workers  interface{ Close() }
	plays    func() // stops it and waits, as log does; nil before it starts
	log      func()
	database io.Closer
	within   time.Duration // lastWithin when 0
	told     *slog.Logger
}

// running runs something in the background until ctx ends or stop is
// called, which returns once it has.
func running(ctx context.Context, run func(context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	return func() { cancel(); <-done }
}

// runTracker runs Activity until stop is called, which returns once it has
// written what its plays have done and what was watched live. Live TV must
// have ended its sessions by then.
func runTracker(ctx context.Context, t *activity.Tracker) (stop func()) {
	stopped := running(ctx, t.Run)
	return func() { stopped(); t.Close() }
}

// close closes them in that order, each when the one before it has closed
// or the time is up, which leaves the rest a second each.
func (l *lastToClose) close() {
	within := l.within
	if within == 0 {
		within = lastWithin
	}
	until := time.Now().Add(within)
	wait := func(what string, stop func()) {
		done := make(chan struct{})
		go func() { defer close(done); stop() }()
		select {
		case <-done:
		case <-time.After(max(time.Until(until), time.Second)):
			l.told.Warn(what + " did not stop in time")
		}
	}
	if l.workers != nil {
		wait("the workers", l.workers.Close)
	}
	if l.plays != nil {
		wait("Activity", l.plays)
	}
	if l.log != nil {
		wait("the server's log", l.log)
	}
	_ = l.database.Close()
}
