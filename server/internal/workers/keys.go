package workers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"watchmymedia/server/internal/db"
)

// ConfigKeyID is the ID of the key in the server's configuration
// (WATCHMYMEDIA_WORKERS_KEY), which is not in the database.
const ConfigKeyID int64 = 0

// sameKey compares two keys in constant time, whatever their lengths.
func sameKey(a, b string) bool {
	x, y := keyHash(a), keyHash(b)
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

// keyHash is what is kept of a key: its SHA-256. A key is 32 random bytes,
// which no one guesses from it.
func keyHash(key string) [sha256.Size]byte { return sha256.Sum256([]byte(key)) }

// KeyPrefix starts every key the server makes, so one is known for what it
// is wherever it is pasted.
const KeyPrefix = "wmw_"

// NewKey is a new key: 32 random bytes, base64url after KeyPrefix.
func NewKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return KeyPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// MaxKeyName is the longest name a key is given, in characters.
const MaxKeyName = 64

// Keyring is the keys workers join with: the one in the configuration, if
// any, and those an admin made, kept in the database as their hashes. The
// keys that still admit are kept in memory, read once when it is made and
// again whenever one is made or revoked, so neither a join nor a request
// reads the database to know them.
type Keyring struct {
	q      *db.Queries
	config string
	// live are the database's keys that admit; any is set while there is
	// one, or a configuration key; made while the database has a key, even
	// a revoked one. removed are the hashes of machines' own keys that were
	// revoked, so a removed machine is told so.
	live    atomic.Pointer[[]liveKey]
	removed atomic.Pointer[[][sha256.Size]byte]
	any     atomic.Bool
	made    atomic.Bool
	mu      sync.Mutex // makes and revokes, one at a time
}

type liveKey struct {
	id   int64
	hash [sha256.Size]byte
	// machine is the worker the key belongs to, "" for a key made for
	// start-up files.
	machine string
}

// NewKeyring reads the keys that admit from q, with config, the
// configuration's key ("" for none).
func NewKeyring(ctx context.Context, q *db.Queries, config string) (*Keyring, error) {
	k := &Keyring{q: q, config: config}
	if err := k.load(ctx); err != nil {
		return nil, err
	}
	return k, nil
}

func (k *Keyring) load(ctx context.Context) error {
	rows, err := k.q.ListWorkerKeys(ctx)
	if err != nil {
		return err
	}
	live := make([]liveKey, 0, len(rows))
	var removed [][sha256.Size]byte
	for _, r := range rows {
		var h [sha256.Size]byte
		if copy(h[:], r.Hash) != sha256.Size {
			continue
		}
		switch {
		case r.RevokedAt == nil:
			live = append(live, liveKey{id: r.ID, hash: h, machine: deref(r.Machine)})
		case r.Machine != nil:
			removed = append(removed, h)
		}
	}
	k.live.Store(&live)
	k.removed.Store(&removed)
	k.any.Store(k.config != "" || len(live) > 0)
	k.made.Store(len(rows) > 0)
	return nil
}

// Any reports whether there is a key that admits.
func (k *Keyring) Any() bool { return k.any.Load() }

// Ever reports whether there is a key in the configuration, or was one
// made, revoked since or not: without, no worker can have joined, and an
// admin's list of workers and keys is empty without reading the database.
func (k *Keyring) Ever() bool { return k.config != "" || k.made.Load() }

// Admit reports which key key is, comparing its hash with every key's in
// constant time.
func (k *Keyring) Admit(key string) (int64, bool) {
	if k.config != "" && sameKey(k.config, key) {
		return ConfigKeyID, true
	}
	h := keyHash(key)
	found, id := 0, int64(0)
	for _, l := range *k.live.Load() {
		if subtle.ConstantTimeCompare(h[:], l.hash[:]) == 1 {
			found, id = 1, l.id
		}
	}
	return id, found == 1
}

// Machine is the worker key id belongs to, "" for a key made for
// start-up files or the configuration's.
func (k *Keyring) Machine(id int64) string {
	for _, l := range *k.live.Load() {
		if l.id == id {
			return l.machine
		}
	}
	return ""
}

// Removed reports whether key was a machine's own key, revoked when an
// admin removed the machine.
func (k *Keyring) Removed(key string) bool {
	h := keyHash(key)
	found := 0
	for _, r := range *k.removed.Load() {
		found |= subtle.ConstantTimeCompare(h[:], r[:])
	}
	return found == 1
}

// Used records that key id admitted a worker now.
func (k *Keyring) Used(ctx context.Context, id int64) error {
	if id == ConfigKeyID {
		return nil
	}
	return k.q.TouchWorkerKey(ctx, id)
}

// KeyInfo is a key as an admin sees it: never the key itself.
type KeyInfo struct {
	// ID is ConfigKeyID for the configuration's key.
	ID   int64
	Name string
	// Configured is the key set in the server's configuration, which only
	// the configuration changes.
	Configured bool
	Created    time.Time
	LastUsed   *time.Time
	Revoked    *time.Time
	// Machine is the worker a machine's own key belongs to, "" for a key
	// made for start-up files.
	Machine string
}

// ErrKeyName refuses a key's name.
var ErrKeyName = errors.New("a key's name is 1 to 64 characters")

// Make makes a key called name and returns it, the one time it is seen.
func (k *Keyring) Make(ctx context.Context, name string) (string, KeyInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxKeyName {
		return "", KeyInfo{}, ErrKeyName
	}
	key := NewKey()
	h := keyHash(key)
	k.mu.Lock()
	defer k.mu.Unlock()
	row, err := k.q.CreateWorkerKey(ctx, db.CreateWorkerKeyParams{Name: name, Hash: h[:]})
	if err != nil {
		return "", KeyInfo{}, err
	}
	if err := k.load(ctx); err != nil {
		return "", KeyInfo{}, err
	}
	return key, keyInfo(row), nil
}

// MakeMachine makes the worker called name a key of its own, when an
// admin approves the machine asking to join, and returns it the one time
// it is seen.
func (k *Keyring) MakeMachine(ctx context.Context, name string) (string, KeyInfo, error) {
	key := NewKey()
	h := keyHash(key)
	k.mu.Lock()
	defer k.mu.Unlock()
	row, err := k.q.CreateMachineKey(ctx, db.CreateMachineKeyParams{Name: name, Hash: h[:], Machine: &name})
	if err != nil {
		return "", KeyInfo{}, err
	}
	if err := k.load(ctx); err != nil {
		return "", KeyInfo{}, err
	}
	return key, keyInfo(row), nil
}

// RevokeMachine revokes the keys of the worker called name, and reports
// the IDs of those that admitted until now.
func (k *Keyring) RevokeMachine(ctx context.Context, name string) ([]int64, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var ids []int64
	for _, l := range *k.live.Load() {
		if l.machine == name {
			ids = append(ids, l.id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if _, err := k.q.RevokeMachineKeys(ctx, &name); err != nil {
		return nil, err
	}
	return ids, k.load(ctx)
}

// RenameMachine moves the keys of the worker called from to the worker
// called to.
func (k *Keyring) RenameMachine(ctx context.Context, from, to string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.q.RenameMachineKeys(ctx, db.RenameMachineKeysParams{NewName: &to, OldName: &from}); err != nil {
		return err
	}
	return k.load(ctx)
}

// ErrNoSuchKey is a key that isn't there to revoke, or the configuration's.
var ErrNoSuchKey = errors.New("no such key: the configuration's key is changed in the configuration")

// Revoke stops key id admitting anyone; it reports whether it did now. The
// workers that joined with it are cut off by the Server (RevokeKey).
func (k *Keyring) Revoke(ctx context.Context, id int64) (bool, error) {
	if id == ConfigKeyID {
		return false, ErrNoSuchKey
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	n, err := k.q.RevokeWorkerKey(ctx, id)
	if err != nil {
		return false, err
	}
	return n > 0, k.load(ctx)
}

// List is every key, the configuration's first: revoked ones too. With no
// key ever, it reads nothing.
func (k *Keyring) List(ctx context.Context) ([]KeyInfo, error) {
	if !k.Ever() {
		return []KeyInfo{}, nil
	}
	rows, err := k.q.ListWorkerKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyInfo, 0, len(rows)+1)
	if k.config != "" {
		out = append(out, KeyInfo{ID: ConfigKeyID, Name: "Set in configuration", Configured: true})
	}
	for _, r := range rows {
		out = append(out, keyInfo(r))
	}
	return out, nil
}

func keyInfo(r db.WorkerKey) KeyInfo {
	return KeyInfo{ID: r.ID, Name: r.Name, Created: db.ParseTime(r.CreatedAt), LastUsed: db.ParseTimePtr(r.LastUsedAt), Revoked: db.ParseTimePtr(r.RevokedAt),
		Machine: deref(r.Machine)}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
