package workers

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/workers/floor"
)

// The worker's identity, kept in its folder: its machine ID (machineFile),
// made once; its own key (the key file, ClientConfig.KeyFile), made when it
// first asks to join; and the server it follows (serverFile), with the
// server's public key, pinned the first time the server answered, and
// whether the server approved this machine.

const (
	// machineFile holds the machine's ID: 32 hex digits, made once.
	machineFile = "machine-id"
	// updateFile holds {version} while the server runs another version
	// than the worker's: the app, the Windows task or the Linux unit that
	// keeps the worker installs that version.
	updateFile = "update.json"
)

// ErrServerChanged is a server that no longer knows this machine, which it
// joined before, or that answers with another key than the one pinned: a
// server reinstalled, or restored from before the approval, or another
// machine posing as it. The worker waits until told to ask again.
var ErrServerChanged = errors.New("the server no longer knows this machine, or isn't the one it joined")

// savedServer is serverFile: the server, its public key and whether it
// approved this machine.
type savedServer struct {
	ServerRef
	PublicKey string `json:"publicKey,omitempty"`
	Approved  bool   `json:"approved,omitempty"`
}

// machineID is the machine's ID from dir, made and kept there the first
// time; one for this run alone without a folder, or when it can't be kept.
func machineID(dir string) string {
	if id := readMachineID(dir); id != "" {
		return id
	}
	return newMachineID(dir)
}

// readMachineID is the machine's ID kept in dir, "" when there is none. It
// is made only when the machine asks to join: a worker that waits for its
// app makes nothing, and the app may copy one in first.
func readMachineID(dir string) string {
	if dir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, machineFile)) //nolint:gosec // G304: the worker's own folder
	if id := strings.TrimSpace(string(b)); err == nil && len(id) == 32 && cleanMachineID(id) == id {
		return id
	}
	return ""
}

// newMachineID makes the machine a new ID, kept in dir as its key is. It
// outlasts leaving and changing servers, so a machine that asks again gets
// its name back; only asking as a new machine replaces it.
func newMachineID(dir string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	if dir != "" {
		_ = writeFile(filepath.Join(dir, machineFile), id, false)
	}
	return id
}

// askingMachine is the machine's ID, made now when it has none: it asks
// with it.
func (c *Client) askingMachine() string {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if c.machine == "" {
		c.machine = machineID(c.cfg.Dir)
	}
	return c.machine
}

// keepAwakeFile, in the worker's folder, says the machine stays awake
// while idle on power (ClientConfig.KeepAwake).
const keepAwakeFile = "keep-awake"

func loadKeepAwake(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, keepAwakeFile))
	return dir != "" && err == nil
}

func saveKeepAwake(dir string, on bool, log *slog.Logger) {
	if dir == "" {
		return
	}
	path := filepath.Join(dir, keepAwakeFile)
	var err error
	if on {
		err = writeFile(path, "on", true)
	} else if err = os.Remove(path); errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		log.Warn("worker can't keep its keep-awake setting", "err", err)
	}
}

// loadServer is the server the worker followed last time, as serverFile
// keeps it.
func loadServer(dir string) savedServer {
	if dir == "" {
		return savedServer{}
	}
	b, err := os.ReadFile(filepath.Join(dir, serverFile)) //nolint:gosec // G304: the worker's own folder
	if err != nil {
		return savedServer{}
	}
	var s savedServer
	if json.Unmarshal(b, &s) != nil || config.CheckWorkerServer(s.Address) != nil {
		return savedServer{}
	}
	s.Version = ""
	if _, err := decodeKey(s.PublicKey); err != nil {
		s.PublicKey, s.Approved = "", false
	}
	return s
}

// saveServerLocked keeps the server the worker follows, its pinned key and
// whether it approved the machine, for the next run. Under stMu.
func (c *Client) saveServerLocked() {
	if c.cfg.Dir == "" {
		return
	}
	s := savedServer{ServerRef: c.server, Approved: c.approved}
	s.Version = ""
	if c.pin != nil {
		s.PublicKey = encodeKey(c.pin)
	}
	b, _ := json.Marshal(s)
	// Not a secret: the apps read which server it follows, and Windows'
	// tray does as anyone signed in.
	if err := writeFile(filepath.Join(c.cfg.Dir, serverFile), string(b), true); err != nil {
		c.log.Warn("worker can't keep which server it follows", "err", err)
	}
}

