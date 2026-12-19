package workers

import "time"

// How a worker program was installed, which it says when it asks to join
// and when it joins (WATCHMYMEDIA_WORKER_INSTALL, else the server's own
// WATCHMYMEDIA_INSTALL), so the server words updating and stopping it by
// it.
const (
	InstallMacApp         = "macos-app"
	InstallWindowsApp     = "windows-app"
	InstallWindowsService = "windows-service"
	InstallDeb            = "deb"
	InstallRPM            = "rpm"
	InstallDocker         = "docker"
	// InstallArchive is the program run from the server's archive, and
	// what any other kind is taken as.
	InstallArchive = "archive"
)

// Installs are the kinds a worker says it was installed as.
var Installs = []string{InstallMacApp, InstallWindowsApp, InstallWindowsService, InstallDeb, InstallRPM, InstallDocker, InstallArchive}

// System is what a worker's machine runs on.
type System struct {
	// OS and Arch are Go's names: darwin, windows or linux; amd64 or arm64.
	OS   string `json:"os"`
	Arch string `json:"arch"`
	// Model is the machine's model where it says, such as Mac16,10.
	Model string `json:"model,omitempty"`
	// GPU is what it converts on, such as Apple M4 or NVIDIA; absent for
	// its processor.
	GPU string `json:"gpu,omitempty"`
}

// RequestInfo is a machine asking to join, as an admin sees it.
type RequestInfo struct {
	ID string
	// Code is the four characters the machine shows, to compare.
	Code    string
	Name    string
	Install string
	System  System
	// Address is where it asked from.
	Address            string
	AskedAt, ExpiresAt time.Time
}

// ChangedEvent is the event the server publishes when the machines asking
// to join change, or a worker joins or leaves: admins' pages read the
// workers again.
const ChangedEvent = "workers.changed"

// Changed is ChangedEvent's payload.
type Changed struct {
	// Requests is how many machines are asking to join now.
	Requests int `json:"requests"`
}
