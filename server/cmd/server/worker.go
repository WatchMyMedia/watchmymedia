package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync/atomic"
	"syscall"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/workers"
)

// workerCommand runs this machine as a worker: it converts plays for the
// server WATCHMYMEDIA_WORKER_SERVER names until it is stopped. It needs no
// library, database or open port: it dials the server.
func workerCommand() error {
	cfg, err := config.LoadWorker()
	if err != nil {
		return err
	}
	log := newLogger(cfg.Log)
	// The first SIGTERM or interrupt drains the worker: it takes no new
	// runs, finishes those it has, and stops. A second stops it at once, as
	// the first does while it is still detecting its encoders.
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var client atomic.Pointer[workers.Client]
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		<-signals
		if c := client.Load(); c != nil {
			log.Info("worker stopping once its runs are over; stop it again to stop at once")
			c.Drain()
			<-signals
		}
		stop()
	}()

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

	// Health checks are answered while the worker detects its encoders.
	if cfg.Health != "" {
		workers.ServeHealth(ctx, cfg.Health, func() bool { c := client.Load(); return c != nil && c.Joined() }, log)
	}
	log.Info("worker detecting what it converts with", "ffmpeg", cfg.FFmpeg, "hwaccel", cfg.HWAccel)
	cache := filepath.Join(cfg.Dir, "transcoder.json")
	caps := playback.DetectMachine(ctx, cfg.FFmpeg, cfg.HWAccel, cfg.HWDevice, cache, log)
	if ctx.Err() != nil {
		return nil
	}
	if !slices.Contains(caps.Encoders, caps.Encoder) {
		return errors.New("this machine's ffmpeg has no usable H.264 encoder; `watchmymedia probe-transcoder` says why")
	}
	// Testing again, as the server's admin asks, starts from nothing.
	retest := func(ctx context.Context) playback.Capabilities {
		_ = os.Remove(cache)
		return playback.DetectMachine(ctx, cfg.FFmpeg, cfg.HWAccel, cfg.HWDevice, cache, log)
	}
	c := workers.NewClient(workers.ClientConfig{Server: cfg.Server, Key: cfg.Key, Name: cfg.Name, Version: version, Dir: cfg.Dir,
		FFmpeg: cfg.FFmpeg, Caps: caps, Max: cfg.Max, Paths: cfg.Paths, Retest: retest, Log: log})
	client.Store(c)
	if err := c.Run(ctx); ctx.Err() == nil {
		return err
	}
	log.Info("worker stopped")
	return nil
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
