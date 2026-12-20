// Package worker runs this PC as a transcoding worker for a WatchMyMedia
// server: the bundled server program started as `watchmymedia worker`, its
// control address on the loopback interface, how it joins (it asks, shows a
// code, and an admin approves it once), and the choices the tray app offers
// around it. A PC that only converts never starts the server: it keeps a
// working folder, the key the server made for it and its log, nothing else.
//
// What doesn't call Windows is portable, so its tests run on any machine.
package worker

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"watchmymedia/windows/internal/release"
)

// The worker program's states, as its control address reports them.
const (
	StateFinding     = "finding"     // looking for the server on the network
	StateAsking      = "asking"      // asking to join
	StateWaiting     = "waiting"     // showing a code, until an admin approves it
	StateTurnedAway  = "turned_away" // an admin turned it away, or nobody answered
	StateTesting     = "testing"     // approved, testing what it converts with
	StateJoined      = "joined"      // taking plays
	StatePaused      = "paused"      // joined, taking no new plays
	StateNeedsUpdate = "needs_update"
	StateUnreachable = "unreachable"
	StateRemoved     = "removed" // the server removed it and revoked its key
	StateStopping    = "stopping"
)

// The setup faults its status names in error.
const (
	ErrNotLocal = "not_local" // the server lets in machines on its own network only
	ErrNoAnswer = "no_answer"
	ErrBusy     = "busy"    // five machines are asking already
	ErrVersion  = "version" // the server is on another version
	ErrNoGPU    = "no_gpu"  // the graphics card couldn't be used
	ErrExpired  = "expired" // nobody approved it in ten minutes
	// ErrDuplicate: another machine joined with this PC's key: the service
	// or another account on this PC, or a copy of its disk.
	ErrDuplicate = "duplicate"
	// ErrServerChanged: the server no longer knows this PC, or answers with
	// another key than the one pinned; the state is removed.
	ErrServerChanged = "server_changed"
	// ErrProxied: it reached the server through a proxy on the server's
	// own machine, which can't pass plays along.
	ErrProxied = "proxied"
	// ErrLeftOffline: Leave forgot the key here, but the server couldn't be
	// told, and still lists this PC.
	ErrLeftOffline = "left_offline"
)

// Status is what the worker program says about itself, on its control
// address. The server's repository holds one with every field and one with
// only those every status has, which the tests decode, so the two sides
// can't drift apart: all the others may be missing.
type Status struct {
	Rev   Rev    `json:"rev"`
	State string `json:"state"`
	// Server is the one it follows, once there is one; Servers are those
	// it found on the network itself.
	Server  Server   `json:"server,omitzero"`
	Servers []Server `json:"servers,omitempty"`
	// Code is its waiting request's, shown in this PC's window alone, and
	// Request that request's id, which an approval link names instead:
	// never the code.
	Code          string    `json:"code,omitempty"`
	Request       string    `json:"request,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt,omitzero"`
	Plays         int       `json:"plays"`
	MaxPlays      int       `json:"maxPlays"` // 0: automatic, as many as it measured
	MeasuredPlays int       `json:"measuredPlays"`
	Paused        bool      `json:"paused"`
	Name          string    `json:"name"`
	// Encoder is ffmpeg's name for it, not for showing; GPU is the card's
	// name as Windows gives it, absent on the processor.
	Encoder string  `json:"encoder,omitempty"`
	GPU     string  `json:"gpu,omitempty"`
	Error   string  `json:"error,omitempty"`
	Update  *Update `json:"update,omitempty"`
	// RetryAt: turned away or busy, when it may ask again.
	RetryAt time.Time `json:"retryAt,omitzero"`
	// DuplicateFrom: refused as a duplicate, the address the server also
	// sees this PC's key at.
	DuplicateFrom string `json:"duplicateFrom,omitempty"`
	// KeepAwake is there only when the program keeps the machine awake
	// itself, as the Mac's does. On Windows the app does, so it's unused.
	KeepAwake *bool `json:"keepAwake,omitempty"`
	// AutoUpdate: Settings' Update automatically, which keeps this PC on
	// its server's version by itself. Missing is on.
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
}

// bare is s with its versions as the app shows and compares them, 3.3.0,
// however the program wrote them (a release's tag is v3.3.0).
func (s Status) bare() Status {
	s.Server.Version = release.Bare(s.Server.Version)
	if s.Servers != nil {
		s.Servers = slices.Clone(s.Servers)
		for i := range s.Servers {
			s.Servers[i].Version = release.Bare(s.Servers[i].Version)
		}
	}
	if s.Update != nil {
		u := *s.Update
		u.Version = release.Bare(u.Version)
		s.Update = &u
	}
	return s
}

// Twins are the machines that announce the server the program follows,
// when more than one does: it then follows neither (a copy of a server's
// data announces its id too), until told which by its address. Once it
// has joined, it proved which one has its key.
func (s Status) Twins() []Server {
	if s.State != StateFinding || s.Server.ID == "" {
		return nil
	}
	var same []Server
	for _, o := range s.Servers {
		if o.ID == s.Server.ID {
			same = append(same, o)
		}
	}
	if len(same) < 2 {
		return nil
	}
	return same
}

// AutoUpdates: this PC moves to its server's version by itself.
func (s Status) AutoUpdates() bool { return s.AutoUpdate == nil || *s.AutoUpdate }

// Update is the version the server runs when this PC needs it.
type Update struct {
	Version string `json:"version"`
	// State and Error say how a Mac's daemon is installing it (downloading,
	// waiting, installing, failed, with a short code when failed). On
	// Windows the update task records its own tries (service.LastUpdate),
	// which the tray reads instead.
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
	// Detail says more of a failure, a short code beside Error.
	Detail string `json:"detail,omitempty"`
	// RetryAt is when a Mac's daemon tries a failed version again.
	RetryAt time.Time `json:"retryAt,omitzero"`
}

// Rev names one status; the control address holds a request until the
// status is no longer the one it names. It is a number or a string.
type Rev string

func (r *Rev) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*r = Rev(s)
		return nil
	}
	if bytes.Equal(b, []byte("null")) {
		*r = ""
		return nil
	}
	if _, err := strconv.ParseFloat(string(b), 64); err != nil {
		return errors.New("rev is neither a number nor a string")
	}
	*r = Rev(b)
	return nil
}

// Joined: the server has taken this PC on, whatever it is doing now.
func (s Status) Joined() bool {
	switch s.State {
	case StateTesting, StateJoined, StatePaused, StateNeedsUpdate, StateUnreachable, StateStopping:
		return true
	}
	return false
}

// Proves: the program joined the server with id with the key it has, so
// that key works there: the app may keep it, and drop another copy.
// Testing doesn't prove it, as the program says so before it has joined;
// an empty id takes whichever server the status names, by its id.
func (s Status) Proves(id string) bool {
	switch s.State {
	case StateJoined, StatePaused, StateNeedsUpdate:
		return s.Server.ID != "" && (id == "" || s.Server.ID == id)
	}
	return false
}

// Limit is how many plays it takes at once.
func (s Status) Limit() int {
	if s.MaxPlays > 0 {
		return s.MaxPlays
	}
	return s.MeasuredPlays
}

// ServerName is the server's name as it is shown (Shown), or "your
// server" before it has one.
func (s Status) ServerName() string {
	if n := Shown(s.Server.Name); n != "" {
		return n
	}
	return "your server"
}

// ConvertsWith is the graphics card, or the processor when it converts
// without one.
func (s Status) ConvertsWith() string {
	if s.GPU != "" && s.Error != ErrNoGPU {
		return s.GPU
	}
	return "The processor"
}
