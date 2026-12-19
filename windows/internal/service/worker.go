package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

// WorkerDir is the worker service's folder, which only the service, SYSTEM
// and Administrators may open. The PC's users may list it, read the control
// file the program makes readable for them, and read its logs. The key the
// program writes there as it asks stays out of their reach.
func WorkerDir() (string, error) {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		return "", errors.New("windows did not provide ProgramData")
	}
	return filepath.Join(pd, "WatchMyMedia Worker"), nil
}

// WorkerKeyFile is where the service keeps the key an admin approved,
// sealed (worker.Sealed), in a folder of its own.
func WorkerKeyFile(dir string) string { return filepath.Join(dir, "Key", "key") }

// WorkerPrep is what the tray hands -service worker-install, and
// -service worker-remove hands back in its -to folder: the key the person's
// own worker kept in the Credential Manager, the server it follows (the
// program's server.json), the machine's id (its machine-id) and Keep awake.
type WorkerPrep struct {
	Key       string          `json:"key,omitempty"`
	Server    json.RawMessage `json:"server,omitempty"`
	MachineID string          `json:"machineId,omitempty"`
	KeepAwake *bool           `json:"keepAwake,omitempty"`
}
