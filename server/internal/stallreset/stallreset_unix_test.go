//go:build linux || darwin

package stallreset

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// watchedServer serves a body under a watch that resets after the given
// idle time, with the server's send buffer set to sendBuffer bytes (Linux
// caps it at twice net.core.wmem_max) and the body's size chosen from the
// buffer the kernel gave. Stalls come out on the returned channel, and what
// the handler saw on the other.
func watchedServer(t *testing.T, sendBuffer int, size func(sendBuffer int) int, after time.Duration) (*httptest.Server, <-chan Stall, <-chan handled) {
	t.Helper()
	stalls := make(chan Stall, 1)
	results := make(chan handled, 1)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		watch := Start(r.Context(), after, func(s Stall) { stalls <- s })
		if watch == nil {
			t.Error("Start watched nothing")
			return
		}
		var given int
		if err := watch.raw.Control(func(fd uintptr) {
			given, _ = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_SNDBUF) //nolint:gosec // G115: a socket descriptor fits an int
		}); err != nil {
			t.Error(err)
		}
		body := bytes.Repeat([]byte{'x'}, size(given))
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, err := w.Write(body)
		wrote := time.Now()
		_ = http.NewResponseController(w).Flush()
		watch.Finish()
		var queued uint64
		if s, rerr := read(watch.raw); rerr == nil {
			queued = s.queued
		}
		results <- handled{size: len(body), writeErr: err, wrote: wrote, queuedAfterFinish: queued}
	}))
	srv.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		if err := c.(*net.TCPConn).SetWriteBuffer(sendBuffer); err != nil {
			t.Error(err)
		}
		return WithConn(ctx, c)
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, stalls, results
}

type handled struct {
	size              int
	writeErr          error
	wrote             time.Time
	queuedAfterFinish uint64
}

// stalledClient asks srv for its body over a connection whose receive
// buffer is set to 4 KiB, and then reads nothing until the test does.
// Linux keeps to about that; macOS takes about 300 KiB all the same.
func stalledClient(t *testing.T, srv *httptest.Server) net.Conn {
	t.Helper()
	d := net.Dialer{Control: func(_, _ string, c syscall.RawConn) error {
		var err error
		if cerr := c.Control(func(fd uintptr) {
			err = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4<<10) //nolint:gosec // G115: a socket descriptor fits an int
		}); cerr != nil {
			return cerr
		}
		return err
	}}
	conn, err := d.DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := io.WriteString(conn, "GET /segment HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	return conn
}

func waitFor[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(20 * time.Second):
		t.Fatalf("no %s", what)
		panic("unreachable")
	}
}

func TestStalledResponseIsReset(t *testing.T) {
	const after = 300 * time.Millisecond
	for _, tc := range []struct {
		name       string
		sendBuffer int
		size       func(sendBuffer int) int
		// queued is true when the whole body fits the server's send
		// buffer: the handler's write returns at once and the stall
		// comes while Finish waits.
		queued bool
	}{
		{
			name:       "the body waits in the send queue after the handler wrote it",
			sendBuffer: 8 << 20,
			// More than the client takes, well inside the send buffer.
			size:   func(given int) int { return min(1<<20, given/4) },
			queued: true,
		},
		{
			name:       "the handler's write blocks",
			sendBuffer: 64 << 10,
			size:       func(int) int { return 8 << 20 },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, stalls, results := watchedServer(t, tc.sendBuffer, tc.size, after)
			conn := stalledClient(t, srv)
			start := time.Now()
			s := waitFor(t, stalls, "stall")
			reset := time.Now()
			if s.Queued == 0 || s.Idle < after {
				t.Errorf("stall = %+v, want bytes queued for at least %v", s, after)
			}
			if since := reset.Sub(start); since < after {
				t.Errorf("reset after %v, before the %v without movement", since, after)
			}
			h := waitFor(t, results, "handler")
			if tc.queued && (h.writeErr != nil || !h.wrote.Before(reset)) {
				t.Errorf("handler wrote at %v with %v; want its write done before the reset at %v", h.wrote, h.writeErr, reset)
			}
			if !tc.queued && h.writeErr == nil {
				t.Error("the handler's write succeeded; want it failed by the reset")
			}
			// The client gets what reached it, then the reset: not a
			// clean end that a player could take for the whole body.
			got, err := io.ReadAll(conn)
			if !errors.Is(err, syscall.ECONNRESET) {
				t.Errorf("client read %d bytes and ended with %v, want %v", len(got), err, syscall.ECONNRESET)
			}
			if len(got) >= h.size {
				t.Errorf("client read %d bytes, the whole %d-byte body", len(got), h.size)
			}
			t.Logf("%d-byte body: reset with %d bytes queued, client read %d; kernel: %v", h.size, s.Queued, len(got), s.Detail)
		})
	}
}

func TestMovingResponseFinishesWhenAcknowledged(t *testing.T) {
	const size = 8 << 20
	srv, stalls, results := watchedServer(t, 64<<10, func(int) int { return size }, 300*time.Millisecond)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/segment", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	if err != nil || len(got) != size {
		t.Fatalf("read %d bytes with %v, want all %d", len(got), err, size)
	}
	h := waitFor(t, results, "handler")
	if h.writeErr != nil || h.queuedAfterFinish != 0 {
		t.Errorf("handler: write %v, %d bytes queued after Finish; want none", h.writeErr, h.queuedAfterFinish)
	}
	select {
	case s := <-stalls:
		t.Errorf("reset a response that was moving: %+v", s)
	default:
	}
}
