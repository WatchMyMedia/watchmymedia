//go:build unix

package macupdate

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

// recheck is the longest the daemon waits on a timer before it reads the
// clock again: timers stop while the Mac sleeps.
const recheck = 10 * time.Minute

// Root installs for the launch daemon, as root, the version the worker it
// started needs: claim.Service hands it each version with Want, tells the
// worker how it goes with Tell, and drains the worker with Quiesce.
type Root struct {
	In  *Installer
	Log *slog.Logger
	// Tell tells the worker where installing version is: a state and, with
	// failed, a code, a detail that says more of it and when it tries
	// again; "" for none.
	Tell    func(version, state, code, detail string, retryAt time.Time) error
	Quiesce Quiesce

	wants  chan string
	mu     sync.Mutex
	latest string
}

// NewRoot is the daemon's installer.
func NewRoot(in *Installer, log *slog.Logger, tell func(version, state, code, detail string, retryAt time.Time) error, quiesce Quiesce) *Root {
	return &Root{In: in, Log: log, Tell: tell, Quiesce: quiesce, wants: make(chan string, 1)}
}

// Want hands on the version the worker needs, "" for none. It never waits:
// a version Run hasn't taken yet is replaced by the next. Only Want puts a
// version in, one at a time under r.mu, so once the one there is taken
// out the room it leaves is this one's.
func (r *Root) Want(version string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.latest = version
	select {
	case <-r.wants:
	default:
	}
	r.wants <- version
}

// wanted reports whether the worker's latest want is version: one it
// stopped asking for while its plays were waited for isn't swapped in.
func (r *Root) wanted(version string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.latest != "" && floor.Same(r.latest, version)
}

// Run installs each version wanted until ctx ends, and returns nil once one
// is in place, or ErrUnconfirmed once the last install's app failed its
// check and the old one is back: either way the daemon then stops, for
// launchd to start the program now in place. A failure is tried again only
// when the record lets it (Record.NextTry), a put back that failed at its
// RetryAt (HeldError), and a refusal that isn't recorded waits an hour, so
// nothing is tried again in a tight loop. A version the worker stops
// asking for is never swapped in.
func (r *Root) Run(ctx context.Context) error {
	r.In.Wanted = r.wanted
	r.In.Progress = func(p Progress) {
		var at time.Time
		if p.RetryAt != nil {
			at = *p.RetryAt
		}
		if err := r.Tell(p.Version, p.State, p.Error, p.Detail, at); err != nil {
			r.Log.Debug("the worker didn't hear how its update goes", "err", err)
		}
	}
	want := ""
	var wake <-chan time.Time
	var next time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case v := <-r.wants:
			if want != "" && floor.Same(v, want) && wake != nil {
				continue // a worker started again, or asked in the other form: Tell retells it
			}
			want, wake = v, nil
		case <-wake:
			wake = nil
			if r.now().Before(next) {
				wake = time.After(min(next.Sub(r.now()), recheck))
				continue
			}
		}
		if want == "" {
			continue
		}
		r.Log.Debug("the daemon tries the worker's update", "version", want)
		err := r.In.Install(ctx, want, r.Quiesce)
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrUnconfirmed):
			// The last install's app failed its check, and the old one is
			// back in its place: this program, the version that failed,
			// stops for launchd to start the one put back.
			return err
		case errors.Is(err, ErrNotWanted):
			continue // the worker's newer want is waiting
		case errors.Is(err, ErrSame), errors.Is(err, ErrNotRelease), errors.Is(err, ErrBelowFloor), errors.Is(err, ErrNoInstaller):
			// Never this version, or never on this build: with no wake set,
			// nothing is tried until the worker asks again.
			if !errors.Is(err, ErrSame) {
				r.Log.Warn("the worker's update isn't installed", "version", want, "err", err)
			}
			continue
		}
		next = r.In.NextTry(want)
		if held, ok := errors.AsType[*HeldError](err); ok {
			// Nothing is installed until the old app is put back.
			next = held.RetryAt
		}
		if !next.After(r.now()) {
			// Not recorded (the folder or the lock): an hour, all the same.
			r.Log.Warn("the worker's update can't start", "version", want, "err", err)
			next = r.now().Add(firstWait)
		}
		wake = time.After(min(next.Sub(r.now()), recheck))
	}
}

// now is the wall clock, the installer's (Installer.Now): its timers stop
// while the Mac sleeps, and the clock doesn't.
func (r *Root) now() time.Time {
	return r.In.now()
}
