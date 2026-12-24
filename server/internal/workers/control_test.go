package workers

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

//go:embed testdata/control-status.json
var goldenStatus []byte

//go:embed testdata/control-status-minimal.json
var minimalStatus []byte

//go:embed testdata/worker-floor.txt
var floorFile string

// The floor is one release version and a newline, in the file the Mac and
// Windows apps' tests and the release workflow read, and the program's
// constant is the same.
func TestUpdateFloorFile(t *testing.T) {
	if floorFile != UpdateFloor+"\n" || !floor.Release(UpdateFloor) || strings.Contains(UpdateFloor, "-") {
		t.Errorf("testdata/worker-floor.txt holds %q, the program %q: one release version, no pre-release, and a newline", floorFile, UpdateFloor)
	}
	for v, at := range map[string]bool{"3.3.0": true, "3.3.0-beta.1": true, "3.3.1": true, "3.10.0": true, "4.0.0": true, "10.0.0": true,
		"3.2.3": false, "3.2.99": false, "2.9.9": false, "3.2.3-rc.1": false, "v3.3.0": false, "3.3": false, "": false} {
		if floor.Reached(v) != at {
			t.Errorf("floor.Reached(%q) = %v", v, !at)
		}
	}
	// A release build is stamped with its tag: bare, it is the release's
	// version, and a v is dropped once only.
	for v, bare := range map[string]string{"v3.3.0": "3.3.0", "3.3.0": "3.3.0", "vv3.3.0": "v3.3.0", "": "", "v": ""} {
		if got := floor.Bare(v); got != bare {
			t.Errorf("floor.Bare(%q) = %q, want %q", v, got, bare)
		}
	}
	if !floor.Reached(floor.Bare("v3.3.0")) || floor.Reached(floor.Bare("vv3.3.0")) || !floor.Same("v3.4.0", "3.4.0") || floor.Same("v3.4.0", "3.4.1") {
		t.Error("stamped versions compare unlike bare ones")
	}
}

// TestControlStatusGolden decodes the status every field of which the
// golden file fills, as the Mac and Windows apps' tests decode the same
// file, and writes it back the same: the three sides can't drift.
func TestControlStatusGolden(t *testing.T) {
	dec := json.NewDecoder(bytes.NewReader(goldenStatus))
	dec.DisallowUnknownFields()
	var st ControlStatus
	if err := dec.Decode(&st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if empty := emptyFields(reflect.ValueOf(st), "status"); len(empty) > 0 {
		t.Errorf("the golden status leaves out %v: fill every field, so each side decodes it", empty)
	}
	if !slices.Contains(WorkerStates, st.State) || !slices.Contains(SetupErrors, st.Error) {
		t.Errorf("state %q or error %q is not one the apps know", st.State, st.Error)
	}
	out, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(out, '\n'), goldenStatus) {
		t.Errorf("the status doesn't encode as the golden file has it:\n%s", out)
	}
}

// TestControlStatusMinimal decodes the golden file's twin, which has only
// the fields every status has: every other field is optional on each side.
// A status with nothing optional set encodes as it.
func TestControlStatusMinimal(t *testing.T) {
	dec := json.NewDecoder(bytes.NewReader(minimalStatus))
	dec.DisallowUnknownFields()
	var st ControlStatus
	if err := dec.Decode(&st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := ControlStatus{Rev: 1, State: Finding, Name: "attic"}
	if !reflect.DeepEqual(st, want) {
		t.Errorf("decoded %+v", st)
	}
	out, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(out, '\n'), minimalStatus) {
		t.Errorf("a status with nothing optional encodes as:\n%s", out)
	}
}

// emptyFields names the fields of v left at their zero value, nested
// structs' too.
func emptyFields(v reflect.Value, path string) []string {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return []string{path}
		}
		if v = v.Elem(); v.Kind() == reflect.Bool {
			return nil // present, as false says something too (autoUpdate)
		}
	}
	if v.Kind() != reflect.Struct || v.Type().PkgPath() == "time" {
		if v.IsZero() {
			return []string{path}
		}
		return nil
	}
	var out []string
	for i := range v.NumField() {
		out = append(out, emptyFields(v.Field(i), path+"."+v.Type().Field(i).Name)...)
	}
	return out
}

