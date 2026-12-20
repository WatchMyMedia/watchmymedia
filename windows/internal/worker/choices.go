package worker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Starts is when the worker runs: the three choices the server's tray has
// for "When the server starts", worded for the person signed in.
type Starts int

const (
	StartsWhenOpened Starts = iota // while WatchMyMedia is open
	StartsAtSignIn                 // from when the person signs in
	StartsAsService                // a Windows service, before anyone signs in
)

// Label is the choice as Settings and Ready word it. person is the name
// Windows shows for the account; with none, the words are "you".
func (s Starts) Label(person string) string {
	switch s {
	case StartsAtSignIn:
		return "When " + signsIn(person)
	case StartsAsService:
		return "Before anyone signs in"
	}
	return "When " + opens(person) + " WatchMyMedia"
}

// signsIn is "Jo signs in", or "you sign in" with no name to give.
func signsIn(person string) string {
	if person == "" {
		return "you sign in"
	}
	return person + " signs in"
}

// opens is "Jo opens", or "you open".
func opens(person string) string {
	if person == "" {
		return "you open"
	}
	return person + " opens"
}

// SwitchingTo is the title of the window that moves the worker out of the
// service, to start as to says: "Switching to start when Jo signs in".
func SwitchingTo(to Starts, person string) string {
	if to == StartsAsService {
		return "Switching to a service"
	}
	label := to.Label(person)
	return "Switching to start " + strings.ToLower(label[:1]) + label[1:]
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

// UninstallWords are the uninstaller's for a PC that never ran a server:
// nothing of a library to keep, so no box. They name the worker service
// when there is one, and the server it converts for, which it leaves.
func UninstallWords(workerService bool, server string) string {
	s := "The app, its shortcuts, its update task and the firewall rule will be removed."
	if workerService {
		s = "The app, the WatchMyMedia worker service, its shortcuts, its update task and the firewall rule will be removed."
	}
	if server != "" {
		s += " This PC stops converting for " + server + ", which forgets it."
	}
	return s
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
		signedIn := person + " is signed in"
		if person == "" {
			signedIn = "you're signed in"
		}
		instruction, button, while := "Start it when "+signsIn(person)+" instead?", "Start when "+signsIn(person), signedIn
		if to == StartsWhenOpened {
			instruction, button, while = "Start it only when "+opens(person)+" WatchMyMedia?", "Start when "+opens(person)+" it", "WatchMyMedia is open"
		}
		return Ask{Instruction: instruction,
			Content: "The WatchMyMedia worker service is removed, and this PC converts only while " + while + ".\n\nWindows asks for an administrator once.",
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

// behind is the server's version beside this PC's, in the menu's second
// line, when the server needs an update first.
func behind(server, this string) string {
	if this == "" {
		return "It's on " + server
	}
	return "It's on " + server + ", this PC on " + this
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
	Shield   bool // Windows asks for an administrator first
	Tone     Tone // the dot before the first line, which is bold
}

// Menu is the five items a worker's icon has: what it is doing, a pause,
// the server, Settings and Quit. updating is the version it is updating
// to, when it is.
func Menu(v View, in Install, clock func(time.Time) string) []MenuItem {
	s := v.Status
	server := s.ServerName()
	l := Describe(v, in, clock)
	items := []MenuItem{{Text: l.Head, Tone: l.Tone}, {Text: l.Sub}}
	pause := MenuItem{ID: MenuPause, Text: "Pause converting"}
	hold := UpdateHold(s, in)
	switch {
	case hold.ByHand():
		pause = MenuItem{ID: MenuUpdate, Text: "Install WatchMyMedia " + s.Update.Version + "…", Shield: true}
	case in.Running != "" || hold == HoldGetting:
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

// Hold is why this PC isn't yet on the release its server runs. Each has
// a card of its own in setup, under the server's version, and its own
// lines in the menu.
type Hold int

const (
	HoldNone       Hold = iota
	HoldGetting         // Update automatically is on: the update task gets it
	HoldInstalling      // its installer runs
	HoldNotOut          // not out for Windows yet: a wait, not a fault
	HoldOff             // Update automatically is off
	HoldFolder          // another account made the folder updates wait in
	HoldNoTask          // the task that installs updates isn't on this PC
	HoldByHand          // the update task leaves it to an administrator
	HoldUnsigned        // what it downloaded wasn't signed by WatchMyMedia
	HoldFailed          // the last try failed
	HoldNotRelease      // the server's version isn't a release
)

// UpdateHold is why this PC isn't on its server's release, or HoldNone. A
// server older than the floor is the server's to update (Behind).
func UpdateHold(s Status, in Install) Hold {
	switch {
	case s.Error != ErrVersion || s.Server.Behind():
		return HoldNone
	case s.Update == nil:
		return HoldNotRelease
	}
	switch v := s.Update.Version; {
	case in.Running == v:
		return HoldInstalling
	case in.Getting == v:
		return HoldGetting
	case in.Missing == v:
		return HoldNotOut
	case !s.AutoUpdates():
		return HoldOff
	case in.Blocked != "":
		return HoldFolder
	case in.NoTask:
		return HoldNoTask
	case in.ByHand != "":
		return HoldByHand
	case in.Unsigned:
		return HoldUnsigned
	case in.Problem != "":
		return HoldFailed
	}
	return HoldGetting
}

// ByHand: someone may install the server's release now, from the menu or
// setup, which Windows asks an administrator for.
func (h Hold) ByHand() bool {
	return h == HoldOff || h == HoldFolder || h == HoldNoTask || h == HoldByHand || h == HoldUnsigned || h == HoldFailed
}

// UpdateHour is when the update task looks again each day: at 03:00, by
// up to UpdateWithin later, so that a server's workers don't all fetch at
// once.
const UpdateHour, UpdateWithin = 3, time.Hour

// SettingsStatus is the top of Settings: what the PC is doing, in two
// lines, as Describe says it but for converting and paused.
func SettingsStatus(v View, in Install, clock func(time.Time) string) Lines {
	s := v.Status
	server := s.ServerName()
	// A graphics card it couldn't use leaves it converting on the
	// processor, which is no fault here: Settings says so in its lines.
	noGPU := s.Error == ErrNoGPU
	if in.Running == "" && v.Have && v.Phase != PhaseFailed && (s.Error == "" || noGPU) {
		with := "the processor"
		if s.GPU != "" && !noGPU {
			with = s.GPU
		}
		ready := "Ready for up to " + strconv.Itoa(max(s.Limit(), 1)) + " at once, with " + with
		switch {
		case s.State == StatePaused || s.State == StateJoined && s.Paused:
			return Lines{"Paused", server + " sends it no new plays until Take new plays is on again", ToneDim}
		case s.State == StateJoined && s.Plays > 0:
			return Lines{"Converting " + count(s.Plays, "play", "plays") + " for " + server, ready, ToneOK}
		case s.State == StateJoined:
			return Lines{"Ready to convert for " + server, ready, ToneOK}
		}
	}
	return Describe(v, in, clock)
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

// Tone is the colour of the dot before a state's first line: a fault in
// red, a wait or a fix to make in amber, working in green, and grey for
// nothing yet.
type Tone int

const (
	ToneDim  Tone = iota // not set up, starting, paused, stopping
	ToneOK               // ready or converting
	ToneWarn             // waiting, or a fix to make
	ToneErr              // a fault
)

// Lines is what the PC is doing, in two lines, and the dot before the
// first.
type Lines struct {
	Head, Sub string
	Tone      Tone
}

// Describe is what the PC is doing, in two lines: the menu's first rows,
// Settings' heading and, the first, the icon's tooltip. clock words a
// time of day as the PC does; without one, in 24 hours.
func Describe(v View, in Install, clock func(time.Time) string) Lines {
	head, sub := describe(v, in, clock)
	return Lines{head, sub, tone(v, in)}
}

// tone is the colour of Describe's dot, state by state as it words them.
func tone(v View, in Install) Tone {
	s := v.Status
	switch {
	case in.Running != "":
		return ToneWarn
	case v.Phase == PhaseFailed:
		return ToneErr
	case !v.Have:
		return ToneDim
	case s.Error == ErrDuplicate || s.Error == ErrServerChanged || s.Error == ErrProxied || s.Twins() != nil:
		return ToneErr
	case s.Error == ErrBusy:
		return ToneWarn
	}
	switch UpdateHold(s, in) {
	case HoldNone:
	case HoldFailed, HoldUnsigned, HoldFolder:
		return ToneErr
	default:
		return ToneWarn
	}
	if s.Error == ErrVersion || s.State == StateNeedsUpdate {
		return ToneWarn
	}
	switch s.State {
	case StateFinding:
		if s.Server.Address == "" {
			return ToneDim
		}
		return ToneWarn
	case StateAsking, StateWaiting, StateTurnedAway, StateTesting:
		return ToneWarn
	case StateRemoved:
		if s.Error != "" {
			return ToneErr
		}
		return ToneWarn
	case StateStopping:
		return ToneDim
	case StateUnreachable:
		return ToneErr
	}
	if s.Paused || s.State == StatePaused {
		return ToneDim
	}
	return ToneOK
}

func describe(v View, in Install, clock func(time.Time) string) (string, string) {
	s := v.Status
	server := s.ServerName()
	limit := ""
	if n := s.Limit(); n > 0 {
		limit = " · up to " + strconv.Itoa(n) + " at once"
	}
	on := ""
	if s.Update != nil {
		on = server + " is on " + s.Update.Version
	}
	switch {
	case in.Running != "":
		return "Installing " + in.Running, "Opens again by itself"
	case v.Phase == PhaseIdle && !v.Have:
		return "Not set up yet", "Choose a server to help"
	case v.Phase == PhaseFailed:
		return "The worker stopped", "Starting it again"
	case !v.Have:
		return "Starting", "For " + server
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
	}
	switch UpdateHold(s, in) {
	case HoldGetting:
		return "Getting " + s.Update.Version, server + " runs " + s.Update.Version
	case HoldNotOut:
		return on, s.Update.Version + " isn't out for Windows yet · looking again"
	case HoldOff:
		return on, "Update automatically is off"
	case HoldFolder:
		return on, "Delete " + in.Blocked + " first"
	case HoldNoTask:
		return on, "This PC can't get " + s.Update.Version + " by itself"
	case HoldByHand:
		return on, "Install " + s.Update.Version + " as an administrator"
	case HoldUnsigned:
		return on, "The download didn't check out · trying again"
	case HoldFailed:
		return on, "Couldn't install " + s.Update.Version + " · trying again"
	case HoldNotRelease:
		return server + " is on " + s.Server.Version, "This PC can't get it by itself"
	}
	if s.Error == ErrVersion || s.State == StateNeedsUpdate {
		return server + " needs an update first", behind(s.Server.Version, in.Installed)
	}
	switch s.State {
	case StateFinding:
		if s.Server.Address == "" {
			return "Not set up yet", "Choose a server to help"
		}
		return "Looking for " + server, "On this network"
	case StateAsking:
		return "Asking " + server, "Just a moment"
	case StateWaiting:
		return "Waiting for an admin to approve it", "Code " + s.Code
	case StateTurnedAway:
		return server + " turned this PC away", "Set it up again to ask again"
	case StateTesting:
		return "Testing its graphics card", "About a minute"
	case StateRemoved:
		if s.Error != "" {
			return server + " no longer lets this PC in", "Ask again in Settings"
		}
		return server + " removed this PC", "Ask again in Settings"
	case StateStopping:
		return "Stopping", "Its plays move to another machine"
	case StateUnreachable:
		last := "Trying again"
		if !v.Reached.IsZero() {
			last += " · last reached " + Clock(clock, v.Reached)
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
