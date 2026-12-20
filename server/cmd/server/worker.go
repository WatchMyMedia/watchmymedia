package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/discovery"
	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/workers"
	"watchmymedia/server/internal/workers/floor"
)

// workerCommand runs this machine as a worker: it converts plays for its
// server until it is stopped. It needs no library, database or open port:
// it finds the server (WATCHMYMEDIA_WORKER_SERVER, the one it followed
// last time, or the one announced on the local network), asks to join when
// it has no key, and dials the server. The app that started it reads its
// status, and changes it, on the control address in control.json.
func workerCommand() error {
	cfg, err := config.LoadWorker()
	if err != nil {
		return err
	}
	if !slices.Contains(workers.Installs, cfg.Install) {
		return fmt.Errorf("%sWORKER_INSTALL %q must be one of %s", config.EnvPrefix, cfg.Install, strings.Join(workers.Installs, ", "))
	}
	log := newLoggerTo(workerLog(cfg), cfg.Log)
	// The first SIGTERM or interrupt drains the worker: it takes no new
	// runs, finishes those it has, and stops. A second stops it at once.
	// An app that runs it with a pipe on stdin (WATCHMYMEDIA_EXIT_ON_STDIN_EOF)
	// drains it the same way by closing the pipe, as when the app quits or
	// dies.
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var client atomic.Pointer[workers.Client]
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	stopping := make(chan string, 2)
	go func() {
		for sig := range signals {
			stopping <- sig.String()
		}
	}()
	if os.Getenv(config.EnvPrefix+"EXIT_ON_STDIN_EOF") == "1" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stopping <- "stdin closed"
		}()
	}
	go func() {
		why := <-stopping
		if c := client.Load(); c != nil {
			log.Info("worker stopping once its runs are over; stop it again to stop at once", "why", why)
			c.Drain()
			<-stopping
		}
		stop()
	}()

	if handled, err := workerAsOwner(ctx, cfg, log); handled {
		return err
	}
	if err := confirmUpdate(ctx, cfg, log); err != nil {
		if ctx.Err() != nil {
			// Stopped while held (confirmUpdate), as any worker is.
			log.Info("worker stopped")
			return nil
		}
		return err
	}
	if err := workers.MakeFolder(cfg.Dir); err != nil {
		return err
	}
	// The runs' folders, and ffmpeg processes, an earlier run left.
	if err := os.RemoveAll(filepath.Join(cfg.Dir, "jobs")); err != nil {
		return err
	}
	procs := filepath.Join(cfg.Dir, "processes")
	if n := ffexec.KillLeftovers(procs); n > 0 {
		log.Warn("stopped ffmpeg processes an earlier run left behind", "count", n)
	}
	if err := ffexec.Track(procs); err != nil {
		return fmt.Errorf("create %s: %w", procs, err)
	}

	cache := filepath.Join(cfg.Dir, "transcoder.json")
	detect := func(ctx context.Context) playback.Capabilities {
		log.Info("worker detecting what it converts with", "ffmpeg", cfg.FFmpeg, "hwaccel", cfg.HWAccel)
		return playback.DetectMachine(ctx, cfg.FFmpeg, cfg.HWAccel, cfg.HWDevice, cache, log)
	}
	// Testing again, as the server's admin or the app asks, starts from
	// nothing.
	retest := func(ctx context.Context) playback.Capabilities {
		_ = os.Remove(cache)
		return detect(ctx)
	}
	scan := newAdapterScanner()
	converting, keepAwake := holdSleep(log)
	want, updating := daemonPipe(log)
	c := workers.NewClient(workers.ClientConfig{Server: cfg.Server, ServerID: cfg.ServerID, ServerKey: cfg.ServerKey, Key: cfg.Key, KeyFile: cfg.KeyFile, Name: cfg.Name, Version: version,
		Install: cfg.Install, System: workers.ThisSystem(ctx), Watch: watchServers, Dir: cfg.Dir, FFmpeg: cfg.FFmpeg,
		Detect: detect, Retest: retest, Max: cfg.Max, Paths: cfg.Paths, Log: log, Converting: converting, KeepAwake: keepAwake,
		WantUpdate: want, GPUName: func(ctx context.Context, caps playback.Capabilities) string { return workers.GPUName(ctx, caps, scan) }})
	client.Store(c)
	if want != nil {
		// What it wanted as it started, then each change, and how
		// installing goes back.
		want(c.WantedUpdate())
		go updating(func(version, state, code, detail string, retryAt time.Time) {
			var at *time.Time
			if !retryAt.IsZero() {
				at = &retryAt
			}
			if err := c.SetUpdateState(version, workers.UpdateState(state), code, detail, at); err != nil {
				log.Warn("worker ignores what its launch daemon says of an update", "err", err)
			}
		})
	}

	// Health checks and the app's requests are answered from the start.
	if cfg.Health != "" {
		workers.ServeHealth(ctx, cfg.Health, c.Joined, log)
	}
	stopControl, err := workers.ServeControl(ctx, c, cfg.Dir, log)
	if err != nil {
		return err
	}
	defer stopControl()
	if err := c.Run(ctx); ctx.Err() == nil {
		return err
	}
	log.Info("worker stopped")
	return nil
}

