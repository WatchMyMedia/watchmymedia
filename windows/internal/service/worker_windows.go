package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"watchmymedia/windows/internal/power"
	"watchmymedia/windows/internal/worker"
)

// installWorker is -service worker-install: make the worker's service, or
// bring it up to date, and its folder. From the tray (-prep) it also takes
// the key and the server, and starts it; if any of that fails, everything
// goes back as it was.
func installWorker(o Options) error {
	prog := Progress{Stage: StageMake}
	WriteProgress(o.Progress, prog)
	var prep WorkerPrep
	if o.Prep != "" {
		b, err := os.ReadFile(o.Prep)
		if err == nil {
			err = json.Unmarshal(b, &prep)
		}
		if err != nil {
			return finish(o.Progress, prog, &failure{StageMake, "WatchMyMedia couldn't read what to set up.", err}, true)
		}
	}
	dir, err := WorkerDir()
	if err != nil {
		return finish(o.Progress, prog, err, true)
	}
	st, err := QueryWorker()
	if err != nil {
		return finish(o.Progress, prog, &failure{StageMake, "Windows didn't say whether the worker service is there.", err}, true)
	}
	undo := func() {
		if !st.Installed {
			_ = deleteNamed(WorkerName)
			_ = forceRemoveAll(dir, "Logs")
		}
	}
	err = ensureService(WorkerName, mgr.Config{DisplayName: "WatchMyMedia worker",
		Description: "Converts video for a WatchMyMedia server, before anyone signs in.", ServiceStartName: WorkerAccount}, o.Tray, WorkerArgs...)
	if err == nil {
		err = workerFolder(dir, prep)
	}
	if err != nil {
		undo()
		return finish(o.Progress, prog, &failure{StageMake, "Windows didn't make the WatchMyMedia worker service.", err}, true)
	}
	prog.Done, prog.Stage = append(prog.Done, StageMake), StageStart
	WriteProgress(o.Progress, prog)
	if o.Prep != "" {
		if err = startService(WorkerName); err != nil {
			undo()
			return finish(o.Progress, prog, &failure{StageStart, "The worker service didn't start.", err}, true)
		}
	}
	prog.Done = append(prog.Done, StageStart)
	return finish(o.Progress, prog, nil, false)
}

// workerFolder makes the service's folder with its permissions, and puts
// the key and the server in it.
func workerFolder(dir string, prep WorkerPrep) error {
	sid, err := lookupAccount(WorkerAccount)
	if err != nil {
		return err
	}
	keys := filepath.Dir(WorkerKeyFile(dir))
	for _, d := range []string{dir, keys} {
		if err = os.MkdirAll(d, 0o700); err != nil {
			return &stepError{"CreateDirectory", err}
		}
	}
	// The PC's users may list the folder and read the files directly in
	// it (OI, NP: not in the folders below), which the tray reads.
	if err = protect(dir, sid, "(A;OINP;FR;;;BU)"); err != nil {
		return &stepError{"SetNamedSecurityInfo", err}
	}
	if err = protect(keys, sid, ""); err != nil {
		return &stepError{"SetNamedSecurityInfo", err}
	}
	if err = readableLogs(filepath.Join(dir, "Logs")); err != nil {
		return &stepError{"SetNamedSecurityInfo", err}
	}
	if prep.Key != "" {
		if err = os.WriteFile(WorkerKeyFile(dir), []byte(prep.Key), 0o600); err != nil {
			return &stepError{"WriteFile", err}
		}
	}
	if prep.Saved.Server != nil {
		prep.Saved.Role = worker.RoleWorker
		if err = prep.Saved.Save(dir); err != nil {
			return &stepError{"WriteFile", err}
		}
	}
	return nil
}

