package worker

import (
	"net/url"
	"strconv"
	"strings"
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
	ActChoose            // choose the server again
	ActOpenServer        // open the server in the browser
	ActOpenLeft          // open the server just left, to remove this PC there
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
func (a Action) Admin() bool { return a == ActContinue || a == ActAskAgain }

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
		if u.Left != nil {
			left := u.Left.Label()
			sc.Note = left + " wasn't told this PC left. Remove this PC on " + left + "'s Transcoding page, so it no longer lists it."
			sc.Fix = Button{Act: ActOpenLeft, Text: "Open " + left}
		}
		switch {
		case p.Fault == FaultPublic:
			sc.Body = "Windows treats this network as public, so it hides this PC and the devices around it from each other. Make the network private to find the server, or enter its address."
			sc.Fix = Button{Act: ActNetwork, Text: "Open network settings"}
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
		sc.Heading = server + " is busy"
		sc.Body = "Five machines are asking to join it already. This PC asks again as soon as one of them is answered."
		sc.Busy = true
	case FaultBehind:
		sc.Heading = server + " needs an update first"
		sc.Body = server + " runs WatchMyMedia " + s.Server.Version + ", older than this PC's " + d.AppVersion + ". Update the server, then try again."
		sc.Primary = Button{Act: ActAskAgain, Text: "Try again"}
	case FaultAhead:
		version := s.Update.Version
		sc.Heading = "This PC needs WatchMyMedia " + version
		if u.Install.Missing == version {
			sc.Body = server + " runs WatchMyMedia " + version + ", which isn't out for Windows yet. This PC updates to it once it is, then asks to join."
		} else {
			sc.Body = server + " runs WatchMyMedia " + version + ", and this PC " + d.AppVersion + ". Install WatchMyMedia " + version + " on this PC, then try again."
		}
		sc.Primary = Button{Act: ActAskAgain, Text: "Try again"}
	case FaultChanged:
		sc.Heading = server + " doesn't know this PC any more"
		sc.Body = "It may have been set up again, or another machine answers at its address. Ask again to have an admin approve this PC."
		sc.Primary = Button{Act: ActAskAgain, Text: "Ask again"}
	case FaultProxied:
		sc.Heading = server + " answered through a proxy"
		sc.Body = "This PC reached it through a proxy on the server's own machine, which can't pass plays along. Choose the server again by its own address on your network."
		sc.Primary = Button{Act: ActChoose, Text: "Choose again"}
	case FaultGone:
		sc.Heading = server + " no longer lets this PC in"
		sc.Body = "To help again, ask to join, and have an admin approve it."
		sc.Primary = Button{Act: ActAskAgain, Text: "Ask to join"}
	case FaultExpired:
		sc.Heading = "Nobody approved this PC in time"
		sc.Body = "A code lasts ten minutes. Ask again for a new one, and approve it on " + server + "."
		sc.Primary = Button{Act: ActAskAgain, Text: "Ask again"}
	case FaultTurned:
		sc.Heading = server + " turned this PC away"
		sc.Body = "An admin chose not to let it in. If that was a mistake, ask again, and have them approve the new code."
		sc.Primary = Button{Act: ActAskAgain, Text: "Ask again"}
	case FaultRemoved:
		sc.Heading = server + " removed this PC"
		sc.Body = "An admin removed it, so it no longer converts for the server. To help again, ask to join, and have an admin approve it."
		sc.Primary = Button{Act: ActAskAgain, Text: "Ask to join"}
	case FaultTwice:
		sc.Heading = "Another machine is using this PC's key"
		sc.Body = server + " sees this PC's key in use somewhere else too: WatchMyMedia's service or another account on this PC, or a copy of this PC's disk. Stop it there, or remove the other one on " + server + "'s Transcoding page, then try again."
		sc.Fix = Button{Act: ActOpenServer, Text: "Open " + server}
		sc.Primary = Button{Act: ActTryAgain, Text: "Try again"}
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
