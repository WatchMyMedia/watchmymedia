package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/workers"
)

// worker-key prints a new key each time, one the server's configuration
// takes and admits workers with.
func TestWorkerKeyCommand(t *testing.T) {
	var a, b bytes.Buffer
	if err := workerKeyCommand(&a); err != nil {
		t.Fatal(err)
	}
	if err := workerKeyCommand(&b); err != nil {
		t.Fatal(err)
	}
	key := strings.TrimSpace(a.String())
	if !strings.HasPrefix(key, workers.KeyPrefix) || key == strings.TrimSpace(b.String()) {
		t.Fatalf("printed %q and %q", a.String(), b.String())
	}
	t.Setenv("WATCHMYMEDIA_WORKERS_KEY", key)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	_, q := dbtest.Open(t)
	keys, err := workers.NewKeyring(t.Context(), q, cfg.Workers.Key)
	if err != nil {
		t.Fatal(err)
	}
	if id, _, ok := keys.Admit(key); !ok || id != workers.ConfigKeyID {
		t.Error("the configuration's key does not admit it")
	}
	if list, err := keys.List(t.Context()); err != nil || len(list) != 1 || !list[0].Configured {
		t.Errorf("listed %+v, %v", list, err)
	}
}

// A worker the server refuses exits with its own status, which the Linux
// package's unit doesn't restart on; anything else is an ordinary failure.
func TestExitStatus(t *testing.T) {
	if got := exitStatus(fmt.Errorf("%w (the workers key is wrong)", workers.ErrRefused)); got != exitRefused {
		t.Errorf("refused worker exits %d, want %d", got, exitRefused)
	}
	if got := exitStatus(errors.New("no ffmpeg")); got != 1 {
		t.Errorf("other failure exits %d, want 1", got)
	}
}

// worker leave ends well and says a word even when the worker's settings
// can't be read: installers run it as they remove the worker, and go on.
func TestWorkerLeaveWithBadSettings(t *testing.T) {
	t.Setenv("WATCHMYMEDIA_WORKER_MAX", "lots")
	var out, says strings.Builder
	if err := workerLeaveCommand(&out, &says); err != nil || out.String() != "left_offline\n" || says.Len() == 0 {
		t.Errorf("worker leave: %v %q %q", err, out.String(), says.String())
	}
}
