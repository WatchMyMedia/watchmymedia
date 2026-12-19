//go:build unix

package macupdate

import (
	"context"
	"errors"
	"log/slog"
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
	// failed, a code and when it tries again; "" for none.
	Tell    func(version, state, code string, retryAt time.Time) error
	Quiesce Quiesce

	wants chan string
}

// NewRoot is the daemon's installer.
func NewRoot(in *Installer, log *slog.Logger, tell func(version, state, code string, retryAt time.Time) error, quiesce Quiesce) *Root {
	return &Root{In: in, Log: log, Tell: tell, Quiesce: quiesce, wants: make(chan string, 1)}
}

// Want hands on the version the worker needs, "" for none. It never waits:
// a version Run hasn't taken yet is replaced by the next.
func (r *Root) Want(version string) {
	select {
	case <-r.wants:
	default:
	}
	r.wants <- version
}

// Run installs each version wanted until ctx ends, and returns nil once one
// is in place: the daemon then stops, for launchd to start the new
// program. A failure is tried again only when the record lets it
// (Record.NextTry), and a refusal that isn't recorded waits an hour, so
// nothing is tried again in a tight loop.
func (r *Root) Run(ctx context.Context) error {
	r.In.Progress = func(p Progress) {
		var at time.Time
		if p.RetryAt != nil {
			at = *p.RetryAt
		}
		if err := r.Tell(p.Version, p.State, p.Error, at); err != nil {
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
			if time.Now().Before(next) {
				wake = time.After(min(time.Until(next), recheck))
				continue
			}
		}
		if want == "" {
			continue
		}
		err := r.In.Install(ctx, want, r.Quiesce)
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrSame), errors.Is(err, ErrNotRelease), errors.Is(err, ErrBelowFloor), errors.Is(err, ErrNoInstaller):
			// Never this version, or never on this build.
			if !errors.Is(err, ErrSame) {
				r.Log.Warn("the worker's update isn't installed", "version", want, "err", err)
			}
			want = ""
			continue
		}
		next = r.In.NextTry()
		if !next.After(time.Now()) {
			// Not recorded (the folder or the lock): an hour, all the same.
			r.Log.Warn("the worker's update can't start", "version", want, "err", err)
			next = time.Now().Add(firstWait)
		}
		wake = time.After(min(time.Until(next), recheck))
	}
}
