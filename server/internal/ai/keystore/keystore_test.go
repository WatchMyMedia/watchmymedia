package keystore

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A made-up key: no provider issued it.
const testKey = "stand-in-key-0000-abcd"

func TestStoreKeepsAKeyByReference(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Put(NewSecret("  " + testKey + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !refPattern.MatchString(ref) || strings.Contains(ref, "abcd") {
		t.Fatalf("reference %q says something of the key", ref)
	}
	got, err := s.Get(ref)
	if err != nil || got.Reveal() != testKey {
		t.Fatalf("Get = %q, %v", got.Reveal(), err)
	}
	if err := s.Remove(ref); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ref); !errors.Is(err, ErrMissing) {
		t.Errorf("Get after Remove = %v, want ErrMissing", err)
	}
	if err := s.Remove(ref); err != nil {
		t.Errorf("removing a key already gone: %v", err)
	}
	if entries, _ := os.ReadDir(s.dir); len(entries) != 0 {
		t.Errorf("%d files left after Remove", len(entries))
	}
}

// A reference is never a path: one that isn't the store's own shape reads
// and removes nothing.
func TestStoreRefusesOtherNames(t *testing.T) {
	dataDir := t.TempDir()
	s, err := Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dataDir, "other.json")
	if err := os.WriteFile(outside, []byte(`{"v":1,"key":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"", "../other", "other", strings.Repeat("g", 32)} {
		if _, err := s.Get(ref); !errors.Is(err, ErrMissing) {
			t.Errorf("Get(%q) = %v, want ErrMissing", ref, err)
		}
		if err := s.Remove(ref); err != nil {
			t.Errorf("Remove(%q) = %v", ref, err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("a file outside the store was touched: %v", err)
	}
	if _, err := s.Put(Secret{}); err == nil {
		t.Error("an empty key was stored")
	}
}

func TestReconcileRemovesOrphans(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	live, err := s.Put(NewSecret(testKey))
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := s.Put(NewSecret(testKey + "-2"))
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(s.dir, ".0123.tmp")
	other := filepath.Join(s.dir, "notes.txt")
	for _, p := range []string{tmp, other} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	// Within the grace, a key just written whose reference is not saved
	// yet stays.
	if n, err := s.Reconcile(map[string]bool{live: true}, time.Hour, now); err != nil || n != 0 {
		t.Fatalf("within the grace: removed %d, %v", n, err)
	}
	n, err := s.Reconcile(map[string]bool{live: true}, time.Hour, now.Add(2*time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("removed %d, %v; want the orphan and the temporary file", n, err)
	}
	if _, err := s.Get(live); err != nil {
		t.Errorf("the key in use went: %v", err)
	}
	if _, err := s.Get(orphan); !errors.Is(err, ErrMissing) {
		t.Errorf("the orphan stayed: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a file that is not the store's went: %v", err)
	}
}

// However a key is passed along, it prints as "redacted".
func TestSecretNeverPrints(t *testing.T) {
	s := NewSecret(testKey)
	var log strings.Builder
	logger := slog.New(slog.NewJSONHandler(&log, nil))
	logger.Info("saved", "key", s, "in", struct{ Key Secret }{s})
	text := slog.New(slog.NewTextHandler(&log, nil))
	text.Info("saved", "key", s, "ptr", &s)
	asJSON, err := json.Marshal(map[string]any{"key": s, "ptr": &s})
	if err != nil {
		t.Fatal(err)
	}
	printed := []string{
		fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q", s, s, s, s, s), fmt.Sprintf("%v", &s),
		fmt.Sprintf("%v", struct{ K Secret }{s}), fmt.Sprintf("%+v", []Secret{s}),
		fmt.Errorf("provider said no to %v", s).Error(), string(asJSON), log.String(),
	}
	for _, p := range printed {
		if strings.Contains(p, testKey) || strings.Contains(p, "abcd") {
			t.Errorf("the key printed: %s", p)
		}
	}
	if got := s.Scrub("401: key " + testKey + " is not valid"); strings.Contains(got, testKey) {
		t.Errorf("Scrub left the key: %s", got)
	}
}

func TestLast4(t *testing.T) {
	if got := NewSecret(testKey).Last4(); got != "abcd" {
		t.Errorf("Last4 = %q", got)
	}
	// Four characters of a short key would be most of it.
	if got := NewSecret("shortkey").Last4(); got != "" {
		t.Errorf("Last4 of a short key = %q, want none", got)
	}
}
