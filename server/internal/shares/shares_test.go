package shares

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"watchmymedia/server/internal/logline"
)

func TestSplit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in          string
		host, share string
		ok          bool
	}{
		{`\\media-nas\Movies`, "media-nas", "Movies", true},
		{`\\media-nas\Movies\Film (2001)`, "media-nas", "Movies", true},
		{`//media-nas/TV`, "media-nas", "TV", true},
		{`\\media-nas`, "", "", false},
		{`\\media-nas\`, "", "", false},
		{`\\?\C:\Movies`, "", "", false},
		{`\\.\pipe\x`, "", "", false},
		{`C:\Movies`, "", "", false},
		{`/srv/movies`, "", "", false},
	} {
		host, share, ok := Split(c.in)
		if host != c.host || share != c.share || ok != c.ok {
			t.Errorf("Split(%q) = %q, %q, %v; want %q, %q, %v", c.in, host, share, ok, c.host, c.share, c.ok)
		}
	}
	if d := DriveLetter(`z:\Movies`); d != "Z:" {
		t.Errorf("DriveLetter = %q", d)
	}
	if d := DriveLetter(`\\nas\x`); d != "" {
		t.Errorf("DriveLetter of a share = %q", d)
	}
}

func TestKindOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err      error
		signedIn bool
		want     Kind
	}{
		{syscall.Errno(errLogonFailure), false, KindSignIn},
		{syscall.Errno(errLogonFailure), true, KindRefused},
		{syscall.Errno(errAccessDenied), false, KindSignIn},
		{fmt.Errorf("open: %w", os.ErrPermission), false, KindSignIn},
		{syscall.Errno(errNetPathNotFound), true, KindOffline},
		{syscall.Errno(errHostUnreachable), false, KindOffline},
		{syscall.Errno(errNetNameDeleted), true, KindOffline},
		{syscall.Errno(errBadNetName), true, KindNoShare},
		{syscall.Errno(errSessionConflict), true, KindConflict},
		{errors.New("something"), true, KindOther},
	} {
		if got := kindOf(c.err, c.signedIn); got != c.want {
			t.Errorf("kindOf(%v, %v) = %s, want %s", c.err, c.signedIn, got, c.want)
		}
	}
}

func TestErrorWords(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		e    Error
		want string
	}{
		{Error{Kind: KindSignIn, Host: "media-nas"}, `\\media-nas didn't let the server in`},
		{Error{Kind: KindRefused, Host: "media-nas", User: "wmm-reader"}, `\\media-nas refused the server's password`},
		{Error{Kind: KindOffline, Host: "media-nas"}, `\\media-nas didn't answer`},
		{Error{Kind: KindNoShare, Host: "media-nas", Share: "Films"}, `\\media-nas has no share named Films`},
		{Error{Kind: KindOther, Host: "media-nas"}, `\\media-nas couldn't be reached`},
		{Error{Kind: KindConflict, Host: "media-nas"}, `Windows is already signed in to \\media-nas as another user`},
	} {
		if got := c.e.Error(); got != c.want {
			t.Errorf("%s: %q, want %q", c.e.Kind, got, c.want)
		}
		if kept := logline.Clean(c.e.Error()); strings.Contains(kept, "media-nas") || strings.Contains(kept, "wmm-reader") {
			t.Errorf("%s: a line of the log keeps %q", c.e.Kind, kept)
		}
	}
}

// fakeWindows stands in for WNetAddConnection2 and friends: one user per
// host in the logon session, a password per user, hosts that are off.
type fakeWindows struct {
	passwords map[string]string // user -> password
	off       map[string]bool   // lower-cased host
	sessions  map[string]string // lower-cased host -> user signed in
	remotes   map[string]bool   // lower-cased remote
	connects  int
	statErr   error
	pinned    map[string]bool // hosts whose session the server can't drop
}

func newFake() *fakeWindows {
	return &fakeWindows{passwords: map[string]string{"wmm-reader": "right horse", "other": "x"}, off: map[string]bool{}, sessions: map[string]string{}, remotes: map[string]bool{}}
}