// The control address answers only with its token, from control.json
// readable by the worker's user alone: the status, held until it changes,
// and each change an app makes, refused with a reason it can act on.
func TestControlAddress(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := NewClient(ClientConfig{Name: "attic", Version: "test", Dir: dir, Caps: nvenc})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop, err := ServeControl(ctx, c, dir, testLog)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	// Where there are two files, the full token is in the admins' file.
	file := filepath.Join(dir, ControlFile)
	if twoControlFiles {
		file = filepath.Join(dir, ControlAdminFile)
	}
	b, err := os.ReadFile(file) //nolint:gosec // G304: the test's own file
	var info ControlInfo
	if err != nil || json.Unmarshal(b, &info) != nil || !strings.HasPrefix(info.Address, "http://127.0.0.1:") || len(info.Token) < 32 {
		t.Fatalf("control.json: %s %v", b, err)
	}
	if fi, _ := os.Stat(file); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("control.json is %v", fi.Mode())
	}
	call := func(method, path, token, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, info.Address+ControlPrefix+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b
	}
	status := func(method, path, body string) ControlStatus {
		t.Helper()
		code, b := call(method, path, info.Token, body)
		var st ControlStatus
		if code != http.StatusOK || json.Unmarshal(b, &st) != nil {
			t.Fatalf("%s %s: %d %s", method, path, code, b)
		}
		return st
	}
	refused := func(method, path, body string, want int, why string) {
		t.Helper()
		code, b := call(method, path, info.Token, body)
		var r controlRefusal
		if code != want || json.Unmarshal(b, &r) != nil || r.Error != why || r.Message == "" {
			t.Errorf("%s %s %s: %d %s, want %d %s", method, path, body, code, b, want, why)
		}
	}

	for _, token := range []string{"", "wrong"} {
		if code, _ := call(http.MethodGet, "/status", token, ""); code != http.StatusUnauthorized {
			t.Errorf("token %q: %d", token, code)
		}
	}
	st := status(http.MethodGet, "/status", "")
	if st.State != Finding || st.Name != "attic" || st.Server != nil {
		t.Errorf("the status: %+v", st)
	}

	// A request for the status after its rev is held until it changes.
	held := make(chan ControlStatus)
	go func() { held <- status(http.MethodGet, "/status?after="+strconv.FormatUint(st.Rev, 10), "") }()
	changed := status(http.MethodPost, "/settings", `{"paused":true,"maxPlays":3,"name":"Cellar"}`)
	if !changed.Paused || changed.MaxPlays != 3 || changed.Name != "Cellar" || changed.Rev <= st.Rev {
		t.Errorf("changed before it joins: %+v", changed)
	}
	if got := <-held; got.Rev <= st.Rev || got.Name != "Cellar" {
		t.Errorf("held until: %+v", got)
	}
	// On Windows the token every user may read, in control.json, reads the
	// status and is refused choosing a server.
	if twoControlFiles {
		b, err := os.ReadFile(filepath.Join(dir, ControlFile)) //nolint:gosec // G304: the test's own file
		var user ControlInfo
		if err != nil || json.Unmarshal(b, &user) != nil || user.Token == "" || user.Token == info.Token {
			t.Fatalf("the users' control.json: %s %v", b, err)
		}
		if code, _ := call(http.MethodGet, "/status", user.Token, ""); code != http.StatusOK {
			t.Errorf("the status with the users' token: %d", code)
		}
		if code, _ := call(http.MethodPost, "/server", user.Token, `{"address":"http://192.0.2.17:27587"}`); code != http.StatusForbidden {
			t.Errorf("choosing a server with the users' token: %d", code)
		}
	}

	refused(http.MethodPost, "/settings", `{"maxPlays":99}`, http.StatusUnprocessableEntity, "invalid")
	refused(http.MethodPost, "/settings", `{"name":"requests"}`, http.StatusUnprocessableEntity, "invalid")
	refused(http.MethodPost, "/settings", `{"name":`, http.StatusBadRequest, "invalid")
	refused(http.MethodPost, "/server", `{}`, http.StatusUnprocessableEntity, "invalid")
	refused(http.MethodPost, "/server", `{"address":"http://192.0.2.17:27587/api"}`, http.StatusUnprocessableEntity, "invalid")
	if st := status(http.MethodPost, "/server", `{"address":"http://192.0.2.17:27587"}`); st.State != Finding || st.Server == nil || st.Server.Address != "http://192.0.2.17:27587" {
		t.Errorf("following another server: %+v", st)
	}
	if st := status(http.MethodPost, "/ask-again", ""); st.State != Asking {
		t.Errorf("asking again: %+v", st)
	}
	if st := status(http.MethodPost, "/retest", ""); st.State != Asking {
		t.Errorf("testing again, not running: %+v", st)
	}
	if st := status(http.MethodPost, "/leave", ""); st.State != Finding || st.Server != nil {
		t.Errorf("leaving: %+v", st)
	}

	cancel()
	eventually(t, "control.json stayed once it stopped", func() bool {
		_, err := os.Stat(file)
		return errors.Is(err, os.ErrNotExist)
	})
}

