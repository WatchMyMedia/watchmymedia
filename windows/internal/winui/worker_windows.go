package winui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/files"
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
	// Grant: the approval page handed one back as this tray started.
	Grant *worker.Grant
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
	// to install; noTask, the version it found no task to ask for; byHand,
	// the version someone is installing from the menu, until the
	// installer ends.
	install worker.Install
	tried   string
	noTask  string
	byHand  string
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
	w, err := newWorkerUI(o)
	if err != nil {
		return err
	}
	// It runs from the start: setup chooses the server through it.
	if !o.Service && w.saved.Role == worker.RoleWorker {
		w.c.Start()
	}
	a := newApp(o.Version)
	a.worker = w
	w.app = a
	return a.run(func(ctx context.Context) {
		// Setup opens by itself until it's done.
		if !w.kept().Done && !o.Service {
			w.openSetup(0)
		}
		go w.watchUpdates(ctx)
		if o.Grant != nil {
			go w.redeem(*o.Grant)
		}
		w.c.Run(ctx)
	})
}

// newWorkerUI is the tray for a worker, before it runs. One that watches
// the service takes back the version this account's own worker last asked
// to update to (service.UpdateFile): that worker no longer runs, and the
// update task follows the service's ask alone while the service is
// installed, so the file would ask for its old server's release again
// once the service is gone.
func newWorkerUI(o WorkerOptions) (*workerUI, error) {
	w := &workerUI{opts: o, keys: worker.Credentials{Target: worker.KeyTarget}}
	w.saved = worker.LoadSaved(o.DataDir)
	cfg := worker.Config{OnChange: w.changed}
	if o.Service {
		dir, err := service.WorkerDir()
		if err != nil {
			return nil, err
		}
		cfg.Dir, cfg.Restart, cfg.Admin = dir, service.RestartWorker, w.admin
		// Left, the file is never read while the service is installed,
		// and this account's worker writes it again when it next runs.
		_ = os.Remove(filepath.Join(w.dir(), service.UpdateFile))
		if key, _ := w.keys.Load(); key != "" {
			w.haveCopy, w.copyFor = true, worker.FollowedID(w.dir())
		}
	} else {
		cfg.Executable, cfg.Dir, cfg.Install, cfg.Keys = o.Server, w.dir(), "windows-app", w.keys
		// Within the ten seconds an update gives the tray to quit.
		cfg.StopTimeout = 8 * time.Second
	}
	w.c = worker.New(cfg)
	return w, nil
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
	// A grant goes over the step's pipe, never its command line.
	var ask *service.Message
	if choice.Grant != nil {
		ask = &service.Message{Grant: choice.Grant}
	}
	run, err := runStep(ask, nil, "-service", action, "-do", do, "-server-id", choice.ID, "-server-address", choice.Address)
	if errors.Is(err, errDeclined) {
		return service.Progress{}, errQuiet
	}
	if err != nil {
		return service.Progress{}, err
	}
	code, p := run.wait()
	failed := code != 0
	switch {
	case failed && p.Message != "":
		return p, errors.New(p.Message)
	case failed:
		return p, errors.New("The worker service didn't take the change.")
	}
	return p, nil
}