// workerLeaveCommand takes this machine off the server it follows, as Leave
// in its app does, with the configuration a run has: the server removes its
// worker and revokes its own key, and it forgets both here. Packages and
// installers run it as they remove the worker, so it tries for 15 seconds
// and succeeds whether or not the server could be told, which it says:
// left or left_offline.
//
// It always ends well: an installer that removes the worker runs it and
// goes on whatever it says, so a worker whose settings can't be read says
// left_offline, as one whose server can't be told does.
func workerLeaveCommand(out, says io.Writer) error {
	cfg, err := config.LoadWorker()
	if err != nil {
		_, _ = fmt.Fprintf(says, "This machine's worker settings can't be read, so its server couldn't be told: remove it on the server's Transcoding page. (%v)\n", err)
		_, _ = fmt.Fprintln(out, workers.ErrLeftOffline)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := workers.NewClient(workers.ClientConfig{Server: cfg.Server, ServerID: cfg.ServerID, ServerKey: cfg.ServerKey, Key: cfg.Key, KeyFile: cfg.KeyFile, Name: cfg.Name, Version: version,
		Install: cfg.Install, Dir: cfg.Dir, Log: newLogger(cfg.Log)})
	// One word on standard output for the apps and scripts that run it,
	// left or left_offline, and a sentence for people on standard error.
	word, sentence := "left", "This machine follows no server: nothing to leave."
	if server := c.Status().Server; server != nil {
		where := cmp.Or(server.Name, server.Address)
		sentence = fmt.Sprintf("This machine left %s.", where)
		if st := c.Leave(ctx); st.Error == workers.ErrLeftOffline {
			word = string(workers.ErrLeftOffline)
			sentence = fmt.Sprintf("This machine forgot %s, which couldn't be told: remove it on %s's Transcoding page.", where, where)
		}
	}
	_, _ = fmt.Fprintln(says, sentence)
	_, _ = fmt.Fprintln(out, word)
	return nil
}

// watchServers follows the servers announced on the local network.
func watchServers(ctx context.Context, found func([]workers.ServerRef)) error {
	return discovery.Watch(ctx, func(list []discovery.Found) {
		refs := make([]workers.ServerRef, len(list))
		for i, f := range list {
			refs[i] = workers.ServerRef{ID: f.ID, Name: f.Name, Address: f.Address, Version: floor.Bare(f.Version)}
		}
		found(refs)
	})
}

// workerKeyCommand prints a new workers key, for a server and its workers
// to be given in their configuration (WATCHMYMEDIA_WORKERS_KEY and
// WATCHMYMEDIA_WORKER_KEY), say from one Secret: a key made this way is
// listed on the server as set in configuration. It reads and changes
// nothing.
func workerKeyCommand(w io.Writer) error {
	_, err := fmt.Fprintln(w, workers.NewKey())
	return err
}
