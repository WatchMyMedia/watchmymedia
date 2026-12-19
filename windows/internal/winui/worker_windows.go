package winui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"watchmymedia/windows/internal/power"
	"watchmymedia/windows/internal/release"
	"watchmymedia/windows/internal/service"
	"watchmymedia/windows/internal/worker"
)

// The tray of a PC that converts video for a server elsewhere: a worker.
// It runs the worker program in the person's own account, or watches the
// worker's Windows service, and it asks what the PC does on first launch.
// Its icon's left click opens Settings, its right click the menu; setup
// and Settings are windows of their own (setup_windows.go,
// settings_windows.go).

// WorkerOptions are how the tray runs as a worker.
type WorkerOptions struct {
	Version string
	// DataDir is this account's data folder, which keeps what the PC does
	// (worker.RoleFile) and the worker's own folder.
	DataDir string
	// Server is watchmymedia-server.exe, which runs as the worker.
	Server string
	// Service: the worker runs as the Windows service; the tray watches it.
	Service bool
}

// Messages the tray's window takes in worker mode.
const (
	statusMessage = 0x8006 // the worker's view changed
)

type workerUI struct {
	app  *app
	c    *worker.Controller
	opts WorkerOptions
	keys worker.Credentials

	mu       sync.Mutex
	saved    worker.Saved
	setup    *setupWindow
	settings *settingsWindow
	// install is how updating to the server's version goes, as the update
	// task last recorded it; tried, the version the task was last asked
	// to install.
	install worker.Install
	tried   string
	// left is the server last left without telling it.
	left *worker.Server
	// copyFor: in the service, the Credential Manager still has the key
	// from before the service took over, until the service's program
	// joins this server with it.
	copyFor  string
	haveCopy bool
}

// RunWorker runs the tray for a worker until it quits.
func RunWorker(o WorkerOptions) error {
	w := &workerUI{opts: o, keys: worker.Credentials{Target: worker.KeyTarget}}
	w.saved = worker.LoadSaved(o.DataDir)
	cfg := worker.Config{OnChange: w.changed}
	if o.Service {
		dir, err := service.WorkerDir()
		if err != nil {
			return err
		}
		cfg.Dir, cfg.Restart, cfg.Admin = dir, service.RestartWorker, w.admin
	} else {
		cfg.Executable, cfg.Dir, cfg.Install, cfg.Keys = o.Server, w.dir(), "windows-app", w.keys
		// Within the ten seconds an update gives the tray to quit.
		cfg.StopTimeout = 8 * time.Second
	}
	if o.Service {
		if key, _ := w.keys.Load(); key != "" {
			w.haveCopy, w.copyFor = true, worker.FollowedID(w.dir())
		}
	}
	w.c = worker.New(cfg)
	// It runs from the start: setup chooses the server through it.
	if !o.Service && w.saved.Role == worker.RoleWorker {
		w.c.Start()
	}
	a := &app{version: o.Version, worker: w, notified: map[string]bool{}}
	w.app = a
	return a.run(func(ctx context.Context) {
		// Setup opens by itself until it's done.
		if !w.kept().Done && !o.Service {
			w.openSetup(0)
		}
		go w.watchUpdates(ctx)
		w.c.Run(ctx)
	})
}

// dir is the worker's folder in this account.
func (w *workerUI) dir() string { return filepath.Join(w.opts.DataDir, "Worker") }

// admin asks the service's program, as an administrator, for what its users
// may not ask, after Windows asks for one.
func (w *workerUI) admin(_ context.Context, do string, choice worker.Choice) (worker.Status, error) {
	p, err := w.elevated("worker-control", do, choice)
	if err != nil || p.Status == nil {
		return worker.Status{}, err
	}
	return *p.Status, nil
}

