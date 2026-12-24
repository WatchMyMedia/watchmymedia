package workers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
)

// sender sends a body to a worker route, and returns the reply's status
// and body.
type sender func(path string, body []byte) (int, []byte)

// from sends as a machine at ip on the local network does.
func (p *pool) from(t *testing.T, ip string) sender {
	return fromAddr(t, p.srv, ip)
}

// fromAddr sends to srv as a machine at ip on the local network does.
func fromAddr(t *testing.T, srv *Server, ip string) sender {
	return func(path string, body []byte) (int, []byte) {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(body))
		r.RemoteAddr = ip + ":40000"
		rec := httptest.NewRecorder()
		netguard.Default().Middleware(srv).ServeHTTP(rec, r)
		return rec.Code, rec.Body.Bytes()
	}
}

// proveVia sends req to path through send as a worker program does: it
// says hello with req.Key (a shared key, or a machine's own), and sends its
// proof over the hello in place of the key. A join of another version than
// the server's sends the key itself, as workers did before. It returns the
// hello's reply when that fails.
func (p *pool) proveVia(t *testing.T, path string, req joinRequest, send sender) (int, []byte) {
	t.Helper()
	if req.Key == "" || req.Version != p.srv.version {
		body, _ := json.Marshal(req)
		return send(path, body)
	}
	key := req.Key
	req.Key = ""
	h, reply, status, b := sayHello(t, key, send)
	if status != http.StatusOK {
		return status, b
	}
	req.Hello, req.Proof = reply.Nonce, encodeBytes(h.proof(t, key, reply))
	if reply.Bind {
		req.BindProof = encodeBytes(h.bindProof(t, key, reply))
	}
	body, _ := json.Marshal(req)
	return send(path, body)
}

// helloSaid is a worker's half of a hello: its nonce, and the public key
// of its key pair: its own, or the one its shared key stands for.
type helloSaid struct {
	nonce []byte
	mine  ed25519.PublicKey
}

// sayHello says hello with key through send.
func sayHello(t *testing.T, key string, send sender) (helloSaid, helloReply, int, []byte) {
	t.Helper()
	h := helloSaid{nonce: newNonce()}
	req := helloRequest{Nonce: encodeBytes(h.nonce)}
	if own, ok := ParseOwnKey(key); ok {
		h.mine = publicOf(own)
	} else {
		h.mine = publicOf(sharedPair(key))
		req.SharedKey = sharedKeyID(sharedHash(key))
	}
	req.PublicKey = encodeKey(h.mine)
	body, _ := json.Marshal(req)
	status, b := send(helloPath, body)
	var reply helloReply
	if status == http.StatusOK {
		if err := json.Unmarshal(b, &reply); err != nil {
			t.Fatal(err)
		}
	}
	return h, reply, status, b
}

