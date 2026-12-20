package workers

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// impostor is whoever answers at the server's address: each hello is
// answered by say, given what the worker said.
func impostor(t *testing.T, say func(w http.ResponseWriter, req helloRequest)) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req helloRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		say(w, req)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// signedBy is a removal or unknown signed by key over the hello req said,
// unless over is given, a nonce of another hello.
func signedBy(key ed25519.PrivateKey, req helloRequest, outcome, version string, over []byte) askRefusal {
	nonceW, _ := decodeBytes(req.Nonce, nonceSize)
	if over != nil {
		nonceW = over
	}
	machine, _ := decodeKey(req.PublicKey)
	info := serverInfo{ID: serverID, Name: "Robin's Server", Version: version, PublicKey: encodeKey(publicOf(key))}
	nonceS := newNonce()
	return askRefusal{Error: outcome, Message: "signed", Nonce: encodeBytes(nonceS), Server: &info,
		Proof: encodeBytes(ed25519.Sign(key, serverSays(nonceW, nonceS, publicOf(key), machine, outcome, info)))}
}

// helloSigned is a hello answered by key, saying version; with the
// signature over sign's version when that differs.
func helloSigned(key ed25519.PrivateKey, req helloRequest, version, sign string) helloReply {
	nonceW, _ := decodeBytes(req.Nonce, nonceSize)
	machine, _ := decodeKey(req.PublicKey)
	info := serverInfo{ID: serverID, Name: "Robin's Server", Version: version, PublicKey: encodeKey(publicOf(key))}
	nonceS := newNonce()
	said := info
	said.Version = sign
	return helloReply{Nonce: encodeBytes(nonceS), Server: info,
		Proof: encodeBytes(ed25519.Sign(key, serverSays(nonceW, nonceS, publicOf(key), machine, outcomeHello, said)))}
}

