//go:build unix

package macupdate

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fakeMac stands in for the Mac: it "mounts" an image by reading the app's
// version from it, and records each step.
type fakeMac struct {
	mu    sync.Mutex
	steps []string
	// fail makes the step of that name fail with that code; failAt only
	// its n'th time, counted from 1.
	fail   map[string]string
	failAt map[string]int
	// detail is the detail of the step's failure.
	detail map[string]string
	app    string // the installed app, whose check is "check-app"
}

func (m *fakeMac) step(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.steps = append(m.steps, name)
	if code := m.fail[name]; code != "" {
		if n := m.failAt[name]; n == 0 || n == m.count(name) {
			return &Error{Code: code, Detail: m.detail[name], Err: fmt.Errorf("%s failed", name)}
		}
	}
	return nil
}

// count is how many times name was done; m.mu is held.
func (m *fakeMac) count(name string) int {
	n := 0
	for _, s := range m.steps {
		if s == name {
			n++
		}
	}
	return n
}

// times is how many times name was done.
func (m *fakeMac) times(name string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.count(name)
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
	name := "check"
	if path == m.app {
		name = "check-app"
	}
	if err := m.step(name); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(path, "Contents", "version"))
	if err != nil || string(b) != version {
		return fail(CodeNotSigned, "the app is %q, not %s", b, version)
	}
	return nil
}

func (m *fakeMac) Sync(string) error { return m.step("sync") }

