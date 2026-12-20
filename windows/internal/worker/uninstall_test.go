package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Uninstalled, the PC forgets its key and its server even when the
// program that tells the server couldn't run, and the log says to remove
// the PC on the server's page. The machine's id stays.
func TestUninstallForgetsTheKeyWhateverTheServerSaid(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{FollowedFile: `{"id":"srv-1"}`, KeyFileName: "machine-key\n", MachineIDFile: testMachineID} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keys := &memKeys{key: "machine-key"}
	var log strings.Builder
	missing := filepath.Join(t.TempDir(), "watchmymedia-server.exe")
	if err := LeaveOnUninstall(context.Background(), missing, dir, "windows-app", keys, &log); err != nil {
		t.Fatal(err)
	}
	if k, _ := keys.Load(); k != "" {
		t.Errorf("kept the key: %q", k)
	}
	for _, name := range []string{FollowedFile, KeyFileName} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("kept %s: %v", name, err)
		}
	}
	if MachineID(dir) != testMachineID {
		t.Error("forgot the machine's id")
	}
	if !strings.Contains(log.String(), "remove this PC on the server's Transcoding page") {
		t.Errorf("the log: %q", log.String())
	}
	// A PC that never told a server has nothing to forget.
	if err := LeaveOnUninstall(context.Background(), missing, t.TempDir(), "windows-app", keys, &log); err != nil {
		t.Error(err)
	}
}

// stuckKeys won't forget the key.
type stuckKeys struct{ memKeys }

func (*stuckKeys) Delete() error { return errors.New("the Credential Manager refused") }

// Uninstalling does every step whatever the others did, and says what
// went wrong: a worker's log that won't open, or a key that won't go,
// leaves the rest done, and a key kept without a server goes too.
func TestUninstallDoesEveryStepWhateverTheOthersDid(t *testing.T) {
	ctx := context.Background()
	missing := filepath.Join(t.TempDir(), "watchmymedia-server.exe")
	account := func(files map[string]string) string {
		data := t.TempDir()
		dir := filepath.Join(data, "Worker")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return data
	}
	gone := func(data string) bool { _, err := os.Stat(data); return errors.Is(err, os.ErrNotExist) }

	// Logs is a file, where its folder goes.
	data := account(map[string]string{FollowedFile: `{"id":"srv-1"}`, KeyFileName: "machine-key\n", "Logs": "not a folder"})
	keys := &memKeys{key: "machine-key"}
	if err := Uninstalled(ctx, missing, data, "windows-app", keys); err == nil {
		t.Error("said nothing of the log it couldn't open")
	}
	if k, _ := keys.Load(); k != "" || !gone(data) {
		t.Errorf("with no log: kept the key %q, or the worker's files", k)
	}

	data = account(map[string]string{FollowedFile: `{"id":"srv-1"}`})
	if err := Uninstalled(ctx, missing, data, "windows-app", &stuckKeys{memKeys{key: "machine-key"}}); err == nil || !strings.Contains(err.Error(), "the Credential Manager refused") {
		t.Errorf("a key that wouldn't go: %v", err)
	}
	if !gone(data) {
		t.Error("a key that wouldn't go kept the worker's files")
	}

	data = account(map[string]string{MachineIDFile: testMachineID})
	keys = &memKeys{key: "machine-key"}
	if err := Uninstalled(ctx, missing, data, "windows-app", keys); err != nil {
		t.Fatal(err)
	}
	if k, _ := keys.Load(); k != "" || !gone(data) {
		t.Errorf("with no server: kept the key %q, or the worker's files", k)
	}

	// An account with a library keeps the machine's id, never the key.
	data = account(map[string]string{FollowedFile: `{"id":"srv-1"}`, MachineIDFile: testMachineID})
	if err := os.WriteFile(filepath.Join(data, LibraryFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	keys = &memKeys{key: "machine-key"}
	if err := Uninstalled(ctx, missing, data, "windows-app", keys); err != nil {
		t.Fatal(err)
	}
	if k, _ := keys.Load(); k != "" || MachineID(filepath.Join(data, "Worker")) != testMachineID {
		t.Errorf("with a library: key %q, machine id %q", k, MachineID(filepath.Join(data, "Worker")))
	}
	if b, err := os.ReadFile(filepath.Join(data, "Worker", "Logs", "worker.log")); err != nil || !strings.Contains(string(b), "Transcoding page") {
		t.Errorf("the worker's log: %q %v", b, err)
	}
}

// An account with no library keeps nothing of the worker's once
// WatchMyMedia is uninstalled; one with a library keeps all of it.
func TestUninstallClearsAWorkerOnlyAccount(t *testing.T) {
	write := func(t *testing.T, dir string, names ...string) {
		t.Helper()
		for _, n := range names {
			p := filepath.Join(dir, n)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	worker := []string{RoleFile, filepath.Join("Worker", MachineIDFile), filepath.Join("Worker", "Logs", "worker.log")}

	only := filepath.Join(t.TempDir(), "WatchMyMedia")
	write(t, only, worker...)
	if err := ClearWithoutLibrary(only); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(only); !os.IsNotExist(err) {
		t.Errorf("a worker-only account's folder stayed: %v", err)
	}

	other := filepath.Join(t.TempDir(), "WatchMyMedia")
	write(t, other, append(worker, "notes.txt")...)
	if err := ClearWithoutLibrary(other); err != nil {
		t.Fatal(err)
	}
	if names, _ := os.ReadDir(other); len(names) != 1 || names[0].Name() != "notes.txt" {
		t.Errorf("left %v", names)
	}

	library := filepath.Join(t.TempDir(), "WatchMyMedia")
	write(t, library, append(worker, LibraryFile)...)
	if err := ClearWithoutLibrary(library); err != nil {
		t.Fatal(err)
	}
	for _, n := range append(worker, LibraryFile) {
		if _, err := os.Stat(filepath.Join(library, n)); err != nil {
			t.Errorf("an account with a library lost %s: %v", n, err)
		}
	}

	if err := ClearWithoutLibrary(filepath.Join(t.TempDir(), "none")); err != nil {
		t.Errorf("an account with no folder: %v", err)
	}
}
