//go:build unix

package claim

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The names in the service's folder.
const (
	SocketName = "claim.sock"
	OwnerName  = "owner"
	DataName   = "data"
	// LogName is the worker's log in data/, which the worker writes itself
	// (OpenLog), kept to maxLog and one older file, worker.1.log.
	LogName = "worker.log"
)

const (
	maxLog = 20 << 20
	// drainFor is how long a released worker has to finish its runs: the
	// app waits a minute for the answer.
	drainFor = 55 * time.Second
	// againAfter is how long after a worker stops by itself it is started
	// again, doubling to againMost while it keeps stopping.
	againAfter, againMost = 10 * time.Second, 5 * time.Minute
)

// Answers on the socket.
const (
	Claimed  = "claimed"
	NotAdmin = "not_admin"
	Taken    = "taken"
	Released = "released"
	NotOwner = "not_owner"
	Unknown  = "unknown"
)

// ErrUpdated is the program's own file replaced by an update: the service
// stops, and launchd starts the new one.
var ErrUpdated = errors.New("the program was updated: it stops for launchd to start the new one")

// Owner is the account a worker runs as.
type Owner struct {
	UID, GID int
	Groups   []int
	Name     string
	Home     string
}

// Child is a worker started as its owner.
type Child interface {
	// Stop drains it: it finishes its runs and stops.
	Stop()
	// Kill stops it at once.
	Kill()
	// Done is closed once it has stopped.
	Done() <-chan struct{}
}

// Service is the daemon. Peer, Lookup and Start are the system's; tests
// stand in for them.
type Service struct {
	Root string
	// Peer is the account on the other end of conn, and whether it is an
	// administrator.
	Peer func(conn net.Conn) (Owner, bool, error)
	// PeerUID is the uid on the other end of conn, from the kernel alone,
	// which the socket counts connections by as it takes them.
	PeerUID func(conn net.Conn) (int, error)
	// Lookup is the account with uid, for the owner kept in the folder,
	// and whether it is an administrator.
	Lookup func(uid int) (Owner, bool, error)
	// Start starts the worker as owner, in data. It writes its own log
	// there (OpenLog): data/ is the owner's, and the service, which runs as
	// root, opens nothing in it, so nothing the owner puts there (a link to
	// a file of root's) is opened or given away by root.
	Start func(owner Owner, data string) (Child, error)
	// Chown gives the folder f, which the service just made, to owner.
	Chown func(f *os.File, owner Owner) error
	// Updated is closed when the program's own file is replaced; nil for
	// never.
	Updated <-chan struct{}
	// Stderr is where the service logs: what launchd's job says to keep of
	// it, never the owner's folder.
	Stderr io.Writer
	// Want, when set, is told each version the worker needs, "" for none,
	// once root has checked it is a release's at the floor or later (the
	// worker runs as its owner, so what it says is checked again here).
	// It is called from the goroutine that reads the worker's pipe, and
	// tells how installing goes with Tell.
	Want func(version string)

	drain, again time.Duration
	ops          sync.Mutex // one claim or release at a time
	tellMu       sync.Mutex // one Tell at a time
	mu           sync.Mutex
	owner        *Owner
	child        Child
	// pipe is the running worker's pipe, wanted the version it last asked
	// for, and told the line Tell last sent, which a worker started next
	// is sent too.
	pipe   net.Conn
	wanted string
	told   string
	log    *slog.Logger
	wake   chan struct{}
	// While holding, an update has the worker (held) drain for the swap
	// (Quiesce), and no worker starts. stopping is a worker already told to
	// stop for one: a second SIGTERM would stop it at once, plays and all.
	holding  bool
	held     Child
	stopping Child
	// rootUID is the account Root and its owner file must belong to:
	// root, or in tests the account running them.
	rootUID int
}

