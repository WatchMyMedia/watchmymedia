package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/eventlog"

	"watchmymedia/windows/internal/release"
	"watchmymedia/windows/internal/worker"
)

// updateWorker is -service worker-update, which the scheduled task runs as
// SYSTEM: it installs the version the worker's program asked for.
func updateWorker() error {
	dir, err := WorkerDir()
	if err != nil {
		return err
	}
	work := updateWorkDir(dir)
	logf := updateLog(dir)
	if err = privateDir(work, updateDirSDDL); err != nil {
		logf("WatchMyMedia couldn't make the folder it updates from: " + err.Error())
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Minute)
	defer cancel()
	return Updater{Dir: dir, Installed: installedVersion(), Work: work, Get: release.Default().Get,
		Run: startInstaller, Now: time.Now, Log: logf}.Once(ctx)
}

// updateWorkDir is where the task keeps the installer it checked: beside
// the worker's folder, as the worker's own account may write in that one.
func updateWorkDir(dir string) string { return dir + " Update" }

// updateLog appends to Logs\update.log in the worker's folder, which the
// PC's users may read.
func updateLog(dir string) func(string) {
	return func(line string) {
		logs := filepath.Join(dir, "Logs")
		_ = os.MkdirAll(logs, 0o700)
		f, err := os.OpenFile(filepath.Join(logs, "update.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
	}
}

// installedVersion is this installation's version, from VERSION beside it.
func installedVersion() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "VERSION"))
	return strings.TrimSpace(string(b))
}

// startInstaller starts the installer silently, on its own: it stops the
// worker's service and replaces this program, then starts the service
// again.
func startInstaller(file, args string) error {
	cmd := exec.Command(file)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(file) + " " + args,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// updateDirSDDL: only SYSTEM, which the task runs as, and Administrators
// may open the task's folder.
const updateDirSDDL = "O:SYG:SYD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// privateDir makes a folder with the permissions sddl gives it, in the
// call that makes it, so no one else can open it in between. One already
// there owned by SYSTEM, Administrators or one of owners is kept, with what
// is in it. One owned by anyone else, or that isn't a plain folder, was
// made by someone else, who as its owner could change its permissions
// later: it goes, and the folder is made afresh. ProgramData lets the PC's
// users make folders. Permissions are never set on what is at the path
// afterwards, which could be a junction made meanwhile.
func privateDir(dir, sddl string, owners ...*windows.SID) error {
	if fi, err := os.Lstat(dir); err == nil {
		if fi.Mode()&os.ModeType == os.ModeDir {
			if sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION); err == nil {
				if o, _, err := sd.Owner(); err == nil && ours(o, owners) {
					return nil
				}
			}
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return windows.CreateDirectory(p, &sa)
}

// ours says whether owner is SYSTEM, Administrators or one of owners.
func ours(owner *windows.SID, owners []*windows.SID) bool {
	if owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		return true
	}
	for _, o := range owners {
		if o != nil && owner.Equals(o) {
			return true
		}
	}
	return false
}

// addUpdateTask registers the task and the event source that starts it,
// for the worker's service: -service worker-install does it, as the
// installer and Starts run it elevated.
func addUpdateTask(exe string) error {
	if err := eventlog.InstallAsEventCreate(UpdateSource, eventlog.Info); err != nil && !strings.Contains(err.Error(), "exists") {
		return fmt.Errorf("the worker's update event: %w", err)
	}
	f, err := os.CreateTemp("", "WatchMyMedia-task-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(UpdateTaskXML(exe))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = schtasks("/Create", "/TN", UpdateTask, "/XML", f.Name(), "/F")
	}
	return err
}

// removeUpdateTask takes the task, its event source and its folder away
// with the worker's service.
func removeUpdateTask(dir string) error {
	err := schtasks("/Delete", "/TN", UpdateTask, "/F")
	if err != nil && schtasks("/Query", "/TN", UpdateTask) != nil {
		err = nil // it wasn't there
	}
	_ = eventlog.Remove(UpdateSource)
	if e := os.RemoveAll(updateWorkDir(dir)); err == nil {
		err = e
	}
	return err
}

func schtasks(args ...string) error {
	out, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "schtasks.exe"), args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// askForUpdate writes the event that starts the update task, once for each
// version the worker's server runs that isn't installed here.
func askForUpdate(v worker.View, asked *string) {
	if !v.Have || v.Status.Update == nil {
		return
	}
	want := strings.TrimPrefix(v.Status.Update.Version, "v")
	if want == "" || want == *asked || want == strings.TrimPrefix(installedVersion(), "v") {
		return
	}
	l, err := eventlog.Open(UpdateSource)
	if err != nil {
		return // the task looks every 15 minutes anyway
	}
	defer l.Close()
	if l.Info(UpdateEvent, "The worker's server runs WatchMyMedia "+want+": the update task installs it.") == nil {
		*asked = want
	}
}
