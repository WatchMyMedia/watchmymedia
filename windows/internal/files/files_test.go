package files

import (
	"os"
	"path/filepath"
	"testing"
)

// A file left where the new one is made is never written into: here it is
// a link to another file, which keeps what it had.
func TestReplaceMakesItsFileNew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "key")
	other := filepath.Join(dir, "someone else's")
	if err := os.WriteFile(other, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(other, path+".tmp"); err != nil {
		t.Skip("no hard links here:", err)
	}
	if err := Replace(path, []byte("ours")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(other); string(b) != "theirs" {
		t.Errorf("the file left in the way was written into: %q", b)
	}
	if b, _ := os.ReadFile(path); string(b) != "ours" {
		t.Errorf("wrote %q", b)
	}
	if _, err := os.Lstat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("the new file is still beside it: %v", err)
	}
	if err := Replace(path, []byte("again")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "again" {
		t.Errorf("replaced with %q", b)
	}
}
