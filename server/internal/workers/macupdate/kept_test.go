//go:build unix

package macupdate

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The record names the swap before it happens: the staging folder is the
// kept one by then, and the record, on the disk, holds the copy's identity
// and the installed app's, marked swapping.
func TestTheRecordNamesTheSwapBeforeItHappens(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	var at Record
	ti.in.Sys = &swapLooks{fakeMac: ti.mac, look: func() { dir, _ := filepath.EvalSymlinks(ti.in.Dir); at = loadRecord(dir) }}
	installedBefore := entryAt(t, ti.app)
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	k := at.Kept
	if k == nil || !k.Swapping || k.Version != "3.3.1" || k.From != "3.3.0" || k.App != ti.app || k.Out != installedBefore || k.In != entryAt(t, ti.app) {
		t.Errorf("the record at the swap: %+v", k)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if k := loadRecord(dir).Kept; k == nil || k.Swapping || k.Failed || k.Out != installedBefore || entryAt(t, filepath.Join(dir, keptName, AppName)) != installedBefore {
		t.Errorf("the record after: %+v", k)
	}
}

// swapLooks calls look just before the first swap.
type swapLooks struct {
	*fakeMac
	look  func()
	swaps int
}

func (s *swapLooks) Swap(from *os.File, name string, to *os.File, toName string) error {
	if s.swaps++; s.swaps == 1 {
		s.look()
	}
	return s.fakeMac.Swap(from, name, to, toName)
}

// entryAt is the identity of the folder at path.
func entryAt(t *testing.T, path string) entry {
	t.Helper()
	dir, err := holdDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	e, err := entryOf(dir, filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// stoppedEnv runs this test's installer in a process of its own, which the
// test kills at a step: the root of its throwaway Mac, a colon, and the
// step.
const stoppedEnv = "WMM_MACUPDATE_STOPPED_AT"

// stopAt holds the installer at a step, saying so with a file, for the
// test to kill it there, as another process of the person's account can
// stop worker-update: "check", the check of the app in place after the
// swap (codesign and spctl take seconds), or "swap", just before it.
type stopAt struct {
	*fakeMac
	step, marker string
}

func (s *stopAt) Check(ctx context.Context, path string, trust Trust, version string) error {
	if s.step == "check" && path == s.app {
		s.hold()
	}
	return s.fakeMac.Check(ctx, path, trust, version)
}

func (s *stopAt) Swap(from *os.File, name string, to *os.File, toName string) error {
	if s.step == "swap" {
		s.hold()
	}
	return s.fakeMac.Swap(from, name, to, toName)
}

func (s *stopAt) hold() {
	_ = os.WriteFile(s.marker, []byte("x"), 0o600)
	time.Sleep(time.Minute)
}

// An installer stopped at any point after it saved the swap leaves the
// next start what to settle: stopped while it checked the app in place,
// the next start checks it, and puts the old app back when it fails;
// stopped just before the swap, the next start finds the old app still in
// place, checks nothing, and drops the copy.
func TestAnInstallerStoppedAfterTheSwapLeavesTheCheckToTheNextStart(t *testing.T) {
	if v := os.Getenv(stoppedEnv); v != "" {
		root, step, _ := strings.Cut(v, ":")
		fs := newFeedServer(t)
		fs.add(release{version: "3.3.1", body: image("3.3.1")})
		app := filepath.Join(root, "Applications", AppName)
		mac := &fakeMac{fail: map[string]string{}, failAt: map[string]int{}, detail: map[string]string{}, app: app}
		in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
			Trust: Trust{Key: fs.public(), Identifier: "media.watchmy.WatchMyMedia", App: "x", Helper: "y"},
			Fetch: fs.fetcher(), Sys: &stopAt{fakeMac: mac, step: step, marker: filepath.Join(root, "stopped")},
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		_ = in.Install(context.Background(), "3.3.1", func(context.Context) (func(), error) { return func() {}, nil })
		return
	}
	stopped := func(t *testing.T, step string) (app string, in *Installer, mac *fakeMac) {
		root := t.TempDir()
		app = filepath.Join(root, "Applications", AppName)
		writeVersion(t, app, "3.3.0")
		cmd := exec.Command(os.Args[0], "-test.run=^TestAnInstallerStoppedAfterTheSwapLeavesTheCheckToTheNextStart$", "-test.short") //nolint:gosec // G204: this test's own binary
		cmd.Env = append(os.Environ(), stoppedEnv+"="+root+":"+step)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(root, "stopped")); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the installer never reached the step")
			}
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		mac = &fakeMac{fail: map[string]string{}, failAt: map[string]int{}, detail: map[string]string{}, app: app}
		in = &Installer{App: app, Dir: filepath.Join(root, "update"),
			Trust: Trust{Key: make([]byte, 32), Identifier: "media.watchmy.WatchMyMedia", App: "x", Helper: "y"},
			Sys:   mac, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		return app, in, mac
	}
	kept := func(in *Installer) (*Kept, error) {
		dir, _ := filepath.EvalSymlinks(in.Dir)
		_, err := os.Lstat(filepath.Join(dir, keptName))
		return loadRecord(dir).Kept, err
	}
	t.Run("at the check in place", func(t *testing.T) {
		app, in, mac := stopped(t, "check")
		if v := versionAt(app); v != "3.3.1" {
			t.Fatalf("stopped with %q in place", v)
		}
		if k, _ := kept(in); k == nil || !k.Swapping {
			t.Fatalf("the record names no swap: %+v", k)
		}
		// The new program starts, and the app it runs from fails.
		in.Running = "3.3.1"
		mac.fail["check-app"] = CodeNotSigned
		if err := in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
			t.Errorf("the next start: %v", err)
		}
		if !slices.Equal(mac.did(), []string{"check-app", "swap"}) || versionAt(app) != "3.3.0" {
			t.Errorf("steps %v; installed %q", mac.did(), versionAt(app))
		}
		if k, err := kept(in); k != nil || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("still kept: %+v, %v", k, err)
		}
	})
	t.Run("passing, at the check in place", func(t *testing.T) {
		app, in, mac := stopped(t, "check")
		in.Running = "3.3.1"
		if err := in.Confirm(context.Background()); err != nil {
			t.Errorf("the next start: %v", err)
		}
		dir, _ := filepath.EvalSymlinks(in.Dir)
		if r := loadRecord(dir); !slices.Equal(mac.did(), []string{"check-app"}) || versionAt(app) != "3.3.1" || r.Kept != nil || r.lastInstall() == nil || r.lastInstall().Version != "3.3.1" || !r.lastInstall().Checked {
			t.Errorf("steps %v; installed %q; record %+v", mac.did(), versionAt(app), r)
		}
	})
	t.Run("just before the swap", func(t *testing.T) {
		app, in, mac := stopped(t, "swap")
		if k, _ := kept(in); k == nil || !k.Swapping {
			t.Fatalf("the record names no swap: %+v", k)
		}
		in.Running = "3.3.0"
		if err := in.Confirm(context.Background()); err != nil {
			t.Errorf("the next start: %v", err)
		}
		if len(mac.did()) != 0 || versionAt(app) != "3.3.0" {
			t.Errorf("steps %v; installed %q", mac.did(), versionAt(app))
		}
		if k, err := kept(in); k != nil || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the copy is kept: %+v, %v", k, err)
		}
	})
}

