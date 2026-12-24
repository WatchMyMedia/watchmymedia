package workers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// serverID is the ID the test servers say they have.
const serverID = "5f0c2a9e-3b7d-4e61-9a8f-2c4d6e8f0a1b"

// front is the pool's server as a worker finds it: GET /api/server says
// its ID, name and version, and the rest goes to the pool's routes.
func (p *pool) front(t *testing.T) string {
	t.Helper()
	routes := p.http.Config.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/server" {
			_ = json.NewEncoder(w).Encode(map[string]string{"id": serverID, "name": "Robin's Server", "version": "test"})
			return
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// An approval made on a page on the machine that asks finishes there: the
// app hands the page's grant to the control address, which signs it with
// the request's key and sends it. A request that isn't the one the machine
// waits for is refused as not_mine with nothing sent, and a grant the
// server refuses is said as grant_refused.
func TestRedeemOnTheMachine(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	routes := p.http.Config.Handler
	var redeems atomic.Int32
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/server" {
			_ = json.NewEncoder(w).Encode(map[string]string{"id": serverID, "name": "Robin's Server", "version": "test"})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/redeem") {
			redeems.Add(1)
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	dir := t.TempDir()
	c := runWorker(t, ClientConfig{Server: front.URL, KeyFile: filepath.Join(dir, "key"), Name: "Den PC", Install: InstallWindowsService,
		System: System{OS: "windows", Arch: "amd64"}, Dir: dir, Caps: nvenc})
	h := controlHandler(c, "admin", "user")
	redeem := func(request, grant string) (int, controlRefusal) {
		t.Helper()
		body, _ := json.Marshal(RedeemRequest{Request: request, Grant: grant})
		req := httptest.NewRequest(http.MethodPost, ControlPrefix+"/redeem", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var why controlRefusal
		_ = json.Unmarshal(rec.Body.Bytes(), &why)
		return rec.Code, why
	}

	// Before it asks: nothing of its own to redeem.
	if status, why := redeem("anything", "grant"); status != http.StatusConflict || why.Error != "not_mine" {
		t.Errorf("before asking: %d %+v", status, why)
	}
	st := waitStatus(t, c, "asking", inState(Waiting))
	r, err := p.srv.RequestByCode(st.Code)
	if err != nil {
		t.Fatal(err)
	}
	grant, _, err := p.srv.Grant(r.ID, "Robin")
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"", "another", strings.ToUpper(r.ID)} {
		if status, why := redeem(other, grant); status != http.StatusConflict || why.Error != "not_mine" {
			t.Errorf("request %q: %d %+v", other, status, why)
		}
	}
	if n := redeems.Load(); n != 0 {
		t.Fatalf("%d redeems sent for requests that aren't the machine's", n)
	}
	if status, why := redeem(r.ID, grant+"x"); status != http.StatusForbidden || why.Error != "grant_refused" {
		t.Errorf("a grant not given: %d %+v", status, why)
	}
	if status, why := redeem(r.ID, grant); status != http.StatusOK {
		t.Fatalf("redeeming: %d %+v", status, why)
	}
	st = waitStatus(t, c, "joining", inState(Joined))
	if st.Name != "Den PC" || st.Code != "" {
		t.Errorf("joined: %+v", st)
	}
	if w := p.worker(t, "Den PC"); !w.OwnKey || w.ApprovedBy != "Robin" || w.ApprovedAt.IsZero() {
		t.Errorf("approved: %+v", w)
	}
	if status, why := redeem(r.ID, grant); status != http.StatusConflict || why.Error != "not_mine" {
		t.Errorf("once joined: %d %+v", status, why)
	}
}

// runWorker runs a worker set up as cfg until the test ends.
func runWorker(t *testing.T, cfg ClientConfig) *Client {
	t.Helper()
	if cfg.Version == "" {
		cfg.Version = "test"
	}
	if cfg.Log == nil {
		cfg.Log = testLog
	}
	c := NewClient(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if err := c.Run(ctx); ctx.Err() == nil {
			t.Errorf("the worker stopped: %v", err)
		}
	}()
	t.Cleanup(func() { cancel(); <-stopped })
	return c
}

// waitStatus waits up to 30 s for the worker's status to be as ok says,
// following it as an app does: a request held until the status changes.
func waitStatus(t *testing.T, c *Client, what string, ok func(ControlStatus) bool) ControlStatus {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	st := c.Status()
	for !ok(st) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: the status is %+v", what, st)
		}
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		st = c.StatusAfter(ctx, st.Rev, time.Until(deadline))
		cancel()
	}
	return st
}

