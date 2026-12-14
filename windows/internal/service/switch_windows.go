package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Switching moves a person's server into the service and back. It runs
// elevated, perhaps as another administrator than the person (a standard
// account is asked for an administrator's password), so everything that
// belongs to the person's own account (their data folder, their mapped
// drive letters) comes in a Prep made as them first.

const answerWithin = 2 * time.Minute

var (
	mpr               = windows.NewLazySystemDLL("mpr.dll")
	wnetGetConnection = mpr.NewProc("WNetGetConnectionW")
)

// Prepare is what switching needs from the account it runs as: its data
// folder (from), whether a server is in it, its port, its libraries'
// folders as the server lists them, and the drive letters among them that
// this account mapped to a share.
func Prepare(from, server string) (Prep, error) {
	p := Prep{Port: 27587}
	if b, err := os.ReadFile(filepath.Join(from, "tray-port")); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && n > 0 && n < 65536 {
			p.Port = n
		}
	}
	if _, err := os.Stat(filepath.Join(from, dbFile)); err != nil {
		p.Folders = []Folder{}
		return p, nil
	}
	p.From, p.Bytes = from, Size(from)
	cmd := exec.Command(server, "folders")
	cmd.Env = append(os.Environ(), "WATCHMYMEDIA_DATA_DIR="+from)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return p, fmt.Errorf("list the libraries' folders: %w", err)
	}
	if err := json.Unmarshal(out, &p.Folders); err != nil {
		return p, fmt.Errorf("list the libraries' folders: %w", err)
	}
	seen := map[string]bool{}
	for _, f := range p.Folders {
		letter := DriveLetter(f.Path)
		if letter == "" || seen[letter] {
			continue
		}
		seen[letter] = true
		if remote := mappedRemote(letter); remote != "" {
			p.Drives = append(p.Drives, Drive{Drive: letter, Remote: remote})
		}
	}
	return p, nil
}

