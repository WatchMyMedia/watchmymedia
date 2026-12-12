// Package keystore keeps the AI providers' keys: one file a key under the
// data folder, named by an opaque reference that the database holds in the
// key's place. Backups leave the folder out, and it is the server's alone:
// 0700 with 0600 files, or an owner-only access list on Windows. That is
// access control, not encryption against the machine's administrator.
//
// A key is a Secret from the moment it is read from a request until it is
// handed to a provider's client: a type that prints, logs and marshals as
// "redacted", so a key can't reach a log line, an error or a reply by
// being passed along.
package keystore

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Dir is the keys' folder under the data folder.
const Dir = "ai-keys"

const redacted = "redacted"

// Secret is a provider's key. Only Reveal gives the key itself, and only a
// provider's client calls it.
type Secret struct{ value string }

// NewSecret wraps a key as it was typed, without the spaces around it.
func NewSecret(key string) Secret { return Secret{value: strings.TrimSpace(key)} }

// Reveal is the key itself, for the request to its provider.
func (s Secret) Reveal() string { return s.value }

// Empty reports whether there is no key.
func (s Secret) Empty() bool { return s.value == "" }

// Last4 is the key's last four characters, all that is ever shown of it
// again. A key too short to show four of without showing most of it has
// none.
func (s Secret) Last4() string {
	if len(s.value) < 12 {
		return ""
	}
	return s.value[len(s.value)-4:]
}

// Scrub takes the key out of text a provider or a client library wrote,
// such as an error that quotes the request.
func (s Secret) Scrub(text string) string {
	if s.value == "" {
		return text
	}
	return strings.ReplaceAll(text, s.value, redacted)
}

func (Secret) String() string                 { return redacted }
func (Secret) GoString() string               { return "keystore.Secret{redacted}" }
func (Secret) LogValue() slog.Value           { return slog.StringValue(redacted) }
func (Secret) MarshalText() ([]byte, error)   { return []byte(redacted), nil }
func (Secret) MarshalJSON() ([]byte, error)   { return []byte(`"` + redacted + `"`), nil }
func (Secret) MarshalBinary() ([]byte, error) { return []byte(redacted), nil }

// ErrMissing is a key whose file is gone or unreadable: it has to be added
// again.
var ErrMissing = errors.New("keystore: key unavailable")

// Store is the keys' folder.
type Store struct{ dir string }

var refPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Open makes the folder under dataDir if it is not there and leaves it to
// the server's account alone.
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := securePath(dir, true); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

type keyFile struct {
	Version int    `json:"v"`
	Key     string `json:"key"`
}

// Put writes a key under a new reference: to a temporary file first,
// synced and renamed into place, so a crash leaves either nothing or a
// whole file. A file whose reference never reaches the database is an
// orphan that Reconcile removes, never a key in use.
func (s *Store) Put(key Secret) (string, error) {
	if key.Empty() {
		return "", errors.New("keystore: no key")
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	ref := hex.EncodeToString(b[:])
	data, err := json.Marshal(keyFile{Version: 1, Key: key.Reveal()})
	if err != nil {
		return "", err
	}
	tmp := filepath.Join(s.dir, "."+ref+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if err := writeSynced(f, tmp, data); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, s.path(ref)); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if d, err := os.Open(s.dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return ref, nil
}

func writeSynced(f *os.File, path string, data []byte) error {
	if err := securePath(path, false); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Get reads the key a reference names.
func (s *Store) Get(ref string) (Secret, error) {
	if !refPattern.MatchString(ref) {
		return Secret{}, ErrMissing
	}
	data, err := os.ReadFile(s.path(ref))
	if err != nil {
		return Secret{}, ErrMissing
	}
	var file keyFile
	if json.Unmarshal(data, &file) != nil || file.Version != 1 || file.Key == "" {
		return Secret{}, ErrMissing
	}
	return Secret{value: file.Key}, nil
}

// Remove deletes a key; one already gone is not an error.
func (s *Store) Remove(ref string) error {
	if !refPattern.MatchString(ref) {
		return nil
	}
	if err := os.Remove(s.path(ref)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Reconcile removes key files no record refers to, and leftover temporary
// files, once they are older than grace: after a crash between writing a
// key and saving its reference, after an account was deleted with its key
// still stored, or after a restore from a backup, which holds no
// references.
func (s *Store) Reconcile(live map[string]bool, grace time.Duration, now time.Time) (int, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		name := e.Name()
		ref, isKey := strings.CutSuffix(name, ".json")
		if isKey && (!refPattern.MatchString(ref) || live[ref]) {
			continue
		}
		if !isKey && (!strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".tmp")) {
			continue
		}
		info, err := e.Info()
		if err != nil || e.IsDir() || now.Sub(info.ModTime()) < grace {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, name)); err == nil {
			removed++
		}
	}
	return removed, nil
}

func (s *Store) path(ref string) string { return filepath.Join(s.dir, ref+".json") }
