//go:build !darwin

package main

import (
	"context"
	"log/slog"

	"watchmymedia/server/internal/config"
)

// workerAsOwner: only a Mac's worker runs as a launch daemon for its owner.
func workerAsOwner(context.Context, config.Worker, *slog.Logger) (bool, error) { return false, nil }

// holdSleep: the apps and services elsewhere keep their machines awake.
func holdSleep(*slog.Logger) (converting, keepAwake func(bool)) { return nil, nil }
