//go:build unix

package claim

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

// PipeEnv names the descriptor a worker the service started talks to it
// on, a Unix socket: the worker says which version it needs, and the
// service says how installing it goes. Root reads nothing in the owner's
// folder, so this is how the version reaches whatever installs it as root.
//
// Each line is at most maxLine bytes:
//
//	worker to service: "want <version>", or "want" for none
//	service to worker: "state <version> <state> [<code> [<retry at> [<detail>]]]",
//	or "state" for none; the time is RFC 3339, in UTC, and "-" for none
//	before a detail
const PipeEnv = "WATCHMYMEDIA_WORKER_DAEMON_PIPE"

// maxLine is the longest line either side reads: a state line with a
// long version and every code at its longest fits.
const maxLine = 256

// token is the form of a state and an error code on the pipe.
var token = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)

// piped is a Child the service talks to over a pipe.
type piped interface {
	Pipe() net.Conn
}

// errLong is a line longer than the pipe takes, which is skipped.
var errLong = errors.New("a line longer than the pipe takes")

// readLine is the next line of r, without its end. A line longer than r's
// buffer is read to its end and left out, with errLong.
func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		for errors.Is(err, bufio.ErrBufferFull) {
			_, err = r.ReadSlice('\n')
		}
		if err == nil {
			err = errLong
		}
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(line), "\n"), nil
}

// listen reads what the worker on conn asks for until it closes, and
// hands each version it wants on to Want, once root has checked it is a
// release's at the floor or later: the worker runs as its owner, so what
// it says is checked here again, never trusted.
func (s *Service) listen(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReaderSize(conn, maxLine)
	for {
		line, err := readLine(r)
		if errors.Is(err, errLong) {
			s.log.Warn("the worker said more than the pipe takes")
			continue
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				s.log.Warn("the worker's pipe is closed", "err", err)
			}
			return
		}
		word, v, _ := strings.Cut(line, " ")
		v = floor.Bare(v)
		if word != "want" || v != "" && !floor.Reached(v) {
			s.log.Warn("the worker asked for a version that isn't installed: not a release's at "+floor.Version+" or later", "line", line)
			continue
		}
		s.mu.Lock()
		changed := s.wanted != v
		s.wanted = v
		want := s.Want
		s.mu.Unlock()
		if changed && want != nil {
			want(v)
		}
	}
}

// Tell tells the worker how installing version goes, for its status's
// update: state is one of those the worker knows (downloading,
// waiting_for_plays, installing, failed), and with failed, code is a short
// code for why, detail one that says more of it, and retryAt, when not
// zero, when it is tried again; an empty state clears it. A worker started
// later is told too.
func (s *Service) Tell(version, state, code, detail string, retryAt time.Time) error {
	version = floor.Bare(version)
	line := "state"
	if state != "" {
		if !floor.Reached(version) || !token.MatchString(state) || code != "" && !token.MatchString(code) ||
			code == "" && (!retryAt.IsZero() || detail != "") || detail != "" && !token.MatchString(detail) {
			return fmt.Errorf("not a state the worker takes: %q %q %q %q", version, state, code, detail)
		}
		line = strings.TrimSpace("state " + version + " " + state + " " + code)
		switch {
		case !retryAt.IsZero():
			line += " " + retryAt.UTC().Format(time.RFC3339)
		case detail != "":
			line += " -"
		}
		if detail != "" {
			line += " " + detail
		}
	}
	s.tellMu.Lock()
	defer s.tellMu.Unlock()
	s.mu.Lock()
	s.told = line
	conn := s.pipe
	s.mu.Unlock()
	return tell(conn, line)
}

// retell tells a worker just started on conn what Tell last said.
func (s *Service) retell(conn net.Conn) {
	s.tellMu.Lock()
	defer s.tellMu.Unlock()
	s.mu.Lock()
	line, current := s.told, s.pipe == conn
	s.mu.Unlock()
	if line != "" && current {
		_ = tell(conn, line)
	}
}

// tell writes line to conn, when there is one, giving up after a while
// rather than wait on a worker that doesn't read.
func tell(conn net.Conn, line string) error {
	if conn == nil {
		return nil
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := io.WriteString(conn, line+"\n")
	return err
}

// socketPair is a Unix socket pair: the worker's end, to start it with,
// and the service's. Neither is inherited by anything else started.
func socketPair() (child *os.File, service net.Conn, err error) {
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(fds[1]), "worker's pipe")
	defer func() { _ = f.Close() }()
	service, err = net.FileConn(f)
	if err != nil {
		_ = syscall.Close(fds[0])
		return nil, nil, err
	}
	return os.NewFile(uintptr(fds[0]), "worker's pipe"), service, nil
}

// Pipe is a worker's end of the pipe to the service that started it.
type Pipe struct {
	rw   io.ReadWriteCloser
	want chan string
}

// ChildPipe is the pipe the service gave this worker (PipeEnv), nil when
// it gave none. The variable is taken out of the environment, and the
// descriptor is kept from anything the worker starts, ffmpeg included.
func ChildPipe() (*Pipe, error) {
	v, ok := os.LookupEnv(PipeEnv)
	if !ok {
		return nil, nil
	}
	_ = os.Unsetenv(PipeEnv)
	fd, err := strconv.Atoi(v)
	if err != nil || fd < 3 {
		return nil, fmt.Errorf("%s=%q is not a descriptor the worker inherited", PipeEnv, v)
	}
	syscall.CloseOnExec(fd)
	return NewPipe(os.NewFile(uintptr(fd), "daemon's pipe")), nil
}

// NewPipe is a worker's end of the pipe on rw.
func NewPipe(rw io.ReadWriteCloser) *Pipe {
	p := &Pipe{rw: rw, want: make(chan string, 1)}
	go p.send()
	return p
}

// Want tells the service the version to install, "" for none. It never
// waits, so it may be called with locks held: a version not yet sent is
// replaced by the next.
func (p *Pipe) Want(version string) {
	select {
	case <-p.want:
	default:
	}
	p.want <- version
}

// send writes each version Want is given, until the pipe fails.
func (p *Pipe) send() {
	for v := range p.want {
		if _, err := io.WriteString(p.rw, strings.TrimSpace("want "+v)+"\n"); err != nil {
			return
		}
	}
}

// Run reads how installing goes, as the service says it, until the pipe
// closes, and hands each to state: "" for none, and a zero retryAt for
// none.
func (p *Pipe) Run(state func(version, state, code, detail string, retryAt time.Time)) {
	var once sync.Once
	defer once.Do(func() { _ = p.rw.Close() })
	r := bufio.NewReaderSize(p.rw, maxLine)
	for {
		line, err := readLine(r)
		if errors.Is(err, errLong) {
			continue
		}
		if err != nil {
			return
		}
		f := strings.Fields(line)
		if len(f) == 0 || f[0] != "state" || len(f) == 2 || len(f) > 6 {
			continue
		}
		f = append(f, "", "", "", "", "")[:6]
		var at time.Time
		if f[4] != "" && (f[4] != "-" || f[5] == "") {
			if at, err = time.Parse(time.RFC3339, f[4]); err != nil {
				continue
			}
		}
		state(f[1], f[2], f[3], f[5], at)
	}
}
