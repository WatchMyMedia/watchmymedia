package workers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"slices"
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
// any, those an admin made for start-up files, kept in the database as
// their hashes, and machines' own, kept as their public keys. The keys
// that still admit are kept in memory, read once when it is made and again
// whenever one is made or revoked, so neither a join nor a request reads
// the database to know them.
type Keyring struct {
	q      *db.Queries
	conn   *sql.DB
	config string
	// configID is the configuration key's ID as a worker names it.
	configID string
	// live are the database's keys that admit; any is set while there is
	// one, or a configuration key; made while the database has a key, even
	// a revoked one. removed are machines' own keys that were revoked, so a
	// removed machine is told so, and a machine that asks again gets its
	// name back.
	live    atomic.Pointer[[]liveKey]
	removed atomic.Pointer[[]liveKey]
	any     atomic.Bool
	made    atomic.Bool
	mu      sync.Mutex // makes and revokes, one at a time
}

type liveKey struct {
	id   int64
	hash [sha256.Size]byte
	// machine is the worker the key belongs to, "" for a key made for
	// start-up files; public its public key, machineID the ID the machine
	// made. shared is a start-up key's ID as a worker names it.
	machine   string
	public    ed25519.PublicKey
	machineID string
	shared    string
}

// noKeys is a keyring with no keys and no database, for a server given
// none: it admits nothing.
func noKeys() *Keyring {
	k := &Keyring{}
	k.live.Store(&[]liveKey{})
	k.removed.Store(&[]liveKey{})
	return k
}

// NewKeyring reads the keys that admit from q, with config, the
// configuration's key ("" for none).
func NewKeyring(ctx context.Context, q *db.Queries, config string) (*Keyring, error) {
	k := &Keyring{q: q, config: config}
	if config != "" {
		k.configID = sharedKeyID(keyHash(config))
	}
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
	var removed []liveKey
	for _, r := range rows {
		var h [sha256.Size]byte
		if copy(h[:], r.Hash) != sha256.Size {
			continue
		}
		l := liveKey{id: r.ID, hash: h, machine: deref(r.Machine), machineID: deref(r.MachineID)}
		if r.Machine != nil {
			if len(r.PublicKey) != ed25519.PublicKeySize {
				continue
			}
			l.public = ed25519.PublicKey(r.PublicKey)
		} else {
			l.shared = sharedKeyID(h)
		}
		switch {
		case r.RevokedAt == nil:
			live = append(live, l)
		case r.Machine != nil:
			removed = append(removed, l)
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

// Admit reports which shared key key is (the configuration's, or one made
// for start-up files), comparing its hash with every key's in constant
// time.
func (k *Keyring) Admit(key string) (int64, bool) {
	if k.config != "" && sameKey(k.config, key) {
		return ConfigKeyID, true
	}
	h := keyHash(key)
	found, id := 0, int64(0)
	for _, l := range *k.live.Load() {
		if l.machine == "" && subtle.ConstantTimeCompare(h[:], l.hash[:]) == 1 {
			found, id = 1, l.id
		}
	}
	return id, found == 1
}

// Shared is the shared key a worker names by sharedKeyID: its ID and the
// hash its proofs are keyed with.
func (k *Keyring) Shared(name string) (int64, [sha256.Size]byte, bool) {
	if k.configID != "" && name == k.configID {
		return ConfigKeyID, keyHash(k.config), true
	}
	for _, l := range *k.live.Load() {
		if l.shared != "" && l.shared == name {
			return l.id, l.hash, true
		}
	}
	return 0, [sha256.Size]byte{}, false
}

// Live reports whether key id still admits.
func (k *Keyring) Live(id int64) bool {
	if id == ConfigKeyID {
		return k.config != ""
	}
	return slices.ContainsFunc(*k.live.Load(), func(l liveKey) bool { return l.id == id })
}

// Own is the machine's own key whose public half is public: its ID and
// the worker it belongs to.
func (k *Keyring) Own(public ed25519.PublicKey) (int64, string, bool) {
	for _, l := range *k.live.Load() {
		if l.public != nil && bytes.Equal(l.public, public) {
			return l.id, l.machine, true
		}
	}
	return 0, "", false
}

// MachineID is the ID of the machine own key id was made for.
func (k *Keyring) MachineID(id int64) string {
	for _, l := range *k.live.Load() {
		if l.id == id {
			return l.machineID
		}
	}
	return ""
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

// Removed reports whether public was a machine's own key, revoked when an
// admin removed the machine or it left.
func (k *Keyring) Removed(public ed25519.PublicKey) bool {
	return slices.ContainsFunc(*k.removed.Load(), func(l liveKey) bool { return bytes.Equal(l.public, public) })
}

// Owned reports whether a machine's own key joins as the worker called
// name, which a shared key then can't take.
func (k *Keyring) Owned(name string) bool {
	return slices.ContainsFunc(*k.live.Load(), func(l liveKey) bool { return l.public != nil && strings.EqualFold(l.machine, name) })
}

// FormerName is the name of the worker the machine with machineID last
// had a key for, revoked since; "" when it had none.
func (k *Keyring) FormerName(machineID string) string {
	name := ""
	if machineID == "" {
		return name
	}
	for _, l := range *k.removed.Load() {
		if l.machineID == machineID {
			name = l.machine // the latest, by ID
		}
	}
	return name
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

// MakeMachine keeps public as the own key of the worker called name, the
// machine with machineID, when an admin approves the machine asking to
// join.
func (k *Keyring) MakeMachine(ctx context.Context, name string, public ed25519.PublicKey, machineID string) (KeyInfo, error) {
	h := sha256.Sum256(public)
	var id *string
	if machineID != "" {
		id = &machineID
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	row, err := k.q.CreateMachineKey(ctx, db.CreateMachineKeyParams{Name: name, Hash: h[:], Machine: &name, PublicKey: public, MachineID: id})
	if err != nil {
		return KeyInfo{}, err
	}
	if err := k.load(ctx); err != nil {
		return KeyInfo{}, err
	}
	return keyInfo(row), nil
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
// called to, with also, which renames its record, in one transaction when
// the keyring has the database's connection.
func (k *Keyring) RenameMachine(ctx context.Context, from, to string, also func(*db.Queries) error) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	rename := func(q *db.Queries) error {
		if err := also(q); err != nil {
			return err
		}
		_, err := q.RenameMachineKeys(ctx, db.RenameMachineKeysParams{NewName: &to, OldName: &from})
		return err
	}
	if k.conn == nil {
		if err := rename(k.q); err != nil {
			return err
		}
	} else {
		tx, err := k.conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := rename(k.q.WithTx(tx)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return k.load(ctx)
}

// InTransactions gives the keyring the database's connection, so a
// worker's rename moves its record and its keys together.
func (k *Keyring) InTransactions(conn *sql.DB) { k.conn = conn }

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
