//go:build unix

package claim

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// fakeChild is a worker that stops when told, or at once when killed.
type fakeChild struct {
	owner   Owner
	data    string
	stopped chan struct{}
	once    sync.Once
	drains  atomic.Bool // stops only when killed
}

func (c *fakeChild) Stop() {
	if !c.drains.Load() {
		c.once.Do(func() { close(c.stopped) })
	}
}
func (c *fakeChild) Kill()                 { c.once.Do(func() { close(c.stopped) }) }
func (c *fakeChild) Done() <-chan struct{} { return c.stopped }

// harness runs a Service with stand-ins for the system: whoever dials next
// is next, and started has every worker started.
type harness struct {
	t       *testing.T
	s       *Service
	root    string
	mu      sync.Mutex
	next    Owner
	admin   bool
	started chan *fakeChild
	updated chan struct{}
	ended   chan error
	// chowned names each folder the service gave away.
	chowned []string
}

func newHarness(t *testing.T, root string) *harness {
	t.Helper()
	// Unix socket paths are short: keep the folder near /tmp.
	h := &harness{t: t, root: root, started: make(chan *fakeChild, 8), updated: make(chan struct{}), ended: make(chan error, 1)}
	// Root and robin and sam are administrators, guest isn't.
	accounts := map[int]Owner{0: {UID: 0, GID: 0, Name: "root"}, 501: {UID: 501, GID: 20, Name: "robin"}, 502: {UID: 502, GID: 20, Name: "sam"},
		503: {UID: 503, GID: 20, Name: "guest"}}
	h.s = &Service{Root: root,
		Peer: func(net.Conn) (Owner, bool, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.next, h.admin, nil
		},
		PeerUID: func(net.Conn) (int, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.next.UID, nil
		},
		Lookup: func(uid int) (Owner, bool, error) {
			if o, ok := accounts[uid]; ok {
				return o, uid != 503, nil
			}
			return Owner{}, false, errors.New("no such account")
		},
		Start: func(o Owner, data string) (Child, error) {
			c := &fakeChild{owner: o, data: data, stopped: make(chan struct{})}
			h.started <- c
			return c, nil
		},
		Chown: func(f *os.File, _ Owner) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.chowned = append(h.chowned, f.Name())
			return nil
		},
		Updated: h.updated,
		drain:   200 * time.Millisecond,
		again:   50 * time.Millisecond,
		rootUID: os.Getuid(),
	}
	return h
}

