package service

import (
	"errors"
	"os"
	"path/filepath"

	"watchmymedia/windows/internal/worker"
)

// The worker's service: a PC that converts video for a server elsewhere,
// before anyone signs in. The tray app hosts it (-service worker-run) and
// runs the worker program as it does in someone's own account, so the
// program needs no service code of its own. There is one a PC, and every
// account's tray shows it.
const (
	WorkerName    = "WatchMyMediaWorker"
	WorkerAccount = `NT SERVICE\` + WorkerName
)

// WorkerArgs follow the tray app's path in the service's command line;
// -no-browser keeps its errors from opening message boxes no one sees.
var WorkerArgs = []string{"-no-browser", "-service", "worker-run"}

// WorkerDir is the worker service's folder. The PC's users may read the
// files at its top, which the tray reads (the control address and the
// server it follows), and its logs; nothing below.
func WorkerDir() (string, error) {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		return "", errors.New("windows did not provide ProgramData")
	}
	return filepath.Join(pd, "WatchMyMedia Worker"), nil
}

// WorkerKeyFile is where the service's program keeps the key its server
// made for the PC, in a folder only the service, SYSTEM and Administrators
// may open.
func WorkerKeyFile(dir string) string { return filepath.Join(dir, "Key", worker.KeyFileName) }

// WorkerPrep is what the tray hands -service worker-install: the key its
// own worker kept in the Credential Manager, and the server it follows.
type WorkerPrep struct {
	Key   string       `json:"key,omitempty"`
	Saved worker.Saved `json:"saved"`
}