// proof is the worker's proof over the hello reply answered.
func (h helloSaid) proof(t *testing.T, key string, reply helloReply) []byte {
	t.Helper()
	nonceS, err := decodeBytes(reply.Nonce, nonceSize)
	if err != nil {
		t.Fatal(err)
	}
	server, err := decodeKey(reply.Server.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	msg := transcript(sideWorker, h.nonce, nonceS, server, h.mine)
	if own, ok := ParseOwnKey(key); ok {
		return ed25519.Sign(own, msg)
	}
	return ed25519.Sign(sharedPair(key), msg)
}

// bindProof is the worker's proof, over the hello reply answered, that it
// knows the SHA-256 of key, a shared key made before keys stood for key
// pairs.
func (h helloSaid) bindProof(t *testing.T, key string, reply helloReply) []byte {
	t.Helper()
	nonceS, err := decodeBytes(reply.Nonce, nonceSize)
	if err != nil {
		t.Fatal(err)
	}
	server, err := decodeKey(reply.Server.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return bindProof(sharedHash(key), h.nonce, nonceS, server, h.mine)
}

// signedRefusal reports whether the refusal b is signed by server over
// the hello h said: its outcome, the server's ID and its version.
func (h helloSaid) signedRefusal(b []byte, server ed25519.PublicKey) bool {
	var why askRefusal
	if json.Unmarshal(b, &why) != nil || why.Server == nil {
		return false
	}
	nonceS, err1 := decodeBytes(why.Nonce, nonceSize)
	proof, err2 := decodeBytes(why.Proof, 0)
	return err1 == nil && err2 == nil && why.Server.ID == serverID &&
		ed25519.Verify(server, serverSays(h.nonce, nonceS, server, h.mine, why.Error, *why.Server), proof)
}

// refusalOf is the kind of refusal b is, "" for none.
func refusalOf(b []byte) string {
	var why askRefusal
	_ = json.Unmarshal(b, &why)
	return why.Error
}

// A hello proves the server to a machine: signed with the key the server
// keeps, which stays the same, over the public key of the machine's own
// key pair or of the one its shared key stands for. A key it doesn't know
// is unknown (own) or wrong (shared), and one revoked is removed.
func TestHello(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	send := p.from(t, "192.168.77.10")

	h, reply, status, b := sayHello(t, testKey, send)
	if status != http.StatusOK || reply.Server.ID != serverID || reply.Server.Name != "Robin's Server" || reply.Server.Version != "test" {
		t.Fatalf("a shared key: %d %s", status, b)
	}
	server, err := decodeKey(reply.Server.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	nonceS, _ := decodeBytes(reply.Nonce, nonceSize)
	proof, _ := decodeBytes(reply.Proof, 0)
	if !ed25519.Verify(server, serverSays(h.nonce, nonceS, server, h.mine, outcomeHello, reply.Server), proof) || reply.Bind {
		t.Errorf("the server's proof doesn't hold: %s", b)
	}
	// What it signs is the server it says it is, and its version.
	forged := reply.Server
	forged.Version = "3.0.0"
	if ed25519.Verify(server, serverSays(h.nonce, nonceS, server, h.mine, outcomeHello, forged), proof) {
		t.Error("the server's proof holds for another version")
	}
	// The configuration's key named with another key pair than its own.
	req, _ := json.Marshal(helloRequest{Nonce: encodeBytes(newNonce()), SharedKey: sharedKeyID(sharedHash(testKey)), PublicKey: mac.PublicKey})
	if status, b := send(helloPath, req); status != http.StatusUnauthorized {
		t.Errorf("a shared key's ID with another key pair: %d %s", status, b)
	}
	again, err := p.srv.identity(ctx)
	if err != nil || !publicOf(again).Equal(server) {
		t.Error("the server's key changed")
	}
	if text, _ := p.q.GetSetting(ctx, "workers.server_key"); !strings.HasPrefix(text, OwnKeyPrefix) {
		t.Errorf("the server's key isn't kept: %q", text)
	}

	if _, _, status, b := sayHello(t, "not-the-key-at-all", send); status != http.StatusUnauthorized {
		t.Errorf("a wrong shared key: %d %s", status, b)
	}
	stranger, _ := NewOwnKey()
	if h, _, status, b := sayHello(t, stranger, send); status != http.StatusNotFound || refusalOf(b) != refusedUnknown || !h.signedRefusal(b, server) {
		t.Errorf("a machine the server doesn't know: %d %s", status, b)
	}

	key := p.approved(t, mac)
	h, reply, status, b = sayHello(t, key, send)
	own, _ := ParseOwnKey(key)
	nonceS, _ = decodeBytes(reply.Nonce, nonceSize)
	proof, _ = decodeBytes(reply.Proof, 0)
	if status != http.StatusOK || reply.Bind || !ed25519.Verify(server, serverSays(h.nonce, nonceS, server, publicOf(own), outcomeHello, reply.Server), proof) {
		t.Errorf("a machine's own key: %d %s", status, b)
	}
	if err := p.srv.Forget(ctx, mac.Name); err != nil {
		t.Fatal(err)
	}
	if h, _, status, b := sayHello(t, key, send); status != http.StatusGone || refusalOf(b) != refusedRemoved || !h.signedRefusal(b, server) {
		t.Errorf("a machine removed: %d %s", status, b)
	}

	for what, body := range map[string]string{
		"no nonce":                `{"publicKey":"` + mac.PublicKey + `"}`,
		"no key":                  `{"nonce":"` + encodeBytes(newNonce()) + `"}`,
		"a shared key's ID alone": `{"nonce":"` + encodeBytes(newNonce()) + `","sharedKey":"x"}`,
		"short key":               `{"nonce":"` + encodeBytes(newNonce()) + `","publicKey":"AAAA"}`,
	} {
		if status, b := send(helloPath, []byte(body)); status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", what, status, b)
		}
	}
}

// A join proves the machine: over a hello of its own address, used once,
// with its key's signature or the shared key's proof. A proof made with
// another key is wrong; a worker of the server's version can't send the
// key itself, and one of another version, which can, takes no plays.
func TestJoinProof(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	key := p.approved(t, mac)
	home, other := p.from(t, "192.168.77.10"), p.from(t, "192.168.77.11")
	join := withCaps(t, joinRequest{Name: mac.Name, Version: "test"}, nvenc)

	if status, b := p.proveVia(t, Prefix+"/join", joinRequest{Name: "attic", Version: "test"}, home); status != http.StatusBadRequest {
		t.Errorf("no hello: %d %s", status, b)
	}
	legacy := joinRequest{Key: testKey, Name: "attic", Version: "test"}
	if status, b := home(Prefix+"/join", must(json.Marshal(legacy))); status != http.StatusBadRequest {
		t.Errorf("the key itself, from the server's version: %d %s", status, b)
	}

	h, reply, _, _ := sayHello(t, key, home)
	join.Hello, join.Proof = reply.Nonce, encodeBytes(h.proof(t, key, reply))
	if status, b := other(Prefix+"/join", must(json.Marshal(join))); status != http.StatusUnauthorized {
		t.Errorf("a hello from another address: %d %s", status, b)
	}
	h, reply, _, _ = sayHello(t, key, home)
	stranger, _ := NewOwnKey()
	join.Hello, join.Proof = reply.Nonce, encodeBytes(h.proof(t, stranger, reply))
	if status, b := home(Prefix+"/join", must(json.Marshal(join))); status != http.StatusUnauthorized {
		t.Errorf("another key's proof: %d %s", status, b)
	}
	h, reply, _, _ = sayHello(t, key, home)
	join.Hello, join.Proof = reply.Nonce, encodeBytes(h.proof(t, key, reply))
	var joined joinReply
	status, b := home(Prefix+"/join", must(json.Marshal(join)))
	if err := json.Unmarshal(b, &joined); status != http.StatusOK || err != nil || joined.Server.ID != serverID || joined.Server.Name != "Robin's Server" {
		t.Fatalf("joining: %d %s", status, b)
	}
	if status, b := home(Prefix+"/join", must(json.Marshal(join))); status != http.StatusUnauthorized {
		t.Errorf("a hello used twice: %d %s", status, b)
	}

	old := withCaps(t, joinRequest{Key: testKey, Name: "cellar", Version: "0.9"}, x264)
	if status, b := home(Prefix+"/join", must(json.Marshal(old))); status != http.StatusOK {
		t.Errorf("the key itself, from another version: %d %s", status, b)
	}
	if w := p.worker(t, "cellar"); !w.Joined || w.State != StateNeedsUpdate {
		t.Errorf("an older worker: %+v", w)
	}
}

// withCaps is req with caps.
func withCaps(t *testing.T, req joinRequest, caps playback.Capabilities) joinRequest {
	t.Helper()
	var err error
	if req.Capabilities, err = playback.MarshalCapabilities(caps); err != nil {
		t.Fatal(err)
	}
	return req
}

// must is v, failing the test on err.
func must(v []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return v
}

// A copy of a machine's own key joined from another address while the
// machine still asks for orders is refused, and the admin is shown where
// the copy is; a shared key can't take the name of a machine's own worker.
// A machine whose address changed, whose last request for orders from the
// old one is still held, takes its own place once that request has had
// time to end: before, it was refused as a duplicate of itself.
func TestJoinDuplicatesAndNames(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	var mu sync.Mutex
	clock := time.Now()
	p.srv.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	later := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(d)
	}
	key := p.approved(t, mac)
	join := func(from string) (int, []byte) {
		return p.proveVia(t, Prefix+"/join", withCaps(t, joinRequest{Key: key, Name: mac.Name, Version: "test"}, nvenc), p.from(t, from))
	}
	if status, b := join("192.168.77.10"); status != http.StatusOK {
		t.Fatalf("joining: %d %s", status, b)
	}
	asks := func() {
		p.srv.mu.Lock()
		defer p.srv.mu.Unlock()
		for _, wk := range p.srv.workers {
			wk.polls++ // holding its orders
			wk.polledAt = p.srv.now()
		}
	}
	asks()
	later(time.Second)
	status, b := join("192.168.77.20")
	if status != http.StatusConflict || refusalOf(b) != refusedWait {
		t.Errorf("a copy elsewhere, at first: %d %s", status, b)
	}
	later(10 * time.Second)
	asks() // the copy joined first is still there
	status, b = join("192.168.77.20")
	if status != http.StatusConflict || refusalOf(b) != refusedDuplicate {
		t.Errorf("a copy elsewhere: %d %s", status, b)
	}
	if w := p.worker(t, mac.Name); w.DuplicateFrom != "192.168.77.20" {
		t.Errorf("listed: %+v", w)
	}
	if status, b := p.proveVia(t, Prefix+"/join", joinRequest{Key: testKey, Name: strings.ToLower(mac.Name), Version: "test"}, p.from(t, "192.168.77.30")); status != http.StatusConflict || refusalOf(b) != refusedNameTaken {
		t.Errorf("a shared key under a machine's name: %d %s", status, b)
	}

	// The machine at a new address: its request from the old one is held,
	// and it asks for no more orders there.
	later(time.Minute)
	if status, b := join("192.168.77.40"); status != http.StatusConflict || refusalOf(b) != refusedWait {
		t.Errorf("from a new address, at first: %d %s", status, b)
	}
	later(contestFor - time.Second)
	if status, b := join("192.168.77.40"); status != http.StatusConflict || refusalOf(b) != refusedWait {
		t.Errorf("from a new address, within a request's length: %d %s", status, b)
	}
	later(2 * time.Second)
	if status, b := join("192.168.77.40"); status != http.StatusOK {
		t.Errorf("from a new address, once the old request had time to end: %d %s", status, b)
	}
	if w := p.worker(t, mac.Name); w.Address != "192.168.77.40" {
		t.Errorf("listed: %+v", w)
	}
}

// The worker routes refuse web pages, and tell a machine reaching the
// server through a proxy, or from away, why.
func TestWorkerRoutesRefuse(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	body := must(json.Marshal(mac))
	status, _ := p.call(t, http.MethodPost, askPath, "", bytes.NewReader(body), "Origin", "http://192.168.77.5:27587")
	if status != http.StatusForbidden {
		t.Errorf("from a web page: %d", status)
	}
	for what, info := range map[string]netguard.Info{
		"proxied": {IP: netip.MustParseAddr("127.0.0.1"), Proxied: true},
		"away":    {IP: netip.MustParseAddr("203.0.113.9")},
	} {
		r := httptest.NewRequestWithContext(netguard.NewContext(t.Context(), info), http.MethodPost, helloPath, bytes.NewReader(body))
		rec := httptest.NewRecorder()
		p.srv.ServeHTTP(rec, r)
		want := map[string]string{"proxied": refusedProxied, "away": refusedNotLocal}[what]
		if rec.Code != http.StatusForbidden || refusalOf(rec.Body.Bytes()) != want {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
}

// A machine that stops waiting withdraws its request, with its secret
// alone, and it leaves the admin's list at once.
func TestWithdraw(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	_, made, _ := p.ask(t, mac)
	if status, _ := p.call(t, http.MethodDelete, askPath+"/"+made.ID, "not-its-secret", nil); status != http.StatusNotFound {
		t.Errorf("with another secret: %d", status)
	}
	if len(p.srv.Requests()) != 1 {
		t.Fatal("withdrawn with another secret")
	}
	if status, _ := p.call(t, http.MethodDelete, askPath+"/"+made.ID, made.Secret, nil); status != http.StatusNoContent {
		t.Errorf("withdrawing: %d", status)
	}
	if len(p.srv.Requests()) != 0 {
		t.Error("still listed once withdrawn")
	}
	if status, _ := p.call(t, http.MethodDelete, askPath+"/"+made.ID, made.Secret, nil); status != http.StatusNotFound {
		t.Errorf("withdrawn twice: %d", status)
	}
	// A key approved already can't ask again: it joins.
	_, req := withNewKey(mac)
	_, made, _ = p.ask(t, req)
	if _, err := p.srv.Approve(context.Background(), made.ID, made.Code, "admin"); err != nil {
		t.Fatal(err)
	}
	if status, _, why := p.ask(t, req); status != http.StatusConflict || why.Error != refusedInvalid {
		t.Errorf("asking with a key approved: %d %+v", status, why)
	}
}

// A machine that isn't joined leaves by proving its own key: its worker
// goes, with the key.
func TestLeaveWithoutJoining(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	key := p.approved(t, mac)
	if status, b := p.proveVia(t, Prefix+"/remove", joinRequest{Key: key, Name: mac.Name, Version: "test"}, p.from(t, "192.168.77.10")); status != http.StatusNoContent {
		t.Fatalf("leaving: %d %s", status, b)
	}
	if w := p.worker(t, mac.Name); !w.FirstSeen.IsZero() {
		t.Errorf("still listed: %+v", w)
	}
	if status, b := p.proveVia(t, Prefix+"/join", joinRequest{Key: key, Name: mac.Name, Version: "test"}, p.from(t, "192.168.77.10")); status != http.StatusGone {
		t.Errorf("joining once it left: %d %s", status, b)
	}
	if status, b := p.proveVia(t, Prefix+"/remove", joinRequest{Key: testKey, Name: "attic", Version: "test"}, p.from(t, "192.168.77.10")); status != http.StatusConflict {
		t.Errorf("a shared key leaving: %d %s", status, b)
	}
}

// A worker keeps its machine's ID, pins its server's key and follows no
// server that answers with another, and writes the version its server runs
// for its app to install.
func TestWorkerIdentity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	id := machineID(dir)
	if len(id) < 16 || machineID(dir) != id {
		t.Errorf("the machine's ID: %q, then %q", id, machineID(dir))
	}
	c := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Dir: dir, Caps: nvenc})
	c.makeOwnKey()
	_, one := NewOwnKey()
	_, two := NewOwnKey()
	c.stMu.Lock()
	err1 := c.pinLocked(publicOf(one))
	err2 := c.pinLocked(publicOf(one))
	err3 := c.pinLocked(publicOf(two))
	// Said, not signed: shown, never written for the updater.
	c.noteVersionLocked("3.2.8")
	c.stMu.Unlock()
	if err1 != nil || err2 != nil || !errors.Is(err3, ErrServerChanged) {
		t.Errorf("pinning: %v %v %v", err1, err2, err3)
	}
	if _, err := os.Stat(filepath.Join(dir, updateFile)); !errors.Is(err, os.ErrNotExist) || c.Status().Update != nil {
		t.Errorf("update.json from a version said, not signed: %v %+v", err, c.Status().Update)
	}
	c.stMu.Lock()
	c.provedVersionLocked("3.3.1")
	c.stMu.Unlock()
	b, err := os.ReadFile(filepath.Join(dir, updateFile)) //nolint:gosec // G304: the test's own file
	if err != nil || !strings.Contains(string(b), `"3.3.1"`) {
		t.Errorf("update.json: %s %v", b, err)
	}
	// Only a release's version is written, whoever signed it, and a
	// server that runs another takes back the one before: the worker
	// installs no version its server doesn't run.
	for _, v := range []string{"3.3.0-5-gabc1234", "vv3.3.1", "3.3.1\n", "3.3.1-beta.1; rm"} {
		c.stMu.Lock()
		c.provedVersionLocked("3.3.1")
		c.provedVersionLocked(v)
		c.stMu.Unlock()
		if _, err := os.Stat(filepath.Join(dir, updateFile)); !errors.Is(err, os.ErrNotExist) || c.Status().Update != nil {
			t.Errorf("update.json for %q: %v", v, err)
		}
	}
	// A release build is stamped with its tag: written bare.
	c.stMu.Lock()
	c.provedVersionLocked("v3.3.1")
	c.stMu.Unlock()
	if b, err := os.ReadFile(filepath.Join(dir, updateFile)); err != nil || !strings.Contains(string(b), `"3.3.1"`) || strings.Contains(string(b), `"v3.3.1"`) { //nolint:gosec // G304: the test's own file
		t.Errorf("update.json for a stamped release: %s %v", b, err)
	}
	c.stMu.Lock()
	c.provedVersionLocked("3.3.0")
	c.stMu.Unlock()
	if _, err := os.Stat(filepath.Join(dir, updateFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("update.json once on the server's version: %v", err)
	}
	// A shared key's server shows nothing of the key, so a new server key
	// is a changed server for it too (TestSharedKeyKeepsItsServer).
	s := NewClient(ClientConfig{Name: "attic", Key: testKey, Version: "3.3.0", Dir: t.TempDir(), Caps: nvenc})
	s.stMu.Lock()
	err1, err2 = s.pinLocked(publicOf(one)), s.pinLocked(publicOf(two))
	s.stMu.Unlock()
	if err1 != nil || !errors.Is(err2, ErrServerChanged) {
		t.Errorf("a shared key's server: %v %v", err1, err2)
	}
}

// A machine asking to join logs three lines, which its terminal and
// Docker's log show as they are: the server it found and where, the name
// it asks as and its code, and where an admin approves it.
func TestAskingLines(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t, "a")
	u, err := url.Parse(f.url)
	if err != nil {
		t.Fatal(err)
	}
	logs := &records{next: slog.DiscardHandler}
	runWorker(t, ClientConfig{Server: f.url, Name: "attic", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc, Log: slog.New(logs)})
	want := []string{
		"Found Server a at " + u.Host,
		"Asking to join as attic. Code: K7PX",
		"Approve it on Server a, in Settings > Transcoding",
	}
	eventually(t, "the three lines", func() bool {
		logs.mu.Lock()
		defer logs.mu.Unlock()
		for i, rec := range logs.all {
			if rec.Message == want[0] {
				return i+len(want) <= len(logs.all) && rec.NumAttrs() == 0 &&
					logs.all[i+1].Message == want[1] && logs.all[i+2].Message == want[2]
			}
		}
		return false
	})
	if u.Host == "" || strings.Contains(want[0], "http") {
		t.Errorf("the address: %q", want[0])
	}
	// A server that hasn't said its name, at an IPv6 address.
	if got := askingLines(ServerRef{Address: "http://[fd00::5]:27587"}, "Den mini", "Q4MR"); got != [3]string{
		"Found the server at [fd00::5]:27587",
		"Asking to join as Den mini. Code: Q4MR",
		"Approve it on the server, in Settings > Transcoding",
	} {
		t.Errorf("unnamed: %q", got)
	}
}