func (h *harness) run(ctx context.Context) {
	go func() { h.ended <- h.s.Run(ctx) }()
	sock := filepath.Join(h.root, SocketName)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(sock); err == nil {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatal("no claim socket")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// say sends line as who, an administrator or not, and returns the answer.
func (h *harness) say(line string, who Owner, admin bool) string {
	h.t.Helper()
	h.mu.Lock()
	h.next, h.admin = who, admin
	h.mu.Unlock()
	conn, err := net.Dial("unix", filepath.Join(h.root, SocketName))
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = fmt.Fprintln(conn, line)
	answer, _ := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSpace(answer)
}

func (h *harness) worker() *fakeChild {
	h.t.Helper()
	select {
	case c := <-h.started:
		return c
	case <-time.After(10 * time.Second):
		h.t.Fatal("no worker started")
	}
	return nil
}

func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "wmmclaim")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

var robin, sam = Owner{UID: 501, GID: 20, Name: "robin"}, Owner{UID: 502, GID: 20, Name: "sam"}

// An administrator claims the worker, which then runs as them in data/;
// nobody else can, or release it; the owner releases it, which drains it
// and forgets them and data/. The socket is anyone's, the folder root's.
func TestClaimAndRelease(t *testing.T) {
	t.Parallel()
	root := filepath.Join(shortDir(t), "w")
	h := newHarness(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.run(ctx)
	if fi, _ := os.Stat(filepath.Join(root, SocketName)); fi.Mode().Perm() != 0o666 {
		t.Errorf("the socket is %v", fi.Mode())
	}
	if fi, _ := os.Stat(root); fi.Mode().Perm() != 0o755 {
		t.Errorf("the folder is %v", fi.Mode())
	}

	if a := h.say("claim", Owner{UID: 0, Name: "root"}, true); a != NotAdmin {
		t.Errorf("root: %s", a)
	}
	if a := h.say("claim", sam, false); a != NotAdmin {
		t.Errorf("not an administrator: %s", a)
	}
	if a := h.say("release", robin, true); a != NotOwner {
		t.Errorf("releasing what nobody claimed: %s", a)
	}
	if a := h.say("claim", robin, true); a != Claimed {
		t.Fatalf("claiming: %s", a)
	}
	w := h.worker()
	if w.owner.UID != robin.UID || w.data != filepath.Join(root, DataName) {
		t.Errorf("the worker runs as %+v in %s", w.owner, w.data)
	}
	if b, _ := os.ReadFile(filepath.Join(root, OwnerName)); string(b) != "501\n" {
		t.Errorf("owner: %q", b)
	}
	if fi, err := os.Stat(filepath.Join(root, DataName)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("data/: %v %v", fi, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, DataName)); len(entries) != 0 || !slices.Equal(h.chowned, []string{filepath.Join(root, DataName)}) {
		t.Errorf("the service made %v in data/ and gave away %v", entries, h.chowned)
	}
	if a := h.say("claim", robin, true); a != Claimed {
		t.Errorf("claimed again by its owner: %s", a)
	}
	if a := h.say("claim", sam, true); a != Taken {
		t.Errorf("another administrator: %s", a)
	}
	if a := h.say("release", sam, true); a != NotOwner {
		t.Errorf("released by another: %s", a)
	}
	if a := h.say("hello", robin, true); a != Unknown {
		t.Errorf("another line: %s", a)
	}

	w.drains.Store(true) // a run that outlasts the drain is cut off
	if a := h.say("release", robin, true); a != Released {
		t.Errorf("releasing: %s", a)
	}
	select {
	case <-w.Done():
	default:
		t.Error("the worker still runs once released")
	}
	for _, name := range []string{OwnerName, DataName} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s once released: %v", name, err)
		}
	}
	if a := h.say("claim", sam, true); a != Claimed {
		t.Errorf("claimed by another once released: %s", a)
	}
	if w := h.worker(); w.owner.UID != sam.UID {
		t.Errorf("the worker runs as %+v", w.owner)
	}
	cancel()
	if err := <-h.ended; err != nil {
		t.Errorf("stopped: %v", err)
	}
}

// A claim made before the service last stopped holds: the worker starts
// as its owner at once, starts again when it stops by itself, and stops
// for an update, which ends the service for launchd to start anew.
func TestClaimKept(t *testing.T) {
	t.Parallel()
	root := filepath.Join(shortDir(t), "w")
	if err := os.MkdirAll(filepath.Join(root, DataName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, OwnerName), []byte("501\n"), 0o644); err != nil { //nolint:gosec // G306: as the service writes it
		t.Fatal(err)
	}
	h := newHarness(t, root)
	h.run(t.Context())
	w := h.worker()
	if w.owner.UID != robin.UID {
		t.Fatalf("the worker runs as %+v", w.owner)
	}
	if a := h.say("claim", sam, true); a != Taken {
		t.Errorf("another administrator: %s", a)
	}
	w.Kill()
	if w = h.worker(); w.owner.UID != robin.UID {
		t.Errorf("started again as %+v", w.owner)
	}
	close(h.updated)
	if err := <-h.ended; !errors.Is(err, ErrUpdated) {
		t.Errorf("updated: %v", err)
	}
	select {
	case <-w.Done():
	default:
		t.Error("the worker still runs once updated")
	}
}

