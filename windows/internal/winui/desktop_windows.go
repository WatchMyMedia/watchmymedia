package winui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"watchmymedia/windows/internal/service"
)

// DesktopAction runs only our own executable under the desktop shell's token.
// An installer elevated with another account must not use its own HKCU/AppData.
// Fail closed if no interactive shell/token exists; never start the server elevated.
//
// tray is the WatchMyMedia.exe each user runs: the installed one, which
// the installer names when it runs this from its own copy.
func DesktopAction(action, tray string, startAtLogin bool) error {
	exe := tray
	if exe == "" {
		return errors.New("no WatchMyMedia.exe to run")
	}
	args := []string{exe, "-no-browser"}
	switch action {
	case "start":
		args = []string{exe}
		if startAtLogin {
			args = append(args, "-enable-login")
		}
	case "startup":
		args = append(args, "-configure-login")
		if startAtLogin {
			args = append(args, "-enable-login")
		} else {
			args = append(args, "-disable-login")
		}
	case "stop":
		args = append(args, "-quit")
	case "reopen":
		// The trays an install quit, as it fails or after it.
		args = []string{exe}
	case "uninstall":
		args = append(args, "-disable-login", "-quit", "-leave")
	case "remove-data":
		args = append(args, "-disable-login", "-quit", "-leave", "-remove-data")
	default:
		return fmt.Errorf("unknown desktop action %q", action)
	}
	// The update task's installer runs as SYSTEM, in no one's session.
	if system() {
		switch action {
		case "stop":
			return quitEverySession(exe, args)
		case "start", "reopen":
			return reopenSessions(exe)
		}
	}
	shell := call(user32.NewProc("GetShellWindow"))
	if shell == 0 {
		return fmt.Errorf("no signed-in Windows desktop; start WatchMyMedia from its Start menu shortcut")
	}
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(shell, uintptr(unsafe.Pointer(&pid)))
	process, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if e = windows.OpenProcessToken(process, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY, &token); e != nil {
		return e
	}
	defer token.Close()
	desktopUser, e := token.GetTokenUser()
	if e != nil {
		return e
	}
	var session uint32
	if e = windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); e != nil {
		return e
	}
	mine := fmt.Sprintf("%d %s", session, desktopUser.User.Sid)
	switch action {
	case "stop":
		// Opened again if the install fails, or as it ends.
		var quit []string
		if ps, e := processes(); e == nil && len(inSession(busy(ps, filepath.Dir(exe), uint32(os.Getpid()), servicePIDs()), session)) > 0 {
			quit = []string{mine}
		}
		_ = setReopen(quit)
	case "reopen":
		if !slices.Contains(reopening(), mine) {
			return nil
		}
		fallthrough
	case "start":
		_ = setReopen(nil)
		action = "start"
	}
	if token.IsElevated() && action == "start" {
		return fmt.Errorf("the Windows desktop is elevated; refusing to start an administrator server")
	}
	// When the caller already is the desktop user, no token transition is needed
	// for stop/configuration. This also supports administration on hosted CI.
	currentUser, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return e
	}
	if currentUser.User.Sid.String() == desktopUser.User.Sid.String() && action != "start" {
		// The tray is asked to quit from here, the installer's own copy:
		// the folder's program, which this runs elevated, may be one the
		// PC's users changed, before the installer moves their folder
		// aside.
		if action == "stop" {
			return QuitExisting()
		}
		cmd := exec.Command(exe, args[1:]...)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		return cmd.Run()
	}
	var primary windows.Token
	if e = windows.DuplicateTokenEx(token, windows.TOKEN_ALL_ACCESS, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); e != nil {
		return e
	}
	defer primary.Close()
	var environment *uint16
	if e = windows.CreateEnvironmentBlock(&environment, primary, false); e != nil {
		return e
	}
	defer windows.DestroyEnvironmentBlock(environment)
	si := windows.StartupInfo{Desktop: u16(`winsta0\default`)}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	command := windows.ComposeCommandLine(args)
	r, _, e := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateProcessWithTokenW").Call(uintptr(primary), 1, uintptr(unsafe.Pointer(u16(exe))), uintptr(unsafe.Pointer(u16(command))), windows.CREATE_UNICODE_ENVIRONMENT, uintptr(unsafe.Pointer(environment)), uintptr(unsafe.Pointer(u16(filepath.Dir(exe)))), uintptr(unsafe.Pointer(&si)), uintptr(unsafe.Pointer(&pi)))
	if r == 0 {
		return fmt.Errorf("launch as desktop user: %w", e)
	}
	windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)
	if action != "start" {
		result, e := windows.WaitForSingleObject(pi.Process, 15000)
		if e != nil {
			return e
		}
		if result == uint32(windows.WAIT_TIMEOUT) {
			return fmt.Errorf("desktop action timed out")
		}
		var code uint32
		if e = windows.GetExitCodeProcess(pi.Process, &code); e != nil {
			return e
		}
		if code != 0 {
			return fmt.Errorf("desktop action failed (exit %d)", code)
		}
	}
	return nil
}

// Wait for the instance handle to disappear, not just for the quit signal to
// be accepted. The installer can then replace the executable without a race.
func waitForQuit() error {
	name, e := objectName("instance")
	if e != nil {
		return e
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		h, e := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
		if e == windows.ERROR_FILE_NOT_FOUND {
			return nil
		}
		if e != nil {
			return e
		}
		windows.CloseHandle(h)
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("WatchMyMedia did not finish shutting down")
}

func ConfigureLogin(on bool) error { return setLogin(on) }

// system: this runs as SYSTEM, as the update task does.
func system() bool {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && u.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
}

// The trays an install quit, "<session> <user's SID>" each, kept where only
// administrators write, to be opened again after it.
const reopenKey, reopenValue = `SOFTWARE\WatchMyMedia`, "Reopen"

func reopening() []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, reopenKey, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	v, _, _ := k.GetStringsValue(reopenValue)
	return v
}

