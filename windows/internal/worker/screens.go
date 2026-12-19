package worker

import (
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
	ActNone      Action = iota
	ActServer           // the first question: run a media server
	ActWorker           // the first question: help a server convert
	ActContinue         // go on with the server chosen
	ActApprove          // open the approval page in the browser
	ActAskAgain         // ask to join again, with a new code
	ActNetwork          // open Windows' network settings
	ActTryAgain         // start the worker program again
	ActShowLogs         // show the worker's log
	ActTestAgain        // test the graphics card again
	ActProcessor        // go on converting on the processor
	ActSettings         // open Settings
	ActDone             // close setup
	ActAddress          // show the box for a server's address
	ActChoose           // choose another server
	ActJoinNew          // ask again as a new machine, with a new key
)

// Button is a button and its words; no Action is no button.
type Button struct {
	Act  Action
	Text string
	// Shield: Windows asks for an administrator first, as the service's
	// program takes a server, a new request or leaving only from one.
	Shield bool
}

// Admin: the action asks the service's program for what only an
// administrator may.
func (a Action) Admin() bool { return a == ActContinue || a == ActAskAgain || a == ActJoinNew }

// Screen is the words and buttons of setup's page.
type Screen struct {
	Step    string // Step 1 of 3, or none on the first question
	Heading string
	Body    string
	Code    string // the code to compare, large
	Note    string // small, under the code or the list
	Busy    bool   // a moving bar: setup is waiting on the program
	Choices bool   // the first question's two choices
	List    bool   // the servers found, and Enter an address…
	Rows    [][2]string
	Fix     Button // the fault's fix
	Primary Button // the default button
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
}

// Screen is setup's page in words.
func (u Setup) Screen(p Page, v View, d Details) Screen {
	sc := u.screen(p, v, d)
	for _, b := range []*Button{&sc.Fix, &sc.Primary, &sc.Other} {
		b.Shield = d.Service && b.Act.Admin()
	}
	return sc
}

