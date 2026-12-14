//go:build windows

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestHelperHoldPort is the other program of the tests below, run as a
// process of its own: it listens on a port on 0.0.0.0 and [::], as
// PowerShell's listeners did on the CI runner, prints it, and holds it
// until its standard input closes.
func TestHelperHoldPort(t *testing.T) {
	if os.Getenv("WMM_TEST_HOLD_PORT") != "1" {
		t.Skip("run by holdPort")
	}
	l4, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l4.Close()
	port := l4.Addr().(*net.TCPAddr).Port
	if l6, err := net.Listen("tcp6", net.JoinHostPort("::", strconv.Itoa(port))); err == nil {
		defer l6.Close()
	}
	fmt.Println(port)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// holdPort starts TestHelperHoldPort and returns the port it holds until
// the test ends.
func holdPort(t *testing.T) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperHoldPort$")
	cmd.Env = append(os.Environ(), "WMM_TEST_HOLD_PORT=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("the helper said no port: %v", err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("the helper said %q", line)
	}
	go func() { _, _ = io.Copy(io.Discard, out) }()
	return port
}

func TestPortHeldByOther(t *testing.T) {
	if port := holdPort(t); !portHeldByOther(port) {
		t.Errorf("port %d, which another process listens on, counts as free", port)
	}
	own, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	if port := own.Addr().(*net.TCPAddr).Port; portHeldByOther(port) {
		t.Errorf("port %d, which only this process listens on, counts as another's", port)
	}
}

// noted passes each message logged to seen, for a test to wait on.
type noted struct{ seen chan string }

func (noted) Enabled(context.Context, slog.Level) bool { return true }
func (h noted) Handle(_ context.Context, r slog.Record) error {
	select {
	case h.seen <- r.Message:
	default:
	}
	return nil
}
func (h noted) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h noted) WithGroup(string) slog.Handler      { return h }

// A service whose port another program has waits for it, whether or not
// Windows lets its own listen succeed beside that program's, and takes
// another port when the Windows app asks.
func TestServiceWaitsForItsPortThenMoves(t *testing.T) {
	port := holdPort(t)
	was := serviceAccount
	serviceAccount = `NT SERVICE\WatchMyMedia`
	t.Cleanup(func() {
		serviceAccount = was
		select {
		case <-otherPort:
		default:
		}
	})
	dir := t.TempDir()
	seen := make(chan string, 16)
	type result struct {
		l   net.Listener
		err error
	}
	done := make(chan result, 1)
	go func() {
		l, err := listen(t.Context(), "", port, dir, slog.New(noted{seen}))
		done <- result{l, err}
	}()
	deadline := time.After(30 * time.Second)
	for waiting := false; !waiting; {
		select {
		case msg := <-seen:
			waiting = msg == "port in use by another app; waiting for it"
		case r := <-done:
			if r.l != nil {
				defer r.l.Close()
				t.Fatalf("listened on %s beside the other program, rather than waiting", r.l.Addr())
			}
			t.Fatalf("gave up rather than waiting: %v", r.err)
		case <-deadline:
			t.Fatal("no word of waiting for the port within 30 s")
		}
	}
	otherPort <- struct{}{}
	var r result
	select {
	case r = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("did not take another port within 30 s of being asked")
	}
	if r.err != nil {
		t.Fatal(r.err)
	}
	defer r.l.Close()
	moved := r.l.Addr().(*net.TCPAddr).Port
	if moved == port {
		t.Fatalf("still on port %d", port)
	}
	b, err := os.ReadFile(filepath.Join(dir, servicePortFile))
	if err != nil || strings.TrimSpace(string(b)) != strconv.Itoa(moved) {
		t.Errorf("saved port %q (%v), want %d", b, err, moved)
	}
}