// Run runs the service until ctx ends (launchd stops it: the worker drains
// and it returns nil) or the program is updated (ErrUpdated).
func (s *Service) Run(ctx context.Context) error {
	if s.drain == 0 {
		s.drain = drainFor
	}
	if s.again == 0 {
		s.again = againAfter
	}
	s.wake = make(chan struct{}, 1)
	s.log = slog.New(slog.NewTextHandler(cmpWriter(s.Stderr), nil))
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return err
	}
	// The owner file says whom root starts the worker as, so the folder
	// and the file are root's alone, or the service doesn't run.
	if err := s.rootOwns(s.Root, true); err != nil {
		return err
	}
	if err := os.Chmod(s.Root, 0o755); err != nil { //nolint:gosec // G302: a folder everyone reads, to find the socket
		return err
	}
	if err := s.rootOwns(filepath.Join(s.Root, OwnerName), false); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	sock := filepath.Join(s.Root, SocketName)
	_ = os.Remove(sock)
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "unix", sock)
	if err != nil {
		return fmt.Errorf("the worker's claim socket: %w", err)
	}
	defer func() { _ = os.Remove(sock) }()
	defer func() { _ = ln.Close() }()
	if err := os.Chmod(sock, 0o666); err != nil { //nolint:gosec // G302: anyone may connect; the peer's uid decides
		return err
	}
	if o, ok := s.kept(); ok {
		s.mu.Lock()
		s.ownLocked(o)
		s.startLocked()
		s.mu.Unlock()
	}
	go acceptAll(ctx, ln, maxConns, perAccount, s.PeerUID, s.serve, s.log)
	wait := s.again
	var again <-chan time.Time
	for {
		s.mu.Lock()
		child := s.child
		var done <-chan struct{}
		if child != nil {
			done = child.Done()
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			s.stop()
			return nil
		case <-s.Updated:
			s.log.Info("the program was updated: stopping the worker for the new one")
			s.stop()
			return ErrUpdated
		case <-done:
			s.mu.Lock()
			by := s.child == child // not stopped by a release or for an update
			if by {
				s.child, s.pipe = nil, nil
			}
			if s.stopping == child {
				s.stopping = nil
			}
			s.mu.Unlock()
			if by {
				s.log.Warn("the worker stopped by itself: starting it again", "after", wait)
				again = time.After(wait)
				wait = min(wait*2, againMost)
			}
		case <-again:
			again = nil
			s.mu.Lock()
			if s.owner != nil && s.child == nil {
				s.startLocked()
			}
			s.mu.Unlock()
		case <-s.wake:
			wait = s.again
		}
	}
}

// maxConns is how many connections the socket answers at once; more wait
// to be taken. Each is answered within its five seconds, or a release's
// drain.
const maxConns = 16

// perAccount is how many of them one account holds at most: anyone may
// connect, and one account's connections held open would otherwise keep
// an administrator from claiming the machine.
const perAccount = 4

// acceptAll serves each connection ln takes with serve, at most most at
// once, and of those at most perUID from one uid (uid, the kernel's word
// on who connected): one more from it is closed at once. An error taking
// one that isn't the socket closing (too many open files, a connection
// gone before it was taken) is tried again after a wait that doubles from
// 5 ms to a second, as net/http's server does: before, the first such
// error left the socket unanswered for as long as the daemon ran.
func acceptAll(ctx context.Context, ln net.Listener, most, perUID int, uid func(net.Conn) (int, error), serve func(net.Conn), log *slog.Logger) {
	slots := make(chan struct{}, most)
	var mu sync.Mutex
	held := map[int]int{}
	var wait time.Duration
	for {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		conn, err := ln.Accept()
		if err != nil {
			<-slots
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return
			}
			wait = min(max(2*wait, 5*time.Millisecond), time.Second)
			log.Warn("the worker's claim socket can't take a connection: trying again", "after", wait, "err", err)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
			continue
		}
		wait = 0
		id, err := uid(conn)
		mu.Lock()
		over := err != nil || held[id] >= perUID
		if !over {
			held[id]++
		}
		mu.Unlock()
		if over {
			if err != nil {
				log.Warn("the worker's claim socket can't tell who is asking", "err", err)
			}
			_ = conn.Close()
			<-slots
			continue
		}
		go func() {
			defer func() {
				mu.Lock()
				if held[id]--; held[id] == 0 {
					delete(held, id)
				}
				mu.Unlock()
				<-slots
			}()
			serve(conn)
		}()
	}
}

