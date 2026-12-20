package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"watchmymedia/windows/internal/files"
	"watchmymedia/windows/internal/power"
	"watchmymedia/windows/internal/worker"
)

// installWorker is -service worker-install: make the worker's service, or
// bring it up to date, and its folder. From the tray (-pipe) it also takes
// the key and the server, which never touch a file outside that folder,
// and starts it; if any of that fails, everything goes back as it was.
func installWorker(o Options) error {
	prog := Progress{Stage: StageMake}
	tell(o.Link, prog)
	var prep WorkerPrep
	if o.Link != nil {
		m, err := o.Link.Receive()
		if err == nil && m.Worker == nil {
			err = errors.New("the tray sent nothing to set up")
		}
		if err == nil {
			prep = *m.Worker
		}
		if err != nil {
			return finish(o.Link, prog, &failure{StageMake, "WatchMyMedia couldn't read what to set up.", err}, true)
		}
	}
	dir, err := WorkerDir()
	if err != nil {
		return finish(o.Link, prog, err, true)
	}
	st, err := QueryWorker()
	if err != nil {
		return finish(o.Link, prog, &failure{StageMake, "Windows didn't say whether the worker service is there.", err}, true)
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
		return finish(o.Link, prog, &failure{StageMake, "Windows didn't make the WatchMyMedia worker service.", err}, true)
	}
	// Without it the service still converts, until its server updates; the
	// installer adds it too.
	_ = AddUpdateTask(o.Tray)
	prog.Done, prog.Stage = append(prog.Done, StageMake), StageStart
	tell(o.Link, prog)
	if o.Link != nil {
		if err = startService(WorkerName); err != nil {
			undo()
			return finish(o.Link, prog, &failure{StageStart, "The worker service didn't start.", err}, true)
		}
	}
	prog.Done = append(prog.Done, StageStart)
	return finish(o.Link, prog, nil, false)
}

// workerFolder makes the service's folder with its permissions, and puts
// the key, sealed, the server, the machine's id and Keep awake in it. The
// files there take the folder's permissions, as the key's folder has.
func workerFolder(dir string, prep WorkerPrep) error {
	sid, err := lookupAccount(WorkerAccount)
	if err != nil {
		return err
	}
	// The PC's users may list the folder (this folder only), to watch for
	// the control file the program lets them read, and read its logs;
	// nothing else in it is theirs. The program refuses a folder they may
	// write in. The service's account may own it: the program makes it when
	// it is missing.
	if err = workerFolders(dir, sid); err != nil {
		return &stepError{"CreateDirectory", err}
	}
	if prep.Key != "" {
		if err = (worker.Sealed{Path: WorkerKeyFile(dir)}).Save(prep.Key); err != nil {
			return &stepError{"CryptProtectData", err}
		}
	}
	if err = workerFiles(dir, prep); err != nil {
		return err
	}
	if prep.KeepAwake != nil {
		if err = ServiceKeepAwake.Set(*prep.KeepAwake); err != nil {
			return &stepError{"RegSetValueEx", err}
		}
	}
	return nil
}

// workerFiles writes the server to follow and the machine's id the tray
// carried into the service's folder, each through a file made new and
// renamed over the old one: a link left in a file's place, to a file
// elsewhere, is replaced, never written through. What the tray sends is
// checked first, since a tray can send anything: the server must be JSON
// and the id one the worker program would read.
func workerFiles(dir string, prep WorkerPrep) error {
	if len(prep.Server) > 0 && !json.Valid(prep.Server) {
		return &stepError{"WriteFile", errors.New("the server to follow isn't JSON")}
	}
	if prep.MachineID != "" && !worker.ValidMachineID(prep.MachineID) {
		return &stepError{"WriteFile", errors.New("the machine's id isn't one the worker program makes")}
	}
	if len(prep.Server) > 0 {
		if err := files.Replace(filepath.Join(dir, worker.FollowedFile), prep.Server); err != nil {
			return &stepError{"WriteFile", err}
		}
	}
	if prep.MachineID != "" {
		if err := files.Replace(filepath.Join(dir, worker.MachineIDFile), []byte(prep.MachineID)); err != nil {
			return &stepError{"WriteFile", err}
		}
	}
	return nil
}