func (f *fakeWindows) connect(remote, user string, password Secret) error {
	f.connects++
	host, _, _ := Split(remote)
	h := strings.ToLower(host)
	if f.off[h] {
		return syscall.Errno(errNetPathNotFound)
	}
	if u, ok := f.sessions[h]; ok && u != user {
		return syscall.Errno(errSessionConflict)
	}
	if f.passwords[user] != password.Reveal() {
		return syscall.Errno(errLogonFailure)
	}
	f.sessions[h] = user
	f.remotes[strings.ToLower(remote)] = true
	return nil
}

func (f *fakeWindows) cancel(remote string) error {
	delete(f.remotes, strings.ToLower(remote))
	host, _, _ := Split(remote)
	h := strings.ToLower(host)
	for r := range f.remotes {
		if strings.HasPrefix(r, `\\`+h+`\`) {
			return nil
		}
	}
	if !f.pinned[h] {
		delete(f.sessions, h)
	}
	return nil
}

func (f *fakeWindows) stat(string) error { return f.statErr }

// reverseSealer stands in for DPAPI: what it keeps is not the password.
type reverseSealer struct{}

func (reverseSealer) seal(b []byte) ([]byte, error) { return reversed(b), nil }
func (reverseSealer) open(b []byte) ([]byte, error) { return reversed(b), nil }

func reversed(b []byte) []byte {
	out := make([]byte, len(b))
	for i := range b {
		out[len(b)-1-i] = b[i]
	}
	return out
}

func open(t *testing.T, dir string, f *fakeWindows, log *bytes.Buffer) *Manager {
	t.Helper()
	m, err := Open(Options{DataDir: dir, Account: `NT SERVICE\WatchMyMedia`, Log: slog.New(slog.NewTextHandler(log, nil)), connector: f, sealer: reverseSealer{}, stat: f.stat})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSignInKeptAndNeverSaid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := newFake()
	var log bytes.Buffer
	m := open(t, dir, f, &log)
	ctx := context.Background()

	// A wrong password is refused and nothing is kept.
	_, err := m.Put(ctx, `\\media-nas\Movies`, "wmm-reader", NewSecret("wrong"))
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindRefused || err.Error() != `\\media-nas refused the server's password` {
		t.Fatalf("wrong password: %v", err)
	}
	if len(m.List()) != 0 {
		t.Fatalf("a refused sign-in was kept: %v", m.List())
	}
	if p := m.Problem(`\\media-nas\Movies\A Film`); p == nil || p.Kind != KindRefused {
		t.Fatalf("problem after a refusal = %v", p)
	}

	s, err := m.Put(ctx, `\\media-nas\Movies`, " wmm-reader ", NewSecret("right horse"))
	if err != nil || s != (SignIn{Host: "media-nas", User: "wmm-reader"}) {
		t.Fatalf("Put = %v, %v", s, err)
	}
	if p := m.Problem(`\\media-nas\Movies`); p != nil {
		t.Fatalf("problem left after signing in: %v", p)
	}
	if got, ok := m.For("MEDIA-NAS"); !ok || got.User != "wmm-reader" {
		t.Fatalf("For = %v, %v", got, ok)
	}

	// Read again, as at the next start: the sign-in is there, and works.
	m2 := open(t, dir, newFake(), &log)
	if l := m2.List(); len(l) != 1 || l[0] != s {
		t.Fatalf("after reopening: %v", l)
	}
	if err := m2.Reach(ctx, `\\media-nas\TV\Show`); err != nil {
		t.Fatalf("Reach with the kept sign-in: %v", err)
	}

	// The password is in no file as typed, and in no log line.
	b, err := os.ReadFile(filepath.Join(dir, Dir, file))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("right horse")) || bytes.Contains(log.Bytes(), []byte("right horse")) || bytes.Contains(log.Bytes(), []byte("wrong")) {
		t.Fatalf("password written out:\nfile %s\nlog %s", b, log.String())
	}
	if !strings.Contains(log.String(), `msg="share: sign in" share=\\media-nas user=wmm-reader`) ||
		!strings.Contains(log.String(), `msg="share: sign-in refused" share=\\media-nas`) {
		t.Fatalf("log lines missing:\n%s", log.String())
	}
	if fmt.Sprint(NewSecret("right horse")) != redacted || fmt.Sprintf("%#v", NewSecret("x")) == "x" {
		t.Fatal("a Secret printed itself")
	}
}