// inState is ok for waitStatus when the status is in state.
func inState(state WorkerState) func(ControlStatus) bool {
	return func(st ControlStatus) bool { return st.State == state }
}

// A machine with no key makes its own, asks with it, shows its code, and
// once an admin approves it joins, proving itself with the key, and
// changes its settings on the server; leaving, it is removed and forgets
// the key and the server. All over HTTP, as a worker and its server talk.
func TestWorkerAsksAndJoins(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	addr := p.front(t)
	logs := &records{next: testLog.Handler()}
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "keys", "key")
	const name = "Robin's Mac mini"
	c := runWorker(t, ClientConfig{Server: addr, KeyFile: keyFile, Name: name, Install: InstallDeb, System: System{OS: "linux", Arch: "amd64"},
		Dir: dir, Caps: nvenc, Log: slog.New(logs)})

	st := waitStatus(t, c, "asking", inState(Waiting))
	if len(st.Code) != codeLength || st.ExpiresAt == nil || st.Server == nil || *st.Server != (ServerRef{ID: serverID, Name: "Robin's Server", Address: addr, Version: "test"}) {
		t.Fatalf("waiting: %+v %+v", st, st.Server)
	}
	// Three plain lines say where it found the server, its code, and
	// where to approve it.
	want := askingLines(ServerRef{Name: "Robin's Server", Address: addr}, name, st.Code)
	if host := strings.TrimPrefix(addr, "http://"); want[0] != "Found Robin's Server at "+host {
		t.Errorf("the first line: %q", want[0])
	}
	logs.mu.Lock()
	at := slices.IndexFunc(logs.all, func(r slog.Record) bool { return r.Message == want[0] })
	said := at >= 0 && at+2 < len(logs.all) && logs.all[at+1].Message == want[1] && logs.all[at+2].Message == want[2]
	logs.mu.Unlock()
	if !said {
		t.Errorf("the log doesn't have %q", want)
	}
	r, err := p.srv.RequestByCode(st.Code)
	if err != nil || r.Name != name || r.Install != InstallDeb || r.System.OS != "linux" || r.System.GPU != "NVIDIA" {
		t.Fatalf("the request: %+v %v", r, err)
	}
	// The status names the request as the server's admins see it, which
	// an approval link names and redeem takes.
	if st.Request != r.ID || !requestID(st.Request) {
		t.Errorf("waiting, the status's request is %q, the server's %q", st.Request, r.ID)
	}
	if _, err := p.srv.Approve(ctx, r.ID, r.Code, "admin"); err != nil {
		t.Fatal(err)
	}
	st = waitStatus(t, c, "joining", inState(Joined))
	if st.Name != name || st.Encoder != "h264_nvenc" || st.GPU != "NVIDIA" || st.Code != "" || st.Request != "" || st.Error != "" || st.Update != nil || st.MeasuredPlays < 1 {
		t.Errorf("joined: %+v", st)
	}
	b, err := os.ReadFile(keyFile) //nolint:gosec // G304: the test's own file
	key := strings.TrimSpace(string(b))
	if err != nil || !strings.HasPrefix(key, OwnKeyPrefix) {
		t.Fatalf("its key file: %q %v", b, err)
	}
	if fi, _ := os.Stat(keyFile); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("its key file is %v", fi.Mode())
	}
	if saved := loadServer(dir); saved.ID != serverID || saved.Address != addr || saved.Name != "Robin's Server" {
		t.Errorf("the server it keeps: %+v", saved)
	}
	if w := p.worker(t, name); !w.OwnKey || w.Install != InstallDeb || w.System == nil || w.System.Arch != "amd64" {
		t.Errorf("listed: %+v", w)
	}

	// Settings changed on the machine reach the server, and the server's
	// own reach the machine.
	if st, err = c.ChangeSettings(ctx, SettingsChange{Paused: new(true), MaxPlays: new(3)}); err != nil || st.State != Paused || st.MaxPlays != 3 {
		t.Errorf("paused on the machine: %+v %v", st, err)
	}
	if w := p.worker(t, name); !w.Paused || w.MaxPlays == nil || *w.MaxPlays != 3 {
		t.Errorf("the server's: %+v", w)
	}
	if err := p.srv.SetPaused(ctx, name, false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, c, "taking plays again", func(st ControlStatus) bool { return st.State == Joined && !st.Paused && st.MaxPlays == 3 })
	if status, _ := p.joinBy(t, testKey, "Cellar"); status != http.StatusOK {
		t.Fatal(status)
	}
	if _, err := c.ChangeSettings(ctx, SettingsChange{Name: new("Cellar")}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("another worker's name: %v", err)
	}
	if _, err := c.ChangeSettings(ctx, SettingsChange{Name: new("requests")}); !errors.Is(err, ErrSetting) {
		t.Errorf("a name no worker may have: %v", err)
	}
	if st, err = c.ChangeSettings(ctx, SettingsChange{Name: new("Den mini")}); err != nil || st.Name != "Den mini" || p.worker(t, "Den mini").FirstSeen.IsZero() {
		t.Errorf("renamed on the machine: %+v %v", st, err)
	}

	// Leaving, it is removed with its key, and forgets both.
	st = c.Leave(ctx)
	if st.State != Finding || st.Server != nil {
		t.Errorf("left: %+v", st)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its key file once it left: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, serverFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the server it kept once it left: %v", err)
	}
	if w := p.worker(t, "Den mini"); !w.FirstSeen.IsZero() {
		t.Errorf("still listed: %+v", w)
	}
	if status, _ := p.joinAs(t, joinRequest{Key: key, Name: "Den mini", Version: "test"}, nvenc); status != http.StatusGone {
		t.Errorf("joining with its key once it left: %d", status)
	}
}

