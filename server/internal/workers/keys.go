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
// any, those an admin made for start-up files and machines' own, kept in
// the database as public keys (a start-up key's made before as its
// SHA-256, until it is bound: proof.go). The keys that still admit are kept
// in memory, read once when it is made and kept in step with each key
// made, bound, renamed or revoked from the rows the write returns
// (keepLocked; a read after it, for another server's writes, is only
// tried), so neither a join nor a request reads the database to
// know them.
type Keyring struct {
	q      *db.Queries
	conn   *sql.DB
	config string
	// configID is the configuration key's ID as a worker names it, and
	// configPublic the public key of the key pair it stands for, worked
	// out once when the keyring is made.
	configID     string
	configPublic ed25519.PublicKey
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
	name string
	hash [sha256.Size]byte
	// machine is the worker the key belongs to, "" for a key made for
	// start-up files; public its public key (nil for a start-up key not
	// bound yet), machineID the ID the machine made. shared is a start-up
	// key's ID as a worker names it, and bindBy when a start-up key not
	// bound yet stops being bound by a proof of its hash.
	machine   string
	public    ed25519.PublicKey
	machineID string
	shared    string
	bindBy    time.Time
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
		k.configPublic = publicOf(sharedPair(config))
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
		l, ok := liveOf(r)
		switch {
		case !ok:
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

// liveOf is the key r holds, as the keyring keeps it; false for a row that
// holds none it can use.
func liveOf(r db.WorkerKey) (liveKey, bool) {
	var h [sha256.Size]byte
	if copy(h[:], r.Hash) != sha256.Size {
		return liveKey{}, false
	}
	l := liveKey{id: r.ID, name: r.Name, hash: h, machine: deref(r.Machine), machineID: deref(r.MachineID)}
	switch {
	case len(r.PublicKey) == ed25519.PublicKeySize:
		l.public = ed25519.PublicKey(r.PublicKey)
	case r.Machine != nil || len(r.PublicKey) != 0:
		return liveKey{}, false
	}
	if r.Machine == nil {
		// A key bound, or made bound, keeps the ID it was named by; one
		// not bound yet is named by its own SHA-256's.
		l.shared = deref(r.SharedID)
		if l.public == nil {
			l.shared = sharedKeyID(h)
			if r.BindBy != nil {
				l.bindBy = db.ParseTime(*r.BindBy)
			}
		}
	}
	return l, true
}

// keepLocked keeps in memory what rows, just written, hold: a key that
// admits takes the place of the one of its ID, or is added; a revoked one
// leaves those that admit, and a machine's is kept as removed. With no read
// after the write, a read that fails can't report a key not made, bound,
// renamed or revoked while it is, and leave it in memory as it was. Under
// mu.
func (k *Keyring) keepLocked(rows ...db.WorkerKey) {
	live, removed := slices.Clone(*k.live.Load()), slices.Clone(*k.removed.Load())
	for _, r := range rows {
		l, ok := liveOf(r)
		live = putKey(live, r.ID, l, ok && r.RevokedAt == nil)
		removed = putKey(removed, r.ID, l, ok && r.RevokedAt != nil && r.Machine != nil)
	}
	k.live.Store(&live)
	k.removed.Store(&removed)
	k.any.Store(k.config != "" || len(live) > 0)
	if len(rows) > 0 {
		k.made.Store(true)
	}
}

// wroteLocked keeps rows, just written, in memory, then reads every key
// again for what another server on the database wrote since: a read that
// fails leaves memory holding the write, which is done. Under mu.
func (k *Keyring) wroteLocked(ctx context.Context, rows []db.WorkerKey) {
	k.keepLocked(rows...)
	_ = k.load(ctx)
}

// putKey is keys with the key of id replaced by l, or l added, when in
// is set, and without it otherwise.
func putKey(keys []liveKey, id int64, l liveKey, in bool) []liveKey {
	i := slices.IndexFunc(keys, func(k liveKey) bool { return k.id == id })
	switch {
	case i >= 0 && in:
		keys[i] = l
	case i >= 0:
		keys = slices.Delete(keys, i, i+1)
	case in:
		keys = append(keys, l)
	}
	return keys
}

// Any reports whether there is a key that admits.
func (k *Keyring) Any() bool { return k.any.Load() }

// Ever reports whether there is a key in the configuration, or was one
// made, revoked since or not: without, no worker can have joined, and an
// admin's list of workers and keys is empty without reading the database.
func (k *Keyring) Ever() bool { return k.config != "" || k.made.Load() }

// Admit reports which shared key key is (the configuration's, or one made
// for start-up files), sent as it is by a worker of an older version:
// compared with a bound key's public key by the key pair it stands for,
// and with a key not bound yet by its hash, every key in constant time.
// bind is the public key to bind the key to (Bind) when it isn't yet:
// whoever sent the key itself holds it.
func (k *Keyring) Admit(key string) (id int64, bind ed25519.PublicKey, ok bool) {
	if k.config != "" && sameKey(k.config, key) {
		return ConfigKeyID, nil, true
	}
	h, public := keyHash(key), publicOf(sharedPair(key))
	found := 0
	for _, l := range *k.live.Load() {
		switch {
		case l.machine != "":
		case l.public != nil && subtle.ConstantTimeCompare(public, l.public) == 1:
			found, id, bind = 1, l.id, nil
		case l.public == nil && subtle.ConstantTimeCompare(h[:], l.hash[:]) == 1:
			found, id, bind = 1, l.id, public
		}
	}
	return id, bind, found == 1
}

// sharedKey is a shared key as a worker's hello names it.
type sharedKey struct {
	id   int64
	name string
	// public is the key's public key; nil for a key not bound yet, whose
	// hash then keys a proof that binds it, until bindBy.
	public ed25519.PublicKey
	hash   [sha256.Size]byte
	bindBy time.Time
}

// Shared is the shared key a worker names by sharedKeyID.
func (k *Keyring) Shared(name string) (sharedKey, bool) {
	if k.configID != "" && name == k.configID {
		return sharedKey{id: ConfigKeyID, name: "the configuration's", public: k.configPublic}, true
	}
	for _, l := range *k.live.Load() {
		if l.shared != "" && l.shared == name {
			return sharedKey{id: l.id, name: l.name, public: l.public, hash: l.hash, bindBy: l.bindBy}, true
		}
	}
	return sharedKey{}, false
}

// Bind keeps public as the public key of shared key id, made before keys
// stood for key pairs, in place of the key's hash: the first bind wins.
// It reports whether the key is bound to public now, by this bind or one
// before it; false when it is bound to another, or revoked.
func (k *Keyring) Bind(ctx context.Context, id int64, public ed25519.PublicKey) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var named string
	for _, l := range *k.live.Load() {
		if l.id == id && l.machine == "" {
			named = l.shared
		}
	}
	h := sha256.Sum256(public)
	rows, err := k.q.BindWorkerKey(ctx, db.BindWorkerKeyParams{PublicKey: public, Hash: h[:], SharedID: &named, ID: id})
	if err != nil {
		return false, err
	}
	if len(rows) > 0 {
		k.wroteLocked(ctx, rows)
		return true, nil
	}
	// Nothing written: a bind came first, on this server or another on the
	// database, or the key was revoked. Only the keys read again tell, and
	// a read that fails undoes no bind.
	if err := k.load(ctx); err != nil {
		return false, err
	}
	return slices.ContainsFunc(*k.live.Load(), func(l liveKey) bool {
		return l.id == id && l.machine == "" && bytes.Equal(l.public, public)
	}), nil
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
		if l.machine != "" && bytes.Equal(l.public, public) {
			return l.id, l.machine, true
		}
	}
	return 0, "", false
}

