//go:build unix

package claim

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The names in the service's folder.
const (
	SocketName = "claim.sock"
	OwnerName  = "owner"
	DataName   = "data"
	// LogName is the worker's log in data/, which is kept to maxLog and
	// one older file, worker.1.log.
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
	// Lookup is the account with uid, for the owner kept in the folder.
	Lookup func(uid int) (Owner, error)
	// Start starts the worker as owner, in data, writing what it says to
	// out.
	Start func(owner Owner, data string, out io.Writer) (Child, error)
	// Chown gives path to owner.
	Chown func(path string, owner Owner) error
	// Updated is closed when the program's own file is replaced; nil for
	// never.
	Updated <-chan struct{}
	// Stderr is where the service logs before anyone claims it (launchd
	// keeps none of it).
	Stderr io.Writer

	drain, again time.Duration
	ops          sync.Mutex // one claim or release at a time
	mu           sync.Mutex
	owner        *Owner
	child        Child
	// out is the owner's log, which the service's own lines also go to
	// while it has one: an atomic, since it logs with mu held.
	out  atomic.Pointer[rotating]
	log  *slog.Logger
	wake chan struct{}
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
	s.log = slog.New(slog.NewTextHandler(io.MultiWriter(cmpWriter(s.Stderr), &logTo{s: s}), nil))
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(s.Root, 0o755); err != nil { //nolint:gosec // G302: a folder everyone reads, to find the socket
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
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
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
			by := s.child == child // not stopped by a release
			if by {
				s.child = nil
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

// kept is the owner the folder names, from a claim before the service
// last stopped.
func (s *Service) kept() (Owner, bool) {
	b, err := os.ReadFile(filepath.Join(s.Root, OwnerName))
	if err != nil {
		return Owner{}, false
	}
	uid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		s.log.Warn("the worker's owner file names no account: it waits to be claimed", "file", string(b))
		return Owner{}, false
	}
	o, err := s.Lookup(uid)
	if err != nil {
		s.log.Warn("the worker's owner is no account on this Mac: it waits to be claimed", "uid", uid, "err", err)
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
	_ = os.RemoveAll(data)
	err := errors.Join(os.MkdirAll(data, 0o700), s.Chown(data, who), os.Chmod(data, 0o700), //nolint:gosec // G302: a folder, the owner's alone
		writeOwner(filepath.Join(s.Root, OwnerName), who.UID))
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
	s.owner, s.child = nil, nil
	s.mu.Unlock()
	s.poke()
	s.log.Info("the worker's owner released it: stopping it", "owner", who.Name)
	s.drainStop(child)
	if out := s.out.Swap(nil); out != nil {
		_ = out.Close()
	}
	if err := errors.Join(os.Remove(filepath.Join(s.Root, OwnerName)), os.RemoveAll(filepath.Join(s.Root, DataName))); err != nil {
		s.log.Warn("the worker's folder isn't all removed", "err", err)
	}
	return Released
}

// ownLocked makes o the owner, and opens their log.
func (s *Service) ownLocked(o Owner) {
	s.owner = &o
	s.out.Store(&rotating{path: filepath.Join(s.Root, DataName, LogName), max: maxLog, chown: func(p string) error { return s.Chown(p, o) }})
}

// startLocked starts the worker as the owner.
func (s *Service) startLocked() {
	child, err := s.Start(*s.owner, filepath.Join(s.Root, DataName), s.out.Load())
	if err != nil {
		s.log.Error("the worker can't start", "err", err)
		return
	}
	s.child = child
}

// stop drains the worker, as launchd stops the service or for an update.
func (s *Service) stop() {
	s.mu.Lock()
	child := s.child
	s.child = nil
	s.mu.Unlock()
	s.drainStop(child)
	if out := s.out.Load(); out != nil {
		_ = out.Close()
	}
}

// drainStop drains child, and stops it at once when its runs take longer
// than s.drain.
func (s *Service) drainStop(child Child) {
	if child == nil {
		return
	}
	child.Stop()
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

// logTo writes the service's own lines to the owner's log, while there is
// an owner.
type logTo struct{ s *Service }

func (l *logTo) Write(p []byte) (int, error) {
	out := l.s.out.Load()
	if out == nil {
		return len(p), nil
	}
	return out.Write(p)
}

func cmpWriter(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}

// rotating is a log file kept to max bytes and one older file beside it,
// each given to its owner as it is made.
type rotating struct {
	mu    sync.Mutex
	path  string
	max   int64
	chown func(string) error
	f     *os.File
	size  int64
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
		if err := r.chown(r.path); err != nil {
			_ = f.Close()
			return 0, err
		}
		fi, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return 0, err
		}
		r.f, r.size = f, fi.Size()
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