// elevated runs one of the worker service's -service actions as an
// administrator, and says what went wrong in it.
func (w *workerUI) elevated(action, do string, choice worker.Choice) (service.Progress, error) {
	work, err := os.MkdirTemp("", "WatchMyMedia-worker-")
	if err != nil {
		return service.Progress{}, err
	}
	defer os.RemoveAll(work)
	progress := filepath.Join(work, "progress.json")
	proc, err := elevate("-service", action, "-do", do, "-server-id", choice.ID, "-server-address", choice.Address, "-progress", progress)
	if errors.Is(err, errDeclined) {
		return service.Progress{}, errQuiet
	}
	if err != nil {
		return service.Progress{}, err
	}
	failed := exitCode(proc) != 0
	p := service.ReadProgress(progress)
	switch {
	case failed && p.Message != "":
		return p, errors.New(p.Message)
	case failed:
		return p, errors.New("the worker service didn't take the change")
	}
	return p, nil
}

// LeaveWorker has the server this account's worker joined forget it, as
// WatchMyMedia is uninstalled, and forgets its key and server, but not the
// machine's id. The tray has quit by then: the server takes one worker a
// PC. A server it can't reach still lists the PC, which the log says; a
// program that couldn't run leaves the key and server for a new install.
func LeaveWorker(dataDir string) error {
	dir := filepath.Join(dataDir, "Worker")
	if _, err := os.Stat(filepath.Join(dir, worker.FollowedFile)); err != nil {
		return nil // never told a server
	}
	keys := worker.Credentials{Target: worker.KeyTarget}
	key, err := keys.Load()
	if err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Join(dir, "Logs"), 0o700)
	log, err := os.OpenFile(filepath.Join(dir, "Logs", "worker.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	offline, err := worker.LeaveNow(ctx, serverExe(), dir, "windows-app", key, log)
	if err != nil {
		fmt.Fprintf(log, "WatchMyMedia couldn't leave its server as it was uninstalled: %v\n", err)
		return nil
	}
	if offline {
		fmt.Fprintln(log, "WatchMyMedia was uninstalled without telling its server, which didn't answer; remove this PC on the server's Transcoding page.")
	}
	_ = os.Remove(filepath.Join(dir, worker.FollowedFile))
	_ = os.Remove(filepath.Join(dir, worker.KeyFileName))
	return keys.Delete()
}

// errQuiet: the person said no to Windows' question; nothing to say.
var errQuiet = errors.New("declined")

// kept is what the tray keeps about the PC.
func (w *workerUI) kept() worker.Saved { w.mu.Lock(); defer w.mu.Unlock(); return w.saved }

// save changes what the tray keeps about the PC, and writes it.
func (w *workerUI) save(change func(s *worker.Saved)) {
	w.mu.Lock()
	change(&w.saved)
	s := w.saved
	w.mu.Unlock()
	if err := s.Save(w.opts.DataDir); err != nil {
		Error(err)
	}
}

// changed is the controller's: it tells the tray and the open windows,
// from any goroutine.
func (w *workerUI) changed() {
	postMessage.Call(w.app.window, statusMessage, 0, 0)
	w.mu.Lock()
	open := []*window{}
	if w.setup != nil {
		open = append(open, w.setup.window)
	}
	if w.settings != nil {
		open = append(open, w.settings.window)
	}
	w.mu.Unlock()
	for _, win := range open {
		win.post(msgRefresh, 0)
	}
}

// installing is how updating to the server's version goes.
func (w *workerUI) installing() worker.Install { w.mu.Lock(); defer w.mu.Unlock(); return w.install }

func (w *workerUI) setInstall(in worker.Install) {
	w.mu.Lock()
	w.install = in
	w.mu.Unlock()
	w.changed()
}

// lookAgain has the next status look in the update feed again.
func (w *workerUI) lookAgain() { w.mu.Lock(); w.tried = ""; w.mu.Unlock() }

// askAgain asks the server to let this PC in again, with a new code; fresh
// asks as a new machine, with a new key and machine id.
func (w *workerUI) askAgain(fresh bool) {
	w.lookAgain()
	go w.do(func(ctx context.Context) error {
		if fresh {
			return w.c.JoinAsNew(ctx)
		}
		err := w.c.AskAgain(ctx)
		if errors.Is(err, worker.ErrNotRunning) {
			w.c.Restart()
			return nil
		}
		return err
	})
}

// fix does what a fault's button in Settings does. Asking again goes on in
// setup, which shows the code to approve.
func (w *workerUI) fix(a worker.Action) {
	switch a {
	case worker.ActAskAgain, worker.ActJoinNew:
		w.askAgain(a == worker.ActJoinNew)
		w.openSetup(0)
	case worker.ActChoose:
		w.openSetup(worker.StepServer)
	}
}

// leftServer is the server last left without telling it, or nil.
func (w *workerUI) leftServer() *worker.Server { w.mu.Lock(); defer w.mu.Unlock(); return w.left }

func (w *workerUI) setLeft(s *worker.Server) { w.mu.Lock(); w.left = s; w.mu.Unlock() }

// tip is the icon's tooltip: what the PC is doing.
func (w *workerUI) tip() string {
	head, _ := worker.Describe(w.c.View(), w.installing())
	return head
}

// message handles the tray window's messages that a worker treats its own
// way; false leaves the rest to the server's handling.
func (w *workerUI) message(msg uint32, wp, lp uintptr) (uintptr, bool) {
	a := w.app
	switch msg {
	case callbackMessage:
		switch uint16(lp) {
		case 0x7b: // WM_CONTEXTMENU
			w.menu()
		case 0x400, 0x401: // NIN_SELECT, NIN_KEYSELECT
			w.openMain()
		}
		return 0, true
	case 0x8003: // opened again
		w.openMain()
		return 0, true
	case statusMessage:
		a.refreshIcon(1)
		w.statusChanged()
		return 0, true
	case 0x218: // WM_POWERBROADCAST: on mains power or battery
		w.keepAwake()
		return 1, true
	}
	return 0, false
}

// statusChanged runs on the tray's thread after each change.
func (w *workerUI) statusChanged() {
	v := w.c.View()
	w.keepAwake()
	w.update(v)
	// The service joined with the key it was given: the copy left in the
	// Credential Manager goes.
	w.mu.Lock()
	have, id := w.haveCopy, w.copyFor
	w.mu.Unlock()
	if have && v.Have && v.Status.Proves(id) && w.keys.Delete() == nil {
		w.mu.Lock()
		w.haveCopy = false
		w.mu.Unlock()
	}
}

// keepAwake holds off sleep as worker.KeepAwake says. The service's host
// does it for the service, not the tray.
func (w *workerUI) keepAwake() {
	on := !w.opts.Service && worker.KeepAwake(w.c.View(), power.OnPower(), keepAwakeOn())
	w.app.awake.Set(on, "WatchMyMedia converts video for its server")
}

// update follows the version the server runs, which the update task
// installs as SYSTEM, without asking anyone (service.Updater): the
// service's program asks the task itself, and here a signed-in worker's
// tray asks it, once a version, when Update automatically is on. What the
// task last did, which it keeps where the PC's users may read it, is what
// the tray says; watchUpdates refreshes it when that changes. Otherwise
// someone installs it from the menu (installNow).
func (w *workerUI) update(v worker.View) {
	if feed, _ := release.Feed(); feed == "" || !v.Have || v.Status.Update == nil {
		return // a development build: the person updates it
	}
	version := strings.TrimPrefix(v.Status.Update.Version, "v")
	last := service.LastUpdate()
	var in worker.Install
	switch {
	case last.Version != version:
	case last.Running:
		in.Running = version
	case last.NotReleased:
		in.Missing = version
	case last.Failed(version):
		in.Problem = last.Problem
	}
	if in != w.installing() {
		w.setInstall(in)
	}
	if w.opts.Service || !v.Status.AutoUpdates() {
		return
	}
	w.mu.Lock()
	asked := w.tried == version
	w.tried = version
	w.mu.Unlock()
	if !asked && service.AskForUpdate(version) != nil {
		// No task to ask, as before WatchMyMedia was installed with it:
		// someone installs it from the menu.
		w.setInstall(worker.Install{Problem: "WatchMyMedia's update task isn't installed"})
	}
}

// watchUpdates refreshes what the tray says of updates whenever the update
// task records a try, as Windows tells it (RegNotifyChangeKeyValue), until
// ctx ends.
func (w *workerUI) watchUpdates(ctx context.Context) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WatchMyMedia`, registry.NOTIFY|registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	ev, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return
	}
	defer windows.CloseHandle(ev)
	go func() {
		<-ctx.Done()
		_ = windows.SetEvent(ev)
	}()
	for ctx.Err() == nil {
		if windows.RegNotifyChangeKeyValue(windows.Handle(k), true, windows.REG_NOTIFY_CHANGE_LAST_SET|windows.REG_NOTIFY_CHANGE_NAME, ev, true) != nil {
			return
		}
		if _, err := windows.WaitForSingleObject(ev, windows.INFINITE); err != nil || ctx.Err() != nil {
			return
		}
		postMessage.Call(w.app.window, statusMessage, 0, 0)
	}
}

// installNow installs the version the server runs, after someone chose it
// from the menu, which named it: Windows asks for an administrator, who
// runs the update task's own install (-service worker-update -update-to),
// waiting for the installer. A refusal of Windows' question changes
// nothing, so the menu offers it again at once.
func (w *workerUI) installNow(version string) {
	if !release.Valid(version) {
		return
	}
	proc, err := elevate("-service", "worker-update", "-update-to", version)
	if err != nil {
		return
	}
	w.setInstall(worker.Install{Running: version})
	_ = exitCode(proc) // waits, and closes proc
	postMessage.Call(w.app.window, statusMessage, 0, 0)
}

// logLine adds a line to the worker's log, where its program writes.
func (w *workerUI) logLine(line string) {
	f, err := os.OpenFile(w.c.LogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
}

// openMain is the icon's left click: Settings, or setup until it's done.
func (w *workerUI) openMain() {
	if !w.kept().Done && !w.opts.Service {
		w.openSetup(0)
		return
	}
	w.openSettings()
}

// menu is the icon's menu: what the PC is doing, Pause or Resume, the
// server, Settings and Quit.
func (w *workerUI) menu() {
	a := w.app
	m := call(createMenu)
	if m == 0 {
		return
	}
	defer destroyMenu.Call(m)
	v := w.c.View()
	items := worker.Menu(v, w.installing())
	for i, item := range items {
		if i == 2 || i == len(items)-1 {
			appendMenu.Call(m, 0x800, 0, 0) // a separator
		}
		flags := uintptr(0)
		if item.ID == 0 || item.Disabled {
			flags = 2 // MF_GRAYED
		}
		appendMenu.Call(m, flags, uintptr(item.ID), uintptr(unsafe.Pointer(u16(menuText(item.Text)))))
	}
	var p point
	getCursor.Call(uintptr(unsafe.Pointer(&p)))
	setForeground.Call(a.window)
	id := call(trackMenu, m, 0x100|2, uintptr(p.X), uintptr(p.Y), 0, a.window, 0)
	postMessage.Call(a.window, 0, 0, 0)
	switch id {
	case worker.MenuPause, worker.MenuResume:
		paused := id == worker.MenuPause
		go w.do(func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{Paused: &paused}) })
	case worker.MenuTryNow:
		w.c.Restart()
	case worker.MenuSetup:
		w.openSetup(0)
	case worker.MenuOpenServer:
		go openServer(v.Status.Server.Address)
	case worker.MenuSettings:
		w.openSettings()
	case worker.MenuUpdate:
		go w.installNow(v.Status.Update.Version)
	case worker.MenuQuit:
		go w.quit()
	}
}

// quit asks first while plays convert here, as quitting moves them.
func (w *workerUI) quit() {
	v := w.c.View()
	if worker.QuitAsks(v, w.c.Watching()) && !ask(0, worker.QuitAsk(v.Status.Plays)) {
		return
	}
	postMessage.Call(w.app.window, closeMessage, 0, 0)
}

// do runs one of the worker's actions, and says when it fails.
func (w *workerUI) do(action func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := action(ctx); err != nil && !errors.Is(err, errQuiet) {
		if errors.Is(err, worker.ErrNotRunning) {
			err = errors.New("The worker isn't running yet. Try again in a moment.")
		}
		Error(err)
	}
}

// ask asks one of worker.Ask's questions in a task dialog, with Windows'
// shield on its button when it needs an administrator.
func ask(owner uintptr, q worker.Ask) bool {
	const yes = 100
	d := &dialog{owner: owner, icon: tdInformationIcon, instruction: q.Instruction, content: q.Content,
		buttons: []dialogButton{{yes, q.Button}}, common: 0x8, defaultButton: yes}
	if q.Shield {
		d.icon, d.shield = tdShieldIcon, yes
	}
	return d.show() == yes
}

// showLogs opens the folder of the worker's log with it selected.
func (w *workerUI) showLogs() {
	sys, _ := windows.GetWindowsDirectory()
	if e := windows.ShellExecute(0, u16("open"), u16(filepath.Join(sys, "explorer.exe")), u16(`/select,"`+w.c.LogPath()+`"`), nil, 1); e != nil {
		Error(e)
	}
}

// starts is when the worker runs now.
func (w *workerUI) starts() worker.Starts {
	switch {
	case w.opts.Service:
		return worker.StartsAsService
	case loginEnabled():
		return worker.StartsAtSignIn
	}
	return worker.StartsWhenOpened
}

// keepAwakeOn is Settings' Keep awake in this account, on unless turned
// off; the service has its own (service.WorkerKeepAwake).
func keepAwakeOn() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\WatchMyMedia`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("KeepAwake")
	return err != nil || v != 0
}

