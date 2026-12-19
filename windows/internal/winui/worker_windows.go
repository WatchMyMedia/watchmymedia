package winui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"watchmymedia/windows/internal/power"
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
	updateMessage = 0x8007 // install the update the server needs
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
	// updating is the version being installed; tried, the one last looked
	// for in the update feed, and when.
	updating string
	tried    string
	triedAt  time.Time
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
		w.c.Run(ctx)
	})
}

// dir is the worker's folder in this account.
func (w *workerUI) dir() string { return filepath.Join(w.opts.DataDir, "Worker") }

// admin asks the service's program, as an administrator, for what its users
// may not ask, after Windows asks for one.
func (w *workerUI) admin(_ context.Context, do string, choice worker.Choice) error {
	return w.elevated("worker-control", do, choice)
}

// elevated runs one of the worker service's -service actions as an
// administrator, and says what went wrong in it.
func (w *workerUI) elevated(action, do string, choice worker.Choice) error {
	work, err := os.MkdirTemp("", "WatchMyMedia-worker-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	progress := filepath.Join(work, "progress.json")
	proc, err := elevate("-service", action, "-do", do, "-server-id", choice.ID, "-server-address", choice.Address, "-progress", progress)
	if errors.Is(err, errDeclined) {
		return errQuiet
	}
	if err != nil {
		return err
	}
	if exitCode(proc) != 0 {
		if p := service.ReadProgress(progress); p.Message != "" {
			return errors.New(p.Message)
		}
		return errors.New("the worker service didn't take the change")
	}
	return nil
}

// LeaveWorker has the server this account's worker joined forget it, as
// WatchMyMedia is uninstalled, and forgets its key and server. The tray has
// quit by then: the server takes one worker a PC. A server it can't reach
// is left as it is, and so are the key and server, for a new install.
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
	if err := worker.LeaveNow(ctx, serverExe(), dir, "windows-app", key, log); err != nil {
		fmt.Fprintf(log, "WatchMyMedia couldn't leave its server as it was uninstalled: %v\n", err)
		return nil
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

func (w *workerUI) updatingTo() string { w.mu.Lock(); defer w.mu.Unlock(); return w.updating }

// tip is the icon's tooltip: what the PC is doing.
func (w *workerUI) tip() string {
	head, _ := worker.Describe(w.c.View(), w.updatingTo())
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
	case updateMessage:
		if a.updater != nil {
			a.updater.install()
		}
		return 0, true
	}
	return 0, false
}

// statusChanged runs on the tray's thread after each change.
func (w *workerUI) statusChanged() {
	v := w.c.View()
	w.keepAwake()
	if v.Have && v.Status.Update != nil {
		w.update(v.Status.Update.Version)
	}
}

// keepAwake holds off sleep as worker.KeepAwake says. The service's host
// does it for the service, not the tray.
func (w *workerUI) keepAwake() {
	on := !w.opts.Service && worker.KeepAwake(w.c.View(), power.OnPower(), keepAwakeOn())
	w.app.awake.Set(on, "WatchMyMedia converts video for its server")
}

// update installs version, which the server runs, once the update feed
// has it: a worker on another version takes no plays.
func (w *workerUI) update(version string) {
	if w.app.updater == nil {
		return // a development build: the person updates it
	}
	w.mu.Lock()
	if w.updating != "" || (w.tried == version && time.Since(w.triedAt) < time.Hour) {
		w.mu.Unlock()
		return
	}
	w.tried, w.triedAt = version, time.Now()
	w.mu.Unlock()
	go func() {
		feed, err := fetch(updateFeedURL)
		if err != nil {
			return
		}
		if newest, err := worker.NewestRelease(feed); err != nil || newest != version {
			return // not released for Windows yet; the next change looks again
		}
		w.mu.Lock()
		w.updating = version
		w.mu.Unlock()
		postMessage.Call(w.app.window, statusMessage, 0, 0)
		postMessage.Call(w.app.window, updateMessage, 0, 0)
	}()
}

func fetch(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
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
	items := worker.Menu(v, w.updatingTo())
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
		if addr := v.Status.Server.Address; addr != "" {
			go OpenURL(addr)
		}
	case worker.MenuSettings:
		w.openSettings()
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
	return w.elevated("worker-keep-awake", do, worker.Choice{})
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
// "Run my media server". From the service, it removes the service first,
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
	prep := service.WorkerPrep{Key: key, KeepAwake: &awake}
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
	// The service keeps them now.
	_ = w.keys.Delete()
	_ = os.Remove(filepath.Join(w.dir(), worker.FollowedFile))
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
	if back.Key != "" {
		if err = w.keys.Save(back.Key); err != nil {
			Error(err)
		}
	}
	if len(back.Server) > 0 {
		if err = os.MkdirAll(w.dir(), 0o700); err == nil {
			err = os.WriteFile(filepath.Join(w.dir(), worker.FollowedFile), back.Server, 0o600)
		}
		if err != nil {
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
	if err := w.c.Leave(ctx); err != nil {
		if !errors.Is(err, errQuiet) {
			Error(err)
		}
		return
	}
	w.save(func(s *worker.Saved) { s.Done = false })
	w.openSetup(worker.StepServer)
}
