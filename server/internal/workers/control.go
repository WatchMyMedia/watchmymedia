package workers

import "time"

// The worker's control address: a loopback HTTP address the Mac and
// Windows apps that start a worker read its status on and change it
// through. The worker writes where it is, and the token it takes, to
// control.json in its folder, readable only by its own user:
//
//	GET  /api/control/status?after=<rev>  the status, held up to pollWait until its rev is past after
//	POST /api/control/settings            {paused?, maxPlays?, name?}: change what the server keeps for it; answers the status
//	POST /api/control/ask-again           forget the key or the request it has, and ask to join again; answers the status
//	POST /api/control/server              {id?, address?}: follow another server, asking to join it; answers the status
//
// Every request carries Authorization: Bearer <token>.
const ControlPrefix = "/api/control"

// ControlFile is the name of the file in the worker's folder that says
// where its control address is.
const ControlFile = "control.json"

// ControlInfo is control.json.
type ControlInfo struct {
	// Address is the control address's base URL, such as
	// http://127.0.0.1:52817.
	Address string `json:"address"`
	Token   string `json:"token"`
}

// WorkerState is what a worker program is doing, as the app that started
// it shows it.
type WorkerState string

const (
	// Finding looks for the server on the local network.
	Finding WorkerState = "finding"
	// Asking asks the server to let it join.
	Asking WorkerState = "asking"
	// Waiting waits for an admin to approve it: the status has the code
	// to compare and when the request expires.
	Waiting WorkerState = "waiting"
	// TurnedAway was turned away by an admin; it may ask again.
	TurnedAway WorkerState = "turned_away"
	// Testing tests what it converts with, after it was approved or as the
	// server asked.
	Testing WorkerState = "testing"
	// Joined converts plays for the server.
	Joined WorkerState = "joined"
	// Paused is joined and takes no new plays.
	Paused WorkerState = "paused"
	// NeedsUpdate is joined on another version than the server's, and
	// takes no plays: the status's update says the server's.
	NeedsUpdate WorkerState = "needs_update"
	// Unreachable can't reach the server it joined.
	Unreachable WorkerState = "unreachable"
	// Removed was removed by an admin: its key no longer joins, and it
	// asks again only when told to (ask-again).
	Removed WorkerState = "removed"
	// Stopping finishes the plays it has, and stops.
	Stopping WorkerState = "stopping"
)

// WorkerStates are the states, in the order the apps document them.
var WorkerStates = []WorkerState{Finding, Asking, Waiting, TurnedAway, Testing, Joined, Paused, NeedsUpdate, Unreachable, Removed, Stopping}

// SetupError is why a worker can't go on joining, for the app to word with
// its fix.
type SetupError string

const (
	// ErrNotLocal: the server takes workers from its local network only,
	// and this machine is not on it.
	ErrNotLocal SetupError = "not_local"
	// ErrNoAnswer: no server was found, or the one chosen doesn't answer.
	ErrNoAnswer SetupError = "no_answer"
	// ErrBusy: five machines are already asking; it asks again when one
	// is answered.
	ErrBusy SetupError = "busy"
	// ErrVersion: the server runs another version (Server.Version).
	ErrVersion SetupError = "version"
	// ErrNoGPU: its tests found no GPU it can use, so it converts on its
	// processor.
	ErrNoGPU SetupError = "no_gpu"
	// ErrExpired: nobody approved it within ten minutes; ask-again asks
	// with a new code.
	ErrExpired SetupError = "expired"
)

// SetupErrors are the setup faults, in the order the apps document them.
var SetupErrors = []SetupError{ErrNotLocal, ErrNoAnswer, ErrBusy, ErrVersion, ErrNoGPU, ErrExpired}

// ControlStatus is the worker's status, as GET /api/control/status gives
// it. testdata/control-status.json holds one with every field, which the
// apps' tests decode too.
type ControlStatus struct {
	// Rev goes up with every change; a request with after=Rev is held
	// until the next.
	Rev   uint64      `json:"rev"`
	State WorkerState `json:"state"`
	// Server is the server it joins or asks, once one is known.
	Server *ServerRef `json:"server,omitempty"`
	// Code and ExpiresAt are its request's while it waits for an admin.
	Code      string     `json:"code,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Plays is how many plays it converts now. MaxPlays is the server's
	// limit for it, 0 for automatic: MeasuredPlays, its own setting
	// (WATCHMYMEDIA_WORKER_MAX), else what its speed test gives.
	Plays         int  `json:"plays"`
	MaxPlays      int  `json:"maxPlays"`
	MeasuredPlays int  `json:"measuredPlays"`
	Paused        bool `json:"paused"`
	// Name is what the server calls it.
	Name string `json:"name"`
	// Encoder is the H.264 encoder it converts with, such as
	// h264_videotoolbox, and GPU what it converts on, absent for its
	// processor.
	Encoder string `json:"encoder,omitempty"`
	GPU     string `json:"gpu,omitempty"`
	// Error is why it can't go on joining, absent when it can.
	Error SetupError `json:"error,omitempty"`
	// Update is the server's version when the server runs a newer one than
	// this worker: the app updates itself to it.
	Update *Update `json:"update,omitempty"`
}

// ServerRef is the server a worker joins.
type ServerRef struct {
	// ID is the server's ID (GET /api/server, and its announcement's TXT
	// id), which the worker follows it by; absent for a server named by
	// its address that hasn't said.
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
	Version string `json:"version,omitempty"`
}

// Update is a newer version the worker's server runs.
type Update struct {
	Version string `json:"version"`
}

// SettingsChange is what POST /api/control/settings and POST
// /api/worker/settings take: what changes, the rest left as it is.
type SettingsChange struct {
	Paused   *bool   `json:"paused,omitempty"`
	MaxPlays *int    `json:"maxPlays,omitempty"`
	Name     *string `json:"name,omitempty"`
}

// ServerChoice is what POST /api/control/server takes: the server to
// follow, by its ID as announced on the network, or by its address.
type ServerChoice struct {
	ID      string `json:"id,omitempty"`
	Address string `json:"address,omitempty"`
}
