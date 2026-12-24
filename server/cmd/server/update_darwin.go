//go:build darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/workers"
	"watchmymedia/server/internal/workers/claim"
	"watchmymedia/server/internal/workers/floor"
	"watchmymedia/server/internal/workers/macupdate"
)

// updateFolder is the installer's private folder in the worker's folder or
// the launch daemon's.
const updateFolder = "update"

// macInstaller is the installer of the app this program is in, keeping its
// record and downloads in dir. A build without the feed's key and the
// signing team, or a program that isn't in an app, has an installer that
// refuses every version with ErrNoInstaller, and says so.
func macInstaller(dir string, log *slog.Logger) *macupdate.Installer {
	// Without them Built gives the zero Trust, which installs nothing.
	trust, _ := macupdate.Built()
	app := ""
	if exe, err := os.Executable(); err == nil {
		if exe, err = filepath.EvalSymlinks(exe); err == nil {
			app = macupdate.BundleOf(exe)
		}
	}
	return &macupdate.Installer{App: app, Dir: dir, Running: floor.Bare(version), Trust: trust,
		Fetch: macupdate.NewFetcher(), Sys: macupdate.Mac{}, Log: log}
}

// daemonUpdateDir is the launch daemon's installer's folder, root's, in
// the daemon's folder root: beside the owner's data/ (claim.DataName),
// never in it, since root opens nothing the owner can change.
func daemonUpdateDir(root string) string {
	return filepath.Join(root, updateFolder)
}

// installForDaemon has the launch daemon install, as root, the version its
// worker needs, which the worker says over its pipe (claim.Service.Want):
// the worker drains first (Quiesce), and once the new app is in place the
// service stops, for launchd to start the new program from it. The daemon
// calls wait before it exits.
func installForDaemon(ctx context.Context, svc *claim.Service, dir string, log *slog.Logger) (wait func()) {
	in := macInstaller(daemonUpdateDir(dir), log)
	return wireDaemon(ctx, svc, macupdate.NewRoot(in, log, svc.Tell, svc.Quiesce))
}

// daemonRoot is the root installer as the daemon runs it (macupdate.Root).
type daemonRoot interface {
	Want(version string)
	Run(ctx context.Context) error
}

// wireDaemon hands the worker's wants to root and runs it until ctx ends.
// The service stops (svc.Updated) once root has installed a version and
// saved its record, or put the old app back in place of one that failed
// its check (macupdate.ErrUnconfirmed), or once the program is replaced
// otherwise, root stopped first: when its own swap replaced it, the record
// of the install is being saved, and a play's wait or a mounted image must
// not be left.
// wait stops root and waits for it, which the daemon does on its way out.
func wireDaemon(ctx context.Context, svc *claim.Service, root daemonRoot) (wait func()) {
	svc.Want = root.Want
	rctx, cancel := context.WithCancel(ctx)
	ran, installed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ran)
		if err := root.Run(rctx); err == nil || errors.Is(err, macupdate.ErrUnconfirmed) {
			close(installed)
		}
	}()
	replaced, stop := svc.Updated, make(chan struct{})
	go func() {
		select {
		case <-installed:
		case <-replaced:
			cancel()
			<-ran
		case <-ran:
			select {
			case <-installed: // both ready: installed comes first
			default:
				return
			}
		}
		close(stop)
	}()
	svc.Updated = stop
	return func() {
		cancel()
		<-ran
	}
}

// namesUpdate reports whether named, the version update.json names ("" for
// none), is version, either of them stamped (v3.3.0) or bare.
func namesUpdate(named, version string) bool {
	return named != "" && floor.Same(named, version)
}

// errNotNamed is worker-update asked for a version update.json doesn't
// name.
var errNotNamed = errors.New("the worker doesn't update to that version")

// daemonFolder is the launch daemon's folder, as its plist names it
// (WATCHMYMEDIA_WORKER_DIR); tests stand in.
var daemonFolder = "/Library/Application Support/WatchMyMedia Worker"

