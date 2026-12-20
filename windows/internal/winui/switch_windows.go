package winui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/server"
	"watchmymedia/windows/internal/service"
	"watchmymedia/windows/internal/worker"
)

// Switching the server to a Windows service and back, from the tray's
// "When the server starts" choices. The tray prepares what only this
// account can see (its data, its libraries' folders, its mapped drives),
// asks, stops its own server, and runs WatchMyMedia.exe -service switch
// elevated, showing that step's stages. The elevated step puts everything
// back if any stage fails, and the tray starts its own server again.

var shellExecuteEx = shell32.NewProc("ShellExecuteExW")

type shellExecuteInfo struct {
	size          uint32
	mask          uint32
	hwnd          uintptr
	verb          *uint16
	file          *uint16
	params        *uint16
	dir           *uint16
	show          int32
	instApp       uintptr
	idList        uintptr
	class         *uint16
	keyClass      uintptr
	hotKey        uint32
	iconOrMonitor uintptr
	process       windows.Handle
}

// errDeclined: no to Windows' administrator prompt.
var errDeclined = errors.New("declined")

// elevate runs WatchMyMedia.exe with args as an administrator, after
// Windows asks, and returns its process.
func elevate(args ...string) (windows.Handle, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	return runAs(exe, windows.ComposeCommandLine(args))
}

// A step is a -service step run as an administrator, which talks to this
// tray over a pipe only this account and administrators may open, never
// through files at paths this account chose.
type step struct {
	mu   sync.Mutex
	last service.Progress
	done chan uint32 // its exit code, once it ended and all it said is read
}

// runStep starts WatchMyMedia.exe with args as an administrator, after
// Windows asks, sends it ask, and hands each Message it sends to got,
// whose answer, when there is one, goes back to it.
func runStep(ask *service.Message, got func(service.Message) *service.Message, args ...string) (*step, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	l, err := service.Listen(u.User.Sid)
	if err != nil {
		return nil, err
	}
	proc, err := elevate(append(args, "-pipe", l.Name)...)
	if err != nil {
		l.Close()
		return nil, err
	}
	s := &step{done: make(chan uint32, 1)}
	ended := make(chan struct{})
	var code uint32
	go func() { code = exitCode(proc); close(ended) }()
	go func() {
		defer l.Close()
		if link, err := l.Accept(ended); err == nil {
			if ask != nil {
				_ = link.Send(*ask)
			}
			for {
				m, err := link.Receive()
				if err != nil {
					break
				}
				if m.Progress != nil {
					s.mu.Lock()
					s.last = *m.Progress
					s.mu.Unlock()
				}
				if got != nil {
					if answer := got(m); answer != nil {
						_ = link.Send(*answer)
					}
				}
			}
			link.Close()
		}
		<-ended
		s.done <- code
	}()
	return s, nil
}

// progress is what the step last said.
func (s *step) progress() service.Progress { s.mu.Lock(); defer s.mu.Unlock(); return s.last }

// wait waits for the step to end, for its exit code and its last word.
func (s *step) wait() (uint32, service.Progress) {
	code := <-s.done
	s.done <- code
	return code, s.progress()
}

// runAs runs a program with its command line as an administrator, after
// Windows asks, and returns its process.
func runAs(exe, params string) (windows.Handle, error) {
	in := shellExecuteInfo{mask: 0x40 | 0x100, verb: u16("runas"), file: u16(exe), params: u16(params), dir: u16(filepath.Dir(exe))}
	in.size = uint32(unsafe.Sizeof(in))
	if r, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&in))); r == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, errDeclined
		}
		return 0, err
	}
	return in.process, nil
}

// exitCode waits for a process and returns its exit code.
func exitCode(p windows.Handle) uint32 {
	defer windows.CloseHandle(p)
	_, _ = windows.WaitForSingleObject(p, windows.INFINITE)
	var code uint32
	if windows.GetExitCodeProcess(p, &code) != nil {
		return 1
	}
	return code
}

func serverExe() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "watchmymedia-server.exe")
}

