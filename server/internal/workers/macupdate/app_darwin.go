//go:build darwin

package macupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// App installs for the Mac app, as the person logged in, from
// `watchmymedia worker-update <version>`, which the app starts when its
// worker's server runs another version. It says how it goes on the
// worker's control address (POST /api/control/update), so the worker's
// status shows it. Once the new version is checked and staged it says
// waiting, and the app drains its worker and quits; nothing then runs from
// the app's bundle, and App swaps it and opens the new app, if the app was
// open when it started.
type App struct {
	In *Installer
	// Dir is the worker's folder, where control.json is.
	Dir string
	Log *slog.Logger

	// poll is how often it looks whether the app and its worker have
	// stopped; running says whether anything runs from the bundle, and
	// whether the app itself does; open opens the app. Tests stand in.
	poll    time.Duration
	running func(bundle string) (busy, app bool, err error)
	open    func(ctx context.Context, bundle string) error
	client  *http.Client
}

// NewApp is the app's installer, for the worker in dir.
func NewApp(in *Installer, dir string, log *slog.Logger) *App {
	return &App{In: in, Dir: dir, Log: log, poll: time.Second, running: bundleRunning, open: openApp,
		client: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}}
}

// Install installs version, and opens the new app once it is in place if
// the app was open when it started, or after the worker was drained when
// the install then doesn't go ahead.
func (a *App) Install(ctx context.Context, version string) error {
	a.In.Progress = a.report
	_, wasOpen, err := a.running(a.In.App)
	if err != nil {
		a.Log.Warn("can't tell whether the app is open", "err", err)
	}
	drained := false
	err = a.In.Install(ctx, version, func(ctx context.Context) (func(), error) {
		resume, err := a.quiesce(ctx)
		drained = err == nil
		return resume, err
	})
	if wasOpen && (err == nil || drained) {
		// The new app, or the old one again: it quit for the swap.
		if oerr := a.open(context.WithoutCancel(ctx), a.In.App); oerr != nil {
			a.Log.Warn("can't open the app again", "err", oerr)
		}
	}
	return err
}

// PutBack puts back the app the last install swapped out, for the Mac app,
// which refused the worker program of the app in its place and quits
// (Installer.PutBack), and opens it once it is back. One that can't be put
// back is left closed: opened, the app would refuse the same program and
// ask again.
func (a *App) PutBack(ctx context.Context, version string) error {
	if err := a.In.PutBack(ctx, version, a.quiesce); err != nil {
		return err
	}
	if err := a.open(context.WithoutCancel(ctx), a.In.App); err != nil {
		a.Log.Warn("can't open the app again", "err", err)
	}
	return nil
}

// quiesce waits until nothing runs from the bundle but this program: the
// app has drained its worker, whose plays finished or moved off, and quit.
func (a *App) quiesce(ctx context.Context) (func(), error) {
	t := time.NewTicker(a.poll)
	defer t.Stop()
	for {
		running, _, err := a.running(a.In.App)
		if err == nil && !running {
			// Opening the app again is Install's, after the swap.
			return func() {}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// report tells the worker how installing goes, when it is running; a
// worker that has stopped for the swap hears nothing.
func (a *App) report(p Progress) {
	if err := a.post(p); err != nil {
		a.Log.Debug("the worker didn't hear how its update goes", "err", err)
	}
}

func (a *App) post(p Progress) error {
	b, err := os.ReadFile(filepath.Join(a.Dir, "control.json")) //nolint:gosec // G304: the worker's own folder, as its own account
	if err != nil {
		return err
	}
	var info struct{ Address, Token string }
	if err := json.Unmarshal(b, &info); err != nil {
		return err
	}
	u, err := url.Parse(info.Address)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" || u.User != nil {
		return fmt.Errorf("the worker's control address %q isn't its own loopback one", info.Address)
	}
	body, _ := json.Marshal(p)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, u.JoinPath("/api/control/update").String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the worker answered %s", resp.Status)
	}
	return nil
}

// bundleRunning says whether any process of this account but this one runs
// from bundle (the app, its worker, the worker's ffmpeg), and whether the
// app itself does (Contents/MacOS). Each process's program is where the
// kernel found it, whatever link or relative path it was started by.
func bundleRunning(bundle string) (busy, app bool, err error) {
	if bundle == "" {
		return false, false, errors.New("no app")
	}
	real, err := filepath.EvalSymlinks(bundle)
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil // nothing runs from what isn't there
	}
	if err != nil {
		return false, false, err
	}
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Geteuid())
	if err != nil {
		return false, false, err
	}
	self := os.Getpid()
	for i := range procs {
		pid := int(procs[i].Proc.P_pid)
		if pid == self || pid <= 1 {
			continue
		}
		path, err := procPath(pid)
		if err != nil {
			continue // gone since
		}
		if !inside(path, real) {
			continue
		}
		busy = true
		if inside(path, filepath.Join(real, "Contents", "MacOS")) {
			app = true
		}
	}
	return busy, app, nil
}

// inside reports whether path is in the folder dir, both with no links in
// them: a folder whose name only begins with dir's isn't.
func inside(path, dir string) bool {
	return strings.HasPrefix(path, dir+"/")
}

// proc_info's call for a process's program, as libproc's proc_pidpath
// makes it, and the most it gives.
const (
	procInfoCallPidinfo = 2
	procPidPathInfo     = 11
	procPathMax         = 4 * 1024
)

// procPath is the program the process pid runs, as the kernel found it:
// absolute, with no links in it. x/sys has no wrapper for proc_pidpath, so
// this is the call libproc makes for it.
func procPath(pid int) (string, error) {
	buf := make([]byte, procPathMax)
	_, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, procInfoCallPidinfo, uintptr(pid), procPidPathInfo, 0, //nolint:staticcheck // SA1019: no libSystem wrapper for proc_pidpath
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) //nolint:gosec // G103: the buffer outlives the call, and its length goes with it
	if errno != 0 {
		return "", errno
	}
	n := bytes.IndexByte(buf, 0)
	if n <= 0 {
		return "", errors.New("no program")
	}
	return string(buf[:n]), nil
}

// openApp opens the app as the person logged in.
func openApp(ctx context.Context, bundle string) error {
	_, err := run(ctx, time.Minute, "/usr/bin/open", bundle)
	return err
}
