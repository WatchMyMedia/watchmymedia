package config

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A server takes workers only with a key long enough not to be guessed.
func TestLoadWorkersKey(t *testing.T) {
	t.Setenv("WATCHMYMEDIA_DATA_DIR", t.TempDir())
	cfg, err := Load()
	if err != nil || cfg.Workers.Key != "" {
		t.Fatalf("by default: %q %v", cfg.Workers.Key, err)
	}
	t.Setenv("WATCHMYMEDIA_WORKERS_KEY", " correct-horse-battery-staple \n")
	if cfg, err = Load(); err != nil || cfg.Workers.Key != "correct-horse-battery-staple" {
		t.Fatalf("set: %q %v", cfg.Workers.Key, err)
	}
	t.Setenv("WATCHMYMEDIA_WORKERS_KEY", "short")
	if _, err := Load(); err == nil {
		t.Error("a short key was taken")
	}
}

// Which machine takes a play may be set in the configuration, as one of
// the three choices Settings offers.
func TestLoadWorkersPlacement(t *testing.T) {
	t.Setenv("WATCHMYMEDIA_DATA_DIR", t.TempDir())
	cfg, err := Load()
	if err != nil || cfg.Workers.Placement != "" {
		t.Fatalf("by default: %q %v", cfg.Workers.Placement, err)
	}
	t.Setenv("WATCHMYMEDIA_WORKERS_PLACEMENT", " workers_only ")
	if cfg, err = Load(); err != nil || cfg.Workers.Placement != "workers_only" {
		t.Fatalf("set: %q %v", cfg.Workers.Placement, err)
	}
	t.Setenv("WATCHMYMEDIA_WORKERS_PLACEMENT", "anywhere")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "workers_first, server_first, workers_only") {
		t.Errorf("an unknown placement: %v", err)
	}
}