// versionAt is the version the fake app at path says, "" for none.
func versionAt(path string) string {
	b, _ := os.ReadFile(filepath.Join(path, "Contents", "version")) //nolint:gosec // G304: tests' files
	return string(b)
}

// copyMoved has another process move the copy from the app's name just
// after the swap; failing says the swap's write to the disk failed too.
type copyMoved struct {
	*fakeMac
	failing bool
	swaps   int
}

func (s *copyMoved) Swap(from *os.File, name string, to *os.File, toName string) error {
	if err := s.fakeMac.Swap(from, name, to, toName); err != nil {
		return err
	}
	if s.swaps++; s.swaps > 1 {
		return nil
	}
	app := filepath.Join(to.Name(), toName)
	if err := os.Rename(app, app+".moved"); err != nil {
		return err
	}
	if s.failing {
		return fail(CodeFailed, "writing the swap to the disk: %w", errors.New("EIO"))
	}
	return nil
}

// The kept folder, which only the swap changes, says whether the swap
// happened, whatever Swap says and whatever the app's name holds after:
// with the copy moved off the app's name just after the swap, the old app
// is kept for the next start, which leaves it kept while the app's name
// holds nothing.
func TestTheOldAppIsKeptWhenTheCopyLeavesTheAppsName(t *testing.T) {
	for _, failing := range []bool{false, true} {
		ti := newTestInstall(t)
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		old := entryAt(t, ti.app)
		sys := &copyMoved{fakeMac: ti.mac, failing: failing}
		ti.in.Sys = sys
		err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce)
		// Failed, not not_signed: nothing was checked, the copy left.
		if !errors.Is(err, errStuck) || CodeOf(err) != CodeFailed || sys.swaps != 1 {
			t.Errorf("sync fails %v: %v, %d swaps", failing, err, sys.swaps)
		}
		dir, _ := filepath.EvalSymlinks(ti.in.Dir)
		k := loadRecord(dir).Kept
		if k == nil || !k.Failed || k.Swapping || k.Out != old || entryAt(t, filepath.Join(dir, keptName, AppName)) != old {
			t.Errorf("sync fails %v: kept %+v", failing, k)
		}
		if err := ti.in.Confirm(context.Background()); err == nil || errors.Is(err, ErrUnconfirmed) {
			t.Errorf("sync fails %v: the next start: %v", failing, err)
		}
		if versionAt(filepath.Join(dir, keptName, AppName)) != "3.3.0" || loadRecord(dir).Kept == nil {
			t.Errorf("sync fails %v: the old app is gone", failing)
		}
	}
}

