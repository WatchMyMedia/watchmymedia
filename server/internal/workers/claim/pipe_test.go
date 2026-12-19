//go:build unix

package claim

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// pipedChild is a fake worker with a pipe to the service, whose own end
// the test talks on.
type pipedChild struct {
	*fakeChild
	service net.Conn
	worker  *os.File
}

func (c *pipedChild) Pipe() net.Conn { return c.service }

// pipedHarness is a harness whose workers have pipes, and wants has each
// version the service handed on.
func pipedHarness(t *testing.T) (h *harness, workers chan *pipedChild, wants chan string) {
	t.Helper()
	h = newHarness(t, filepath.Join(shortDir(t), "w"))
	workers, wants = make(chan *pipedChild, 4), make(chan string, 16)
	h.s.Start = func(o Owner, data string) (Child, error) {
		worker, service, err := socketPair()
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = worker.Close() })
		c := &pipedChild{fakeChild: &fakeChild{owner: o, data: data, stopped: make(chan struct{})}, service: service, worker: worker}
		workers <- c
		return c, nil
	}
	h.s.Want = func(v string) { wants <- v }
	return h, workers, wants
}

func next[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("no %s", what)
	}
	var zero T
	return zero
}

func nothing[T any](t *testing.T, ch <-chan T, what string) {
	t.Helper()
	select {
	case v := <-ch:
		t.Errorf("%s: %v", what, v)
	case <-time.After(100 * time.Millisecond):
	}
}

// The worker the service starts says on its pipe which version it needs,
// and the service, as root, hands on only a release's version at the
// floor or later: the worker runs as its owner, who could make it say
// anything. What installs it says how it goes back over the pipe, which
// the worker hears as its status's update, and a worker started later is
// told too. The owner leaving takes the version back.
func TestDaemonPipe(t *testing.T) {
	t.Parallel()
	h, started, wants := pipedHarness(t)
	h.run(t.Context())
	if a := h.say("claim", robin, true); a != Claimed {
		t.Fatal(a)
	}
	w := next(t, started, "worker")
	pipe := NewPipe(w.worker)
	type said struct {
		version, state, code string
		retryAt              time.Time
	}
	heard := make(chan said, 8)
	hear := func(v, s, c string, at time.Time) { heard <- said{v, s, c, at} }
	go pipe.Run(hear)

	pipe.Want("3.3.1")
	if v := next(t, wants, "version"); v != "3.3.1" {
		t.Errorf("wanted %q", v)
	}
	pipe.Want("3.3.1")
	nothing(t, wants, "the same version again")
	for _, line := range []string{"want 3.2.2", "want v3.2.2", "want vv3.4.0", "want 3.3.1; rm -rf /", "want 3.4.0 3.5.0", "install 3.4.0", "want ../3.4.0",
		"want " + strings.Repeat("9", maxLine)} {
		if _, err := io.WriteString(w.worker, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	nothing(t, wants, "a version root doesn't install")
	// A release build's stamped version (v3.4.0, its tag) is handed on
	// bare, and is told back bare.
	if _, err := io.WriteString(w.worker, "want v3.4.0\n"); err != nil {
		t.Fatal(err)
	}
	if v := next(t, wants, "a stamped version"); v != "3.4.0" {
		t.Errorf("wanted %q", v)
	}
	if err := h.s.Tell("v3.4.0", "downloading", "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if s := next(t, heard, "a stamped state"); s.version != "3.4.0" {
		t.Errorf("heard %+v", s)
	}
	pipe.Want("3.3.1")
	if v := next(t, wants, "version"); v != "3.3.1" {
		t.Errorf("wanted %q", v)
	}

	if err := h.s.Tell("3.3.1", "downloading", "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if s := next(t, heard, "state"); s != (said{"3.3.1", "downloading", "", time.Time{}}) {
		t.Errorf("heard %+v", s)
	}
	at := time.Date(2026, 12, 19, 21, 20, 0, 0, time.UTC)
	if err := h.s.Tell("3.3.1", "failed", "signature", at.In(time.FixedZone("EST", -5*3600))); err != nil {
		t.Fatal(err)
	}
	if s := next(t, heard, "state"); s.version != "3.3.1" || s.state != "failed" || s.code != "signature" || !s.retryAt.Equal(at) {
		t.Errorf("heard %+v", s)
	}
	for _, bad := range []said{{"3.2.2", "failed", "", time.Time{}}, {"3.3.1", "Failed", "", time.Time{}}, {"3.3.1", "failed", "two words", time.Time{}},
		{"3.3.1", "failed\nstate", "", time.Time{}}, {"3.3.1", "failed", "", at}} {
		if err := h.s.Tell(bad.version, bad.state, bad.code, bad.retryAt); err == nil {
			t.Errorf("told %+v", bad)
		}
	}
	nothing(t, heard, "a state the worker doesn't take")

	// It stops by itself, and the one started next hears the last state.
	w.Kill()
	w = next(t, started, "worker started again")
	again := NewPipe(w.worker)
	go again.Run(hear)
	if s := next(t, heard, "state told again"); s.state != "failed" || s.code != "signature" || !s.retryAt.Equal(at) {
		t.Errorf("heard %+v", s)
	}
	again.Want("3.3.1")
	nothing(t, wants, "the version it wanted before")
	if err := h.s.Tell("", "", "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if s := next(t, heard, "state cleared"); s != (said{}) {
		t.Errorf("heard %+v", s)
	}

	if a := h.say("release", robin, true); a != Released {
		t.Fatal(a)
	}
	if v := next(t, wants, "version taken back"); v != "" {
		t.Errorf("released: wanted %q", v)
	}
}

// The worker's end: Want never waits, and the latest version is the one
// sent; ChildPipe takes its variable out of the environment.
func TestChildPipe(t *testing.T) {
	worker, service, err := socketPair()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = service.Close() }()
	t.Setenv(PipeEnv, "2")
	if p, err := ChildPipe(); err == nil || p != nil {
		t.Errorf("standard error taken as the pipe: %v", err)
	}
	if _, set := os.LookupEnv(PipeEnv); set {
		t.Error("the variable is still set")
	}
	p := NewPipe(worker)
	var wg sync.WaitGroup
	for _, v := range []string{"3.3.1", "3.3.2", "3.3.3"} {
		wg.Go(func() { p.Want(v) })
	}
	wg.Wait()
	p.Want("")
	_ = service.SetReadDeadline(time.Now().Add(10 * time.Second))
	var got []byte
	buf := make([]byte, 256)
	for !strings.HasSuffix(string(got), "want\n") {
		n, err := service.Read(buf)
		if err != nil {
			t.Fatalf("read %q: %v", got, err)
		}
		got = append(got, buf[:n]...)
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(got), "\n"), "\n") {
		if line != "want" && !strings.HasPrefix(line, "want 3.3.") {
			t.Errorf("sent %q", got)
		}
	}
}
