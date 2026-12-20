// Package winui owns a Win32 message loop and the native notification-area menu.
// It uses the system's menu theme, keyboard handling and DPI scaling.
package winui

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
	"watchmymedia/windows/internal/power"
	"watchmymedia/windows/internal/server"
	"watchmymedia/windows/internal/service"
	"watchmymedia/windows/internal/worker"

	"watchmymedia/windows/internal/release"
)

var user32 = windows.NewLazySystemDLL("user32.dll")
var shell32 = windows.NewLazySystemDLL("shell32.dll")
var registerClass = user32.NewProc("RegisterClassExW")
var createWindow = user32.NewProc("CreateWindowExW")
var defWindow = user32.NewProc("DefWindowProcW")
var getMessage = user32.NewProc("GetMessageW")
var dispatchMessage = user32.NewProc("DispatchMessageW")
var translateMessage = user32.NewProc("TranslateMessage")
var postMessage = user32.NewProc("PostMessageW")
var postQuit = user32.NewProc("PostQuitMessage")
var registerMessage = user32.NewProc("RegisterWindowMessageW")
var notifyIcon = shell32.NewProc("Shell_NotifyIconW")
var createMenu = user32.NewProc("CreatePopupMenu")
var appendMenu = user32.NewProc("AppendMenuW")
var trackMenu = user32.NewProc("TrackPopupMenu")
var destroyMenu = user32.NewProc("DestroyMenu")
var getCursor = user32.NewProc("GetCursorPos")
var setForeground = user32.NewProc("SetForegroundWindow")
var setTimer = user32.NewProc("SetTimer")
var killTimer = user32.NewProc("KillTimer")
var destroyWindow = user32.NewProc("DestroyWindow")
var loadImage = user32.NewProc("LoadImageW")
var destroyIcon = user32.NewProc("DestroyIcon")
var messageBox = user32.NewProc("MessageBoxW")

const callbackMessage = 0x8001
const closeMessage = 0x8002

type point struct{ X, Y int32 }
type msg struct {
	Window         uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Point          point
	Private        uint32
}
type windowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}
type iconData struct {
	Size               uint32
	Window             uintptr
	ID, Flags, Message uint32
	Icon               uintptr
	Tip                [128]uint16
	State, StateMask   uint32
	Info               [256]uint16
	Version            uint32
	Title              [64]uint16
	InfoFlags          uint32
	GUID               windows.GUID
	BalloonIcon        uintptr
}

// Backend is what the tray shows and controls: the controller that runs
// this account's own server, or the watcher of the Windows service.
type Backend interface {
	Snapshot() server.Snapshot
	Run(ctx context.Context)
	Restart(newPort bool)
	LogPath() string
}

// serviceBackend is the watcher's extra: the service starts and stops on
// its own.
type serviceBackend interface {
	Backend
	Stop()
	Start()
}

type app struct {
	updater    *updater
	window     uintptr
	icon       iconData
	icons      [2]uintptr
	controller Backend   // a server's
	worker     *workerUI // a worker's, in place of controller
	// switching: a switch to or from the service is under way, on its
	// own thread. notified: unreadable folders already told about.
	switching atomic.Bool
	notified  map[string]bool
	balloons  chan balloon
	version   string
	cancel    context.CancelFunc
	done      chan struct{}
	closing   bool
	awake     power.Request
	taskbar   uint32
}

// newApp is a tray app of version, which it shows as 3.3.0 whether the
// build was stamped with the release's tag (v3.3.0) or not.
func newApp(version string) *app {
	return &app{version: release.Bare(version), notified: map[string]bool{}}
}

var active *app // only accessed on the pinned message-loop thread
func u16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}
func Error(e error) { errorBox(0, e) }

// errorBox says what went wrong in a box with OK, over owner when there
// is one: the window the change was made in.
func errorBox(owner uintptr, e error) {
	messageBox.Call(owner, uintptr(unsafe.Pointer(u16(e.Error()))), uintptr(unsafe.Pointer(u16("WatchMyMedia"))), 0x10)
}
func OpenURL(url string) {
	if e := windows.ShellExecute(0, u16("open"), u16(url), nil, nil, 1); e != nil {
		Error(e)
	}
}
func objectName(suffix string) (*uint16, error) {
	u, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return nil, e
	}
	return windows.UTF16PtrFromString(`Local\WatchMyMedia-` + u.User.Sid.String() + "-" + suffix)
}

