package workers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A workers key made before keys stood for key pairs is kept as its
// SHA-256 until it is bound to the key pair it stands for (proof.go). These
// tests make such keys as 00068 leaves them.

// oldKey adds a key as a server before key pairs made it, with bindBy as
// 00068 stamps it: its SHA-256 alone. It returns the key and its ID.
func (p *pool) oldKey(t *testing.T, name string, bindBy time.Time) (string, int64) {
	t.Helper()
	key := NewKey()
	h := keyHash(key)
	var id int64
	err := p.conn.QueryRow(`INSERT INTO worker_keys (name, hash, bind_by) VALUES (?, ?, ?) RETURNING id`,
		name, h[:], bindBy.UTC().Format("2006-01-02T15:04:05.000Z")).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.srv.keys.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return key, id
}

// publicKeyOf is key id's public key as kept, nil while it is not bound.
func (p *pool) publicKeyOf(t *testing.T, id int64) []byte {
	t.Helper()
	var public []byte
	if err := p.conn.QueryRow(`SELECT public_key FROM worker_keys WHERE id = ?`, id).Scan(&public); err != nil {
		t.Fatal(err)
	}
	return public
}

// checkBound fails unless key id is kept as the public key of the key pair
// key stands for, with the public key's SHA-256 in place of the key's, and
// named by the ID a worker names the key by.
func (p *pool) checkBound(t *testing.T, id int64, key string) {
	t.Helper()
	var hash, public []byte
	var named *string
	if err := p.conn.QueryRow(`SELECT hash, public_key, shared_id FROM worker_keys WHERE id = ?`, id).Scan(&hash, &public, &named); err != nil {
		t.Fatal(err)
	}
	want := publicOf(sharedPair(key))
	h := sha256.Sum256(want)
	if !bytes.Equal(public, want) || !bytes.Equal(hash, h[:]) || named == nil || *named != sharedKeyID(keyHash(key)) {
		t.Errorf("kept as public key %x, hash %x, named %v", public, hash, named)
	}
	kh := keyHash(key)
	var n int
	if err := p.conn.QueryRow(`SELECT count(*) FROM worker_keys WHERE hash = ? OR public_key = ?`, kh[:], kh[:]).Scan(&n); err != nil || n != 0 {
		t.Errorf("the key's SHA-256 is still kept: %d %v", n, err)
	}
}

// checkLogsHide fails if anything logged holds hash, in any of the forms
// it could be written in.
func (p *pool) checkLogsHide(t *testing.T, hash [sha256.Size]byte) {
	t.Helper()
	forms := []string{hex.EncodeToString(hash[:]), base64.RawURLEncoding.EncodeToString(hash[:]), base64.StdEncoding.EncodeToString(hash[:]), string(hash[:])}
	p.logs.mu.Lock()
	defer p.logs.mu.Unlock()
	for _, rec := range p.logs.all {
		rec.Attrs(func(a slog.Attr) bool {
			for _, f := range forms {
				if strings.Contains(a.Value.String(), f) {
					t.Errorf("%q logs the key's hash as %s", rec.Message, a.Key)
				}
			}
			return true
		})
	}
}

// bound is the message logged when a key is bound.
const bound = "workers key bound to the key pair it stands for: the server keeps its hash no longer"

// An older worker sends a key made before as it is: the server binds it
// to the key pair it stands for then, past the time to bind by a proof as
// well, and keeps its hash no longer. The key still joins after, sent
// itself or proved by its key pair's signature.
func TestOlderWorkerBindsItsKey(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	key, id := p.oldKey(t, "cluster", time.Now().Add(-time.Hour))
	send := p.from(t, "192.168.77.10")
	older := withCaps(t, joinRequest{Key: key, Name: "attic", Version: "3.2.3"}, nvenc)
	if status, b := p.proveVia(t, Prefix+"/join", older, send); status != http.StatusOK {
		t.Fatalf("an older worker's join: %d %s", status, b)
	}
	p.checkBound(t, id, key)
	if p.logs.find(bound, map[string]string{"key": "cluster", "key_id": fmt.Sprint(id)}) == nil {
		t.Error("the bind isn't logged")
	}
	if status, b := p.proveVia(t, Prefix+"/join", older, send); status != http.StatusOK {
		t.Errorf("the older worker again: %d %s", status, b)
	}
	_, reply, status, b := sayHello(t, key, p.from(t, "192.168.77.11"))
	if status != http.StatusOK || reply.Bind {
		t.Errorf("a hello with the key bound: %d %s", status, b)
	}
	if status, b := p.proveVia(t, Prefix+"/join", withCaps(t, joinRequest{Key: key, Name: "cellar", Version: "test"}, nvenc), p.from(t, "192.168.77.11")); status != http.StatusOK {
		t.Errorf("a worker of this version with the key bound: %d %s", status, b)
	}
	p.checkLogsHide(t, keyHash(key))
}

