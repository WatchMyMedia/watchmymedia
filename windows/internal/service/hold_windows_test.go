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

	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	names := []string{fmt.Sprintf("WatchMyMediaHoldTest%d", os.Getpid()), fmt.Sprintf("WatchMyMediaHoldOther%d", os.Getpid())}
	for i, from := range []string{dir, other} {
		s, err := m.CreateService(names[i], filepath.Join(from, "WatchMyMedia.exe"), mgr.Config{StartType: mgr.StartAutomatic}, "-service", "run")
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
