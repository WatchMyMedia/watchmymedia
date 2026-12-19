package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Role is what this PC does for the person signed in.
type Role string

const (
	RoleServer Role = "server" // their own media server
	RoleWorker Role = "worker" // it converts video for a server elsewhere
)

// RoleFile is where the app keeps the role, in the per-user data folder,
// beside a server's data when it has one.
const RoleFile = "role.json"

// Saved is what the app keeps about the role: the server a worker follows,
// by its id, and whether setup has finished.
type Saved struct {
	Role   Role    `json:"role,omitempty"`
	Server *Server `json:"server,omitempty"`
	Done   bool    `json:"setupDone,omitempty"`
}

// LoadSaved reads the role file; none means nothing was chosen yet.
func LoadSaved(dir string) Saved {
	var s Saved
	if b, err := os.ReadFile(filepath.Join(dir, RoleFile)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// Save writes the role file.
func (s Saved) Save(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, RoleFile+".tmp")
	if err = os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, RoleFile))
}

// Mode is how the tray runs.
type Mode int

const (
	ModeAsk           Mode = iota // first launch: ask what the PC does
	ModeServer                    // run this account's own server
	ModeServerService             // control the server's Windows service
	ModeWorker                    // run the worker in this account
	ModeWorkerService             // control the worker's Windows service
)

// Facts are what the tray finds as it starts.
type Facts struct {
	DataDirGiven  bool // -data-dir: a server, for tests and other folders
	NoBrowser     bool // test environments never ask
	ServerService bool // the server's service is installed
	WorkerService bool // the worker's service is installed
	ServerData    bool // this account's data folder holds a server
	Saved         Saved
}

// Decide is how the tray runs. Every new install asks what the PC does;
// a PC with a server already, from before workers, stays one.
func Decide(f Facts) Mode {
	switch {
	case f.DataDirGiven:
		return ModeServer
	case f.WorkerService && f.Saved.Role != RoleServer:
		// One worker a PC: the service converts for everyone who signs in.
		return ModeWorkerService
	case f.ServerService && !f.ServerData:
		return ModeServerService
	case f.Saved.Role == RoleWorker:
		return ModeWorker
	case f.Saved.Role == RoleServer, f.ServerData, f.NoBrowser:
		return ModeServer
	}
	return ModeAsk
}

// Follow keeps the server the program joined, as the status names it: the
// program follows it by its id, so a new address or name is kept for the
// next start. It reports whether anything changed.
func (s *Saved) Follow(st Status) bool {
	if !st.Joined() || st.Server.Address == "" {
		return false
	}
	now := Server{ID: st.Server.ID, Name: st.Server.Name, Address: st.Server.Address, Version: st.Server.Version}
	if s.Server != nil && *s.Server == now {
		return false
	}
	s.Server = &now
	return true
}

// Address is the address of the server it follows, or "".
func (s Saved) Address() string {
	if s.Server == nil {
		return ""
	}
	return s.Server.Address
}
