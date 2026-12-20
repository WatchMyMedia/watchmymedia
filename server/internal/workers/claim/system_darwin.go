//go:build darwin

package claim

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ChildEnv tells a worker that the service started it: it holds off the
// Mac's sleep while it converts (before anyone logs in there is no app to),
// and writes its own log in its folder (OpenLog).
const ChildEnv = "WATCHMYMEDIA_WORKER_DAEMON_CHILD"

// New is the service for the folder root, on this Mac.
func New(ctx context.Context, root string, stderr io.Writer, log *slog.Logger) *Service {
	return &Service{Root: root, Peer: peer, PeerUID: peerUID, Lookup: lookup, Start: start, Chown: func(f *os.File, o Owner) error { return f.Chown(o.UID, o.GID) },
		Updated: watchExecutable(ctx, log), Stderr: stderr}
}

// peer is the account on the other end of a Unix socket, from the kernel,
// and whether it is in the admin group.
func peer(conn net.Conn) (Owner, bool, error) {
	uid, err := peerUID(conn)
	if err != nil {
		return Owner{}, false, err
	}
	return lookup(uid)
}

// peerUID is the uid on the other end of a Unix socket, from the kernel
// (LOCAL_PEERCRED), with no lookup.
func peerUID(conn net.Conn) (int, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errors.New("not a Unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Xucred
	var credErr error
	if err := raw.Control(func(fd uintptr) { cred, credErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED) }); err != nil {
		return 0, err
	}
	if credErr != nil {
		return 0, credErr
	}
	return int(cred.Uid), nil
}

// lookup is the account with uid, with every group it is in, and
// whether it is an administrator: in the admin group, and not root.
func lookup(uid int) (Owner, bool, error) {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return Owner{}, false, err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return Owner{}, false, err
	}
	o := Owner{UID: uid, GID: gid, Name: u.Username, Home: u.HomeDir}
	ids, err := u.GroupIds()
	if err != nil {
		return Owner{}, false, err
	}
	for _, id := range ids {
		if g, err := strconv.Atoi(id); err == nil {
			o.Groups = append(o.Groups, g)
		}
	}
	admin, err := user.LookupGroup("admin")
	if err != nil {
		return Owner{}, false, err
	}
	agid, _ := strconv.Atoi(admin.Gid)
	return o, o.UID != 0 && slices.Contains(o.Groups, agid), nil
}

// start runs this program's worker as owner in data: the environment
// launchd gave the service, with the folder, the account's own HOME and
// names, and no RUN_AS. Its output goes nowhere: it writes its own log.
func start(owner Owner, data string) (Child, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// Stopped by the service, which drains it first, never by a context.
	cmd := exec.CommandContext(context.Background(), exe, "worker") //nolint:gosec // G204: this program itself
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "WATCHMYMEDIA_WORKER_RUN_AS", "WATCHMYMEDIA_WORKER_DIR", "HOME", "USER", "LOGNAME", ChildEnv, PipeEnv:
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	pipe, conn, err := socketPair()
	if err != nil {
		return nil, err
	}
	defer func() { _ = pipe.Close() }()
	// The pipe is the child's descriptor 3, the first after standard error.
	cmd.ExtraFiles = []*os.File{pipe}
	cmd.Env = append(cmd.Env, "WATCHMYMEDIA_WORKER_DIR="+data, "HOME="+owner.Home, "USER="+owner.Name, "LOGNAME="+owner.Name, ChildEnv+"=1", PipeEnv+"=3")
	cmd.Dir = data
	groups := make([]uint32, len(owner.Groups))
	for i, g := range owner.Groups {
		groups[i] = uint32(g) //nolint:gosec // G115: a gid
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(owner.UID), Gid: uint32(owner.GID), Groups: groups}} //nolint:gosec // G115: a uid and gid
	if err := cmd.Start(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	c := &process{cmd: cmd, done: make(chan struct{}), pipe: conn}
	go func() {
		_ = cmd.Wait()
		close(c.done)
	}()
	return c, nil
}

// process is a worker started as its owner, and the service's end of its
// pipe.
type process struct {
	cmd  *exec.Cmd
	done chan struct{}
	pipe net.Conn
}

func (p *process) Pipe() net.Conn { return p.pipe }

func (p *process) Stop()                 { _ = p.cmd.Process.Signal(syscall.SIGTERM) }
func (p *process) Kill()                 { _ = p.cmd.Process.Kill() }
func (p *process) Done() <-chan struct{} { return p.done }

// watchExecutable is closed once this program's file is replaced, as an
// update of the app replaces the bundle it is in: the kernel says when the
// file it runs from is removed, renamed or written, and the path then
// names another file. A bundle moved aside whole isn't seen at once, so the
// path is also looked at every hour.
func watchExecutable(ctx context.Context, log *slog.Logger) <-chan struct{} {
	updated := make(chan struct{})
	exe, err := os.Executable()
	if err != nil {
		return updated
	}
	f, err := os.Open(exe) //nolint:gosec // G304: this program itself
	if err != nil {
		return updated
	}
	var was unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &was); err != nil {
		_ = f.Close()
		return updated
	}
	replaced := func() bool {
		var now unix.Stat_t
		return unix.Stat(exe, &now) == nil && (now.Ino != was.Ino || now.Dev != was.Dev)
	}
	events := make(chan struct{}, 1)
	if kq, err := unix.Kqueue(); err == nil {
		ev := unix.Kevent_t{Ident: uint64(f.Fd()), Filter: unix.EVFILT_VNODE, Flags: unix.EV_ADD | unix.EV_CLEAR,
			Fflags: unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE | unix.NOTE_WRITE}
		if _, err := unix.Kevent(kq, []unix.Kevent_t{ev}, nil, nil); err == nil {
			go func() {
				out := make([]unix.Kevent_t, 1)
				for {
					n, err := unix.Kevent(kq, nil, out, nil)
					if errors.Is(err, unix.EINTR) {
						continue
					}
					if err != nil {
						return
					}
					if n > 0 {
						select {
						case events <- struct{}{}:
						default:
						}
					}
				}
			}()
		}
	}
	var once sync.Once
	go func() {
		defer func() { _ = f.Close() }()
		hourly := time.NewTicker(time.Hour)
		defer hourly.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-hourly.C:
			case <-events:
				// The new file may take a moment to be in place.
				for range 12 {
					if replaced() {
						break
					}
					select {
					case <-ctx.Done():
						return
					case <-time.After(5 * time.Second):
					}
				}
			}
			if replaced() {
				log.Info("this program's file was replaced", "path", exe)
				once.Do(func() { close(updated) })
				return
			}
		}
	}()
	return updated
}
