package workers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/netguard"
)

// A key an admin makes is shown once, kept as its hash, admits a worker
// until it is revoked, and is listed without itself; the configuration's
// key is listed first, as set there, and can't be revoked here.
func TestKeyring(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conn, q := dbtest.Open(t)
	k, err := NewKeyring(ctx, q, "")
	if err != nil {
		t.Fatal(err)
	}
	if k.Any() {
		t.Fatal("a server with no key has one")
	}
	if _, _, err := k.Make(ctx, "  "); !errors.Is(err, ErrKeyName) {
		t.Errorf("a key with no name: %v", err)
	}
	key, info, err := k.Make(ctx, " cluster ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, KeyPrefix) || len(key) != len(KeyPrefix)+43 || info.Name != "cluster" || info.Created.IsZero() {
		t.Errorf("made %q, %+v", key, info)
	}
	if !k.Any() {
		t.Error("no key after making one")
	}
	var stored int
	if err := conn.QueryRow(`SELECT count(*) FROM worker_keys WHERE instr(CAST(hash AS TEXT), ?) > 0`, key).Scan(&stored); err != nil || stored != 0 {
		t.Errorf("the key itself is in the database: %d, %v", stored, err)
	}
	// Kept as the public key of the key pair it stands for, and its hash:
	// nothing a proof can be made from, the key's own hash included.
	public, kh := publicOf(sharedPair(key)), keyHash(key)
	var hash, kept []byte
	var named string
	if err := conn.QueryRow(`SELECT hash, public_key, shared_id FROM worker_keys WHERE id = ?`, info.ID).Scan(&hash, &kept, &named); err != nil {
		t.Fatal(err)
	}
	if ph := sha256.Sum256(public); !bytes.Equal(kept, public) || !bytes.Equal(hash, ph[:]) || named != sharedKeyID(kh) {
		t.Errorf("kept as public key %x, hash %x, named %s", kept, hash, named)
	}
	if id, bind, ok := k.Admit(key); !ok || id != info.ID || bind != nil {
		t.Errorf("the key: %d, %v, to bind %v", id, ok, bind)
	}
	for _, wrong := range []string{"", key[:len(key)-1], key + "x", strings.ToUpper(key)} {
		if _, _, ok := k.Admit(wrong); ok {
			t.Errorf("%q admitted", wrong)
		}
	}
	// Another server start reads the same keys.
	again, err := NewKeyring(ctx, q, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := again.Admit(key); !ok || !again.Any() {
		t.Error("the key was not kept")
	}
	if err := k.Used(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	list, err := k.List(ctx)
	if err != nil || len(list) != 1 || list[0].LastUsed == nil || list[0].Revoked != nil || list[0].Configured {
		t.Fatalf("listed %+v, %v", list, err)
	}

	if done, err := k.Revoke(ctx, info.ID); !done || err != nil {
		t.Fatalf("revoking: %v, %v", done, err)
	}
	if _, _, ok := k.Admit(key); ok || k.Any() {
		t.Error("a revoked key still admits")
	}
	if done, err := k.Revoke(ctx, info.ID); done || err != nil {
		t.Errorf("revoking twice: %v, %v", done, err)
	}
	if list, _ := k.List(ctx); len(list) != 1 || list[0].Revoked == nil {
		t.Errorf("a revoked key listed as %+v", list)
	}

	configured, err := NewKeyring(ctx, q, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if id, _, ok := configured.Admit(testKey); !ok || id != ConfigKeyID || !configured.Any() {
		t.Errorf("the configuration's key: %d, %v", id, ok)
	}
	if _, err := configured.Revoke(ctx, ConfigKeyID); !errors.Is(err, ErrNoSuchKey) {
		t.Errorf("revoking the configuration's key: %v", err)
	}
	if list, _ := configured.List(ctx); len(list) != 2 || !list[0].Configured || list[0].ID != ConfigKeyID {
		t.Errorf("listed %+v", list)
	}
}

// The worker routes are there while the server has a key, made at any
// time, and not otherwise: then they are the rest's, which finds nothing.
func TestRoutesFollowKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, q := dbtest.Open(t)
	k, err := NewKeyring(ctx, q, "")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(ctx, Options{Keys: k, Queries: q, Log: testLog})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	rest := http.NotFoundHandler()
	h := httptest.NewServer(Front(rest, netguard.Default().Middleware(srv), k.Any))
	defer h.Close()
	join := func() int {
		res, err := http.Post(h.URL+Prefix+"/join", "application/json", strings.NewReader(`{"key":"wmw_nope","name":"attic","version":"0.9"}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if status := join(); status != http.StatusNotFound {
		t.Errorf("with no key: %d", status)
	}
	// Asking to join is how a server with no key gets its first worker.
	res, err := http.Post(h.URL+askPath, "application/json", strings.NewReader(`{"name":"attic","version":"0.9"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Errorf("asking with no key: %d", res.StatusCode)
	}
	if _, _, err := k.Make(ctx, "cluster"); err != nil {
		t.Fatal(err)
	}
	if status := join(); status != http.StatusUnauthorized {
		t.Errorf("with a key, a wrong one: %d", status)
	}
}