// The service runs as root, and data/ is the owner's: whatever the owner
// leaves there, links to files of root's included, root neither opens nor
// gives away. Before, root opened data/worker.log to append to it and gave
// it to the owner by its path, so a link there to any file had that file
// made the owner's when the service next started.
func TestRootOpensNothingInData(t *testing.T) {
	t.Parallel()
	base := shortDir(t)
	root := filepath.Join(base, "w")
	data := filepath.Join(root, DataName)
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, OwnerName), []byte("501\n"), 0o644); err != nil { //nolint:gosec // G306: as the service writes it
		t.Fatal(err)
	}
	// Files of root's, as the owner would link to them.
	linked, hard := filepath.Join(base, "sudoers"), filepath.Join(base, "passwd")
	for _, f := range []string{linked, hard} {
		if err := os.WriteFile(f, []byte("root's\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Symlink(linked, filepath.Join(data, LogName)), os.Link(hard, filepath.Join(data, "worker.1.log")),
		os.Symlink(base, filepath.Join(data, "jobs"))); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, root)
	h.run(t.Context())
	w := h.worker()
	w.Kill()
	_ = h.worker()
	if a := h.say("release", robin, true); a != Released {
		t.Fatalf("releasing: %s", a)
	}
	// Claimed anew over a folder a gone owner left.
	if err := errors.Join(os.MkdirAll(data, 0o700), os.Symlink(linked, filepath.Join(data, LogName))); err != nil {
		t.Fatal(err)
	}
	if a := h.say("claim", sam, true); a != Claimed {
		t.Fatalf("claiming: %s", a)
	}
	_ = h.worker()
	for _, f := range []string{linked, hard} {
		if b, err := os.ReadFile(f); err != nil || string(b) != "root's\n" {
			t.Errorf("%s: %q %v", f, b, err)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.chowned, []string{data}) {
		t.Errorf("the service gave away %v, not only the data/ it made", h.chowned)
	}
	if entries, _ := os.ReadDir(data); len(entries) != 0 {
		t.Errorf("data/ as claimed anew: %v", entries)
	}
}

// The worker's own log keeps to its size and one older file, and each file
// is handed on as it is opened.
func TestRotatingLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	opened := 0
	r := OpenLog(dir, func(*os.File) { opened++ }).(*rotating)
	r.max = 100
	line := strings.Repeat("x", 39) + "\n"
	for range 6 {
		if _, err := r.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	_ = r.Close()
	now, _ := os.ReadFile(filepath.Join(dir, LogName))
	old, _ := os.ReadFile(filepath.Join(dir, "worker.1.log"))
	if len(now) != 80 || len(old) != 80 || opened != 3 {
		t.Errorf("worker.log has %d bytes, worker.1.log %d, opened %d times", len(now), len(old), opened)
	}
}

// flakyListener fails its first errs Accepts as a system out of files
// does, then takes the connections put on conns.
type flakyListener struct {
	errs   atomic.Int32
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.errs.Add(-1) >= 0 {
		return nil, &net.OpError{Op: "accept", Net: "unix", Err: syscall.EMFILE}
	}
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *flakyListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *flakyListener) Addr() net.Addr { return &net.UnixAddr{Name: SocketName, Net: "unix"} }

// The socket goes on taking connections after errors taking them, and
// answers maxConns at once: the rest wait to be taken.
func TestSocketKeepsTakingConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const sent = maxConns + 4
		ln := &flakyListener{conns: make(chan net.Conn, sent), closed: make(chan struct{})}
		ln.errs.Store(3)
		gate := make(chan struct{})
		var serving, most, served atomic.Int32
		serve := func(c net.Conn) {
			n := serving.Add(1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			<-gate
			serving.Add(-1)
			served.Add(1)
			_ = c.Close()
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		// Each from an account of its own.
		var uids atomic.Int32
		uid := func(net.Conn) (int, error) { return int(uids.Add(1)), nil }
		go func() {
			acceptAll(ctx, ln, maxConns, perAccount, uid, serve, slog.New(slog.DiscardHandler))
			close(done)
		}()
		var ends []net.Conn
		for range sent {
			a, b := net.Pipe()
			ends = append(ends, a)
			ln.conns <- b
		}
		time.Sleep(time.Minute) // past the waits after each error
		synctest.Wait()
		if n := serving.Load(); n != maxConns || len(ln.conns) != sent-maxConns {
			t.Errorf("after errors taking connections: %d answered at once, %d left to take", n, len(ln.conns))
		}
		close(gate)
		synctest.Wait()
		if n, m := served.Load(), most.Load(); n != sent || m != maxConns {
			t.Errorf("%d answered, at most %d at once", n, m)
		}
		cancel()
		_ = ln.Close()
		<-done
		for _, c := range ends {
			_ = c.Close()
		}
	})
}