// Only a machine with its own key is renamed: one on a shared key takes
// its name from its configuration. No name another worker or a machine
// asking has is given.
func TestRenameRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	if status, _ := p.joinBy(t, testKey, "attic"); status != http.StatusOK {
		t.Fatal(status)
	}
	if err := p.srv.Rename(ctx, "attic", "Loft"); !errors.Is(err, ErrSetting) {
		t.Errorf("a worker on a shared key: %v", err)
	}
	if err := p.srv.Rename(ctx, "nobody", "Loft"); !errors.Is(err, ErrNoSuchWorker) {
		t.Errorf("no such worker: %v", err)
	}
	p.approved(t, mac)
	_, req := withNewKey(mac)
	req.Name, req.MachineID = "Den mini", "ffffffffffffffffffffffffffffffff"
	if status, _, why := p.askFrom(t, req, "192.168.77.40"); status != http.StatusOK {
		t.Fatalf("asking: %d %+v", status, why)
	}
	for _, taken := range []string{"ATTIC", "den mini"} {
		if err := p.srv.Rename(ctx, mac.Name, taken); !errors.Is(err, ErrNameTaken) {
			t.Errorf("renamed to %q: %v", taken, err)
		}
	}
	if err := p.srv.Rename(ctx, mac.Name, "Loft"); err != nil {
		t.Errorf("renaming a machine's own worker: %v", err)
	}
	if w := p.worker(t, "Loft"); !w.OwnKey {
		t.Errorf("renamed: %+v", w)
	}
}

