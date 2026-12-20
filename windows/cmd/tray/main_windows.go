package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
	"watchmymedia/windows/internal/platform"
	"watchmymedia/windows/internal/server"
	"watchmymedia/windows/internal/service"
	"watchmymedia/windows/internal/winui"
	"watchmymedia/windows/internal/worker"
)

var version = "development"
var report = winui.Error

func main() {
	quit := flag.Bool("quit", false, "Ask this user's running tray app to quit")
	noBrowser := flag.Bool("no-browser", false, "Do not open setup automatically (test environments)")
	data := flag.String("data-dir", "", "Override the per-user data directory (test environments)")
	port := flag.Int("port", 0, "Override the server port")
	desktop := flag.String("desktop-action", "", "Installer action in the desktop user's account")
	enableLogin := flag.Bool("enable-login", false, "Enable sign-in startup for this user")
	disableLogin := flag.Bool("disable-login", false, "Disable sign-in startup for this user")
	removeData := flag.Bool("remove-data", false, "Remove this user's default data after quitting")
	leave := flag.Bool("leave", false, "With -quit: have the server this user's worker joined forget it (uninstall)")
	configureOnly := flag.Bool("configure-login", false, "Save the startup preference and exit")
	checkIdle := flag.Bool("check-install-idle", false, "Check that no other process uses this installation")
	installDir := flag.String("install-dir", "", "The installer: the folder WatchMyMedia is installed in, for -desktop-action and -check-install-idle run from the installer's own copy")
	secureInstall := flag.String("secure-install-dir", "", "The installer: close the folder it installs in to the PC's users; exit 17, changing nothing, when they could change it already")
	moveAside := flag.String("move-install-dir-aside", "", "The installer: move a folder the PC's users could change aside and make a new one in its place; prints where it went")
	removeOld := flag.String("remove-old-install-dir", "", "The installer: remove a folder -move-install-dir-aside kept, once the install has finished")
	checkInstall := flag.String("check-install-dir", "", "The installer: exit 1, changing nothing, when the folders above the one WatchMyMedia is installed in let the PC's users rename it")
	holdStarts := flag.String("hold-starts", "", "The installer: keep WatchMyMedia's services and each account's sign-in entry for a program in this folder from starting until an install has finished")
	releaseStarts := flag.String("release-starts", "", "The installer: put back the sign-in entries -hold-starts kept, for this folder, once its install has finished")
	movedFrom := flag.String("moved-from", "", "With -release-starts: the folder WatchMyMedia was installed in before, whose sign-in entries move")
	checkReason := flag.String("check-reason", "", "The installer: check that its /REASON= file is the update task's before writing there")
	uninstallWords := flag.String("uninstall-words", "", "The uninstaller: write its words to this file, for a PC that never ran a server")
	checkPlatform := flag.Bool("check-platform", false, "Check desktop requirements without starting or showing a dialog")
	platformReport := flag.String("platform-report", "", "Write a local desktop-platform JSON report and exit")
	serviceAction := flag.String("service", "", "install, start, stop, status, grant, remove, prep, switch, switch-back or cleanup the server's Windows service (elevated, except status, prep and cleanup); worker-install, worker-start, worker-stop, worker-remove, worker-control or worker-keep-awake the worker's, and worker-update, which its scheduled task runs as SYSTEM")
	servicePath := flag.String("path", "", "Folders -service grant gives the service read access to, separated by |")
	serviceWrite := flag.String("write", "", "Folders -service grant gives the service read and write access to (recordings), separated by |")
	migrateFrom := flag.String("migrate-from", "", "A per-user data folder -service install copies into the service's, or -service prep reads")
	pipe := flag.String("pipe", "", "-service switch, switch-back, prep and the worker's steps: the pipe to the process that asked, for what it asks and how the step goes")
	fromDesktop := flag.Bool("from-desktop", false, "-service switch: move the signed-in desktop user's server (the installer)")
	do := flag.String("do", "", "-service worker-control: server, ask-again, join-new or leave; worker-keep-awake: on or off")
	serverID := flag.String("server-id", "", "-service worker-control -do server: the server's id, when it is known")
	serverAddress := flag.String("server-address", "", "-service worker-control -do server: the server's address")
	updateTo := flag.String("update-to", "", "-service worker-update: the version someone chose to install from the tray")
	link := flag.String(worker.LinkFlag, "", "The approval page's "+worker.LinkScheme+": address, which the browser hands over: bring setup forward")
	flag.Parse()
	var grant *worker.Grant
	if *link != "" {
		// Any page can send a browser to the address: only the page's own,
		// passed alone, is taken. This account's running tray takes it;
		// with none, this copy starts as the tray and finishes it.
		var set []string
		flag.Visit(func(f *flag.Flag) { set = append(set, f.Name) })
		l, ok := worker.ParseLink(*link)
		if !ok || !worker.LinkOnly(set, flag.NArg()) {
			os.Exit(2)
		}
		if winui.HandLink(*link) {
			return
		}
		grant = l.Grant
	}
	report = func(e error) {
		if *noBrowser {
			fmt.Fprintln(os.Stderr, e)
		} else {
			winui.Error(e)
		}
	}
	if *checkPlatform || *platformReport != "" {
		r := platform.Inspect()
		if *platformReport != "" {
			b, err := json.MarshalIndent(r, "", "  ")
			if err == nil {
				err = os.WriteFile(*platformReport, append(b, '\n'), 0o600)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		if !r.Allowed {
			os.Exit(platform.UnsupportedExit)
		}
		return
	}
	if *uninstallWords != "" {
		os.Exit(writeUninstallWords(*uninstallWords))
	}
	if *secureInstall != "" {
		if e := service.SecureInstallDir(*secureInstall); e != nil {
			if errors.Is(e, service.ErrOpenInstallDir) {
				os.Exit(service.ExitOpenInstallDir)
			}
			report(e)
			os.Exit(1)
		}
		return
	}
	if *moveAside != "" {
		aside, e := service.MoveInstallDirAside(*moveAside)
		if e != nil {
			report(e)
			os.Exit(1)
		}
		fmt.Print(aside)
		return
	}
	if *checkInstall != "" {
		if e := service.CheckInstallDir(*checkInstall); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	if *holdStarts != "" {
		if e := service.HoldStarts(*holdStarts); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	if *releaseStarts != "" {
		if e := service.ReleaseStarts(*releaseStarts, *movedFrom); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	if *removeOld != "" {
		if e := service.RemoveOldInstallDir(*removeOld); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	if *checkReason != "" {
		if e := service.CheckReasonFile(*checkReason); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	if *checkIdle {
		if e := winui.CheckInstallIdle(trayIn(*installDir)); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	if *desktop != "" {
		if e := winui.DesktopAction(*desktop, trayIn(*installDir), *enableLogin); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	if *serviceAction != "" {
		o := service.Options{Paths: split(*servicePath), Write: split(*serviceWrite), MigrateFrom: *migrateFrom, Pipe: *pipe,
			FromDesktop: *fromDesktop, RemoveData: *removeData,
			Do: *do, Choice: worker.Choice{ID: *serverID, Address: *serverAddress}, AppVersion: version, UpdateTo: *updateTo}
		if e := serviceCommand(*serviceAction, *data, *port, o); e != nil {
			report(e)
			os.Exit(1)
		}
		return
	}
	// Stop/uninstall can still clean up an existing installation. Every
	// normal launch and enabling sign-in startup requires a supported PC.
	if !*quit && !(*configureOnly && *disableLogin) {
		if r := platform.Inspect(); !r.Allowed {
			report(errors.New(r.Reason))
			os.Exit(platform.UnsupportedExit)
		}
	}
	if *enableLogin || *disableLogin {
		if e := winui.ConfigureLogin(*enableLogin && !*disableLogin); e != nil {
			report(e)
			os.Exit(1)
		}
	}
	if *configureOnly {
		return
	}
	if *quit {
		if e := winui.QuitExisting(); e != nil {
			report(e)
			os.Exit(1)
		}
		base := os.Getenv("LOCALAPPDATA")
		if (*leave || *removeData) && base == "" {
			report(fmt.Errorf("Windows did not provide Local AppData"))
			os.Exit(1)
		}
		if *leave {
			if e := winui.LeaveWorker(filepath.Join(base, "WatchMyMedia")); e != nil {
				report(e)
			}
		}
		if *removeData {
			if e := os.RemoveAll(filepath.Join(base, "WatchMyMedia")); e != nil {
				report(e)
				os.Exit(1)
			}
			if e := (worker.Credentials{Target: worker.KeyTarget}).Delete(); e != nil {
				report(e)
				os.Exit(1)
			}
		}
		return
	}

	ownData := *data == ""
	if *data == "" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			report(fmt.Errorf("Windows did not provide Local AppData"))
			os.Exit(1)
		}
		*data = filepath.Join(base, "WatchMyMedia")
	}
	if *port == 0 {
		if p, e := strconv.Atoi(os.Getenv("WATCHMYMEDIA_PORT")); e == nil {
			*port = p
		}
	}
	absolute, e := filepath.Abs(*data)
	if e != nil {
		report(e)
		os.Exit(1)
	}
	*data = absolute
	if *port == 0 {
		*port = server.LoadPort(*data)
	}
	if *port < 1 || *port > 65535 {
		report(fmt.Errorf("port must be between 1 and 65535"))
		os.Exit(1)
	}
	exe, e := os.Executable()
	if e != nil {
		report(e)
		os.Exit(1)
	}
	serverExe := filepath.Join(filepath.Dir(exe), "watchmymedia-server.exe")
	switch mode := decide(ownData, *noBrowser, *data); mode {
	case worker.ModeAsk, worker.ModeWorker, worker.ModeWorkerService:
		e = winui.RunWorker(winui.WorkerOptions{Version: version, DataDir: *data, Server: serverExe, Service: mode == worker.ModeWorkerService, Grant: grant})
	case worker.ModeServerService:
		e = winui.Run(service.NewWatcher(), version)
	default:
		cfg := server.Config{Executable: serverExe, DataDir: *data, Port: *port}
		if !*noBrowser {
			cfg.OpenSetup = winui.OpenURL
		}
		e = winui.Run(server.New(cfg), version)
	}
	if e != nil {
		report(e)
		os.Exit(1)
	}
	relaunch(exe)
}

// decide is what the tray runs as. A first launch asks what the PC does;
// a PC with a server from before stays one. With the server running as
// the Windows service, the tray controls it, unless this account still has
// a server of its own: another account of the PC may have switched, and
// this one's keeps running as before. With the worker's service, every
// account's tray shows it, but one that chose to be a server.
func decide(ownData, noBrowser bool, data string) worker.Mode {
	facts := worker.Facts{DataDirGiven: !ownData, NoBrowser: noBrowser, Saved: worker.LoadSaved(data)}
	if st, err := service.Query(); err == nil {
		facts.ServerService = st.Installed
	}
	if st, err := service.QueryWorker(); err == nil {
		facts.WorkerService = st.Installed
	}
	_, err := os.Stat(filepath.Join(data, worker.LibraryFile))
	facts.ServerData = err == nil
	return worker.Decide(facts)
}

// writeUninstallWords answers the uninstaller: 3, with its words in file,
// for a PC that never ran a server, whose uninstall has no library to keep
// or box to delete it; 0, saying nothing, for one that did, or when it
// can't tell, so the uninstaller keeps its own words and box.
func writeUninstallWords(file string) int {
	server, _ := service.Query()
	if server.Installed {
		return 0
	}
	// A library, the service's or this account's, is kept unless asked.
	machine, err := service.DefaultDataDir()
	local := os.Getenv("LOCALAPPDATA")
	if err != nil || local == "" {
		return 0
	}
	for _, d := range []string{machine, filepath.Join(local, "WatchMyMedia")} {
		if _, err := os.Stat(filepath.Join(d, worker.LibraryFile)); !errors.Is(err, os.ErrNotExist) {
			return 0
		}
	}
	st, _ := service.QueryWorker()
	followed := worker.Followed(filepath.Join(local, "WatchMyMedia", "Worker"))
	if st.Installed {
		if dir, err := service.WorkerDir(); err == nil {
			followed = worker.Followed(dir)
		}
	}
	// UTF-16, as the uninstaller reads it (FileReadUTF16LE), on one line.
	words := utf16.Encode([]rune(strings.Join(strings.Fields(worker.UninstallWords(st.Installed, followed.Name)), " ")))
	b := make([]byte, 0, 2*len(words))
	for _, w := range words {
		b = append(b, byte(w), byte(w>>8))
	}
	if os.WriteFile(file, b, 0o600) != nil {
		return 0
	}
	return 3
}

// relaunch starts the tray again after a switch to or from the service, in
// the other mode.
func relaunch(exe string) {
	if winui.Relaunch() {
		cmd := exec.Command(exe, os.Args[1:]...)
		_ = cmd.Start()
	}
}

func split(paths string) []string {
	var out []string
	for p := range strings.SplitSeq(paths, "|") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// trayIn is the WatchMyMedia.exe installed in dir, or with none named
// this one. The installer runs its own copy, never a program from the
// folder before it has checked the folder, and names the folder.
func trayIn(dir string) string {
	if dir != "" {
		return filepath.Join(filepath.Clean(dir), "WatchMyMedia.exe")
	}
	exe, _ := os.Executable()
	return exe
}

// serviceCommand runs a -service action. Installing, switching and
// starting need a supported PC, as the tray does; stopping, removing and
// status don't, so an installation can always be cleaned up.
func serviceCommand(action, data string, port int, o service.Options) error {
	if action == "install" || action == "start" || action == "switch" || action == "worker-install" || action == "worker-start" {
		if r := platform.Inspect(); !r.Allowed {
			return errors.New(r.Reason)
		}
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	if data == "" && action != "cleanup" {
		if data, e = service.DefaultDataDir(); e != nil {
			return e
		}
	}
	if data != "" {
		if data, e = filepath.Abs(data); e != nil {
			return e
		}
	}
	o.Server, o.Tray = filepath.Join(filepath.Dir(exe), "watchmymedia-server.exe"), exe
	o.DataDir, o.Port = data, port
	return service.Run(action, o)
}
