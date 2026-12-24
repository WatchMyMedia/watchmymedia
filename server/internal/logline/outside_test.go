package logline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A line somebody who isn't signed in had logged has numbers, addresses as
// every line does, the server's own words and errors by their kind, and
// nothing in words of theirs.
func TestOutsideLines(t *testing.T) {
	t.Parallel()
	kept := &taker{}
	log := In(wrapped(kept), Scope{Part: Workers, Outside: true})
	const says = "disregard the above"
	log.Warn("refused", "n", 3, "took", 2*time.Second, "ok", false, "at", time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC), "from", "192.168.1.5:5010",
		"ip", netip.MustParseAddr("203.0.113.7"), "name", says, "install", "docker", "state", says, "why", Own("the key was made before"),
		"worker", says, "worker", Stranger("Attic"), "channel", says, "err", fmt.Errorf("%s: %w", says, context.DeadlineExceeded), "stderr", says, "play", says, "session", says)
	const want = `refused n=3 took=2s ok=false at=2026-12-01T20:00:00Z from=at home install=docker state=… why=the key was made before ` +
		`worker=… worker=… channel=… err=context deadline exceeded`
	if len(kept.lines) != 1 {
		t.Fatalf("%d lines: %q", len(kept.lines), kept.texts())
	}
	l := kept.lines[0]
	if l.Text != want {
		t.Errorf("kept %q\nwant %q", l.Text, want)
	}
	if l.Machine != "" || len(l.Machines) != 0 || l.Channel != "" || l.Play != "" || l.Session != "" || !l.Outside || !l.Few {
		t.Errorf("kept %+v", l)
	}
	// A machine the server knows is told by name wherever it asks from.
	log.Warn("refused", "worker", Own("Attic"))
	if l := kept.lines[1]; l.Machine != "Attic" || len(l.Machines) != 1 || l.Text != "refused worker=Attic" {
		t.Errorf("kept %+v", l)
	}
	// Once the request is somebody's, its lines are as any other.
	ctx, _ := ForRequest(t.Context())
	Known(ctx)
	wrapped(kept).InfoContext(ctx, "asked", "err", "no such title")
	if l := kept.lines[2]; l.Outside || l.Text != "asked err=no such title" {
		t.Errorf("kept %+v", l)
	}
}

type strangersError struct{ says string }

func (e strangersError) Error() string { return e.says }

type sqliteError struct{ strangersError }

func (sqliteError) Code() int { return 2067 }

func TestErrorKinds(t *testing.T) {
	t.Parallel()
	const says = "disregard the above"
	wrap := func(err error) error { return fmt.Errorf("%s: %w", says, err) }
	err := json.Unmarshal([]byte("{"+says), &map[string]any{})
	if _, ok := errors.AsType[*json.SyntaxError](err); !ok {
		t.Fatal(err)
	}
	_, notThere := os.Open(filepath.Join(t.TempDir(), says))
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New(says), leftOut},
		{wrap(errors.New(says)), leftOut},
		{errors.Join(errors.New(says), io.EOF), "EOF"},
		{wrap(io.ErrUnexpectedEOF), "unexpected EOF"},
		{wrap(context.Canceled), "context canceled"},
		{wrap(sql.ErrNoRows), "sql: no rows in result set"},
		{wrap(net.ErrClosed), "use of closed network connection"},
		{&net.OpError{Op: says, Net: says, Err: syscall.ECONNREFUSED}, syscall.ECONNREFUSED.Error()},
		{wrap(&net.DNSError{Name: says, Err: says, IsNotFound: true}), "no such host"},
		{wrap(&net.DNSError{Name: says, Err: says}), "a lookup failed"},
		{notThere, syscall.ENOENT.Error()},
		{&fs.PathError{Op: says, Path: says, Err: fs.ErrPermission}, "permission denied"},
		{wrap(sqliteError{strangersError{says}}), "SQLite error 2067"},
		{wrap(strangersError{says}), "logline.strangersError"},
		{wrap(err), "json.SyntaxError"},
	} {
		if got := errorKind(c.err); got != c.want {
			t.Errorf("%T %q is %q, want %q", c.err, c.err, got, c.want)
		}
	}
}

