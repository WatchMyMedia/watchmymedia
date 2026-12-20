package workers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"watchmymedia/server/internal/db"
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

// readsFail is a database whose reads of several rows fail once fail is
// set, as one held by another writer past its wait does.
type readsFail struct {
	db.DBTX
	fail atomic.Bool
}

func (r *readsFail) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if r.fail.Load() {
		return nil, errors.New("database is locked")
	}
	return r.DBTX.QueryContext(ctx, query, args...)
}

// listFails is a connection on which reading every key fails while fail
// is set, and every other query goes through.
type listFails struct {
	db.DBTX
	fail atomic.Bool
}

func (r *listFails) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if r.fail.Load() && strings.Contains(query, "name: ListWorkerKeys") {
		return nil, errors.New("database is locked")
	}
	return r.DBTX.QueryContext(ctx, query, args...)
}

// Renaming a machine, binding a key made before key pairs, removing a
// machine and revoking a key each report what they wrote, and the keys
// in memory follow it, though the keys can't be read again after: the
// keyring keeps the rows each write returns. Before, a read that failed
// after the write reported it failed while it was done, and kept the keys
// as they were before it: a removed machine's key went on admitting until
// the next change read the keys again.
func TestKeyWritesNeedNoReadAfter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conn, q := dbtest.Open(t)
	lists := &listFails{DBTX: conn}
	k, err := NewKeyring(ctx, db.New(lists), "")
	if err != nil {
		t.Fatal(err)
	}
	_, own := NewOwnKey()
	public := publicOf(own)
	if _, err := k.MakeMachine(ctx, "attic", public, "machine-1"); err != nil {
		t.Fatal(err)
	}
	old := NewKey()
	h := keyHash(old)
	var oldID int64
	if err := conn.QueryRowContext(ctx, `INSERT INTO worker_keys (name, hash, bind_by) VALUES ('cluster', ?, '2099-01-01T00:00:00.000Z') RETURNING id`, h[:]).Scan(&oldID); err != nil {
		t.Fatal(err)
	}
	if err := k.load(ctx); err != nil {
		t.Fatal(err)
	}
	lists.fail.Store(true)
	agrees := func(what string) {
		t.Helper()
		read, err := NewKeyring(ctx, q, "")
		if err != nil {
			t.Fatal(err)
		}
		sorted := func(keys []liveKey) []liveKey {
			return slices.SortedFunc(slices.Values(keys), func(a, b liveKey) int { return cmp.Compare(a.id, b.id) })
		}
		if got, want := sorted(*k.live.Load()), sorted(*read.live.Load()); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: keys that admit in memory\n%+v\nin the database\n%+v", what, got, want)
		}
		if got, want := sorted(*k.removed.Load()), sorted(*read.removed.Load()); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: removed keys in memory\n%+v\nin the database\n%+v", what, got, want)
		}
	}

	if err := k.RenameMachine(ctx, "attic", "cellar", func(*db.Queries) error { return nil }); err != nil {
		t.Errorf("renaming: %v", err)
	}
	if _, name, ok := k.Own(public); !ok || name != "cellar" || k.Owned("attic") {
		t.Errorf("renamed, the key joins as %q %v", name, ok)
	}
	agrees("renamed")

	_, bound := NewOwnKey()
	if ok, err := k.Bind(ctx, oldID, publicOf(bound)); !ok || err != nil {
		t.Errorf("binding: %v %v", ok, err)
	}
	if sk, ok := k.Shared(sharedKeyID(h)); !ok || sk.id != oldID || !sk.public.Equal(publicOf(bound)) {
		t.Errorf("bound, the key is %+v %v", sk, ok)
	}
	agrees("bound")

	ids, err := k.RevokeMachine(ctx, "cellar")
	if err != nil || len(ids) != 1 {
		t.Errorf("removing the machine: %v %v", ids, err)
	}
	if _, _, ok := k.Own(public); ok || !k.Removed(public) {
		t.Error("removed, the machine's key still admits")
	}
	agrees("removed")

	if ok, err := k.Revoke(ctx, oldID); !ok || err != nil {
		t.Errorf("revoking: %v %v", ok, err)
	}
	if k.Live(oldID) || k.Any() {
		t.Error("revoked, the key still admits")
	}
	agrees("revoked")
}

// A key made, an approved machine's or an admin's, is reported made and
// admits at once, though the keys can't be read again after its insert:
// the keyring takes it from the row the insert returned, as a read of
// every key would. Before, a failed read after the insert reported the
// approval failed with the machine's key kept, which admitted nothing and
// which removing the machine didn't find to revoke, until the next change
// read the keys again.
func TestMadeKeysAdmitWithNoReadAfter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conn, q := dbtest.Open(t)
	reads := &readsFail{DBTX: conn}
	k, err := NewKeyring(ctx, db.New(reads), "")
	if err != nil {
		t.Fatal(err)
	}
	_, own := NewOwnKey()
	public := publicOf(own)
	reads.fail.Store(true)
	info, err := k.MakeMachine(ctx, "attic", public, "machine-1")
	if err != nil {
		t.Fatalf("approving the machine: %v", err)
	}
	if id, name, ok := k.Own(public); !ok || id != info.ID || name != "attic" || k.MachineID(id) != "machine-1" {
		t.Errorf("the machine's key admits as %d %q %v", id, name, ok)
	}
	key, made, err := k.Make(ctx, "cluster")
	if err != nil {
		t.Fatalf("making a key: %v", err)
	}
	if id, _, ok := k.Admit(key); !ok || id != made.ID || !k.Any() || !k.Ever() {
		t.Errorf("the key made admits as %d %v", id, ok)
	}

	read, err := NewKeyring(ctx, q, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := *k.live.Load(), *read.live.Load(); !reflect.DeepEqual(got, want) {
		t.Errorf("keys kept from the inserts:\n%+v\nread from the database:\n%+v", got, want)
	}
	reads.fail.Store(false)
	if ids, err := k.RevokeMachine(ctx, "attic"); err != nil || len(ids) != 1 || ids[0] != info.ID {
		t.Errorf("removing the machine revoked %v, %v", ids, err)
	}
	if _, _, ok := k.Own(public); ok || !k.Removed(public) {
		t.Error("the removed machine's key still admits")
	}
}
