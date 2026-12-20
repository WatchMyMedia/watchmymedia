package worker

import (
	"cmp"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Action is what one of setup's buttons does.
type Action int

const (
	ActNone       Action = iota
	ActServer            // the first question: run a media server
	ActWorker            // the first question: help a server convert
	ActContinue          // go on with the server chosen
	ActApprove           // open the approval page in the browser
	ActAskAgain          // ask to join again, with a new code
	ActNetwork           // open Windows' network settings
	ActTryAgain          // start the worker program again
	ActShowLogs          // show the worker's log
	ActTestAgain         // test the graphics card again
	ActProcessor         // go on converting on the processor
	ActSettings          // open Settings
	ActDone              // close setup
	ActAddress           // show the box for a server's address
	ActChoose            // choose another server
	ActJoinNew           // ask again as a new machine, with a new key
	ActRole              // the first question's Continue: the choice picked
	ActQuit              // close setup on the first launch, and the app with it
	ActOpenServer        // open the server's page in the browser
	ActAutoUpdate        // turn on Update automatically
	ActInstall           // install the server's release, as an administrator
)

// Mark is the sign beside a fault's heading, Windows' own: an error, a
// warning, or information for a wait that isn't a fault.
type Mark int

const (
	MarkNone Mark = iota
	MarkError
	MarkWarning
	MarkInfo
)

// marks are each fault's sign; FaultAhead's depends on why it can't
// update.
var marks = map[Fault]Mark{
	FaultPublic: MarkError, FaultNoAnswer: MarkError, FaultNotLocal: MarkError, FaultProxied: MarkError,
	FaultChanged: MarkError, FaultTwice: MarkError, FaultTwins: MarkError, FaultStopped: MarkError,
	FaultBusy: MarkWarning, FaultBehind: MarkWarning, FaultExpired: MarkWarning, FaultTurned: MarkWarning,
	FaultRemoved: MarkWarning, FaultGone: MarkWarning, FaultLeft: MarkWarning, FaultNoGPU: MarkWarning,
}

// Button is a button and its words; no Action is no button.
type Button struct {
	Act  Action
	Text string
	// Shield: Windows asks for an administrator first, as the service's
	// program takes a server, a new request or leaving only from one.
	Shield bool
	// Disabled: shown, but it can't be pressed yet.
	Disabled bool
	// Default: Enter presses it, and it looks so. A page has one at most;
	// many have none.
	Default bool
}

// Card is a fault, or a notice, in words: its sign, its heading, what it
// says and its fixes, left to right under the words.
type Card struct {
	Mark          Mark
	Heading, Body string
	Acts          []Button
}

// Option is one of the first question's choices, a title and a line
// under it; On is the one picked to begin with.
type Option struct {
	Act         Action
	Title, Note string
	On          bool
}

// Admin: the action asks the service's program for what only an
// administrator may. ActRole goes on to a page that may.
func (a Action) Admin() bool { return a == ActContinue || a == ActAskAgain || a == ActJoinNew }

// Steps is how many steps setup has after its first question.
const Steps = 3

// StepName is a step's dots in words, as a screen reader says them.
func StepName(n int) string { return "Step " + strconv.Itoa(n) + " of " + strconv.Itoa(Steps) }

// Screen is the words and buttons of setup's page.
type Screen struct {
	Step int // the step its dots show, from 1 to Steps; none on the first question
	// Mark is a fault's sign: the page is then a card in place of the
	// step, its heading, words and Acts.
	Mark    Mark
	Heading string
	Body    string
	Acts    []Button // a fault's fixes, under its words
	Above   *Card    // a notice above the step's heading
	Options []Option // the first question's two choices
	Code    string   // the code to compare, large
	Note    string   // small, under the code: what it waits for
	Spin    bool     // a moving bar beside the note
	Busy    bool     // a moving bar: setup is waiting on the program
	Filling bool     // a bar that fills over the minute the test takes
	Check   bool     // the sign that it's done: setup is over
	List    bool     // the servers found
	// Under the list: Enter an address…, and a line beside it.
	Under     Button
	UnderNote string
	Rows      [][2]string
	Hint      string // small, at the foot of the page
	// The foot of the page: Other at its left, Back and Primary at its
	// right, Primary last.
	Primary Button
	Other   Button
	Back    bool
}

// Details are what a screen says beyond the page and the status.
type Details struct {
	Person     string // the person signed in, for Starts
	Starts     Starts
	AppVersion string
	Service    bool // the worker runs as the service
	// Now words when it may ask again.
	Now time.Time
	// Clock is a time of day in the PC's own format; 24 hours without it.
	Clock func(time.Time) string
}

// at is the hour h today, in the PC's own format.
func (d Details) at(h int) string {
	return Clock(d.Clock, time.Date(2000, 1, 1, h, 0, 0, 0, time.Local))
}

// Screen is setup's page in words.
func (u Setup) Screen(p Page, v View, d Details) Screen {
	sc := u.screen(p, v, d)
	shield := func(b *Button) { b.Shield = d.Service && b.Act.Admin() || b.Act == ActInstall }
	shield(&sc.Primary)
	shield(&sc.Other)
	for i := range sc.Acts {
		shield(&sc.Acts[i])
	}
	if sc.Mark == MarkNone && p.Fault != FaultLeft {
		sc.Mark = marks[p.Fault]
	}
	return sc
}

// next is a page's own button: the default one.
func next(a Action, text string) Button { return Button{Act: a, Text: text, Default: true} }

func (u Setup) screen(p Page, v View, d Details) Screen {
	s := v.Status
	server := s.ServerName()
	if u.Server != nil && (s.Server.Name == "" || u.Server.ID != "" && s.Server.ID != u.Server.ID) {
		server = u.Server.Label()
	}
	switch p.Step {
	case StepRole:
		sc := Screen{Heading: "What will this PC do?", Body: "You can change this later in Settings.",
			Options: []Option{
				{Act: ActServer, Title: "Be my media server", Note: "Keep your movies, shows and Live TV here, and play them on your TVs, phones and computers."},
				{Act: ActWorker, Title: "Help my server convert video", On: true,
					Note: "Take on the work of converting files a TV or phone can't play as they are, with this PC's graphics card. Nothing else is set up on this PC."},
			},
			Primary: next(ActRole, "Continue")}
		if u.First {
			sc.Other = Button{Act: ActQuit, Text: "Quit"}
		}
		if u.Near != "" {
			sc.Hint = u.Near + " is on this network."
		}
		return sc
	case StepServer:
		sc := Screen{Step: 1, Heading: "Which server will this PC help?", List: true,
			Primary: next(ActContinue, "Continue"), Back: true}
		if !u.Typing {
			sc.Under, sc.UnderNote = Button{Act: ActAddress, Text: "Enter an address…"}, "For one on another part of your network."
		}
		if p.Fault == FaultLeft {
			// A notice above the step, which goes on as it would.
			left := u.Left.Label()
			sc.Above = &Card{Mark: MarkWarning, Heading: "Left " + left,
				Body: left + " didn't answer, so it still lists this PC. Remove it on the server's Transcoding page when it's back."}
		}
		switch {
		case p.Fault == FaultPublic:
			// In place of the step, with its two fixes.
			sc.Heading = "Windows treats this network as public"
			sc.Body = "So WatchMyMedia can't look for servers on it. Make it a private network in Settings › Network & internet, or enter the server's address."
			sc.List, sc.Under, sc.UnderNote, sc.Primary = false, Button{}, "", Button{}
			sc.Acts = []Button{{Act: ActNetwork, Text: "Open network settings"}, {Act: ActAddress, Text: "Enter an address…"}}
		case !u.Looked:
			sc.Body, sc.Busy = "Looking for WatchMyMedia servers on this network…", true
		case u.Found == 0:
			sc.Body = "No server answered on this network. Check that it's on and that this PC is on the same network, or enter its address."
		default:
			sc.Body = "These are the WatchMyMedia servers on your network."
		}
		return sc
	case StepTesting:
		return Screen{Step: 3, Heading: "Setting up this PC", Filling: true,
			Body:    "Testing its graphics card, to know what it can convert and how many plays it can take. About a minute.",
			Primary: Button{Act: ActDone, Text: "Done", Disabled: true}}
	case StepReady:
		limit := max(s.Limit(), 1)
		if p.Fault == FaultNoGPU {
			return Screen{Step: 3, Heading: "The graphics card couldn't be used",
				Body: "Its driver is older than WatchMyMedia needs, so this PC converts with its processor: up to " + count(limit, "play", "plays") + " at once. Update the driver, then test again.",
				Acts: []Button{{Act: ActTestAgain, Text: "Test again"}, {Act: ActProcessor, Text: "Continue with the processor"}}}
		}
		plays := "Up to " + strconv.Itoa(limit)
		if s.MaxPlays == 0 {
			plays += ", as tested"
		}
		updates := "Automatic, with " + server
		if !s.AutoUpdates() {
			updates = "Off"
		}
		lead := server + " sends it plays to convert by itself. WatchMyMedia stays in the notification area and starts when you sign in."
		if d.Starts == StartsWhenOpened {
			lead = server + " sends it plays to convert by itself while WatchMyMedia is open."
		}
		return Screen{Step: 3, Check: true, Heading: "This PC now helps " + server, Body: lead,
			Rows: [][2]string{{"Name on " + server, s.Name}, {"Converts with", s.ConvertsWith()}, {"Plays at once", plays},
				{"Starts", d.Starts.Label(d.Person)}, {"Updates", updates}},
			Hint:    "Change any of these in Settings, now or later.",
			Primary: next(ActDone, "Done"), Other: Button{Act: ActSettings, Text: "Open Settings"}}
	}
	sc := Screen{Step: 2, Back: true}
	switch p.Fault {
	case FaultNotLocal:
		sc.Heading = server + " only lets in machines on its own network"
		sc.Body = "This PC reaches it from outside, such as through a VPN. Join the network the server is on, then try again."
		sc.Acts = []Button{{Act: ActAskAgain, Text: "Try again"}}
	case FaultNoAnswer:
		sc.Heading = server + " didn't answer"
		sc.Body = "Check that it's on and that this PC is on the same network. This PC keeps trying."
		sc.Acts = []Button{{Act: ActAskAgain, Text: "Try again"}, {Act: ActChoose, Text: "Choose another server"}}
	case FaultBusy:
		sc.Heading = "Five machines are already waiting at " + server
		sc.Body = "An admin has to approve or turn some away first. This PC asks again by itself " + within(s.RetryAt, d.Now) + "."
		sc.Acts = []Button{{Act: ActChoose, Text: "Choose another server"}}
	case FaultBehind:
		// The chosen server's version, when the program isn't asking it yet.
		version := s.Server.Version
		if u.Server != nil && u.Server.Behind() {
			version = u.Server.Version
		}
		sc.Heading = server + " needs an update first"
		sc.Body = "It's on " + version + " and this PC on " + d.AppVersion + ". Update " + server + ", and this PC joins by itself."
		sc.Acts = []Button{{Act: ActOpenServer, Text: "Open " + server}}
	case FaultAhead:
		// Each reason it can't update, under the server's version.
		version := s.Server.Version
		if s.Update != nil {
			version = s.Update.Version
		}
		sc.Heading = server + " is on " + version
		install := Button{Act: ActInstall, Text: "Install WatchMyMedia " + version + "…"}
		daily := "between " + d.at(UpdateHour) + " and " + d.at(UpdateHour+int(UpdateWithin/time.Hour))
		switch UpdateHold(s, u.Install) {
		case HoldNotOut:
			sc.Mark = MarkInfo
			sc.Body = version + " isn't out for Windows yet. This PC looks for it again by itself " + daily + ", installs it, and joins."
		case HoldOff:
			sc.Mark = MarkWarning
			sc.Body = "Update automatically is off, so this PC doesn't install " + version + " by itself. Turn it on, or install " + version + " on this PC yourself, and it joins."
			sc.Acts = []Button{next(ActAutoUpdate, "Turn on Update automatically"), install}
		case HoldFailed:
			sc.Mark = MarkError
			sc.Body = "This PC couldn't install " + version + ". It tries again by itself " + daily + ", or install " + version + " on this PC yourself, and it joins."
			sc.Acts = []Button{install}
		case HoldUnsigned:
			sc.Mark = MarkError
			sc.Body = "The copy of " + version + " this PC downloaded wasn't signed by WatchMyMedia, so it wasn't installed. It tries again by itself " + daily + "."
		case HoldNoTask:
			sc.Mark = MarkWarning
			sc.Body = "This copy of WatchMyMedia can't update itself. Install " + version + " on this PC, and it joins by itself."
			sc.Acts = []Button{install}
		case HoldByHand:
			// A signed-in worker's ask, which its person could write:
			// SYSTEM installs only a newer release of the kind installed.
			sc.Mark = MarkWarning
			sc.Body = "This PC doesn't move to " + version + " by itself: " + u.Install.ByHand + ". Install " + version + " on this PC yourself, and it joins."
			sc.Acts = []Button{install}
		case HoldFolder:
			sc.Mark = MarkError
			sc.Body = "This PC can't install " + version + ": " + cmp.Or(u.Install.Refused, u.Install.Blocked+" was made by another account.")
			sc.Acts = []Button{{Act: ActInstall, Text: "Try again"}}
		default:
			// Not a release, such as a build of its own: none is out.
			sc.Mark = MarkWarning
			sc.Body = "That isn't a release, so this PC can't get it by itself. Install the same build of WatchMyMedia on this PC, and it joins."
			sc.Acts = []Button{{Act: ActAskAgain, Text: "Try again"}}
		}
	case FaultProxied:
		sc.Heading = server + " is reached through a proxy"
		sc.Body = "From there it can't tell that this PC is on its network, so it lets no machine ask that way. Choose the server by its own address"
		if own := ownAddress(s); own != "" {
			sc.Body += ", such as " + own
		}
		sc.Body += "."
		sc.Acts = []Button{{Act: ActAddress, Text: "Enter an address…"}, {Act: ActChoose, Text: "Choose another server"}}
	case FaultExpired:
		// Only the 10 minutes end a request: closing the browser doesn't.
		sc.Heading = "Nobody approved this PC in time"
		sc.Body = "The code ran out after 10 minutes. Ask again for a new one, and approve it on " + server + "."
		if s.Code != "" {
			sc.Body = "Code " + s.Code + " ran out after 10 minutes. Ask again for a new one, and approve it on " + server + "."
		}
		sc.Acts = []Button{next(ActAskAgain, "Ask again")}
	case FaultTurned:
		sc.Heading = server + " turned this PC away"
		if !s.RetryAt.IsZero() && !d.Now.Before(s.RetryAt) {
			sc.Body = "An admin chose Turn Away. This PC may ask again now; it won't ask by itself."
			sc.Acts = []Button{next(ActAskAgain, "Ask again"), {Act: ActChoose, Text: "Choose another server"}}
			break
		}
		sc.Body = "An admin chose Turn Away. This PC can ask again " + after(s.RetryAt, d.Now, d.Clock) + "; it won't ask by itself."
		sc.Acts = []Button{{Act: ActChoose, Text: "Choose another server"}}
	case FaultRemoved, FaultChanged, FaultTwice, FaultGone, FaultTwins:
		n := u.notice(p.Fault, s, server)
		sc.Heading, sc.Body, sc.Acts = n.Heading, n.Body, n.Acts
	case FaultStopped:
		sc.Heading = "The worker keeps stopping"
		sc.Body = "WatchMyMedia starts it again by itself. Its log says why it stopped."
		if v.Error != "" {
			sc.Body = v.Error + ".\n\n" + sc.Body
		}
		sc.Acts = []Button{{Act: ActShowLogs, Text: "Show logs"}, {Act: ActTryAgain, Text: "Try again"}}
	default:
		switch {
		case p.Updating:
			// From the moment the update starts, then while its
			// installer runs, which closes WatchMyMedia.
			sc.Heading, sc.Busy = "Updating this PC", true
			sc.Body = server + " runs " + s.Update.Version + ". This PC installs it, opens again and asks to join by itself."
			if in := u.Install.Running; in != "" {
				sc.Body = "Installing " + in + ". WatchMyMedia opens again by itself in a moment."
			}
		case p.Asking:
			sc.Heading = "Asking " + server
			sc.Body = "This PC asks to help. In a moment it shows a code for an admin to approve."
			sc.Busy = true
		default:
			sc.Heading = "Approve this PC"
			sc.Code = p.Code
			sc.Note, sc.Spin = "Waiting for an admin to approve it", true
			if !requestID.MatchString(p.Request) {
				// A program that doesn't name its request: no link, since
				// none may carry the code.
				sc.Body = server + " lets a machine in once an admin approves it. Approve this code on " + server + " from any device."
				break
			}
			sc.Body = server + " lets a machine in once an admin approves it. Sign in to approve it in your browser, or approve this code on " + server + " from any device."
			sc.Primary = next(ActApprove, "Sign in and approve")
		}
	}
	return sc
}

// ApproveURL is the page where an admin approves this PC's request, named
// by its id and never by its code. A link can be passed on, and a code
// read off one and typed at the page's fallback would let in whichever
// machine asked with it; the code comes only from this PC's window. The
// page ends its own sign-in and says the tab can close; setup moves on
// from the status, not from the browser.
func ApproveURL(server, request string) (string, bool) {
	base, ok := WebAddress(server)
	if !ok || !requestID.MatchString(request) {
		return "", false
	}
	u, _ := url.Parse(base)
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/settings/transcoding/approve", RawQuery: "request=" + request + "&from=app"}).String(), true
}

// ApproveLink is the approval page for the request v's status waits on,
// at the server it asks, else the one chosen.
func ApproveLink(v View, chosen *Server) (string, bool) {
	addr := v.Status.Server.Address
	if addr == "" && chosen != nil {
		addr = chosen.Address
	}
	return ApproveURL(addr, v.Status.Request)
}

// MostPlays is the most plays Settings offers at once.
const MostPlays = 16

// PlaysChoices are Settings' Plays at once: "Automatic (N)", N the plays
// this PC measured, then 1 to MostPlays, the rule every app follows.
// Before it has measured, Automatic alone, unless a number is set from
// before a test again: then Automatic, without a number, and the numbers,
// so that the one set is still shown.
func PlaysChoices(measured, current int) []string {
	out := []string{"Automatic"}
	if measured > 0 {
		out[0] = "Automatic (" + strconv.Itoa(measured) + ")"
	} else if current <= 0 {
		return out
	}
	for n := 1; n <= MostPlays; n++ {
		out = append(out, strconv.Itoa(n))
	}
	return out
}

// PlaysIndex is the choice for a limit; PlaysAt is the limit for a
// choice. 0 is automatic.
func PlaysIndex(maxPlays int) int { return min(max(maxPlays, 0), MostPlays) }
func PlaysAt(index int) int       { return min(max(index, 0), MostPlays) }

// A Notice is a fault after joining, as the top of Settings shows it, with
// its fixes; the menu's first line says its heading.
type Notice = Card

// Notice is the fault the worker has after joining, if it has one.
func (u Setup) Notice(v View, d Details) (Notice, bool) {
	s := v.Status
	f := Fault("")
	switch {
	case !v.Have:
	case s.Error == ErrDuplicate:
		f = FaultTwice
	case s.Error == ErrServerChanged:
		f = FaultChanged
	case s.Twins() != nil:
		f = FaultTwins
	case s.State == StateRemoved && s.Error == "":
		f = FaultRemoved
	case s.State == StateRemoved:
		f = FaultGone
	}
	if f == "" {
		return Notice{}, false
	}
	n := u.notice(f, s, s.ServerName())
	n.Mark = marks[f]
	for i := range n.Acts {
		n.Acts[i].Shield = d.Service && n.Acts[i].Act.Admin()
	}
	return n, true
}

func (u Setup) notice(f Fault, s Status, server string) Notice {
	switch f {
	case FaultRemoved:
		return Notice{Heading: server + " removed this PC",
			Body: "An admin removed it on the server's page, so it no longer converts there. To help again, ask to join; an admin approves it once more.",
			Acts: []Button{next(ActAskAgain, "Ask again"), {Act: ActChoose, Text: "Choose another server"}}}
	case FaultChanged:
		at := "its address"
		if h := hostname(s.Server.Address); h != "" {
			at = h
		}
		return Notice{Heading: server + " doesn't know this PC any more",
			Body: "Something at " + at + " answers as " + server + ", but not with the key this PC trusts. If " + server + " was reinstalled or restored from a backup, ask to join it again. If not, leave this PC as it is.",
			Acts: []Button{{Act: ActAskAgain, Text: "Ask again"}}}
	case FaultTwins:
		var at []string
		for _, o := range s.Twins() {
			at = append(at, cmp.Or(hostname(o.Address), o.Address))
		}
		return Notice{Heading: "Two machines answer as " + server,
			Body: "Machines at " + listed(at) + " both announce " + server + ", so this PC joins neither. One may be a copy of the server. Choose the one that's yours.",
			Acts: []Button{{Act: ActChoose, Text: "Choose server…"}}}
	case FaultTwice:
		from := "another machine"
		if h := hostname(s.DuplicateFrom); h != "" {
			from = h
		}
		return Notice{Heading: "This PC's approval is in use on another machine",
			Body: server + " also sees it from " + from + ", and lets in only one. That's usually a copy of this PC's disk. Join this PC as a new machine, then remove the copy on the server's page.",
			Acts: []Button{next(ActJoinNew, "Join as a new machine")}}
	}
	// Removed for a reason this app doesn't know.
	return Notice{Heading: server + " no longer lets this PC in",
		Body: "Its key no longer works there. Ask again to have an admin approve it.",
		Acts: []Button{next(ActAskAgain, "Ask again"), {Act: ActChoose, Text: "Choose another server"}}}
}

// listed is a list in words: "a, b and c".
func listed(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// within is when it asks again: "in 2 minutes".
func within(at, now time.Time) string {
	if at.IsZero() || now.IsZero() {
		return "in a few minutes"
	}
	switch m := int(math.Ceil(at.Sub(now).Minutes())); {
	case m <= 1:
		return "in a minute"
	default:
		return "in " + strconv.Itoa(m) + " minutes"
	}
}

// after is when it may ask again: "after 21:40 tomorrow", the time of day
// in the PC's own format (clock), else 24 hours.
func after(at, now time.Time, clock func(time.Time) string) string {
	if at.IsZero() || now.IsZero() {
		return "tomorrow"
	}
	at, now = at.Local(), now.Local()
	hour := Clock(clock, at)
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }
	switch day(at).Sub(day(now)) / (24 * time.Hour) {
	case 0:
		return "after " + hour
	case 1:
		return "after " + hour + " tomorrow"
	}
	return "after " + hour + " on " + at.Weekday().String()
}

// Clock is a time of day in the PC's own format, as clock words it, or
// in 24 hours without one.
func Clock(clock func(time.Time) string, t time.Time) string {
	if clock != nil {
		return clock(t)
	}
	return t.Format("15:04")
}

// hostname is an address's host, without its port.
func hostname(address string) string {
	if address == "" {
		return ""
	}
	if u, err := url.Parse(address); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	if h, _, err := net.SplitHostPort(address); err == nil {
		return h
	}
	return address
}

// ownAddress is an address the program found the server at itself, which
// may be its own rather than a proxy's, as host:port.
func ownAddress(s Status) string {
	for _, o := range s.Servers {
		if o.ID != "" && o.ID == s.Server.ID && o.Address != s.Server.Address {
			if u, err := url.Parse(o.Address); err == nil && u.Host != "" {
				return u.Host
			}
		}
	}
	return ""
}
