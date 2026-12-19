//go:build !darwin

package main

import (
	"context"
	"io"
	"log/slog"
	"os"

	"watchmymedia/server/internal/config"
)

// workerAsOwner: only a Mac's worker runs as a launch daemon for its owner.
func workerAsOwner(context.Context, config.Worker, *slog.Logger) (bool, error) { return false, nil }

// workerLog: elsewhere the worker logs to standard output, which its app or
// service keeps.
func workerLog(config.Worker) io.Writer { return os.Stdout }

// holdSleep: the apps and services elsewhere keep their machines awake.
func holdSleep(*slog.Logger) (converting, keepAwake func(bool)) { return nil, nil }