// rootOwns refuses path unless it is a folder (dir) or a file, not a
// link, that belongs to root and no one else may write.
func (s *Service) rootOwns(path string, dir bool) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case dir && !fi.IsDir(), !dir && !fi.Mode().IsRegular():
		return fmt.Errorf("the worker's %s is not a plain %s", path, map[bool]string{true: "folder", false: "file"}[dir])
	case !ok || int(st.Uid) != s.rootUID:
		return fmt.Errorf("the worker's %s isn't root's: the service runs only on a folder root owns", path)
	case !dir && fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("the worker's %s may be written by others (%v)", path, fi.Mode().Perm())
	}
	return nil
}

// kept is the owner the folder names, from a claim before the service
// last stopped: an administrator's account, as a claim takes, never
// root's.
func (s *Service) kept() (Owner, bool) {
	b, err := os.ReadFile(filepath.Join(s.Root, OwnerName))
	if err != nil {
		return Owner{}, false
	}
	uid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || uid <= 0 {
		s.log.Warn("the worker's owner file names no account it may run as: it waits to be claimed", "file", string(b))
		return Owner{}, false
	}
	o, admin, err := s.Lookup(uid)
	switch {
	case err != nil:
		s.log.Warn("the worker's owner is no account on this Mac: it waits to be claimed", "uid", uid, "err", err)
		return Owner{}, false
	case !admin:
		s.log.Warn("the worker's owner is no longer an administrator: it waits to be claimed", "uid", uid)
		return Owner{}, false
	}
	return o, true
}

// serve answers one line on conn.
func (s *Service) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(io.LimitReader(conn, 64)).ReadString('\n')
	if err != nil && line == "" {
		return
	}
	who, admin, err := s.Peer(conn)
	if err != nil {
		s.log.Warn("the worker's claim socket can't tell who is asking", "err", err)
		return
	}
	var answer string
	switch strings.TrimSpace(line) {
	case "claim":
		answer = s.claim(who, admin)
	case "release":
		_ = conn.SetDeadline(time.Now().Add(s.drain + 5*time.Second))
		answer = s.release(who)
	default:
		answer = Unknown
	}
	_, _ = fmt.Fprintln(conn, answer)
}

// claim makes who the worker's owner, when nobody is and who is an
// administrator, and starts the worker as them.
func (s *Service) claim(who Owner, admin bool) string {
	s.ops.Lock()
	defer s.ops.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.owner != nil && s.owner.UID == who.UID:
		return Claimed
	case s.owner != nil:
		return Taken
	case who.UID == 0 || !admin:
		return NotAdmin
	}
	data := filepath.Join(s.Root, DataName)
	// What an owner whose account is gone left is not this one's.
	// RemoveAll removes links, never what they lead to.
	_ = os.RemoveAll(data)
	err := errors.Join(s.makeData(data, who), writeOwner(filepath.Join(s.Root, OwnerName), who.UID))
	if err != nil {
		s.log.Error("the worker can't be claimed", "uid", who.UID, "err", err)
		_ = os.RemoveAll(data)
		return Unknown
	}
	s.ownLocked(who)
	s.log.Info("the worker was claimed", "owner", who.Name, "uid", who.UID)
	s.startLocked()
	s.poke()
	return Claimed
}