// A worker reads where its server is, its key, its name, its folder and
// its limit from its environment, and what it converts with from the
// server's own variables.
func TestLoadWorker(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key")
	if err := os.WriteFile(keyFile, []byte("correct-horse-battery-staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHMYMEDIA_WORKER_SERVER", "http://192.168.1.10:27587/")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_FILE", keyFile)
	t.Setenv("WATCHMYMEDIA_WORKER_NAME", " Attic PC ")
	t.Setenv("WATCHMYMEDIA_WORKER_DIR", filepath.Join(dir, "work"))
	t.Setenv("WATCHMYMEDIA_WORKER_MAX", "3")
	t.Setenv("WATCHMYMEDIA_WORKER_PATHS", " /mnt/media=/media , D:\\Films=/films,")
	t.Setenv("WATCHMYMEDIA_TRANSCODE_HWACCEL", "software")
	w, err := LoadWorker()
	if err != nil {
		t.Fatal(err)
	}
	if w.Server != "http://192.168.1.10:27587" || w.Key != "correct-horse-battery-staple" || w.KeyFile != keyFile || w.Install != "archive" ||
		w.Name != "Attic PC" || w.Dir != filepath.Join(dir, "work") ||
		w.Max != 3 || w.Health != DefaultWorkerHealth || w.HWAccel != "software" || w.FFmpeg == "" ||
		!slices.Equal(w.Paths, []PathMap{{"/mnt/media", "/media"}, {`D:\Films`, "/films"}}) {
		t.Errorf("worker %+v", w)
	}
	t.Setenv("WATCHMYMEDIA_WORKER_PATHS", "")

	t.Setenv("WATCHMYMEDIA_WORKER_HEALTH", "off")
	t.Setenv("WATCHMYMEDIA_WORKER_NAME", "")
	t.Setenv("WATCHMYMEDIA_WORKER_DIR", "")
	if w, err = LoadWorker(); err != nil || w.Health != "" || w.Name == "" || w.Dir != DefaultWorkerDir("archive") || strings.HasPrefix(w.Dir, os.TempDir()) {
		t.Errorf("defaults: %+v %v", w, err)
	}
	t.Setenv("WATCHMYMEDIA_INSTALL", "docker")
	// The container's folder, as a Windows test machine reads the path.
	data, _ := filepath.Abs("/data")
	if w, err = LoadWorker(); err != nil || w.Dir != data {
		t.Errorf("a container's folder: %q %v", w.Dir, err)
	}
	t.Setenv("WATCHMYMEDIA_INSTALL", "")

	// A shared key in the environment wins over the key file, and is gone
	// from the environment once read.
	t.Setenv("WATCHMYMEDIA_WORKER_KEY", " shared-fleet-key ")
	if w, err = LoadWorker(); err != nil || w.Key != "shared-fleet-key" || w.KeyFile != keyFile {
		t.Errorf("both keys: %+v %v", w, err)
	}
	if v, ok := os.LookupEnv("WATCHMYMEDIA_WORKER_KEY"); ok {
		t.Errorf("the key stayed in the environment: %q", v)
	}

	// The server by its ID and address, as the lines a server gives say.
	t.Setenv("WATCHMYMEDIA_WORKER_SERVER", " 5f0c2a9e-3b7d-4e61-9a8f-2c4d6e8f0a1b,http://192.168.1.10:27587/ ")
	if w, err = LoadWorker(); err != nil || w.ServerID != "5f0c2a9e-3b7d-4e61-9a8f-2c4d6e8f0a1b" || w.Server != "http://192.168.1.10:27587" {
		t.Errorf("the server by ID and address: %q %q %v", w.ServerID, w.Server, err)
	}
	// And its key, which the worker pins before it asks.
	const serverKey = "YW4gZXhhbXBsZSBzZXJ2ZXIga2V5LCAzMiBieXRlcyE"
	t.Setenv("WATCHMYMEDIA_WORKER_SERVER", "5f0c2a9e-3b7d-4e61-9a8f-2c4d6e8f0a1b,http://192.168.1.10:27587,"+serverKey)
	if w, err = LoadWorker(); err != nil || w.ServerKey != serverKey || w.Server != "http://192.168.1.10:27587" {
		t.Errorf("the server by ID, address and key: %q %q %v", w.ServerKey, w.Server, err)
	}
	t.Setenv("WATCHMYMEDIA_WORKER_SERVER", "http://192.168.1.10:27587/")

	for name, env := range map[string][2]string{
		"a key that isn't one":  {"WATCHMYMEDIA_WORKER_SERVER", "5f0c2a9e,http://192.168.1.10:27587,short"},
		"a key and more":        {"WATCHMYMEDIA_WORKER_SERVER", "5f0c2a9e,http://192.168.1.10:27587," + serverKey + ",x"},
		"an empty key":          {"WATCHMYMEDIA_WORKER_SERVER", "5f0c2a9e,http://192.168.1.10:27587,"},
		"a padded key":          {"WATCHMYMEDIA_WORKER_SERVER", "5f0c2a9e,http://192.168.1.10:27587," + serverKey + "="},
		"a server with a path":  {"WATCHMYMEDIA_WORKER_SERVER", "http://192.168.1.10:27587/api"},
		"an ID with no address": {"WATCHMYMEDIA_WORKER_SERVER", "5f0c2a9e-3b7d-4e61-9a8f-2c4d6e8f0a1b,"},
		"an ID with a space":    {"WATCHMYMEDIA_WORKER_SERVER", "5d41 402a,http://192.168.1.10:27587"},
		"a negative limit":      {"WATCHMYMEDIA_WORKER_MAX", "-1"},
		"health off loopback":   {"WATCHMYMEDIA_WORKER_HEALTH", "0.0.0.0:27587"},
		"a long name":           {"WATCHMYMEDIA_WORKER_NAME", strings.Repeat("n", MaxWorkerName+1)},
		"a name with a slash":   {"WATCHMYMEDIA_WORKER_NAME", "rack/node-a"},
		"the name add":          {"WATCHMYMEDIA_WORKER_NAME", "Add"},
		"a name of dots":        {"WATCHMYMEDIA_WORKER_NAME", ".."},
		"an unknown backend":    {"WATCHMYMEDIA_TRANSCODE_HWACCEL", "warp"},
		"a path without a map":  {"WATCHMYMEDIA_WORKER_PATHS", "/mnt/media"},
		"a relative path":       {"WATCHMYMEDIA_WORKER_PATHS", "media=/media"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(env[0], env[1])
			if _, err := LoadWorker(); err == nil {
				t.Errorf("%s=%q was taken", env[0], env[1])
			}
		})
	}

	// With no server it looks for one, and with no key it asks to join,
	// keeping the key it is given in its folder, or in the file named.
	t.Setenv("WATCHMYMEDIA_WORKER_SERVER", "")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_FILE", "")
	t.Setenv("WATCHMYMEDIA_WORKER_DIR", filepath.Join(dir, "work"))
	if w, err = LoadWorker(); err != nil || w.Server != "" || w.Key != "" || w.KeyFile != filepath.Join(dir, "work", "key") {
		t.Errorf("no server or key: %+v %v", w, err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "work", "key"), []byte("wmmw_approved\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w, err = LoadWorker(); err != nil || w.Key != "wmmw_approved" {
		t.Errorf("the key it kept: %q %v", w.Key, err)
	}
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_FILE", filepath.Join(dir, "not-yet"))
	if w, err = LoadWorker(); err != nil || w.Key != "" || w.KeyFile != filepath.Join(dir, "not-yet") {
		t.Errorf("a key file that isn't there yet: %+v %v", w, err)
	}

	// How it was installed: its own variable, else the server's.
	for _, c := range []struct{ worker, server, want string }{
		{"", "", "archive"}, {"", "binary", "archive"}, {"", "docker", "docker"}, {"macos-app", "binary", "macos-app"},
	} {
		t.Setenv("WATCHMYMEDIA_WORKER_INSTALL", c.worker)
		t.Setenv("WATCHMYMEDIA_INSTALL", c.server)
		if w, err = LoadWorker(); err != nil || w.Install != c.want {
			t.Errorf("installed %q, server %q: %q %v", c.worker, c.server, w.Install, err)
		}
	}
}

// An app hands the worker its key over a descriptor it inherits, named by
// WATCHMYMEDIA_WORKER_KEY_FD: read to its end, closed, and taken out of the
// environment, so no process the worker starts has it. The key variable
// still works, but not with it.
func TestWorkerKeyFD(t *testing.T) {
	t.Setenv("WATCHMYMEDIA_WORKER_DIR", t.TempDir())
	// pipe is a descriptor holding key that only ReadKeyFD closes, as an
	// inherited one is: a copy of the pipe's read end, whose own the test
	// closes at once. Given the read end itself, which the test also
	// closed as it ended, a descriptor was closed twice, the second time
	// when its number could be another's: on Windows a runtime thread's
	// event, and the test binary crashed in the scheduler
	// (runtime.wirep(0x0)). Every close the test makes is checked.
	pipe := func(t *testing.T, key string) string {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		fd := dupFD(t, r)
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		go func() {
			_, _ = w.WriteString(key)
			_ = w.Close()
		}()
		return strconv.FormatUint(uint64(fd), 10)
	}
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_FD", pipe(t, "wmw_correct-horse-battery-staple-0123456789ab\n"))
	w, err := LoadWorker()
	if err != nil || w.Key != "wmw_correct-horse-battery-staple-0123456789ab" {
		t.Fatalf("read: %q %v", w.Key, err)
	}
	if _, set := os.LookupEnv("WATCHMYMEDIA_WORKER_KEY_FD"); set {
		t.Error("the variable is still set")
	}
	for name, v := range map[string]string{
		"nothing":       pipe(t, " \n"),
		"too much":      pipe(t, strings.Repeat("k", maxKeyFD+1)),
		"standard in":   "0",
		"not a number":  "three",
		"not open":      "987654",
		"a negative fd": "-1",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("WATCHMYMEDIA_WORKER_KEY_FD", v)
			if w, err := LoadWorker(); err == nil {
				t.Errorf("taken: %q", w.Key)
			}
		})
	}
	t.Setenv("WATCHMYMEDIA_WORKER_KEY", "wmw_correct-horse-battery-staple-0123456789ab")
	both := pipe(t, "wmw_another-key")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_FD", both)
	if _, err := LoadWorker(); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("both: %v", err)
	}
	// Refused before it was read, so it is still the test's to close.
	n, _ := strconv.ParseUint(both, 10, 64)
	if err := os.NewFile(uintptr(n), "worker key").Close(); err != nil {
		t.Errorf("the descriptor LoadWorker refused: %v", err)
	}
}

