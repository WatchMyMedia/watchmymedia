// Package shares signs the server in to network shares when it runs as a
// Windows service. A service runs under an account of its own
// (NT SERVICE\WatchMyMedia), which a NAS on a home network doesn't know, and
// it can't see the drive letters someone mapped in their own account. So a
// share is added by its \\computer\share path, and the server keeps one
// sign-in per computer, a name and a password that computer knows, used for
// every share on it.
//
// Each sign-in is connected without a drive letter (WNetAddConnection2 with
// no local name, as "net use \\host\share" does) before the share is
// scanned, again when a scan finds it gone (the NAS rebooted), and dropped
// before a new one for the same computer is tried: Windows holds one user
// per computer in a logon session and refuses a second (error 1219).
//
// The password is kept in the data folder's share-sign-ins folder, readable
// by the server's account alone and encrypted by Windows for that account
// (DPAPI). It is never in the database, a backup, a reply or a log line. On
// other systems, and when the server isn't a service, there are no
// sign-ins: the account the server runs as reaches shares as it can.
package shares

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Dir is the sign-ins' folder under the data folder.
const Dir = "share-sign-ins"

const file = "sign-ins.json"

// Secret is a password. It never prints.
type Secret struct{ value string }

// NewSecret wraps a password as it was typed: spaces count.
func NewSecret(password string) Secret { return Secret{value: password} }

// Reveal is the password itself, for Windows' sign-in call.
func (s Secret) Reveal() string { return s.value }

// Empty reports whether there is no password.
func (s Secret) Empty() bool { return s.value == "" }

const redacted = "[redacted]"

func (Secret) String() string                 { return redacted }
func (Secret) GoString() string               { return "shares.Secret{redacted}" }
func (Secret) LogValue() slog.Value           { return slog.StringValue(redacted) }
func (Secret) MarshalText() ([]byte, error)   { return []byte(redacted), nil }
func (Secret) MarshalJSON() ([]byte, error)   { return []byte(`"` + redacted + `"`), nil }
func (Secret) MarshalBinary() ([]byte, error) { return []byte(redacted), nil }

// SignIn is a computer the server signs in to, and as whom.
type SignIn struct {
	Host string `json:"host"`
	User string `json:"user"`
}

// Kind is why a share couldn't be reached.
type Kind string

const (
	// KindSignIn: the computer refused the server's own account; it needs a
	// sign-in.
	KindSignIn Kind = "sign-in"
	// KindRefused: the computer refused the stored sign-in's name or password.
	KindRefused Kind = "refused"
	// KindOffline: the computer didn't answer.
	KindOffline Kind = "offline"
	// KindNoShare: the computer answered, and has no share of that name.
	KindNoShare Kind = "no-share"
	// KindConflict: Windows is signed in to the computer as another user.
	KindConflict Kind = "conflict"
	// KindOther: anything else; the error says what.
	KindOther Kind = "other"
)

// Error is a share that couldn't be reached, worded for people: the scan
// keeps it as the folder's last error, and the web reads its Kind.
type Error struct {
	Kind  Kind
	Host  string
	Share string
	User  string
	Err   error
}

// Error names the computer as Windows writes one, which the lines kept of
// the log know to leave out (logline.Clean), and never the user.
func (e *Error) Error() string {
	computer := `\\` + e.Host
	switch e.Kind {
	case KindSignIn:
		return computer + " didn't let the server in"
	case KindRefused:
		return computer + " refused the server's password"
	case KindOffline:
		return computer + " didn't answer"
	case KindNoShare:
		return computer + " has no share named " + e.Share
	case KindConflict:
		return "Windows is already signed in to " + computer + " as another user"
	}
	if e.Err != nil {
		return computer + ": " + e.Err.Error()
	}
	return computer + " couldn't be reached"
}

func (e *Error) Unwrap() error { return e.Err }

