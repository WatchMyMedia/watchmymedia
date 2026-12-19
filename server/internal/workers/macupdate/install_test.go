//go:build unix

package macupdate

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMac stands in for the Mac: it "mounts" an image by reading the app's
// version from it, and records each step.
type fakeMac struct {
	mu    sync.Mutex
	steps []string
	// fail makes the step of that name fail with that code.
	fail map[string]string
}

func (m *fakeMac) step(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.steps = append(m.steps, name)
	if code := m.fail[name]; code != "" {
		return fail(code, "%s failed", name)
	}
	return nil
}

func (m *fakeMac) did() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.steps...)
}

func (m *fakeMac) Writable(app, dir string) error { return m.step("writable") }

func (m *fakeMac) Stage(_ context.Context, dmg, mnt, dest string) error {
	if err := m.step("stage"); err != nil {
		return err
	}
	b, err := os.ReadFile(dmg)
	if err != nil {
		return err
	}
	// The image's "app" says its version.
	if err := os.MkdirAll(filepath.Join(dest, "Contents"), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dest, "Contents", "version"), b[:strings.IndexByte(string(b), '\n')], 0o600)
}

func (m *fakeMac) Own(path, app string) error { return m.step("own") }

func (m *fakeMac) Check(_ context.Context, path string, _ Trust, version string) error {
	if err := m.step("check"); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(path, "Contents", "version"))
	if err != nil || string(b) != version {
		return fail(CodeNotSigned, "the app is %q, not %s", b, version)
	}
	return nil
}

func (m *fakeMac) Swap(staged, app string) error {
	if err := m.step("swap"); err != nil {
		return err
	}
	tmp := app + ".swap"
	return errors.Join(os.Rename(app, tmp), os.Rename(staged, app), os.Rename(tmp, staged))
}

func (m *fakeMac) OS() string { return "27.3" }

// testInstall is an installer of fs's releases into a throwaway app,
// on a clock the test moves.
type testInstall struct {
	in    *Installer
	mac   *fakeMac
	fs    *feedServer
	now   time.Time
	told  []Progress
	mu    sync.Mutex
	app   string
	plays chan struct{} // closed once the worker's plays are over
}

func newTestInstall(t *testing.T) *testInstall {
	t.Helper()
	fs := newFeedServer(t)
	root := t.TempDir()
	app := filepath.Join(root, "Applications", "WatchMyMedia.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "version"), []byte("3.3.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	ti := &testInstall{mac: &fakeMac{fail: map[string]string{}}, fs: fs, app: app,
		now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), plays: make(chan struct{})}
	close(ti.plays)
	ti.in = &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
		Trust: Trust{Key: fs.public(), Identifier: "media.watchmy.WatchMyMedia", App: "x", Helper: "y"},
		Fetch: fs.fetcher(), Sys: ti.mac, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:      func() time.Time { ti.mu.Lock(); defer ti.mu.Unlock(); return ti.now },
		Progress: func(p Progress) { ti.mu.Lock(); ti.told = append(ti.told, p); ti.mu.Unlock() }}
	return ti
}

// image is a release's image: its app's version, then noise.
func image(version string) []byte {
	b := make([]byte, 4096)
	_, _ = rand.Read(b)
	return append([]byte(version+"\n"), b...)
}

func (ti *testInstall) later(d time.Duration) {
	ti.mu.Lock()
	ti.now = ti.now.Add(d)
	ti.mu.Unlock()
}

func (ti *testInstall) states() []string {
	ti.mu.Lock()
	defer ti.mu.Unlock()
	var s []string
	for _, p := range ti.told {
		s = append(s, p.State+":"+p.Error)
	}
	return s
}

func (ti *testInstall) installed() string {
	b, _ := os.ReadFile(filepath.Join(ti.app, "Contents", "version"))
	return string(b)
}