// Swap swaps through the folders held, as RENAME_SWAP does: the staging
// folder is renamed to the kept one before the swap.
func (m *fakeMac) Swap(from *os.File, name string, to *os.File, toName string) error {
	if err := m.step("swap"); err != nil {
		return err
	}
	f, a := int(from.Fd()), int(to.Fd())
	tmp := toName + ".swap"
	return errors.Join(unix.Renameat(a, toName, a, tmp), unix.Renameat(f, name, a, toName), unix.Renameat(a, tmp, f, name))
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
	ti := &testInstall{mac: &fakeMac{fail: map[string]string{}, failAt: map[string]int{}, detail: map[string]string{}, app: app}, fs: fs, app: app,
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
	// Checked once staged, again after the wait, and once in place.
	if got := ti.mac.did(); !slices.Equal(got, []string{"writable", "stage", "own", "check", "check", "sync", "swap", "check-app"}) {
		t.Errorf("steps %v", got)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
	want := []string{"downloading:", "installing:", "waiting_for_plays:", "installing:"}
	if got := ti.states(); !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
	// The staged copy and the download are gone, and the old app is kept
	// until the new one's first start.
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if b, err := os.ReadFile(filepath.Join(dir, keptName, AppName, "Contents", "version")); err != nil || string(b) != "3.3.0" {
		t.Errorf("kept %q %v", b, err)
	}
	for _, name := range []string{"stage", "mount", "WatchMyMedia-3.3.1.dmg", "WatchMyMedia-3.3.1.dmg.part"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", name, err)
		}
	}
	if r := loadRecord(dir); len(r.Tries) != 0 || r.Verified != nil || len(r.Installed) != 1 || r.Installed[0].Version != "3.3.1" {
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

// A failure puts that version off, an hour doubling to a day; another
// version, never tried, is tried at once, and each is told its own.
func TestAWrongSignatureIsRefusedAndBacksOff(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1"), sig: make([]byte, 64)})
	ctx := context.Background()
	start := ti.now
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
	if n := ti.fs.count("/mac/appcast.xml"); n != feeds {
		t.Errorf("the feed was fetched %d more times while backing off", n-feeds)
	}
	if got := ti.told[len(ti.told)-1]; got.Version != "3.3.1" || got.State != StateFailed || got.Error != CodeSignature || got.RetryAt == nil || !got.RetryAt.Equal(start.Add(time.Hour)) {
		t.Errorf("told %+v", got)
	}
	// Another version, never tried, is tried at once, and fails on its own.
	ti.later(59 * time.Minute)
	if err := ti.in.Install(ctx, "3.3.2", ti.quiesce); CodeOf(err) != CodeNotOut {
		t.Fatalf("another version, before the hour: %v", err)
	}
	if got := ti.told[len(ti.told)-1]; got.Version != "3.3.2" || got.Error != CodeNotOut || !got.RetryAt.Equal(ti.now.Add(time.Hour)) {
		t.Errorf("3.3.2 told %+v", got)
	}
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); !errors.Is(err, ErrNotYet) {
		t.Fatalf("3.3.1 before its hour: %v", err)
	}
	if got := ti.told[len(ti.told)-1]; got.Version != "3.3.1" || got.Error != CodeSignature || !got.RetryAt.Equal(start.Add(time.Hour)) {
		t.Errorf("3.3.1 told %+v, its own failure", got)
	}
	ti.later(time.Minute)
	feeds = ti.fs.count("/mac/appcast.xml")
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeSignature {
		t.Fatalf("after an hour: %v", err)
	}
	if n := ti.fs.count("/mac/appcast.xml"); n != feeds+1 {
		t.Errorf("after an hour the feed was fetched %d times, want once", n-feeds)
	}
	if next := ti.in.NextTry("3.3.1"); !next.Equal(ti.now.Add(2 * time.Hour)) {
		t.Errorf("after two failures the next try is at %s, want two hours on", next)
	}
	if next := ti.in.NextTry("3.3.2"); !next.Equal(start.Add(59*time.Minute + time.Hour)) {
		t.Errorf("3.3.2's next try moved to %s", next)
	}
	if next := ti.in.NextTry("3.3.3"); !next.IsZero() {
		t.Errorf("3.3.3, never tried, waits until %s", next)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q", ti.installed())
	}
}

func TestAVerifiedDownloadIsUsedAgain(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["swap"] = CodeFailed
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeFailed {
		t.Fatalf("first try: %v", err)
	}
	ti.later(time.Hour)
	delete(ti.mac.fail, "swap")
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Fatalf("second try: %v", err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 1 {
		t.Errorf("the image was fetched %d times", n)
	}
	// The feed is read each time: it must still list what was kept.
	if n := ti.fs.count("/mac/appcast.xml"); n != 2 {
		t.Errorf("the feed was fetched %d times", n)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
}

func TestADownloadChangedSinceItWasCheckedIsFetchedAgain(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["swap"] = CodeFailed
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
	delete(ti.mac.fail, "swap")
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
	planted := Record{Tries: []Try{{Version: "3.3.1", Tries: 9, Code: CodeFailed, NextTry: ti.now.Add(23 * time.Hour)}},
		Verified: &Verified{Version: "3.3.1", Length: 5}}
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
	// A second install that waited for the first would wait for its
	// plays too: given a minute, it fails rather than hangs.
	second := make(chan error, 1)
	go func() { second <- ti.in.Install(ctx, "3.3.1", ti.quiesce) }()
	select {
	case err := <-second:
		if !errors.Is(err, ErrBusy) {
			t.Errorf("a second install at once: %v", err)
		}
	case <-time.After(time.Minute):
		t.Error("a second install at once waited for the first")
	}
	close(ti.plays)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// The staged copy waits up to Ceiling for the plays. What happens to it
// meanwhile (another copy put in its place, or its files changed) is
// found by looking again before the swap, and nothing is swapped in.
func TestTheStagedCopyIsCheckedAgainAfterTheWait(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, stage string)
	}{
		{"another copy in its place", func(t *testing.T, stage string) {
			if err := os.Rename(filepath.Join(stage, AppName), filepath.Join(filepath.Dir(stage), "aside")); err != nil {
				t.Fatal(err)
			}
			writeVersion(t, filepath.Join(stage, AppName), "3.3.1")
		}},
		{"another staging folder", func(t *testing.T, stage string) {
			if err := os.Rename(stage, stage+"-aside"); err != nil {
				t.Fatal(err)
			}
			writeVersion(t, filepath.Join(stage, AppName), "3.3.1")
		}},
		{"its files changed", func(t *testing.T, stage string) {
			writeVersion(t, filepath.Join(stage, AppName), "3.3.9")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ti := newTestInstall(t)
			ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
			resumed := false
			quiesce := func(context.Context) (func(), error) {
				dir, _ := filepath.EvalSymlinks(ti.in.Dir)
				tc.change(t, filepath.Join(dir, stageName))
				return func() { resumed = true }, nil
			}
			if err := ti.in.Install(context.Background(), "3.3.1", quiesce); CodeOf(err) != CodeNotSigned {
				t.Fatalf("%v", err)
			}
			if slices.Contains(ti.mac.did(), "swap") || ti.installed() != "3.3.0" {
				t.Errorf("swapped in: %v %s", ti.mac.did(), ti.installed())
			}
			if !resumed {
				t.Error("the worker was left stopped")
			}
		})
	}
}

func writeVersion(t *testing.T, app, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "version"), []byte(version), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The new app is checked once in place too; when that fails, the old one
// is put back, and when it can't be, the old app is kept in the staging
// folder rather than removed.
func TestTheNewAppIsCheckedInPlace(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.mac.detail["check-app"] = DetailLaunchConstraint
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeNotSigned || DetailOf(err) != DetailLaunchConstraint {
		t.Fatalf("%v (detail %q)", err, DetailOf(err))
	}
	if got := ti.mac.did(); !slices.Equal(got[len(got)-3:], []string{"swap", "check-app", "swap"}) {
		t.Errorf("steps %v", got)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q: the old app wasn't put back", ti.installed())
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if _, err := os.Lstat(filepath.Join(dir, stageName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the new app that was put back out stays: %v", err)
	}
	// A program started from the new app while it was in place stops at
	// its check; the old one's goes on.
	started := *ti.in
	started.Running = "3.3.1"
	if err := started.Confirm(ctx); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("a start of the app that failed in place: %v", err)
	}
	if err := ti.in.Confirm(ctx); err != nil {
		t.Errorf("a start of the old app: %v", err)
	}

	// The swap back fails too: the old app is kept, where nothing sweeps
	// it, and the record says so.
	ti = newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.mac.detail["check-app"] = DetailLaunchConstraint
	ti.mac.fail["swap"] = CodeFailed
	ti.mac.failAt["swap"] = 2
	err := ti.in.Install(ctx, "3.3.1", ti.quiesce)
	if CodeOf(err) != CodeNotSigned || DetailOf(err) != DetailLaunchConstraint || !errors.Is(err, errStuck) {
		t.Fatalf("%v (detail %q)", err, DetailOf(err))
	}
	dir, _ = filepath.EvalSymlinks(ti.in.Dir)
	if b, err := os.ReadFile(filepath.Join(dir, keptName, AppName, "Contents", "version")); err != nil || string(b) != "3.3.0" {
		t.Errorf("the old app: %q %v", b, err)
	}
	if k := loadRecord(dir).Kept; k == nil || !k.Failed || k.Version != "3.3.1" || k.From != "3.3.0" {
		t.Errorf("kept %+v", k)
	}
}

// The old app a failed swap back left out of place is put back by the next
// try, before anything else, and never removed with a staging folder.
func TestTheOldAppAFailedSwapBackLeftIsPutBackNext(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.mac.fail["swap"] = CodeFailed
	ti.mac.failAt["swap"] = 2
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); !errors.Is(err, errStuck) {
		t.Fatalf("%v", err)
	}
	if ti.installed() != "3.3.1" {
		t.Fatalf("installed %q", ti.installed())
	}
	// The old program still runs (the daemon tries again), and this try
	// fails while staging.
	ti.later(2 * time.Hour)
	delete(ti.mac.fail, "swap")
	ti.mac.fail["stage"] = CodeFailed
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); CodeOf(err) != CodeFailed {
		t.Errorf("%v", err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q: the old app wasn't put back", ti.installed())
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if r := loadRecord(dir); r.Kept != nil || r.try("3.3.1") == nil || r.try("3.3.1").Tries != 2 {
		t.Errorf("record %+v", r)
	}
	// Or the new program starts: its app is checked, fails again, and the
	// old one goes back with no second failure.
	ti = newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.mac.fail["swap"] = CodeFailed
	ti.mac.failAt["swap"] = 2
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); !errors.Is(err, errStuck) {
		t.Fatalf("%v", err)
	}
	delete(ti.mac.fail, "swap")
	ti.in.Running = "3.3.1"
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("%v", err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q", ti.installed())
	}
	dir, _ = filepath.EvalSymlinks(ti.in.Dir)
	if r := loadRecord(dir); r.Kept != nil || r.try("3.3.1").Tries != 1 {
		t.Errorf("record %+v", r)
	}
}

// Everything is written to the disk before the swap.
func TestTheNewAppIsWrittenOutBeforeTheSwap(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["sync"] = CodeFailed
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); CodeOf(err) != CodeFailed {
		t.Fatalf("%v", err)
	}
	if slices.Contains(ti.mac.did(), "swap") {
		t.Errorf("swapped though it couldn't be written out: %v", ti.mac.did())
	}
}

// The feed lists the newest ten releases of each channel. A version older
// than all of its channel's is told as not out, too old; one among them is
// installed, up or down, a beta from the beta channel.
func TestTheFeedHoldsTheNewestTenOfEachChannel(t *testing.T) {
	ti := newTestInstall(t)
	ti.in.Running = "3.4.9"
	for i := range 10 {
		ti.fs.add(release{version: fmt.Sprintf("3.4.%d", i), body: image(fmt.Sprintf("3.4.%d", i))})
		ti.fs.add(release{version: fmt.Sprintf("3.5.0-beta.%d", i+1), body: image(fmt.Sprintf("3.5.0-beta.%d", i+1))})
	}
	ctx := context.Background()
	for _, tc := range []struct {
		version, code, detail string
	}{
		{"3.3.9", CodeNotOut, DetailTooOld},
		{"3.3.0", CodeNotOut, DetailTooOld},
		{"3.5.0-alpha.3", CodeNotOut, DetailTooOld},
		{"3.4.10", CodeNotOut, ""},
		{"3.5.0-beta.11", CodeNotOut, ""},
		{"3.4.5", "", ""},
		{"3.5.0-beta.3", "", ""},
		{"3.4.0", "", ""},
	} {
		ti.later(25 * time.Hour) // the limit on installs apart
		err := ti.in.Install(ctx, tc.version, ti.quiesce)
		if (tc.code == "") != (err == nil) || err != nil && (CodeOf(err) != tc.code || DetailOf(err) != tc.detail) {
			t.Errorf("%s: %v (%s, %s)", tc.version, err, CodeOf(err), DetailOf(err))
			continue
		}
		last := ti.told[len(ti.told)-1]
		if tc.code != "" && (last.Error != tc.code || last.Detail != tc.detail) {
			t.Errorf("%s told %+v", tc.version, last)
		}
		if tc.code == "" {
			if ti.installed() != tc.version {
				t.Errorf("%s: installed %s", tc.version, ti.installed())
			}
			ti.in.Running = tc.version
		}
	}
}

// A download checked before is used again only while the feed lists the
// same release: one taken down isn't installed, and one published again
// is fetched again. An image whose app can't be installed is fetched
// again at the next try.
func TestAKeptDownloadFollowsTheFeed(t *testing.T) {
	ctx := context.Background()
	t.Run("taken down", func(t *testing.T) {
		ti := newTestInstall(t)
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		ti.mac.fail["swap"] = CodeFailed
		if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeFailed {
			t.Fatal(err)
		}
		delete(ti.mac.fail, "swap")
		ti.fs.mu.Lock()
		ti.fs.releases = nil
		ti.fs.mu.Unlock()
		ti.later(2 * time.Hour)
		if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeNotOut {
			t.Errorf("%v (installed %s)", err, ti.installed())
		}
		dir, _ := filepath.EvalSymlinks(ti.in.Dir)
		if _, err := os.Lstat(dmgPath(dir, "3.3.1")); err != nil {
			t.Logf("kept until another is downloaded: %v", err)
		}
	})
	t.Run("published again", func(t *testing.T) {
		ti := newTestInstall(t)
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		ti.mac.fail["swap"] = CodeFailed
		if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeFailed {
			t.Fatal(err)
		}
		delete(ti.mac.fail, "swap")
		ti.fs.mu.Lock()
		ti.fs.releases = nil
		ti.fs.mu.Unlock()
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		ti.later(2 * time.Hour)
		if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
			t.Fatal(err)
		}
		if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 2 {
			t.Errorf("fetched %d times", n)
		}
	})
	t.Run("its app can't be installed", func(t *testing.T) {
		ti := newTestInstall(t)
		// Genuine and signed, and holding 3.3.5's app.
		ti.fs.add(release{version: "3.3.1", body: image("3.3.5")})
		if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeNotSigned {
			t.Fatal(err)
		}
		dir, _ := filepath.EvalSymlinks(ti.in.Dir)
		if r := loadRecord(dir); r.Verified != nil {
			t.Errorf("kept: %+v", r.Verified)
		}
		if _, err := os.Lstat(dmgPath(dir, "3.3.1")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the image stays: %v", err)
		}
		ti.fs.mu.Lock()
		ti.fs.releases = nil
		ti.fs.mu.Unlock()
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		ti.later(time.Hour)
		if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
			t.Fatal(err)
		}
	})
}

