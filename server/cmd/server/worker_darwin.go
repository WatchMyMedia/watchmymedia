//go:build darwin

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/workers/claim"
	"watchmymedia/server/internal/workers/macupdate"

	"golang.org/x/sys/unix"
)

// workerAsOwner runs the Mac's worker as a launch daemon (RUN_AS=owner):
// root keeps the folder, and the worker runs as the administrator whose
// app claims it (internal/workers/claim). Without it a Mac's worker never
// runs as root: nothing it does needs root, and a key and control token
// made by root would be root's.
func workerAsOwner(ctx context.Context, cfg config.Worker, log *slog.Logger) (handled bool, err error) {
	if cfg.RunAs != "owner" {
		if os.Geteuid() == 0 {
			return true, errors.New("a Mac's worker doesn't run as root: run it as the Mac's administrator, or as its launch daemon with WATCHMYMEDIA_WORKER_RUN_AS=owner")
		}
		return false, nil
	}
	if os.Geteuid() != 0 {
		return true, errors.New("WATCHMYMEDIA_WORKER_RUN_AS=owner is for the worker's launch daemon, which runs as root")
	}
	return true, runDaemon(ctx, macInstaller(daemonUpdateDir(cfg.Dir), log).Confirm, func() (func(context.Context) error, func()) {
		svc, wait := daemonService(ctx, cfg.Dir, daemonLog(), log)
		return svc.Run, wait
	}, log)
}

// runDaemon is the launch daemon's life. Before anything runs from the app
// it checks the app the last update put in place (confirm), and stops at
// once when that put the old app back, for launchd to start the old
// program. Then it starts the service, runs it until it stops, and waits
// for the installer (wait) before it returns.
func runDaemon(ctx context.Context, confirm func(context.Context) error, start func() (run func(context.Context) error, wait func()), log *slog.Logger) error {
	if err := confirmed(ctx, confirm, log); err != nil {
		return err
	}
	run, wait := start()
	err := run(ctx)
	wait()
	return err
}

// confirmUpdate, at a worker's start, checks the app the last update the
// app's way (worker-update) put in place, from that installer's folder in
// the worker's: one that fails has the old app put back, and the worker
// stops, for the app to start it from there. The launch daemon checked its
// own install before it started its worker, which as the account that
// claimed the Mac checks one the app's way made before the daemon ran it,
// from that account's own worker folder: the daemon, as root, opens
// nothing there. Its put back replaces the daemon's program, which then
// stops for launchd to start the one put back.
func confirmUpdate(ctx context.Context, cfg config.Worker, log *slog.Logger) error {
	dir := cfg.Dir
	if os.Getenv(claim.ChildEnv) == "1" {
		dir = config.DefaultWorkerDir(cfg.Install)
	}
	return confirmed(ctx, confirmApp(filepath.Join(dir, updateFolder), log), log)
}

// confirmApp is the check of the app's installer, keeping its record in
// dir; tests stand in.
var confirmApp = func(dir string, log *slog.Logger) func(context.Context) error {
	return macInstaller(dir, log).Confirm
}