// daemonClaimed reports whether this Mac's launch daemon runs its worker:
// an administrator's app claimed it (claim.OwnerName in its folder).
func daemonClaimed() bool {
	_, err := os.Lstat(filepath.Join(daemonFolder, claim.OwnerName))
	return err == nil
}

// errDaemonInstalls is worker-update on a Mac whose launch daemon runs the
// worker: the daemon installs its updates, as root, from a folder no other
// account can write, so the app's way, from the person's folder, stands
// aside.
var errDaemonInstalls = errors.New("this Mac's launch daemon runs its worker and installs its updates")

// geteuid is the account worker-update runs as; tests stand in.
var geteuid = os.Geteuid

// workerUpdateCommand is `watchmymedia worker-update <version>`: the Mac
// app starts it, as the person logged in, to move the app to the version
// its worker's server runs, when the worker runs in the app rather than
// before anyone logs in. It outlives the app: it tells the worker the
// update is waiting, the app drains its worker and quits, it swaps the app
// and opens the new one. It never asks for a password: an app it can't
// replace fails with not_writable.
//
// `watchmymedia worker-update --put-back <version>` is the same app's,
// started from the program of the app the last update kept, when the app
// refused the worker program of the app put in its place (<version>): it
// waits for the app to quit, puts the kept app back and opens it
// (workerPutBack).
func workerUpdateCommand(args []string) error {
	putBack := len(args) == 2 && args[0] == putBackFlag
	if len(args) != 1 && !putBack || len(args) == 1 && strings.HasPrefix(args[0], "-") {
		return errors.New("usage: watchmymedia worker-update <version>, or worker-update " + putBackFlag + " <version>")
	}
	if geteuid() == 0 {
		return errors.New("worker-update runs as the person whose app starts it; the launch daemon installs its own")
	}
	cfg, err := config.LoadWorker()
	if err != nil {
		return err
	}
	detach()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	version := args[len(args)-1]
	if putBack {
		return workerPutBack(ctx, cfg.Dir, version, log)
	}
	return workerUpdate(ctx, cfg.Dir, version, log)
}

// putBackFlag is worker-update's flag for putting back the kept app.
const putBackFlag = "--put-back"

// workerPutBack puts back the app the last update the app's way kept, in
// the worker's folder dir, for the app that refused the worker program of
// version, the app put in its place (macupdate.Installer.PutBack). It
// runs whoever runs the worker: only the app's way keeps an app there.
func workerPutBack(ctx context.Context, dir, version string, log *slog.Logger) error {
	return putBackApp(filepath.Join(dir, updateFolder), log)(ctx, version)
}

// putBackApp is the app's way of putting the kept app back, keeping its
// record in dir; tests stand in.
var putBackApp = func(dir string, log *slog.Logger) func(context.Context, string) error {
	in := macInstaller(dir, log)
	return macupdate.NewApp(in, filepath.Dir(dir), log).PutBack
}

// detach puts worker-update in a session of its own, which hangs up
// nothing: what stops the app or its terminal doesn't stop it.
func detach() {
	_, _ = syscall.Setsid()
	signal.Ignore(syscall.SIGHUP)
}

// workerUpdate installs v for the worker in dir, only while update.json
// names it: the version comes as the app has it, v3.3.0 or 3.3.0, and
// update.json may name it either way too. One it stops naming while the
// app's plays are waited for isn't swapped in.
func workerUpdate(ctx context.Context, dir, v string, log *slog.Logger) error {
	if daemonClaimed() {
		return errDaemonInstalls
	}
	if want := workers.UpdateTo(dir); !namesUpdate(want, v) {
		return fmt.Errorf("%w %q (it names %q, or updates automatically off)", errNotNamed, v, want)
	}
	return macupdate.NewApp(appInstaller(dir, log), dir, log).Install(ctx, v)
}

// appInstaller is worker-update's installer for the worker in dir, whose
// private folder is in dir: it swaps in only a version update.json still
// names, read again each time it asks.
func appInstaller(dir string, log *slog.Logger) *macupdate.Installer {
	in := macInstaller(filepath.Join(dir, updateFolder), log)
	in.Wanted = func(v string) bool { return namesUpdate(workers.UpdateTo(dir), v) }
	return in
}
