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
	"watchmymedia/server/internal/workers"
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
	return true, runDaemon(ctx, macInstaller(daemonUpdateDir(cfg.Dir), log).Confirm, func() (func(*macupdate.HeldError), func()) {
		return heldService(ctx, cfg.Dir, log)
	}, func() (func(context.Context) error, func()) {
		svc, wait := daemonService(ctx, cfg.Dir, daemonLog(), log)
		return svc.Run, wait
	}, log)
}

// runDaemon is the launch daemon's life. Before anything runs from the app
// it checks the app the last update put in place (confirm), and stops at
// once when that put the old app back, for launchd to start the old
// program. While the old app can't be put back it runs the held service
// (hold: its worker only says so) and tells it each next try, and stops
// it once confirm settles. Then it starts the service, runs it until it
// stops, and waits for the installer (wait) before it returns.
func runDaemon(ctx context.Context, confirm func(context.Context) error, hold func() (tell func(*macupdate.HeldError), stop func()),
	start func() (run func(context.Context) error, wait func()), log *slog.Logger,
) error {
	var tell func(*macupdate.HeldError)
	stop := func() {}
	err := confirmed(ctx, confirm, func(h *macupdate.HeldError) {
		if tell == nil {
			tell, stop = hold()
		}
		tell(h)
	}, log)
	stop()
	if err != nil {
		return err
	}
	run, wait := start()
	err = run(ctx)
	wait()
	return err
}

// heldEnv tells a worker the launch daemon started that the daemon is held
// (confirmed): the worker answers its control address, with how the put
// back goes as the daemon tells it, and neither joins nor converts. The
// held service sets it in the daemon's own environment, which its worker
// inherits (claim's start), and takes it back as it stops.
const heldEnv = "WATCHMYMEDIA_WORKER_DAEMON_HELD"

// heldService is the launch daemon's service while it is held: its worker
// starts held (heldEnv), and the daemon's installer doesn't run. tell
// tells the worker the next try; stop stops the service and its worker.
func heldService(ctx context.Context, dir string, log *slog.Logger) (tell func(*macupdate.HeldError), stop func()) {
	_ = os.Setenv(heldEnv, "1")
	ctx, cancel := context.WithCancel(ctx)
	svc := claim.New(ctx, dir, daemonLog(), log)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := svc.Run(ctx); err != nil {
			log.Warn("the held daemon's service stopped", "err", err)
		}
	}()
	return func(h *macupdate.HeldError) {
			if err := svc.Tell(h.Version, string(workers.UpdateFailed), macupdate.CodeNotSigned, macupdate.DetailPutBack, h.RetryAt); err != nil {
				log.Warn("the held daemon can't tell its worker", "err", err)
			}
		}, func() {
			cancel()
			<-done
			_ = os.Unsetenv(heldEnv)
		}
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
//
// While the old app can't be put back the worker neither joins nor
// converts, and answers its control address with that (heldWorker): the
// status's update says failed, not_signed, put_back and when it tries
// again. A worker the daemon started while the daemon is held (heldEnv)
// only does that, with what the daemon tells it, until it is stopped.
func confirmUpdate(ctx context.Context, cfg config.Worker, log *slog.Logger) error {
	dir := cfg.Dir
	if os.Getenv(claim.ChildEnv) == "1" {
		if os.Getenv(heldEnv) == "1" {
			return heldChild(ctx, cfg, log)
		}
		dir = config.DefaultWorkerDir(cfg.Install)
	}
	tell, stop := heldWorker(ctx, cfg, log)
	defer stop()
	return confirmed(ctx, confirmApp(filepath.Join(dir, updateFolder), log), tell, log)
}

// heldClient is the worker of cfg as a held program has it: it answers
// the control address and nothing else (workers.Client.Hold).
func heldClient(cfg config.Worker, log *slog.Logger) *workers.Client {
	c := workers.NewClient(workers.ClientConfig{Server: cfg.Server, ServerID: cfg.ServerID, ServerKey: cfg.ServerKey, Key: cfg.Key, KeyFile: cfg.KeyFile,
		Name: cfg.Name, Version: version, Install: cfg.Install, Dir: cfg.Dir, Log: log})
	c.Hold(true)
	return c
}

// heldWorker answers the control address of cfg's worker, from the first
// tell on, with the put back the start waits for (tell), until stop.
func heldWorker(ctx context.Context, cfg config.Worker, log *slog.Logger) (tell func(*macupdate.HeldError), stop func()) {
	var c *workers.Client
	stopControl := func() {}
	return func(h *macupdate.HeldError) {
		if c == nil {
			c = heldClient(cfg, log)
			if err := workers.MakeFolder(cfg.Dir); err != nil {
				log.Warn("the held worker can't answer its app", "err", err)
			} else if s, err := workers.ServeControl(ctx, c, cfg.Dir, log); err != nil {
				log.Warn("the held worker can't answer its app", "err", err)
			} else {
				stopControl = s
			}
		}
		at := h.RetryAt
		if err := c.SetUpdateState(h.Version, workers.UpdateFailed, macupdate.CodeNotSigned, macupdate.DetailPutBack, &at); err != nil {
			log.Warn("the held worker can't say why", "err", err)
		}
	}, func() { stopControl() }
}

// heldChild is a worker the held daemon started (heldEnv): it answers its
// control address with what the daemon tells it until it is stopped.
func heldChild(ctx context.Context, cfg config.Worker, log *slog.Logger) error {
	c := heldClient(cfg, log)
	if _, run := daemonPipe(log); run != nil {
		go run(func(version, state, code, detail string, retryAt time.Time) {
			var at *time.Time
			if !retryAt.IsZero() {
				at = &retryAt
			}
			if err := c.SetUpdateState(version, workers.UpdateState(state), code, detail, at); err != nil {
				log.Warn("the held worker ignores what its launch daemon says", "err", err)
			}
		})
	}
	if err := workers.MakeFolder(cfg.Dir); err != nil {
		return err
	}
	stop, err := workers.ServeControl(ctx, c, cfg.Dir, log)
	if err != nil {
		return err
	}
	defer stop()
	log.Warn("the launch daemon is held: the app the last update put in place failed its check, and the old one can't be put back yet; this worker converts nothing")
	<-ctx.Done()
	return ctx.Err()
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
// the next start to check. held, when not nil, is told each next try.
func confirmed(ctx context.Context, confirm func(context.Context) error, held func(*macupdate.HeldError), log *slog.Logger) error {
	var told time.Time
	for {
		err := confirm(ctx)
		h, ok := errors.AsType[*macupdate.HeldError](err)
		if !ok {
			if errors.Is(err, macupdate.ErrUnconfirmed) {
				return err
			}
			if err != nil {
				log.Warn("can't check the app the last update put in place: the next start checks it", "err", err)
			}
			return nil
		}
		if !h.RetryAt.Equal(told) {
			told = h.RetryAt
			log.Error("the app the last update put in place failed its check, and the old one can't be put back yet: nothing runs until it is", "version", h.Version, "back", h.From, "retry", h.RetryAt, "err", h.Err)
			if held != nil {
				held(h)
			}
		}
		t := time.NewTimer(min(max(time.Until(h.RetryAt), heldLeast), heldMost))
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