// takeKeyLocked takes key, the text of the worker's key: its own, or a
// shared one. Under stMu.
func (c *Client) takeKeyLocked(key string) {
	key = strings.TrimSpace(key)
	c.own, c.shared = nil, ""
	if own, ok := ParseOwnKey(key); ok {
		c.own = own
	} else {
		c.shared = key
	}
	c.keyText = key
}

// hasKey reports whether the worker has a key to join with, its own or a
// shared one.
func (c *Client) hasKey() bool {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.keyText != ""
}

// sharedKey is the shared key the worker joins with, "" when it has its
// own or none.
func (c *Client) sharedKey() string {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.shared
}

// isApproved reports whether the server approved this machine's own key,
// or the worker joins with a shared key, which needs no approval.
func (c *Client) isApproved() bool {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.shared != "" || (c.own != nil && c.approved)
}

// makeOwnKey makes the machine's own key, before it asks to join, and keeps
// it in the key file, so a worker that starts again while it waits for an
// admin still has it.
func (c *Client) makeOwnKey() {
	text, _ := NewOwnKey()
	c.stMu.Lock()
	c.takeKeyLocked(text)
	c.approved = false
	c.stMu.Unlock()
	if c.cfg.KeyFile != "" {
		if err := writeSecret(c.cfg.KeyFile, text); err != nil {
			c.log.Error("worker's key not kept: it asks again when it starts again", "file", c.cfg.KeyFile, "err", err)
		}
	}
}

// forgetKey forgets the worker's own key, and the file it kept it in,
// unless the file holds another key since. A shared key, which the
// worker's configuration gives, is kept.
func (c *Client) forgetKey() {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	c.forgetKeyLocked()
}

// forgetKeyLocked is forgetKey, under stMu.
func (c *Client) forgetKeyLocked() {
	text := ""
	if c.own != nil {
		text = c.keyText
		c.own, c.keyText = nil, ""
	}
	c.approved = false
	if c.cfg.KeyFile == "" || text == "" {
		return
	}
	if b, err := os.ReadFile(c.cfg.KeyFile); err == nil && strings.TrimSpace(string(b)) == text {
		_ = os.Remove(c.cfg.KeyFile)
	}
}

// forgetServerLocked forgets the server the worker follows, with its
// pinned key. Under stMu.
func (c *Client) forgetServerLocked() {
	c.server, c.fixed, c.pin, c.approved = ServerRef{}, false, nil, false
	// What the server said it runs was its own.
	c.proven, c.offered = "", ""
	c.writeUpdateLocked("")
	if c.cfg.Dir != "" {
		_ = os.Remove(filepath.Join(c.cfg.Dir, serverFile))
	}
}

