//go:build !windows

package keystore

import (
	"os"
	"path/filepath"
	"testing"
)

// The folder is 0700 even if it was made wider, and each key is 0600.
func TestStorePermissions(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Put(NewSecret(testKey))
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(s.dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("folder mode = %v, %v; want 0700", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(s.path(ref)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
}