// workerFolders makes the worker's folder, its Key folder and its Logs,
// each with its permissions, or takes them when they are plain folders
// that SYSTEM, Administrators or account own.
func workerFolders(dir string, account *windows.SID) error {
	for _, f := range []struct{ dir, users string }{
		{dir, usersList}, {filepath.Dir(WorkerKeyFile(dir)), ""}, {filepath.Join(dir, "Logs"), usersRead},
	} {
		if err := secureDir(f.dir, folderSDDL(account, f.users), account); err != nil {
			return err
		}
	}
	return nil
}

// removeWorker is -service worker-remove: stop and delete the service, and
// its folder but its logs (all of it with -remove-data). From the tray
// (-pipe), a switch to someone's own account, it hands the key and the
// server back first, and waits for the tray to say it kept them. Without,
// as WatchMyMedia is uninstalled, it has the server forget the PC first.
// The service may already be gone, as on trying again.
func removeWorker(o Options) error {
	prog := Progress{Stage: StageStart}
	tell(o.Link, prog)
	dir, err := WorkerDir()
	if err != nil {
		return finish(o.Link, prog, err, false)
	}
	if err = deleteNamed(WorkerName); err != nil {
		_ = startService(WorkerName)
		return finish(o.Link, prog, &failure{StageStart, "Windows didn't remove the worker service.", err}, true)
	}
	// The update task stays: it updates a signed-in worker too, and goes as
	// WatchMyMedia is uninstalled.
	prog.Done, prog.Stage = append(prog.Done, StageStart), StageMake
	tell(o.Link, prog)
	key, err := (worker.Sealed{Path: WorkerKeyFile(dir)}).Load()
	if err != nil && o.Link != nil {
		return finish(o.Link, prog, &failure{StageMake, "WatchMyMedia couldn't read the worker's key.", err}, false)
	}
	if o.Link != nil {
		// The tray keeps the key before its folder here goes: until it says
		// so, the key stays here, and the folder with it.
		awake := ServiceKeepAwake.On()
		prep := WorkerPrep{Key: key, KeepAwake: &awake, MachineID: worker.MachineID(dir)}
		if b, err := os.ReadFile(filepath.Join(dir, worker.FollowedFile)); err == nil && json.Valid(b) {
			prep.Server = b
		}
		var m Message
		if err = o.Link.Send(Message{Worker: &prep}); err == nil {
			m, err = o.Link.Receive()
		}
		if err == nil && !m.Kept {
			err = errors.New("the tray didn't keep it")
		}
		if err != nil {
			return finish(o.Link, prog, &failure{StageMake, "The worker service is gone, but its key couldn't be moved to your account, so it stays in " +
				filepath.Dir(WorkerKeyFile(dir)) + ". Try again to move it.", err}, false)
		}
	} else if key != "" && o.Server != "" {
		// Best effort: a server that can't be reached keeps the PC on its
		// list until an admin removes it.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_, _ = worker.LeaveNow(ctx, o.Server, dir, "windows-service", key, io.Discard)
		cancel()
	}
	keep := "Logs"
	if o.RemoveData {
		keep = ""
	}
	// The folder is removed only when it is the worker's: one a standard
	// user made first at its name stays, even with no service to remove.
	account, err := serviceSID(WorkerName)
	if err == nil {
		err = removeOurs(dir, keep, account)
	}
	if err != nil {
		return finish(o.Link, prog, &failure{StageMake, "The worker service is gone, but some of its files are left in " + dir + ".", err}, false)
	}
	prog.Done = append(prog.Done, StageMake)
	return finish(o.Link, prog, nil, false)
}

// workerControl is -service worker-control -do server|ask-again|leave, as
// an administrator: what the service's program takes only through the file
// only Administrators may read. It reports over -pipe, with the status
// the program answered, for the tray. The key is forgotten as the app's
// is: on leaving, and on asking again once the server no longer knows the
// PC; another server approves the same key.
func workerControl(o Options) error {
	st, err := askWorker(o)
	p := Progress{Stage: "control"}
	if err == nil {
		p.Status = &st
	}
	return finish(o.Link, p, err, false)
}