// reload reads the key file, machineFile and serverFile again, as another program (the
// Mac app, handing its worker to the one that runs before login) may have
// written them, unless the worker's configuration gives a key.
func (c *Client) reload() {
	saved := loadServer(c.cfg.Dir)
	machine := readMachineID(c.cfg.Dir)
	var key string
	if c.cfg.KeyFile != "" && strings.TrimSpace(c.cfg.Key) == "" {
		b, err := os.ReadFile(c.cfg.KeyFile)
		switch {
		case err == nil:
			key = string(b)
		case !errors.Is(err, fs.ErrNotExist):
			c.log.Warn("worker can't read its key file", "file", c.cfg.KeyFile, "err", err)
			return
		}
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if strings.TrimSpace(c.cfg.Key) == "" {
		c.takeKeyLocked(key)
	}
	if machine != "" {
		c.machine = machine
	}
	if saved.Address != "" && !c.fixed {
		c.server = saved.ServerRef
	}
	if saved.Address != "" && (saved.ID == c.server.ID || saved.Address == c.server.Address) {
		c.pin, _ = decodeKey(saved.PublicKey)
		c.approved = saved.Approved
	}
	c.bumpLocked()
}

// pinLocked checks the server's public key against the one pinned, and
// pins it when none is. Another key is ErrServerChanged, whatever key the
// worker joins with: the server keeps only a shared key's public half, so
// no hello shows it knows the key, and a machine at the server's address
// could otherwise take its place. Leaving forgets the pin, which is how a
// worker follows a server set up again. Under stMu.
func (c *Client) pinLocked(server ed25519.PublicKey) error {
	switch {
	case c.pin == nil:
		c.pin = server
		c.saveServerLocked()
	case bytes.Equal(c.pin, server):
		c.candidate, c.askingAnew = nil, false
	case c.candidate != nil && bytes.Equal(c.candidate, server):
		// The server it asked anew approved it: it follows that one now.
		c.log.Info("worker follows the server that approved it anew, in place of the one it followed")
		c.pin, c.candidate, c.askingAnew = server, nil, false
		c.saveServerLocked()
	default:
		return ErrServerChanged
	}
	return nil
}

// noteVersionLocked keeps the server's version as the server says it, for
// the status: from its announcement, its answers and its orders, none of
// which is signed. What the worker updates to comes only from a version a
// verified hello signed (provedVersionLocked), or in setup from the answer
// of the server the person chose (offeredVersionLocked).
func (c *Client) noteVersionLocked(v string) {
	if v = floor.Bare(v); v != "" && v != c.server.Version {
		c.server.Version = v
	}
}

// UpdateFloor is the oldest version a worker moves to (floor.Version). A
// server before it, or anything at its address that says so, gets
// ErrVersion and no update.
const UpdateFloor = floor.Version

// provedVersionLocked keeps the server's version as a verified hello from
// the server the worker pinned signed it: the version the worker updates
// to, while it differs from its own, older or newer, at UpdateFloor or
// later. The updater that reads updateFile runs as root or SYSTEM, so
// nothing a server says unsigned decides it once the worker has a key:
// anyone at the server's address could otherwise have it install an old
// release.
func (c *Client) provedVersionLocked(v string) {
	v = floor.Bare(v)
	c.noteVersionLocked(v)
	if v == "" {
		return
	}
	if v != c.proven && v != c.cfg.Version {
		switch {
		case !floor.Release(v):
			c.log.Warn("worker won't update to its server's version: not a release's", "version", v)
		case !floor.Reached(v):
			c.log.Warn("worker won't update to its server's version: workers before it don't join by approval; update the server", "version", v, "floor", UpdateFloor)
		}
	}
	c.proven = v
	c.syncUpdateLocked()
}

// offeredVersionLocked keeps the version the server said, unsigned, in
// refusing to let the machine ask for another version than its own. It is
// what the worker updates to only in setup (updateToLocked): while it has
// no key, for a server the person chose on the control address, as a new
// app has to match its server before it can ask.
func (c *Client) offeredVersionLocked(v string) {
	v = floor.Bare(v)
	c.noteVersionLocked(v)
	if v == "" {
		return
	}
	c.offered = v
	c.syncUpdateLocked()
}

// updateToLocked is the version the worker updates to, "" for none, and
// whether it knows: a verified hello's, or in setup the chosen server's
// answer's, while it isn't the worker's own and is a release at
// UpdateFloor or later.
func (c *Client) updateToLocked() (v string, known bool) {
	v = c.proven
	if v == "" && c.chosen && c.shared == "" && !c.approved {
		v = c.offered
	}
	if v == "" {
		return "", false
	}
	if v == c.cfg.Version || !floor.Reached(v) {
		return "", true
	}
	return v, true
}

// syncUpdateLocked writes updateFile with the version the worker updates
// to, or removes it when there is none or updating automatically is off,
// and tells WantUpdate. Until the worker knows, it leaves the file as it
// was.
func (c *Client) syncUpdateLocked() {
	v, known := c.updateToLocked()
	if !c.autoUpdate {
		v, known = "", true
	}
	if known {
		c.writeUpdateLocked(v)
	}
}

// writeUpdateLocked makes v the version updateFile names, removing it for
// "", and tells WantUpdate when that changes.
func (c *Client) writeUpdateLocked(v string) {
	if v == c.wrote {
		return
	}
	if c.cfg.Dir != "" {
		path := filepath.Join(c.cfg.Dir, updateFile)
		if v == "" {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				c.log.Warn("worker can't take back the version to update to", "err", err)
				return
			}
		} else {
			b, _ := json.Marshal(Update{Version: v})
			if err := writeFile(path, string(b), true); err != nil {
				c.log.Warn("worker can't say which version to update to", "err", err)
				return
			}
		}
	}
	c.wrote = v
	if c.cfg.WantUpdate != nil {
		c.cfg.WantUpdate(v)
	}
}

