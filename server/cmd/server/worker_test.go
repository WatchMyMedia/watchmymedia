package main

import (
	"bytes"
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
	if id, ok := keys.Admit(key); !ok || id != workers.ConfigKeyID {
		t.Error("the configuration's key does not admit it")
	}
	if list, err := keys.List(t.Context()); err != nil || len(list) != 1 || !list[0].Configured {
		t.Errorf("listed %+v, %v", list, err)
	}
}