// mappedRemote is the share a letter is mapped to in this account, or "".
func mappedRemote(letter string) string {
	root, _ := windows.UTF16PtrFromString(letter + `\`)
	if windows.GetDriveType(root) != windows.DRIVE_REMOTE {
		return ""
	}
	name, _ := windows.UTF16PtrFromString(letter)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if r, _, _ := wnetGetConnection.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		return ""
	}
	remote := windows.UTF16ToString(buf)
	if !strings.HasPrefix(remote, `\\`) {
		return ""
	}
	return remote
}

// prepFile is -service prep: Prepare as this account into o.Prep.
func prepFile(o Options) error {
	if o.Prep == "" {
		return errors.New("-service prep needs -prep")
	}
	from := o.MigrateFrom
	if from == "" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return errors.New("windows did not provide Local AppData")
		}
		from = filepath.Join(base, Name)
	}
	p, err := Prepare(from, o.Server)
	if err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return os.WriteFile(o.Prep, b, 0o600)
}

// hasServer: a data folder holds a server's database.
func hasServer(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, dbFile))
	return err == nil
}

// failure is a switch that went back: what to tell people and the
// reference for the logs.
type failure struct {
	stage, message string
	err            error
}

func (f *failure) Error() string { return f.message + " (" + f.err.Error() + ")" }
func (f *failure) Unwrap() error { return f.err }

// switchTo is -service switch: make the service and its account, copy the
// person's data into it, give it their folders and start it, and put
// everything back as it was if any of that fails. The person's own server
// is stopped before and their data folder is left for them to remove once
// this succeeds (Cleanup), so a failure never leaves two copies that differ
// or none.
func switchTo(o Options) error {
	enablePrivileges("SeBackupPrivilege", "SeRestorePrivilege", "SeTakeOwnershipPrivilege")
	prog := Progress{Stage: StageMake, Done: []string{StageStop}}
	report := func() { WriteProgress(o.Progress, prog) }
	var prep Prep
	var err error
	switch {
	case o.Prep != "":
		var b []byte
		if b, err = os.ReadFile(o.Prep); err == nil {
			err = json.Unmarshal(b, &prep)
		}
	case o.FromDesktop:
		prep, err = prepareAsDesktopUser(o.Server)
	default:
		err = errors.New("-service switch needs -prep or -from-desktop")
	}
	if err != nil {
		return finish(o.Progress, prog, &failure{StageMake, "Couldn't read what to switch.", err}, false)
	}
	if o.Port == 0 {
		o.Port = prep.Port
	}
	prog.Total, prog.Port = prep.Bytes, o.Port
	report()
	if prep.From != "" && hasServer(o.DataDir) {
		return finish(o.Progress, prog, &failure{StageMake,
			"The service's folder, " + o.DataDir + ", already holds a server's data from an earlier install. Two libraries are never merged: remove one before switching.",
			errors.New("data in both places")}, false)
	}
	undo := rollback{dataDir: o.DataDir}
	if st, err := Query(); err == nil && !st.Installed {
		undo.made = true
	}
	if err := makeService(o.Server, o.DataDir, o.Port); err != nil {
		undo.run()
		return finish(o.Progress, prog, &failure{StageMake, "Windows refused to make the WatchMyMedia service. A policy on this PC may stop new services.", err}, true)
	}
	prog.Done, prog.Stage = append(prog.Done, StageMake), StageMove
	report()
	if prep.From != "" {
		undo.copied = true
		last := time.Now()
		err := migrate(prep.From, o.DataDir, nil, func(n int64) {
			prog.Bytes += n
			if time.Since(last) > 250*time.Millisecond {
				last = time.Now()
				report()
			}
		})
		if err != nil {
			undo.run()
			return finish(o.Progress, prog, &failure{StageMove, "Your library data couldn't be copied to " + o.DataDir + ".", &stepError{"CopyFile", err}}, true)
		}
	}
	prog.Done, prog.Stage = append(prog.Done, StageMove), StageFolders
	report()
	if len(prep.Drives) > 0 {
		b, err := json.Marshal(prep.Drives)
		if err == nil {
			err = os.WriteFile(filepath.Join(o.DataDir, "drive-map.json"), b, 0o600)
		}
		if err != nil {
			undo.run()
			return finish(o.Progress, prog, &failure{StageFolders, "Couldn't save which drive letters become network paths.", &stepError{"WriteFile", err}}, true)
		}
	}
	for _, f := range prep.Local() {
		// A folder that's gone or can't be changed is the server's to
		// report, as for any folder it can't read; the switch goes on.
		if _, err := os.Stat(f.Path); err != nil {
			continue
		}
		if err := Grant(f.Path, f.Write); err == nil {
			undo.granted = append(undo.granted, f.Path)
		}
	}
	prog.Done, prog.Stage = append(prog.Done, StageFolders), StageStart
	report()
	if err := startAndAnswer(o.Port); err != nil {
		undo.run()
		msg := "The service stopped as soon as it started."
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "The service didn't answer within 2 minutes."
		}
		return finish(o.Progress, prog, &failure{StageStart, msg, err}, true)
	}
	prog.Done, prog.Stage = append(prog.Done, StageStart), ""
	if st, err := Query(); err == nil && st.Port != 0 {
		prog.Port = st.Port
	}
	if o.FromDesktop && prep.From != "" {
		// The installer's switch: the person's own copy goes, as the
		// tray removes it after its own switch.
		_ = runAsDesktopUser(o.Server, "-service", "cleanup", "-data-dir", prep.From)
	}
	return finish(o.Progress, prog, nil, false)
}

// startAndAnswer starts the service and waits for it to answer on its
// port. A port another app has isn't a failure: the service runs and waits
// for it, and the tray offers another.
func startAndAnswer(port int) error {
	if err := Start(); err != nil {
		return &stepError{"StartService", err}
	}
	ctx, cancel := context.WithTimeout(context.Background(), answerWithin)
	defer cancel()
	for {
		st, err := Query()
		if err != nil {
			return &stepError{"QueryServiceStatus", err}
		}
		if st.State == "stopped" {
			return &stepError{"StartService", fmt.Errorf("stopped with exit %d, service exit %d", st.ExitCode, st.Specific)}
		}
		if st.Conflict {
			return nil
		}
		if st.Listening {
			if _, err := serverInfo(st.Port); err == nil {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// rollback puts back what a switch to the service did.
type rollback struct {
	dataDir string
	made    bool // the service didn't exist before
	copied  bool // the data folder held no server before
	granted []string
}

func (r rollback) run() {
	if r.made {
		_ = deleteService()
	} else {
		_ = Stop()
	}
	for _, p := range r.granted {
		_ = Revoke(p)
	}
	if r.copied {
		_ = forceRemoveAll(r.dataDir, "Logs")
	}
}

// finish reports the end of a switch, and returns its error for the exit
// code.
func finish(path string, p Progress, err error, rolledBack bool) error {
	p.Finished, p.OK = true, err == nil
	if err != nil {
		var f *failure
		if errors.As(err, &f) {
			p.Stage, p.Message = f.stage, f.message
		} else {
			p.Message = err.Error()
		}
		p.Reference = strings.TrimPrefix(reference(err)+" · "+time.Now().Format("2 Jan 2006, 3:04 PM"), " · ")
		p.RolledBack = rolledBack
	}
	WriteProgress(path, p)
	return err
}

// switchBack is -service switch-back: stop the service, copy its data into
// the person's own folder (o.To), take back the access given to their
// folders, and remove the service and the data it kept. The tray then
// starts the person's own server on the copy.
func switchBack(o Options) error {
	enablePrivileges("SeBackupPrivilege", "SeRestorePrivilege", "SeTakeOwnershipPrivilege")
	prog := Progress{Stage: StageStart}
	report := func() { WriteProgress(o.Progress, prog) }
	if o.To == "" {
		return finish(o.Progress, prog, &failure{StageStart, "No folder to move the library to.", errors.New("-service switch-back needs -to")}, false)
	}
	if hasServer(o.To) {
		return finish(o.Progress, prog, &failure{StageStart,
			o.To + " already holds a server's data. Two libraries are never merged: remove one before switching.",
			errors.New("data in both places")}, false)
	}
	st, err := Query()
	if err != nil || !st.Installed {
		return finish(o.Progress, prog, &failure{StageStart, "The WatchMyMedia service isn't installed.", errors.Join(err, errors.New("no service"))}, false)
	}
	port := st.Port
	prog.Total, prog.Port = Size(o.DataDir), port
	report()
	// The folders, before the service stops, for taking back their access.
	var folders []Folder
	if p, err := Prepare(o.DataDir, o.Server); err == nil {
		folders = p.Folders
	}
	if err := Stop(); err != nil {
		return finish(o.Progress, prog, &failure{StageStart, "Windows didn't stop the service.", &stepError{"ControlService", err}}, false)
	}
	prog.Done, prog.Stage = []string{StageStart}, StageMove
	report()
	if err := os.MkdirAll(o.To, 0o700); err != nil {
		_ = Start()
		return finish(o.Progress, prog, &failure{StageMove, "Couldn't make " + o.To + ".", &stepError{"CreateDirectory", err}}, true)
	}
	last := time.Now()
	err = MigrateBack(o.DataDir, o.To, func(n int64) {
		prog.Bytes += n
		if time.Since(last) > 250*time.Millisecond {
			last = time.Now()
			report()
		}
	})
	if err == nil {
		err = os.WriteFile(filepath.Join(o.To, "tray-port"), []byte(strconv.Itoa(port)+"\n"), 0o600)
	}
	if err != nil {
		_ = removeServerData(o.To)
		_ = Start()
		return finish(o.Progress, prog, &failure{StageMove, "The library data couldn't be copied to " + o.To + ". The service is running again.", &stepError{"CopyFile", err}}, true)
	}
	prog.Done, prog.Stage = append(prog.Done, StageMove), StageFolders
	report()
	for _, f := range folders {
		if DriveLetter(f.Path) != "" {
			_ = Revoke(f.Path)
		}
	}
	prog.Done, prog.Stage = append(prog.Done, StageFolders), StageMake
	report()
	if err := deleteService(); err != nil {
		return finish(o.Progress, prog, &failure{StageMake, "Windows didn't remove the WatchMyMedia service.", &stepError{"DeleteService", err}}, false)
	}
	// The copy is complete, so what the service kept goes, but its logs.
	_ = forceRemoveAll(o.DataDir, "Logs")
	prog.Done, prog.Stage = append(prog.Done, StageMake), ""
	return finish(o.Progress, prog, nil, false)
}

// removeServerData removes what a copy put in a per-user folder.
func removeServerData(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != "Logs" {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// Cleanup removes a person's own server data once the service has it:
// everything in the folder but its logs. It runs as that person.
func Cleanup(dir string) error {
	if dir == "" || !hasServer(dir) {
		return nil
	}
	return removeServerData(dir)
}

// forceRemoveAll removes a folder the server made, as an administrator,
// though some of it is closed to administrators: the server keeps the Plex
// grants, AI keys and share sign-ins in folders only its own account may
// open. Taking ownership first, as Windows lets an administrator, opens
// them. keep is a name at the top to leave.
func forceRemoveAll(dir, keep string) error {
	enablePrivileges("SeBackupPrivilege", "SeRestorePrivilege", "SeTakeOwnershipPrivilege")
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	open := func(p string) {
		_ = windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT,
			windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
			admins, nil, dacl, nil)
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		open(dir)
		if entries, err = os.ReadDir(dir); err != nil {
			return err
		}
	}
	var errs []error
	for _, e := range entries {
		if keep != "" && strings.EqualFold(e.Name(), keep) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if os.RemoveAll(p) == nil {
			continue
		}
		_ = filepath.WalkDir(p, func(q string, _ fs.DirEntry, _ error) error {
			open(q)
			return nil
		})
		open(p)
		_ = filepath.WalkDir(p, func(q string, _ fs.DirEntry, _ error) error {
			open(q)
			return nil
		})
		if err := os.RemoveAll(p); err != nil {
			errs = append(errs, err)
		}
	}
	if keep == "" && len(errs) == 0 {
		if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// enablePrivileges turns on privileges an elevated administrator has but
// doesn't use by default.
func enablePrivileges(names ...string) {
	var token windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token) != nil {
		return
	}
	defer token.Close()
	for _, name := range names {
		var luid windows.LUID
		n, _ := windows.UTF16PtrFromString(name)
		if windows.LookupPrivilegeValue(nil, n, &luid) != nil {
			continue
		}
		tp := windows.Tokenprivileges{PrivilegeCount: 1}
		tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
		_ = windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil)
	}
}

// desktopToken is the signed-in desktop's user: the installer runs
// elevated, perhaps as another administrator, and the data to move and the
// drive letters are that person's. ok is false without a desktop, as on a
// test machine with no one signed in.
func desktopToken() (windows.Token, bool) {
	shell := windows.NewLazySystemDLL("user32.dll").NewProc("GetShellWindow")
	h, _, _ := shell.Call()
	if h == 0 {
		return 0, false
	}
	var pid uint32
	windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if windows.OpenProcessToken(process, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY, &token) != nil {
		return 0, false
	}
	return token, true
}

// prepareAsDesktopUser runs -service prep as the desktop's user, whose
// mapped drives an elevated process doesn't see; with no desktop, or when
// this already is that user, it prepares here.
func prepareAsDesktopUser(server string) (Prep, error) {
	file := filepath.Join(os.TempDir(), "WatchMyMedia-prep-"+strconv.Itoa(os.Getpid())+".json")
	defer os.Remove(file)
	token, ok := desktopToken()
	if ok {
		defer token.Close()
		if !sameUser(token) {
			local, err := token.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
			if err != nil {
				return Prep{}, err
			}
			from := filepath.Join(local, Name)
			if err := runAsDesktopUser(server, "-service", "prep", "-migrate-from", from, "-prep", file); err != nil {
				return Prep{}, err
			}
			var p Prep
			b, err := os.ReadFile(file)
			if err == nil {
				err = json.Unmarshal(b, &p)
			}
			return p, err
		}
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return Prep{}, errors.New("windows did not provide Local AppData")
	}
	return Prepare(filepath.Join(base, Name), server)
}

func sameUser(token windows.Token) bool {
	a, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	b, err := token.GetTokenUser()
	return err == nil && windows.EqualSid(a.User.Sid, b.User.Sid)
}

// runAsDesktopUser runs WatchMyMedia.exe (beside the server) with args as
// the desktop's user, and waits for it.
func runAsDesktopUser(server string, args ...string) error {
	exe := filepath.Join(filepath.Dir(server), "WatchMyMedia.exe")
	token, ok := desktopToken()
	if !ok || sameUser(token) {
		if ok {
			token.Close()
		}
		cmd := exec.Command(exe, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		return cmd.Run()
	}
	defer token.Close()
	var primary windows.Token
	if err := windows.DuplicateTokenEx(token, windows.TOKEN_ALL_ACCESS, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); err != nil {
		return err
	}
	defer primary.Close()
	var env *uint16
	if err := windows.CreateEnvironmentBlock(&env, primary, false); err != nil {
		return err
	}
	defer windows.DestroyEnvironmentBlock(env)
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfo{Desktop: desktop}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	name, _ := windows.UTF16PtrFromString(exe)
	line, _ := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	r, _, err := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateProcessWithTokenW").Call(uintptr(primary), 1,
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(line)), windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_NO_WINDOW,
		uintptr(unsafe.Pointer(env)), uintptr(unsafe.Pointer(dir)), uintptr(unsafe.Pointer(&si)), uintptr(unsafe.Pointer(&pi)))
	if r == 0 {
		return fmt.Errorf("run as the desktop's user: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)
	if w, err := windows.WaitForSingleObject(pi.Process, 120000); err != nil || w != windows.WAIT_OBJECT_0 {
		return errors.New("the desktop user's step didn't finish")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(pi.Process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("the desktop user's step failed (exit %d)", code)
	}
	return nil
}

// PortTaken: something already listens on the port.
func PortTaken(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = l.Close()
	return false
}
