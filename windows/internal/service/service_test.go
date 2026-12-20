package service

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"watchmymedia/windows/internal/worker"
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

// A step and the tray talk over one pipe: the tray's request, then the
// step's progress as it goes, what it hands back, and the tray's answer.
func TestAStepAndTheTrayTalkOverTheirPipe(t *testing.T) {
	trayEnd, stepEnd := net.Pipe()
	tray, step := NewLink(trayEnd), NewLink(stepEnd)
	go func() {
		_ = tray.Send(Message{Worker: &WorkerPrep{Key: "wmmw_k", MachineID: "0123456789abcdef0123456789abcdef"}})
		for {
			m, err := tray.Receive()
			if err != nil {
				return
			}
			if m.Worker != nil {
				_ = tray.Send(Message{Kept: m.Worker.Key == "wmmw_back"})
			}
		}
	}()
	m, err := step.Receive()
	if err != nil || m.Worker == nil || m.Worker.Key != "wmmw_k" {
		t.Fatalf("the request: %+v %v", m, err)
	}
	tell(step, Progress{Stage: StageMove, Done: []string{StageStop, StageMake}, Bytes: 10, Total: 20})
	if err := step.Send(Message{Worker: &WorkerPrep{Key: "wmmw_back"}}); err != nil {
		t.Fatal(err)
	}
	if m, err = step.Receive(); err != nil || !m.Kept {
		t.Errorf("the tray's answer: %+v %v", m, err)
	}
	step.Close()

	// A step with no tray tells no one, and nothing breaks.
	tell(nil, Progress{Stage: StageMove})
	if _, err := (*Link)(nil).Receive(); err == nil {
		t.Error("a step with no tray received something")
	}
}

// Neither end reads more from the other than a request can be.
func TestALinkReadsNoMoreThanItsCap(t *testing.T) {
	a, b := net.Pipe()
	go func() {
		_, _ = a.Write([]byte(`{"prep": {"port": 1, "x": "`))
		_, _ = a.Write(bytes.Repeat([]byte("x"), maxLink+1))
		a.Close()
	}()
	if _, err := NewLink(b).Receive(); err == nil {
		t.Error("read past the cap")
	}
}

func TestTheWorkerServiceKeepsItsKeyBelowWhatUsersMayRead(t *testing.T) {
	// ProgramData is the system's: Windows' own (KnownFolderPath) there,
	// and the variable where tests run on other systems.
	t.Setenv("ProgramData", filepath.FromSlash("/ProgramData"))
	pd, err := programData()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := WorkerDir()
	if err != nil || dir != filepath.Join(pd, "WatchMyMedia Worker") {
		t.Fatalf("%q %v", dir, err)
	}
	// The key has a folder of its own, below the worker's.
	if key := WorkerKeyFile(dir); filepath.Dir(filepath.Dir(key)) != dir || filepath.Base(key) != "key" {
		t.Errorf("the key is at %s", key)
	}
	if strings.Join(WorkerArgs, " ") != "-no-browser -service worker-run" {
		t.Errorf("%v", WorkerArgs)
	}
	t.Setenv("ProgramData", "")
	if _, err := WorkerDir(); (err == nil) != (runtime.GOOS == "windows") {
		t.Errorf("the folder followed the variable: %v", err)
	}
}

// The worker program's key file and the service's sealed key folder are
// in the same folder, so their names differ whatever their case: Windows
// doesn't tell key from Key, and the program read the folder as its key.
func TestTheProgramsKeyFileIsntTheServicesKeyFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "WatchMyMedia Worker")
	file := ""
	for _, kv := range worker.Environment(nil, filepath.Join(dir, "watchmymedia-server.exe"), dir, "windows-service", false) {
		if v, ok := strings.CutPrefix(kv, "WATCHMYMEDIA_WORKER_KEY_FILE="); ok {
			file = v
		}
	}
	if file == "" {
		file = filepath.Join(dir, "key") // the program's own name for it
	}
	sealed := filepath.Dir(WorkerKeyFile(dir))
	if f, k := strings.ToLower(file), strings.ToLower(sealed); f == k || strings.HasPrefix(f, k+string(filepath.Separator)) {
		t.Fatalf("the program's key file %s is the service's key folder %s", file, sealed)
	}
}

// A step that failed says when in the PC's own words for a date and a
// time, which only the tray knows: the step sends the time itself.
func TestTheReferenceLineSaysWhenAsThePCWordsIt(t *testing.T) {
	at := time.Date(2026, 12, 18, 20, 16, 0, 0, time.Local)
	pc := func(t time.Time) string { return t.Format("02/01/2006 15:04") }
	for _, c := range []struct {
		p    Progress
		want string
	}{
		{Progress{Reference: "StartService, error 1053", At: at}, "Reference: StartService, error 1053 · 18/12/2026 20:16"},
		{Progress{At: at}, "Reference: 18/12/2026 20:16"},
		{Progress{Reference: "error 1072"}, "Reference: error 1072"},
		{Progress{}, ""},
	} {
		if got := c.p.ReferenceLine(pc); got != c.want {
			t.Errorf("%q, not %q", got, c.want)
		}
	}
}