func TestChangingTheUserDropsTheOldConnections(t *testing.T) {
	t.Parallel()
	f := newFake()
	var log bytes.Buffer
	m := open(t, t.TempDir(), f, &log)
	ctx := context.Background()
	if _, err := m.Put(ctx, `\\media-nas\Movies`, "wmm-reader", NewSecret("right horse")); err != nil {
		t.Fatal(err)
	}
	if err := m.Reach(ctx, `\\media-nas\TV`); err != nil {
		t.Fatal(err)
	}
	// Windows holds one user a computer: the server drops its own
	// connections to media-nas before signing in as someone else.
	if _, err := m.Put(ctx, `\\media-nas\Movies`, "other", NewSecret("x")); err != nil {
		t.Fatalf("changing the user: %v", err)
	}
	if f.sessions["media-nas"] != "other" {
		t.Fatalf("signed in as %q", f.sessions["media-nas"])
	}
}

func TestConflictWithAConnectionTheServerDidntMake(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.sessions["media-nas"] = "someone-else"
	f.pinned = map[string]bool{"media-nas": true} // and it isn't let go
	var log bytes.Buffer
	m := open(t, t.TempDir(), f, &log)
	_, err := m.Put(context.Background(), `\\media-nas\Movies`, "wmm-reader", NewSecret("right horse"))
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindConflict {
		t.Fatalf("Put = %v, want a conflict", err)
	}
	if f.connects != 2 {
		t.Fatalf("tried %d times, want once more after dropping connections", f.connects)
	}
}

func TestReachSignsInAgainAfterTheNASRestarts(t *testing.T) {
	t.Parallel()
	f := newFake()
	var log bytes.Buffer
	m := open(t, t.TempDir(), f, &log)
	ctx := context.Background()
	if _, err := m.Put(ctx, `\\media-nas\Movies`, "wmm-reader", NewSecret("right horse")); err != nil {
		t.Fatal(err)
	}
	n := f.connects
	if err := m.Reach(ctx, `\\media-nas\Movies`); err != nil || f.connects != n {
		t.Fatalf("Reach of a working connection: %v, connects %d -> %d", err, n, f.connects)
	}

	// Off: the share can't be read, and the sign-in can't connect.
	f.statErr = syscall.Errno(errNetNameDeleted)
	f.off["media-nas"] = true
	err := m.Reach(ctx, `\\media-nas\Movies`)
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindOffline || err.Error() != `\\media-nas didn't answer` {
		t.Fatalf("Reach while off = %v", err)
	}
	// Back: it connects again.
	f.off["media-nas"] = false
	f.statErr = nil
	if err := m.Reach(ctx, `\\media-nas\Movies`); err != nil {
		t.Fatalf("Reach after the restart: %v", err)
	}
	if m.Problem(`\\media-nas\Movies`) != nil {
		t.Fatal("problem kept after reconnecting")
	}
}

func TestRemove(t *testing.T) {
	t.Parallel()
	f := newFake()
	var log bytes.Buffer
	dir := t.TempDir()
	m := open(t, dir, f, &log)
	ctx := context.Background()
	if _, err := m.Put(ctx, `\\media-nas\Movies`, "wmm-reader", NewSecret("right horse")); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("Media-NAS"); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 0 || len(f.remotes) != 0 {
		t.Fatalf("left after Remove: %v, %v", m.List(), f.remotes)
	}
	if l := open(t, dir, f, &log).List(); len(l) != 0 {
		t.Fatalf("removed sign-in read again: %v", l)
	}
}

func TestClassify(t *testing.T) {
	t.Parallel()
	f := newFake()
	var log bytes.Buffer
	m := open(t, t.TempDir(), f, &log)
	e := m.Classify(`\\media-nas\Movies`, syscall.Errno(errAccessDenied))
	if e == nil || e.Kind != KindSignIn || e.Error() != `\\media-nas didn't let the server in` {
		t.Fatalf("Classify = %v", e)
	}
	if e := m.Classify(`C:\Movies`, syscall.Errno(errAccessDenied)); e != nil {
		t.Fatalf("a local folder classified as a share: %v", e)
	}
}

func TestNotAServiceKeepsNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m, err := Open(Options{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if m.Service() || len(m.List()) != 0 || m.Reach(context.Background(), `\\nas\x`) != nil || m.Classify(`\\nas\x`, syscall.Errno(5)) != nil {
		t.Fatal("a server that isn't a service used sign-ins")
	}
	if _, err := m.Put(context.Background(), `\\nas\x`, "u", NewSecret("p")); err == nil {
		t.Fatal("Put on a server that isn't a service")
	}
	if _, err := os.Stat(filepath.Join(dir, Dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder made: %v", err)
	}
	var nilManager *Manager
	if nilManager.Service() || nilManager.Account() != "" {
		t.Fatal("nil manager")
	}
}

// With no sign-in, a share the service's account isn't let into is a
// share's problem that asks for one, and the computer not answering says
// so; a share it may read needs nothing.
func TestReachWithoutASignIn(t *testing.T) {
	f := &fakeWindows{}
	var log bytes.Buffer
	m := open(t, t.TempDir(), f, &log)
	ctx := context.Background()
	f.statErr = syscall.Errno(errAccessDenied)
	err := m.Reach(ctx, `\\media-nas\Movies\Films`)
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindSignIn || err.Error() != `\\media-nas didn't let the server in` {
		t.Fatalf("no sign-in: %v", err)
	}
	if p := m.Problem(`\\media-nas\Movies`); p == nil || p.Kind != KindSignIn {
		t.Fatalf("problem %v", p)
	}
	f.statErr = syscall.Errno(errNetPathNotFound)
	if e, ok := errors.AsType[*Error](m.Reach(ctx, `\\media-nas\Movies`)); !ok || e.Kind != KindOffline {
		t.Fatalf("offline: %v", e)
	}
	f.statErr = nil
	if err := m.Reach(ctx, `\\media-nas\Movies`); err != nil || m.Problem(`\\media-nas\Movies`) != nil {
		t.Fatalf("readable: %v, %v", err, m.Problem(`\\media-nas\Movies`))
	}
}

// A folder the folder check found closed to the service is among the
// unreadable while it is being added: once a library has it, as the
// library's; once readable, it is forgotten; and after a quarter of an
// hour it is dropped.
func TestClosedFoldersWhileAdding(t *testing.T) {
	var log bytes.Buffer
	m := open(t, t.TempDir(), newFake(), &log)
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return at }
	closed := map[string]bool{`C:\Users\Sam\Videos\Family`: true, `D:\Movies`: true}
	refused := func(p string) bool { return closed[p] }
	m.NoteClosed(`C:\Users\Sam\Videos\Family`)
	m.NoteClosed(`d:\movies`)
	lib := []LocalFolder{{Path: `D:\Movies`, LibraryID: 3}}
	got := m.WithClosed(lib)
	if len(got) != 2 || got[0] != lib[0] || got[1] != (LocalFolder{Path: `C:\Users\Sam\Videos\Family`}) {
		t.Fatalf("with closed %+v", got)
	}
	unreadable, _ := m.Unreadable(got, refused)
	if len(unreadable) != 2 {
		t.Fatalf("unreadable %+v", unreadable)
	}
	delete(closed, `C:\Users\Sam\Videos\Family`)
	at = at.Add(time.Minute) // past the half minute the answer is kept
	_, back := m.Unreadable(m.WithClosed(lib), refused)
	if len(back) != 1 || back[0].Path != `C:\Users\Sam\Videos\Family` || back[0].LibraryID != 0 {
		t.Fatalf("back %+v", back)
	}
	m.Opened(back[0].Path)
	if got := m.WithClosed(nil); len(got) != 1 || got[0].Path != `d:\movies` {
		t.Fatalf("after opening %+v", got)
	}
	at = at.Add(closedFor)
	if got := m.WithClosed(nil); len(got) != 0 {
		t.Fatalf("after a quarter of an hour %+v", got)
	}
	var none *Manager
	none.NoteClosed(`C:\x`)
	none.Opened(`C:\x`)
	if got := none.WithClosed(lib); len(got) != 1 {
		t.Fatalf("no service %+v", got)
	}
}