func setReopen(v []string) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, reopenKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if len(v) == 0 {
		if err = k.DeleteValue(reopenValue); errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			err = nil
		}
		return err
	}
	return k.SetStringsValue(reopenValue, v)
}

// quitEverySession quits the tray in each session that has one, as its
// user (args: -quit, which waits until it is gone), and keeps which, to
// open them again after.
func quitEverySession(exe string, args []string) error {
	ps, err := processes()
	if err != nil {
		return err
	}
	trays := busy(ps, filepath.Dir(exe), uint32(os.Getpid()), servicePIDs())
	var quit []string
	defer func() { _ = setReopen(quit) }()
	return eachSession(func(session uint32, user string, token windows.Token) error {
		if len(inSession(trays, session)) == 0 {
			return nil
		}
		quit = append(quit, fmt.Sprintf("%d %s", session, user))
		p, err := startAs(token, exe, args, windows.CREATE_NO_WINDOW)
		if err != nil {
			return fmt.Errorf("quit WatchMyMedia in session %d: %w", session, err)
		}
		if r, err := windows.WaitForSingleObject(p, 15000); err != nil || r != windows.WAIT_OBJECT_0 {
			windows.CloseHandle(p)
			return fmt.Errorf("WatchMyMedia in session %d didn't quit", session)
		}
		if code := exitCode(p); code != 0 { // closes p
			return fmt.Errorf("WatchMyMedia in session %d didn't quit (exit %d)", session, code)
		}
		service.UpdateLog(fmt.Sprintf("Closed WatchMyMedia in session %d for the install", session))
		return nil
	})
}

// reopenSessions opens the trays an install quit again, as their users,
// in sessions they are still signed in to, with each session's own token
// (asUser).
func reopenSessions(exe string) error {
	want := reopening()
	_ = setReopen(nil)
	return eachSession(func(session uint32, user string, theirs windows.Token) error {
		if !slices.Contains(want, fmt.Sprintf("%d %s", session, user)) {
			return nil
		}
		token, how, err := asUser(theirs)
		if err != nil {
			service.UpdateLog(fmt.Sprintf("Couldn't open WatchMyMedia again in session %d: %v", session, err))
			return err
		}
		defer token.Close()
		// Not ended with the update task: away from its job, where Windows
		// allows.
		p, err := startAs(token, exe, []string{exe}, windows.CREATE_BREAKAWAY_FROM_JOB)
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			how += ", in the update task's job, which Windows wouldn't let it leave"
			p, err = startAs(token, exe, []string{exe}, 0)
		}
		if err != nil {
			service.UpdateLog(fmt.Sprintf("Couldn't open WatchMyMedia again in session %d: %v", session, err))
			return err
		}
		windows.CloseHandle(p)
		service.UpdateLog(fmt.Sprintf("Opened WatchMyMedia again in session %d%s", session, how))
		return nil
	})
}

// asUser is the token a tray opens with in a session: a copy of the
// session's own, as Windows gives it (WTSQueryUserToken), which the caller
// closes. Under UAC that is the person's standard user token. Where their
// whole desktop runs elevated (UAC off, the built-in Administrator, CI's
// runner) it is their administrator's, as the tray they had ran and as it
// would after they signed in again: never SYSTEM's, never the linked
// elevated token, never raised. A standard user's token made from it
// there couldn't show the tray at all: Windows refuses its notification-
// area icon ("Access is denied", run 50585111054), and such a tray stopped
// on that error without a quit event, so the next install stopped for it
// (run 50581192955). how says which it was, for the log.
func asUser(session windows.Token) (token windows.Token, how string, err error) {
	if err = windows.DuplicateTokenEx(session, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &token); err != nil {
		return 0, "", err
	}
	if token.IsElevated() {
		how = ", elevated as everything on its desktop runs"
	}
	return token, how, nil
}

// eachSession calls f for each signed-in session, with its user's token,
// until one fails.
func eachSession(f func(session uint32, user string, token windows.Token) error) error {
	var sessions *windows.WTS_SESSION_INFO
	var count uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &sessions, &count); err != nil {
		return err
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(sessions)))
	for _, s := range unsafe.Slice(sessions, count) {
		var token windows.Token
		if windows.WTSQueryUserToken(s.SessionID, &token) != nil {
			continue // no one is signed in to it
		}
		u, err := token.GetTokenUser()
		if err == nil {
			err = f(s.SessionID, u.User.Sid.String(), token)
		}
		token.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// startAs starts exe with args as token's user, in their session and on
// their desktop.
func startAs(token windows.Token, exe string, args []string, flags uint32) (windows.Handle, error) {
	var env *uint16
	if err := windows.CreateEnvironmentBlock(&env, token, false); err != nil {
		return 0, err
	}
	defer windows.DestroyEnvironmentBlock(env)
	si := windows.StartupInfo{Desktop: u16(`winsta0\default`)}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	err := windows.CreateProcessAsUser(token, u16(exe), u16(windows.ComposeCommandLine(args)), nil, nil, false,
		flags|windows.CREATE_UNICODE_ENVIRONMENT, env, u16(filepath.Dir(exe)), &si, &pi)
	if err != nil {
		return 0, err
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}