// A request for the status is held up to pollWait when nothing changes,
// and answered at once when something does.
func TestControlStatusHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
		h := controlHandler(c, "token", "")
		get := func(after uint64) (ControlStatus, time.Duration) {
			req := httptest.NewRequest(http.MethodGet, ControlPrefix+"/status?after="+strconv.FormatUint(after, 10), nil)
			req.Header.Set("Authorization", "Bearer token")
			rec := httptest.NewRecorder()
			start := time.Now()
			h.ServeHTTP(rec, req)
			var st ControlStatus
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &st) != nil {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			return st, time.Since(start)
		}
		rev := c.Status().Rev
		if st, took := get(rev); took != pollWait || st.Rev != rev {
			t.Errorf("unchanged: rev %d after %v", st.Rev, took)
		}
		go func() {
			time.Sleep(time.Second)
			c.set(t.Context(), func(st *ControlStatus) { st.State = Asking })
		}()
		if st, took := get(rev); took != time.Second || st.Rev != rev+1 || st.State != Asking {
			t.Errorf("changed: %+v after %v", st, took)
		}
		if st, took := get(rev); took != 0 || st.Rev != rev+1 {
			t.Errorf("already past: rev %d after %v", st.Rev, took)
		}
	})
}

// The token every user of a Windows PC may read reads the status, changes
// settings and retests; asking again, choosing a server and leaving take
// the administrators' token.
func TestControlUserToken(t *testing.T) {
	t.Parallel()
	c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
	h := controlHandler(c, "admin", "user")
	call := func(method, path, token string) int {
		req := httptest.NewRequest(method, ControlPrefix+path, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, path := range []string{"/settings", "/retest"} {
		if status := call(http.MethodPost, path, "user"); status != http.StatusOK {
			t.Errorf("%s with the user's token: %d", path, status)
		}
	}
	if status := call(http.MethodGet, "/status", "user"); status != http.StatusOK {
		t.Errorf("the status with the user's token: %d", status)
	}
	for _, path := range []string{"/ask-again", "/server", "/leave", "/update", "/redeem"} {
		if status := call(http.MethodPost, path, "user"); status != http.StatusForbidden {
			t.Errorf("%s with the user's token: %d", path, status)
		}
	}
	if status := call(http.MethodPost, "/ask-again", "admin"); status != http.StatusOK {
		t.Errorf("asking again with the administrators' token: %d", status)
	}
	if status := call(http.MethodGet, "/status", "neither"); status != http.StatusUnauthorized {
		t.Errorf("another token: %d", status)
	}
}

// pipeListener hands a server the ends of in-memory connections.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

// dial is a connection to the server on l.
func (l *pipeListener) dial() net.Conn {
	a, b := net.Pipe()
	l.conns <- b
	return a
}

// The control address answers controlConns connections at once, gives a
// request controlReadFor to arrive whole and closes a connection idle
// for controlIdleFor. Before, a request's body could take forever and
// every connection was answered at once.
func TestControlServerLimits(t *testing.T) {
	serve := func(t *testing.T, conns int) (*pipeListener, func()) {
		ln := &pipeListener{conns: make(chan net.Conn, conns), closed: make(chan struct{})}
		// Every request counts as having shown the full token.
		srv := controlServer(t.Context(), http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			showedToken(r.Context())
			_, _ = io.Copy(io.Discard, r.Body)
		}))
		served := make(chan struct{})
		go func() {
			_ = serveControl(srv, ln)
			close(served)
		}()
		return ln, func() {
			_ = srv.Close()
			<-served
		}
	}
	read := func(c net.Conn) <-chan string {
		got := make(chan string, 1)
		go func() {
			b, _ := io.ReadAll(c)
			got <- string(b)
		}()
		return got
	}
	t.Run("connections", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ln, stop := serve(t, controlConns+4)
			// Each shows the token, one after another, and stays open.
			var ends []net.Conn
			for range controlConns {
				c := ln.dial()
				ends = append(ends, c)
				read(c)
				_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nHost: worker\r\n\r\n")
				synctest.Wait()
			}
			for range 4 {
				ends = append(ends, ln.dial())
			}
			synctest.Wait()
			if left := len(ln.conns); left != 4 {
				t.Errorf("%d connections taken at once", controlConns+4-left)
			}
			stop()
			for _, c := range ends {
				_ = c.Close()
			}
		})
	})
	t.Run("timeouts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ln, stop := serve(t, 2)
			idle, slow := ln.dial(), ln.dial()
			_, _ = io.WriteString(idle, "GET / HTTP/1.1\r\nHost: worker\r\n\r\n")
			_, _ = io.WriteString(slow, "POST / HTTP/1.1\r\nHost: worker\r\nContent-Length: 10\r\n\r\n")
			idleRead, slowRead := read(idle), read(slow)
			time.Sleep(controlIdleFor + time.Second)
			select {
			case got := <-idleRead:
				if !strings.HasPrefix(got, "HTTP/1.1 200") {
					t.Errorf("the idle connection's answer: %q", got)
				}
			default:
				t.Errorf("a connection idle for %s is still open", controlIdleFor)
			}
			time.Sleep(controlReadFor - controlIdleFor)
			select {
			case <-slowRead:
			default:
				t.Errorf("a request whose body didn't come in %s still holds its connection", controlReadFor)
			}
			stop()
			_, _ = idle.Close(), slow.Close()
		})
	})
}

