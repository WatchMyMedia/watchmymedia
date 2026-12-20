package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/eventlog"

	"watchmymedia/windows/internal/files"
	"watchmymedia/windows/internal/release"
	"watchmymedia/windows/internal/worker"
)

// updateWorker is -service worker-update. The scheduled task runs it as
// SYSTEM: it installs the version a worker on this PC asked for, the
// service's or a signed-in person's. The tray runs it with -update-to, as
// the administrator Windows asked for, when someone chose to install that
// version. Either way it waits for the installer.
func updateWorker(o Options) error {
	work, err := updateWorkDir()
	if err != nil {
		return err
	}
	l := &updateLogger{file: filepath.Join(work, "update.log")}
	u := Updater{Installed: o.AppVersion, Work: work, Get: release.Default().Get, Run: runInstaller,
		Records: registryRecords{}, Now: time.Now, Log: l.line,
		Ready: func() error {
			err := secureDir(work, updateDirSDDL)
			l.ready = err == nil
			return err
		}}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Minute)
	defer cancel()
	if o.UpdateTo != "" {
		return u.Install(ctx, o.UpdateTo, ByAdmin)
	}
	return u.First(ctx, asks(l.line))
}

// CheckReasonFile is -check-reason, which the installer runs on its
// /REASON= file before it may write there. The installer runs as SYSTEM or
// an administrator and empties the file it writes, so it takes only the
// update task's: installer-said.txt in the update folder, once that folder
// is SYSTEM's and Administrators' alone, where no one else can have put a
// link to another file.
func CheckReasonFile(path string) error {
	work, err := updateWorkDir()
	if err != nil {
		return err
	}
	return reasonFileIn(work, path)
}

func reasonFileIn(work, path string) error {
	if !strings.EqualFold(filepath.Clean(path), filepath.Join(work, InstallerSaid)) {
		return fmt.Errorf("%s isn't %s in %s, where the update task reads why an install stopped", path, InstallerSaid, work)
	}
	if err := ourFolder(work); err != nil {
		return err
	}
	f, err := openNoFollow(path, windows.READ_CONTROL)
	if gone(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(f)
	return onlyOurs(f, path)
}

// updateWorkDir is where updates wait, checked, to run: a folder only
// SYSTEM and Administrators may open, beside the worker's.
func updateWorkDir() (string, error) {
	pd, err := programData()
	if err != nil {
		return "", err
	}
	return filepath.Join(pd, "WatchMyMedia Worker Update"), nil
}

// updateLogger appends to update.log in the update folder, which only
// SYSTEM and Administrators may open, once it is known to be theirs; before
// that, and when it can't, to the Application event log.
type updateLogger struct {
	file  string
	ready bool
}

func (l *updateLogger) line(line string) {
	if l.ready {
		if f, err := os.OpenFile(l.file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
			f.Close()
			return
		}
	}
	if e, err := eventlog.Open(UpdateSource); err == nil {
		_ = e.Warning(UpdateEvent+1, line)
		e.Close()
	}
}

// UpdateLog adds a line to the update task's log, for what the installer
// the task runs does as SYSTEM in its name, such as closing and opening
// the trays: the log says why a tray didn't come back.
func UpdateLog(line string) {
	l := updateLogger{}
	if work, err := updateWorkDir(); err == nil {
		l.file, l.ready = filepath.Join(work, "update.log"), secureDir(work, updateDirSDDL) == nil
	}
	l.line(line)
}

// asks are the versions the worker this PC runs asks for, and who asks,
// in the order the task tries them (Updater.First): the service's while
// it is installed, else each signed-in person's (whoseAsks).
func asks(log func(string)) []Ask {
	installed := func() (bool, error) {
		st, err := QueryWorker()
		return st.Installed, err
	}
	return whoseAsks(installed, func() []Ask { return serviceAsks(log) }, signedInAsks, log)
}

// serviceAsks is the service's ask, from its folder once that and its
// update.json are only SYSTEM's, Administrators' and the service's
// (serviceAsk).
func serviceAsks(log func(string)) []Ask {
	dir, err := WorkerDir()
	if err != nil {
		return nil
	}
	account, _ := lookupAccount(WorkerAccount)
	v, err := serviceAsk(dir, account)
	switch {
	case err == nil:
		return []Ask{{v, ByService}}
	case !gone(err):
		log("The service's " + UpdateFile + " wasn't read: " + err.Error())
	}
	return nil
}

// signedInAsks are each signed-in person's worker's asks, read as that
// person, so that nothing they point their file at is read for them.
func signedInAsks() []Ask {
	var sessions *windows.WTS_SESSION_INFO
	var count uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &sessions, &count); err != nil {
		return nil
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(sessions)))
	var all []Ask
	for _, s := range unsafe.Slice(sessions, count) {
		if v := askedIn(s.SessionID); v != "" {
			all = append(all, Ask{v, ByWorker})
		}
	}
	return all
}

