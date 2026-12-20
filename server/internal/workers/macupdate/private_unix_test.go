//go:build unix

package macupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A link at the private folder's own name is removed, never followed: what
// it leads to (the person's home, or the owner's data/ for the launch
// daemon, which runs as root) is left as it is, and the installer gets a
// folder of its own in the link's place.
func TestPrivateRemovesALinkAtItsName(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data") // the owner's, as the daemon's data/ is
	if err := os.Mkdir(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "update")
	if err := os.Symlink(data, dir); err != nil {
		t.Fatal(err)
	}
	got, err := Private(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(data, "keep.txt")); err != nil || string(b) != "keep" {
		t.Errorf("what the link led to was changed: %q %v", b, err)
	}
	if fi, err := os.Stat(data); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("the folder the link led to: %v %v", fi.Mode(), err)
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("in the link's place: %v %v", fi, err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if got != filepath.Join(real, "update") {
		t.Errorf("the installer uses %s", got)
	}
	// And so the installer's files go there, not into data/.
	if err := (&Record{}).save(got); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(data, recordName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the record went into what the link led to: %v", err)
	}
	// So is a link to a folder that would do, this account's alone: the
	// installer's folder is never one it was led to.
	mine := filepath.Join(root, "mine")
	if err := os.Mkdir(mine, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "other")
	if err := os.Symlink(mine, other); err != nil {
		t.Fatal(err)
	}
	if got, err := Private(other); err != nil || got != filepath.Join(real, "other") {
		t.Fatalf("%s %v", got, err)
	}
	if fi, err := os.Lstat(other); err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		t.Errorf("in the link's place: %v %v", fi, err)
	}
	// A file at its name is removed too.
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Private(file); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(file); err != nil || !fi.IsDir() {
		t.Errorf("a file at its name: %v %v", fi, err)
	}
}

// The folder it returns has no link in it, those above resolved, so a
// link changed later doesn't move it.
func TestPrivateResolvesTheLinksAbove(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	got, err := Private(filepath.Join(link, "update"))
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(got); err != nil || resolved != got {
		t.Errorf("Private gave %s, which is %s", got, resolved)
	}
	if !strings.HasSuffix(got, "/real/update") {
		t.Errorf("Private gave %s", got)
	}
}

// A folder at its name that isn't the account's alone (open to others, or
// another account's) is removed with what it holds and made again, and one
// that can't be made the account's is refused.
func TestPrivateRemakesAFolderNotItsOwn(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "update")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	planted := filepath.Join(dir, recordName)
	if err := os.WriteFile(planted, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Private(dir); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder is %v %v", fi.Mode(), err)
	}
	if _, err := os.Lstat(planted); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("what another account could have put there stays: %v", err)
	}
	// As another account, the folder this one made is another's: it is
	// removed, and the one made again is still not that account's.
	if err := os.WriteFile(planted, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := os.Geteuid() + 1
	if _, err := private(dir, other, func(string) error { return nil }); err == nil {
		t.Error("another account's folder was taken")
	}
	if _, err := os.Lstat(planted); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("another account's folder was kept: %v", err)
	}
}

// A folder above it that another account owns, or that lets others write
// without the sticky bit, is refused.
func TestPrivateRefusesAFolderAboveOthersCanChange(t *testing.T) {
	me := os.Geteuid()
	root := t.TempDir()
	if err := trusted(root, me); err != nil {
		t.Fatalf("this account's own folder: %v", err)
	}
	if err := trusted(root, me+1); err == nil {
		t.Error("another account's folder was trusted")
	}
	open := filepath.Join(root, "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := Private(filepath.Join(open, "update")); err == nil {
		t.Error("made in a folder anyone can write")
	}
	if err := os.Chmod(open, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if _, err := Private(filepath.Join(open, "update")); err != nil {
		t.Errorf("in a folder anyone can write, with the sticky bit: %v", err)
	}
	if err := os.Chmod(open, 0o775); err != nil {
		t.Fatal(err)
	}
	if _, err := Private(filepath.Join(open, "deeper", "update")); err == nil {
		t.Error("made below a folder its group can write")
	}
}