// Leave, as `watchmymedia worker leave` runs it without running the
// worker, tells the server with the machine's own key, and forgets the key
// and the server; a server that can't be told leaves it offline.
func TestLeaveWithoutRunning(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	key := p.approved(t, mac)
	dir := t.TempDir()
	c := NewClient(ClientConfig{Server: p.front(t), Key: key, Name: mac.Name, Version: "test", Dir: dir, Log: testLog})
	if st := c.Leave(ctx); st.Error != "" || st.State != Finding || st.Server != nil {
		t.Errorf("left: %+v", st)
	}
	if w := p.worker(t, mac.Name); !w.FirstSeen.IsZero() {
		t.Errorf("still listed: %+v", w)
	}
	if _, err := os.Stat(filepath.Join(dir, serverFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the server it kept: %v", err)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	key = p.approved(t, mac)
	c = NewClient(ClientConfig{Server: gone.URL, Key: key, Name: mac.Name, Version: "test", Dir: t.TempDir(), Log: testLog})
	if st := c.Leave(ctx); st.Error != ErrLeftOffline || st.Server != nil {
		t.Errorf("left a server that can't be told: %+v", st)
	}
}

// The status says when a refused worker asks again and where a copy of its
// key is joined; a worker that keeps its machine awake itself keeps the
// setting; asking again as a new machine makes a new key and machine ID.
func TestWorkerStatusExtras(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var awake []bool
	c := NewClient(ClientConfig{Name: "attic", Version: "test", Dir: dir, Caps: nvenc, KeepAwake: func(on bool) { awake = append(awake, on) }})
	if st := c.Status(); st.KeepAwake != nil {
		t.Errorf("keep awake at first: %+v", st.KeepAwake)
	}
	if st, err := c.ChangeSettings(context.Background(), SettingsChange{KeepAwake: new(true)}); err != nil || st.KeepAwake == nil || !*st.KeepAwake {
		t.Errorf("kept awake: %+v %v", st.KeepAwake, err)
	}
	if again := NewClient(ClientConfig{Name: "attic", Version: "test", Dir: dir, Caps: nvenc, KeepAwake: func(on bool) { awake = append(awake, on) }}); !*again.Status().KeepAwake {
		t.Error("the setting isn't kept")
	}
	if len(awake) != 3 || awake[0] || !awake[1] || !awake[2] {
		t.Errorf("told %v", awake)
	}
	// A worker whose app keeps the machine awake keeps the setting too.
	plainDir := t.TempDir()
	plain := NewClient(ClientConfig{Name: "attic", Version: "test", Dir: plainDir, Caps: nvenc})
	if st, err := plain.ChangeSettings(context.Background(), SettingsChange{KeepAwake: new(true)}); err != nil || st.KeepAwake == nil || !*st.KeepAwake {
		t.Errorf("a worker whose app keeps it awake: %+v %v", st.KeepAwake, err)
	}
	if st, _ := NewClient(ClientConfig{Name: "attic", Version: "test", Dir: plainDir, Caps: nvenc}).ChangeSettings(context.Background(), SettingsChange{KeepAwake: new(false)}); st.KeepAwake != nil {
		t.Errorf("turned off: %+v", st.KeepAwake)
	}

	before := time.Now()
	c.refused(t.Context(), askRefusal{Error: refusedBusy, RetryAfter: 60})
	if st := c.Status(); st.Error != ErrBusy || st.RetryAt == nil || st.RetryAt.Before(before.Add(58*time.Second)) || st.RetryAt.After(before.Add(61*time.Second)) {
		t.Errorf("busy: %+v", st.RetryAt)
	}
	_ = c.refusal(http.StatusConflict, &askRefusal{Error: refusedDuplicate, DuplicateFrom: "192.0.2.51"})
	c.set(t.Context(), func(st *ControlStatus) { st.State, st.Error = Unreachable, ErrDuplicate })
	if st := c.Status(); st.DuplicateFrom != "192.0.2.51" || st.RetryAt != nil {
		t.Errorf("a duplicate: %+v", st)
	}

	c.makeOwnKey()
	id, key := c.machineNow(), c.keyNow()
	c.AskAgain(true)
	if c.machineNow() == id || c.keyNow() == key || machineID(dir) != c.machineNow() {
		t.Error("not a new machine")
	}
}

// keyNow is the key the worker has.
func (c *Client) keyNow() string {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.keyText
}

// An admin who renames or removes a machine between its hello and its
// join is heeded: it joins under its new name, and a removed one is
// refused, signed, rather than listed under a name read at its hello.
func TestJoinAfterChangesSinceHello(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	send := p.from(t, "192.168.77.10")
	key := p.approved(t, mac)
	joinAfter := func(change func()) (int, []byte, helloSaid) {
		h, reply, status, b := sayHello(t, key, send)
		if status != http.StatusOK {
			t.Fatalf("hello: %d %s", status, b)
		}
		change()
		req := withCaps(t, joinRequest{Name: mac.Name, Version: "test", Hello: reply.Nonce, Proof: encodeBytes(h.proof(t, key, reply))}, nvenc)
		status, b = send(Prefix+"/join", must(json.Marshal(req)))
		return status, b, h
	}
	status, b, _ := joinAfter(func() {
		if err := p.srv.Rename(ctx, mac.Name, "Den Mac"); err != nil {
			t.Fatal(err)
		}
	})
	var reply joinReply
	if status != http.StatusOK || json.Unmarshal(b, &reply) != nil {
		t.Fatalf("joining once renamed: %d %s", status, b)
	}
	if w := p.worker(t, "Den Mac"); w.Address == "" {
		t.Errorf("not joined under its new name: %+v", w)
	}
	p.srv.mu.Lock()
	for _, wk := range p.srv.workers {
		p.srv.dropLocked(wk, "the test")
	}
	p.srv.mu.Unlock()
	server, _ := p.srv.identity(ctx)
	status, b, h := joinAfter(func() {
		if err := p.srv.Forget(ctx, "Den Mac"); err != nil {
			t.Fatal(err)
		}
	})
	if status != http.StatusGone || !h.signedRefusal(b, publicOf(server)) {
		t.Errorf("joining once removed: %d %s", status, b)
	}
	if w := p.worker(t, "Den Mac"); w.Address != "" {
		t.Errorf("listed once removed: %+v", w)
	}
}

// One address saying hello over and over with an approved machine's
// public key, which every hello carries in the clear, drops its own
// oldest hellos, not the machine's own from another address, whose join
// then lands (joinHellosPerAddress).
func TestJoinHellosKeptPerAddress(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	key := p.approved(t, mac)
	home, other := p.from(t, "192.168.77.10"), p.from(t, "192.168.77.66")
	join := withCaps(t, joinRequest{Name: mac.Name, Version: "test"}, nvenc)
	h, reply, _, _ := sayHello(t, key, home)
	for range maxHellos {
		body := must(json.Marshal(helloRequest{Nonce: encodeBytes(newNonce()), PublicKey: encodeKey(h.mine)}))
		if status, b := other(helloPath, body); status != http.StatusOK {
			t.Fatalf("another address's hello: %d %s", status, b)
		}
	}
	join.Hello, join.Proof = reply.Nonce, encodeBytes(h.proof(t, key, reply))
	if status, b := home(Prefix+"/join", must(json.Marshal(join))); status != http.StatusOK {
		t.Errorf("the machine's join after another address said %d hellos with its public key: %d %s", maxHellos, status, b)
	}
}

// Other addresses, each within its share, fill every place between them:
// past maxHellos, the oldest of the group holding the most goes, not the
// machine's, for a join's hello (four addresses of 16) and an ask's
// (thirteen of five). Before, the oldest of all went, the machine's.
func TestHellosFromManyAddresses(t *testing.T) {
	t.Parallel()
	t.Run("join", func(t *testing.T) {
		t.Parallel()
		p := newServer(t, "ffmpeg", x264)
		key := p.approved(t, mac)
		home := p.from(t, "192.168.77.10")
		join := withCaps(t, joinRequest{Name: mac.Name, Version: "test"}, nvenc)
		h, reply, _, _ := sayHello(t, key, home)
		for i := range maxHellos {
			body := must(json.Marshal(helloRequest{Nonce: encodeBytes(newNonce()), PublicKey: encodeKey(h.mine)}))
			if status, b := p.from(t, fmt.Sprintf("192.168.77.%d", 60+i%4))(helloPath, body); status != http.StatusOK {
				t.Fatalf("another address's hello: %d %s", status, b)
			}
		}
		join.Hello, join.Proof = reply.Nonce, encodeBytes(h.proof(t, key, reply))
		if status, b := home(Prefix+"/join", must(json.Marshal(join))); status != http.StatusOK {
			t.Errorf("the machine's join after four other addresses said %d hellos between them: %d %s", maxHellos, status, b)
		}
	})
	t.Run("ask", func(t *testing.T) {
		t.Parallel()
		p := newServer(t, "ffmpeg", x264)
		_, machine := withNewKey(mac)
		home := p.from(t, "192.168.77.5")
		sent := freshAsk(t, machine, home)
		for i := range maxHellos {
			_, other := withNewKey(mac)
			body := must(json.Marshal(helloRequest{Nonce: encodeBytes(newNonce()), PublicKey: other.PublicKey}))
			if status, b := p.from(t, fmt.Sprintf("192.168.77.%d", 100+i%13))(helloPath, body); status != http.StatusNotFound {
				t.Fatalf("another address's hello: %d %s", status, b)
			}
		}
		if status, b := home(askPath, must(json.Marshal(sent))); status != http.StatusOK {
			t.Errorf("the machine's ask after thirteen other addresses said %d hellos between them: %d %s", maxHellos, status, b)
		}
	})
}
