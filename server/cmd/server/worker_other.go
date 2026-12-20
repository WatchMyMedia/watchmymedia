//go:build !darwin

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"time"

	"watchmymedia/server/internal/config"
)

// workerAsOwner: only a Mac's worker runs as a launch daemon for its owner.
func workerAsOwner(context.Context, config.Worker, *slog.Logger) (bool, error) { return false, nil }

// confirmUpdate: only the Mac's installer keeps the old app until the new
// one passes its check at its first start.
func confirmUpdate(context.Context, config.Worker, *slog.Logger) error { return nil }

// workerLog: elsewhere the worker logs to standard output, which its app or
// service keeps.
func workerLog(config.Worker) io.Writer { return os.Stdout }

// daemonPipe: only a Mac's launch daemon installs updates for its worker
// over a pipe; elsewhere what installs them reads update.json.
func daemonPipe(*slog.Logger) (want func(string), run func(func(version, state, code, detail string, retryAt time.Time))) {
	return nil, nil
}

// holdSleep: the apps and services elsewhere keep their machines awake.
func holdSleep(*slog.Logger) (converting, keepAwake func(bool)) { return nil, nil }

// workerUpdateCommand: only the Mac app installs its worker's updates this
// way; elsewhere the app or the package manager does.
func workerUpdateCommand([]string) error {
	return errors.New("worker-update is the Mac app's")
}