// Only one download is kept: another version's goes when one is fetched.
func TestOnlyOneDownloadIsKept(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	ti.mac.fail["swap"] = CodeFailed
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeFailed {
		t.Fatal(err)
	}
	if err := ti.in.Install(ctx, "3.3.2", ti.quiesce); CodeOf(err) != CodeFailed {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if _, err := os.Lstat(dmgPath(dir, "3.3.1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("3.3.1's image stays beside 3.3.2's: %v", err)
	}
	if r := loadRecord(dir); r.Verified == nil || r.Verified.Version != "3.3.2" {
		t.Errorf("kept %+v", r.Verified)
	}
}

// A release that needs a newer macOS than this Mac's isn't downloaded.
func TestAReleaseForANewerSystemIsNotFetched(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1"), minOS: "27.4"})
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); CodeOf(err) != CodeSystem {
		t.Fatalf("%v", err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 0 {
		t.Errorf("fetched %d times", n)
	}
	ti = newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1"), minOS: "27.3"})
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Errorf("for this Mac's own macOS: %v", err)
	}
}

// A build without everything it checks against installs nothing.
func TestAnInstallerWithoutItsTrustInstallsNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		breakIt func(in *Installer)
	}{
		{"no app", func(in *Installer) { in.App = "" }},
		{"no key", func(in *Installer) { in.Trust.Key = nil }},
		{"no app requirement", func(in *Installer) { in.Trust.App = "" }},
		{"no helper requirement", func(in *Installer) { in.Trust.Helper = "" }},
		{"no identifier", func(in *Installer) { in.Trust.Identifier = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ti := newTestInstall(t)
			ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
			tc.breakIt(ti.in)
			if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); !errors.Is(err, ErrNoInstaller) {
				t.Fatalf("%v", err)
			}
			if ti.fs.count("/mac/appcast.xml") != 0 || len(ti.mac.did()) != 0 {
				t.Errorf("went on: %v", ti.mac.did())
			}
			if got := ti.states(); !slices.Equal(got, []string{"failed:" + CodeNoInstaller}) {
				t.Errorf("told %v", got)
			}
		})
	}
}

// Stopped while it waits for the plays or stages the copy, nothing is
// recorded, the download is kept, and the next start tries at once.
func TestAStoppedInstallIsNoFailure(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.plays = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ti.in.Install(ctx, "3.3.1", ti.quiesce) }()
	for !slices.Contains(ti.states(), "waiting_for_plays:") {
		select {
		case err := <-done:
			t.Fatalf("finished before waiting for the plays: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	r := loadRecord(dir)
	if len(r.Tries) != 0 || r.Verified == nil {
		t.Errorf("record %+v", r)
	}
	if !ti.in.NextTry("3.3.1").IsZero() {
		t.Error("a stopped install puts the next off")
	}
	if got := ti.states(); slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "failed") }) {
		t.Errorf("told %v", got)
	}
	if _, err := os.Lstat(filepath.Join(dir, stageName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the staged copy stays: %v", err)
	}
	close(ti.plays)
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 1 {
		t.Errorf("fetched %d times", n)
	}
}