// A change made on the machine as the worker's own loop sends an earlier
// one, as when it has just joined, is sent after it, and neither twice:
// one sent again could undo what an admin changed in between.
func TestSettingsAreSentOnce(t *testing.T) {
	t.Parallel()
	sent, answer := make(chan string, 4), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent <- string(b)
		<-answer
		_ = json.NewEncoder(w).Encode(Settings{Paused: true, MaxPlays: 3, Name: "attic"})
	}))
	t.Cleanup(srv.Close)
	c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
	c.follow(t.Context(), ServerRef{ID: serverID, Address: srv.URL})
	if _, err := c.ChangeSettings(t.Context(), SettingsChange{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	c.token.Store(new("token"))
	c.joined.Store(true)
	var both sync.WaitGroup
	both.Go(func() {
		if err := c.sendNoted(t.Context()); err != nil {
			t.Error(err)
		}
	})
	if got := <-sent; got != `{"paused":true}` {
		t.Errorf("first sent %s", got)
	}
	both.Go(func() {
		if _, err := c.ChangeSettings(t.Context(), SettingsChange{MaxPlays: new(3)}); err != nil {
			t.Error(err)
		}
	})
	select {
	case got := <-sent:
		t.Errorf("sent %s before the first was answered", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(answer)
	both.Wait()
	close(sent)
	for got := range sent {
		if got != `{"maxPlays":3}` {
			t.Errorf("then sent %s", got)
		}
	}
	if st := c.Status(); !st.Paused || st.MaxPlays != 3 {
		t.Errorf("in the end: %+v", st)
	}
}

// An admin removing a machine's worker cuts it off: it says so, forgets
// its key, and asks again only when its app says to; one turned away waits
// too.
func TestWorkerRemovedAsksAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key")
	const name = "Robin's Mac mini"
	c := runWorker(t, ClientConfig{Server: p.front(t), KeyFile: keyFile, Name: name, Install: InstallMacApp, Dir: dir, Caps: nvenc})
	st := waitStatus(t, c, "asking", inState(Waiting))
	r, err := p.srv.RequestByCode(st.Code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.srv.Approve(ctx, r.ID, r.Code, "admin"); err != nil {
		t.Fatal(err)
	}
	first := st.Request
	if first != r.ID {
		t.Errorf("waiting, the status's request is %q, the server's %q", first, r.ID)
	}
	waitStatus(t, c, "joining", inState(Joined))
	if err := p.srv.Forget(ctx, name); err != nil {
		t.Fatal(err)
	}
	if st := waitStatus(t, c, "removed", inState(Removed)); st.Request != "" {
		t.Errorf("removed, the status still names request %q", st.Request)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its key file once removed: %v", err)
	}
	if st := c.AskAgain(false); st.State != Asking {
		t.Errorf("asking again: %+v", st)
	}
	st = waitStatus(t, c, "asking again", inState(Waiting))
	r, err = p.srv.RequestByCode(st.Code)
	if err != nil {
		t.Fatal(err)
	}
	if st.Request != r.ID || st.Request == first {
		t.Errorf("asking again, the status's request is %q, the server's %q, the first %q", st.Request, r.ID, first)
	}
	if err := p.srv.TurnAway(r.ID); err != nil {
		t.Fatal(err)
	}
	if st := waitStatus(t, c, "turned away", inState(TurnedAway)); st.Request != "" || st.Code != "" {
		t.Errorf("turned away, the status still names request %q (code %q)", st.Request, st.Code)
	}
}

// fakeServer is a server that answers what a worker asks before it joins,
// and counts the requests to join.
type fakeServer struct {
	id     string
	url    string
	key    ed25519.PrivateKey
	asks   atomic.Int32
	answer http.HandlerFunc
	refuse *askRefusal
	// request is the ID its requests are given, fakeRequestID when "".
	request string
	// expires is how long its requests wait, askFor when 0, and skew how
	// far its clock is from the worker's.
	expires, skew time.Duration
}

// fakeRequestID is a request's ID as the server makes them.
const fakeRequestID = "4be0a3c19d2f7e65"

// newFakeServer is a server that knows no machine: it says hello as
// unknown, and its requests wait until the test answers them.
func newFakeServer(t *testing.T, id string) *fakeServer {
	t.Helper()
	_, key := NewOwnKey()
	f := &fakeServer{id: id, key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/server", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"id": f.id, "name": "Server " + f.id, "version": "test"})
	})
	mux.HandleFunc("POST "+helloPath, func(w http.ResponseWriter, r *http.Request) {
		// As the server does: signed, over the worker's nonce.
		var req helloRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		nonceW, _ := decodeBytes(req.Nonce, nonceSize)
		machine, _ := decodeKey(req.PublicKey)
		info := serverInfo{ID: f.id, Name: "Server " + f.id, Version: "test", PublicKey: encodeKey(publicOf(f.key))}
		nonceS := newNonce()
		refuseAsk(w, http.StatusNotFound, askRefusal{Error: refusedUnknown, Message: "no such machine", Nonce: encodeBytes(nonceS), Server: &info,
			Proof: encodeBytes(ed25519.Sign(f.key, serverSays(nonceW, nonceS, publicOf(f.key), machine, outcomeUnknown, info)))})
	})
	mux.HandleFunc("POST "+askPath, func(w http.ResponseWriter, r *http.Request) {
		f.asks.Add(1)
		if f.refuse != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(f.refuse)
			return
		}
		id := cmp.Or(f.request, fakeRequestID)
		wait := cmp.Or(f.expires, askFor)
		_ = json.NewEncoder(w).Encode(askReply{ID: id, Code: "K7PX", Secret: "s", ExpiresAt: time.Now().Add(f.skew + wait), ExpiresIn: seconds(wait),
			Server: serverInfo{ID: f.id, Name: "Server " + f.id, Version: "test", PublicKey: encodeKey(publicOf(f.key))}})
	})
	mux.HandleFunc("GET "+askPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		if f.answer != nil {
			f.answer(w, r)
			return
		}
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

// announced is a Watch that finds servers, as discovery.Watch does.
func announced(servers ...*fakeServer) func(context.Context, func([]ServerRef)) error {
	return func(ctx context.Context, found func([]ServerRef)) error {
		list := make([]ServerRef, len(servers))
		for i, s := range servers {
			list[i] = ServerRef{ID: s.id, Name: "Server " + s.id, Address: s.url, Version: "test"}
		}
		found(list)
		<-ctx.Done()
		return nil
	}
}

// With no server chosen, a worker installed by a package asks the only
// one on the network, and with several waits to be told which; one an
// app started waits for the app to choose, and lists what it found. A
// worker whose server moved finds it again by its ID.
func TestWorkerFindsItsServer(t *testing.T) {
	t.Parallel()
	a, b := newFakeServer(t, "a"), newFakeServer(t, "b")

	t.Run("the only one", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		c := runWorker(t, ClientConfig{Name: "attic", Install: InstallDocker, Dir: dir, Caps: nvenc, Watch: announced(a)})
		st := waitStatus(t, c, "asking the only server", inState(Waiting))
		if st.Server == nil || st.Server.ID != "a" || st.Code != "K7PX" || len(st.Servers) != 1 {
			t.Errorf("waiting: %+v", st)
		}
		if saved := loadServer(dir); saved.ID != "a" || saved.Address != a.url {
			t.Errorf("kept: %+v", saved)
		}
	})
	t.Run("several", func(t *testing.T) {
		t.Parallel()
		logs := &records{next: testLog.Handler()}
		c := runWorker(t, ClientConfig{Name: "attic", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc, Watch: announced(a, b), Log: slog.New(logs)})
		eventually(t, "nothing says there are several", func() bool {
			return logs.find("several servers announce themselves on the local network: choose one with WATCHMYMEDIA_WORKER_SERVER", nil) != nil
		})
		if st := c.Status(); st.State != Finding || st.Server != nil || len(st.Servers) != 2 {
			t.Errorf("with several: %+v", st)
		}
	})
	t.Run("an app chooses", func(t *testing.T) {
		t.Parallel()
		f := newFakeServer(t, "c")
		c := runWorker(t, ClientConfig{Name: "attic", Install: InstallMacApp, Dir: t.TempDir(), Caps: nvenc, Watch: announced(f)})
		st := waitStatus(t, c, "listing what it found", func(st ControlStatus) bool { return len(st.Servers) == 1 })
		if st.State != Finding || st.Server != nil {
			t.Errorf("before the app chooses: %+v", st)
		}
		// Long enough for a package's worker to have chosen.
		time.Sleep(browseFor + time.Second)
		if n := f.asks.Load(); n != 0 {
			t.Fatalf("asked %d times before the app chose", n)
		}
		if _, err := c.Follow(ServerChoice{ID: "c"}); err != nil {
			t.Fatal(err)
		}
		waitStatus(t, c, "asking the server chosen", inState(Waiting))
		if _, err := c.Follow(ServerChoice{Address: "ftp://192.0.2.1"}); !errors.Is(err, ErrSetting) {
			t.Errorf("following no server's address: %v", err)
		}
	})
	t.Run("two of one ID", func(t *testing.T) {
		// Another machine posing as the server: the worker follows
		// neither, lists both, and follows the one the person chooses,
		// which later announcements don't move it from.
		t.Parallel()
		real, posing := newFakeServer(t, "e"), newFakeServer(t, "e")
		dir := t.TempDir()
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		if err := writeSecret(filepath.Join(dir, serverFile), `{"id":"e","address":"`+gone.URL+`"}`); err != nil {
			t.Fatal(err)
		}
		logs := &records{next: testLog.Handler()}
		c := runWorker(t, ClientConfig{Name: "attic", Install: InstallMacApp, Dir: dir, Caps: nvenc, Watch: announced(posing, real), Log: slog.New(logs)})
		eventually(t, "nothing says two machines are the server", func() bool {
			return logs.find("two machines announce themselves as the worker's server: it follows neither", nil) != nil
		})
		if st := c.Status(); st.State != Unreachable || len(st.Servers) != 2 || st.Server.Address != gone.URL || real.asks.Load()+posing.asks.Load() != 0 {
			t.Errorf("with two: %+v, asked %d and %d", st, real.asks.Load(), posing.asks.Load())
		}
		if _, err := c.Follow(ServerChoice{ID: "e", Address: real.url}); err != nil {
			t.Fatal(err)
		}
		st := waitStatus(t, c, "asking the one chosen", inState(Waiting))
		if st.Server.Address != real.url || posing.asks.Load() != 0 {
			t.Errorf("chosen: %+v, the other asked %d times", st.Server, posing.asks.Load())
		}
		if saved := loadServer(dir); saved.Address != real.url {
			t.Errorf("kept: %+v", saved)
		}
	})
	t.Run("moved", func(t *testing.T) {
		t.Parallel()
		f := newFakeServer(t, "d")
		dir := t.TempDir()
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		if err := writeSecret(filepath.Join(dir, serverFile), `{"id":"d","address":"`+gone.URL+`"}`); err != nil {
			t.Fatal(err)
		}
		c := runWorker(t, ClientConfig{Name: "attic", Install: InstallDeb, Dir: dir, Caps: nvenc, Watch: announced(a, f)})
		st := waitStatus(t, c, "asking it at its new address", inState(Waiting))
		if st.Server.Address != f.url {
			t.Errorf("found: %+v", st.Server)
		}
	})
}

// A request nobody approved in time, or the server refused, shows why. A
// worker an app started waits to be told to ask again; another asks again
// by itself.
func TestWorkerAskRefused(t *testing.T) {
	t.Parallel()
	expired := func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"expired"}`, http.StatusNotFound)
	}

	app := newFakeServer(t, "app")
	app.answer = expired
	c := runWorker(t, ClientConfig{Server: app.url, Name: "attic", Install: InstallWindowsApp, Dir: t.TempDir(), Caps: nvenc})
	if st := waitStatus(t, c, "expired", func(st ControlStatus) bool { return st.State == Asking && st.Error == ErrExpired }); st.Request != "" || st.Code != "" {
		t.Errorf("run out, the status still names request %q (code %q)", st.Request, st.Code)
	}
	if n := app.asks.Load(); n != 1 {
		t.Errorf("an app's worker asked %d times", n)
	}

	headless := newFakeServer(t, "headless")
	headless.answer = expired
	runWorker(t, ClientConfig{Server: headless.url, Name: "attic", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc})
	eventually(t, "a package's worker didn't ask again", func() bool { return headless.asks.Load() >= 2 })

	old := newFakeServer(t, "old")
	old.refuse = &askRefusal{Error: refusedVersion, Message: "update", ServerVersion: "3.3.1", RetryAfter: 60}
	c = runWorker(t, ClientConfig{Server: old.url, Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: t.TempDir(), Caps: nvenc})
	st := waitStatus(t, c, "refused for its version", func(st ControlStatus) bool { return st.Error == ErrVersion })
	// The version a refusal says is shown, but not one to install: the
	// refusal isn't signed.
	if st.Server == nil || st.Server.Version != "3.3.1" || st.Update != nil {
		t.Errorf("an older worker: %+v", st)
	}
	// Refused before it waits, it names no request.
	if st.Request != "" || st.Code != "" {
		t.Errorf("refused before asking, the status names request %q (code %q)", st.Request, st.Code)
	}

	// A request whose ID isn't one the server makes is none: the worker
	// doesn't wait on it, so its status never names it.
	// All at once: a worker asks again 10 s after an answer it can't use.
	type odd struct {
		srv *fakeServer
		c   *Client
	}
	var odds []odd
	for _, id := range []string{"r1", "4BE0A3C19D2F7E65", "4be0a3c19d2f7e6", "4be0a3c19d2f7e650", "4be0a3c19d2f7e6g", "../../settings/x"} {
		srv := newFakeServer(t, "odd")
		srv.request = id
		odds = append(odds, odd{srv, runWorker(t, ClientConfig{Server: srv.url, Name: "attic", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc})})
	}
	for _, o := range odds {
		eventually(t, "a worker given request "+o.srv.request+" didn't ask again", func() bool { return o.srv.asks.Load() >= 2 })
		if st := o.c.Status(); st.State == Waiting || st.Request != "" || st.Code != "" {
			t.Errorf("given request %q: %+v", o.srv.request, st)
		}
	}
}

// However a wait ends, the status names its request and code no more:
// stopping, and its time running out while the server can't be reached.
// Before, both left the code, the request and a time already past.
func TestWaitEndsWithItsRequest(t *testing.T) {
	t.Parallel()
	ended := func(st ControlStatus) bool { return st.Code == "" && st.Request == "" && st.ExpiresAt == nil }

	f := newFakeServer(t, "stopped")
	c := NewClient(ClientConfig{Server: f.url, Name: "attic", Version: "test", Install: InstallWindowsApp, Dir: t.TempDir(), Caps: nvenc, Log: testLog})
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		_ = c.Run(ctx)
		close(stopped)
	}()
	waitStatus(t, c, "waiting", inState(Waiting))
	cancel()
	<-stopped
	if st := c.Status(); st.State != Stopping || !ended(st) {
		t.Errorf("stopped while waiting: %+v", st)
	}

	gone := newFakeServer(t, "gone")
	gone.expires = 2 * time.Second
	gone.answer = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no answer", http.StatusBadGateway) }
	c = runWorker(t, ClientConfig{Server: gone.url, Name: "attic", Install: InstallWindowsApp, Dir: t.TempDir(), Caps: nvenc})
	waitStatus(t, c, "waiting", inState(Waiting))
	if st := waitStatus(t, c, "run out", func(st ControlStatus) bool { return st.State != Waiting }); st.State != Asking || st.Error != ErrExpired || !ended(st) {
		t.Errorf("run out while the server didn't answer: %+v", st)
	}
}

// signed stands in for a hello that signed the server's version v.
func signed(c *Client, v string) {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	c.provedVersionLocked(v)
}

// The status says the server's version when it isn't the worker's, older
// or newer, and that the worker takes no plays until it runs that version.
func TestStatusUpdate(t *testing.T) {
	t.Parallel()
	c := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Caps: nvenc})
	c.follow(t.Context(), ServerRef{ID: serverID, Address: "http://192.0.2.17:27587", Version: "3.3.1"})
	c.joinedNow(t.Context())
	if st := c.Status(); st.State != NeedsUpdate || st.Update != nil {
		t.Errorf("an older worker, before a hello: %+v", st)
	}
	signed(c, "3.3.1")
	if st := c.Status(); st.State != NeedsUpdate || st.Update == nil || st.Update.Version != "3.3.1" {
		t.Errorf("an older worker: %+v", st)
	}
	c = NewClient(ClientConfig{Name: "attic", Version: "3.4.0", Caps: nvenc})
	c.follow(t.Context(), ServerRef{ID: serverID, Address: "http://192.0.2.17:27587", Version: "3.3.1"})
	c.joinedNow(t.Context())
	signed(c, "3.3.1")
	if st := c.Status(); st.State != NeedsUpdate || st.Update == nil || st.Update.Version != "3.3.1" {
		t.Errorf("a newer worker: %+v", st)
	}
	c = NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Caps: x264})
	c.follow(t.Context(), ServerRef{Address: "http://192.0.2.17:27587", Version: "3.3.0"})
	c.joinedNow(t.Context())
	if st := c.Status(); st.State != Joined || st.Error != ErrNoGPU || st.GPU != "" || st.Encoder != "libx264" {
		t.Errorf("a worker on its processor: %+v", st)
	}
}

// A worker given a key and no server, as the Mac app hands its worker to
// the one that runs before login, makes nothing while it waits for its
// app, then proves the key on the server the app names, without asking;
// given a key that server doesn't know, it asks with it.
func TestWorkerGivenAKey(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	addr := p.front(t)
	start := func(key string) *Client {
		dir := t.TempDir()
		keyFile := filepath.Join(dir, "key")
		c := runWorker(t, ClientConfig{KeyFile: keyFile, Name: mac.Name, Install: InstallMacApp, Dir: dir, Caps: nvenc})
		waitStatus(t, c, "waiting for its app", inState(Finding))
		if _, err := os.Stat(filepath.Join(dir, machineFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a machine ID made while it waits: %v", err)
		}
		// The app writes the key after the program started, then names
		// the server.
		if err := writeSecret(keyFile, key); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Follow(ServerChoice{ID: serverID, Address: addr}); err != nil {
			t.Fatal(err)
		}
		return c
	}

	c := start(p.approved(t, mac))
	if st := waitStatus(t, c, "joining with the key", inState(Joined)); st.Name != mac.Name || st.Code != "" {
		t.Errorf("joined: %+v", st)
	}
	if len(p.srv.Requests()) != 0 {
		t.Error("it asked, with a key the server knows")
	}

	unknown, _ := NewOwnKey()
	c = start(unknown)
	if st := waitStatus(t, c, "asking", inState(Waiting)); len(st.Code) != codeLength {
		t.Errorf("asking: %+v", st)
	}
}

// A worker counts its request's ten minutes on its own clock, from the
// time the server says is left: a server whose clock is eleven minutes
// behind (its request ends, by its clock, a minute before the worker's
// now) still has the worker hold for the answer, and show the code until
// the ten minutes are up by the worker's clock.
func TestRequestTimedOnTheWorkersClock(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t, "behind")
	f.skew = -11 * time.Minute
	held := make(chan struct{}, 1)
	f.answer = func(_ http.ResponseWriter, r *http.Request) {
		select {
		case held <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}
	c := runWorker(t, ClientConfig{Server: f.url, Name: "attic", Install: InstallWindowsApp, Dir: t.TempDir(), Caps: nvenc})
	st := waitStatus(t, c, "waiting", inState(Waiting))
	if st.ExpiresAt == nil || st.ExpiresAt.Before(time.Now().Add(askFor-time.Minute)) {
		t.Errorf("the request runs out at %v, by the worker's clock", st.ExpiresAt)
	}
	// Followed as an app does, until the test ends.
	ctx := t.Context()
	ran := make(chan ControlStatus, 1)
	go func() {
		st := c.Status()
		for st.State == Waiting && ctx.Err() == nil {
			st = c.StatusAfter(ctx, st.Rev, time.Minute)
		}
		ran <- st
	}()
	select {
	case <-held:
	case st := <-ran:
		t.Fatalf("a request the server still holds ran out on the worker: %+v, asked %d times", st, f.asks.Load())
	}
	if n := f.asks.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

// A worker whose IPv6 address changes within its /64 while it waits has
// its held answer refused (403) at the new address, and asks again, which
// moves its request there: approved then, it hears it and joins. Before,
// it took the 403 as a failed read and held the answer again every 5 s
// until its ten minutes ran out. Its apps never see it waiting without
// its code: it is asking until it asks again, where it had shown waiting
// with no code for a second.
func TestWorkerAsksAgainOnceItsAddressMoves(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	routes := p.http.Config.Handler
	var at atomic.Value
	at.Store("[fd00:1:2:3::10]:40000")
	refused := make(chan struct{})
	refusal := sync.OnceFunc(func() { close(refused) })
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/server" {
			_ = json.NewEncoder(w).Encode(map[string]string{"id": serverID, "name": "Robin's Server", "version": "test"})
			return
		}
		r.RemoteAddr = at.Load().(string) //nolint:forcetypeassert // only strings are stored
		rec := &statusOf{ResponseWriter: w}
		routes.ServeHTTP(rec, r)
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, askPath+"/") && rec.code == http.StatusForbidden {
			refusal()
		}
	}))
	t.Cleanup(front.Close)
	c := runWorker(t, ClientConfig{Server: front.URL, Name: "attic", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc})
	st := waitStatus(t, c, "waiting", inState(Waiting))
	// What the apps see, from here until it joins.
	seen := make(chan ControlStatus, 64)
	go func() {
		defer close(seen)
		for s := st; s.State != Joined; {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			next := c.StatusAfter(ctx, s.Rev, 30*time.Second)
			cancel()
			if next.Rev == s.Rev {
				return
			}
			s = next
			seen <- s
		}
	}()
	// The address moves, and the answer held from the old one is cut.
	at.Store("[fd00:1:2:3::99]:40000")
	front.CloseClientConnections()
	select {
	case <-refused:
	case <-time.After(15 * time.Second):
		t.Fatal("no held answer was refused at the new address")
	}
	if _, err := p.srv.Approve(context.Background(), st.Request, st.Code, "admin"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, c, "joined", inState(Joined))
	if list := p.srv.Requests(); len(list) != 0 {
		t.Errorf("requests left: %+v", list)
	}
	for s := range seen {
		if s.State == Waiting && (s.Code == "" || s.ExpiresAt == nil || s.Request == "") {
			t.Errorf("the apps saw it waiting without its request: %+v", s)
		}
	}
}

// statusOf passes a response on and keeps its status.
type statusOf struct {
	http.ResponseWriter
	code int
}

func (s *statusOf) WriteHeader(code int) {
	s.code = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusOf) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