// QuitExisting asks this account's tray to quit, and waits until it has.
func QuitExisting() error {
	asked, e := signal("quit")
	if e != nil || !asked {
		return e
	}
	return waitForQuit()
}

// trayHeld is what a running tray holds: its instance mutex, and the events
// that ask it to quit and to open. Installer and second-launch events are
// per user, not per data directory: one app per user, with an explicit port
// conflict for other users.
type trayHeld struct{ instance, quit, open windows.Handle }

// errRunning: another tray of this account holds the instance mutex.
var errRunning = errors.New("WatchMyMedia is already running for this account")

// claim takes the instance mutex and makes the events at once after it,
// before anything else a tray does as it starts, so a tray that is still
// starting can already be asked to quit. An install's quitter that found
// none took a starting tray for no tray at all.
func claim() (held trayHeld, err error) {
	name, err := objectName("instance")
	if err != nil {
		return held, err
	}
	held.instance, err = windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		held.close()
		return trayHeld{}, errRunning
	}
	if err != nil {
		return trayHeld{}, err
	}
	for _, e := range []struct {
		kind  string
		event *windows.Handle
	}{{"quit", &held.quit}, {"open", &held.open}} {
		n, err := objectName(e.kind)
		if err == nil {
			*e.event, err = windows.CreateEvent(nil, 0, 0, n)
		}
		if err != nil {
			held.close()
			return trayHeld{}, err
		}
	}
	return held, nil
}

func (h trayHeld) close() {
	for _, x := range []windows.Handle{h.open, h.quit, h.instance} {
		if x != 0 {
			windows.CloseHandle(x)
		}
	}
}

// signalWait is how long signal waits for a starting tray's event.
var signalWait = 10 * time.Second

