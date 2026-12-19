package worker

import (
	"cmp"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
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
	case in.Running != "":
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
		return "Another machine is using this PC's key", "Remove it on " + server + "'s page"
	case s.Error == ErrServerChanged:
		return server + " doesn't know this PC any more", "Set it up again to help"
	case s.Error == ErrProxied:
		return server + " answered through a proxy", "Choose its own address in setup"
	case s.Error == ErrVersion && s.Update != nil:
		if in.Missing == s.Update.Version {
			return "Needs WatchMyMedia " + s.Update.Version, "Not out for Windows yet"
		}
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
		return "Turned away by " + server, "Ask again from setup"
	case StateTesting:
		return "Testing this PC", "To know what it can convert"
	case StateRemoved:
		if s.Error != "" {
			return server + " no longer lets this PC in", "Set it up again to help"
		}
		return "Removed from " + server, "Set it up again to help"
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

// Release is an installer in the Windows update feed.
type Release struct {
	Version   string // as the server says its version
	URL       string
	Signature string // the installer's Ed25519 signature, base64
	Length    int64
	Arguments string // what the installer runs silently with
}

// FindRelease is the feed's Windows installer of exactly version, from any
// channel: a worker runs its server's version, betas included, and never
// another. False when the feed has none.
func FindRelease(feed []byte, version string) (Release, bool, error) {
	type enclosure struct {
		URL       string `xml:"url,attr"`
		Length    int64  `xml:"length,attr"`
		Signature string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle edSignature,attr"`
		OS        string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle os,attr"`
		Short     string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString,attr"`
		Arguments string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle installerArguments,attr"`
	}
	var rss struct {
		Items []struct {
			Short     string    `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString"`
			Enclosure enclosure `xml:"enclosure"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(feed, &rss); err != nil {
		return Release{}, false, err
	}
	want := strings.TrimPrefix(strings.TrimSpace(version), "v")
	for _, it := range rss.Items {
		e := it.Enclosure
		short := strings.TrimPrefix(strings.TrimSpace(cmp.Or(it.Short, e.Short)), "v")
		if want == "" || short != want || e.URL == "" || e.Signature == "" || e.OS != "" && !strings.HasPrefix(e.OS, "windows") {
			continue
		}
		return Release{Version: short, URL: e.URL, Signature: e.Signature, Length: e.Length, Arguments: cmp.Or(e.Arguments, "/S")}, true, nil
	}
	return Release{}, false, nil
}

// Check checks an installer downloaded for r against its signature, with
// the update feed's public key (base64), as WinSparkle does.
func (r Release) Check(installer []byte, publicKey string) error {
	key, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("the update feed's public key isn't an Ed25519 key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(r.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("the installer's signature isn't an Ed25519 signature")
	}
	if r.Length > 0 && int64(len(installer)) != r.Length {
		return fmt.Errorf("the installer is %d bytes, not the %d the feed says", len(installer), r.Length)
	}
	if !ed25519.Verify(key, installer, sig) {
		return errors.New("the installer's signature doesn't match it")
	}
	return nil
}