// A worker of this version with a key made before binds it as it first
// joins, proving it knows the key's SHA-256 over its hello and the public
// key it binds: the worker program does it as it joins. A join without
// that proof binds nothing, and is refused.
func TestWorkerBindsAKeyMadeBefore(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	key, id := p.oldKey(t, "cluster", time.Now().Add(30*24*time.Hour))
	send := p.from(t, "192.168.77.10")
	h, reply, status, b := sayHello(t, key, send)
	if status != http.StatusOK || !reply.Bind {
		t.Fatalf("a hello with a key made before: %d %s", status, b)
	}
	join := withCaps(t, joinRequest{Name: "attic", Version: "test", Hello: reply.Nonce, Proof: encodeBytes(h.proof(t, key, reply))}, nvenc)
	body, _ := json.Marshal(join)
	if status, b := send(Prefix+"/join", body); status != http.StatusUnauthorized || p.publicKeyOf(t, id) != nil {
		t.Errorf("a join without the proof that binds: %d %s", status, b)
	}

	c := p.join(t, "ffmpeg", x264, func(cfg *ClientConfig) { cfg.Key = key })
	eventually(t, "the worker did not join", func() bool { return c.Status().State == Joined })
	p.checkBound(t, id, key)
	if p.logs.find(bound, map[string]string{"key": "cluster", "key_id": fmt.Sprint(id)}) == nil {
		t.Error("the bind isn't logged")
	}
	if _, reply, status, _ := sayHello(t, key, send); status != http.StatusOK || reply.Bind {
		t.Errorf("a hello once bound: %d, bind %v", status, reply.Bind)
	}
	p.checkLogsHide(t, keyHash(key))
}