// otherAtCheck puts another folder at the app's name while the app in
// place is checked (codesign and spctl take a while), as an account that
// can write the app's folder (an administrator's, for /Applications)
// could, and fails the check.
type otherAtCheck struct {
	*fakeMac
	t           *testing.T
	app, victim string
	done        bool
}

func (o *otherAtCheck) Check(ctx context.Context, path string, trust Trust, version string) error {
	if path != o.app || o.done {
		return o.fakeMac.Check(ctx, path, trust, version)
	}
	o.done = true
	if err := os.Rename(o.app, o.app+".moved"); err != nil {
		o.t.Fatal(err)
	}
	if err := os.Rename(o.victim, o.app); err != nil {
		o.t.Fatal(err)
	}
	_ = o.step("check-app")
	return fail(CodeNotSigned, "the app in place fails")
}

// victim is another folder beside the app, with a file of its own.
func victim(t *testing.T, ti *testInstall) string {
	t.Helper()
	v := filepath.Join(filepath.Dir(ti.app), "Other.app")
	if err := os.MkdirAll(filepath.Join(v, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v, "Contents", "precious"), []byte("x"), 0o644); err != nil { //nolint:gosec // G306: a test's app
		t.Fatal(err)
	}
	return v
}

// victimAtTheAppsName reports whether the app's name holds the victim.
func victimAtTheAppsName(ti *testInstall) bool {
	_, err := os.Stat(filepath.Join(ti.app, "Contents", "precious"))
	return err == nil
}

// Another folder put at the app's name while the app is checked in place
// is never swapped out: the swap back takes only the copy, and the old app
// stays kept.
func TestAFolderPutAtTheAppsNameDuringTheCheckInPlaceIsLeftAlone(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.in.Sys = &otherAtCheck{fakeMac: ti.mac, t: t, app: ti.app, victim: victim(t, ti)}
	err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce)
	if !errors.Is(err, errStuck) || CodeOf(err) != CodeNotSigned || ti.mac.times("swap") != 1 {
		t.Errorf("Install: %v; %d swaps", err, ti.mac.times("swap"))
	}
	if !victimAtTheAppsName(ti) {
		t.Error("the folder put at the app's name was swapped out")
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if k := loadRecord(dir).Kept; k == nil || !k.Failed || versionAt(filepath.Join(dir, keptName, AppName)) != "3.3.0" {
		t.Errorf("kept %+v", k)
	}
}

