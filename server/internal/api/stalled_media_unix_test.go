//go:build linux || darwin

package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"syscall"
	"testing"
	"time"

	"watchmymedia/server/internal/stallreset"
)

// sentLog is a slog.Handler that sends each record's message and
// attributes on a channel.
type sentLog chan map[string]any

func (sentLog) Enabled(context.Context, slog.Level) bool { return true }
func (h sentLog) WithAttrs([]slog.Attr) slog.Handler     { return h }
func (h sentLog) WithGroup(string) slog.Handler          { return h }
func (h sentLog) Handle(_ context.Context, r slog.Record) error {
	m := map[string]any{"msg": r.Message}
	r.Attrs(func(a slog.Attr) bool { m[a.Key] = a.Value.Any(); return true })
	h <- m
	return nil
}

func TestStalledSegmentConnectionIsReset(t *testing.T) {
	const after = 300 * time.Millisecond
	const size = 8 << 20
	logs := make(sentLog, 4)
	body := bytes.Repeat([]byte{'x'}, size)
	srv := httptest.NewUnstartedServer(resetStalledMedia(slog.New(logs), after)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(size))
		_, _ = w.Write(body)
	})))
	srv.Config.ConnContext = stallreset.WithConn
	srv.Start()
	t.Cleanup(srv.Close)

	ask := func(path string) net.Conn {
		t.Helper()
		var d net.Dialer
		conn, err := d.DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if _, err := io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		return conn
	}

	// A player that stops reading a segment part way: its connection is
	// reset, and the log says where and what the kernel saw.
	const session = "0c1d2e3f40516273"
	segment := Prefix + "/playback/" + session + "/seg00012.m4s"
	conn := ask(segment)
	select {
	case m := <-logs:
		if m["msg"] != "reset a stalled media connection" || m["session"] != session || m["path"] != segment || m["queued_bytes"] == uint64(0) {
			t.Errorf("logged %v", m)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the stalled segment's connection was not reset")
	}
	if _, err := io.ReadAll(conn); !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("client's read ended with %v, want %v", err, syscall.ECONNRESET)
	}

	// A player that stops reading a direct stream is left alone.
	_ = ask(Prefix + "/files/12/stream")
	select {
	case m := <-logs:
		t.Errorf("logged %v for a direct stream", m)
	case <-time.After(5 * after):
	}
}
