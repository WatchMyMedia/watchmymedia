package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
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
	// Server is the server's address, such as http://192.168.1.10:27587
	// (WATCHMYMEDIA_WORKER_SERVER).
	Server string
	// Key is the key it joins with: a workers key the server was given
	// (WATCHMYMEDIA_WORKER_KEY), or what KeyFile holds; "" asks to join.
	Key string
	// KeyFile is where the key is kept, and where the worker writes the
	// key an admin's approval gives it (WATCHMYMEDIA_WORKER_KEY_FILE; key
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
	// Dir is the worker's own folder: each play's files while it converts,
	// and its last detection (WATCHMYMEDIA_WORKER_DIR; a folder in the
	// system's temporary folder when unset).
	Dir string
	// Max is how many plays it converts at once; 0, the default, takes
	// what its measured speed gives, as a server's limit does
	// (WATCHMYMEDIA_WORKER_MAX).
	Max int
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
		Server: strings.TrimRight(strings.TrimSpace(os.Getenv(EnvPrefix+"WORKER_SERVER")), "/"),
		Key:    os.Getenv(EnvPrefix + "WORKER_KEY"), Name: os.Getenv(EnvPrefix + "WORKER_NAME"), Dir: os.Getenv(EnvPrefix + "WORKER_DIR"),
		Health: DefaultWorkerHealth}
	w.KeyFile = os.Getenv(EnvPrefix + "WORKER_KEY_FILE")
	if w.KeyFile != "" && w.Key != "" {
		return Worker{}, fmt.Errorf("set %sWORKER_KEY or %sWORKER_KEY_FILE, not both", EnvPrefix, EnvPrefix)
	}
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
		w.Dir = filepath.Join(os.TempDir(), "watchmymedia-worker")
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

// CheckWorkerName refuses a name a worker can't go by: empty, longer than
// MaxWorkerName, with characters that don't print or a slash, "add" or
// "requests". A worker's page is at .../workers/<name> on the web, beside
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
