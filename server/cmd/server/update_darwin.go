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
	trust, err := macupdate.Built()
	if err != nil {
		trust = macupdate.Trust{}
	}
	app := ""
	if exe, err := os.Executable(); err == nil {
		if exe, err = filepath.EvalSymlinks(exe); err == nil {
			app = macupdate.BundleOf(exe)
		}
	}
	return &macupdate.Installer{App: app, Dir: dir, Running: floor.Bare(version), Trust: trust,
		Fetch: macupdate.NewFetcher(), Sys: macupdate.Mac{}, Log: log}
}

// installForDaemon has the launch daemon install, as root, the version its
// worker needs, which the worker says over its pipe (claim.Service.Want):
// the worker drains first (Quiesce), and once the new app is in place the
// service stops, for launchd to start the new program from it.
func installForDaemon(ctx context.Context, svc *claim.Service, dir string, log *slog.Logger) {
	root := macupdate.NewRoot(macInstaller(filepath.Join(dir, updateFolder), log), log, svc.Tell, svc.Quiesce)
	svc.Want = root.Want
	installed := make(chan struct{})
	go func() {
		if err := root.Run(ctx); err == nil {
			close(installed)
		}
	}()
	replaced, either := svc.Updated, make(chan struct{})
	go func() {
		select {
		case <-replaced:
		case <-installed:
		case <-ctx.Done():
			return
		}
		close(either)
	}()
	svc.Updated = either
}

// namesUpdate reports whether named, the version update.json names ("" for
// none), is version, either of them stamped (v3.3.0) or bare.
func namesUpdate(named, version string) bool {
	return named != "" && floor.Same(named, version)
}

// workerUpdateCommand is `watchmymedia worker-update <version>`: the Mac
// app starts it, as the person logged in, to move the app to the version
// its worker's server runs, when the worker runs in the app rather than
// before anyone logs in. It outlives the app: it tells the worker the
// update is waiting, the app drains its worker and quits, it swaps the app
// and opens the new one. It never asks for a password: an app it can't
// replace fails with not_writable.
func workerUpdateCommand(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: watchmymedia worker-update <version>")
	}
	if os.Geteuid() == 0 {
		return errors.New("worker-update runs as the person whose app starts it; the launch daemon installs its own")
	}
	cfg, err := config.LoadWorker()
	if err != nil {
		return err
	}
	// Its own session: what stops the app or its terminal doesn't stop it.
	_, _ = syscall.Setsid()
	signal.Ignore(syscall.SIGHUP)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	// The version comes as the app has it, v3.3.0 or 3.3.0, and update.json
	// may name it either way too.
	v := args[0]
	if want := workers.UpdateTo(cfg.Dir); !namesUpdate(want, v) {
		return fmt.Errorf("the worker doesn't update to %q (it names %q, or updates automatically off)", v, want)
	}
	app := macupdate.NewApp(macInstaller(filepath.Join(cfg.Dir, updateFolder), log), cfg.Dir, log)
	return app.Install(ctx, v)
}