// release stops the worker of who, who is leaving, and forgets them and
// what it kept.
func (s *Service) release(who Owner) string {
	s.ops.Lock()
	defer s.ops.Unlock()
	s.mu.Lock()
	if s.owner == nil || s.owner.UID != who.UID {
		s.mu.Unlock()
		return NotOwner
	}
	child := s.child
	if child == nil {
		child = s.held // draining for an update
	}
	s.owner, s.child, s.pipe = nil, nil, nil
	changed := s.wanted != ""
	s.wanted = ""
	want := s.Want
	s.mu.Unlock()
	if changed && want != nil {
		want("") // nobody's worker is left to update
	}
	s.poke()
	s.log.Info("the worker's owner released it: stopping it", "owner", who.Name)
	s.drainStop(child)
	if err := errors.Join(os.Remove(filepath.Join(s.Root, OwnerName)), os.RemoveAll(filepath.Join(s.Root, DataName))); err != nil {
		s.log.Warn("the worker's folder isn't all removed", "err", err)
	}
	return Released
}

// makeData makes data, root's folder, the owner's alone: made new, and
// given away through the folder opened, never by its path.
func (s *Service) makeData(data string, who Owner) error {
	if err := os.Mkdir(data, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(data, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return errors.Join(s.Chown(f, who), f.Chmod(0o700))
}

// ownLocked makes o the owner.
func (s *Service) ownLocked(o Owner) {
	s.owner = &o
}

// startLocked starts the worker as the owner, unless an update holds it.
func (s *Service) startLocked() {
	if s.holding {
		return
	}
	child, err := s.Start(*s.owner, filepath.Join(s.Root, DataName))
	if err != nil {
		s.log.Error("the worker can't start", "err", err)
		return
	}
	s.child = child
	if p, ok := child.(piped); ok && p.Pipe() != nil {
		s.pipe = p.Pipe()
		go s.listen(s.pipe)
		go s.retell(s.pipe)
	}
}

// stop drains the worker, as launchd stops the service or for an update.
func (s *Service) stop() {
	s.mu.Lock()
	child := s.child
	if child == nil {
		child = s.held // draining for an update
	}
	s.child, s.pipe = nil, nil
	s.mu.Unlock()
	s.drainStop(child)
}

// drainStop drains child, and stops it at once when its runs take longer
// than s.drain. A worker an update told to stop isn't told again.
func (s *Service) drainStop(child Child) {
	if child == nil {
		return
	}
	s.mu.Lock()
	told := s.stopping == child
	s.mu.Unlock()
	if !told {
		child.Stop()
	}
	t := time.NewTimer(s.drain)
	defer t.Stop()
	select {
	case <-child.Done():
	case <-t.C:
		child.Kill()
		<-child.Done()
	}
}

// poke wakes Run to look at the worker again.
func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// writeOwner writes uid to path whole, root's and 0644.
func writeOwner(path string, uid int) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(uid)+"\n"), 0o644); err != nil { //nolint:gosec // G306: the app reads it to know whose the worker is
		return err
	}
	return os.Rename(tmp, path)
}

func cmpWriter(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}

// OpenLog is the log a worker the service started writes in its folder,
// dir, as its owner: kept to maxLog and one older file beside it. onOpen,
// when not nil, is given each file as it is opened (the program puts its
// standard error there, for what the runtime writes).
func OpenLog(dir string, onOpen func(*os.File)) io.WriteCloser {
	return &rotating{path: filepath.Join(dir, LogName), max: maxLog, onOpen: onOpen}
}

// rotating is a log file kept to max bytes and one older file beside it.
type rotating struct {
	mu     sync.Mutex
	path   string
	max    int64
	onOpen func(*os.File)
	f      *os.File
	size   int64
}

func (r *rotating) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f != nil && r.size+int64(len(p)) > r.max {
		_ = r.f.Close()
		r.f = nil
		_ = os.Rename(r.path, strings.TrimSuffix(r.path, ".log")+".1.log")
	}
	if r.f == nil {
		f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return 0, err
		}
		fi, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return 0, err
		}
		r.f, r.size = f, fi.Size()
		if r.onOpen != nil {
			r.onOpen(f)
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// Close closes the file; the next write opens it again.
func (r *rotating) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
