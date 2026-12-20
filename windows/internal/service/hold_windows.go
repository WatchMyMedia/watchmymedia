package service

import (
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// While the installer replaces an install folder the PC's users could
// change, nothing in it may start: not the services at the restart a stop
// asks for, nor anyone's tray at sign-in, since what is in the folder may
// not be what was installed. HoldStarts keeps them off; the install's own
// steps put them back once it has finished (ensureService, ReleaseStarts).

// heldStarts keeps, by SID, each account whose sign-in entry HoldStarts
// took out, until an install puts it back: in HKLM, which only SYSTEM and
// Administrators may change.
const heldStarts = `Software\WatchMyMedia\Held sign-in`

// runKey and runValue are an account's own entry that starts WatchMyMedia
// as it signs in (the tray's setLogin).
const runKey, runValue = `Software\Microsoft\Windows\CurrentVersion\Run`, "WatchMyMedia"

// profileList is where Windows lists the profile of each account that has
// signed in to this PC.
const profileList = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`

// heldServices are the services HoldStarts keeps from starting with Windows.
var heldServices = []string{Name, WorkerName}

// HoldStarts keeps everything that runs a program in dir from starting by
// itself: each of WatchMyMedia's services that does starts only when asked
// (demand), and each account's sign-in entry for one is taken out and kept
// in heldStarts, signed in or not. The install sets the services to start
// with Windows again (ensureService) and puts the entries back
// (ReleaseStarts) once it has finished; an install that stops leaves them
// so, and says so.
func HoldStarts(dir string) error {
	dir = filepath.Clean(dir)
	for _, name := range heldServices {
		if err := startOnDemand(name, dir); err != nil {
			return err
		}
	}
	held, _, err := registry.CreateKey(registry.LOCAL_MACHINE, heldStarts, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer held.Close()
	return eachAccount(func(sid string, user registry.Key) error {
		run, err := registry.OpenKey(user, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			return nil // no sign-in entries at all
		}
		defer run.Close()
		v, _, err := run.GetStringValue(runValue)
		if err != nil || !runsFrom(v, dir) {
			return nil
		}
		if err := held.SetStringValue(sid, v); err != nil {
			return err
		}
		return run.DeleteValue(runValue)
	})
}

// ReleaseStarts, once an install in dir has finished, puts back each
// account's sign-in entry HoldStarts kept, now for dir's WatchMyMedia.exe,
// unless the account has one again, and moves to dir each entry for a
// program in was, the folder WatchMyMedia was installed in before ("" or
// dir when it didn't move). An account whose registry can't be loaded now
// stays kept for the next install.
func ReleaseStarts(dir, was string) error {
	dir = filepath.Clean(dir)
	if was != "" {
		was = filepath.Clean(was)
	}
	moved := was != "" && !strings.EqualFold(was, dir)
	exe := `"` + filepath.Join(dir, "WatchMyMedia.exe") + `"`
	var kept []string
	held, err := registry.OpenKey(registry.LOCAL_MACHINE, heldStarts, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
	if err == nil {
		defer held.Close()
		if kept, err = held.ReadValueNames(0); err != nil {
			return err
		}
	}
	var seen []string
	err = eachAccount(func(sid string, user registry.Key) error {
		seen = append(seen, sid)
		isKept := slices.ContainsFunc(kept, func(k string) bool { return strings.EqualFold(k, sid) })
		if !isKept && !moved {
			return nil
		}
		run, _, err := registry.CreateKey(user, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer run.Close()
		v, _, has := run.GetStringValue(runValue)
		if (isKept && has != nil) || (moved && has == nil && runsFrom(v, was)) {
			if err := run.SetStringValue(runValue, exe); err != nil {
				return err
			}
		}
		if isKept {
			return held.DeleteValue(sid)
		}
		return nil
	})
	// An account no longer on this PC has no entry to put back.
	for _, sid := range kept {
		if err == nil && !slices.ContainsFunc(seen, func(s string) bool { return strings.EqualFold(s, sid) }) && !accountHere(sid) {
			_ = held.DeleteValue(sid)
		}
	}
	return err
}

// startOnDemand has the service name, when it runs a program in dir and
// starts with Windows, start only when asked. Not installed is nothing to
// do.
func startOnDemand(name, dir string) error {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return &stepError{"OpenSCManager", err}
	}
	defer windows.CloseServiceHandle(m)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	s, err := windows.OpenService(m, n, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_CHANGE_CONFIG)
	if err == windows.ERROR_SERVICE_DOES_NOT_EXIST {
		return nil
	}
	if err != nil {
		return &stepError{"OpenService", err}
	}
	defer windows.CloseServiceHandle(s)
	var need uint32
	buf := make([]byte, 8<<10)
	for {
		err = windows.QueryServiceConfig(s, (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&buf[0])), uint32(len(buf)), &need)
		if err != windows.ERROR_INSUFFICIENT_BUFFER {
			break
		}
		buf = make([]byte, need)
	}
	if err != nil {
		return &stepError{"QueryServiceConfig", err}
	}
	c := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&buf[0]))
	if c.StartType != windows.SERVICE_AUTO_START || !runsFrom(windows.UTF16PtrToString(c.BinaryPathName), dir) {
		return nil
	}
	if err := windows.ChangeServiceConfig(s, windows.SERVICE_NO_CHANGE, windows.SERVICE_DEMAND_START, windows.SERVICE_NO_CHANGE,
		nil, nil, nil, nil, nil, nil, nil); err != nil {
		return &stepError{"ChangeServiceConfig", err}
	}
	return nil
}

// runsFrom: the command line cmd, as a sign-in entry or a service holds
// it, runs a program in dir.
func runsFrom(cmd, dir string) bool {
	exe := strings.TrimSpace(cmd)
	if rest, ok := strings.CutPrefix(exe, `"`); ok {
		exe, _, _ = strings.Cut(rest, `"`)
	} else if i := strings.Index(strings.ToLower(exe), ".exe"); i >= 0 {
		exe = exe[:i+len(".exe")]
	}
	return exe != "" && filepath.IsAbs(exe) && strings.EqualFold(filepath.Dir(filepath.Clean(exe)), dir)
}