// The owner kept in the folder is started only when it could have
// claimed the worker: an administrator, never root. An owner file naming
// root or another account leaves the worker waiting to be claimed.
func TestKeptOwnerIsAnAdministrator(t *testing.T) {
	t.Parallel()
	for _, uid := range []string{"0", "503"} {
		t.Run(uid, func(t *testing.T) {
			t.Parallel()
			root := filepath.Join(shortDir(t), "w")
			if err := os.MkdirAll(filepath.Join(root, DataName), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, OwnerName), []byte(uid+"\n"), 0o644); err != nil { //nolint:gosec // G306: as the service writes it
				t.Fatal(err)
			}
			h := newHarness(t, root)
			h.run(t.Context())
			if a := h.say("claim", robin, true); a != Claimed {
				t.Errorf("claimed with %s kept as the owner: %s", uid, a)
			}
			if w := h.worker(); w.owner.UID != robin.UID {
				t.Errorf("the worker runs as %+v", w.owner)
			}
		})
	}
}

// The service runs only on a folder root owns, with an owner file no one
// else may write: the file says whom root starts the worker as.
func TestFolderIsRoots(t *testing.T) {
	t.Parallel()
	owner := func(root string) string { return filepath.Join(root, OwnerName) }
	for _, c := range []struct {
		what  string
		make  func(base, root string) error
		other bool
	}{
		{"a folder of another account's", func(_, root string) error { return os.MkdirAll(root, 0o755) }, true},
		{"a link to a folder", func(base, root string) error {
			return errors.Join(os.MkdirAll(filepath.Join(base, "real"), 0o755), os.Symlink(filepath.Join(base, "real"), root))
		}, false},
		{"an owner file others may write", func(_, root string) error {
			return errors.Join(os.MkdirAll(root, 0o755), os.WriteFile(owner(root), []byte("501\n"), 0o644), os.Chmod(owner(root), 0o666)) //nolint:gosec // G302, G306: the file under test
		}, false},
		{"an owner file that is a link", func(base, root string) error {
			return errors.Join(os.MkdirAll(root, 0o755), os.WriteFile(filepath.Join(base, "o"), []byte("501\n"), 0o644), //nolint:gosec // G306: as the service writes it
				os.Symlink(filepath.Join(base, "o"), owner(root)))
		}, false},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			base := shortDir(t)
			root := filepath.Join(base, "w")
			if err := c.make(base, root); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, root)
			if c.other {
				h.s.rootUID = os.Getuid() + 1
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := h.s.Run(ctx); err == nil || ctx.Err() != nil {
				t.Errorf("ran on %s: %v", c.what, err)
			}
			select {
			case w := <-h.started:
				t.Errorf("started a worker as %+v", w.owner)
			default:
			}
		})
	}
}

// One account holds perAccount of the socket's connections at most: one
// more from it is closed at once, and another account's is answered
// beside them. Before, one account's connections held open took every
// place, and an administrator's claim waited for them.
func TestSocketSharedBetweenAccounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ln := &flakyListener{conns: make(chan net.Conn, maxConns+1), closed: make(chan struct{})}
		var mu sync.Mutex
		uids := map[net.Conn]int{}
		uid := func(c net.Conn) (int, error) {
			mu.Lock()
			defer mu.Unlock()
			return uids[c], nil
		}
		gate := make(chan struct{})
		var serving atomic.Int32
		serve := func(c net.Conn) {
			serving.Add(1)
			<-gate
			_ = c.Close()
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			acceptAll(ctx, ln, maxConns, perAccount, uid, serve, slog.New(slog.DiscardHandler))
			close(done)
		}()
		var ends []net.Conn
		send := func(id int) {
			a, b := net.Pipe()
			mu.Lock()
			uids[b] = id
			mu.Unlock()
			ends = append(ends, a)
			ln.conns <- b
		}
		for range maxConns {
			send(501)
		}
		synctest.Wait()
		if n, left := serving.Load(), len(ln.conns); n != perAccount || left != 0 {
			t.Errorf("one account's %d connections: %d answered, %d waiting", maxConns, n, left)
		}
		send(502)
		synctest.Wait()
		if n := serving.Load(); n != perAccount+1 {
			t.Errorf("another account's connection beside them: %d answered", n)
		}
		close(gate)
		cancel()
		_ = ln.Close()
		<-done
		for _, c := range ends {
			_ = c.Close()
		}
	})
}
