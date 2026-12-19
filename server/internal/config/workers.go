package config

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"watchmymedia/server/internal/hwdevice"
)

// WorkersConfig is transcoding workers: other machines on the local
// network that convert this server's plays. Key is what a worker presents
// to join; a server without one takes no workers and answers none of
// their requests.
type WorkersConfig struct {
	Key string `yaml:"key"`
	// Placement is which machine takes a play that converts its video:
	// workers_first, server_first or workers_only. Set here, it wins over
	// Settings, which then can't change it; empty leaves it to Settings
	// (WATCHMYMEDIA_WORKERS_PLACEMENT).
	Placement string `yaml:"placement"`
}

// Placements are the values workers.placement takes.
var Placements = []string{"workers_first", "server_first", "workers_only"}

// MinWorkersKey is the length, in characters, below which a workers key
// is refused: anyone on the network who guesses it gets the library's
// files.
const MinWorkersKey = 16

// MaxWorkerName is the longest name a worker goes by, in characters.
const MaxWorkerName = 64

func (c *WorkersConfig) finalize() error {
	c.Key = strings.TrimSpace(c.Key)
	if c.Key != "" && len([]rune(c.Key)) < MinWorkersKey {
		return fmt.Errorf("workers.key must be at least %d characters", MinWorkersKey)
	}
	c.Placement = strings.TrimSpace(c.Placement)
	if c.Placement != "" && !slices.Contains(Placements, c.Placement) {
		return fmt.Errorf("workers.placement %q must be %s", c.Placement, strings.Join(Placements, ", "))
	}
	return nil
}

// Worker is how `watchmymedia worker` runs: a machine that converts plays
// for a server. It comes from the environment only.
type Worker struct {
	// Server is the server's address, such as http://192.168.1.10:27587,
	// ServerID its ID, when given as <id>,<address>, and ServerKey its
	// public key, when given as <id>,<address>,<key>
	// (WATCHMYMEDIA_WORKER_SERVER): the worker asks that server and no
	// other, finds it again by its ID when the address stops answering,
	// and with the key, trusts no other server at the address even before
	// its first ask.
	Server, ServerID, ServerKey string
	// Key is the key it joins with: a workers key the server was given
	// (WATCHMYMEDIA_WORKER_KEY, which wins, and which is taken out of the
	// environment once read, so no ffmpeg it starts has it), or one read
	// from a descriptor an app passes (WATCHMYMEDIA_WORKER_KEY_FD, ReadKeyFD;
	// not with the other), or what KeyFile holds: the machine's own key;
	// "" asks to join.
	Key string
	// KeyFile is where the machine's own key is kept, which the worker
	// makes when it first asks to join (WATCHMYMEDIA_WORKER_KEY_FILE; key
	// in the worker's folder when unset). One that doesn't exist yet means
	// no key yet.
	KeyFile string
	// Install is how the worker was installed, which the server's admin
	// sees: WATCHMYMEDIA_WORKER_INSTALL, else the server's own
	// WATCHMYMEDIA_INSTALL; archive when neither says.
	Install string
	// Name is what the server calls the worker (WATCHMYMEDIA_WORKER_NAME;
	// the host's name when unset).
	Name string
	// Dir is the worker's own folder: its key, the server it follows, each
	// play's files while it converts, and its last detection
	// (WATCHMYMEDIA_WORKER_DIR; DefaultWorkerDir when unset). It lasts:
	// losing it loses the approval.
	Dir string
	// Max is how many plays it converts at once; 0, the default, takes
	// what its measured speed gives, as a server's limit does
	// (WATCHMYMEDIA_WORKER_MAX).
	Max int
	// RunAs is owner for a Mac's worker run as a launch daemon before
	// anyone logs in (WATCHMYMEDIA_WORKER_RUN_AS): root keeps Dir, which an
	// administrator's app claims, and the worker runs as them in Dir's
	// data folder. "" otherwise; a Mac's worker never runs as root.
	RunAs string
	// Health is the loopback address the worker says whether it has joined
	// on, at /api/health, for a container's health check; "" answers none
	// (WATCHMYMEDIA_WORKER_HEALTH: an address, or off).
	Health string
	// FFmpeg, HWAccel and HWDevice are what the worker converts with, from
	// the server's own variables (WATCHMYMEDIA_FFMPEG_PATH,
	// WATCHMYMEDIA_TRANSCODE_HWACCEL, WATCHMYMEDIA_TRANSCODE_DEVICE).
	FFmpeg   string
	HWAccel  string
	HWDevice *int
	// Paths are where the server's library folders are on the worker, when
	// not at the same paths: the worker reads a play's file itself where it
	// has it (WATCHMYMEDIA_WORKER_PATHS: server=worker pairs, comma
	// separated, such as /mnt/media=/media).
	Paths []PathMap
	Log   LogConfig
}