// Connections that haven't shown the full token hold controlShared of the
// control address's places at most: past that, the oldest of them is
// closed to take the next. One that showed it stays, and the app's next
// connection is answered, however many are held open without it. Before,
// controlConns connections held open by any account on the machine kept
// the app out.
func TestControlKeepsAPlaceForTheApp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
		ln := &pipeListener{conns: make(chan net.Conn, controlConns+1), closed: make(chan struct{})}
		srv := controlServer(t.Context(), controlHandler(c, "token", "user"))
		served := make(chan struct{})
		go func() {
			_ = serveControl(srv, ln)
			close(served)
		}()
		// ask sends a request for the status with token on conn, and gives
		// the reply's status, or 0 when none came.
		type peer struct {
			conn net.Conn
			r    *bufio.Reader
		}
		dial := func() peer {
			conn := ln.dial()
			return peer{conn, bufio.NewReader(conn)}
		}
		ask := func(p peer, token string) <-chan int {
			got := make(chan int, 1)
			go func() {
				if _, err := io.WriteString(p.conn, "GET "+ControlPrefix+"/status HTTP/1.1\r\nHost: worker\r\nAuthorization: Bearer "+token+"\r\n\r\n"); err != nil {
					got <- 0
					return
				}
				res, err := http.ReadResponse(p.r, nil)
				if err != nil {
					got <- 0
					return
				}
				_, _ = io.Copy(io.Discard, res.Body)
				_ = res.Body.Close()
				got <- res.StatusCode
			}()
			return got
		}
		answered := func(what string, got <-chan int, want int) {
			t.Helper()
			synctest.Wait()
			select {
			case status := <-got:
				if status != want {
					t.Errorf("%s: %d", what, status)
				}
			default:
				t.Errorf("%s: not answered", what)
			}
		}
		app := dial()
		answered("the app", ask(app, "token"), http.StatusOK)
		// The rest of the places, held open: one with the users' token, which
		// any account of a Windows PC reads, the others with nothing sent.
		held := []peer{dial()}
		answered("the users' token", ask(held[0], "user"), http.StatusOK)
		for range controlConns - 2 {
			held = append(held, dial())
		}
		synctest.Wait()
		closed := make(chan struct{}, len(held))
		for _, p := range held {
			go func() {
				_, _ = io.Copy(io.Discard, p.r)
				closed <- struct{}{}
			}()
		}
		next := dial()
		answered("the app's next connection", ask(next, "token"), http.StatusOK)
		answered("the app's first connection, again", ask(app, "token"), http.StatusOK)
		if n := len(closed); n != len(held)-(controlShared-1) {
			t.Errorf("%d of %d held open without the token closed", n, len(held))
		}
		_ = srv.Close()
		<-served
		for _, p := range append(held, app, next) {
			_ = p.conn.Close()
		}
	})
}

