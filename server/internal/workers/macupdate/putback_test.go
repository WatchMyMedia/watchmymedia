//go:build unix

package macupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

// keptProgram has the installer run as the kept app's own program: the
// version swapped out, from the kept folder, as the Mac app starts
// worker-update --put-back.
func keptProgram(ti *testInstall, dir string) {
	ti.in.Running = "3.3.0"
	ti.in.App = filepath.Join(dir, keptName, AppName)
}

// The Mac app, refusing the worker program of the app put in place, has
// the kept app's program put it back: the old app is back at the app's
// name (the record's, not the program's own), the refused one is removed
// with the kept folder, and its version is recorded as failed, not_signed
// with helper, backing off as any failure does.
func TestPutBackPutsTheKeptAppBack(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	installed := ti.in.App
	keptProgram(ti, dir)
	if err := ti.in.PutBack(context.Background(), "v3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	if ti.installed() != "3.3.0" || ti.in.App != installed {
		t.Errorf("installed %q at %s", ti.installed(), ti.in.App)
	}
	r := loadRecord(dir)
	if tr := r.try("3.3.1"); r.Kept != nil || tr == nil || tr.Tries != 1 || tr.Code != CodeNotSigned || tr.Detail != DetailHelper || !tr.NextTry.After(ti.now) {
		t.Errorf("record %+v, try %+v", r, tr)
	}
	if _, err := os.Lstat(filepath.Join(dir, keptName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refused app is still kept: %v", err)
	}
	// A worker of the refused app that comes to its check only now stops.
	late := *ti.in
	late.Running = "3.3.1"
	if err := late.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("a start of the refused app after the put back: %v", err)
	}
	if err := ti.in.Confirm(context.Background()); err != nil {
		t.Errorf("a start of the app put back: %v", err)
	}
	if p := r.Progress("3.3.1", ti.now); p.State != StateFailed || p.Error != CodeNotSigned || p.Detail != DetailHelper || p.RetryAt.IsZero() {
		t.Errorf("the old worker would say %+v", p)
	}
}

// Only the version kept is put back, and only by the program it replaced;
// anything else is refused with nothing swapped.
func TestPutBackOnlyForTheVersionKept(t *testing.T) {
	ti := newTestInstall(t)
	ti.in.Running = "3.3.0"
	if err := ti.in.PutBack(context.Background(), "3.3.1", ti.quiesce); !errors.Is(err, ErrNothingToPutBack) {
		t.Errorf("nothing kept: %v", err)
	}
	dir := installKept(t, ti)
	for _, tc := range []struct{ running, asked string }{{"3.3.0", "3.3.2"}, {"3.3.1", "3.3.1"}, {"3.3.2", "3.3.1"}} {
		keptProgram(ti, dir)
		ti.in.Running = tc.running
		swaps := ti.mac.times("swap")
		if err := ti.in.PutBack(context.Background(), tc.asked, ti.quiesce); !errors.Is(err, ErrNothingToPutBack) || ti.mac.times("swap") != swaps {
			t.Errorf("%s asked for %s: %v; %d swaps", tc.running, tc.asked, err, ti.mac.times("swap")-swaps)
		}
	}
	if r := loadRecord(dir); r.Kept == nil || r.try("3.3.1") != nil || ti.installed() != "3.3.1" {
		t.Errorf("record %+v; installed %q", r, ti.installed())
	}
}

// The put back waits for the app to quit, and swaps out only the copy the
// install put there: an app put at the app's name since stays, kept and
// all, and nothing is recorded.
func TestPutBackWaitsAndTakesOutOnlyTheCopy(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	installed := ti.in.App
	keptProgram(ti, dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	never := func(ctx context.Context) (func(), error) { <-ctx.Done(); return nil, ctx.Err() }
	if err := ti.in.PutBack(ctx, "3.3.1", never); !errors.Is(err, context.Canceled) || ti.mac.times("swap") != 1 {
		t.Errorf("the app never quit: %v; %d swaps", err, ti.mac.times("swap"))
	}
	if err := os.Rename(installed, installed+".aside"); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, installed, "3.3.2")
	keptProgram(ti, dir)
	if err := ti.in.PutBack(context.Background(), "3.3.1", ti.quiesce); err == nil || ti.mac.times("swap") != 1 || ti.installed() != "3.3.2" {
		t.Errorf("another app at the name: %v; %d swaps; installed %q", err, ti.mac.times("swap"), ti.installed())
	}
	if r := loadRecord(dir); r.Kept == nil || r.try("3.3.1") != nil || versionAt(filepath.Join(dir, keptName, AppName)) != "3.3.0" {
		t.Errorf("record %+v", r)
	}
}

// A put back whose swap fails is recorded once and leaves the app kept, for
// the Mac app to ask again; the next one puts it back with no second
// failure.
func TestAPutBackThatFailsIsAskedAgain(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	keptProgram(ti, dir)
	ti.mac.fail["swap"] = CodeFailed
	if err := ti.in.PutBack(context.Background(), "3.3.1", ti.quiesce); err == nil || ti.installed() != "3.3.1" {
		t.Fatalf("%v; installed %q", err, ti.installed())
	}
	if r := loadRecord(dir); r.Kept == nil || !r.Kept.Failed || r.try("3.3.1") == nil || r.try("3.3.1").Tries != 1 {
		t.Errorf("record %+v", r)
	}
	delete(ti.mac.fail, "swap")
	keptProgram(ti, dir)
	if err := ti.in.PutBack(context.Background(), "3.3.1", ti.quiesce); err != nil || ti.installed() != "3.3.0" {
		t.Errorf("%v; installed %q", err, ti.installed())
	}
	if r := loadRecord(dir); r.Kept != nil || r.try("3.3.1").Tries != 1 {
		t.Errorf("record %+v", r)
	}
}

// A put back waits for the installer's lock, held by another start, goes
// on once it is let go, and goes no further when stopped while it waits.
func TestPutBackWaitsForTheLock(t *testing.T) {
	ti := newTestInstall(t)
	dir := installKept(t, ti)
	synctest.Test(t, func(t *testing.T) {
		keptProgram(ti, dir)
		unlock, err := lock(dir)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 3*confirmPoll)
		defer cancel()
		if err := ti.in.PutBack(ctx, "3.3.1", ti.quiesce); !errors.Is(err, context.DeadlineExceeded) || ti.installed() != "3.3.1" {
			t.Errorf("%v; installed %q", err, ti.installed())
		}
		go func() {
			time.Sleep(confirmPoll)
			unlock()
		}()
		if err := ti.in.PutBack(t.Context(), "3.3.1", ti.quiesce); err != nil || ti.installed() != "3.3.0" {
			t.Errorf("once let go: %v; installed %q", err, ti.installed())
		}
	})
}