// serviceAsk reads the service's update.json in dir, when nobody but
// SYSTEM, Administrators and the service's account (owners) can have
// written it or the folder: where any user of the PC may make folders, as
// in ProgramData, one could otherwise make the folder first and choose
// what SYSTEM installs.
func serviceAsk(dir string, owners ...*windows.SID) (string, error) {
	f, err := readOurs(dir, UpdateFile, owners...)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return ReadAsked(f)
}

// askedIn reads the update.json of the signed-in worker in a session, as
// its user.
func askedIn(session uint32) string {
	var token windows.Token
	if windows.WTSQueryUserToken(session, &token) != nil {
		return ""
	}
	defer token.Close()
	local, err := token.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return ""
	}
	var as windows.Token
	if windows.DuplicateTokenEx(token, windows.TOKEN_IMPERSONATE|windows.TOKEN_QUERY, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &as) != nil {
		return ""
	}
	defer as.Close()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.SetThreadToken(nil, as) != nil {
		return ""
	}
	defer windows.RevertToSelf()
	f, err := os.Open(filepath.Join(local, "WatchMyMedia", "Worker", UpdateFile))
	if err != nil {
		return ""
	}
	defer f.Close()
	v, _ := ReadAsked(f)
	return v
}

// registryRecords keeps the last Attempt in HKLM, where the PC's users may
// read it and only SYSTEM and Administrators write.
type registryRecords struct{}

// UpdateKey is where the last try is kept.
const UpdateKey = `SOFTWARE\WatchMyMedia\Worker update`

func (registryRecords) Load() Attempt { return LastUpdate() }

func (registryRecords) Save(a Attempt) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, UpdateKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("Last", string(b))
}

// LastUpdate is the last try at updating this PC, for the tray.
func LastUpdate() Attempt {
	var a Attempt
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, UpdateKey, registry.QUERY_VALUE)
	if err != nil {
		return a
	}
	defer k.Close()
	if s, _, err := k.GetStringValue("Last"); err == nil && len(s) <= maxAsked {
		_ = json.Unmarshal([]byte(s), &a)
	}
	return a
}

// runInstaller runs the installer silently and waits for it. It stops this
// app's trays and services, renames the file this runs from (Windows lets
// a running program's file be renamed, never replaced), and starts them
// again.
func runInstaller(file, args string) (int, error) {
	cmd := exec.Command(file)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(file) + " " + args, HideWindow: true}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// AskForUpdate writes the event that starts the update task: the worker's
// service does when its program asks, and a signed-in tray when its own
// program does and Update automatically is on.
func AskForUpdate(version string) error {
	l, err := eventlog.Open(UpdateSource)
	if err != nil {
		return err
	}
	defer l.Close()
	return l.Info(UpdateEvent, "A worker's server runs WatchMyMedia "+version+": the update task installs it.")
}

// updateDirSDDL: only SYSTEM, which the task runs as, and Administrators
// may open the task's folder.
const updateDirSDDL = "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// AddUpdateTask registers the task and the event source that starts it:
// the installer runs -service update-task, as -service worker-install does.
// The task's definition is written in the update folder, which only SYSTEM
// and Administrators may write.
func AddUpdateTask(exe string) error {
	// The task runs exe as SYSTEM.
	if err := installDirClosed(exe); err != nil {
		return err
	}
	if err := eventlog.InstallAsEventCreate(UpdateSource, eventlog.Info|eventlog.Warning); err != nil && !strings.Contains(err.Error(), "exists") {
		return fmt.Errorf("the worker's update event: %w", err)
	}
	work, err := updateWorkDir()
	if err != nil {
		return err
	}
	if err = secureDir(work, updateDirSDDL); err != nil {
		return err
	}
	file := filepath.Join(work, "task.xml")
	if err = files.Replace(file, UpdateTaskXML(exe)); err != nil {
		return err
	}
	defer os.Remove(file)
	return schtasks("/Create", "/TN", UpdateTask, "/XML", file, "/F")
}

// RemoveUpdateTask takes the task, its event source and its folder away,
// as WatchMyMedia is uninstalled.
func RemoveUpdateTask() error {
	err := schtasks("/Delete", "/TN", UpdateTask, "/F")
	if err != nil && schtasks("/Query", "/TN", UpdateTask) != nil {
		err = nil // it wasn't there
	}
	_ = eventlog.Remove(UpdateSource)
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, UpdateKey)
	// Only a folder SYSTEM and Administrators alone made and may change:
	// one a standard user made first at its name stays theirs.
	if work, e := updateWorkDir(); e == nil {
		if e = removeOurs(work, ""); err == nil {
			err = e
		}
	}
	return err
}

func schtasks(args ...string) error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	out, err := exec.Command(filepath.Join(sys, "schtasks.exe"), args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// askForUpdate writes the event that starts the update task, once for each
// version the worker's server runs that isn't installed here.
func askForUpdate(v worker.View, installed string, asked *string) {
	if want := wanted(v, installed, *asked); want != "" && AskForUpdate(want) == nil {
		*asked = want // the task also looks once a day
	}
}