// Split takes a \\host\share path apart. ok is false for anything else, a
// \\?\ or \\.\ device path included.
func Split(path string) (host, share string, ok bool) {
	p := strings.ReplaceAll(path, "/", `\`)
	if !strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) {
		return "", "", false
	}
	parts := strings.SplitN(p[2:], `\`, 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// DriveLetter is the X: a path starts with, or "".
func DriveLetter(path string) string {
	if len(path) >= 2 && path[1] == ':' && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) {
		return strings.ToUpper(path[:1]) + ":"
	}
	return ""
}

// The Windows errors a sign-in or a read of a share gives, by number, so
// they can be told apart on every system the tests run on.
const (
	errAccessDenied        = 5
	errNetPathNotFound     = 53 // ERROR_BAD_NETPATH
	errRemNotList          = 51
	errUnexpectedNetwork   = 59
	errNetNameDeleted      = 64
	errBadNetName          = 67
	errInvalidPassword     = 86
	errSemTimeout          = 121
	errNoNetOrBadPath      = 1203
	errSessionConflict     = 1219
	errNoNetwork           = 1222
	errNetworkUnreachable  = 1231
	errHostUnreachable     = 1232
	errNotAuthenticated    = 1244
	errLogonFailure        = 1326
	errAccountRestriction  = 1327
	errInvalidLogonHours   = 1328
	errPasswordExpired     = 1330
	errAccountDisabled     = 1331
	errPasswordMustChange  = 1907
	errAccountLockedOut    = 1909
	errDeviceRemembered    = 1202
	errAlreadyAssigned     = 85
	errConnectionUnavail   = 1201
	errNetworkAccessDenied = 65
)

// kindOf sorts an error from a sign-in or a read of a share. signedIn is
// whether the server tried a stored sign-in, which turns a refusal into a
// wrong name or password rather than a missing sign-in.
func kindOf(err error, signedIn bool) Kind {
	var n syscall.Errno
	if !errors.As(err, &n) {
		if errors.Is(err, os.ErrPermission) {
			n = errAccessDenied
		} else {
			return KindOther
		}
	}
	switch n {
	case errAccessDenied, errNetworkAccessDenied, errLogonFailure, errInvalidPassword, errNotAuthenticated,
		errAccountRestriction, errInvalidLogonHours, errPasswordExpired, errAccountDisabled, errPasswordMustChange, errAccountLockedOut:
		if signedIn {
			return KindRefused
		}
		return KindSignIn
	case errNetPathNotFound, errRemNotList, errUnexpectedNetwork, errNetNameDeleted, errSemTimeout,
		errNoNetOrBadPath, errNoNetwork, errNetworkUnreachable, errHostUnreachable, errConnectionUnavail:
		return KindOffline
	case errBadNetName:
		return KindNoShare
	case errSessionConflict:
		return KindConflict
	}
	return KindOther
}

// offline reports an error that says the share went away, as when the NAS
// rebooted: worth dropping the connection and signing in again.
func offline(err error) bool {
	var n syscall.Errno
	return errors.As(err, &n) && kindOf(n, true) == KindOffline
}

// connector is Windows' side: connecting a share without a drive letter,
// and dropping one. Tests stand in for it.
type connector interface {
	connect(remote, user string, password Secret) error
	cancel(remote string) error
}

// sealer keeps a password encrypted at rest. Windows' is DPAPI for the
// server's account; tests stand in for it.
type sealer interface {
	seal([]byte) ([]byte, error)
	open([]byte) ([]byte, error)
}

// Options open a Manager.
type Options struct {
	// DataDir is the server's data folder.
	DataDir string
	// Account is the Windows account the server runs as when it is a
	// service, NT SERVICE\WatchMyMedia; empty otherwise, which leaves
	// sign-ins unused.
	Account string
	Log     *slog.Logger
	// stand-ins for tests
	connector connector
	sealer    sealer
	stat      func(string) error
	now       func() time.Time
}

// Manager keeps the sign-ins and the connections made with them.
type Manager struct {
	dir     string
	account string
	log     *slog.Logger
	conn    connector
	seal    sealer
	stat    func(string) error

	mu        sync.Mutex
	signIns   map[string]stored // by lower-cased host
	connected map[string]bool   // lower-cased \\host\share
	problems  map[string]*Error // lower-cased \\host\share: the last attempt's

	// Unreadable's last answer
	now            func() time.Time
	foldersAsked   []LocalFolder
	foldersChecked time.Time
	unreadable     []LocalFolder

	closed map[string]time.Time // NoteClosed's folders, by path, and when
}

type stored struct {
	Host     string `json:"host"`
	User     string `json:"user"`
	Password string `json:"password"` // base64 of the sealed password
	password Secret
	unusable bool // the password couldn't be opened: it has to be entered again
}

// Open reads the sign-ins. A server that isn't a Windows service gets a
// Manager with none, which reaches every share as the account it runs as.
func Open(o Options) (*Manager, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	m := &Manager{dir: filepath.Join(o.DataDir, Dir), account: o.Account, log: o.Log, conn: o.connector, seal: o.sealer, stat: o.stat,
		signIns: map[string]stored{}, connected: map[string]bool{}, problems: map[string]*Error{}}
	if m.conn == nil {
		m.conn = systemConnector{}
	}
	if m.seal == nil {
		m.seal = systemSealer{}
	}
	if m.stat == nil {
		m.stat = statDir
	}
	m.now = o.now
	if m.now == nil {
		m.now = time.Now
	}
	if m.account == "" {
		return m, nil
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return nil, err
	}
	if err := securePath(m.dir, true); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(m.dir, file))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var list []stored
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("share sign-ins: %w", err)
	}
	for _, s := range list {
		raw, err := base64.StdEncoding.DecodeString(s.Password)
		if err == nil {
			raw, err = m.seal.open(raw)
		}
		if err != nil {
			s.unusable = true
			m.log.Warn("share: sign-in can't be read; enter it again", "share", `\\`+s.Host, "user", s.User, "err", err)
		} else {
			s.password = NewSecret(string(raw))
		}
		m.signIns[strings.ToLower(s.Host)] = s
	}
	return m, nil
}

func statDir(path string) error {
	_, err := os.Stat(path)
	return err
}

// Service reports whether the server runs as a Windows service, the only
// time it keeps sign-ins.
func (m *Manager) Service() bool { return m != nil && m.account != "" }

// Account is the Windows account the service runs as, or "".
func (m *Manager) Account() string {
	if m == nil {
		return ""
	}
	return m.account
}

// List is every sign-in, by host.
func (m *Manager) List() []SignIn {
	if !m.Service() {
		return []SignIn{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SignIn, 0, len(m.signIns))
	for _, s := range m.signIns {
		out = append(out, SignIn{Host: s.Host, User: s.User})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Host) < strings.ToLower(out[j].Host) })
	return out
}

// For is the sign-in kept for host, if there is one.
func (m *Manager) For(host string) (SignIn, bool) {
	if !m.Service() {
		return SignIn{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.signIns[strings.ToLower(host)]
	return SignIn{Host: s.Host, User: s.User}, ok
}

// Problem is why the last attempt to reach the share path is on failed,
// or nil. Paths that aren't shares never have one.
func (m *Manager) Problem(path string) *Error {
	host, share, ok := Split(path)
	if !ok || !m.Service() {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.problems[remoteKey(host, share)]
}

func remoteKey(host, share string) string { return strings.ToLower(`\\` + host + `\` + share) }

// Put signs in to the share path is on as user, and keeps the sign-in for
// every share on that computer once Windows accepts it. A sign-in kept
// before for the computer is replaced; its connections are dropped first,
// as Windows holds one user per computer.
func (m *Manager) Put(ctx context.Context, path, user string, password Secret) (SignIn, error) {
	if !m.Service() {
		return SignIn{}, errors.New("share sign-ins are kept only when the server runs as a Windows service")
	}
	host, share, ok := Split(path)
	if !ok {
		return SignIn{}, fmt.Errorf("%s is not a \\\\computer\\share path", path)
	}
	user = strings.TrimSpace(user)
	if user == "" || password.Empty() {
		return SignIn{}, errors.New("a user name and a password are needed")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropHostLocked(host)
	m.log.Info("share: sign in", "share", `\\`+host, "user", user)
	err := m.connectLocked(host, share, user, password)
	if err != nil {
		e := m.failLocked(host, share, user, err)
		// Leave the sign-in that was there; the next scan connects it again.
		return SignIn{}, e
	}
	s := stored{Host: host, User: user, password: password}
	next := make(map[string]stored, len(m.signIns)+1)
	maps.Copy(next, m.signIns)
	next[strings.ToLower(host)] = s
	if err := m.saveLocked(next); err != nil {
		return SignIn{}, err
	}
	m.signIns = next
	m.clearHostProblemsLocked(host)
	return SignIn{Host: host, User: user}, nil
}

// Remove forgets the sign-in for host and drops its connections.
func (m *Manager) Remove(host string) error {
	if !m.Service() {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := strings.ToLower(host)
	if _, ok := m.signIns[key]; !ok {
		return nil
	}
	m.dropHostLocked(host)
	next := make(map[string]stored, len(m.signIns))
	for k, v := range m.signIns {
		if k != key {
			next[k] = v
		}
	}
	if err := m.saveLocked(next); err != nil {
		return err
	}
	m.signIns = next
	m.clearHostProblemsLocked(host)
	m.log.Info("share: sign-in removed", "share", `\\`+host)
	return nil
}

// Reach makes sure a share path can be read with the sign-in kept for its
// computer: it connects the share if it isn't, and connects it again when
// it was but has gone, as after the NAS restarted. Paths that aren't
// shares, a server that isn't a service and a computer without a sign-in
// are left alone (nil): the account the server runs as reaches them as it
// can. The error is an *Error worded for people.
func (m *Manager) Reach(ctx context.Context, path string) error {
	host, share, ok := Split(path)
	if !ok || !m.Service() {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.signIns[strings.ToLower(host)]
	key := remoteKey(host, share)
	if !ok {
		// No sign-in: the service's own account may still be let in (a
		// share given to it, a domain). When it isn't, say so as a
		// share's problem, which the folder shows with a way to sign in.
		err := m.stat(`\\` + host + `\` + share)
		if err == nil {
			delete(m.problems, key)
			return nil
		}
		if k := kindOf(err, false); k == KindSignIn || k == KindOffline {
			e := &Error{Kind: k, Host: host, Share: share, Err: err}
			m.problems[key] = e
			return e
		}
		delete(m.problems, key)
		return nil
	}
	if s.unusable {
		e := &Error{Kind: KindRefused, Host: host, Share: share, User: s.User, Err: errors.New("the kept password can't be read")}
		m.problems[key] = e
		return e
	}
	remote := `\\` + host + `\` + share
	if m.connected[key] {
		err := m.stat(remote)
		if err == nil {
			delete(m.problems, key)
			return nil
		}
		if !offline(err) && !errors.Is(err, os.ErrPermission) {
			return nil // not about the connection: the scan says what
		}
		// Gone, as after the NAS restarted: sign in again.
		_ = m.conn.cancel(remote)
		delete(m.connected, key)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.log.Info("share: sign in", "share", `\\`+host, "user", s.User)
	if err := m.connectLocked(host, share, s.User, s.password); err != nil {
		return m.failLocked(host, share, s.User, err)
	}
	delete(m.problems, key)
	return nil
}

// ReachAll connects every share among paths before they are watched and
// scanned, one computer at a time; one that fails is logged and left to
// its scan.
func (m *Manager) ReachAll(ctx context.Context, paths []string) {
	if !m.Service() {
		return
	}
	for _, p := range paths {
		if ctx.Err() != nil {
			return
		}
		_ = m.Reach(ctx, p)
	}
}

// Classify words an error from reading a share path, for a folder check or
// a scan, when it is about the share: a refusal the server's own account
// got (it needs a sign-in), or the computer not answering. nil when the
// path isn't a share, the server isn't a service, or the error is about
// something else.
func (m *Manager) Classify(path string, err error) *Error {
	host, share, ok := Split(path)
	if !ok || !m.Service() || err == nil {
		return nil
	}
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	m.mu.Lock()
	s, signedIn := m.signIns[strings.ToLower(host)]
	m.mu.Unlock()
	k := kindOf(err, signedIn)
	if k == KindOther {
		return nil
	}
	return &Error{Kind: k, Host: host, Share: share, User: s.User, Err: err}
}

// connectLocked connects \\host\share as user. A conflict with another
// user's connection to the computer drops the server's own connections to
// it and tries once more.
func (m *Manager) connectLocked(host, share, user string, password Secret) error {
	remote := `\\` + host + `\` + share
	err := m.conn.connect(remote, user, password)
	var n syscall.Errno
	if errors.As(err, &n) && n == errSessionConflict {
		m.dropHostLocked(host)
		_ = m.conn.cancel(`\\` + host + `\IPC$`)
		err = m.conn.connect(remote, user, password)
	}
	if errors.As(err, &n) && (n == errAlreadyAssigned || n == errDeviceRemembered) {
		err = nil
	}
	if err != nil {
		return err
	}
	m.connected[remoteKey(host, share)] = true
	return nil
}

func (m *Manager) failLocked(host, share, user string, err error) *Error {
	e := &Error{Kind: kindOf(err, true), Host: host, Share: share, User: user, Err: err}
	m.problems[remoteKey(host, share)] = e
	m.log.Warn("share: sign-in refused", "share", `\\`+host, "user", user, "kind", string(e.Kind), "err", err)
	return e
}

// dropHostLocked drops every connection the server made to host.
func (m *Manager) dropHostLocked(host string) {
	prefix := strings.ToLower(`\\`+host) + `\`
	for key := range m.connected {
		if strings.HasPrefix(key, prefix) {
			_ = m.conn.cancel(key)
			delete(m.connected, key)
		}
	}
}

func (m *Manager) clearHostProblemsLocked(host string) {
	prefix := strings.ToLower(`\\`+host) + `\`
	for key := range m.problems {
		if strings.HasPrefix(key, prefix) {
			delete(m.problems, key)
		}
	}
}

// saveLocked writes every sign-in to a temporary file, synced and renamed
// into place, so a crash leaves the old list or the new one.
func (m *Manager) saveLocked(list map[string]stored) error {
	out := make([]stored, 0, len(list))
	for _, s := range list {
		if !s.unusable {
			sealed, err := m.seal.seal([]byte(s.password.Reveal()))
			if err != nil {
				return fmt.Errorf("share sign-in: %w", err)
			}
			s.Password = base64.StdEncoding.EncodeToString(sealed)
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Host) < strings.ToLower(out[j].Host) })
	//nolint:gosec // G117: Password holds the DPAPI-sealed form, never the password itself.
	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	tmp := filepath.Join(m.dir, "."+hex.EncodeToString(b[:])+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := securePath(tmp, false); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(m.dir, file)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