// An app that can give its child only the standard three descriptors
// hands over the key as the first line of standard input
// (WATCHMYMEDIA_WORKER_KEY_STDIN=1), and keeps the rest of it open: only
// that line is read. An empty line is no key.
func TestWorkerKeyStdin(t *testing.T) {
	t.Setenv("WATCHMYMEDIA_WORKER_DIR", t.TempDir())
	stdin := os.Stdin
	t.Cleanup(func() { os.Stdin = stdin })
	feed := func(t *testing.T, s string) *os.File {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
		go func() { _, _ = w.WriteString(s) }()
		os.Stdin = r
		return r
	}
	r := feed(t, "wmo_correct-horse-battery-staple-0123456789ab\nwhat follows\n")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_STDIN", "1")
	w, err := LoadWorker()
	if err != nil || w.Key != "wmo_correct-horse-battery-staple-0123456789ab" {
		t.Fatalf("read: %q %v", w.Key, err)
	}
	if _, set := os.LookupEnv("WATCHMYMEDIA_WORKER_KEY_STDIN"); set {
		t.Error("the variable is still set")
	}
	rest := make([]byte, 64)
	if n, _ := r.Read(rest); string(rest[:n]) != "what follows\n" {
		t.Errorf("read past the line: %q left", rest[:n])
	}

	feed(t, "\n")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_STDIN", "1")
	if w, err := LoadWorker(); err != nil || w.Key != "" {
		t.Errorf("an empty line: %q %v", w.Key, err)
	}
	feed(t, strings.Repeat("k", maxKeyFD+2)+"\n")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_STDIN", "1")
	if w, err := LoadWorker(); err == nil {
		t.Errorf("too long: %q", w.Key)
	}
	feed(t, "wmo_another\n")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY_STDIN", "1")
	t.Setenv("WATCHMYMEDIA_WORKER_KEY", "wmw_correct-horse-battery-staple-0123456789ab")
	if _, err := LoadWorker(); err == nil || !strings.Contains(err.Error(), "set one of") {
		t.Errorf("both: %v", err)
	}
}