// PathMap is a folder on the server (Server) and where the same folder is
// on a worker (Worker).
type PathMap struct {
	Server, Worker string
}

// ParsePathMaps reads server=worker pairs, comma separated. Each path is
// absolute, as the server and the worker see it.
func ParsePathMaps(v string) ([]PathMap, error) {
	var out []PathMap
	for pair := range strings.SplitSeq(v, ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		server, worker, ok := strings.Cut(pair, "=")
		server, worker = strings.TrimSpace(server), strings.TrimSpace(worker)
		if !ok || !absolute(server) || !absolute(worker) {
			return nil, fmt.Errorf("%q is not a server=worker pair of absolute paths, such as /mnt/media=/media", pair)
		}
		out = append(out, PathMap{Server: server, Worker: worker})
	}
	return out, nil
}

// absolute reports whether p is an absolute path on any system: a server
// and its workers may be on different ones.
func absolute(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) || (len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/'))
}

// DefaultWorkerHealth is where a worker answers health checks: the port a
// server's image checks.
const DefaultWorkerHealth = "127.0.0.1:27587"

// LoadWorker reads the worker's configuration from the environment.
func LoadWorker() (Worker, error) {
	base := Default()
	if err := applyEnv(&base); err != nil {
		return Worker{}, err
	}
	w := Worker{FFmpeg: ResolveTool(base.FFmpeg.FFmpeg), HWAccel: base.Transcode.HWAccel, HWDevice: base.Transcode.HWDevice, Log: base.Log,
		Key: os.Getenv(EnvPrefix + "WORKER_KEY"), Name: os.Getenv(EnvPrefix + "WORKER_NAME"), Dir: os.Getenv(EnvPrefix + "WORKER_DIR"),
		Health: DefaultWorkerHealth}
	// The key is read once: ffmpeg, and anything else the worker starts,
	// never has it.
	_ = os.Unsetenv(EnvPrefix + "WORKER_KEY")
	if v, ok := os.LookupEnv(EnvPrefix + "WORKER_KEY_FD"); ok {
		_ = os.Unsetenv(EnvPrefix + "WORKER_KEY_FD")
		if strings.TrimSpace(w.Key) != "" {
			return Worker{}, fmt.Errorf("set %sWORKER_KEY or %sWORKER_KEY_FD, not both", EnvPrefix, EnvPrefix)
		}
		key, err := ReadKeyFD(v)
		if err != nil {
			return Worker{}, fmt.Errorf("%sWORKER_KEY_FD: %w", EnvPrefix, err)
		}
		w.Key = key
	}
	if v, ok := os.LookupEnv(EnvPrefix + "WORKER_KEY_STDIN"); ok {
		_ = os.Unsetenv(EnvPrefix + "WORKER_KEY_STDIN")
		if strings.TrimSpace(v) == "1" {
			if strings.TrimSpace(w.Key) != "" {
				return Worker{}, fmt.Errorf("set one of %sWORKER_KEY, %sWORKER_KEY_FD and %sWORKER_KEY_STDIN", EnvPrefix, EnvPrefix, EnvPrefix)
			}
			key, err := ReadKeyLine(os.Stdin)
			if err != nil {
				return Worker{}, fmt.Errorf("%sWORKER_KEY_STDIN: %w", EnvPrefix, err)
			}
			w.Key = key
		}
	}
	w.ServerID, w.Server, w.ServerKey = ParseWorkerServer(os.Getenv(EnvPrefix + "WORKER_SERVER"))
	w.KeyFile = os.Getenv(EnvPrefix + "WORKER_KEY_FILE")
	w.RunAs = strings.TrimSpace(os.Getenv(EnvPrefix + "WORKER_RUN_AS"))
	w.Install = strings.TrimSpace(os.Getenv(EnvPrefix + "WORKER_INSTALL"))
	if w.Install == "" {
		w.Install = strings.TrimSpace(os.Getenv(EnvPrefix + "INSTALL"))
	}
	if w.Install == "" || w.Install == "binary" {
		w.Install = "archive"
	}
	if v, ok := os.LookupEnv(EnvPrefix + "WORKER_MAX"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 0 {
			return Worker{}, fmt.Errorf("%sWORKER_MAX %q must be a number, 0 or more", EnvPrefix, v)
		}
		w.Max = n
	}
	if v := os.Getenv(EnvPrefix + "WORKER_PATHS"); v != "" {
		var err error
		if w.Paths, err = ParsePathMaps(v); err != nil {
			return Worker{}, fmt.Errorf("%sWORKER_PATHS: %w", EnvPrefix, err)
		}
	}
	if v, ok := os.LookupEnv(EnvPrefix + "WORKER_HEALTH"); ok {
		w.Health = strings.TrimSpace(v)
		if strings.EqualFold(w.Health, "off") {
			w.Health = ""
		}
	}
	if w.Name = strings.TrimSpace(w.Name); w.Name == "" {
		host, err := os.Hostname()
		if err != nil {
			return Worker{}, fmt.Errorf("%sWORKER_NAME is not set, and the host has no name: %w", EnvPrefix, err)
		}
		w.Name = host
	}
	if w.Dir == "" {
		w.Dir = DefaultWorkerDir(w.Install)
	}
	var err error
	if w.Dir, err = filepath.Abs(w.Dir); err != nil {
		return Worker{}, err
	}
	if w.KeyFile == "" {
		w.KeyFile = filepath.Join(w.Dir, "key")
	}
	if w.KeyFile, err = filepath.Abs(w.KeyFile); err != nil {
		return Worker{}, err
	}
	if w.Key == "" {
		// The operator's own file, named in the worker's environment, or
		// the one the worker wrote when an admin approved it.
		b, err := os.ReadFile(w.KeyFile) //nolint:gosec // G703: not request input
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return Worker{}, fmt.Errorf("%sWORKER_KEY_FILE: %w", EnvPrefix, err)
		default:
			w.Key = string(b)
		}
	}
	w.Key = strings.TrimSpace(w.Key)
	return w, w.check()
}