// displayName is the name Windows shows for this account, as on its
// Start menu, from the first place that has one: its display name in a
// domain, its full name on this PC (where an account signed in with a
// Microsoft account keeps its name), its account's name; else none, and
// the words then say "you".
func displayName() string {
	for _, from := range []func() string{domainName, fullName, accountName} {
		if name := worker.Shown(from()); name != "" {
			return name
		}
	}
	return ""
}

// Where displayName looks, in its order. A test stands in for them.
var (
	// domainName is the display name a domain keeps; off one, Windows
	// has none (ERROR_NONE_MAPPED).
	domainName = func() string {
		var buf [256]uint16
		n := uint32(len(buf))
		if windows.GetUserNameEx(windows.NameDisplay, &buf[0], &n) != nil {
			return ""
		}
		return windows.UTF16ToString(buf[:n])
	}
	// fullName is the full name this PC keeps for its account, when it
	// is one of this PC's own (localAccount).
	fullName = func() string {
		if account := localAccount(samName(), computerName()); account != "" {
			return fullNameOf(account)
		}
		return ""
	}
	accountName = func() string { return os.Getenv("USERNAME") }
	// samName is this account as DOMAIN\account, DOMAIN being this PC for
	// one of its own; computerName is this PC's name.
	samName = func() string {
		var buf [256]uint16
		n := uint32(len(buf))
		if windows.GetUserNameEx(windows.NameSamCompatible, &buf[0], &n) != nil {
			return ""
		}
		return windows.UTF16ToString(buf[:n])
	}
	computerName = func() string {
		var buf [windows.MAX_COMPUTERNAME_LENGTH + 1]uint16
		n := uint32(len(buf))
		if windows.GetComputerName(&buf[0], &n) != nil {
			return ""
		}
		return windows.UTF16ToString(buf[:n])
	}
	// fullNameOf is the full name this PC keeps for its account named
	// account (NetUserGetInfo, level 10), or none.
	fullNameOf = func(account string) string {
		p, err := windows.UTF16PtrFromString(account)
		var info *byte
		if err != nil || windows.NetUserGetInfo(nil, p, 10, &info) != nil {
			return ""
		}
		defer windows.NetApiBufferFree(info)
		return windows.UTF16PtrToString((*windows.UserInfo10)(unsafe.Pointer(info)).FullName)
	}
)

