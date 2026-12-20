package worker

import (
	"strings"
	"time"
)

// Step is a page of setup. It asks three things: what the PC does, which
// server, and approval; then it says the PC is ready.
type Step int

const (
	StepRole    Step = iota + 1 // What will this PC do?
	StepServer                  // 1 of 3: which server
	StepApprove                 // 2 of 3: the code, and Sign in and approve
	StepTesting                 // 3 of 3, while it tests its graphics card
	StepReady                   // 3 of 3: what it took as defaults
)

// Number is the step's number of three, or 0 for the first question.
func (s Step) Number() int {
	switch s {
	case StepServer:
		return 1
	case StepApprove:
		return 2
	case StepTesting, StepReady:
		return 3
	}
	return 0
}

// Fault is why setup can't go on, shown in place of its step with the fix.
type Fault string

const (
	FaultPublic   Fault = "public_network" // Windows hides other devices on a public network
	FaultNoAnswer Fault = "no_answer"
	FaultNotLocal Fault = "not_local"
	FaultBusy     Fault = "busy"
	FaultBehind   Fault = "behind"      // the server needs an update first
	FaultAhead    Fault = "ahead"       // this PC needs the server's version, and isn't installing it
	FaultExpired  Fault = "expired"     // nobody approved it in time
	FaultTurned   Fault = "turned_away" // an admin turned it away
	FaultRemoved  Fault = "removed"     // an admin removed it
	FaultGone     Fault = "gone"        // removed, for a reason this app doesn't know
	FaultChanged  Fault = "server_changed"
	FaultProxied  Fault = "proxied"
	FaultTwice    Fault = "duplicate"    // another machine joined with this PC's key
	FaultLeft     Fault = "left_offline" // the server it left wasn't told
	FaultStopped  Fault = "stopped"      // the worker program keeps stopping
	FaultTwins    Fault = "two_servers"  // two machines announce the server, and it follows neither
	FaultNoGPU    Fault = "no_gpu"       // the one fault that doesn't stop setup
)

// Install is how updating this PC to its server's version goes: an
// install runs only to the server's own version, from the update feed.
type Install struct {
	Running string // the version whose installer runs now
	Getting string // the version being downloaded and checked
	Missing string // a version the update feed has no Windows release of
	// Problem is why the last try at installing the server's version
	// failed; it is then installed from the menu. Unsigned: what it
	// downloaded wasn't signed by WatchMyMedia. Blocked is the folder the
	// update task works in when someone else made it first, which an
	// administrator deletes before any try can work. NoTask: the task
	// that installs updates isn't on this PC.
	Problem  string
	Unsigned bool
	Blocked  string
	Refused  string // why the folder was refused, and the fix, in words
	NoTask   bool
	// ByHand is why the update task leaves the server's version to an
	// administrator: a worker signed in as a person asked for an older
	// release, or a beta over a release, which SYSTEM won't install on a
	// person's word.
	ByHand string
	// Installed is this PC's own version.
	Installed string
}

// Setup is what the person has chosen so far. The rest comes from the
// worker program's status.
type Setup struct {
	Role Role // chosen on the first page
	// Server is chosen on the second; until then, the one the program
	// follows already, if any.
	Server *Server
	// At is a page asked for by Back or Change; StepRole and StepServer
	// hold setup there. Unset, setup follows the status.
	At Step
	// Processor: "Continue with the processor" after a graphics card it
	// couldn't use.
	Processor bool
	// Public: a network Windows treats as public. Looked: it has looked for
	// servers long enough to say none were found; Found is how many were.
	Public, Looked bool
	Found          int
	// Install: updating this PC to the server's version.
	Install Install
	// Left is the server just left without telling it, which still
	// lists this PC.
	Left *Server
	// Typing: the box for a server's address shows, in place of the
	// list's own fault.
	Typing bool
	// First: nothing chosen yet, so the first question offers Quit.
	First bool
	// Near is a server found on the network, named under the first
	// question.
	Near string
}