// A worker follows its server's word on what it is (removed, unknown) and
// which version to install only when that server signed it, over the
// worker's own nonce: anyone else at the server's address, which a
// machine on the local network can take, is a server that can't be
// reached, or one with another key (server_changed), and the worker keeps
// its key and writes no update.json. Before, any 410 had a worker forget
// its key, and any reply's version was written for the updater, which
// runs as root or SYSTEM, to install.
func TestImpostorAtTheServersAddress(t *testing.T) {
	t.Parallel()
	_, real := NewOwnKey()
	_, other := NewOwnKey()
	pinned := func(t *testing.T, addr string) (*Client, string) {
		t.Helper()
		dir := t.TempDir()
		c := NewClient(ClientConfig{Server: addr, Name: "attic", Version: "3.3.0", Install: InstallDeb, Dir: dir, Caps: nvenc})
		c.makeOwnKey()
		c.stMu.Lock()
		c.pin, c.approved = publicOf(real), true
		c.saveServerLocked()
		c.stMu.Unlock()
		return c, dir
	}
	kept := func(t *testing.T, c *Client, dir string) {
		t.Helper()
		if c.ownKey() == nil {
			t.Error("the worker forgot its key")
		}
		if _, err := os.Stat(filepath.Join(dir, updateFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("update.json written: %v", err)
		}
	}
	answer := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	for _, tc := range []struct {
		what string
		say  func(w http.ResponseWriter, req helloRequest)
		want error
	}{
		{"a removal nobody signed", func(w http.ResponseWriter, _ helloRequest) {
			answer(w, http.StatusGone, askRefusal{Error: refusedRemoved, Message: "removed", ServerVersion: "3.2.0"})
		}, errUnsigned},
		{"a plain 410", func(w http.ResponseWriter, _ helloRequest) { http.Error(w, "gone", http.StatusGone) }, errUnsigned},
		{"an unknown machine nobody signed", func(w http.ResponseWriter, _ helloRequest) {
			answer(w, http.StatusNotFound, askRefusal{Error: refusedUnknown})
		}, errUnsigned},
		{"a removal signed by another key", func(w http.ResponseWriter, req helloRequest) {
			answer(w, http.StatusGone, signedBy(other, req, outcomeRemoved, "3.2.0", nil))
		}, ErrServerChanged},
		{"a removal signed for another hello", func(w http.ResponseWriter, req helloRequest) {
			answer(w, http.StatusGone, signedBy(real, req, outcomeRemoved, "3.2.0", newNonce()))
		}, errUnsigned},
		{"a hello whose version isn't the one signed", func(w http.ResponseWriter, req helloRequest) {
			answer(w, http.StatusOK, helloSigned(real, req, "3.2.0", "3.4.0"))
		}, errNotServer},
		{"a hello signed by another key", func(w http.ResponseWriter, req helloRequest) {
			answer(w, http.StatusOK, helloSigned(other, req, "3.2.0", "3.2.0"))
		}, ErrServerChanged},
	} {
		t.Run(tc.what, func(t *testing.T) {
			t.Parallel()
			c, dir := pinned(t, impostor(t, tc.say))
			if _, err := c.hello(context.Background()); !errors.Is(err, tc.want) {
				t.Errorf("hello: %v, want %v", err, tc.want)
			}
			kept(t, c, dir)
		})
	}

	// The server it pinned is believed: a version to install, and a
	// removal.
	c, dir := pinned(t, impostor(t, func(w http.ResponseWriter, req helloRequest) {
		answer(w, http.StatusOK, helloSigned(real, req, "3.4.0", "3.4.0"))
	}))
	if _, err := c.hello(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, updateFile)); err != nil || strings.TrimSpace(string(b)) != `{"version":"3.4.0"}` { //nolint:gosec // G304: the test's own file
		t.Errorf("update.json from the server it pinned: %s %v", b, err)
	}
	c, _ = pinned(t, impostor(t, func(w http.ResponseWriter, req helloRequest) {
		answer(w, http.StatusGone, signedBy(real, req, outcomeRemoved, "3.3.0", nil))
	}))
	if _, err := c.hello(context.Background()); !errors.Is(err, ErrRemoved) {
		t.Errorf("removed by the server it pinned: %v", err)
	}

	// A worker that pinned no server yet asks on an unknown, which is all
	// it can lead to, and takes no removal from anyone.
	for _, outcome := range []string{outcomeUnknown, outcomeRemoved} {
		addr := impostor(t, func(w http.ResponseWriter, req helloRequest) {
			answer(w, http.StatusGone, signedBy(other, req, outcome, "3.2.0", nil))
		})
		c := NewClient(ClientConfig{Server: addr, Name: "attic", Version: "3.3.0", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc})
		c.makeOwnKey()
		_, err := c.hello(context.Background())
		want := map[string]error{outcomeUnknown: errUnknown, outcomeRemoved: errUnsigned}[outcome]
		if !errors.Is(err, want) || c.ownKey() == nil {
			t.Errorf("%s with nothing pinned: %v", outcome, err)
		}
	}
}

// A worker told to ask again after its server changed keeps the server it
// pinned until another approves it: asking doesn't unpin it, and the new
// server is pinned once its hello says the machine is approved.
func TestAskAgainKeepsThePin(t *testing.T) {
	t.Parallel()
	_, old := NewOwnKey()
	f := newFakeServer(t, "s")
	c := NewClient(ClientConfig{Server: f.url, Name: "attic", Version: "3.3.0", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc})
	c.makeOwnKey()
	c.stMu.Lock()
	c.pin, c.approved = publicOf(old), true
	c.st.State, c.st.Error = Removed, ErrChanged
	c.stMu.Unlock()
	c.AskAgain(false)
	// The new server says it doesn't know the machine, signed with its own
	// key: the worker asks it.
	_, err := c.hello(context.Background())
	var fresh *unknownHere
	if !errors.As(err, &fresh) {
		t.Fatalf("hello to the new server: %v", err)
	}
	if _, why, err := c.request(context.Background(), fresh); err != nil || why != nil {
		t.Fatalf("asking: %v %+v", err, why)
	}
	c.stMu.Lock()
	pin, candidate := c.pin, c.candidate
	c.stMu.Unlock()
	if !pin.Equal(publicOf(old)) || !candidate.Equal(publicOf(f.key)) || c.ownKey() == nil {
		t.Errorf("asking anew: pinned %x, asking %x", pin, candidate)
	}
	if saved := loadServer(c.cfg.Dir); saved.PublicKey != encodeKey(publicOf(old)) {
		t.Errorf("kept: %+v", saved)
	}
	c.stMu.Lock()
	err = c.pinLocked(publicOf(f.key))
	pin = c.pin
	c.stMu.Unlock()
	if err != nil || !pin.Equal(publicOf(f.key)) || loadServer(c.cfg.Dir).PublicKey != encodeKey(publicOf(f.key)) {
		t.Errorf("approved by the new server: %v %x", err, pin)
	}
}