// localAccount is the account in sam, DOMAIN\account, when DOMAIN is this
// PC (computer): a domain's account, away from its domain, may share its
// name with one of this PC's, whose full name is someone else's.
func localAccount(sam, computer string) string {
	domain, account, ok := strings.Cut(sam, `\`)
	if !ok || computer == "" || !strings.EqualFold(domain, computer) {
		return ""
	}
	return account
}

// switchToService is the choice "Before anyone signs in" while the tray
// runs this account's own server.
func (a *app) switchToService() {
	if !a.switching.CompareAndSwap(false, true) {
		return
	}
	retry := false
	defer func() {
		a.switching.Store(false)
		if retry {
			go a.switchToService()
		}
	}()
	c, ok := a.controller.(*server.Controller)
	if !ok {
		return
	}
	if st, err := service.Query(); err == nil && st.Installed {
		(&dialog{icon: tdInformationIcon, instruction: "The server already runs as a service on this PC",
			content: "There is one service a PC, and it serves another account's library. Your server keeps starting when you sign in, with its own library.",
			common:  0x20}).show()
		return
	}
	prep, err := service.Prepare(c.DataDir(), serverExe())
	if err != nil {
		Error(err)
		return
	}
	dataDir, _ := service.DefaultDataDir()
	snap := c.Snapshot()
	var watching []string
	for _, p := range snap.Status.Plays {
		if p.User != "" && !contains(watching, p.User) {
			watching = append(watching, p.User)
		}
	}
	content := "Windows will run it as a service, under an account of its own, WatchMyMedia."
	switch len(watching) {
	case 0:
	case 1:
		content += " " + watching[0] + " is watching: playback stops for about a minute."
	default:
		content += " " + strings.Join(watching, " and ") + " are watching: playback stops for about a minute."
	}
	if prep.From != "" {
		content += "\n\nMoves: Your library data from " + prep.From + " to " + dataDir + ", " + service.GB(prep.Bytes) + ": accounts, watch history, libraries, settings, pictures and seek thumbnails."
	}
	if len(prep.Drives) > 0 {
		var mapped, remotes []string
		for _, f := range prep.Folders {
			if r := prep.Rewrite(f.Path); r != f.Path {
				mapped = append(mapped, f.Path)
				remotes = append(remotes, r)
			}
		}
		letters := make([]string, 0, len(prep.Drives))
		for _, d := range prep.Drives {
			letters = append(letters, d.Drive)
		}
		content += fmt.Sprintf("\n\nChanges: %s use drive %s, which a service can't see. They become the path %s stands for, %s.",
			count(len(mapped), "library folder", "library folders"), strings.Join(letters, " and "), strings.Join(letters, " and "), strings.Join(remotes, " and "))
	}
	if local := prep.Local(); len(local) > 0 {
		read, write := 0, 0
		for _, f := range local {
			if f.Write {
				write++
			} else {
				read++
			}
		}
		content += "\n\nGets access: The WatchMyMedia account is given read access to your " + count(read, "library folder", "library folders") + " on this PC"
		if write > 0 {
			content += ", and read and write to the recordings folder"
		}
		content += "."
	}
	const switchButton = 100
	if (&dialog{icon: tdShieldIcon, instruction: "Run the server before anyone signs in?", content: content,
		buttons: []dialogButton{{switchButton, "Switch to a service"}}, common: 0x8, defaultButton: switchButton, shield: switchButton}).show() != switchButton {
		return
	}
	c.Hold()
	for deadline := time.Now().Add(30 * time.Second); c.Snapshot().State != "stopped" && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
	}
	run, err := runStep(&service.Message{Prep: &prep}, nil, "-service", "switch")
	if err != nil {
		c.Release()
		if errors.Is(err, errDeclined) {
			a.notify("Nothing changed", "The server still "+startsWhen()+".")
			return
		}
		Error(err)
		return
	}
	code, p := a.watchSwitch(run, "Switching to a service", toServiceStages(prep), prep.Bytes, serverStopped)
	if code == 0 && p.OK {
		_ = service.Cleanup(c.DataDir())
		port := p.Port
		if port == 0 {
			port = prep.Port
		}
		what := "It runs as the WatchMyMedia service, port " + strconv.Itoa(port) + ", as before.\nYour data is in " + dataDir + "; nothing was left behind or lost."
		var changed []string
		for _, f := range prep.Folders {
			if r := prep.Rewrite(f.Path); r != f.Path {
				changed = append(changed, f.Path+" is now "+r)
			}
		}
		if len(changed) > 0 {
			what += "\n" + strings.Join(changed, ".\n") + "."
		}
		what += "\n\nWhat happens next: It starts with Windows, a little after startup, even when nobody signs in."
		hosts := prep.Hosts()
		next := dialogButton{101, "Open WatchMyMedia"}
		path := ""
		if len(hosts) > 0 {
			what += "\n" + strings.Join(hosts, " and ") + " needs a sign-in before its folders can be read: give the server a user the NAS knows."
			next, path = dialogButton{101, "Sign in to " + hosts[0] + "…"}, "settings/libraries"
		}
		if (&dialog{icon: tdInformationIcon, instruction: "The server now starts before anyone signs in", content: what,
			buttons: []dialogButton{next}, common: 0x20, defaultButton: 101}).show() == 101 {
			OpenURL(server.URL(port, path))
		}
		setRelaunch()
		postMessage.Call(a.window, closeMessage, 0, 0)
		return
	}
	c.Release()
	retry = a.switchFailed(p, "Couldn't switch to a service", "the server is running from your account and "+startsWhen()+", as before", serviceLogs())
}

// switchBack is "When I sign in" or "When I open WatchMyMedia" while the
// server runs as the service: the data comes back to this account.
func (a *app) switchBack(login bool) {
	if !a.switching.CompareAndSwap(false, true) {
		return
	}
	retry := false
	defer func() {
		a.switching.Store(false)
		if retry {
			go a.switchBack(login)
		}
	}()
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		Error(err)
		return
	}
	to := filepath.Join(base, "WatchMyMedia")
	dataDir, _ := service.DefaultDataDir()
	if st, err := service.Query(); err == nil && st.DataDir != "" {
		dataDir = st.DataDir
	}
	instruction, button, done := "Start the server when you sign in instead?", "Start when I sign in", "The server now starts when you sign in"
	if !login {
		instruction, button, done = "Start the server only when you open WatchMyMedia?", "Start when I open it", "The server now starts when you open WatchMyMedia"
	}
	who := "you"
	if name := displayName(); name != "" {
		who = "you, " + name + ","
	}
	content := "The WatchMyMedia service and its account are removed. The server then runs only while " + who + " are signed in." +
		"\n\nMoves: Library data from " + dataDir + " to your account, " + to + "." +
		"\nStays: Network paths, which your account reaches with its own sign-in to each NAS. Access given to folders is removed with the account."
	const backButton = 100
	if (&dialog{icon: tdShieldIcon, instruction: instruction, content: content,
		buttons: []dialogButton{{backButton, button}}, common: 0x8, defaultButton: backButton, shield: backButton}).show() != backButton {
		return
	}
	// The step moves the data into this account's own folder, which it
	// reads from this account, not from here.
	run, err := runStep(nil, nil, "-service", "switch-back")
	if err != nil {
		if !errors.Is(err, errDeclined) {
			Error(err)
		} else {
			a.notify("Nothing changed", "The server still starts before anyone signs in.")
		}
		return
	}
	code, p := a.watchSwitch(run, "Switching back", backStages, 0, serverStopped)
	if code == 0 && p.OK {
		if err := setLogin(login); err != nil {
			Error(err)
		}
		(&dialog{icon: tdInformationIcon, instruction: done,
			content: "Your data is in " + to + ". The WatchMyMedia service and its account are gone; its logs stay in " + filepath.Join(dataDir, "Logs") + ".",
			common:  0x20}).show()
		setRelaunch()
		postMessage.Call(a.window, closeMessage, 0, 0)
		return
	}
	retry = a.switchFailed(p, "Couldn't switch back", "the service is running as before", serviceLogs())
}

type stage struct{ id, words string }

func toServiceStages(p service.Prep) []stage {
	folders := "Give it your library folders"
	if n := len(p.Local()); n > 0 {
		folders = "Give it your " + count(n, "library folder", "library folders")
	}
	return []stage{{service.StageStop, "Stop the server"}, {service.StageMake, "Make the WatchMyMedia service and account"},
		{service.StageMove, "Move your library data"}, {service.StageFolders, folders}, {service.StageStart, "Start the service"}}
}

var backStages = []stage{{service.StageStart, "Stop the service"}, {service.StageMove, "Move your library data"},
	{service.StageFolders, "Take back the folders' access"}, {service.StageMake, "Remove the service and its account"}}

// serverStopped is what a switch of the server's says while it runs.
const serverStopped = "The server is stopped until this finishes. You can close this window; it carries on."

// watchSwitch shows the elevated step's stages until it ends, and returns
// its exit code and last word. Closing the dialog leaves it running; the
// icon then says "Switching…".
func (a *app) watchSwitch(run *step, title string, stages []stage, total int64, note string) (uint32, service.Progress) {
	codeCh := run.done
	var code uint32
	ended := false
	d := &dialog{instruction: title, content: note, common: 0x20, progress: true}
	last := ""
	d.timer = func(d *dialog) {
		select {
		case code = <-codeCh:
			ended = true
			d.finish()
			return
		default:
		}
		p := run.progress()
		var lines []string
		for _, s := range stages {
			mark := "    "
			if contains(p.Done, s.id) {
				mark = "✓  "
			} else if p.Stage == s.id {
				mark = "→  "
			}
			words := s.words
			if s.id == service.StageMove && p.Stage == s.id && p.Total > 0 {
				words += fmt.Sprintf("  %.1f of %s", float64(p.Bytes)/(1<<30), service.GB(p.Total))
			}
			lines = append(lines, mark+words)
		}
		text := note + "\n\n" + strings.Join(lines, "\n")
		if text != last {
			last = text
			d.set(tdeContent, text)
		}
		done := float64(len(p.Done))
		if p.Stage == service.StageMove && p.Total > 0 {
			done += float64(p.Bytes) / float64(p.Total)
		}
		d.progressTo(int(1000 * done / float64(len(stages))))
	}
	d.show()
	if !ended {
		code = <-codeCh
	}
	codeCh <- code
	return run.wait()
}

// switchFailed says what went wrong and that everything went back, and
// whether to try again.
func (a *app) switchFailed(p service.Progress, heading, asBefore, logs string) bool {
	switch failedDialog(p, heading, asBefore).show() {
	case showLogs:
		openFolder(logs)
	case tryAgain:
		return true
	}
	return false
}

// The failure window's own buttons.
const showLogs, tryAgain = 101, 102

// failedDialog is the window that says a switch failed: what went wrong,
// that everything went back, and its reference with the sign for one.
func failedDialog(p service.Progress, heading, asBefore string) *dialog {
	instruction, content := heading, p.Message
	if content == "" {
		content = "Windows stopped the switch before it finished."
	}
	switch {
	case p.Stage == service.StageStart && strings.HasPrefix(p.Message, "The service "):
		instruction = strings.TrimSuffix(p.Message, ".")
		content = "Your data was moved back and " + asBefore + ", so nothing is lost."
	case p.Stage == service.StageMake && p.RolledBack:
		content += " Nothing was moved: " + asBefore + "."
	case p.RolledBack:
		content += " Nothing was lost: " + asBefore + "."
	}
	// No button is the one to press: Enter only closes it.
	return &dialog{icon: tdErrorIcon, instruction: instruction, content: content, footer: p.ReferenceLine(localDateTime), footerIcon: tdInformationIcon,
		buttons: []dialogButton{{showLogs, "Show logs"}, {tryAgain, "Try again"}}, common: 0x20, defaultButton: idClose}
}

// giveAccess gives the service's account access to library folders it
// can't read, after Windows asks.
func (a *app) giveAccess(folders []server.Folder) {
	var read, write []string
	for _, f := range folders {
		if f.Write {
			write = append(write, f.Path)
		} else {
			read = append(read, f.Path)
		}
	}
	args := []string{"-service", "grant"}
	if len(read) > 0 {
		args = append(args, "-path", strings.Join(read, "|"))
	}
	if len(write) > 0 {
		args = append(args, "-write", strings.Join(write, "|"))
	}
	proc, err := elevate(args...)
	if errors.Is(err, errDeclined) {
		return
	}
	if err != nil {
		Error(err)
		return
	}
	if exitCode(proc) != 0 {
		Error(errors.New("Windows didn't let WatchMyMedia give the service access to every folder. Run the icacls command the server's Libraries page shows, as an administrator."))
		return
	}
	a.notify("Access given", "The server checks the folder again within a minute.")
}

// serviceLogs is the server service's log folder.
func serviceLogs() string {
	dir, _ := service.DefaultDataDir()
	return filepath.Join(dir, "Logs")
}

func openFolder(dir string) {
	sys, _ := windows.GetWindowsDirectory()
	if e := windows.ShellExecute(0, u16("open"), u16(filepath.Join(sys, "explorer.exe")), u16(`"`+dir+`"`), nil, 1); e != nil {
		Error(e)
	}
}

func startsWhen() string {
	if loginEnabled() {
		return "starts when you sign in"
	}
	return "starts when you open WatchMyMedia"
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