// removeWorker is -service worker-remove: stop and delete the service, and
// its folder but its logs (all of it with -remove-data). With -to, the key
// goes to that file first, for the tray to keep in the Credential Manager.
func removeWorker(o Options) error {
	prog := Progress{Stage: StageStart}
	WriteProgress(o.Progress, prog)
	dir, err := WorkerDir()
	if err != nil {
		return finish(o.Progress, prog, err, false)
	}
	if err = deleteNamed(WorkerName); err != nil {
		_ = startService(WorkerName)
		return finish(o.Progress, prog, &failure{StageStart, "Windows didn't remove the worker service.", err}, true)
	}
	prog.Done, prog.Stage = append(prog.Done, StageStart), StageMake
	WriteProgress(o.Progress, prog)
	if o.To != "" {
		b, err := os.ReadFile(WorkerKeyFile(dir))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return finish(o.Progress, prog, &failure{StageMake, "WatchMyMedia couldn't read the worker's key.", err}, false)
		}
		if err = os.WriteFile(o.To, b, 0o600); err != nil {
			return finish(o.Progress, prog, &failure{StageMake, "WatchMyMedia couldn't hand the worker's key back.", err}, false)
		}
	}
	keep := "Logs"
	if o.RemoveData {
		keep = ""
	}
	if err = forceRemoveAll(dir, keep); err != nil {
		return finish(o.Progress, prog, &failure{StageMake, "The worker service is gone, but some of its files are left in " + dir + ".", err}, false)
	}
	prog.Done = append(prog.Done, StageMake)
	return finish(o.Progress, prog, nil, false)
}

// WorkerStatus is the worker's service as the tray sees it.
type WorkerStatus struct {
	Installed bool   `json:"installed"`
	State     string `json:"state,omitempty"` // stopped, starting, stopping, running
}

// QueryWorker reads the worker service's state without elevation.
func QueryWorker() (WorkerStatus, error) {
	m, s, err := openService(WorkerName, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return WorkerStatus{}, nil
	}
	if err != nil {
		return WorkerStatus{}, err
	}
	defer m.Disconnect()
	defer s.Close()
	q, err := s.Query()
	if err != nil {
		return WorkerStatus{Installed: true}, err
	}
	return WorkerStatus{Installed: true, State: states[q.State]}, nil
}

// StartWorker, StopWorker and RestartWorker need no elevation: the PC's
// users may start and stop it (serviceSDDL).
func StartWorker() error { return startService(WorkerName) }
func StopWorker() error  { return stopNamed(WorkerName) }

func RestartWorker() error {
	if err := StopWorker(); err != nil {
		return err
	}
	return StartWorker()
}

// runWorker is -service worker-run, as Windows starts it.
func runWorker(o Options) error { return svc.Run(WorkerName, &workerHost{server: o.Server}) }

// workerHost runs the worker program for the service, as the tray does in
// someone's own account: it starts it again when it stops, keeps the server
// it joins for the next start, and keeps the PC awake while it converts on
// mains power.
type workerHost struct{ server string }

func (h *workerHost) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	dir, err := WorkerDir()
	if err != nil {
		return true, 1
	}
	changed := make(chan struct{}, 1)
	c := worker.New(worker.Config{Executable: h.server, Dir: dir, Install: "windows-service", KeyFile: WorkerKeyFile(dir),
		Server: func() string { return worker.LoadSaved(dir).Address() },
		OnChange: func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	c.Start()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPowerEvent}
	var awake power.Request
	defer awake.Release()
	keepAwake := func() {
		v := c.View()
		awake.Set(v.Have && v.Status.Plays > 0 && power.OnPower(), "WatchMyMedia is converting video")
	}
	for {
		select {
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				// The program hands its plays back before it stops.
				status <- svc.Status{State: svc.StopPending, WaitHint: 20000}
				cancel()
				<-done
				return false, 0
			case svc.PowerEvent:
				keepAwake()
			}
		case <-changed:
			keepAwake()
			saved := worker.LoadSaved(dir)
			if saved.Follow(c.View().Status) {
				_ = saved.Save(dir)
			}
		}
	}
}