// signal sets this account's tray's quit or open event, and says whether
// there was a tray to ask. Its instance mutex without the event is a tray
// claim hasn't finished: that waits for the event, and is never taken for
// no tray.
func signal(kind string) (asked bool, err error) {
	event, err := objectName(kind)
	if err != nil {
		return false, err
	}
	instance, err := objectName("instance")
	if err != nil {
		return false, err
	}
	deadline := time.Now().Add(signalWait)
	for {
		h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, event)
		if err == nil {
			defer windows.CloseHandle(h)
			return true, windows.SetEvent(h)
		}
		if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return false, err
		}
		m, err := windows.OpenMutex(windows.SYNCHRONIZE, false, instance)
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return false, nil
		}
		if err == nil {
			windows.CloseHandle(m)
		}
		if time.Now().After(deadline) {
			return false, fmt.Errorf("WatchMyMedia is running for this account but couldn't be asked to %s", kind)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// relaunch: the tray closed to start again in the other mode, after a
// switch. Only the message loop's thread sets and reads it.
var relaunch atomic.Bool

func setRelaunch() { relaunch.Store(true) }

// Relaunch says the tray closed to start again, after a switch.
func Relaunch() bool { return relaunch.Load() }

// notify shows a notification from the icon.
// It may be called from any thread.
func (a *app) notify(title, text string) {
	select {
	case a.balloons <- balloon{title, text}:
		postMessage.Call(a.window, notifyMessage, 0, 0)
	default:
	}
}

type balloon struct{ title, text string }

const notifyMessage = 0x8005

func (a *app) showBalloon(b *balloon) {
	a.icon.Flags |= 0x10 // NIF_INFO
	a.icon.Info, a.icon.Title = [256]uint16{}, [64]uint16{}
	info, _ := windows.UTF16FromString(b.text)
	title, _ := windows.UTF16FromString(b.title)
	copy(a.icon.Info[:255], info)
	copy(a.icon.Title[:63], title)
	a.icon.InfoFlags = 1 // NIIF_INFO
	notifyIcon.Call(1, uintptr(unsafe.Pointer(&a.icon)))
	a.icon.Flags &^= 0x10
}

// Run runs the tray for this account's server, or the server's service,
// until it quits.
func Run(c Backend, version string) error {
	a := newApp(version)
	a.controller = c
	return a.run(c.Run)
}

// run shows the icon and runs the message loop, with work running until
// the tray closes.
func (a *app) run(work func(ctx context.Context)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	held, e := claim()
	if errors.Is(e, errRunning) {
		_, e = signal("open")
		return e
	}
	if e != nil {
		return e
	}
	defer held.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.cancel, a.done, a.balloons = cancel, make(chan struct{}), make(chan balloon, 4)
	active = a
	defer func() { active = nil }()
	var instance windows.Handle
	if e := windows.GetModuleHandleEx(0, nil, &instance); e != nil {
		return e
	}
	wc := windowClass{Instance: uintptr(instance), Proc: syscall.NewCallback(windowProc), Name: u16(trayClass)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, e := registerClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("register tray window: %w", e)
	}
	h, _, e := createWindow.Call(0, uintptr(unsafe.Pointer(wc.Name)), uintptr(unsafe.Pointer(wc.Name)), 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if h == 0 {
		return fmt.Errorf("create tray window: %w", e)
	}
	a.window = h
	defer destroyWindow.Call(h)
	a.icon = iconData{Window: h, ID: 1, Flags: 1 | 2 | 4 | 0x80, Message: callbackMessage}
	a.icon.Size = uint32(unsafe.Sizeof(a.icon))
	for i, id := range []uintptr{2, 3} {
		a.icons[i], _, _ = loadImage.Call(uintptr(instance), id, 1, 0, 0, 0x40)
		if a.icons[i] == 0 {
			return fmt.Errorf("load tray icon resource %d", id)
		}
		defer destroyIcon.Call(a.icons[i])
	}
	a.taskbar = uint32(call(registerMessage, uintptr(unsafe.Pointer(u16("TaskbarCreated")))))
	if !a.refreshIcon(0) {
		return fmt.Errorf("Windows could not add the notification-area icon")
	}
	defer notifyIcon.Call(2, uintptr(unsafe.Pointer(&a.icon)))
	a.updater, e = newUpdater(a.version, func() { postMessage.Call(h, closeMessage, 0, 0) })
	if e != nil {
		return fmt.Errorf("initialise Windows updates: %w", e)
	}
	defer a.updater.close()
	// A server's tray reads its status every second; a worker's is told.
	if a.worker == nil {
		setTimer.Call(h, 1, 1000, 0)
		defer killTimer.Call(h, 1)
	}
	// The events claim made: an ask that came while the tray started waits
	// in its event until now.
	for kind, event := range map[string]windows.Handle{"quit": held.quit, "open": held.open} {
		go func(kind string, event windows.Handle) {
			for {
				r, e := windows.WaitForSingleObject(event, 500)
				if e != nil {
					return
				}
				select {
				case <-ctx.Done():
					return
				default:
				}
				if r == windows.WAIT_OBJECT_0 {
					m := uintptr(closeMessage)
					if kind == "open" {
						m = 0x8003
					}
					postMessage.Call(h, m, 0, 0)
				}
			}
		}(kind, event)
	}
	go func() { work(ctx); close(a.done) }()
	defer func() { cancel(); <-a.done; a.awake.Release() }()
	var m msg
	for {
		r, _, e := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) == -1 {
			return e
		}
		if r == 0 {
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
func call(p *windows.LazyProc, args ...uintptr) uintptr { r, _, _ := p.Call(args...); return r }
func windowProc(hwnd uintptr, message uint32, w, l uintptr) uintptr {
	a := active
	if a == nil {
		return call(defWindow, hwnd, uintptr(message), w, l)
	}
	if a.worker != nil {
		if r, ok := a.worker.message(message, w, l); ok {
			return r
		}
	}
	switch message {
	case callbackMessage:
		switch uint16(l) {
		case 0x7b:
			a.menu()
		case 0x400, 0x401:
			a.open("")
		case 0x405: // NIN_BALLOONUSERCLICK
			if s := a.controller.Snapshot(); s.Service && len(s.Status.UnreadableFolders) > 0 {
				go a.giveAccess(s.Status.UnreadableFolders)
			}
		}
		return 0
	case notifyMessage:
		for {
			select {
			case b := <-a.balloons:
				a.showBalloon(&b)
			default:
				return 0
			}
		}
	case 0x8003:
		a.open("")
		return 0
	case 0x113:
		a.refreshIcon(1)
		s := a.snapshot()
		a.awake.Set(s.Playing() && !s.Service, "WatchMyMedia is streaming")
		a.tellUnreadable(s)
		return 0
	case 0x1a:
		a.refreshIcon(1)
		return 0
	case 0x11:
		a.beginClose()
		return 1 // WM_QUERYENDSESSION
	case 0x16:
		if w != 0 {
			a.beginClose()
		}
		return 0
	case closeMessage, 0x10:
		a.beginClose()
		return 0
	case 0x8004:
		postQuit.Call(0)
		return 0
	}
	if message == a.taskbar {
		a.refreshIcon(0)
		return 0
	}
	return call(defWindow, hwnd, uintptr(message), w, l)
}
func (a *app) beginClose() {
	if a.closing {
		return
	}
	a.closing = true
	a.cancel()
	go func() { <-a.done; postMessage.Call(a.window, 0x8004, 0, 0) }()
}

// snapshot is the backend's, saying "switching" while a switch runs.
func (a *app) snapshot() server.Snapshot {
	s := a.controller.Snapshot()
	if a.switching.Load() && s.State != "running" {
		s.State = "switching"
	}
	return s
}

// tellUnreadable notifies once of each library folder the service can't
// read; selecting the notification gives it access.
func (a *app) tellUnreadable(s server.Snapshot) {
	if !s.Service {
		return
	}
	for _, f := range s.Status.UnreadableFolders {
		if a.notified[f.Path] {
			continue
		}
		a.notified[f.Path] = true
		a.showBalloon(&balloon{"WatchMyMedia can't read a library folder",
			f.Path + "\nSelect this to give the WatchMyMedia service access."})
		return
	}
}

func (a *app) open(path string) {
	if s := a.controller.Snapshot(); s.State == "running" {
		go OpenURL(server.URL(s.Port, path))
	}
}

// tip is the icon's tooltip: a worker's first line as its menu says it,
// or the server's state after the app's name.
func (a *app) tip() string {
	if a.worker != nil {
		return a.worker.tip()
	}
	return "WatchMyMedia · " + a.snapshot().Label()
}

func (a *app) refreshIcon(action uintptr) bool {
	index := 0
	if k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE); e == nil {
		v, _, _ := k.GetIntegerValue("SystemUsesLightTheme")
		k.Close()
		if v == 0 {
			index = 1
		}
	}
	a.icon.Icon = a.icons[index]
	a.icon.Tip = [128]uint16{}
	tip, _ := windows.UTF16FromString(a.tip())
	if len(tip) > 128 {
		tip = append(tip[:127], 0)
	}
	copy(a.icon.Tip[:], tip)
	if call(notifyIcon, action, uintptr(unsafe.Pointer(&a.icon))) == 0 {
		return false
	}
	if action == 0 {
		a.icon.Version = 4
		notifyIcon.Call(4, uintptr(unsafe.Pointer(&a.icon)))
	}
	return true
}

// Menu items.
const (
	itemOpen = iota + 1
	itemSetup
	itemActivity
	_
	itemLogs
	itemRestart
	itemUpdates
	itemOtherPort
	itemClose
	itemStop
	itemStart
	itemAccess
	itemToWorker
	itemWhenOpened = 20
	itemAtSignIn   = 21
	itemAsService  = 22
)

func (a *app) menu() {
	m := call(createMenu)
	if m == 0 {
		return
	}
	defer destroyMenu.Call(m)
	add := func(id uintptr, text string, flags uintptr) {
		appendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(u16(text))))
	}
	sep := func() { add(0, "", 0x800) }
	s := a.snapshot()
	svc, _ := a.controller.(serviceBackend)
	add(0, "WatchMyMedia · "+a.version, 2)
	add(0, s.Label(), 2)
	statusLine(m, 1, serverTone(s.State))
	switch {
	case s.Service && s.State == "stopped":
		add(0, "It starts again with Windows", 2)
	case s.Service && s.State == "failed" && s.Error == "":
		add(0, "Windows stopped restarting it", 2)
	}
	sep()
	if s.State == "conflict" {
		add(itemOtherPort, "Use another port", 0)
	} else if !(s.Service && s.State == "failed") {
		if label := service.AccessLabel(folderPaths(s.Status.UnreadableFolders)); s.Service && label != "" {
			add(itemAccess, label, 0)
		}
		if s.Status.SetupRequired || s.Status.SetupIncomplete {
			add(itemSetup, "Finish setup…", 0)
		}
		flags := uintptr(0)
		if s.State != "running" {
			flags = 2
		}
		add(itemOpen, "Open WatchMyMedia", flags)
		if s.State == "running" {
			sep()
			if len(s.Status.Plays) == 0 && len(s.Status.Sessions) == 0 {
				add(0, "No streams playing", 2)
			}
			for i, p := range s.Status.Plays {
				if i == 5 {
					add(0, "More in Activity…", 2)
					break
				}
				add(0, menuText(p.User+" · "+p.Title+" · "+p.Mode), 2)
			}
			if len(s.Status.Plays) == 0 {
				for _, p := range s.Status.Sessions {
					add(0, menuText("Streaming · "+p.Encoder), 2)
				}
			}
			add(itemActivity, "Open Activity", 0)
		}
	}
	sep()
	if s.State != "conflict" && !(s.Service && s.State == "failed") {
		a.startsMenu(m, s.Service)
	}
	add(itemLogs, "Show logs", 0)
	switch {
	case svc != nil && s.State == "stopped":
		add(itemStart, "Start server", 0)
	case svc != nil && (s.State == "running" || s.State == "starting"):
		add(itemRestart, "Restart server", 0)
		add(itemStop, "Stop server", 0)
	case a.switching.Load():
	default:
		add(itemRestart, "Restart server", 0)
	}
	if s.State == "running" {
		add(itemUpdates, "Check for updates…", 0)
	}
	// New on this release: the word at the right, where a menu puts what
	// goes with an item.
	own, _ := a.controller.(*server.Controller)
	if own != nil && s.State != "conflict" && !a.switching.Load() {
		add(itemToWorker, "Make this PC a worker…\tNew", 0)
	}
	sep()
	if s.Service {
		add(itemClose, "Close icon · server keeps running", 0)
	} else {
		add(itemClose, "Quit WatchMyMedia", 0)
	}
	var p point
	getCursor.Call(uintptr(unsafe.Pointer(&p)))
	setForeground.Call(a.window)
	id := call(trackMenu, m, 0x100|2, uintptr(p.X), uintptr(p.Y), 0, a.window, 0)
	postMessage.Call(a.window, 0, 0, 0)
	switch id {
	case itemOpen:
		a.open("")
	case itemSetup:
		a.open("setup")
	case itemActivity:
		a.open("activity")
	case itemAccess:
		go a.giveAccess(s.Status.UnreadableFolders)
	case itemWhenOpened, itemAtSignIn:
		if s.Service {
			go a.switchBack(id == itemAtSignIn)
		} else if e := setLogin(id == itemAtSignIn); e != nil {
			Error(e)
		}
	case itemAsService:
		if !s.Service {
			go a.switchToService()
		}
	case itemLogs:
		if s.Service {
			openFolder(filepath.Dir(a.controller.LogPath()))
			break
		}
		exe, _ := windows.GetSystemDirectory()
		e := windows.ShellExecute(0, u16("open"), u16(filepath.Join(exe, "explorer.exe")), u16(`/select,"`+a.controller.LogPath()+`"`), nil, 1)
		if e != nil {
			Error(e)
		}
	case itemRestart:
		if svc != nil && s.State == "failed" {
			svc.Start()
		} else {
			a.controller.Restart(false)
		}
	case itemStop:
		if svc != nil {
			svc.Stop()
		}
	case itemStart:
		if svc != nil {
			svc.Start()
		}
	case itemUpdates:
		if a.updater != nil {
			a.updater.check()
		} else {
			a.open("settings")
		}
	case itemOtherPort:
		a.controller.Restart(true)
	case itemToWorker:
		if own != nil {
			go a.toWorker(own.DataDir())
		}
	case itemClose:
		a.beginClose()
	}
}

// startsMenu is "When the server starts", the same three choices as the
// installer's: the first two change only this account's Run key, the third
// switches to the service and has Windows' shield beside it.
func (a *app) startsMenu(m uintptr, asService bool) {
	sub := call(createMenu)
	if sub == 0 {
		return
	}
	flags := uintptr(0)
	if a.switching.Load() {
		flags = 2
	}
	for _, item := range []struct {
		id   uintptr
		text string
	}{{itemWhenOpened, "When I open WatchMyMedia"}, {itemAtSignIn, "When I sign in"}, {itemAsService, "Before anyone signs in"}} {
		appendMenu.Call(sub, flags, item.id, uintptr(unsafe.Pointer(u16(item.text))))
	}
	shieldItem(sub, itemAsService)
	checked := uintptr(itemWhenOpened)
	switch {
	case asService:
		checked = itemAsService
	case loginEnabled():
		checked = itemAtSignIn
	}
	checkMenuRadioItem.Call(sub, itemWhenOpened, itemAsService, checked, 0)
	appendMenu.Call(m, 0x10, sub, uintptr(unsafe.Pointer(u16("When the server starts")))) // MF_POPUP
}

func folderPaths(folders []server.Folder) []string {
	out := make([]string, 0, len(folders))
	for _, f := range folders {
		out = append(out, f.Path)
	}
	return out
}

type menuItemInfo struct {
	size, mask, kind, state, id      uint32
	subMenu, checked, unchecked, tag uintptr
	text                             *uint16
	textLen                          uint32
	bitmap                           uintptr
}

var setMenuItemInfo = user32.NewProc("SetMenuItemInfoW")

// shieldItem puts Windows' shield beside a menu item that Windows asks an
// administrator for.
func shieldItem(menu, id uintptr) {
	if bmp := shieldBitmap(); bmp != 0 {
		info := menuItemInfo{mask: 0x80, bitmap: bmp} // MIIM_BITMAP
		info.size = uint32(unsafe.Sizeof(info))
		setMenuItemInfo.Call(menu, id, 0, uintptr(unsafe.Pointer(&info)))
	}
}

var (
	checkMenuRadioItem = user32.NewProc("CheckMenuRadioItem")
	setMenuDefaultItem = user32.NewProc("SetMenuDefaultItem")
)

// statusLine sets the menu's line at position in bold, as its default
// item, with the dot of its state's colour beside it.
func statusLine(menu uintptr, position uint32, t worker.Tone) {
	setMenuDefaultItem.Call(menu, uintptr(position), 1)
	if bmp := toneBitmap(t); bmp != 0 {
		info := menuItemInfo{mask: 0x80, bitmap: bmp} // MIIM_BITMAP
		info.size = uint32(unsafe.Sizeof(info))
		setMenuItemInfo.Call(menu, uintptr(position), 1, uintptr(unsafe.Pointer(&info)))
	}
}

// stockIcon is one of Windows' own icons at the small icon size, a new
// icon each time: SHGetStockIconInfo(id, SHGSI_ICON | SHGSI_SMALLICON).
func stockIcon(id uintptr) uintptr {
	type info struct {
		size        uint32
		icon        uintptr
		systemImage int32
		index       int32
		path        [260]uint16
	}
	si := info{}
	si.size = uint32(unsafe.Sizeof(si))
	if r, _, _ := shell32.NewProc("SHGetStockIconInfo").Call(id, 0x100|0x1, uintptr(unsafe.Pointer(&si))); r != 0 {
		return 0
	}
	return si.icon
}

// shieldIcon is Windows' shield (SIID_SHIELD).
func shieldIcon() uintptr { return stockIcon(77) }

// smallShield is one shield icon, kept for the windows that show it.
var smallShield = sync.OnceValue(shieldIcon)

// shieldBitmap is Windows' shield, drawn once into a bitmap with alpha for
// the menu.
var shieldBitmap = sync.OnceValue(func() uintptr {
	icon := shieldIcon()
	if icon == 0 {
		return 0
	}
	defer destroyIcon.Call(icon)
	gdi32 := windows.NewLazySystemDLL("gdi32.dll")
	cx := call(user32.NewProc("GetSystemMetrics"), 49) // SM_CXSMICON
	dc := call(gdi32.NewProc("CreateCompatibleDC"), 0)
	if dc == 0 {
		return 0
	}
	defer gdi32.NewProc("DeleteDC").Call(dc)
	type header struct {
		size                 uint32
		width, height        int32
		planes, bits         uint16
		compression, image   uint32
		xPerMeter, yPerMeter int32
		used, important      uint32
	}
	h := header{size: 40, width: int32(cx), height: -int32(cx), planes: 1, bits: 32}
	var bits uintptr
	bmp := call(gdi32.NewProc("CreateDIBSection"), dc, uintptr(unsafe.Pointer(&h)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return 0
	}
	old := call(gdi32.NewProc("SelectObject"), dc, bmp)
	user32.NewProc("DrawIconEx").Call(dc, 0, 0, icon, cx, cx, 0, 0, 3) // DI_NORMAL
	gdi32.NewProc("SelectObject").Call(dc, old)
	return bmp
})

func menuText(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "&", "&&"), "\t", " ")
	r := []rune(s)
	if len(r) > 100 {
		return string(r[:99]) + "…"
	}
	return s
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func loginEnabled() bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	v, _, e := k.GetStringValue("WatchMyMedia")
	exe, _ := os.Executable()
	return e == nil && v == `"`+exe+`"`
}
func setLogin(on bool) error {
	k, _, e := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	if !on {
		e = k.DeleteValue("WatchMyMedia")
		if errors.Is(e, windows.ERROR_FILE_NOT_FOUND) {
			return nil
		}
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	return k.SetStringValue("WatchMyMedia", `"`+exe+`"`)
}