// ownKey is the worker's own key, nil when it has none.
func (c *Client) ownKey() ed25519.PrivateKey {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.own
}

// A worker whose line gives the server's key pins it before it first
// asks: another machine at the server's address, which answers the ask
// with a key of its own, is a server that changed, and the worker shows
// no code for it. Without the key, the first server to answer is pinned,
// as before.
func TestWorkerGivenTheServersKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	other := newFakeServer(t, "other")
	_, real := NewOwnKey()
	asks := func(key string) (*Client, error) {
		c := NewClient(ClientConfig{Server: other.url, ServerID: serverID, ServerKey: key, Name: "attic", Install: InstallDeb, Dir: t.TempDir(), Caps: nvenc})
		c.makeOwnKey()
		_, _, err := c.request(ctx, &unknownHere{nonceW: newNonce(), nonceS: newNonce()})
		return c, err
	}
	c, err := asks(encodeKey(publicOf(real)))
	c.stMu.Lock()
	pin, code := c.pin, c.st.Code
	c.stMu.Unlock()
	if !errors.Is(err, ErrServerChanged) || !pin.Equal(publicOf(real)) || code != "" {
		t.Errorf("another machine at the address: %v, pinned %x, code %q", err, pin, code)
	}
	if _, err := asks(encodeKey(publicOf(other.key))); err != nil {
		t.Errorf("the server the line names: %v", err)
	}
	if _, err := asks(""); err != nil {
		t.Errorf("no key in the line: %v", err)
	}
}

