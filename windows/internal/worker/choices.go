package worker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
)

// Starts is when the worker runs: the three choices the server's tray has
// for "When the server starts", worded for the person signed in.
type Starts int

const (
	StartsWhenOpened Starts = iota // while WatchMyMedia is open
	StartsAtSignIn                 // from when the person signs in
	StartsAsService                // a Windows service, before anyone signs in
)

// Label is the choice as Settings and Ready word it.
func (s Starts) Label(person string) string {
	switch s {
	case StartsAtSignIn:
		return "When " + person + " signs in"
	case StartsAsService:
		return "Before anyone signs in"
	}
	return "When " + person + " opens WatchMyMedia"
}

// StartsChoices are the three, in Settings' order.
func StartsChoices(person string) []string {
	return []string{StartsWhenOpened.Label(person), StartsAtSignIn.Label(person), StartsAsService.Label(person)}
}

// StartsChange is what going from one choice to another does.
type StartsChange struct {
	// Login is whether the app then opens at sign-in; SetLogin, whether to
	// change it.
	SetLogin, Login bool
	// Install makes the worker's service; Remove removes it. Both need an
	// administrator, so they ask first, with Windows' shield.
	Install, Remove bool
}

// ChangeStarts is what going from one choice to another does. With the
// service, the icon still opens at sign-in, as the installer leaves it.
func ChangeStarts(from, to Starts) StartsChange {
	switch {
	case from == to:
		return StartsChange{}
	case to == StartsAsService:
		return StartsChange{SetLogin: true, Login: true, Install: true}
	case from == StartsAsService:
		return StartsChange{SetLogin: true, Login: to == StartsAtSignIn, Remove: true}
	}
	return StartsChange{SetLogin: true, Login: to == StartsAtSignIn}
}

// KeepAwake: the PC holds off sleep while the program converts, on battery
// too, and while it runs on mains power with Keep awake on, so it answers
// its server when idle. The display still sleeps.
func KeepAwake(v View, onPower, keepAwake bool) bool {
	if !v.Have {
		return false
	}
	return v.Status.Plays > 0 || onPower && keepAwake
}

// QuitAsks: Quit asks first only while plays are converting here, and only
// when quitting stops them; a service goes on converting.
func QuitAsks(v View, watching bool) bool {
	return !watching && v.Have && v.Status.Plays > 0
}

// Ask is one of the questions the app asks before it changes what the PC
// does.
type Ask struct {
	Instruction string
	Content     string
	Button      string
	// Shield: the button asks for an administrator.
	Shield bool
}

// QuitAsk is Quit while plays convert here.
func QuitAsk(plays int) Ask {
	return Ask{Instruction: "Quit while converting " + count(plays, "play", "plays") + "?",
		Content: "They move to another machine. People watching may see a short pause.", Button: "Quit"}
}

// ToWorkerAsk is a server's Make this PC a worker…, with how many people
// are watching from it.
func ToWorkerAsk(watching int) Ask {
	stops := "Its server stops."
	switch watching {
	case 0:
	case 1:
		stops = "Its server stops, and 1 person watching from it now loses their place."
	default:
		stops = fmt.Sprintf("Its server stops, and %d people watching from it now lose their place.", watching)
	}
	return Ask{Instruction: "Make this PC a worker?",
		Content: stops + "\n\nIts library and accounts stay on this PC, and come back if you make it a server again.",
		Button:  "Stop server and continue"}
}

// ToServerAsk is a worker's Use as a server…; from the service it removes
// the service first, as an administrator.
func ToServerAsk(server string, plays int, service bool) Ask {
	stops := "It stops helping " + server + "."
	switch plays {
	case 0:
	case 1:
		stops += " Its play moves to another machine."
	default:
		stops += " Its " + strconv.Itoa(plays) + " plays move to another machine."
	}
	return Ask{Instruction: "Use this PC as a server?", Content: stops + "\n\nThen you set up the server in your browser.",
		Button: "Use as a server", Shield: service}
}

// LeaveAsk is Leave …'s server; the service's asks for an administrator.
func LeaveAsk(server string, service bool) Ask {
	return Ask{Instruction: "Leave " + server + "?",
		Content: "This PC stops converting for it, and " + server + " forgets it.\n\nTo help again, set it up and have an admin approve it.",
		Button:  "Leave", Shield: service}
}

// StartsAsk is the question before a change of Starts that needs an
// administrator, or none.
func StartsAsk(from, to Starts, person string) (Ask, bool) {
	c := ChangeStarts(from, to)
	switch {
	case c.Install:
		return Ask{Instruction: "Run it before anyone signs in?",
			Content: "It runs as a Windows service, so it converts after a restart even when nobody signs in.\n\nWindows asks for an administrator once.",
			Button:  "Run as a service", Shield: true}, true
	case c.Remove:
		instruction, button := "Start it when "+person+" signs in instead?", "Start when "+person+" signs in"
		if to == StartsWhenOpened {
			instruction, button = "Start it only when "+person+" opens WatchMyMedia?", "Start when "+person+" opens it"
		}
		return Ask{Instruction: instruction,
			Content: "The WatchMyMedia worker service is removed, and this PC converts only while " + person + " is signed in.\n\nWindows asks for an administrator once.",
			Button:  button, Shield: true}, true
	}
	return Ask{}, false
}