// maxKeyFD is the most ReadKeyFD reads: a key is a few dozen bytes.
const maxKeyFD = 4 << 10

// ReadKeyFD reads the worker's key from the descriptor v names
// (WATCHMYMEDIA_WORKER_KEY_FD): an inherited one, 3 or more, or on Windows
// an inheritable handle's value, read to its end and closed. An app hands
// the key over this way because a process's environment can be read by
// others of the same user (`ps eww` on a Mac) even after it unsets it.
func ReadKeyFD(v string) (string, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
	if err != nil || n < 3 {
		return "", fmt.Errorf("%q is not a descriptor the worker inherited (3 or more)", v)
	}
	f := os.NewFile(uintptr(n), "worker key")
	if f == nil {
		return "", fmt.Errorf("%q is not an open descriptor", v)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxKeyFD+1))
	switch {
	case err != nil:
		return "", fmt.Errorf("reading the key: %w", err)
	case len(b) > maxKeyFD:
		return "", fmt.Errorf("more than %d bytes: not a key", maxKeyFD)
	}
	key := strings.TrimSpace(string(b))
	if key == "" {
		return "", errors.New("it gave no key")
	}
	return key, nil
}

// ReadKeyLine reads the worker's key as the first line of r, its standard
// input (WATCHMYMEDIA_WORKER_KEY_STDIN=1), for an app that can hand its
// child no descriptor but the standard three (Foundation's Process). It
// reads a byte at a time and stops at the line's end, so what follows is
// left for the worker, which an app may keep open to stop it by closing
// (WATCHMYMEDIA_EXIT_ON_STDIN_EOF). An empty line is no key: the worker
// takes its key file's, or asks to join.
func ReadKeyLine(r io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for len(line) <= maxKeyFD {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return strings.TrimSpace(string(line)), nil
			}
			line = append(line, b[0])
		}
		if errors.Is(err, io.EOF) {
			return strings.TrimSpace(string(line)), nil
		}
		if err != nil {
			return "", fmt.Errorf("reading the key: %w", err)
		}
	}
	return "", fmt.Errorf("more than %d bytes: not a key", maxKeyFD)
}

