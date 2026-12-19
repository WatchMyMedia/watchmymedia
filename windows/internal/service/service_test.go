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
	write(t, filepath.Join(from, "role.json"), `{"role":"server"}`)
	write(t, filepath.Join(from, "Worker", "control.json"), "{}")
	if err := Migrate(from, to); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{dbFile, dbFile + "-wal", "config.yaml", filepath.Join("artwork", "c-1.jpg")} {
		if _, err := os.Stat(filepath.Join(to, kept)); err != nil {
			t.Errorf("%s not copied: %v", kept, err)
		}
	}
	for _, left := range []string{"transcode", "Logs", "tray-port", "setup-opened", "role.json", "Worker"} {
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

// A mapped letter becomes the share it stands for, for the folders that
// use it only, and folders on a share need a sign-in, not access.
func TestPrepRewritesMappedLettersAndListsWhatNeedsAccess(t *testing.T) {
	p := Prep{
		Folders: []Folder{
			{Path: `Z:\Movies`, Library: "Movies"},
			{Path: `z:\TV`, Library: "TV"},
			{Path: `ZZ:\odd`, Library: "Odd"},
			{Path: `C:\Users\Sam\Videos\Family`, Library: "Family"},
			{Path: `D:\Recordings`, Library: "Recordings", Write: true},
			{Path: `\\other-nas\Music`, Library: "Concerts"},
		},
		Drives: []Drive{{Drive: "Z:", Remote: `\\media-nas\Media\`}},
	}
	if got := p.Rewrite(`Z:\Movies`); got != `\\media-nas\Media\Movies` {
		t.Fatalf("rewrite %q", got)
	}
	if got := p.Rewrite(`z:\TV`); got != `\\media-nas\Media\TV` {
		t.Fatalf("rewrite %q", got)
	}
	if got := p.Rewrite(`C:\Users`); got != `C:\Users` {
		t.Fatalf("rewrite %q", got)
	}
	local := p.Local()
	var paths []string
	for _, f := range local {
		paths = append(paths, f.Path)
	}
	if strings.Join(paths, "|") != `ZZ:\odd|C:\Users\Sam\Videos\Family|D:\Recordings` || !local[2].Write {
		t.Fatalf("local %+v", local)
	}
	if got := strings.Join(p.Hosts(), ","); got != "media-nas,other-nas" {
		t.Fatalf("hosts %q", got)
	}
}

func TestWords(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{AccessLabel([]string{`C:\Users\Sam\Videos\Family`}), "Give access to the Family folder…"},
		{AccessLabel([]string{`C:\a`, `C:\b`, `D:\c`}), "Give access to 3 folders…"},
		{AccessLabel(nil), ""},
		{DriveLetter(`z:\Movies`), "Z:"},
		{DriveLetter(`\\media-nas\Movies`), ""},
		{DriveLetter(`Z:`), "Z:"},
		{GB(1503238553), "1.4 GB"},
		{GB(1 << 20), "less than 0.1 GB"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// Switching back leaves what only the service can use: its sealed share
// sign-ins, its port and drive map, its logs and scratch space.
func TestMigrateBackLeavesTheServicesOwnFiles(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	write(t, filepath.Join(from, dbFile), "db")
	write(t, filepath.Join(from, "artwork", "c-1.jpg"), "jpeg")
	write(t, filepath.Join(from, "share-sign-ins", "sign-ins.json"), "sealed")
	write(t, filepath.Join(from, "service-port"), "27600\n")
	write(t, filepath.Join(from, "drive-map.json"), "[]")
	write(t, filepath.Join(from, "Logs", "server.log"), "log")
	var copied int64
	if err := MigrateBack(from, to, func(n int64) { copied += n }); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{dbFile, filepath.Join("artwork", "c-1.jpg")} {
		if _, err := os.Stat(filepath.Join(to, kept)); err != nil {
			t.Errorf("%s not copied: %v", kept, err)
		}
	}
	for _, left := range []string{"share-sign-ins", "service-port", "drive-map.json", "Logs"} {
		if _, err := os.Stat(filepath.Join(to, left)); err == nil {
			t.Errorf("%s copied", left)
		}
	}
	if copied != int64(len("db")+len("jpeg")) {
		t.Errorf("counted %d bytes", copied)
	}
	if err := MigrateBack(from, to, nil); err == nil {
		t.Error("copied over a server")
	}
}

func TestProgressRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress.json")
	if p := ReadProgress(path); p.Stage != "" || p.Finished {
		t.Fatalf("no file: %+v", p)
	}
	WriteProgress(path, Progress{Stage: StageMove, Done: []string{StageStop, StageMake}, Bytes: 10, Total: 20})
	if p := ReadProgress(path); p.Stage != StageMove || len(p.Done) != 2 || p.Bytes != 10 {
		t.Fatalf("read %+v", p)
	}
}

func TestTheWorkerServiceKeepsItsKeyBelowWhatUsersMayRead(t *testing.T) {
	t.Setenv("ProgramData", filepath.FromSlash("/ProgramData"))
	dir, err := WorkerDir()
	if err != nil || dir != filepath.Join(filepath.FromSlash("/ProgramData"), "WatchMyMedia Worker") {
		t.Fatalf("%q %v", dir, err)
	}
	// The PC's users may read the files at the folder's top, not below.
	if key := WorkerKeyFile(dir); filepath.Dir(filepath.Dir(key)) != dir || filepath.Base(key) != "key" {
		t.Errorf("the key is at %s", key)
	}
	if strings.Join(WorkerArgs, " ") != "-no-browser -service worker-run" {
		t.Errorf("%v", WorkerArgs)
	}
	t.Setenv("ProgramData", "")
	if _, err := WorkerDir(); err == nil {
		t.Error("no ProgramData, but a folder")
	}
}