// Failed is what a change that didn't happen says: the program's own
// refusals in words, otherwise when it refused another way, and that it
// isn't answering when it never got the change. An administrator's step
// that failed already says why, in words of its own.
func Failed(err error, server, otherwise string) string {
	var h *HTTPError
	var n net.Error
	switch {
	case errors.As(err, &h) && h.Code == ErrNameTaken:
		return "Another machine on " + server + " has that name. Choose another."
	case errors.As(err, &h):
		return otherwise
	case errors.Is(err, ErrNotRunning) || errors.Is(err, ErrToken) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &n):
		return "This PC's worker isn't answering. Try again in a moment."
	}
	return err.Error()
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// Menu items for a worker's icon.
const (
	MenuPause = iota + 100
	MenuResume
	MenuTryNow
	MenuSetup
	MenuOpenServer
	MenuSettings
	MenuQuit
	MenuUpdate
)

// MenuItem is one row of the icon's menu; one with no ID says what the PC
// is doing.
type MenuItem struct {
	ID       int
	Text     string
	Disabled bool
}

// Menu is the five items a worker's icon has: what it is doing, a pause,
// the server, Settings and Quit. updating is the version it is updating
// to, when it is.
func Menu(v View, in Install) []MenuItem {
	s := v.Status
	server := s.ServerName()
	head, sub := Describe(v, in)
	items := []MenuItem{{Text: head}, {Text: sub}}
	pause := MenuItem{ID: MenuPause, Text: "Pause converting"}
	switch {
	case byHand(s, in):
		pause = MenuItem{ID: MenuUpdate, Text: "Install WatchMyMedia " + s.Update.Version + "…"}
	case in.Running != "" || updating(s, in):
		pause.Disabled = true
	case v.Phase == PhaseFailed:
		pause = MenuItem{ID: MenuTryNow, Text: "Try now"}
	case !v.Have || !s.Joined() && s.State != StateRemoved:
		pause = MenuItem{ID: MenuSetup, Text: "Continue setup…"}
	case s.State == StateRemoved:
		pause = MenuItem{ID: MenuSetup, Text: "Set up again…"}
	case s.State == StateUnreachable:
		pause = MenuItem{ID: MenuTryNow, Text: "Try now"}
	case s.Paused || s.State == StatePaused:
		pause = MenuItem{ID: MenuResume, Text: "Resume converting"}
	}
	open := MenuItem{ID: MenuOpenServer, Text: "Open " + server, Disabled: s.Server.Address == "" || s.State == StateUnreachable}
	return append(items, pause, open, MenuItem{ID: MenuSettings, Text: "Settings"}, MenuItem{ID: MenuQuit, Text: "Quit WatchMyMedia"})
}

// updating: the server is on a release this PC is moving to by itself.
func updating(s Status, in Install) bool {
	return s.Error == ErrVersion && s.Update != nil && in.Missing != s.Update.Version && s.AutoUpdates() && in.Problem == ""
}

// byHand: the server's release is out for Windows, and only someone can
// install it here: Update automatically is off, or the last try failed.
// The menu's item says which version; Windows then asks for an
// administrator.
func byHand(s Status, in Install) bool {
	return s.Error == ErrVersion && s.Update != nil && in.Missing != s.Update.Version && in.Running == "" &&
		(!s.AutoUpdates() || in.Problem != "")
}

// SettingsStatus is the top of Settings: what the PC is doing, in two
// lines, as Describe says it but for converting and paused.
func SettingsStatus(v View, in Install) (string, string) {
	s := v.Status
	server := s.ServerName()
	if in.Running == "" && v.Have && v.Phase != PhaseFailed && s.Error == "" {
		with := "the processor"
		if s.GPU != "" {
			with = s.GPU
		}
		ready := "Ready for up to " + strconv.Itoa(max(s.Limit(), 1)) + " at once, with " + with
		switch {
		case s.State == StatePaused || s.State == StateJoined && s.Paused:
			return "Paused", server + " sends it no new plays until Take new plays is on again"
		case s.State == StateJoined && s.Plays > 0:
			return "Converting " + count(s.Plays, "play", "plays") + " for " + server, ready
		case s.State == StateJoined:
			return "Ready to convert for " + server, ready
		}
	}
	return Describe(v, in)
}

// SettingsText is Settings' words beside its controls.
type SettingsText struct {
	Title, Open                     string
	Converting, ThisPC              string // the two groups' headings
	Take, TakeHelp                  string
	Plays, PlaysHelp                string
	Server, ServerHelp, Change      string
	Name, NameHelp                  string
	Starts, StartsHelp, StartsAdmin string
	Awake, AwakeHelp                string
	Update, UpdateHelp              string
	Logs, UseServer, Leave          string
}