// The same at the first start: the put back refuses another folder at the
// app's name, and the start holds. The next start finds another app in
// place, which isn't the install's to undo: the old app goes, and that
// folder stays.
func TestAFolderPutAtTheAppsNameDuringTheFirstStartsCheckIsLeftAlone(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	ti.in.Sys = &otherAtCheck{fakeMac: ti.mac, t: t, app: ti.app, victim: victim(t, ti)}
	swaps := ti.mac.times("swap")
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrHeld) || ti.mac.times("swap") != swaps {
		t.Errorf("the first start: %v; %d swaps", err, ti.mac.times("swap")-swaps)
	}
	if !victimAtTheAppsName(ti) || versionAt(filepath.Join(dir, keptName, AppName)) != "3.3.0" {
		t.Error("the folder put at the app's name was swapped out")
	}
	ti.later(time.Minute)
	if err := ti.in.Confirm(context.Background()); err != nil || !victimAtTheAppsName(ti) || ti.mac.times("swap") != swaps {
		t.Errorf("the next start: %v", err)
	}
	if r := loadRecord(dir); r.Kept != nil {
		t.Errorf("still kept: %+v", r.Kept)
	}
}

// A release whose program says another version installs without a
// failure, and each start then finds wrong_version: its failures count on
// across those installs, so its back-off doubles, until the version is
// seen running, which forgets them.
func TestAWrongVersionBacksOffAcrossInstalls(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	installs, tries := 0, []int{}
	for range 48 { // two days of hourly asks
		err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce)
		switch {
		case err == nil:
			installs++
		case CodeOf(err) == CodeWrongVersion:
			dir, _ := filepath.EvalSymlinks(ti.in.Dir)
			if r := loadRecord(dir); r.try("3.3.1") != nil {
				tr := r.try("3.3.1")
				tries = append(tries, tr.Tries)
			}
		}
		// The program the new app starts says 3.3.0.
		ti.in.Running = "3.3.0"
		ti.later(time.Hour + time.Minute)
	}
	if want := []int{1, 2, 3, 4, 5, 6}; !slices.Equal(tries, want) || installs != 6 {
		t.Errorf("in two days %d installs, and failures in a row at each wrong_version %v, not %v", installs, tries, want)
	}
	// A release that says its own version: its first start, from the app
	// checked, forgets the failures.
	ti.later(25 * time.Hour)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	ti.in.Running = "3.3.1"
	if err := ti.in.Confirm(context.Background()); err != nil {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if r := loadRecord(dir); len(r.Tries) != 0 {
		t.Errorf("running 3.3.1 keeps its failures: %+v", r.Tries)
	}
}

// The kept folder is cleared before the staging folder takes its name,
// just before the swap: one that won't clear stops the install there, with
// nothing swapped, and the worker takes plays again. Once the swap is
// made, nothing moves the old app out of the kept folder but its put back
// or its settling, so the first start always checks the app in place.
func TestTheOldAppStaysWhereTheSwapPutIt(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.in.clearAway = func(dir, name string) error {
		if name == keptName {
			return errors.New("won't clear")
		}
		return clearAway(dir, name)
	}
	resumed := false
	err := ti.in.Install(context.Background(), "3.3.1", func(ctx context.Context) (func(), error) {
		return func() { resumed = true }, nil
	})
	if CodeOf(err) != CodeFailed || ti.mac.times("swap") != 0 || ti.installed() != "3.3.0" || !resumed {
		t.Errorf("a kept folder that won't clear: %v; %d swaps; installed %q; resumed %v", err, ti.mac.times("swap"), ti.installed(), resumed)
	}
	swapped := false
	ti.in.clearAway = func(dir, name string) error {
		if name == keptName && swapped {
			return errors.New("won't clear")
		}
		return clearAway(dir, name)
	}
	ti.in.Sys = &swapLooks{fakeMac: ti.mac, look: func() { swapped = true }}
	ti.later(2 * time.Hour)
	if err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	ti.in.Running = "3.3.1"
	ti.mac.fail["check-app"] = CodeNotSigned
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) || ti.installed() != "3.3.0" {
		t.Errorf("the first start: %v; installed %q", err, ti.installed())
	}
}

