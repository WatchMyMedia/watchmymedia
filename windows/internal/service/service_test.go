package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateCopiesTheServerAndLeavesTheInstallsOwnFiles(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	write(t, filepath.Join(from, dbFile), "db")
	write(t, filepath.Join(from, dbFile+"-wal"), "wal")
	write(t, filepath.Join(from, "config.yaml"), "port: 27587\n")
	write(t, filepath.Join(from, "artwork", "c-1.jpg"), "jpeg")
	write(t, filepath.Join(from, "transcode", "watchmymedia-sessions", "x.ts"), "scratch")
	write(t, filepath.Join(from, "Logs", "server.log"), "log")
	write(t, filepath.Join(from, "tray-port"), "27600\n")
	write(t, filepath.Join(from, "setup-opened"), "1\n")
	if err := Migrate(from, to); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{dbFile, dbFile + "-wal", "config.yaml", filepath.Join("artwork", "c-1.jpg")} {
		if _, err := os.Stat(filepath.Join(to, kept)); err != nil {
			t.Errorf("%s not copied: %v", kept, err)
		}
	}
	for _, left := range []string{"transcode", "Logs", "tray-port", "setup-opened"} {
		if _, err := os.Stat(filepath.Join(to, left)); err == nil {
			t.Errorf("%s copied; it belongs to the per-user install", left)
		}
	}
	if _, err := os.Stat(filepath.Join(from, dbFile)); err != nil {
		t.Errorf("source changed: %v", err)
	}
}

func TestMigrateNeverMergesTwoServers(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	write(t, filepath.Join(from, dbFile), "per-user")
	write(t, filepath.Join(to, dbFile), "service")
	err := Migrate(from, to)
	if err == nil || !strings.Contains(err.Error(), "already holds") {
		t.Fatalf("Migrate = %v, want a refusal", err)
	}
	if b, _ := os.ReadFile(filepath.Join(to, dbFile)); string(b) != "service" {
		t.Errorf("the service's database was overwritten: %q", b)
	}
}

func TestMigrateNeedsAServer(t *testing.T) {
	if err := Migrate(t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("Migrate from an empty folder succeeded")
	}
}

func TestEnvironmentMatchesTheTraysServer(t *testing.T) {
	env := strings.Join(Environment(`C:\ProgramData\WatchMyMedia`, `C:\Program Files\WatchMyMedia`, 27587), "\n")
	for _, want := range []string{"WATCHMYMEDIA_DATA_DIR=C:\\ProgramData\\WatchMyMedia", "WATCHMYMEDIA_PORT=27587", "WATCHMYMEDIA_INSTALL=windows-app"} {
		if !strings.Contains(env, want) {
			t.Errorf("environment lacks %s:\n%s", want, env)
		}
	}
}
