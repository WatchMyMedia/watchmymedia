package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/mgr"

	"watchmymedia/windows/internal/wintest"
)

func TestACommandLineRunsAProgramInTheFolderItNames(t *testing.T) {
	dir := `C:\Old Apps\WatchMyMedia`
	for cmd, want := range map[string]bool{
		`"C:\Old Apps\WatchMyMedia\WatchMyMedia.exe"`:              true,
		`"C:\Old Apps\WatchMyMedia\WatchMyMedia.exe" -service run`: true,
		`c:\old apps\watchmymedia\WatchMyMedia.exe -no-browser`:    true,
		`"C:\Old Apps\WatchMyMedia\Tools\WatchMyMedia.exe"`:        false,
		`"C:\Old Apps\WatchMyMedia Two\WatchMyMedia.exe"`:          false,
		`"C:\Old Apps\WatchMyMedia"`:                               false,
		`WatchMyMedia.exe`:                                         false,
		``:                                                         false,
	} {
		if got := runsFrom(cmd, dir); got != want {
			t.Errorf("runsFrom(%q) = %v, want %v", cmd, got, want)
		}
	}
}

// runEntry is the account sid's sign-in entry for WatchMyMedia, or "" for
// none, read from its registry, loaded for the look when it isn't.
func runEntry(t *testing.T, sid string) string {
	t.Helper()
	got := ""
	if err := withAccount(sid, func(_ string, user registry.Key) error {
		k, err := registry.OpenKey(user, runKey, registry.QUERY_VALUE)
		if err != nil {
			return nil
		}
		defer k.Close()
		got, _, _ = k.GetStringValue(runValue)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

// setRunEntry sets, or with "" removes, sid's sign-in entry.
func setRunEntry(t *testing.T, sid, cmd string) {
	t.Helper()
	ran := false
	if err := withAccount(sid, func(_ string, user registry.Key) error {
		ran = true
		k, _, err := registry.CreateKey(user, runKey, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		if cmd == "" {
			if err := k.DeleteValue(runValue); err != nil && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
				return err
			}
			return nil
		}
		return k.SetStringValue(runValue, cmd)
	}); err != nil || !ran {
		t.Fatalf("%s's registry: ran %v, %v", sid, ran, err)
	}
}

// keptFor is what HoldStarts kept of sid's entry, or "".
func keptFor(sid string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, heldStarts, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(sid)
	return v
}

// While a folder is replaced nothing in it starts by itself: its services
// start only when asked, and no account's sign-in starts it, signed in or
// not. Once installed, each entry is put back; an install moved to another
// folder takes the entries for the old one along; and nothing else's
// service or entry is touched.
func TestNothingInAFolderBeingReplacedStartsByItself(t *testing.T) {
	elevated(t)
	base := closedBase(t)
	dir, moved, other := filepath.Join(base, "Old"), filepath.Join(base, "New"), filepath.Join(base, "Other")
	in := func(d string) string { return `"` + filepath.Join(d, "WatchMyMedia.exe") + `"` }

	c := newHoldCase(t, dir, other)
	names, startType, signedIn, away := c.services, c.startType, c.signedIn, c.away
	for _, a := range []string{signedIn, away} {
		setRunEntry(t, a, in(dir))
	}

	if err := HoldStarts(dir); err != nil {
		t.Fatal(err)
	}
	if got := startType(names[0]); got != windows.SERVICE_DEMAND_START {
		t.Errorf("the service in the folder starts as %d, not only when asked", got)
	}
	if got := startType(names[1]); got != windows.SERVICE_AUTO_START {
		t.Errorf("a service elsewhere was changed to start as %d", got)
	}
	for _, a := range []string{signedIn, away} {
		if got := runEntry(t, a); got != "" {
			t.Errorf("%s still starts %s at sign-in", a, got)
		}
		if got := keptFor(a); got != in(dir) {
			t.Errorf("%s's entry was kept as %q", a, got)
		}
	}

	if err := ReleaseStarts(dir, ""); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{signedIn, away} {
		if got := runEntry(t, a); got != in(dir) || keptFor(a) != "" {
			t.Errorf("%s's entry is %q once installed, kept %q", a, got, keptFor(a))
		}
	}

	// Moved: entries for the old folder start the new one, and the old
	// folder holds nothing any more.
	if err := ReleaseStarts(moved, dir); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{signedIn, away} {
		if got := runEntry(t, a); got != in(moved) {
			t.Errorf("%s's entry is %q once moved", a, got)
		}
	}
	setRunEntry(t, away, in(other))
	if err := HoldStarts(moved); err != nil {
		t.Fatal(err)
	}
	if got := runEntry(t, away); got != in(other) || keptFor(away) != "" {
		t.Errorf("an entry for a program elsewhere was taken out: %q, kept %q", got, keptFor(away))
	}
	if got := runEntry(t, signedIn); got != "" {
		t.Errorf("held again, %s's entry is %q", signedIn, got)
	}
	if err := ReleaseStarts(moved, ""); err != nil {
		t.Fatal(err)
	}
	if got := runEntry(t, signedIn); got != in(moved) {
		t.Errorf("put back again, %s's entry is %q", signedIn, got)
	}
	if got := runEntry(t, away); got != in(other) {
		t.Errorf("an entry for a program elsewhere was changed: %q", got)
	}
	// Nothing kept: no key left for it.
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, heldStarts, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		k.Close()
		t.Error("the key for entries kept stayed once none was")
	}
}

// A hold that fails partway leaves things as they were: the services start
// with Windows again and each entry it took is back. What it can't put back
// stays held, its words say so, and the next install puts it back.
func TestAHoldThatFailsPartwayPutsBackWhatItHeld(t *testing.T) {
	elevated(t)
	dir := filepath.Join(closedBase(t), "Old")
	in := `"` + filepath.Join(dir, "WatchMyMedia.exe") + `"`
	c := newHoldCase(t, dir)
	accounts := []string{c.signedIn, c.away}
	broke := errors.New("The registry couldn't be written.")
	// Fails once the second entry is taken, and puts back none when told.
	failing := func(putBack bool) {
		took := 0
		holdFault = func(step, _ string) error {
			if step == "took" {
				if took++; took == 2 {
					return broke
				}
			}
			if step == "putting back" && !putBack {
				return broke
			}
			return nil
		}
	}
	t.Cleanup(func() { holdFault = nil })

	for _, a := range accounts {
		setRunEntry(t, a, in)
	}
	failing(true)
	err := HoldStarts(dir)
	if !errors.Is(err, broke) || err.Error() != broke.Error() {
		t.Fatalf("a hold put back whole failed with %v", err)
	}
	if got := c.startType(c.services[0]); got != windows.SERVICE_AUTO_START {
		t.Errorf("the service starts as %d after a hold that failed, not with Windows", got)
	}
	for _, a := range accounts {
		if got := runEntry(t, a); got != in || keptFor(a) != "" {
			t.Errorf("%s's entry is %q after a hold that failed, kept %q", a, got, keptFor(a))
		}
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, heldStarts, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		k.Close()
		t.Error("the key for entries kept stayed after a hold that failed")
	}

	failing(false)
	err = HoldStarts(dir)
	want := "The registry couldn't be written. WatchMyMedia's start at sign-in stays off until the installer runs again and finishes."
	if !errors.Is(err, broke) || err.Error() != want {
		t.Fatalf("a hold that couldn't put back the entries failed with %q, want %q", err, want)
	}
	if got := c.startType(c.services[0]); got != windows.SERVICE_AUTO_START {
		t.Errorf("the service starts as %d after a hold that failed, not with Windows", got)
	}
	for _, a := range accounts {
		if got := runEntry(t, a); got != "" || keptFor(a) != in {
			t.Errorf("%s's entry is %q, kept %q, when it couldn't be put back", a, got, keptFor(a))
		}
	}
	holdFault = nil
	if err := ReleaseStarts(dir, ""); err != nil {
		t.Fatal(err)
	}
	for _, a := range accounts {
		if got := runEntry(t, a); got != in || keptFor(a) != "" {
			t.Errorf("%s's entry is %q once installed again, kept %q", a, got, keptFor(a))
		}
	}
}

// holdCase is a PC with what HoldStarts holds, made for a test and gone
// when it ends: a service for each folder given, starting with Windows,
// as the only services HoldStarts looks at (and one not installed); this
// runner's account, signed in; and one with a profile, never.
type holdCase struct {
	services       []string
	signedIn, away string
	startType      func(name string) uint32
}

// holdCases numbers each holdCase's services, as one deleted may linger.
var holdCases int

func newHoldCase(t *testing.T, from ...string) holdCase {
	t.Helper()
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Disconnect() })
	holdCases++
	var names []string
	for i, d := range from {
		names = append(names, fmt.Sprintf("WatchMyMediaHold%d_%d_%d", os.Getpid(), holdCases, i))
		s, err := m.CreateService(names[i], filepath.Join(d, "WatchMyMedia.exe"), mgr.Config{StartType: mgr.StartAutomatic}, "-service", "run")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Delete(); s.Close() })
	}
	was := heldServices
	heldServices = append(slices.Clone(names), "WatchMyMediaHoldMissing")
	t.Cleanup(func() { heldServices = was })
	startType := func(name string) uint32 {
		t.Helper()
		s, err := m.OpenService(name)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		c, err := s.Config()
		if err != nil {
			t.Fatal(err)
		}
		return c.StartType
	}

	// This runner's account, signed in, and one with a profile, never.
	signedIn := me(t).String()
	mine := runEntry(t, signedIn)
	t.Cleanup(func() { setRunEntry(t, signedIn, mine) })
	name, sid := wintest.AddAccount(t, "Sam Example")
	wintest.AddProfile(t, name, sid)
	away := sid.String()
	// The keys this makes go when it ends, as later steps on the runner
	// check that nothing of WatchMyMedia's is installed.
	ours, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\WatchMyMedia`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	installed := err == nil
	if installed {
		ours.Close()
	}
	t.Cleanup(func() {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, heldStarts, registry.SET_VALUE|registry.WOW64_64KEY); err == nil {
			_ = k.DeleteValue(signedIn)
			_ = k.DeleteValue(away)
			k.Close()
		}
		_ = registry.DeleteKey(registry.LOCAL_MACHINE, heldStarts)
		if !installed {
			_ = registry.DeleteKey(registry.LOCAL_MACHINE, `Software\WatchMyMedia`)
		}
	})
	return holdCase{names, signedIn, away, startType}
}