// eachAccount runs fn on the registry of each person's account that has a
// profile on this PC (local, domain, Microsoft or Entra; not Windows'
// own): where it is signed in, its own; otherwise its profile's
// NTUSER.DAT, loaded for fn and unloaded after. An account whose registry
// can't be loaded is passed over.
func eachAccount(fn func(sid string, user registry.Key) error) error {
	list, err := registry.OpenKey(registry.LOCAL_MACHINE, profileList, registry.ENUMERATE_SUB_KEYS|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	sids, err := list.ReadSubKeyNames(0)
	list.Close()
	if err != nil {
		return err
	}
	for _, sid := range sids {
		if !strings.HasPrefix(sid, "S-1-5-21-") && !strings.HasPrefix(sid, "S-1-12-1-") {
			continue
		}
		if err := withAccount(sid, fn); err != nil {
			return err
		}
	}
	return nil
}

const userKeyAccess = registry.QUERY_VALUE | registry.SET_VALUE | registry.CREATE_SUB_KEY | registry.ENUMERATE_SUB_KEYS

// withAccount runs fn on sid's registry, loading it when it isn't.
func withAccount(sid string, fn func(sid string, user registry.Key) error) error {
	if k, err := registry.OpenKey(registry.USERS, sid, userKeyAccess); err == nil {
		defer k.Close()
		return fn(sid, k)
	}
	file := profileHive(sid)
	if file == "" {
		return nil
	}
	mount := "WatchMyMedia " + sid
	// Loading another account's registry takes both.
	enablePrivileges("SeBackupPrivilege", "SeRestorePrivilege")
	_ = unloadHive(mount) // one an earlier run left
	if loadHive(mount, file) != nil {
		return nil
	}
	defer unloadHive(mount)
	k, err := registry.OpenKey(registry.USERS, mount, userKeyAccess)
	if err != nil {
		return nil
	}
	err = fn(sid, k)
	k.Close() // before the hive is unloaded
	return err
}

// profileHive is sid's NTUSER.DAT, as its profile in profileList says, or
// "" when it has none.
func profileHive(sid string) string {
	p, err := registry.OpenKey(registry.LOCAL_MACHINE, profileList+`\`+sid, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer p.Close()
	dir, _, err := p.GetStringValue("ProfileImagePath")
	if err != nil || dir == "" {
		return ""
	}
	if dir, err = registry.ExpandString(dir); err != nil {
		return ""
	}
	return filepath.Join(dir, "NTUSER.DAT")
}

// accountHere: sid has a profile on this PC.
func accountHere(sid string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, profileList+`\`+sid, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

var (
	regLoadKey   = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegLoadKeyW")
	regUnLoadKey = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegUnLoadKeyW")
)

// loadHive loads the registry file as HKEY_USERS\name (RegLoadKey).
func loadHive(name, file string) error {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	if r, _, _ := regLoadKey.Call(uintptr(windows.HKEY_USERS), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(f))); r != 0 {
		return windows.Errno(r)
	}
	return nil
}

// unloadHive unloads HKEY_USERS\name, which loadHive loaded.
func unloadHive(name string) error {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if r, _, _ := regUnLoadKey.Call(uintptr(windows.HKEY_USERS), uintptr(unsafe.Pointer(n))); r != 0 {
		return windows.Errno(r)
	}
	return nil
}