func (u Setup) screen(p Page, v View, d Details) Screen {
	s := v.Status
	server := s.ServerName()
	if u.Server != nil && (s.Server.Name == "" || u.Server.ID != "" && s.Server.ID != u.Server.ID) {
		server = u.Server.Label()
	}
	switch p.Step {
	case StepRole:
		return Screen{Heading: "What will this PC do?", Body: "You can change this later from the icon's menu.", Choices: true}
	case StepServer:
		sc := Screen{Step: "Step 1 of 3", Heading: "Which server will this PC help?", List: true,
			Primary: Button{Act: ActContinue, Text: "Continue"}, Back: true, Other: Button{Act: ActAddress, Text: "Enter an address…"}}
		switch {
		case p.Fault == FaultPublic:
			sc.Body = "Windows treats this network as public, so it hides this PC and the devices around it from each other. Make the network private to find the server, or enter its address."
			sc.Fix = Button{Act: ActNetwork, Text: "Open network settings"}
		case p.Fault == FaultLeft:
			// Above the servers, while it looks for them.
			left := u.Left.Label()
			sc.Body = "Left " + left + ". " + left + " didn't answer, so it still lists this PC. Remove it on the server's Transcoding page when it's back."
			sc.Busy = !u.Looked
		case !u.Looked:
			sc.Body, sc.Busy = "Looking for WatchMyMedia servers on this network…", true
		case u.Found == 0:
			sc.Body = "No server answered on this network. Check that it's on and that this PC is on the same network, or enter its address."
		default:
			sc.Body = "Servers on this network:"
		}
		return sc
	case StepTesting:
		return Screen{Step: "Step 3 of 3", Heading: "Testing this PC", Busy: true,
			Body: "It converts a short sample on its graphics card to know how many plays it can take. This takes about a minute."}
	case StepReady:
		limit := "Up to " + count(max(s.Limit(), 1), "play", "plays") + " at once"
		if p.Fault == FaultNoGPU {
			card := "its graphics card"
			if s.GPU != "" {
				card = s.GPU
			}
			return Screen{Step: "Step 3 of 3", Heading: "This PC converts on its processor",
				Body:    "Windows couldn't use " + card + " to convert video, so this PC converts on its processor instead: " + strings.ToLower(limit[:1]) + limit[1:] + ". Updating the graphics driver may let it use the card.",
				Primary: Button{Act: ActProcessor, Text: "Continue with the processor"}, Other: Button{Act: ActTestAgain, Text: "Test again"}}
		}
		return Screen{Step: "Step 3 of 3", Heading: "This PC is ready",
			Body:    "It converts video for " + server + " whenever the server needs a hand. You can change these in Settings.",
			Rows:    [][2]string{{"Converts with", s.ConvertsWith()}, {"Plays", limit}, {"Starts", d.Starts.Label(d.Person)}, {"Name", s.Name}},
			Primary: Button{Act: ActDone, Text: "Done"}, Other: Button{Act: ActSettings, Text: "Open Settings"}}
	}
	sc := Screen{Step: "Step 2 of 3", Back: true}
	switch p.Fault {
	case FaultNotLocal:
		sc.Heading = server + " is on another network"
		sc.Body = server + " lets in only PCs on its own network. Connect this PC to the server's network, or choose another server."
		sc.Primary = Button{Act: ActAskAgain, Text: "Try again"}
	case FaultNoAnswer:
		sc.Heading = server + " isn't answering"
		sc.Body = "Check that it's on, and that this PC can reach it"
		if u.Server != nil {
			sc.Body += " at " + u.Server.Host()
		}
		sc.Body += "."
		sc.Primary = Button{Act: ActAskAgain, Text: "Try again"}
	case FaultBusy:
		sc.Heading = "Five machines are already waiting at " + server
		sc.Body = "An admin has to approve or turn some away first. This PC asks again by itself " + within(s.RetryAt, d.Now) + "."
		sc.Primary = Button{Act: ActChoose, Text: "Choose another server"}
	case FaultBehind:
		sc.Heading = server + " needs an update first"
		sc.Body = server + " runs WatchMyMedia " + s.Server.Version + ", older than this PC's " + d.AppVersion + ". Update the server, then try again."
		sc.Primary = Button{Act: ActAskAgain, Text: "Try again"}
	case FaultAhead:
		// No update: the server's version isn't a release, which never is
		// out for Windows.
		version := s.Server.Version
		if s.Update != nil {
			version = s.Update.Version
		}
		sc.Heading = "This PC needs WatchMyMedia " + version
		if s.Update == nil || u.Install.Missing == version {
			sc.Body = server + " is on " + version + ", which isn't out for Windows yet. This PC waits and updates by itself when it is."
		} else {
			sc.Body = server + " runs WatchMyMedia " + version + ", and this PC " + d.AppVersion + ". Install WatchMyMedia " + version + " on this PC, then try again."
		}
		sc.Primary = Button{Act: ActAskAgain, Text: "Try again"}
	case FaultProxied:
		sc.Heading = server + " is reached through a proxy"
		sc.Body = "From there it can't tell that this PC is on its network, so it lets no machine ask that way. Choose the server by its own address"
		if own := ownAddress(s); own != "" {
			sc.Body += ", such as " + own
		}
		sc.Body += "."
		sc.Primary = Button{Act: ActAddress, Text: "Enter an address…"}
		sc.Other = Button{Act: ActChoose, Text: "Choose another server"}
	case FaultExpired:
		sc.Heading = "Nobody approved this PC in time"
		sc.Body = "A code lasts ten minutes. Ask again for a new one, and approve it on " + server + "."
		sc.Primary = Button{Act: ActAskAgain, Text: "Ask again"}
	case FaultTurned:
		sc.Heading = server + " turned this PC away"
		if !s.RetryAt.IsZero() && !d.Now.Before(s.RetryAt) {
			sc.Body = "An admin chose Turn Away. This PC may ask again now; it won't ask by itself."
			sc.Primary = Button{Act: ActAskAgain, Text: "Ask again"}
			sc.Other = Button{Act: ActChoose, Text: "Choose another server"}
			break
		}
		sc.Body = "An admin chose Turn Away. This PC can ask again " + after(s.RetryAt, d.Now) + "; it won't ask by itself."
		sc.Primary = Button{Act: ActChoose, Text: "Choose another server"}
	case FaultRemoved, FaultChanged, FaultTwice, FaultGone:
		n := u.notice(p.Fault, s, server)
		sc.Heading, sc.Body, sc.Primary, sc.Other = n.Heading, n.Body, n.Primary, n.Other
	case FaultStopped:
		sc.Heading = "The worker keeps stopping"
		sc.Body = "WatchMyMedia starts it again by itself. Its log says why it stopped."
		if v.Error != "" {
			sc.Body = v.Error + ".\n\n" + sc.Body
		}
		sc.Fix = Button{Act: ActShowLogs, Text: "Show logs"}
		sc.Primary = Button{Act: ActTryAgain, Text: "Try again"}
	default:
		switch {
		case p.Updating:
			sc.Heading = "Updating this PC first"
			sc.Body = server + " runs a newer WatchMyMedia, " + s.Update.Version + ". This PC updates to it, then asks to join."
			sc.Busy = true
		case p.Asking:
			sc.Heading = "Asking " + server + " to let this PC in"
			sc.Body = "It shows a code for an admin to approve."
			sc.Busy = true
		default:
			sc.Heading = "Approve this PC on " + server
			sc.Body = "Sign in to " + server + " as an admin, and check that it shows this code:"
			sc.Code = p.Code
			sc.Note = "Or approve it on " + server + "'s Transcoding page. This window moves on by itself once it's approved."
			sc.Primary = Button{Act: ActApprove, Text: "Sign in and approve"}
		}
	}
	return sc
}

