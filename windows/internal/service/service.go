// Package service runs the bundled server as a Windows service: installed
// under a virtual account of its own (NT SERVICE\WatchMyMedia), with its data
// in %ProgramData%\WatchMyMedia, access granted folder by folder, and
// started, stopped and removed through the Service Control Manager.
//
// The tray app's -service flag drives it. Switching to the service
// (Switch) and back (SwitchBack) run elevated; the tray and the installer
// prepare what only the signed-in person's own account can see first
// (Prepare: their data folder, their libraries' folders and the drive
// letters mapped in their account), and controlling a running service
// (Control) needs no elevation.
package service

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"watchmymedia/windows/internal/worker"
)

const (
	// Name is the service's name. Its virtual account's SID is derived from
	// it, so grants made to the account outlive removing and reinstalling the
	// service.
	Name    = "WatchMyMedia"
	Account = `NT SERVICE\` + Name
	// dbFile marks a data folder that already holds a server.
	dbFile = "watchmymedia.db"
)

// Options are the -service flag's inputs.
type Options struct {
	Server      string // watchmymedia-server.exe, beside the tray app
	Tray        string // the tray app, which hosts the worker's service
	DataDir     string // the service's data folder; default %ProgramData%\WatchMyMedia
	Port        int
	MigrateFrom string   // a per-user data folder to copy in on install
	Paths       []string // the folders -service grant gives read access to
	Write       []string // the folders -service grant gives read and write access to (recordings)
	FromDesktop bool     // switch prepares as the desktop's user (the installer)
	RemoveData  bool     // remove also deletes the service's data folder
	// Pipe names the pipe to the tray that asked for this step, which
	// gives switch, prep and worker-install what they need and hears how
	// the step goes and what it hands back: no step takes a path from the
	// tray. Run connects it (Link).
	Pipe string
	Link *Link
	// To is the asker's own data folder, which switch-back moves the data
	// to: from their account, which Run reads from the pipe, never from a
	// command line.
	To string
	// Do is what worker-control asks the worker service's program for
	// (server, ask-again, join-new, leave), with Choice for server; worker-keep-awake
	// takes on or off.
	Do     string
	Choice worker.Choice
	Out    io.Writer
	// AppVersion is this app's version; UpdateTo, the version
	// worker-update installs when someone asked for it from the tray.
	AppVersion, UpdateTo string
}

// Folder is one of a library's folders as the server lists it
// (watchmymedia-server folders).
type Folder struct {
	Path    string `json:"path"`
	Library string `json:"library"`
	// Write is a recordings library's folder, which the server writes to.
	Write bool `json:"write,omitempty"`
}

// Drive is a letter mapped in someone's own account and the share it
// stands for. A service can't see it, so its folders are given the share's
// path (the server's drive-map.json).
type Drive struct {
	Drive  string `json:"drive"`
	Remote string `json:"remote"`
}

// Prep is what switching needs from the signed-in person's own account:
// their server's data, its port, and its libraries' folders, with the
// drive letters among them and the shares they stand for. Prepare makes it
// as that person; Switch reads it elevated, possibly as another account.
type Prep struct {
	From    string   `json:"from,omitempty"` // "" when the person has no server of their own
	Port    int      `json:"port"`
	Bytes   int64    `json:"bytes"`
	Folders []Folder `json:"folders"`
	Drives  []Drive  `json:"drives,omitempty"`
}

// Local are the folders on this PC that the service's account needs access
// to: the libraries' folders that aren't on a network share, after the
// drive letters are replaced by their shares.
func (p Prep) Local() []Folder {
	var out []Folder
	for _, f := range p.Folders {
		path := p.Rewrite(f.Path)
		if strings.HasPrefix(path, `\\`) {
			continue
		}
		f.Path = path
		out = append(out, f)
	}
	return out
}

// Rewrite is a folder's path with its mapped letter replaced by the share.
func (p Prep) Rewrite(path string) string {
	for _, d := range p.Drives {
		if len(path) >= 2 && strings.EqualFold(path[:2], d.Drive) && (len(path) == 2 || path[2] == '\\') {
			return strings.TrimRight(d.Remote, `\`) + path[2:]
		}
	}
	return path
}

// Hosts are the computers the libraries' shares are on, after the rewrite,
// in the order the folders name them.
func (p Prep) Hosts() []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range p.Folders {
		path := p.Rewrite(f.Path)
		if !strings.HasPrefix(path, `\\`) {
			continue
		}
		host, _, _ := strings.Cut(path[2:], `\`)
		if host != "" && !seen[strings.ToLower(host)] {
			seen[strings.ToLower(host)] = true
			out = append(out, host)
		}
	}
	return out
}

// DriveLetter is the letter a path starts with ("Z:"), or "".
func DriveLetter(path string) string {
	if len(path) >= 2 && path[1] == ':' && (path[0]|0x20) >= 'a' && (path[0]|0x20) <= 'z' && (len(path) == 2 || path[2] == '\\' || path[2] == '/') {
		return strings.ToUpper(path[:2])
	}
	return ""
}

// AccessLabel is the tray's row for folders the service can't read: "Give
// access to the Family folder…", or "Give access to 3 folders…".
func AccessLabel(paths []string) string {
	switch len(paths) {
	case 0:
		return ""
	case 1:
		name := filepath.Base(strings.ReplaceAll(paths[0], "/", `\`))
		if i := strings.LastIndex(paths[0], `\`); i >= 0 && i < len(paths[0])-1 {
			name = paths[0][i+1:]
		}
		return "Give access to the " + name + " folder…"
	}
	return "Give access to " + strconv.Itoa(len(paths)) + " folders…"
}

// Size is how much a data folder holds, without what Migrate skips.
func Size(dir string) int64 {
	var n int64
	root := dir
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if skipped[rel] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// GB is a size as the switch's dialogs say it: "1.4 GB", "0.2 GB".
func GB(n int64) string {
	gb := float64(n) / (1 << 30)
	if gb < 0.1 && n > 0 {
		return "less than 0.1 GB"
	}
	return strconv.FormatFloat(gb, 'f', 1, 64) + " GB"
}

// Stages, in the order Switch goes through them; SwitchBack goes through
// them in reverse.
const (
	StageStop    = "stop"
	StageMake    = "make"
	StageMove    = "move"
	StageFolders = "folders"
	StageStart   = "start"
)

// Progress is what an elevated step reports to the tray as it goes.
type Progress struct {
	Stage    string   `json:"stage"`
	Done     []string `json:"done,omitempty"`
	Bytes    int64    `json:"bytes,omitempty"`
	Total    int64    `json:"total,omitempty"`
	Finished bool     `json:"finished,omitempty"`
	OK       bool     `json:"ok,omitempty"`
	// Message says what went wrong, for people; Reference names the step
	// and Windows' error for whoever reads the logs, and At is when, which
	// the tray words in the PC's own format (ReferenceLine).
	Message   string    `json:"message,omitempty"`
	Reference string    `json:"reference,omitempty"`
	At        time.Time `json:"at,omitzero"`
	Port      int       `json:"port,omitempty"`
	// RolledBack: everything went back as it was.
	RolledBack bool `json:"rolledBack,omitempty"`
	// Status is what the worker service's program answered with
	// (-service worker-control).
	Status *worker.Status `json:"status,omitempty"`
}

// ReferenceLine is the failure window's last line: the step and Windows'
// error, if any, and when, as the PC words a date and a time.
func (p Progress) ReferenceLine(when func(time.Time) string) string {
	parts := []string{}
	if p.Reference != "" {
		parts = append(parts, p.Reference)
	}
	if !p.At.IsZero() {
		parts = append(parts, when(p.At))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Reference: " + strings.Join(parts, " · ")
}

// DefaultDataDir is the machine's data folder for the service.
func DefaultDataDir() (string, error) {
	pd, err := programData()
	if err != nil {
		return "", err
	}
	return filepath.Join(pd, Name), nil
}

// Environment is what the service's process gets on top of the machine's
// environment: the same variables the tray app gives a server it starts.
func Environment(dataDir, bin string, port int) []string {
	return []string{
		"WATCHMYMEDIA_DATA_DIR=" + dataDir,
		"WATCHMYMEDIA_PORT=" + strconv.Itoa(port),
		"WATCHMYMEDIA_FFMPEG_PATH=" + filepath.Join(bin, "ffmpeg.exe"),
		"WATCHMYMEDIA_FFPROBE_PATH=" + filepath.Join(bin, "ffprobe.exe"),
		"WATCHMYMEDIA_INSTALL=windows-app",
	}
}

// skipped are what a per-user data folder holds that belongs to that
// install, not to the server: its playback scratch space, logs, the tray's
// own port and first-run markers, what the PC does and its worker's folder.
var skipped = map[string]bool{"transcode": true, "Logs": true, "processes": true, "tray-port": true, "setup-opened": true,
	"role.json": true, "Worker": true}

// Migrate copies a per-user server's data into the service's folder, which
// must not hold a server of its own: two databases are never merged, and an
// earlier service install's data is never overwritten. The source is left as
// it was, so going back to the per-user app loses nothing. Its server must
// be stopped first.
func Migrate(from, to string) error { return migrate(from, to, nil, nil) }

// skippedBack are what the service's data folder holds that a per-user
// server can't use: the sign-ins for shares are sealed for the service's
// account, and its port and drive map are its own.
var skippedBack = map[string]bool{"transcode": true, "Logs": true, "processes": true, "share-sign-ins": true, "service-port": true, "drive-map.json": true}

// MigrateBack copies the service's data into a per-user folder that holds
// no server, for switching back.
func MigrateBack(from, to string, copied func(int64)) error {
	return migrate(from, to, skippedBack, copied)
}

func migrate(from, to string, skip map[string]bool, copied func(int64)) error {
	if skip == nil {
		skip = skipped
	}
	if _, err := os.Stat(filepath.Join(from, dbFile)); err != nil {
		return fmt.Errorf("no server data in %s: %w", from, err)
	}
	if _, err := os.Stat(filepath.Join(to, dbFile)); err == nil {
		return fmt.Errorf("%s already holds a server's data: choose which to keep before switching", to)
	}
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skip[rel] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		n, err := copyFile(p, dst)
		if err == nil && copied != nil {
			copied(n)
		}
		return err
	})
}

// copyFile writes a new file, so it takes the destination folder's
// permissions rather than the per-user folder's.
func copyFile(src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if err != nil {
		out.Close()
		return n, err
	}
	return n, out.Close()
}