// What earlier runs left in the folder (a staging folder, one renamed
// aside, a part of a download, a kept app the record no longer names)
// doesn't stop the next, and only the app it swapped out is kept.
func TestWhatEarlierRunsLeftIsCleared(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	dir, err := Private(ti.in.Dir)
	if err != nil {
		t.Fatal(err)
	}
	writeVersion(t, filepath.Join(dir, stageName, AppName), "3.3.9")
	writeVersion(t, filepath.Join(dir, leftoverPrefix+"0123456789abcdef", AppName), "3.3.0")
	writeVersion(t, filepath.Join(dir, keptName, AppName), "3.3.8")
	if err := os.WriteFile(dmgPath(dir, "3.3.0")+".part", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if names := entryNames(t, dir); !slices.Equal(names, []string{keptName, "lock", recordName}) {
		t.Errorf("the folder holds %v", names)
	}
	if b, err := os.ReadFile(filepath.Join(dir, keptName, AppName, "Contents", "version")); err != nil || string(b) != "3.3.0" {
		t.Errorf("kept %q %v, not the app swapped out", b, err)
	}
}

// An old app that won't go, once the new one passed its check at its
// first start, is renamed out of the way, and the next install goes ahead.
func TestAnOldAppThatWontGoIsMovedAside(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	// The old app holds a folder this account can't empty.
	locked := filepath.Join(ti.app, "Contents", "locked")
	if err := os.MkdirAll(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		dir, _ := filepath.EvalSymlinks(ti.in.Dir)
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if _, err := os.Lstat(filepath.Join(dir, stageName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the staging folder stays: %v", err)
	}
	ti.in.Running = "3.3.1"
	if err := ti.in.Confirm(ctx); err != nil {
		t.Fatalf("the first start: %v", err)
	}
	if !slices.ContainsFunc(entryNames(t, dir), func(n string) bool { return strings.HasPrefix(n, leftoverPrefix) }) {
		t.Errorf("not moved aside: %v", entryNames(t, dir))
	}
	if r := loadRecord(dir); r.Kept != nil {
		t.Errorf("still kept: %+v", r.Kept)
	}
	ti.later(25 * time.Hour)
	if err := ti.in.Install(ctx, "3.3.2", ti.quiesce); err != nil {
		t.Errorf("the next install: %v", err)
	}
}

// The record names a kept app only while it is there: saved with it once
// the new app is in place, and saved without it before it goes, so an
// app that stopped part way leaves a folder the next install clears,
// never a record of an app that isn't kept.
func TestTheRecordNamesTheKeptAppWhileItIsThere(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	var named []bool
	ti.in.clearAway = func(dir, name string) error {
		if name == keptName {
			named = append(named, loadRecord(dir).Kept != nil)
		}
		return clearAway(dir, name)
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	r := loadRecord(dir)
	if r.Kept == nil || r.Kept.Version != "3.3.1" || r.Kept.From != "3.3.0" || r.Kept.Failed || len(r.Installed) != 1 {
		t.Errorf("once in place, the record is %+v (kept %+v)", r, r.Kept)
	}
	if b, err := os.ReadFile(filepath.Join(dir, keptName, AppName, "Contents", "version")); err != nil || string(b) != "3.3.0" {
		t.Errorf("kept %q %v", b, err)
	}
	ti.in.Running = "3.3.1"
	if err := ti.in.Confirm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(named, true) {
		t.Errorf("a kept app was removed while the record named it: %v", named)
	}
	if _, err := os.Lstat(filepath.Join(dir, keptName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old app stays once the new one passed: %v", err)
	}
}

// After an install the program that starts must say it runs the version
// asked for: one that doesn't is that version's failure, wrong_version,
// put off as any other and found once, so the next try after its
// back-off installs it again. Its next install is checked the same way.
func TestAnInstalledAppThatRunsAnotherVersionIsAFailure(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	// The new app's program still says 3.3.0, and its worker asks for 3.3.1.
	ti.later(time.Minute)
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeWrongVersion {
		t.Fatalf("%v", err)
	}
	// Told as the version it was installed as, with no detail: the Mac app
	// words it from the status's update.version alone.
	if last := ti.told[len(ti.told)-1]; last.Version != "3.3.1" || last.State != StateFailed || last.Error != CodeWrongVersion || last.Detail != "" || last.RetryAt == nil || !last.RetryAt.Equal(ti.now.Add(time.Hour)) {
		t.Errorf("told %+v", last)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 1 {
		t.Errorf("fetched again at once: %d", n)
	}
	// Asked again within the hour, it waits, and the failure isn't
	// counted twice.
	ti.later(time.Minute)
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); !errors.Is(err, ErrNotYet) {
		t.Errorf("asked again: %v", err)
	}
	if next := ti.in.NextTry("3.3.1"); !next.Equal(ti.now.Add(time.Hour - time.Minute)) {
		t.Errorf("tries again at %s", next)
	}
	// After the hour, still running 3.3.0, it installs 3.3.1 again.
	ti.later(time.Hour)
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Errorf("after the back-off: %v", err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 2 {
		t.Errorf("fetched %d times", n)
	}
	// Running what it was asked for, the record is left checked.
	ti.in.Running = "3.3.1"
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	ti.later(time.Hour)
	if err := ti.in.Install(ctx, "3.3.2", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	ti.in.Running = "3.3.2"
	ti.fs.add(release{version: "3.3.3", body: image("3.3.3")})
	ti.later(time.Hour)
	if err := ti.in.Install(ctx, "3.3.3", ti.quiesce); err != nil {
		t.Errorf("after an install that runs what it was asked: %v", err)
	}
}

// Installs that succeed are limited: a server that keeps changing its
// version, or one release that keeps installing, has the Mac swap its app
// three times in an hour at most, and it says why it waits.
func TestInstallsThatSucceedAreLimited(t *testing.T) {
	ti := newTestInstall(t)
	ctx := context.Background()
	versions := []string{"3.3.1", "3.3.0", "3.3.1", "3.3.0"}
	ti.fs.add(release{version: "3.3.0", body: image("3.3.0")})
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.in.Running = "3.3.0"
	for i, v := range versions {
		ti.later(time.Minute)
		err := ti.in.Install(ctx, v, ti.quiesce)
		if i < 3 {
			if err != nil {
				t.Fatalf("install %d: %v", i+1, err)
			}
			ti.in.Running = v
			continue
		}
		if !errors.Is(err, ErrNotYet) {
			t.Fatalf("a fourth install within the hour: %v", err)
		}
		last := ti.told[len(ti.told)-1]
		if last.Version != v || last.State != StateFailed || last.Error != CodeLimit || last.RetryAt == nil || !last.RetryAt.Equal(ti.now.Add(time.Hour-3*time.Minute)) {
			t.Errorf("told %+v", last)
		}
	}
}

// A NextTry written while the clock was wrong, a year ahead, doesn't hold
// the install up.
func TestARecordFromAWrongClockHoldsNothingUp(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	dir, err := Private(ti.in.Dir)
	if err != nil {
		t.Fatal(err)
	}
	r := Record{Tries: []Try{{Version: "3.3.1", Tries: 1, Code: CodeDownload, NextTry: ti.now.Add(365 * 24 * time.Hour)}},
		Installed: []Install{{Version: "3.3.0", At: ti.now.Add(365 * 24 * time.Hour), Checked: true}}}
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Errorf("%v", err)
	}
}

// renameAtSwap puts another folder at the app's name as the swap comes,
// as an account that can write the app's folder (an administrator's, for
// /Applications) could while the worker's plays are waited for.
type renameAtSwap struct {
	*fakeMac
	t           *testing.T
	app, victim string
	n           int
}

func (r *renameAtSwap) Swap(from *os.File, name string, to *os.File, toName string) error {
	if r.n++; r.n == 1 {
		if err := os.Rename(r.app, r.app+".moved"); err != nil {
			r.t.Fatal(err)
		}
		if err := os.Rename(r.victim, r.app); err != nil {
			r.t.Fatal(err)
		}
	}
	return r.fakeMac.Swap(from, name, to, toName)
}

// Only the app the install started from is swapped out: another folder at
// its name, put there before the swap or as it comes, is left as it is,
// where it is, and nothing is removed but the staged copy.
func TestAnotherFolderAtTheAppsNameIsLeftAlone(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	victim := filepath.Join(filepath.Dir(ti.app), "Other.app")
	precious := func() {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(victim, "Contents"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(victim, "Contents", "precious"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	precious()
	ti.in.Sys = &renameAtSwap{fakeMac: ti.mac, t: t, app: ti.app, victim: victim}
	err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce)
	if CodeOf(err) != CodeFailed || !strings.Contains(err.Error(), "put back") || errors.Is(err, errStuck) {
		t.Errorf("another folder swapped out: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(ti.app, "Contents", "precious")); err != nil {
		t.Errorf("the folder put at the app's name isn't there as it was: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(ti.app+".moved", "Contents", "version")); err != nil || string(b) != "3.3.0" {
		t.Errorf("the app moved aside: %q %v", b, err)
	}
	if got := ti.mac.times("swap"); got != 2 {
		t.Errorf("%d swaps, not the swap and the one back", got)
	}

	// Put there while the plays were waited for: noticed before the swap.
	ti = newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	precious()
	err = ti.in.Install(context.Background(), "3.3.1", func(ctx context.Context) (func(), error) {
		if err := os.Rename(ti.app, ti.app+".moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(victim, ti.app); err != nil {
			t.Fatal(err)
		}
		return ti.quiesce(ctx)
	})
	if CodeOf(err) != CodeFailed || !strings.Contains(err.Error(), "the installed app") {
		t.Errorf("another folder before the swap: %v", err)
	}
	if got := ti.mac.times("swap"); got != 0 {
		t.Errorf("%d swaps", got)
	}
	if _, err := os.Lstat(filepath.Join(ti.app, "Contents", "precious")); err != nil {
		t.Errorf("the folder put at the app's name: %v", err)
	}
}

// linkAtFakeSwap puts a link to a folder of the account's own at the
// staged name as the swap comes.
type linkAtFakeSwap struct {
	*fakeMac
	t     *testing.T
	other string
	n     int
}

func (l *linkAtFakeSwap) Swap(from *os.File, name string, to *os.File, toName string) error {
	if l.n++; l.n == 1 {
		linkInstead(l.t, from, name, l.other)
	}
	return l.fakeMac.Swap(from, name, to, toName)
}

// linkInstead moves name in the held folder dir aside and puts a link to
// other in its place.
func linkInstead(t *testing.T, dir *os.File, name, other string) {
	t.Helper()
	if err := unix.Renameat(int(dir.Fd()), name, int(dir.Fd()), name+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := unix.Symlinkat(other, int(dir.Fd()), name); err != nil {
		t.Fatal(err)
	}
}

// A link swapped in for the checked copy, though it leads to an app that
// passes, is swapped back out.
func TestALinkSwappedInIsUndone(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	other := filepath.Join(t.TempDir(), AppName)
	if err := os.MkdirAll(filepath.Join(other, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "Contents", "version"), []byte("3.3.1"), 0o644); err != nil {
		t.Fatal(err)
	}
	sys := &linkAtFakeSwap{fakeMac: ti.mac, t: t, other: other}
	ti.in.Sys = sys
	err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce)
	if CodeOf(err) != CodeFailed || !strings.Contains(err.Error(), "put back") || errors.Is(err, errStuck) {
		t.Errorf("a link swapped in: %v", err)
	}
	if fi, err := os.Lstat(ti.app); err != nil || !fi.IsDir() {
		t.Errorf("the installed app is %v (%v)", fi, err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q", ti.installed())
	}
}

// installKept installs 3.3.1 over 3.3.0, which is kept until the next
// start, and returns the private folder; the program then runs 3.3.1.
func installKept(t *testing.T, ti *testInstall) string {
	t.Helper()
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	ti.in.Running = "3.3.1"
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	return dir
}

// The app put in place is checked again at the next start, before anything
// runs from it: changed since its last check (through a file another
// process of the account held open), it is swapped out for the old app,
// its version is recorded as failed, and the program stops.
func TestTheNextStartPutsTheOldAppBack(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.mac.detail["check-app"] = DetailLaunchConstraint
	err := ti.in.Confirm(context.Background())
	if !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("the next start: %v", err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q, not the old app put back", ti.installed())
	}
	r := loadRecord(dir)
	if tr := r.try("3.3.1"); tr == nil || tr.Tries != 1 || tr.Code != CodeNotSigned || tr.Detail != DetailLaunchConstraint || !tr.NextTry.After(ti.now) {
		t.Errorf("recorded %+v", tr)
	}
	if r.Kept != nil {
		t.Errorf("still kept: %+v", r.Kept)
	}
	if _, err := os.Lstat(filepath.Join(dir, keptName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the app that failed is kept: %v", err)
	}
	if got := ti.states(); got[len(got)-1] != "failed:not_signed" {
		t.Errorf("told %v", got)
	}
	// The old program starts again, and its worker asks again: put off.
	ti.in.Running = "3.3.0"
	if err := ti.in.Confirm(context.Background()); err != nil {
		t.Errorf("the old app's start: %v", err)
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); !errors.Is(err, ErrNotYet) {
		t.Errorf("tried again at once: %v", err)
	}
}

// An app that passes at its first start has the old one removed; a start
// with nothing kept makes no folder and checks nothing.
func TestTheNextStartRemovesTheOldApp(t *testing.T) {
	ti := newTestInstall(t)
	if err := ti.in.Confirm(context.Background()); err != nil {
		t.Errorf("nothing installed: %v", err)
	}
	if _, err := os.Lstat(ti.in.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a start with nothing kept made its folder: %v", err)
	}
	dir := installKept(t, ti)
	before := len(ti.mac.did())
	if err := ti.in.Confirm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := ti.mac.did()[before:]; !slices.Equal(got, []string{"check-app"}) {
		t.Errorf("steps %v", got)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
	r := loadRecord(dir)
	if r.Kept != nil || len(r.Tries) != 0 {
		t.Errorf("record %+v", r)
	}
	if _, err := os.Lstat(filepath.Join(dir, keptName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old app stays: %v", err)
	}
	before = len(ti.mac.did())
	if err := ti.in.Confirm(context.Background()); err != nil || len(ti.mac.did()) != before {
		t.Errorf("checked again: %v %v", err, ti.mac.did()[before:])
	}
}

// An app put in place since (by hand, or the old one back) isn't the
// install's to undo, whatever program runs: the kept app goes, and nothing
// is checked or swapped.
func TestAnAppPutInPlaceSinceIsLeftAlone(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	if err := os.Rename(ti.app, ti.app+".aside"); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, ti.app, "3.3.2")
	before := len(ti.mac.did())
	if err := ti.in.Confirm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := ti.mac.did()[before:]; len(got) != 0 {
		t.Errorf("steps %v", got)
	}
	if ti.installed() != "3.3.2" {
		t.Errorf("installed %q", ti.installed())
	}
	if r := loadRecord(dir); r.Kept != nil || len(r.Tries) != 0 {
		t.Errorf("record %+v", r)
	}
	if _, err := os.Lstat(filepath.Join(dir, keptName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old app stays: %v", err)
	}
}

// An install with an app still kept checks the app in place first, as a
// start does, and puts the old one back when it fails.
func TestAnInstallChecksTheLastAppFirst(t *testing.T) {
	ti := newTestInstall(t)
	installKept(t, ti)
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	ti.later(25 * time.Hour)
	before := len(ti.mac.did())
	if err := ti.in.Install(context.Background(), "3.3.2", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if got := ti.mac.did()[before:]; len(got) < 2 || got[0] != "check-app" || got[1] != "writable" {
		t.Errorf("steps %v", got)
	}
	ti.in.Running = "3.3.2"
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.fs.add(release{version: "3.3.3", body: image("3.3.3")})
	ti.later(25 * time.Hour)
	before = len(ti.mac.did())
	if err := ti.in.Install(context.Background(), "3.3.3", ti.quiesce); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("an install from an app that fails: %v", err)
	}
	if got := ti.mac.did()[before:]; !slices.Equal(got, []string{"check-app", "swap"}) {
		t.Errorf("steps %v", got)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
}

// failBackSwap fails every swap after the first n. Its count is atomic: a
// test in a bubble reads it while the loop it woke may count again.
type failBackSwap struct {
	*fakeMac
	n     int64
	swaps atomic.Int64
}

func (f *failBackSwap) Swap(from *os.File, name string, to *os.File, toName string) error {
	if f.swaps.Add(1) > f.n {
		return errors.New("the swap failed")
	}
	return f.fakeMac.Swap(from, name, to, toName)
}

// When the old app can't be put back the program holds (a *HeldError, not
// ErrUnconfirmed, which would only have the app that failed started
// again), the version's failure is recorded once, and the old app stays
// kept. The put back is tried again from a minute on, doubling to an hour,
// with no check of the app in between, and puts it back once it can.
func TestAnOldAppThatCantBePutBackStaysKept(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	ti.mac.fail["check-app"] = CodeNotSigned
	sys := &failBackSwap{fakeMac: ti.mac}
	ti.in.Sys = sys
	checks := ti.mac.times("check-app")
	held := func(after time.Duration) {
		t.Helper()
		err := ti.in.Confirm(context.Background())
		var h *HeldError
		if !errors.As(err, &h) || !errors.Is(err, ErrHeld) || errors.Is(err, ErrUnconfirmed) || !h.RetryAt.Equal(ti.now.Add(after)) || h.Version != "3.3.1" || h.From != "3.3.0" {
			t.Fatalf("held for %s: %v", after, err)
		}
	}
	held(time.Minute)
	r := loadRecord(dir)
	if r.Kept == nil || !r.Kept.Failed || r.Kept.BackTries != 1 || r.try("3.3.1") == nil || r.try("3.3.1").Tries != 1 {
		t.Errorf("record %+v (kept %+v)", r, r.Kept)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
	// Before the next try: nothing is checked or swapped.
	ti.later(30 * time.Second)
	before := len(ti.mac.did())
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrHeld) || sys.swaps.Load() != 1 || len(ti.mac.did()) != before {
		t.Errorf("a start before the next try: %v, %d swaps, steps %v", err, sys.swaps.Load(), ti.mac.did()[before:])
	}
	ti.later(30 * time.Second)
	held(2 * time.Minute)
	ti.later(2 * time.Minute)
	held(4 * time.Minute)
	if n := ti.mac.times("check-app") - checks; n != 1 {
		t.Errorf("the app was checked %d times", n)
	}
	for range 10 {
		ti.later(time.Hour)
		_ = ti.in.Confirm(context.Background())
	}
	ti.later(time.Hour)
	held(time.Hour)
	ti.later(time.Hour)
	ti.in.Sys = ti.mac
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("the next start: %v", err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q", ti.installed())
	}
	if r := loadRecord(dir); r.Kept != nil || r.try("3.3.1").Tries != 1 {
		t.Errorf("record %+v", r)
	}
}

// A start stopped while it checks puts nothing back and records nothing.
func TestAStoppedStartLeavesTheOldAppKept(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	ctx, cancel := context.WithCancel(context.Background())
	ti.in.Sys = &cancelOnCheck{fakeMac: ti.mac, cancel: cancel}
	if err := ti.in.Confirm(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if r := loadRecord(dir); r.Kept == nil || len(r.Tries) != 0 {
		t.Errorf("record %+v", r)
	}
	if ti.installed() != "3.3.1" {
		t.Errorf("installed %q", ti.installed())
	}
}

// cancelOnCheck stops the start as the installed app is checked, and fails
// that check as a tool stopped part way does.
type cancelOnCheck struct {
	*fakeMac
	cancel context.CancelFunc
}

func (c *cancelOnCheck) Check(ctx context.Context, path string, trust Trust, version string) error {
	if path == c.app {
		c.cancel()
		return fail(CodeNotSigned, "codesign took longer than it may")
	}
	return c.fakeMac.Check(ctx, path, trust, version)
}

// waitingStart is a start (Confirm) run beside the test while the test
// holds the folder's lock, as another start or an install would. The start
// stops each time it has found the lock held and nothing settled, and
// looks again only when the test says so: what the test does in between
// is done while the start waits, whatever the machine's load.
type waitingStart struct {
	t      *testing.T
	found  chan struct{}  // the start found the lock held, and waits
	look   chan time.Time // has it look again
	done   chan error
	unlock func()
}

// startWaiting takes the lock of ti's folder dir and runs ti's start, and
// returns once that start waits for the lock.
func startWaiting(t *testing.T, ti *testInstall, dir string) *waitingStart {
	t.Helper()
	unlock, err := lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)
	w := &waitingStart{t: t, found: make(chan struct{}), look: make(chan time.Time), done: make(chan error, 1), unlock: unlock}
	in := *ti.in
	in.after = func(time.Duration) <-chan time.Time {
		w.found <- struct{}{}
		return w.look
	}
	go func() { w.done <- in.Confirm(context.Background()) }()
	w.waits()
	return w
}

// waits returns once the start has found the lock held again.
func (w *waitingStart) waits() {
	w.t.Helper()
	select {
	case <-w.found:
	case err := <-w.done:
		w.t.Fatalf("the start didn't wait for the lock: %v", err)
	}
}

// ends has the start look again, and is how it ended.
func (w *waitingStart) ends() error {
	w.t.Helper()
	select {
	case w.look <- time.Time{}:
	case err := <-w.done:
		w.t.Fatalf("the start ended before it looked again: %v", err)
	}
	select {
	case err := <-w.done:
		return err
	case <-w.found:
		w.t.Fatal("the start still waits for the lock")
		return nil
	}
}

// otherStart is another start of the same program settling ti's kept app,
// under the lock the test holds for it: the old app is put back when the
// app in place fails its check (fails), and removed when it passes.
func otherStart(t *testing.T, ti *testInstall, dir string, fails bool) {
	t.Helper()
	if fails {
		ti.mac.fail["check-app"] = CodeNotSigned
	}
	rec := loadRecord(dir)
	err := ti.in.confirm(context.Background(), dir, &rec)
	if fails != errors.Is(err, ErrUnconfirmed) || (!fails && err != nil) {
		t.Fatalf("the other start: %v", err)
	}
	want := "3.3.1"
	if fails {
		want = "3.3.0"
	}
	if r := loadRecord(dir); r.Kept != nil || ti.installed() != want {
		t.Fatalf("the other start left %q installed and kept %+v", ti.installed(), r.Kept)
	}
}

// A start that finds the folder locked waits: for the one that holds it to
// check the app and say how it went, or to let go.
func TestAStartWaitsForTheLock(t *testing.T) {
	t.Run("the holder lets go with the app unchecked", func(t *testing.T) {
		ti := newTestInstall(t)
		dir := installKept(t, ti)
		before := len(ti.mac.did())
		w := startWaiting(t, ti, dir)
		// It goes on waiting for as long as the lock is held.
		w.look <- time.Time{}
		w.waits()
		w.unlock()
		if err := w.ends(); err != nil {
			t.Fatal(err)
		}
		if got := ti.mac.did()[before:]; !slices.Equal(got, []string{"check-app"}) {
			t.Errorf("the start that waited did %v, not the check", got)
		}
		if r := loadRecord(dir); r.Kept != nil || ti.installed() != "3.3.1" {
			t.Errorf("installed %q, still kept: %+v", ti.installed(), r.Kept)
		}
	})
	// The other start's outcome is this start's, whether it looks while the
	// other still holds the lock or only once it has let go.
	for _, c := range []struct {
		name          string
		fails, letsGo bool
	}{
		{"another start puts the old app back, and still holds the lock", true, false},
		{"another start puts the old app back, and has let go", true, true},
		{"another start finds the app passes, and still holds the lock", false, false},
		{"another start finds the app passes, and has let go", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ti := newTestInstall(t)
			dir := installKept(t, ti)
			w := startWaiting(t, ti, dir)
			otherStart(t, ti, dir, c.fails)
			checks := ti.mac.times("check-app")
			if c.letsGo {
				w.unlock()
			}
			if err := w.ends(); c.fails != errors.Is(err, ErrUnconfirmed) || (!c.fails && err != nil) {
				t.Errorf("the start that waited: %v", err)
			}
			if n := ti.mac.times("check-app"); n != checks {
				t.Errorf("the start that waited checked the app again, %d times", n-checks)
			}
		})
	}
}

// A program started from the copy that failed can come to its check only
// after another start has put the old app back and saved that: nothing is
// kept by then, and it stops all the same, while the program put back
// goes on.
func TestAStartJustAfterThePutBackStops(t *testing.T) {
	// putBack is an install whose app failed at its first start.
	putBack := func(t *testing.T) (*testInstall, string) {
		t.Helper()
		ti := newTestInstall(t)
		dir := installKept(t, ti)
		ti.mac.fail["check-app"] = CodeNotSigned
		if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("the first start: %v", err)
		}
		if r := loadRecord(dir); r.Kept != nil || r.Back == nil || ti.installed() != "3.3.0" {
			t.Fatalf("installed %q, record %+v", ti.installed(), r)
		}
		return ti, dir
	}
	t.Run("the copy that failed", func(t *testing.T) {
		ti, _ := putBack(t)
		steps := len(ti.mac.did())
		if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
			t.Errorf("a second start of the copy that failed: %v", err)
		}
		if got := ti.mac.did()[steps:]; len(got) != 0 || ti.installed() != "3.3.0" {
			t.Errorf("it did %v, and %q is installed", got, ti.installed())
		}
	})
	t.Run("the program put back", func(t *testing.T) {
		ti, _ := putBack(t)
		ti.in.Running = "3.3.0"
		if err := ti.in.Confirm(context.Background()); err != nil {
			t.Errorf("the old app's start: %v", err)
		}
	})
	// Past the moments such a start takes, the record holds nobody up.
	t.Run("a start a minute on", func(t *testing.T) {
		ti, _ := putBack(t)
		ti.later(backFor - time.Second)
		if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
			t.Errorf("within the minute: %v", err)
		}
		ti.later(time.Second)
		if err := ti.in.Confirm(context.Background()); err != nil {
			t.Errorf("a minute on: %v", err)
		}
		// A clock set back since says nothing of when it was.
		ti.later(-time.Hour)
		if err := ti.in.Confirm(context.Background()); err != nil {
			t.Errorf("on a clock set back: %v", err)
		}
	})
	t.Run("an app put in place since", func(t *testing.T) {
		ti, _ := putBack(t)
		if err := os.Rename(ti.app, ti.app+".aside"); err != nil {
			t.Fatal(err)
		}
		writeVersion(t, ti.app, "3.3.1")
		if err := ti.in.Confirm(context.Background()); err != nil {
			t.Errorf("the start of an app put there by hand: %v", err)
		}
	})
	t.Run("a copy of the app somewhere else", func(t *testing.T) {
		ti, _ := putBack(t)
		ti.in.App = filepath.Join(t.TempDir(), "WatchMyMedia.app")
		if err := ti.in.Confirm(context.Background()); err != nil {
			t.Errorf("the start of another copy: %v", err)
		}
	})
	t.Run("the next install forgets it", func(t *testing.T) {
		ti, dir := putBack(t)
		ti.in.Running = "3.3.0"
		delete(ti.mac.fail, "check-app")
		ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
		if err := ti.in.Install(context.Background(), "3.3.2", ti.quiesce); err != nil {
			t.Fatal(err)
		}
		if r := loadRecord(dir); r.Back != nil || r.Kept == nil {
			t.Errorf("record %+v", r)
		}
	})
}

// otherAtPutBack puts another folder at the app's name just before the
// swap that was to put the old app back, after the look that found the
// copy there, as an account that can write the app's folder could.
type otherAtPutBack struct {
	*fakeMac
	t     *testing.T
	swaps int
}

func (o *otherAtPutBack) Swap(from *os.File, name string, to *os.File, toName string) error {
	if o.swaps++; o.swaps == 1 {
		app := filepath.Join(to.Name(), toName)
		if err := os.Rename(app, app+".aside"); err != nil {
			o.t.Fatal(err)
		}
		writeVersion(o.t, app, "3.3.9")
	}
	return o.fakeMac.Swap(from, name, to, toName)
}

// A put back whose swap took out another folder than the copy (what the
// kept folder holds after says what went out) swaps again: that folder is
// back at the app's name, the old app still kept, and the start holds.
func TestThePutBackAppMustBeTheKeptOne(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	ti.mac.fail["check-app"] = CodeNotSigned
	sys := &otherAtPutBack{fakeMac: ti.mac, t: t}
	ti.in.Sys = sys
	err := ti.in.Confirm(context.Background())
	if !errors.Is(err, ErrHeld) || !strings.Contains(err.Error(), "swapped again") || sys.swaps != 2 {
		t.Errorf("%v (%d swaps)", err, sys.swaps)
	}
	if ti.installed() != "3.3.9" {
		t.Errorf("the app's name holds %q, not the folder put there", ti.installed())
	}
	if b, err := os.ReadFile(filepath.Join(dir, keptName, AppName, "Contents", "version")); err != nil || string(b) != "3.3.0" {
		t.Errorf("kept %q (%v)", b, err)
	}
	if r := loadRecord(dir); r.Kept == nil || !r.Kept.Failed {
		t.Errorf("record %+v", r)
	}
}

// A kept app the record doesn't name goes at the next install, whatever
// becomes of it.
func TestAKeptAppNoRecordNamesGoes(t *testing.T) {
	ti := newTestInstall(t)
	dir, err := Private(ti.in.Dir)
	if err != nil {
		t.Fatal(err)
	}
	writeVersion(t, filepath.Join(dir, keptName, AppName), "3.3.8")
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); CodeOf(err) != CodeNotOut {
		t.Errorf("%v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, keptName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("kept: %v", err)
	}
}

// syncFailsAfterSwap swaps, then fails as Mac.Swap does when its fsync or
// F_FULLFSYNC fails after RENAME_SWAP succeeded.
type syncFailsAfterSwap struct {
	*fakeMac
	n int
}

func (s *syncFailsAfterSwap) Swap(from *os.File, name string, to *os.File, toName string) error {
	if err := s.fakeMac.Swap(from, name, to, toName); err != nil {
		return err
	}
	if s.n++; s.n == 1 {
		return fail(CodeFailed, "writing the swap to the disk: %w", errors.New("EIO"))
	}
	return nil
}

// A swap that happened though writing it to the disk failed is a swap: the
// app is checked in place, kept as installed or put back, and the old one
// is kept, never removed with the staging folder.
func TestASwapWhoseSyncFailedIsASwap(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	sys := &syncFailsAfterSwap{fakeMac: ti.mac}
	ti.in.Sys = sys
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Errorf("%v", err)
	}
	if ti.installed() != "3.3.1" || !slices.Contains(ti.mac.did(), "check-app") {
		t.Errorf("installed %q, steps %v", ti.installed(), ti.mac.did())
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if r := loadRecord(dir); r.Kept == nil || len(r.Installed) != 1 || len(r.Tries) != 0 {
		t.Errorf("record %+v", r)
	}

	// And failing in place, it is put back.
	ti = newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.in.Sys = &syncFailsAfterSwap{fakeMac: ti.mac}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); CodeOf(err) != CodeNotSigned || errors.Is(err, errStuck) {
		t.Errorf("%v", err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q", ti.installed())
	}
}

// cancelAtSwap stops the install (the daemon told to stop) as the new app
// is swapped in.
type cancelAtSwap struct {
	*fakeMac
	cancel context.CancelFunc
	swaps  int
}

func (c *cancelAtSwap) Swap(from *os.File, name string, to *os.File, toName string) error {
	if err := c.fakeMac.Swap(from, name, to, toName); err != nil {
		return err
	}
	if c.swaps++; c.swaps == 1 {
		c.cancel()
	}
	return nil
}

// A new app that fails its check in place while the daemon is told to
// stop is put back and recorded as any failure in place: the next start
// waits out its back-off rather than swap it in again at once. One whose
// swap back fails then keeps the old app.
func TestAnInPlaceFailureDuringAStopIsRecorded(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ctx, cancel := context.WithCancel(context.Background())
	ti.in.Sys = &cancelAtSwap{fakeMac: ti.mac, cancel: cancel}
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); CodeOf(err) != CodeNotSigned || !errors.Is(err, errInPlace) {
		t.Errorf("%v", err)
	}
	if ti.installed() != "3.3.0" {
		t.Errorf("installed %q", ti.installed())
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); !errors.Is(err, ErrNotYet) {
		t.Errorf("the next start: %v", err)
	}

	ti = newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.mac.fail["swap"] = CodeFailed
	ti.mac.failAt["swap"] = 2
	ctx, cancel = context.WithCancel(context.Background())
	ti.in.Sys = &cancelAtSwap{fakeMac: ti.mac, cancel: cancel}
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); !errors.Is(err, errStuck) {
		t.Errorf("%v", err)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if b, err := os.ReadFile(filepath.Join(dir, keptName, AppName, "Contents", "version")); err != nil || string(b) != "3.3.0" {
		t.Errorf("the old app: %q %v", b, err)
	}
}

// A download the record doesn't name (left by a run stopped between its
// rename and the record's save, or by a save that failed) goes at the next
// install; the one it names is kept for it.
func TestADownloadNoRecordNamesGoes(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	dir, err := Private(ti.in.Dir)
	if err != nil {
		t.Fatal(err)
	}
	stray := dmgPath(dir, "3.3.9")
	if err := os.WriteFile(stray, make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	// A download kept for 3.3.1: the install was stopped while its plays
	// were waited for.
	ctx, cancel := context.WithCancel(context.Background())
	stopped := func(qctx context.Context) (func(), error) {
		cancel()
		<-qctx.Done()
		return nil, qctx.Err()
	}
	if err := ti.in.Install(ctx, "3.3.1", stopped); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Lstat(stray); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s is still there: %v", filepath.Base(stray), err)
	}
	if _, err := os.Lstat(dmgPath(dir, "3.3.1")); err != nil {
		t.Errorf("the recorded download went: %v", err)
	}
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if n := ti.fs.count("/mac/WatchMyMedia-3.3.1.dmg"); n != 1 {
		t.Errorf("fetched %d times", n)
	}
}

// checkHonoursStops is fakeMac stopping its check as soon as its context
// ends, as codesign and spctl are killed when theirs does.
type checkHonoursStops struct{ *cancelAtSwap }

func (c checkHonoursStops) Check(ctx context.Context, path string, trust Trust, version string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.cancelAtSwap.Check(ctx, path, trust, version)
}

// The check of the app in place runs to its end though the install is
// stopped as it swaps (the daemon told to stop): stopped part way, it
// would undo an install that is good.
func TestTheCheckInPlaceOutlivesAStop(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ctx, cancel := context.WithCancel(context.Background())
	ti.in.Sys = checkHonoursStops{&cancelAtSwap{fakeMac: ti.mac, cancel: cancel}}
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Errorf("%v", err)
	}
	if ti.installed() != "3.3.1" || !slices.Contains(ti.mac.did(), "check-app") {
		t.Errorf("installed %q, steps %v", ti.installed(), ti.mac.did())
	}
}