// confirmed runs confirm (macupdate.Installer.Confirm) and fails only when
// the app it checked failed and the old one is back
// (macupdate.ErrUnconfirmed), or ctx ends. When the old one can't be put
// back (macupdate.HeldError) nothing may run from the app in place, and
// stopping would only have the same program started again: the start
// holds, and runs confirm again at the time it gives, reading the clock at
// least once a minute, since a timer stops while the Mac sleeps. Anything
// else that kept it from checking is logged, and the program goes on, for
// the next start to check.
func confirmed(ctx context.Context, confirm func(context.Context) error, log *slog.Logger) error {
	var told time.Time
	for {
		err := confirm(ctx)
		held, ok := errors.AsType[*macupdate.HeldError](err)
		if !ok {
			if errors.Is(err, macupdate.ErrUnconfirmed) {
				return err
			}
			if err != nil {
				log.Warn("can't check the app the last update put in place: the next start checks it", "err", err)
			}
			return nil
		}
		if !held.RetryAt.Equal(told) {
			told = held.RetryAt
			log.Error("the app the last update put in place failed its check, and the old one can't be put back yet: nothing runs until it is", "version", held.Version, "back", held.From, "retry", held.RetryAt, "err", held.Err)
		}
		t := time.NewTimer(min(max(time.Until(held.RetryAt), heldLeast), heldMost))
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// A start held by a put back that failed (confirmed) waits at least
// heldLeast and at most heldMost before it asks again.
const (
	heldLeast = time.Second
	heldMost  = time.Minute
)

// daemonService is the launch daemon's service for its folder dir, with
// the installer that moves its worker to its server's version; wait waits
// for the installer.
func daemonService(ctx context.Context, dir string, stderr io.Writer, log *slog.Logger) (svc *claim.Service, wait func()) {
	svc = claim.New(ctx, dir, stderr, log)
	return svc, installForDaemon(ctx, svc, dir, log)
}

// daemonLog is where the launch daemon logs: its standard error, which
// launchd keeps in claim.DaemonLog, kept to a size.
var daemonLog = sync.OnceValue(func() io.Writer { return claim.KeptLog(os.Stderr, claim.DaemonLog) })

// workerLog is where the worker logs: for one the launch daemon started,
// the log it keeps in its own folder as its owner (the daemon, which runs
// as root, opens nothing there), with standard error on the same file for
// what the runtime writes; for the launch daemon itself, daemonLog;
// otherwise standard output.
func workerLog(cfg config.Worker) io.Writer {
	switch {
	case cfg.RunAs == "owner" && os.Geteuid() == 0:
		return daemonLog()
	case os.Getenv(claim.ChildEnv) != "1":
		return os.Stdout
	}
	return claim.OpenLog(cfg.Dir, func(f *os.File) { _ = unix.Dup2(int(f.Fd()), int(os.Stderr.Fd())) })
}

// daemonPipe, for a worker the launch daemon started, is its pipe to the
// daemon: want tells it the version to install, and run, until the pipe
// closes, hands on how installing goes. Both are nil for a worker an app
// started, which reads update.json instead.
func daemonPipe(log *slog.Logger) (want func(version string), run func(state func(version, state, code, detail string, retryAt time.Time))) {
	pipe, err := claim.ChildPipe()
	if err != nil {
		log.Warn("worker has no pipe to its launch daemon: it can't ask for updates", "err", err)
	}
	if pipe == nil {
		return nil, nil
	}
	return pipe.Want, pipe.Run
}

// holdSleep, for a worker the launch daemon started, holds off the Mac's
// sleep: while it converts, on battery too, and with keep awake on while
// it is idle on power (decisions the app makes when someone is logged in;
// before anyone is there is no app to). caffeinate holds each, and lets go
// if this program dies. Both are nil for a worker an app started.
func holdSleep(log *slog.Logger) (converting, keepAwake func(bool)) {
	if os.Getenv(claim.ChildEnv) != "1" {
		return nil, nil
	}
	// -i: no idle sleep, on any power; -s: no sleep, and only on power.
	return caffeinate(log, "-i", "while it converts"), caffeinate(log, "-s", "while it is idle on power")
}

// caffeinate holds a caffeinate with flag while the latest call says on.
func caffeinate(log *slog.Logger, flag, why string) func(bool) {
	want := make(chan bool, 1)
	go func() {
		var held *exec.Cmd
		for on := range want {
			switch {
			case on && held == nil:
				held = exec.CommandContext(context.Background(), "/usr/bin/caffeinate", flag, "-w", strconv.Itoa(os.Getpid())) //nolint:gosec // G204: the system's own tool
				if err := held.Start(); err != nil {
					log.Warn("worker can't keep the Mac awake "+why, "err", err)
					held = nil
				}
			case !on && held != nil:
				_ = held.Process.Kill()
				_ = held.Wait()
				held = nil
			}
		}
	}()
	return func(on bool) {
		// The latest wins: a change not yet acted on is replaced.
		select {
		case <-want:
		default:
		}
		want <- on
	}
}
