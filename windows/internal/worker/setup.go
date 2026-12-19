package worker

import "time"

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
	FaultBehind   Fault = "behind" // the server needs an update first
	FaultNobody   Fault = "nobody" // nobody approved it in time, or it was turned away
	FaultRemoved  Fault = "removed"
	FaultStopped  Fault = "stopped" // the worker program keeps stopping
	FaultNoGPU    Fault = "no_gpu"  // the one fault that doesn't stop setup
)

// Setup is what the person has chosen so far. The rest comes from the
// worker program's status.
type Setup struct {
	Role   Role    // chosen on the first page
	Server *Server // chosen on the second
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
}

// Page is what setup shows now.
type Page struct {
	Step  Step
	Fault Fault
	Code  string // the code, once the server gave one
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
	if u.Server == nil || u.At == StepServer {
		p := Page{Step: StepServer}
		if u.Public && u.Looked && u.Found == 0 {
			p.Fault = FaultPublic
		}
		return p
	}
	approve := Page{Step: StepApprove, Asking: true}
	s := v.Status
	// Until the program follows the chosen server, what it says is about
	// another, or about none.
	if !v.Have || (u.Server.ID != "" && s.Server.ID != "" && s.Server.ID != u.Server.ID) {
		if v.Phase == PhaseFailed {
			approve.Fault = FaultStopped
		}
		return approve
	}
	switch s.Error {
	case ErrExpired:
		approve.Fault = FaultNobody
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
		if s.Update != nil {
			approve.Updating = true
		} else {
			approve.Fault = FaultBehind
		}
		return approve
	}
	switch s.State {
	case StateWaiting:
		if expired(s.ExpiresAt, now) {
			approve.Fault = FaultNobody
		} else if s.Code != "" {
			approve.Asking, approve.Code = false, s.Code
		}
	case StateTurnedAway:
		approve.Fault = FaultNobody
	case StateRemoved:
		approve.Fault = FaultRemoved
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

// expired: a code given until at has run out.
func expired(at, now time.Time) bool { return !at.IsZero() && !now.Before(at) }