// The put back swaps in only the app the swap took out: another put in the
// kept folder's place (by another process of the person's account, in the
// app's way) is refused, and the start holds.
func TestOnlyTheKeptAppIsPutBack(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	ti.mac.fail["check-app"] = CodeNotSigned
	other := filepath.Join(dir, keptName, AppName)
	if err := os.Rename(other, other+".aside"); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, other, "3.3.0")
	swaps := ti.mac.times("swap")
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrHeld) || ti.mac.times("swap") != swaps || ti.installed() != "3.3.1" {
		t.Errorf("the first start: %v; %d swaps; installed %q", err, ti.mac.times("swap")-swaps, ti.installed())
	}
}

// failOnce fails the swap after the first n, once, having swapped nothing,
// and swaps as asked after.
type failOnce struct {
	*fakeMac
	n, swaps int
}

func (f *failOnce) Swap(from *os.File, name string, to *os.File, toName string) error {
	if f.swaps++; f.swaps == f.n+1 {
		return errors.New("the swap failed")
	}
	return f.fakeMac.Swap(from, name, to, toName)
}

// A put back whose swap failed having swapped nothing is never swapped
// again to undo it: the app's name still holds the copy, and the next try
// puts the old app back.
func TestAPutBackThatSwappedNothingIsLeftAsItIs(t *testing.T) {
	ti := newTestInstall(t)
	installKept(t, ti)
	ti.mac.fail["check-app"] = CodeNotSigned
	sys := &failOnce{fakeMac: ti.mac}
	ti.in.Sys = sys
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrHeld) || sys.swaps != 1 || ti.installed() != "3.3.1" {
		t.Errorf("the first start: %v; %d swaps; installed %q", err, sys.swaps, ti.installed())
	}
	ti.later(time.Minute)
	if err := ti.in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) || ti.installed() != "3.3.0" {
		t.Errorf("the next start: %v; installed %q", err, ti.installed())
	}
}

// The staging folder takes the kept one's name just before the swap only
// while it is still the folder held: another put at its name then stops
// the install, with nothing swapped.
func TestTheStagingFolderRenamedMustBeTheOneHeld(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	moved := false
	ti.in.clearAway = func(dir, name string) error {
		if name == keptName && ti.mac.times("sync") > 0 && !moved {
			moved = true
			stage := filepath.Join(dir, stageName)
			if err := os.Rename(stage, stage+".aside"); err != nil {
				t.Fatal(err)
			}
			writeVersion(t, filepath.Join(stage, AppName), "3.3.1")
		}
		return clearAway(dir, name)
	}
	err := ti.in.Install(context.Background(), "3.3.1", ti.quiesce)
	if CodeOf(err) != CodeNotSigned || ti.mac.times("swap") != 0 || ti.installed() != "3.3.0" {
		t.Errorf("Install: %v; %d swaps; installed %q", err, ti.mac.times("swap"), ti.installed())
	}
}

// A swap that can't be undone leaves the worker drained: what it runs is
// no longer at the app's name, and the next start, from the app in place,
// settles it.
func TestAStuckSwapLeavesTheWorkerDrained(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.mac.fail["swap"] = CodeFailed
	ti.mac.failAt["swap"] = 2
	resumed := 0
	quiesce := func(context.Context) (func(), error) { return func() { resumed++ }, nil }
	if err := ti.in.Install(context.Background(), "3.3.1", quiesce); !errors.Is(err, errStuck) || resumed != 0 {
		t.Errorf("%v; resumed %d times", err, resumed)
	}
}
