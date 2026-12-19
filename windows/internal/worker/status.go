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
	"strconv"
	"time"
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
)

// Status is what the worker program says about itself, on its control
// address. The server's repository holds one in every field, which the
// tests decode, so the two sides can't drift apart.
type Status struct {
	Rev           Rev        `json:"rev"`
	State         string     `json:"state"`
	Server        ServerInfo `json:"server"`
	Code          string     `json:"code,omitempty"`
	ExpiresAt     time.Time  `json:"expiresAt,omitzero"`
	Plays         int        `json:"plays"`
	MaxPlays      int        `json:"maxPlays"` // 0: as many as it measured
	MeasuredPlays int        `json:"measuredPlays"`
	Paused        bool       `json:"paused"`
	Name          string     `json:"name"`
	Encoder       string     `json:"encoder"`
	GPU           string     `json:"gpu,omitempty"`
	Error         string     `json:"error,omitempty"`
	Update        *Update    `json:"update,omitempty"`
}

// ServerInfo is the server the worker program follows.
type ServerInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Version string `json:"version"`
}

// Update is the version the server runs when this PC needs it.
type Update struct {
	Version string `json:"version"`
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

// Limit is how many plays it takes at once.
func (s Status) Limit() int {
	if s.MaxPlays > 0 {
		return s.MaxPlays
	}
	return s.MeasuredPlays
}

// ServerName is the server's name, or "your server" before it has one.
func (s Status) ServerName() string {
	if s.Server.Name != "" {
		return s.Server.Name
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