// keepAwakeSetting is the Keep awake Settings shows: the service's, or
// this account's.
func (w *workerUI) keepAwakeSetting() bool {
	if w.opts.Service {
		return service.WorkerKeepAwake()
	}
	return keepAwakeOn()
}

// setKeepAwakeSetting changes it; the service's, as an administrator.
func (w *workerUI) setKeepAwakeSetting(on bool) error {
	if !w.opts.Service {
		return setKeepAwake(on)
	}
	do := "off"
	if on {
		do = "on"
	}
	_, err := w.elevated("worker-keep-awake", do, worker.Choice{})
	return err
}

func setKeepAwake(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\WatchMyMedia`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	v := uint32(0)
	if on {
		v = 1
	}
	return k.SetDWordValue("KeepAwake", v)
}

// The switches between what the PC does, and between running the worker
// in the person's account and as the service. Each asks first, and ends
// by starting the tray again in its new mode.

// toWorker is a server's "Make this PC a worker…".
func (a *app) toWorker(dataDir string) {
	if !a.switching.CompareAndSwap(false, true) {
		return
	}
	defer a.switching.Store(false)
	s := a.controller.Snapshot()
	var watching []string
	for _, p := range s.Status.Plays {
		if p.User != "" && !contains(watching, p.User) {
			watching = append(watching, p.User)
		}
	}
	if !ask(0, worker.ToWorkerAsk(len(watching))) {
		return
	}
	saved := worker.LoadSaved(dataDir)
	saved.Role, saved.Done = worker.RoleWorker, false
	if err := saved.Save(dataDir); err != nil {
		Error(err)
		return
	}
	setRelaunch()
	postMessage.Call(a.window, closeMessage, 0, 0)
}

// toServer is a worker's "Use as a server…", and the first question's
// "Be my media server". From the service, it removes the service first,
// keeping its key in the person's Credential Manager for coming back.
func (w *workerUI) toServer(owner uintptr) {
	a := w.app
	if !a.switching.CompareAndSwap(false, true) {
		return
	}
	defer a.switching.Store(false)
	v := w.c.View()
	if w.kept().Role == worker.RoleWorker || w.opts.Service {
		if !ask(owner, worker.ToServerAsk(v.Status.ServerName(), v.Status.Plays, w.opts.Service)) {
			return
		}
	}
	if w.opts.Service {
		if !w.removeService(owner, "Switching to a server") {
			return
		}
	} else {
		w.c.Hold()
	}
	w.save(func(s *worker.Saved) { s.Role = worker.RoleServer })
	setRelaunch()
	postMessage.Call(a.window, closeMessage, 0, 0)
}

// changeStarts is Settings' Starts. Between the first two it changes only
// this account's sign-in; to or from the service it asks, and Windows asks
// for an administrator.
func (w *workerUI) changeStarts(owner uintptr, to worker.Starts) {
	a := w.app
	from := w.starts()
	change := worker.ChangeStarts(from, to)
	if !change.Install && !change.Remove {
		if change.SetLogin {
			if err := setLogin(change.Login); err != nil {
				Error(err)
			}
		}
		return
	}
	if !a.switching.CompareAndSwap(false, true) {
		return
	}
	defer a.switching.Store(false)
	q, _ := worker.StartsAsk(from, to, displayName())
	if !ask(owner, q) {
		return
	}
	switch {
	case change.Install && w.installService(owner):
	case change.Remove && w.removeService(owner, "Switching to "+to.Label(displayName())):
	default:
		return
	}
	if err := setLogin(change.Login); err != nil {
		Error(err)
	}
	setRelaunch()
	postMessage.Call(a.window, closeMessage, 0, 0)
}

var workerStages = []stage{{service.StageMake, "Make the WatchMyMedia worker service"}, {service.StageStart, "Start it"}}
var workerBackStages = []stage{{service.StageStart, "Stop the worker service"}, {service.StageMake, "Remove it"}}

// installService moves the worker into the service: the app's worker
// stops first, as the server takes one worker a PC, and the service takes
// its key, its server and Keep awake.
func (w *workerUI) installService(owner uintptr) bool {
	key, err := w.keys.Load()
	if err != nil {
		Error(err)
		return false
	}
	awake := keepAwakeOn()
	prep := service.WorkerPrep{Key: key, KeepAwake: &awake, MachineID: worker.MachineID(w.dir())}
	if b, err := os.ReadFile(filepath.Join(w.dir(), worker.FollowedFile)); err == nil {
		prep.Server = b
	}
	work, err := os.MkdirTemp("", "WatchMyMedia-worker-")
	if err != nil {
		Error(err)
		return false
	}
	defer os.RemoveAll(work)
	prepFile, progressFile := filepath.Join(work, "prep.json"), filepath.Join(work, "progress.json")
	if err = writeJSON(prepFile, prep); err != nil {
		Error(err)
		return false
	}
	// Two programs with one key would take each other's plays.
	w.c.Hold()
	for deadline := time.Now().Add(20 * time.Second); w.c.View().Phase != worker.PhaseIdle && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	proc, err := elevate("-service", "worker-install", "-prep", prepFile, "-progress", progressFile)
	if err != nil {
		w.c.Start()
		if !errors.Is(err, errDeclined) {
			Error(err)
		}
		return false
	}
	code := w.app.watchSwitch(proc, progressFile, "Switching to a service", workerStages, 0,
		"The worker is stopped until this finishes. You can close this window; it carries on.")
	if p := service.ReadProgress(progressFile); code != 0 || !p.OK {
		w.c.Start()
		dir, _ := service.WorkerDir()
		if w.app.switchFailed(p, "Couldn't switch to a service", "the worker runs from your account, as before", filepath.Join(dir, "Logs")) {
			go w.changeStarts(owner, worker.StartsAsService)
		}
		return false
	}
	// The Credential Manager's copy of the key stays until the service's
	// program joins with its own; the server and the machine's id stay too.
	w.mu.Lock()
	w.haveCopy, w.copyFor = prep.Key != "", worker.FollowedID(w.dir())
	w.mu.Unlock()
	return true
}

// removeService moves the worker back into the person's account, with the
// service's key, the server it follows and Keep awake. The service stops
// first, as the server takes one worker a PC.
func (w *workerUI) removeService(owner uintptr, title string) bool {
	dir, err := service.WorkerDir()
	if err != nil {
		Error(err)
		return false
	}
	work, err := os.MkdirTemp("", "WatchMyMedia-worker-")
	if err != nil {
		Error(err)
		return false
	}
	defer os.RemoveAll(work)
	progressFile := filepath.Join(work, "progress.json")
	proc, err := elevate("-service", "worker-remove", "-to", work, "-progress", progressFile)
	if err != nil {
		if !errors.Is(err, errDeclined) {
			Error(err)
		}
		return false
	}
	code := w.app.watchSwitch(proc, progressFile, title, workerBackStages, 0,
		"The worker is stopped until this finishes. You can close this window; it carries on.")
	if p := service.ReadProgress(progressFile); code != 0 || !p.OK {
		w.app.switchFailed(p, "Couldn't remove the worker service", "the worker service runs as before", filepath.Join(dir, "Logs"))
		return false
	}
	var back service.WorkerPrep
	if b, err := os.ReadFile(filepath.Join(work, service.WorkerHandBack)); err == nil {
		_ = json.Unmarshal(b, &back)
	}
	// The service's key, its server and the machine's id go where the
	// program reads them; the key moves into the Credential Manager once the
	// program joins with it. An older copy there goes first, as it would
	// be read before the file.
	if err = os.MkdirAll(w.dir(), 0o700); err != nil {
		Error(err)
	}
	if back.Key != "" {
		if err = w.keys.Delete(); err == nil {
			err = os.WriteFile(filepath.Join(w.dir(), worker.KeyFileName), []byte(back.Key+"\n"), 0o600)
		}
		if err != nil {
			Error(err)
		}
	}
	if len(back.Server) > 0 {
		if err = os.WriteFile(filepath.Join(w.dir(), worker.FollowedFile), back.Server, 0o600); err != nil {
			Error(err)
		}
	}
	if back.MachineID != "" {
		if err = os.WriteFile(filepath.Join(w.dir(), worker.MachineIDFile), []byte(back.MachineID), 0o600); err != nil {
			Error(err)
		}
	}
	if back.KeepAwake != nil {
		_ = setKeepAwake(*back.KeepAwake)
	}
	w.save(func(s *worker.Saved) { s.Role, s.Done = worker.RoleWorker, true })
	return true
}

// leave is Settings' "Leave …": the server forgets this PC, and setup
// opens to choose another. The service's needs an administrator.
func (w *workerUI) leave(owner uintptr) {
	v := w.c.View()
	if !ask(owner, worker.LeaveAsk(v.Status.ServerName(), w.opts.Service)) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	old := v.Status.Server
	offline, err := w.c.Leave(ctx)
	if err != nil {
		if !errors.Is(err, errQuiet) {
			Error(err)
		}
		return
	}
	if w.opts.Service {
		// A copy from before the service took over.
		_ = w.keys.Delete()
		w.mu.Lock()
		w.haveCopy = false
		w.mu.Unlock()
	}
	if offline && old.Address != "" {
		// Setup says to remove the PC on the server that wasn't told.
		w.setLeft(&old)
	}
	w.save(func(s *worker.Saved) { s.Done = false })
	w.openSetup(worker.StepServer)
}