// ParseWorkerServer reads WATCHMYMEDIA_WORKER_SERVER: the server's address,
// its ID and address as <id>,<address>, or those and its public key as
// <id>,<address>,<key>, as the lines a server gives name it.
func ParseWorkerServer(v string) (id, address, key string) {
	parts := strings.Split(strings.TrimSpace(v), ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	switch len(parts) {
	case 1:
		address = parts[0]
	case 2:
		id, address = parts[0], parts[1]
	default:
		// A third field is the key, and nothing else: an empty one, or one
		// with more after it, is kept whole for check to refuse.
		id, address, key = parts[0], parts[1], strings.Join(parts[2:], ",")
		if key == "" {
			key = ","
		}
	}
	return id, strings.TrimRight(address, "/"), key
}

// workerServerKey is a server's public key as a worker's server line
// gives it: an Ed25519 key in unpadded base64url.
var workerServerKey = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// DefaultWorkerDir is the worker's folder when none is given: one that
// lasts, since it holds the machine's key, never a temporary one. In a
// container, the volume the image mounts at /data.
func DefaultWorkerDir(install string) string {
	home, _ := os.UserHomeDir()
	switch {
	case install == "docker":
		return "/data"
	case runtime.GOOS == "darwin":
		return filepath.Join(home, "Library", "Application Support", "WatchMyMedia Worker")
	case runtime.GOOS == "windows":
		return filepath.Join(cmp.Or(os.Getenv("ProgramData"), `C:\ProgramData`), "WatchMyMedia Worker")
	case os.Geteuid() == 0:
		return "/var/lib/watchmymedia-worker"
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "watchmymedia-worker")
}

// CheckWorkerServer refuses an address for a worker's server that isn't
// a server's address, such as http://192.168.1.10:27587.
func CheckWorkerServer(addr string) error {
	if u, err := url.Parse(addr); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" {
		return fmt.Errorf("%q must be the server's address, such as http://192.168.1.10:27587", addr)
	}
	return nil
}

func (w Worker) check() error {
	if w.Server != "" {
		if err := CheckWorkerServer(w.Server); err != nil {
			return fmt.Errorf("%sWORKER_SERVER %w", EnvPrefix, err)
		}
	}
	if w.RunAs != "" && (w.RunAs != "owner" || runtime.GOOS != "darwin") {
		return fmt.Errorf("%sWORKER_RUN_AS %q: only owner, for a Mac's worker run before anyone logs in", EnvPrefix, w.RunAs)
	}
	if w.ServerID != "" && (w.Server == "" || strings.ContainsFunc(w.ServerID, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })) {
		return fmt.Errorf("%sWORKER_SERVER %q must be the server's address, or its ID and address as <id>,<address>", EnvPrefix, w.ServerID+","+w.Server)
	}
	if w.ServerKey != "" && (w.ServerID == "" || !workerServerKey.MatchString(w.ServerKey)) {
		return fmt.Errorf("%sWORKER_SERVER: %q is not a server's key: give the line the server's Transcoding page shows, <id>,<address>,<key>", EnvPrefix, w.ServerKey)
	}
	if err := CheckWorkerName(w.Name); err != nil {
		return fmt.Errorf("%sWORKER_NAME: %w", EnvPrefix, err)
	}
	if w.Health != "" {
		host, _, err := net.SplitHostPort(w.Health)
		if a, perr := netip.ParseAddr(host); err != nil || perr != nil || !a.IsLoopback() {
			return fmt.Errorf("%sWORKER_HEALTH %q must be a loopback address and port, such as %s, or off", EnvPrefix, w.Health, DefaultWorkerHealth)
		}
	}
	if !hwdevice.Known(w.HWAccel) {
		return fmt.Errorf("%sTRANSCODE_HWACCEL %q must be %s", EnvPrefix, w.HWAccel, hwdevice.BackendList())
	}
	if err := hwdevice.Validate(w.HWAccel, w.HWDevice); err != nil {
		return fmt.Errorf("%sTRANSCODE_DEVICE: %w", EnvPrefix, err)
	}
	return nil
}

// ErrWorkerNameDots is a worker's name of dots alone, which a path in a
// URL reads as the folder it is in or the one above (. and ..).
var ErrWorkerNameDots = errors.New("a worker's name can't be dots alone")

// CheckWorkerName refuses a name a worker can't go by: empty, longer than
// MaxWorkerName, with characters that don't print or a slash, dots alone
// (ErrWorkerNameDots), "add" or "requests". A worker's page is at .../workers/<name> on the web, beside
// the flow that adds one at .../workers/add, and its admin routes at
// /api/settings/workers/<name>, beside the machines asking to join at
// /api/settings/workers/requests.
func CheckWorkerName(name string) error {
	if name == "" || len([]rune(name)) > MaxWorkerName {
		return fmt.Errorf("a worker's name is 1 to %d characters", MaxWorkerName)
	}
	if strings.EqualFold(name, "add") || strings.EqualFold(name, "requests") {
		return fmt.Errorf("a worker can't be named %q", name)
	}
	if strings.Trim(name, ".") == "" {
		return ErrWorkerNameDots
	}
	for _, r := range name {
		if !unicode.IsPrint(r) {
			return errors.New("a worker's name has a character that doesn't print")
		}
		if r == '/' || r == '\\' {
			return errors.New("a worker's name has a slash")
		}
	}
	return nil
}