// A held status on the users' token, as the tray of a Windows PC's
// worker service holds it, is not cut by connections that send nothing:
// those are closed to make room first, the oldest first. Before, the
// tray's was the oldest of the connections without the full token, and
// controlShared connections opened by any process cut it.
func TestControlKeepsTheUsersHeldStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
		ln := &pipeListener{conns: make(chan net.Conn, controlShared+2), closed: make(chan struct{})}
		srv := controlServer(t.Context(), controlHandler(c, "token", "user"))
		served := make(chan struct{})
		go func() {
			_ = serveControl(srv, ln)
			close(served)
		}()
		tray := ln.dial()
		r := bufio.NewReader(tray)
		status := func(after string) <-chan int {
			got := make(chan int, 1)
			go func() {
				_, _ = io.WriteString(tray, "GET "+ControlPrefix+"/status"+after+" HTTP/1.1\r\nHost: worker\r\nAuthorization: Bearer user\r\n\r\n")
				res, err := http.ReadResponse(r, nil)
				if err != nil {
					got <- 0
					return
				}
				_, _ = io.Copy(io.Discard, res.Body)
				_ = res.Body.Close()
				got <- res.StatusCode
			}()
			return got
		}
		synctest.Wait()
		if s := <-status(""); s != http.StatusOK {
			t.Fatalf("the status: %d", s)
		}
		held := status("?after=" + strconv.FormatUint(c.Status().Rev, 10))
		var silent []net.Conn
		for range controlShared {
			silent = append(silent, ln.dial())
		}
		closed := make(chan struct{}, len(silent))
		for _, s := range silent {
			go func() {
				_, _ = io.Copy(io.Discard, s)
				closed <- struct{}{}
			}()
		}
		synctest.Wait()
		cut := false
		select {
		case s := <-held:
			t.Errorf("the held status ended as %d connections sending nothing came: %d", len(silent), s)
			cut = true
		default:
		}
		if n := len(closed); n != 1 {
			t.Errorf("%d of the connections sending nothing closed, not the oldest alone", n)
		}
		if !cut {
			c.set(t.Context(), func(st *ControlStatus) { st.State = Asking })
			synctest.Wait()
			if s := <-held; s != http.StatusOK {
				t.Errorf("the held status once it changed: %d", s)
			}
		}
		_ = srv.Close()
		<-served
		for _, s := range append(silent, tray) {
			_ = s.Close()
		}
	})
}

// A request refused for its token is refused and its connection closed,
// so it holds no place while idle: one with no token or a wrong one
// (401), and one with the users' token on a route only the full token
// may use (403), whose connection was kept open before.
func TestControlRefusalClosesItsConnection(t *testing.T) {
	for _, c := range []struct {
		name, request string
		status        int
	}{
		{"a wrong token", "GET " + ControlPrefix + "/status HTTP/1.1\r\nHost: worker\r\nAuthorization: Bearer wrong\r\n\r\n", http.StatusUnauthorized},
		{"the users' token", "POST " + ControlPrefix + "/leave HTTP/1.1\r\nHost: worker\r\nAuthorization: Bearer user\r\nContent-Length: 2\r\n\r\n{}", http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
				ln := &pipeListener{conns: make(chan net.Conn, 1), closed: make(chan struct{})}
				srv := controlServer(t.Context(), controlHandler(client, "token", "user"))
				served := make(chan struct{})
				go func() {
					_ = serveControl(srv, ln)
					close(served)
				}()
				conn := ln.dial()
				after := make(chan error, 1)
				go func() {
					r := bufio.NewReader(conn)
					_, _ = io.WriteString(conn, c.request)
					res, err := http.ReadResponse(r, nil)
					if err != nil {
						after <- err
						return
					}
					_, _ = io.Copy(io.Discard, res.Body)
					_ = res.Body.Close()
					if res.StatusCode != c.status {
						t.Errorf("refused with %d, want %d", res.StatusCode, c.status)
					}
					_, err = r.ReadByte()
					after <- err
				}()
				synctest.Wait()
				select {
				case err := <-after:
					if !errors.Is(err, io.EOF) {
						t.Errorf("after the refusal: %v", err)
					}
				default:
					t.Error("the refused request's connection is still open")
				}
				_ = srv.Close()
				<-served
				_ = conn.Close()
			})
		})
	}
}