// LeaveWorker has the server this account's worker joined forget it, as
// WatchMyMedia is uninstalled, forgets its key and server whatever the
// answer, and clears the worker's files from an account with no library
// (worker.Uninstalled). The tray has quit by then: the server takes one
// worker a PC.
func LeaveWorker(dataDir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return worker.Uninstalled(ctx, serverExe(), dataDir, "windows-app", worker.Credentials{Target: worker.KeyTarget})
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
	go w.do(0, notAsked, func(ctx context.Context) error {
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

// tip is the icon's tooltip: what the PC is doing, as the menu's first
// line says it.
func (w *workerUI) tip() string {
	return worker.Describe(w.c.View(), w.installing(), localTime).Head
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
	case wmCopyData: // the approval page's address, from a second copy
		l, ok := takeLink(lp)
		if !ok {
			return 0, true
		}
		w.link(l)
		return 1, true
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
	on := !w.opts.Service && worker.KeepAwake(w.c.View(), power.OnPower(), service.AppKeepAwake.On())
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
	in := worker.Install{Installed: w.app.version}
	// A development build has no feed: the person updates it.
	if feed, _ := release.Feed(); feed != "" && v.Have && v.Status.Update != nil {
		version := release.Bare(v.Status.Update.Version)
		w.mu.Lock()
		ask := !w.opts.Service && v.Status.AutoUpdates() && w.tried != version
		if ask {
			w.tried = version
		}
		w.mu.Unlock()
		if ask && service.AskForUpdate(version) != nil {
			// No task to ask, as before WatchMyMedia was installed with
			// it: someone installs it from the menu.
			w.mu.Lock()
			w.noTask = version
			w.mu.Unlock()
		}
		w.mu.Lock()
		noTask, byHand := w.noTask == version, w.byHand == version
		w.mu.Unlock()
		in = service.LastUpdate().Install(version, w.app.version, noTask)
		if byHand && in.Running == "" {
			in = worker.Install{Getting: version, Installed: w.app.version}
		}
	}
	if in != w.installing() {
		w.setInstall(in)
	}
}

// watchUpdates refreshes what the tray says of updates whenever the update
// task records a try, as Windows tells it (RegNotifyChangeKeyValue), until
// ctx ends.
func (w *workerUI) watchUpdates(ctx context.Context) {
	_ = service.WatchMachine(ctx, func() { postMessage.Call(w.app.window, statusMessage, 0, 0) })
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
	w.mu.Lock()
	w.byHand = version
	w.mu.Unlock()
	postMessage.Call(w.app.window, statusMessage, 0, 0)
	_ = exitCode(proc) // waits, and closes proc
	w.mu.Lock()
	w.byHand = ""
	w.mu.Unlock()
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
	items := worker.Menu(v, w.installing(), localTime)
	for i, item := range items {
		if i == 2 || i == len(items)-1 {
			appendMenu.Call(m, 0x800, 0, 0) // a separator
		}
		flags := uintptr(0)
		if item.ID == 0 || item.Disabled {
			flags = 2 // MF_DISABLED
		}
		appendMenu.Call(m, flags, uintptr(item.ID), uintptr(unsafe.Pointer(u16(menuText(item.Text)))))
		if item.Shield {
			shieldItem(m, uintptr(item.ID))
		}
	}
	// The first line in bold, after the dot of its state's colour.
	statusLine(m, 0, items[0].Tone)
	var p point
	getCursor.Call(uintptr(unsafe.Pointer(&p)))
	setForeground.Call(a.window)
	id := call(trackMenu, m, 0x100|2, uintptr(p.X), uintptr(p.Y), 0, a.window, 0)
	postMessage.Call(a.window, 0, 0, 0)
	switch id {
	case worker.MenuPause, worker.MenuResume:
		paused := id == worker.MenuPause
		go w.do(0, notSaved, func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{Paused: &paused}) })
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

// do runs one of the worker's actions, and says in words when it fails:
// otherwise, when the program refused it for a reason with none of its own.
// do makes a change, and says so in a box over owner, the window it was
// made in, when it didn't happen.
func (w *workerUI) do(owner uintptr, otherwise string, action func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := action(ctx); err != nil && !errors.Is(err, errQuiet) {
		errorBox(owner, errors.New(worker.Failed(err, w.c.View().Status.ServerName(), otherwise)))
	}
}

// Words for a change the program refused.
const (
	notSaved    = "Couldn't save that. Try again in a moment."
	notAsked    = "Couldn't ask again. Try again in a moment."
	notRetested = "Couldn't test this PC again. Try again in a moment."
)

// ask asks one of worker.Ask's questions in a task dialog: its question
// and words, with no sign beside them, and Windows' shield on its button
// when it needs an administrator.
func ask(owner uintptr, q worker.Ask) bool { return askDialog(owner, q).show() == askYes }

const askYes = 100

func askDialog(owner uintptr, q worker.Ask) *dialog {
	d := &dialog{owner: owner, instruction: q.Instruction, content: q.Content,
		buttons: []dialogButton{{askYes, q.Button}}, common: 0x8, defaultButton: askYes}
	if q.Shield {
		d.shield = askYes
	}
	return d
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

// keepAwakeSetting is the Keep awake Settings shows: the service's, or
// this account's.
func (w *workerUI) keepAwakeSetting() bool {
	if w.opts.Service {
		return service.ServiceKeepAwake.On()
	}
	return service.AppKeepAwake.On()
}

// setKeepAwakeSetting changes it; the service's, as an administrator.
func (w *workerUI) setKeepAwakeSetting(on bool) error {
	if !w.opts.Service {
		return service.AppKeepAwake.Set(on)
	}
	do := "off"
	if on {
		do = "on"
	}
	_, err := w.elevated("worker-keep-awake", do, worker.Choice{})
	return err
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
		if !w.removeService("Switching to a server") {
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
	case change.Install && w.installService():
	case change.Remove && w.removeService(worker.SwitchingTo(to, displayName())):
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

// A move into or out of the worker service: its elevated step, the window
// that follows it, and the one that says it failed and asks whether to try
// again. A test stands in for them.
var (
	moveStep   = runStep
	followMove = (*app).watchSwitch
	moveFailed = (*app).switchFailed
)

// installService moves the worker into the service: the app's worker
// stops first, as the server takes one worker a PC, and the service takes
// its key, its server and Keep awake. Try again, after it fails, tries
// again here, in the same switch.
func (w *workerUI) installService() bool {
	return untilDone(w.installServiceOnce)
}

func (w *workerUI) installServiceOnce() (done, again bool) {
	key, err := w.keys.Load()
	if err != nil {
		Error(err)
		return false, false
	}
	awake := service.AppKeepAwake.On()
	prep := service.WorkerPrep{Key: key, KeepAwake: &awake, MachineID: worker.MachineID(w.dir())}
	if b, err := os.ReadFile(filepath.Join(w.dir(), worker.FollowedFile)); err == nil {
		prep.Server = b
	}
	// Two programs with one key would take each other's plays.
	w.c.Hold()
	for deadline := time.Now().Add(20 * time.Second); w.c.View().Phase != worker.PhaseIdle && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	// The key goes over the step's pipe, never into a file outside the
	// service's own folder.
	run, err := moveStep(&service.Message{Worker: &prep}, nil, "-service", "worker-install")
	if err != nil {
		w.c.Start()
		if !errors.Is(err, errDeclined) {
			Error(err)
		}
		return false, false
	}
	code, p := followMove(w.app, run, "Switching to a service", workerStages, 0,
		"The worker is stopped until this finishes. You can close this window; it carries on.")
	if code != 0 || !p.OK {
		w.c.Start()
		dir, _ := service.WorkerDir()
		return false, moveFailed(w.app, p, "Couldn't switch to a service", "the worker runs from your account, as before", filepath.Join(dir, "Logs"))
	}
	// The Credential Manager's copy of the key stays until the service's
	// program joins with its own; the server and the machine's id stay too.
	w.mu.Lock()
	w.haveCopy, w.copyFor = prep.Key != "", worker.FollowedID(w.dir())
	w.mu.Unlock()
	return true, false
}

// keepFromService keeps what the worker service hands back as it goes: its
// key, the server it follows, the machine's id and Keep awake, where the
// program reads them. The key moves into the Credential Manager once the
// program joins with it; an older copy there goes first, as it would be
// read before the file.
func (w *workerUI) keepFromService(back service.WorkerPrep) error {
	if err := os.MkdirAll(w.dir(), 0o700); err != nil {
		return err
	}
	if back.Key != "" {
		if err := w.keys.Delete(); err != nil {
			return err
		}
		if err := files.Replace(filepath.Join(w.dir(), worker.KeyFileName), []byte(back.Key+"\n")); err != nil {
			return err
		}
	}
	if len(back.Server) > 0 {
		if err := files.Replace(filepath.Join(w.dir(), worker.FollowedFile), back.Server); err != nil {
			return err
		}
	}
	if back.MachineID != "" {
		if err := files.Replace(filepath.Join(w.dir(), worker.MachineIDFile), []byte(back.MachineID)); err != nil {
			return err
		}
	}
	if back.KeepAwake != nil {
		_ = service.AppKeepAwake.Set(*back.KeepAwake)
	}
	return nil
}

// removeService moves the worker back into the person's account, with the
// service's key, the server it follows and Keep awake. The service stops
// first, as the server takes one worker a PC. Try again, after it fails,
// tries again here, in the same switch.
func (w *workerUI) removeService(title string) bool {
	return untilDone(func() (bool, bool) { return w.removeServiceOnce(title) })
}

func (w *workerUI) removeServiceOnce(title string) (done, again bool) {
	dir, err := service.WorkerDir()
	if err != nil {
		Error(err)
		return false, false
	}
	// The step hands back the service's key, its server and Keep awake,
	// and removes the service's folder only once this account has kept
	// them.
	run, err := moveStep(nil, func(m service.Message) *service.Message {
		if m.Worker == nil {
			return nil
		}
		err := w.keepFromService(*m.Worker)
		if err != nil {
			Error(err)
		}
		return &service.Message{Kept: err == nil}
	}, "-service", "worker-remove")
	if err != nil {
		if !errors.Is(err, errDeclined) {
			Error(err)
		}
		return false, false
	}
	code, p := followMove(w.app, run, title, workerBackStages, 0,
		"The worker is stopped until this finishes. You can close this window; it carries on.")
	if code != 0 || !p.OK {
		return false, moveFailed(w.app, p, "Couldn't remove the worker service", "the worker service runs as before", filepath.Join(dir, "Logs"))
	}
	w.save(func(s *worker.Saved) { s.Role, s.Done = worker.RoleWorker, true })
	return true, false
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