func askWorker(o Options) (worker.Status, error) {
	dir, err := WorkerDir()
	if err != nil {
		return worker.Status{}, err
	}
	switch o.Do {
	case worker.DoServer, worker.DoAskAgain, worker.DoJoinNew, worker.DoLeave:
	case worker.DoRedeem:
		// The grant comes over the pipe, and only in the server's form.
		var m Message
		if o.Link != nil {
			m, err = o.Link.Receive()
		}
		if o.Link == nil || err != nil || m.Grant == nil || !m.Grant.Valid() {
			return worker.Status{}, &failure{"control", "WatchMyMedia couldn't read the approval to finish.", err}
		}
		o.Choice = worker.Choice{Grant: m.Grant}
	default:
		return worker.Status{}, fmt.Errorf("-service worker-control -do takes server, ask-again, join-new, leave or redeem, not %q", o.Do)
	}
	keys := worker.Sealed{Path: WorkerKeyFile(dir)}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var c *worker.Client
	ctl, err := worker.ReadAdminControl(dir)
	if err == nil {
		c, err = worker.NewClient(ctl)
	}
	if err == nil {
		defer c.Close()
	}
	var before, st worker.Status
	if err == nil && o.Do == worker.DoAskAgain {
		before, err = c.Status(ctx, "")
	}
	if err == nil {
		st, err = c.Do(ctx, o.Do, o.Choice)
	}
	var h *worker.HTTPError
	switch {
	case err == nil:
	case o.Do == worker.DoRedeem && errors.As(err, &h) && (h.Code == worker.ErrNotMine || h.Code == worker.ErrGrantRefused):
		// Another request's grant, or one the server refused: the PC goes
		// on waiting with its code, which is no failure.
		return c.Status(ctx, "")
	case o.Do == worker.DoLeave && (!errors.As(err, &h) || h.Status == 404):
		// Not answering, or too old to leave: the server can't be told.
		return leaveOffline(dir, keys)
	default:
		return worker.Status{}, err
	}
	if o.Do == worker.DoLeave || o.Do == worker.DoJoinNew || o.Do == worker.DoAskAgain && before.Error == worker.ErrServerChanged {
		return st, keys.Delete()
	}
	return st, nil
}

// leaveOffline leaves without telling the server: the service stops, its
// key and server go, and it starts again, looking for the next server.
func leaveOffline(dir string, keys worker.Sealed) (worker.Status, error) {
	if err := stopNamed(WorkerName); err != nil {
		return worker.Status{}, err
	}
	err := worker.Forget(dir, keys)
	if e := startService(WorkerName); err == nil {
		err = e
	}
	return worker.Status{State: worker.StateFinding, Error: worker.ErrLeftOffline}, err
}

func workerKeepAwake(o Options) error {
	err := fmt.Errorf("-service worker-keep-awake -do takes on or off, not %q", o.Do)
	if o.Do == "on" || o.Do == "off" {
		err = ServiceKeepAwake.Set(o.Do == "on")
	}
	return finish(o.Link, Progress{Stage: "control"}, err, false)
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
func runWorker(o Options) error {
	return svc.Run(WorkerName, &workerHost{server: o.Server, version: o.AppVersion})
}

// workerHost runs the worker program for the service, as the tray does in
// someone's own account: it starts it again when it stops, keeps its key
// sealed, and holds off sleep as worker.KeepAwake says. The tray in each
// account only watches.
type workerHost struct{ server, version string }

func (h *workerHost) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	dir, err := WorkerDir()
	if err != nil {
		return true, 1
	}
	changed := make(chan struct{}, 1)
	c := worker.New(worker.Config{Executable: h.server, Dir: dir, Install: "windows-service", Keys: worker.Sealed{Path: WorkerKeyFile(dir)},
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
	asked := ""
	keepAwake := func() {
		awake.Set(worker.KeepAwake(c.View(), power.OnPower(), ServiceKeepAwake.On()), "WatchMyMedia converts video for its server")
	}
	// An administrator's Keep awake applies at once, as the tray's does.
	settings := make(chan struct{}, 1)
	go func() {
		_ = WatchMachine(ctx, func() {
			select {
			case settings <- struct{}{}:
			default:
			}
		})
	}()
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
			askForUpdate(c.View(), h.version, &asked)
		case <-settings:
			keepAwake()
		}
	}
}
