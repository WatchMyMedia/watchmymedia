package worker

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestTheServicesKeyIsSealedOnDisk(t *testing.T) {
	s := Sealed{Path: filepath.Join(t.TempDir(), "key")}
	if k, err := s.Load(); k != "" || err != nil {
		t.Fatalf("a key with no file: %q %v", k, err)
	}
	const key = "machine-key-made-by-the-program"
	if err := s.Save(key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(s.Path)
	if err != nil || bytes.Contains(b, []byte(key)) {
		t.Fatalf("the file holds the key as it is: %v", err)
	}
	if k, err := s.Load(); k != key || err != nil {
		t.Errorf("read back %q: %v", k, err)
	}
	// A file that isn't sealed, or sealed by something else, is refused.
	if err := os.WriteFile(s.Path, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Error("took a key that wasn't sealed")
	}
	if err := s.Delete(); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(); err != nil {
		t.Errorf("deleting nothing: %v", err)
	}
}
