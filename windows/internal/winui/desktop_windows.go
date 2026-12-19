package winui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
func DesktopAction(action string, startAtLogin bool) error {
	exe, e := os.Executable()
	if e != nil {
		return e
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
// in sessions they are still signed in to, and never elevated (asUser).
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
// session's own, which the caller closes. Where the person's whole desktop
// runs elevated, as with UAC off or as the built-in Administrator, the
// session's token is an administrator's, and the app never runs as one: the
// copy is then a standard user's, as Windows makes for a person with UAC
// on: the same person, with Administrators only to deny access, without an
// administrator's privileges and at medium integrity. Skipping such a
// session instead left its icon gone after every update until the person
// signed in again (run 50498063443). how says which it was, for the log.
func asUser(session windows.Token) (token windows.Token, how string, err error) {
	if !session.IsElevated() {
		err = windows.DuplicateTokenEx(session, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &token)
		return token, "", err
	}
	// As UAC makes a standard user's token from an administrator's: every
	// administrator's group only to deny access, no privilege but the one
	// to pass through folders, and marked as a standard user's (LUA_TOKEN).
	groups, err := session.GetTokenGroups()
	if err != nil {
		return 0, "", fmt.Errorf("a standard user's token: %w", err)
	}
	var deny []windows.SIDAndAttributes
	for _, g := range groups.AllGroups() {
		if administrators(g.Sid) {
			deny = append(deny, windows.SIDAndAttributes{Sid: g.Sid})
		}
	}
	const disableMaxPrivilege, luaToken = 0x1, 0x4
	var first uintptr
	if len(deny) > 0 {
		first = uintptr(unsafe.Pointer(&deny[0]))
	}
	if r, _, e := createRestrictedToken.Call(uintptr(session), disableMaxPrivilege|luaToken, uintptr(len(deny)), first, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&token))); r == 0 {
		return 0, "", fmt.Errorf("a standard user's token: %w", e)
	}
	medium, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err == nil {
		label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: medium, Attributes: windows.SE_GROUP_INTEGRITY}}
		err = windows.SetTokenInformation(token, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size())
	}
	if err == nil && token.IsElevated() {
		err = fmt.Errorf("Windows left it elevated, with %s", stillAdmin(token))
	}
	if err != nil {
		token.Close()
		return 0, "", fmt.Errorf("a standard user's token: %w", err)
	}
	return token, " as a standard user, since its desktop runs elevated", nil
}

var createRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")

// administrators: a group whose members UAC runs as a standard user, as
// it lists them: the PC's own Administrators, Power Users and operators,
// an administrator signed in with a local account, and a domain's
// administrators and controllers.
func administrators(sid *windows.SID) bool {
	s := sid.String()
	if s == "S-1-5-114" {
		return true
	}
	if rid, ok := strings.CutPrefix(s, "S-1-5-32-"); ok {
		return slices.Contains([]string{"544", "547", "548", "549", "550", "551", "552", "554", "556", "557", "569"}, rid)
	}
	if strings.HasPrefix(s, "S-1-5-21-") {
		rid := s[strings.LastIndexByte(s, '-')+1:]
		return slices.Contains([]string{"498", "512", "516", "517", "518", "519", "520", "521"}, rid)
	}
	return false
}

// stillAdmin names what keeps a token elevated: its enabled
// administrators' groups and its privileges, for the log.
func stillAdmin(token windows.Token) string {
	var held []string
	if groups, err := token.GetTokenGroups(); err == nil {
		for _, g := range groups.AllGroups() {
			if administrators(g.Sid) && g.Attributes&windows.SE_GROUP_ENABLED != 0 {
				held = append(held, g.Sid.String())
			}
		}
	}
	var n uint32
	_ = windows.GetTokenInformation(token, windows.TokenPrivileges, nil, 0, &n)
	if n >= 4 {
		buf := make([]byte, n)
		if windows.GetTokenInformation(token, windows.TokenPrivileges, &buf[0], n, &n) == nil {
			privileges := (*windows.Tokenprivileges)(unsafe.Pointer(&buf[0]))
			held = append(held, fmt.Sprintf("%d privileges", privileges.PrivilegeCount))
		}
	}
	return "groups and privileges " + strings.Join(held, ", ")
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