// Name is the name of key id, while it admits.
func (k *Keyring) Name(id int64) string {
	for _, l := range *k.live.Load() {
		if l.id == id {
			return l.name
		}
	}
	return ""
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
	return slices.ContainsFunc(*k.live.Load(), func(l liveKey) bool { return l.machine != "" && strings.EqualFold(l.machine, name) })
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
	public := publicOf(sharedPair(key))
	h, named := sha256.Sum256(public), sharedKeyID(keyHash(key))
	k.mu.Lock()
	defer k.mu.Unlock()
	row, err := k.q.CreateWorkerKey(ctx, db.CreateWorkerKeyParams{Name: name, Hash: h[:], PublicKey: public, SharedID: &named})
	if err != nil {
		return "", KeyInfo{}, err
	}
	k.keepLocked(row)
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
	k.keepLocked(row)
	return keyInfo(row), nil
}

// RevokeMachine revokes the keys of the worker called name, and reports
// the IDs of those that admitted until now.
func (k *Keyring) RevokeMachine(ctx context.Context, name string) ([]int64, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !slices.ContainsFunc(*k.live.Load(), func(l liveKey) bool { return l.machine == name }) {
		return nil, nil
	}
	rows, err := k.q.RevokeMachineKeys(ctx, &name)
	if err != nil {
		return nil, err
	}
	k.wroteLocked(ctx, rows)
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids, nil
}

// RenameMachine moves the keys of the worker called from to the worker
// called to, with also, which renames its record, in one transaction when
// the keyring has the database's connection.
func (k *Keyring) RenameMachine(ctx context.Context, from, to string, also func(*db.Queries) error) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	var rows []db.WorkerKey
	rename := func(q *db.Queries) error {
		if err := also(q); err != nil {
			return err
		}
		var err error
		rows, err = q.RenameMachineKeys(ctx, db.RenameMachineKeysParams{NewName: &to, OldName: &from})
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
	k.wroteLocked(ctx, rows)
	return nil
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
	rows, err := k.q.RevokeWorkerKey(ctx, id)
	if err != nil {
		return false, err
	}
	k.wroteLocked(ctx, rows)
	return len(rows) > 0, nil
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