// Of the connections that sent nothing, the oldest is the one closed to
// take the next.
func TestControlClosesTheOldestSilentFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
		ln := &pipeListener{conns: make(chan net.Conn, controlShared+2), closed: make(chan struct{})}
		srv := controlServer(t.Context(), controlHandler(c, "token", "user"))
		served := make(chan struct{})
		go func() {
			_ = serveControl(srv, ln)
			close(served)
		}()
		var silent []net.Conn
		for range controlShared + 1 {
			silent = append(silent, ln.dial())
		}
		closed := make([]atomic.Bool, len(silent))
		for i, s := range silent {
			go func() {
				_, _ = io.Copy(io.Discard, s)
				closed[i].Store(true)
			}()
		}
		synctest.Wait()
		for i := range closed {
			if closed[i].Load() != (i == 0) {
				t.Errorf("connection %d of %d closed: %v", i, len(silent), closed[i].Load())
			}
		}
		_ = srv.Close()
		<-served
		for _, s := range silent {
			_ = s.Close()
		}
	})
}

// Once every shared place holds a connection that showed the users'
// token, the one closed for the next is the oldest of the session holding
// the most: another session floods, and the tray's held status in its own
// session stays until every session holds no more than the tray's one,
// which takes as many sessions as places. A session read once is not read
// again, and nothing is read before the places are full.
func TestControlClosesFromTheBusiestSession(t *testing.T) {
	ln := &pipeListener{conns: make(chan net.Conn, 64), closed: make(chan struct{})}
	l := newControlListener(ln)
	sessionOf := map[net.Conn]int64{}
	var reads []int
	l.sessions = func(conns []net.Conn) []int64 {
		reads = append(reads, len(conns))
		out := make([]int64, len(conns))
		for i, c := range conns {
			out[i] = sessionOf[c]
		}
		return out
	}
	var open []*controlConn
	connect := func(session int64) *controlConn {
		ln.dial()
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		cc := c.(*controlConn) //nolint:forcetypeassert // the listener's own
		sessionOf[cc.Conn] = session
		showedUsersToken(withControlConn(context.Background(), cc))
		open = append(open, cc)
		return cc
	}
	closed := func(c *controlConn) bool { return !slices.Contains(l.shared, c) }
	tray := connect(1)
	for range controlShared - 1 {
		connect(2)
	}
	if len(reads) != 0 {
		t.Fatalf("sessions read before the share was full: %v", reads)
	}
	for range 3 * controlShared {
		connect(2)
		if closed(tray) {
			t.Fatal("the other session's connections closed the tray's")
		}
	}
	if reads[0] != controlShared || slices.Max(reads[1:]) != 1 {
		t.Errorf("connections read %v, want %d once then each new one once", reads, controlShared)
	}
	// The second session's oldest went first each time: the newest are
	// held.
	for _, c := range open[len(open)-controlShared+1:] {
		if closed(c) {
			t.Error("a newer connection of the busy session closed before an older one")
		}
	}
	// Other sessions take places from the busiest, and the tray's goes
	// only once no session holds more than it: with one place each.
	for session := range int64(controlShared - 2) {
		connect(3 + session)
		if closed(tray) {
			t.Fatalf("closed while %d other sessions held more", session+1)
		}
	}
	connect(99)
	if !closed(tray) {
		t.Error("the tray's held its place with every session holding as many")
	}
	for _, c := range open {
		_ = c.Close()
	}
}