// SettingsWords is Settings' words for the worker's status.
func SettingsWords(s Status) SettingsText {
	server := s.ServerName()
	where := "Not chosen yet"
	if s.Server.Address != "" {
		where = server + " · " + s.Server.Host()
	}
	version := "Keeps it on " + server + "'s version."
	if s.Server.Version != "" {
		version = "Keeps it on " + server + "'s version, " + s.Server.Version + " now."
	}
	return SettingsText{
		Title: "Settings", Open: "Open server",
		Converting: "Converting", ThisPC: "This PC",
		Take: "Take new plays", TakeHelp: "Turn off to pause. Plays already here finish first.",
		Plays: "Plays at once", PlaysHelp: "Automatic is what this PC measured.",
		Server: "Server", ServerHelp: where, Change: "Change",
		Name: "Name", NameHelp: "How " + server + " lists it.",
		Starts: "Starts", StartsHelp: "Before anyone signs in runs it as a Windows service, for a PC nobody signs in to.",
		StartsAdmin: "Windows asks for an administrator once.",
		Awake:       "Keep this PC awake while plugged in", AwakeHelp: "The display still turns off.",
		Update: "Update automatically", UpdateHelp: version,
		Logs: "Show logs", UseServer: "Use as a server…", Leave: "Leave " + server + "…",
	}
}

// OnOff is a switch's state, as Settings says it beside the switch.
func OnOff(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

// Describe is what the PC is doing, in two lines: the menu's first rows,
// Settings' heading and, the first, the icon's tooltip.
func Describe(v View, in Install) (string, string) {
	s := v.Status
	server := s.ServerName()
	limit := ""
	if n := s.Limit(); n > 0 {
		limit = " · up to " + strconv.Itoa(n) + " at once"
	}
	switch {
	case in.Running != "":
		return "Updating to " + in.Running, "Back in about a minute"
	case v.Phase == PhaseIdle && !v.Have:
		return "Not set up yet", "Choose the server this PC helps"
	case v.Phase == PhaseFailed:
		return "The worker stopped", "Starting it again"
	case !v.Have:
		return "Starting…", "For " + server
	case s.Error == ErrDuplicate:
		return "This PC's approval is in use on another machine", "Join as a new machine in Settings"
	case s.Error == ErrServerChanged:
		return server + " doesn't know this PC any more", "Ask again in Settings"
	case s.Error == ErrProxied:
		return server + " is reached through a proxy", "Choose its own address in setup"
	case s.Error == ErrBusy:
		return "Five machines are already waiting at " + server, "This PC asks again by itself"
	case s.Twins() != nil:
		return "Two machines answer as " + server, "Choose yours in Settings"
	case updating(s, in):
		// The update task installs it by itself.
		return "Updating to " + s.Update.Version, "Back in about a minute"
	case byHand(s, in) && in.Blocked != "":
		return "Couldn't update to " + s.Update.Version, "Delete " + in.Blocked + " first"
	case byHand(s, in) && in.Problem != "":
		return "Couldn't update to " + s.Update.Version, "Install it from this menu"
	case s.Error == ErrVersion && s.Update != nil:
		if in.Missing == s.Update.Version {
			return "Needs WatchMyMedia " + s.Update.Version, "Waits until it's out for Windows"
		}
		// Update automatically is off: only the person updates it.
		return "Needs WatchMyMedia " + s.Update.Version, "Install it to help " + server
	}
	switch s.State {
	case StateFinding:
		if s.Server.Address == "" {
			return "Not set up yet", "Choose the server this PC helps"
		}
		return "Looking for " + server, "On this network"
	case StateAsking:
		return "Asking " + server, "To let this PC in"
	case StateWaiting:
		return "Waiting for approval", "Code " + s.Code + " on " + server
	case StateTurnedAway:
		return server + " turned this PC away", "It won't ask again by itself"
	case StateTesting:
		return "Testing this PC", "To know what it can convert"
	case StateRemoved:
		if s.Error != "" {
			return server + " no longer lets this PC in", "Ask again in Settings"
		}
		return server + " removed this PC", "Ask again in Settings"
	case StateNeedsUpdate:
		return "Needs an update", server + " is on " + s.Server.Version
	case StateStopping:
		return "Stopping", "Its plays move to another machine"
	case StateUnreachable:
		last := "Trying again"
		if !v.Reached.IsZero() {
			last += " · last reached " + v.Reached.Format("15:04")
		}
		return "Can't reach " + server, last
	}
	if s.Paused || s.State == StatePaused {
		return "Paused", server + " sends it no new plays"
	}
	if s.Plays > 0 {
		return "Converting " + count(s.Plays, "play", "plays"), "For " + server + limit
	}
	return "Ready to convert", "For " + server + limit
}