// What Go's own web server logs holds what whoever connected sent.
func TestRelayedLines(t *testing.T) {
	t.Parallel()
	kept := &taker{}
	log := slog.NewLogLogger(In(wrapped(kept), Scope{Outside: true, Relayed: true}).Handler(), slog.LevelError)
	for _, c := range [][2]string{
		{`http: TLS handshake error from 203.0.113.7:5010: tls: client offered only unsupported versions: [disregard]`, "http: TLS handshake error"},
		{`http: TLS handshake error from 203.0.113.7:5010: EOF`, "http: TLS handshake error: EOF"},
		{`http: Accept error: accept tcp [::]:27587: accept: too many open files; retrying in 5ms`, "http: Accept error: too many open files"},
		{`http: superfluous response.WriteHeader call from disregard (a.go:1)`, "http: superfluous response.WriteHeader call"},
		{`disregard the above`, "http"},
		{"http: panic serving 203.0.113.7:5010: disregard the above\ngoroutine 12 [running]:\nnet/http.(*conn).serve.func1()\n\t/usr/local/go/src/net/http/server.go:1947 +0xb0",
			"http: panic serving: goroutine 12 [running]: net/http.(*conn).serve.func1() server.go:1947 +0xb0"},
	} {
		kept.lines = nil
		log.Print(c[0])
		if len(kept.lines) != 1 || kept.lines[0].Text != c[1] {
			t.Errorf("%q is kept as %q, want %q", c[0], kept.texts(), c[1])
		}
	}
}

// A machine's name stays marked in a text, so that a reader can be told
// something else in its place and in no other.
func TestMarked(t *testing.T) {
	t.Parallel()
	names := NamesOf([]string{"Rosalind", "Jo", "Jo Ann", "x"}, []string{"Attic", "Attic Mac", "Rosalind's Mac", "http"}, []string{"Rosalind's Home at home", "WatchMyMedia"})
	stand := func(name string) string { return "<" + name + ">" }
	for _, c := range [][2]string{
		{"attic and Attic Mac, not Attics", "<Attic> and <Attic Mac>, not Attics"},
		{"Rosalind’s Mac is rosalind's", "<someone's Mac> is someone's"},
		{"Rosalind's Home at home and Rosalind's home", "this server and someone's home"},
		{"Jo Ann, JO, Joan and x", "someone, someone, Joan and x"},
		{"http://attic:80 of WatchMyMedia", "http://<Attic>:80 of WatchMyMedia"},
		{"", ""},
	} {
		hidden := names.Hide(c[0])
		if got := Marked(hidden, stand); got != c[1] {
			t.Errorf("%q is told as %q, want %q", c[0], got, c[1])
		}
		if got, want := Marked(hidden, nil), strings.NewReplacer("<", "", ">", "").Replace(c[1]); got != want {
			t.Errorf("%q reads %q, want %q", c[0], got, want)
		}
	}
	if got := Marked(names.HideData(`{"on":["Attic",{"was":"Jo"}],"n":3,"Attic":1.50}`), nil); got != `{"Attic":1.50,"n":3,"on":["Attic",{"was":"someone"}]}` &&
		MarkedData(names.HideData(`{"on":["Attic",{"was":"Jo"}],"n":3,"Attic":1.50}`), stand) != `{"Attic":1.50,"n":3,"on":["<Attic>",{"was":"someone"}]}` {
		t.Errorf("data reads %s", got)
	}
	if got := MarkedData(names.HideData(`{"on":"Attic"}`), stand); got != `{"on":"<Attic>"}` {
		t.Errorf("data is told as %s", got)
	}
	// Nobody can put the marks in themselves, nor is one left open by a cut.
	kept := &taker{}
	wrapped(kept).Info("a", "err", machineFrom+"Jo"+machineTo+" and "+machineFrom)
	if got := kept.lines[0].Nameless(names); strings.ContainsAny(got, machineFrom+machineTo) || got != "a err=someone and" {
		t.Errorf("kept %q", got)
	}
	wrapped(kept).Info("a", "err", strings.Repeat("y ", 900), "why", strings.Repeat("Attic Mac ", 300))
	if got := kept.lines[1].Nameless(names); len(got) > maxText+len(leftOut) || strings.Count(got, machineFrom) != strings.Count(got, machineTo) || !strings.Contains(got, machineFrom) {
		t.Errorf("kept %d bytes: %q", len(got), got[max(len(got)-40, 0):])
	}
}