// updateError is the form of an update's error code.
var updateError = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)

// SetUpdateState is how installing version goes, as what installs it says
// (the Mac's launch daemon over its pipe, or the updater an app starts on
// the control address): the status's update shows it while it names that
// version. An empty state clears it. An error code, in its short form, a
// detail in the same form, which needs the code, and when to try again go
// with failed alone.
func (c *Client) SetUpdateState(version string, state UpdateState, code, detail string, retryAt *time.Time) error {
	version = floor.Bare(version)
	switch {
	case state == "":
		version, code, detail, retryAt = "", "", "", nil
	case !slices.Contains(UpdateStates, state):
		return fmt.Errorf("%w: an update's state is one of %v, not %q", ErrSetting, UpdateStates, state)
	case !floor.Release(version):
		return fmt.Errorf("%w: %q is not a release's version", ErrSetting, version)
	case state != UpdateFailed && (code != "" || detail != "" || retryAt != nil):
		return fmt.Errorf("%w: an error, its detail and a time to try again go with failed alone", ErrSetting)
	case code != "" && !updateError.MatchString(code):
		return fmt.Errorf("%w: an update's error is a short code, not %q", ErrSetting, code)
	case detail != "" && (code == "" || !updateError.MatchString(detail)):
		return fmt.Errorf("%w: an update's detail is a short code beside its error, not %q", ErrSetting, detail)
	}
	if retryAt != nil {
		at := retryAt.UTC()
		retryAt = &at
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	u := &c.updating
	if u.version == version && u.state == state && u.err == code && u.detail == detail && (u.retryAt == nil) == (retryAt == nil) && (retryAt == nil || u.retryAt.Equal(*retryAt)) {
		return nil
	}
	u.version, u.state, u.err, u.detail, u.retryAt = version, state, code, detail, retryAt
	c.bumpLocked()
	return nil
}

// Hold, while on, has the status's update say how installing goes as
// SetUpdateState last said, whatever version updateFile names, none
// included. It is for a program that neither joins nor converts, but
// answers its control address so that the app says why: on a Mac, the app
// an update put in place failed its check and the old one can't be put
// back yet (failed, not_signed, put_back, tried again at RetryAt).
func (c *Client) Hold(on bool) {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if c.held != on {
		c.held = on
		c.bumpLocked()
	}
}

// WantedUpdate is the version the worker last said to update to, "" for
// none: what WantUpdate was last told, or what updateFile named as it
// started.
func (c *Client) WantedUpdate() string {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.wrote
}

// loadUpdate is the version updateFile names, "" for none.
func loadUpdate(dir string) string {
	if dir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, updateFile)) //nolint:gosec // G304: the worker's own folder
	var u Update
	if err != nil || json.Unmarshal(b, &u) != nil {
		return ""
	}
	return u.Version
}

// noAutoUpdateFile, in the worker's folder, turns updating automatically
// off (ControlStatus.AutoUpdate): no updateFile is written while it is
// there.
const noAutoUpdateFile = "no-auto-update"

func loadAutoUpdate(dir string) bool {
	if dir == "" {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, noAutoUpdateFile))
	return err != nil
}

func saveAutoUpdate(dir string, on bool, log *slog.Logger) {
	if dir == "" {
		return
	}
	path := filepath.Join(dir, noAutoUpdateFile)
	var err error
	if !on {
		err = writeFile(path, "off", true)
	} else if err = os.Remove(path); errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		log.Warn("worker can't keep its automatic updates setting", "err", err)
	}
}

// sharedHash is the hash a shared key's proofs are keyed with.
func sharedHash(key string) [sha256.Size]byte { return keyHash(key) }