// Page is what setup shows now.
type Page struct {
	Step  Step
	Fault Fault
	Code  string // the code, once the server gave one
	// Request is the request's id, which a link to approve it names.
	Request string
	// Asking: on its way to a code, or to the server.
	Asking bool
	// Updating: the server is ahead, so the PC is updating itself first.
	Updating bool
}

// Page is the page for the worker's latest view at now.
func (u Setup) Page(v View, now time.Time) Page {
	if u.Role != RoleWorker || u.At == StepRole {
		return Page{Step: StepRole}
	}
	s := v.Status
	chosen := u.Server
	if chosen == nil && v.Have && s.State != StateFinding && s.Server.Address != "" {
		chosen = &s.Server
	}
	if chosen == nil || u.At == StepServer {
		p := Page{Step: StepServer}
		switch {
		case u.Public && u.Looked && u.Found == 0 && !u.Typing:
			p.Fault = FaultPublic
		case u.Left != nil:
			p.Fault = FaultLeft
		}
		return p
	}
	approve := Page{Step: StepApprove, Asking: true}
	// A server below the floor has no worker to ask.
	if chosen.Behind() {
		return Page{Step: StepApprove, Fault: FaultBehind}
	}
	// Until the program follows the chosen server, what it says is about
	// another, or about none.
	if !v.Have || other(*chosen, s.Server) {
		if v.Phase == PhaseFailed {
			approve.Fault = FaultStopped
		}
		return approve
	}
	switch s.Error {
	case ErrExpired:
		approve.Fault = FaultExpired
		return approve
	case ErrDuplicate:
		approve.Fault = FaultTwice
		return approve
	case ErrNotLocal:
		approve.Fault = FaultNotLocal
		return approve
	case ErrNoAnswer:
		approve.Fault = FaultNoAnswer
		return approve
	case ErrBusy:
		approve.Fault = FaultBusy
		return approve
	case ErrVersion:
		// Updating shows from the moment the update starts; anything
		// else that holds it has a card of its own (UpdateHold).
		switch hold := UpdateHold(s, u.Install); {
		case chosen.Behind() || s.Server.Behind():
			approve.Fault = FaultBehind
		case hold == HoldGetting || hold == HoldInstalling:
			approve.Updating = true
		default:
			approve.Fault = FaultAhead
		}
		return approve
	case ErrServerChanged:
		approve.Fault = FaultChanged
		return approve
	case ErrProxied:
		approve.Fault = FaultProxied
		return approve
	}
	if s.Twins() != nil {
		approve.Fault = FaultTwins
		return approve
	}
	switch s.State {
	case StateWaiting:
		if expired(s.ExpiresAt, now) {
			approve.Fault = FaultExpired
		} else if s.Code != "" {
			approve.Asking, approve.Code, approve.Request = false, s.Code, s.Request
		}
	case StateTurnedAway:
		approve.Fault = FaultTurned
	case StateRemoved:
		approve.Fault = FaultRemoved
		if s.Error != "" {
			approve.Fault = FaultGone
		}
	case StateUnreachable:
		if v.Reached.IsZero() {
			approve.Fault = FaultNoAnswer
			return approve
		}
		return Page{Step: StepReady}
	case StateTesting:
		return Page{Step: StepTesting}
	case StateJoined, StatePaused, StateNeedsUpdate, StateStopping:
		if s.Error == ErrNoGPU && !u.Processor {
			return Page{Step: StepReady, Fault: FaultNoGPU}
		}
		return Page{Step: StepReady}
	}
	return approve
}

// other: the program's server isn't the one chosen. Either may not know
// the other's id yet, nor the program its address.
func other(chosen, s Server) bool {
	if chosen.ID != "" && s.ID != "" {
		return chosen.ID != s.ID
	}
	return chosen.Address != "" && s.Address != "" && !strings.EqualFold(chosen.Address, s.Address)
}

// expired: a code given until at has run out.
func expired(at, now time.Time) bool { return !at.IsZero() && !now.Before(at) }