// A worker with a shared key keeps the server it pinned, or the one its
// line names, as a worker with its own key does: the server keeps only
// the shared key's public half, so nothing in a hello shows it knows the
// key, and a machine at the server's address with another key is a
// changed server, with nothing written for the updater. Leaving
// (`watchmymedia worker leave`) is how a worker follows a server set up
// again. Before, a shared key's worker pinned whatever key answered next
// and wrote its version to update.json.
func TestSharedKeyKeepsItsServer(t *testing.T) {
	t.Parallel()
	_, real := NewOwnKey()
	_, other := NewOwnKey()
	for _, given := range []bool{true, false} {
		t.Run(map[bool]string{true: "its server's key given", false: "the first server pinned"}[given], func(t *testing.T) {
			t.Parallel()
			var answering atomic.Pointer[ed25519.PrivateKey]
			answering.Store(&real)
			addr := impostor(t, func(w http.ResponseWriter, req helloRequest) {
				key := *answering.Load()
				version := "3.3.0"
				if !key.Equal(real) {
					version = "3.4.0"
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(helloSigned(key, req, version, version))
			})
			dir := t.TempDir()
			cfg := ClientConfig{Server: addr, ServerID: serverID, Key: testKey, Name: "attic", Version: "3.3.0", Install: InstallDeb, Dir: dir, Caps: nvenc}
			if given {
				cfg.ServerKey = encodeKey(publicOf(real))
			}
			c := NewClient(cfg)
			pinned := func() ed25519.PublicKey {
				c.stMu.Lock()
				defer c.stMu.Unlock()
				return c.pin
			}
			if !given {
				if _, err := c.hello(context.Background()); err != nil || !pinned().Equal(publicOf(real)) {
					t.Fatalf("the first server: %v, pinned %x", err, pinned())
				}
			}
			answering.Store(&other)
			if _, err := c.hello(context.Background()); !errors.Is(err, ErrServerChanged) {
				t.Errorf("another key at the address: %v", err)
			}
			if !pinned().Equal(publicOf(real)) {
				t.Error("pinned the other machine's key")
			}
			if _, err := os.Stat(filepath.Join(dir, updateFile)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("update.json written for the other machine: %v", err)
			}
			if b, err := os.ReadFile(filepath.Join(dir, serverFile)); err == nil && strings.Contains(string(b), encodeKey(publicOf(other))) { //nolint:gosec // G304: the test's own file
				t.Errorf("server.json names the other machine: %s", b)
			}
			answering.Store(&real)
			if _, err := c.hello(context.Background()); err != nil {
				t.Errorf("its own server again: %v", err)
			}
		})
	}
}

// A pinned server found at a new address, on the word of whatever
// answers there, is kept only once a hello there proves it is that
// server. A machine announcing the server's ID while the server can't be
// reached is left, and the worker goes back to the address it had, not
// taking the other key for its server changing. Before, its address was
// saved in server.json at once, and the worker followed it.
func TestNewAddressKeptOnceProved(t *testing.T) {
	t.Parallel()
	_, real := NewOwnKey()
	_, other := NewOwnKey()
	at := func(key ed25519.PrivateKey) string {
		t.Helper()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/server", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{"id": serverID, "name": "Robin's Server", "version": "3.3.0"})
		})
		mux.HandleFunc("POST "+helloPath, func(w http.ResponseWriter, r *http.Request) {
			var req helloRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(helloSigned(key, req, "3.3.0", "3.3.0"))
		})
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		return srv.URL
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	dir := t.TempDir()
	c := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallDeb, Dir: dir, Caps: nvenc})
	c.makeOwnKey()
	c.stMu.Lock()
	c.server = ServerRef{ID: serverID, Name: "Robin's Server", Address: gone.URL}
	c.pin, c.approved = publicOf(real), true
	c.saveServerLocked()
	c.stMu.Unlock()
	saved := func() string {
		t.Helper()
		var s savedServer
		b, _ := os.ReadFile(filepath.Join(dir, serverFile))
		_ = json.Unmarshal(b, &s)
		return s.Address
	}

	posing := at(other)
	if !c.answers(t.Context(), ServerRef{ID: serverID, Name: "Robin's Server", Address: posing}) {
		t.Fatal("the machine at the new address didn't answer")
	}
	if got := saved(); got != gone.URL {
		t.Errorf("server.json names %s before a hello there", got)
	}
	if _, err := c.hello(t.Context()); !errors.Is(err, errNotServer) {
		t.Errorf("a hello signed by another key at the new address: %v", err)
	}
	if got, kept := c.serverRef().Address, saved(); got != gone.URL || kept != gone.URL || !c.isApproved() || c.ownKey() == nil {
		t.Errorf("after the machine posing as its server: following %s, server.json %s, approved %v", got, kept, c.isApproved())
	}

	moved := at(real)
	if !c.answers(t.Context(), ServerRef{ID: serverID, Name: "Robin's Server", Address: moved}) {
		t.Fatal("the server at its new address didn't answer")
	}
	if got := saved(); got != gone.URL {
		t.Errorf("server.json names %s before a hello there", got)
	}
	if _, err := c.hello(t.Context()); err != nil {
		t.Fatalf("a hello at the server's new address: %v", err)
	}
	if got, kept := c.serverRef().Address, saved(); got != moved || kept != moved {
		t.Errorf("after the server proved itself at its new address: following %s, server.json %s", got, kept)
	}
}