// Two binds of one key at once, through two keyrings on one database as
// two servers would be: exactly one wins, in one statement. The winner's
// key pair binds again, as a join tried again does, and the other never.
func TestFirstBindWins(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	_, id := p.oldKey(t, "cluster", time.Now().Add(time.Hour))
	other, err := NewKeyring(context.Background(), p.q, "")
	if err != nil {
		t.Fatal(err)
	}
	_, a := NewOwnKey()
	_, b := NewOwnKey()
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i, k := range []*Keyring{p.srv.keys, other} {
		public := publicOf([]ed25519.PrivateKey{a, b}[i])
		wg.Go(func() {
			ok, err := k.Bind(context.Background(), id, public)
			if err != nil {
				t.Error(err)
			}
			if ok {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d binds won", wins.Load())
	}
	winner, loser := publicOf(a), publicOf(b)
	if !bytes.Equal(p.publicKeyOf(t, id), winner) {
		winner, loser = loser, winner
	}
	if ok, err := p.srv.keys.Bind(context.Background(), id, winner); !ok || err != nil {
		t.Errorf("the winner again: %v %v", ok, err)
	}
	if ok, err := p.srv.keys.Bind(context.Background(), id, loser); ok || err != nil {
		t.Errorf("the other again: %v %v", ok, err)
	}
	if !bytes.Equal(p.publicKeyOf(t, id), winner) {
		t.Error("the bind changed")
	}
}

// Once a key is bound, its SHA-256 alone, as a copy of the database from
// before held it, proves nothing: a hello naming the key with a key pair
// of its own is refused, and the log names the key by its name and ID,
// never its hash.
func TestHashAloneBindsNothingOnceBound(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	key, id := p.oldKey(t, "cluster", time.Now().Add(time.Hour))
	hash := keyHash(key) // all the copy has
	send := p.from(t, "192.168.77.10")
	if status, b := p.proveVia(t, Prefix+"/join", withCaps(t, joinRequest{Key: key, Name: "attic", Version: "test"}, nvenc), send); status != http.StatusOK {
		t.Fatalf("the key's holder: %d %s", status, b)
	}
	p.checkBound(t, id, key)

	_, mine := NewOwnKey()
	req, _ := json.Marshal(helloRequest{Nonce: encodeBytes(newNonce()), SharedKey: sharedKeyID(hash), PublicKey: encodeKey(publicOf(mine))})
	if status, b := p.from(t, "192.168.77.66")(helloPath, req); status != http.StatusUnauthorized {
		t.Errorf("the hash alone, with a key pair of its own: %d %s", status, b)
	}
	if p.logs.find("worker refused: it names another key pair than the one the key is bound to", map[string]string{"key": "cluster", "key_id": fmt.Sprint(id), "from": "192.168.77.66"}) == nil {
		t.Error("the refusal isn't logged with the key's name and ID")
	}
	if !bytes.Equal(p.publicKeyOf(t, id), publicOf(sharedPair(key))) {
		t.Error("the bind changed")
	}
	p.checkLogsHide(t, hash)
}

// A key made before binds by a worker's proof until the time 00068 gave
// it, and not from then: a worker of this version is refused as for a
// revoked key, and nothing is bound.
func TestBindByProofEnds(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	end := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	key, id := p.oldKey(t, "cluster", end)
	var mu sync.Mutex
	now := end.Add(-time.Second)
	p.srv.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	send := p.from(t, "192.168.77.10")
	if _, reply, status, b := sayHello(t, key, send); status != http.StatusOK || !reply.Bind {
		t.Errorf("a second before: %d %s", status, b)
	}
	mu.Lock()
	now = end
	mu.Unlock()
	if _, _, status, b := sayHello(t, key, send); status != http.StatusUnauthorized {
		t.Errorf("at the end: %d %s", status, b)
	}
	if p.publicKeyOf(t, id) != nil {
		t.Error("bound after the end")
	}
	if p.logs.find("worker refused: the key was made before keys stood for key pairs, and was not bound to one in time: make a new key", map[string]string{"key": "cluster", "key_id": fmt.Sprint(id)}) == nil {
		t.Error("the refusal isn't logged with the key's name and ID")
	}
	p.checkLogsHide(t, keyHash(key))
}

// A revoked key binds nothing: not by a hello, not by a join begun before
// it was revoked, not sent itself, and not by the keyring.
func TestRevokedKeyBindsNothing(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	ctx := context.Background()
	key, id := p.oldKey(t, "cluster", time.Now().Add(time.Hour))
	send := p.from(t, "192.168.77.10")
	h, reply, status, b := sayHello(t, key, send)
	if status != http.StatusOK || !reply.Bind {
		t.Fatalf("a hello: %d %s", status, b)
	}
	if done, err := p.srv.keys.Revoke(ctx, id); !done || err != nil {
		t.Fatal(done, err)
	}
	join := withCaps(t, joinRequest{Name: "attic", Version: "test", Hello: reply.Nonce, Proof: encodeBytes(h.proof(t, key, reply)), BindProof: encodeBytes(h.bindProof(t, key, reply))}, nvenc)
	body, _ := json.Marshal(join)
	if status, b := send(Prefix+"/join", body); status != http.StatusUnauthorized {
		t.Errorf("a join begun before the key was revoked: %d %s", status, b)
	}
	if _, _, status, b := sayHello(t, key, send); status != http.StatusUnauthorized {
		t.Errorf("a hello: %d %s", status, b)
	}
	if status, b := p.proveVia(t, Prefix+"/join", withCaps(t, joinRequest{Key: key, Name: "attic", Version: "3.2.3"}, nvenc), send); status != http.StatusUnauthorized {
		t.Errorf("an older worker sending it: %d %s", status, b)
	}
	if ok, err := p.srv.keys.Bind(ctx, id, publicOf(sharedPair(key))); ok || err != nil {
		t.Errorf("the keyring: %v %v", ok, err)
	}
	if p.publicKeyOf(t, id) != nil {
		t.Error("a revoked key was bound")
	}
}

// The configuration's key (WATCHMYMEDIA_WORKERS_KEY) joins by its key
// pair's signature, worked out from the configuration as the server
// starts, with nothing of it stored, and is never asked to bind.
func TestConfiguredKeyJoinsBySignature(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	send := p.from(t, "192.168.77.10")
	if _, reply, status, b := sayHello(t, testKey, send); status != http.StatusOK || reply.Bind {
		t.Errorf("a hello: %d %s", status, b)
	}
	if status, b := p.proveVia(t, Prefix+"/join", withCaps(t, joinRequest{Key: testKey, Name: "attic", Version: "test"}, nvenc), send); status != http.StatusOK {
		t.Errorf("a join: %d %s", status, b)
	}
	if !bytes.Equal(p.srv.keys.configPublic, publicOf(sharedPair(testKey))) {
		t.Error("the configuration's key pair")
	}
	var keys, settings int
	if err := p.conn.QueryRow(`SELECT count(*) FROM worker_keys`).Scan(&keys); err != nil || keys != 0 {
		t.Errorf("%d keys stored, %v", keys, err)
	}
	h := keyHash(testKey)
	public := publicOf(sharedPair(testKey))
	if err := p.conn.QueryRow(`SELECT count(*) FROM settings WHERE instr(value, ?) > 0 OR instr(value, ?) > 0 OR instr(value, ?) > 0`,
		testKey, encodeBytes(h[:]), encodeKey(public)).Scan(&settings); err != nil || settings != 0 {
		t.Errorf("the key in settings: %d, %v", settings, err)
	}
}