// quiesce waits for the worker's plays, as the daemon's does.
func (ti *testInstall) quiesce(ctx context.Context) (func(), error) {
	select {
	case <-ti.plays:
		return func() {}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestInstallChecksBeforeItSwaps(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if got := ti.mac.did(); !slices.Equal(got, []string{"writable", "stage", "own", "check", "swap"}) {
		t.Errorf("steps %v", got)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
	want := []string{"downloading:", "installing:", "waiting_for_plays:", "installing:"}
	if got := ti.states(); !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
	// The old app, the staged copy and the download are gone.
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	for _, name := range []string{"stage", "mount", "WatchMyMedia-3.3.1.dmg", "WatchMyMedia-3.3.1.dmg.part"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", name, err)
		}
	}
	if r := loadRecord(dir); r.Tries != 0 || r.Verified != nil {
		t.Errorf("record after a success: %+v", r)
	}
	// And down again, to a server that went back.
	ti.in.Running = "3.3.1"
	ti.fs.add(release{version: "3.3.0", body: image("3.3.0")})
	if err := ti.in.Install(context.Background(), "3.3.0", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q after going down", ti.installed())
	}
}

// Asked for, or running, in a release's tag form (v3.3.1) or the bare one,
// the installer finds the bare version in the feed and the app, keeps it,
// and tells it bare.
func TestEitherFormOfAVersion(t *testing.T) {
	for _, tc := range []struct{ asked, running string }{
		{"v3.3.1", "v3.3.0"}, {"v3.3.1", "3.3.0"}, {"3.3.1", "v3.3.0"},
	} {
		ti := newTestInstall(t)
		ti.in.Running = tc.running
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		if err := ti.in.Install(context.Background(), tc.asked, ti.quiesce); err != nil {
			t.Fatalf("%s running %s: %v", tc.asked, tc.running, err)
		}
		if ti.installed() != "3.3.1" {
			t.Errorf("%s running %s: installed %q", tc.asked, tc.running, ti.installed())
		}
		for _, p := range ti.told {
			if p.Version != "3.3.1" {
				t.Errorf("%s running %s: told %+v", tc.asked, tc.running, p)
			}
		}
	}
	// The version running, in the other form, is no update.
	for _, tc := range []struct{ asked, running string }{{"v3.3.0", "3.3.0"}, {"3.3.0", "v3.3.0"}} {
		ti := newTestInstall(t)
		ti.in.Running = tc.running
		if err := ti.in.Install(context.Background(), tc.asked, ti.quiesce); !errors.Is(err, ErrSame) {
			t.Errorf("%s running %s: %v", tc.asked, tc.running, err)
		}
		if n := ti.fs.count("/mac/appcast.xml"); n != 0 {
			t.Errorf("%s running %s: the feed was fetched", tc.asked, tc.running)
		}
	}
	// A download checked when asked for bare is used again when asked for
	// with a v.
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["swap"] = CodeFailed
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err == nil {
		t.Fatal("the swap was to fail")
	}
	delete(ti.mac.fail, "swap")
	ti.later(time.Hour + time.Minute)
	if err := ti.in.Install(context.Background(), "v3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 1 {
		t.Errorf("the image was fetched %d times", n)
	}
}

func TestRefusedBeforeAnythingIsFetched(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.2.9", body: image("3.2.9")})
	for _, v := range []string{"3.2.9", "3.3.0", "latest", "3.3.1;rm"} {
		if err := ti.in.Install(context.Background(), v, ti.quiesce); err == nil {
			t.Errorf("%s installed", v)
		}
	}
	if n := ti.fs.count("/mac/appcast.xml"); n != 0 {
		t.Errorf("the feed was fetched %d times", n)
	}
	ti.in.Trust = Trust{}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); !errors.Is(err, ErrNoInstaller) {
		t.Errorf("without a key: %v", err)
	}
	if got := ti.states(); !slices.Equal(got, []string{"failed:no_installer"}) {
		t.Errorf("told %v", got)
	}
}

func TestAWrongSignatureIsRefusedAndBacksOff(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1"), sig: make([]byte, 64)})
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeSignature {
		t.Fatalf("a wrong signature: %v", err)
	}
	if got := ti.mac.did(); slices.Contains(got, "stage") {
		t.Errorf("an image with a wrong signature was mounted: %v", got)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if entries, _ := os.ReadDir(dir); slices.ContainsFunc(entries, func(e os.DirEntry) bool { return strings.Contains(e.Name(), ".dmg") }) {
		t.Errorf("the refused download stays: %v", entries)
	}
	// Tried again at once: refused without fetching anything.
	feeds := ti.fs.count("/mac/appcast.xml")
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); !errors.Is(err, ErrNotYet) {
		t.Fatalf("at once: %v", err)
	}
	ti.later(59 * time.Minute)
	if err := ti.in.Install(ctx, "3.3.2", ti.quiesce); !errors.Is(err, ErrNotYet) {
		t.Fatalf("another version, before the hour: %v", err)
	}
	if n := ti.fs.count("/mac/appcast.xml"); n != feeds {
		t.Errorf("the feed was fetched %d more times while backing off", n-feeds)
	}
	told := ti.states()
	if got := told[len(told)-1]; got != "failed:signature" {
		t.Errorf("told %v", told)
	}
	ti.later(time.Minute)
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeSignature {
		t.Fatalf("after an hour: %v", err)
	}
	if n := ti.fs.count("/mac/appcast.xml"); n != feeds+1 {
		t.Errorf("after an hour the feed was fetched %d times, want once", n-feeds)
	}
	if next := ti.in.NextTry(); !next.Equal(ti.now.Add(2 * time.Hour)) {
		t.Errorf("after two failures the next try is at %s, want two hours on", next)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q", ti.installed())
	}
}

func TestAVerifiedDownloadIsUsedAgain(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check"] = CodeNotSigned
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeNotSigned {
		t.Fatalf("first try: %v", err)
	}
	ti.later(time.Hour)
	delete(ti.mac.fail, "check")
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Fatalf("second try: %v", err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 1 {
		t.Errorf("the image was fetched %d times", n)
	}
	if n := ti.fs.count("/mac/appcast.xml"); n != 1 {
		t.Errorf("the feed was fetched %d times", n)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
}

func TestADownloadChangedSinceItWasCheckedIsFetchedAgain(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check"] = CodeNotSigned
	ctx := context.Background()
	_ = ti.in.Install(ctx, "3.3.1", ti.quiesce)
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	path := dmgPath(dir, "3.3.1")
	b, _ := os.ReadFile(path)
	b[len(b)-1] ^= 1
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	ti.later(time.Hour)
	delete(ti.mac.fail, "check")
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 2 {
		t.Errorf("the image was fetched %d times, want twice", n)
	}
}

func TestAnAppOfAnotherVersionIsRefused(t *testing.T) {
	ti := newTestInstall(t)
	// The feed's 3.3.1 is a genuine, signed image of 3.3.5.
	ti.fs.add(release{version: "3.3.1", body: image("3.3.5")})
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); CodeOf(err) != CodeNotSigned {
		t.Fatalf("%v", err)
	}
	if slices.Contains(ti.mac.did(), "swap") || ti.installed() != "3.3.0" {
		t.Errorf("swapped in: %v %s", ti.mac.did(), ti.installed())
	}
}

func TestAPlayRunningAtSwapTimePutsTheInstallOff(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.plays = make(chan struct{}) // a play that doesn't end
	ctx := t.Context()
	// Ceiling is half an hour: a quiesce that ends early stands in for it.
	quiesce := func(ctx context.Context) (func(), error) {
		if dl, ok := ctx.Deadline(); !ok || time.Until(dl) < Ceiling-time.Minute {
			t.Errorf("the drain may take %v, want the ceiling", time.Until(dl))
		}
		return nil, context.DeadlineExceeded
	}
	if err := ti.in.Install(ctx, "3.3.1", quiesce); CodeOf(err) != CodePlays {
		t.Fatalf("%v", err)
	}
	if slices.Contains(ti.mac.did(), "swap") || ti.installed() != "3.3.0" {
		t.Errorf("swapped in with a play running: %v %s", ti.mac.did(), ti.installed())
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if _, err := os.Lstat(filepath.Join(dir, "stage")); !os.IsNotExist(err) {
		t.Errorf("the staged copy stays: %v", err)
	}
	if got := ti.states(); got[len(got)-1] != "failed:plays" || !slices.Contains(got, "waiting_for_plays:") {
		t.Errorf("told %v", got)
	}
	// The download is kept for the next try.
	if r := loadRecord(dir); r.Verified == nil {
		t.Error("the checked download was forgotten")
	}
}

func TestASwapThatFailsStartsTheWorkerAgain(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["swap"] = CodeNotWritable
	resumed := false
	quiesce := func(context.Context) (func(), error) { return func() { resumed = true }, nil }
	if err := ti.in.Install(context.Background(), "3.3.1", quiesce); CodeOf(err) != CodeNotWritable {
		t.Fatalf("%v", err)
	}
	if !resumed {
		t.Error("the worker was left stopped")
	}
}

func TestAFolderOthersCouldWriteIsNotUsed(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	// The private folder, left open to everyone, with what another
	// account put there: a record that says not to try for a week, and a
	// "checked" download.
	if err := os.Mkdir(ti.in.Dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ti.in.Dir, 0o777); err != nil {
		t.Fatal(err)
	}
	planted := Record{NextTry: ti.now.Add(7 * 24 * time.Hour), Verified: &Verified{Version: "3.3.1", Length: 5}}
	if err := planted.save(ti.in.Dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dmgPath(ti.in.Dir, "3.3.1"), []byte("evil!"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(ti.in.Dir)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder is %v, %v", fi.Mode(), err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 1 {
		t.Errorf("the image was fetched %d times", n)
	}

	// A folder above it that others can write is refused outright.
	open := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	ti.in.Dir = filepath.Join(open, "update")
	if err := ti.in.Install(context.Background(), "3.3.2", ti.quiesce); err == nil || !strings.Contains(err.Error(), "lets others write") {
		t.Errorf("under a folder others can write: %v", err)
	}
	// The sticky bit keeps others to their own entries, as in /tmp.
	if err := os.Chmod(open, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if _, err := Private(ti.in.Dir); err != nil {
		t.Errorf("under a sticky folder: %v", err)
	}
}

func TestLinksPlantedWhereItWritesAreNotFollowed(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	dir, err := Private(ti.in.Dir)
	if err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.MkdirAll(filepath.Join(victim, "WatchMyMedia.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(victim, "file")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stage", "mount", "WatchMyMedia-3.3.1.dmg", "WatchMyMedia-3.3.1.dmg.part", "record.json.tmp"} {
		to := victim
		if strings.Contains(name, ".") {
			to = target
		}
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "keep" {
		t.Errorf("the link's target was written: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(victim, "WatchMyMedia.app")); err != nil {
		t.Errorf("the link's folder was emptied: %v", err)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
}

func TestOneInstallAtATime(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.plays = make(chan struct{})
	ctx := t.Context()
	done := make(chan error, 1)
	go func() { done <- ti.in.Install(ctx, "3.3.1", ti.quiesce) }()
	for !slices.Contains(ti.states(), "waiting_for_plays:") {
		select {
		case err := <-done:
			t.Fatalf("finished before waiting for the plays: %v %v", err, ti.states())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); !errors.Is(err, ErrBusy) {
		t.Errorf("a second install at once: %v", err)
	}
	close(ti.plays)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