// ApproveURL is the page where an admin approves this PC by its code. The
// page ends its own sign-in and says the tab can close; setup moves on from
// the status, not from the browser.
func ApproveURL(server, code string) string {
	return strings.TrimRight(server, "/") + "/settings/transcoding/approve?code=" + url.QueryEscape(code) + "&from=app"
}

// MostPlays is the most plays Settings offers at once.
const MostPlays = 16

// PlaysChoices are Settings' Plays at once: automatic first, as many as
// the PC measured, then a number.
func PlaysChoices(measured int) []string {
	out := []string{"Automatic"}
	if measured > 0 {
		out[0] = "Automatic (" + strconv.Itoa(measured) + ")"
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
type Notice struct {
	Heading, Body  string
	Primary, Other Button
}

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
	case s.State == StateRemoved && s.Error == "":
		f = FaultRemoved
	case s.State == StateRemoved:
		f = FaultGone
	}
	if f == "" {
		return Notice{}, false
	}
	n := u.notice(f, s, s.ServerName())
	for _, b := range []*Button{&n.Primary, &n.Other} {
		b.Shield = d.Service && b.Act.Admin()
	}
	return n, true
}

func (u Setup) notice(f Fault, s Status, server string) Notice {
	switch f {
	case FaultRemoved:
		return Notice{Heading: server + " removed this PC",
			Body:    "An admin removed it on the server's page, so it no longer converts there. To help again, ask to join; an admin approves it once more.",
			Primary: Button{Act: ActAskAgain, Text: "Ask again"}, Other: Button{Act: ActChoose, Text: "Choose another server"}}
	case FaultChanged:
		at := "its address"
		if h := hostname(s.Server.Address); h != "" {
			at = h
		}
		return Notice{Heading: server + " doesn't know this PC any more",
			Body:    "Something at " + at + " answers as " + server + ", but not with the key this PC trusts. If " + server + " was reinstalled or restored from a backup, ask to join it again. If not, leave this PC as it is.",
			Primary: Button{Act: ActAskAgain, Text: "Ask again"}}
	case FaultTwice:
		from := "another machine"
		if h := hostname(s.DuplicateFrom); h != "" {
			from = h
		}
		return Notice{Heading: "This PC's approval is in use on another machine",
			Body:    server + " also sees it from " + from + ", and lets in only one. That's usually a copy of this PC's disk. Join this PC as a new machine, then remove the copy on the server's page.",
			Primary: Button{Act: ActJoinNew, Text: "Join as a new machine"}}
	}
	// Removed for a reason this app doesn't know: no board draws it.
	return Notice{Heading: server + " no longer lets this PC in",
		Body:    "To help again, ask to join; an admin approves it once more.",
		Primary: Button{Act: ActAskAgain, Text: "Ask again"}, Other: Button{Act: ActChoose, Text: "Choose another server"}}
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

// after is when it may ask again: "after 21:40 tomorrow".
func after(at, now time.Time) string {
	if at.IsZero() || now.IsZero() {
		return "tomorrow"
	}
	at, now = at.Local(), now.Local()
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }
	switch day(at).Sub(day(now)) / (24 * time.Hour) {
	case 0:
		return "after " + at.Format("15:04")
	case 1:
		return "after " + at.Format("15:04") + " tomorrow"
	}
	return "after " + at.Format("15:04 on Monday")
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
