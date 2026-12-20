//go:build unix

package macupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The files the installer makes in its folder are made new, never through
// a link or over what is there.
func TestCreateNewMakesOnlyANewFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := createNew(target); err == nil {
		_ = f.Close()
		t.Error("made over a file that was there")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if f, err := createNew(link); err == nil {
		_ = f.Close()
		t.Error("made through a link")
	}
	dangling := filepath.Join(dir, "dangling")
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), dangling); err != nil {
		t.Fatal(err)
	}
	if f, err := createNew(dangling); err == nil {
		_ = f.Close()
		t.Error("made through a link to nothing")
	}
	if _, err := os.Lstat(filepath.Join(dir, "elsewhere")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file was made where the link led: %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Errorf("the file the link led to holds %q", b)
	}
	f, err := createNew(filepath.Join(dir, "new"))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if fi, err := os.Stat(filepath.Join(dir, "new")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the new file: %v %v", fi.Mode(), err)
	}
}

func TestOpenNoFollowRefusesALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if f, err := openNoFollow(link); err == nil {
		_ = f.Close()
		t.Error("opened through a link")
	}
	f, err := openNoFollow(target)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

// A download is read only as a regular file of the length the feed said,
// never through a link, and a pipe put at its name doesn't hold it up.
func TestMapFileTakesOnlyTheFileItWasTold(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "image.dmg")
	if err := os.WriteFile(path, []byte("twelve bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, unmap, err := mapFile(path, 12)
	if err != nil || string(b) != "twelve bytes" {
		t.Fatalf("%q %v", b, err)
	}
	unmap()
	for _, n := range []int64{11, 13, 0, -1} {
		if _, _, err := mapFile(path, n); err == nil {
			t.Errorf("a file of 12 bytes mapped as %d", n)
		}
	}
	link := filepath.Join(dir, "link.dmg")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mapFile(link, 12); err == nil {
		t.Error("mapped through a link")
	}
	if fi, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	} else if _, _, err := mapFile(dir, fi.Size()); err == nil || !strings.Contains(err.Error(), "not a file") {
		t.Errorf("a folder of the length asked for: %v", err)
	}
	fifo := filepath.Join(dir, "fifo.dmg")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := mapFile(fifo, 12); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("mapped a pipe")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a pipe at the download's name holds the installer up")
	}
}

// The lock is the installer's own file: a link at its name is refused,
// and what it leads to is left as it is.
func TestTheLockIsNoLink(t *testing.T) {
	dir := t.TempDir()
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(elsewhere, filepath.Join(dir, "lock")); err != nil {
		t.Fatal(err)
	}
	if unlock, err := lock(dir); err == nil {
		unlock()
		t.Error("locked through a link")
	}
	if _, err := os.Lstat(elsewhere); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file was made where the link led: %v", err)
	}
}

// removeFile removes one file, or a link itself; never a folder and all
// it holds.
func TestRemoveFileRemovesOneFile(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeFile(folder); err == nil {
		t.Error("removed a folder")
	}
	if _, err := os.Stat(filepath.Join(folder, "keep")); err != nil {
		t.Errorf("what the folder held: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	if err := removeFile(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "keep")); err != nil {
		t.Errorf("removing the link removed what it led to: %v", err)
	}
	if err := removeFile(filepath.Join(dir, "none")); err != nil {
		t.Errorf("a file that isn't there: %v", err)
	}
}

// The staged copy is held by its folder's handle: another folder put at
// the staging folder's name, or at the copy's, is noticed.
func TestSameEntryNoticesAnotherFolder(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "stage")
	if err := os.MkdirAll(filepath.Join(stage, AppName), 0o700); err != nil {
		t.Fatal(err)
	}
	held, err := holdDir(stage)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	was, err := entryOf(held, AppName)
	if err != nil {
		t.Fatal(err)
	}
	if err := sameEntry(held, stage, AppName, was); err != nil {
		t.Fatalf("nothing changed: %v", err)
	}
	// Another copy at the copy's name.
	if err := os.Rename(filepath.Join(stage, AppName), filepath.Join(dir, "aside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(stage, AppName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := sameEntry(held, stage, AppName, was); err == nil {
		t.Error("another folder at the copy's name")
	}
	if err := os.Remove(filepath.Join(stage, AppName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "aside"), filepath.Join(stage, AppName)); err != nil {
		t.Fatal(err)
	}
	if err := sameEntry(held, stage, AppName, was); err != nil {
		t.Fatalf("put back: %v", err)
	}
	// Another staging folder, holding a copy of its own, or a link to the
	// held one.
	if err := os.Rename(stage, filepath.Join(dir, "stage-aside")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stage, AppName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := sameEntry(held, stage, AppName, was); err == nil {
		t.Error("another staging folder")
	}
	if err := os.RemoveAll(stage); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "stage-aside"), stage); err != nil {
		t.Fatal(err)
	}
	if err := sameEntry(held, stage, AppName, was); err == nil {
		t.Error("a link at the staging folder's name")
	}
	if h, err := holdDir(stage); err == nil {
		_ = h.Close()
		t.Error("held a link")
	}
}

// A file of the app with a name outside it (a hard link made elsewhere)
// could be changed through that name once checked; two names inside the
// app, a link to a file outside and a folder are the app's own.
func TestLinkedOutFindsANameOutsideTheApp(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "Resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(app, "Contents", "Resources", "notes.txt")
	if err := os.WriteFile(notes, []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(notes, filepath.Join(app, "Contents", "notes-again.txt")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(app, "Contents", "outside")); err != nil {
		t.Fatal(err)
	}
	if err := linkedOut(app); err != nil {
		t.Errorf("an app with two names inside it for a file, and a link out: %v", err)
	}
	if err := os.Link(notes, filepath.Join(root, "kept-elsewhere")); err != nil {
		t.Fatal(err)
	}
	err := linkedOut(app)
	if err == nil || !strings.Contains(err.Error(), "outside the app") {
		t.Errorf("a file of the app with a name outside it: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "kept-elsewhere")); err != nil {
		t.Fatal(err)
	}
	if err := linkedOut(app); err != nil {
		t.Errorf("once the name outside is gone: %v", err)
	}
	if err := linkedOut(filepath.Join(root, "missing")); err == nil {
		t.Error("no app at all passes")
	}
}

// An identity is a folder's own, never what a link at its name leads to.
func TestEntryOfTakesNoLink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "folder"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := holdDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	if _, err := entryOf(held, "folder"); err != nil {
		t.Errorf("a folder: %v", err)
	}
	if e, err := entryOf(held, "link"); err == nil {
		t.Errorf("a link to a folder has the identity %v", e)
	}
	if e, err := entryOf(held, "file"); err == nil {
		t.Errorf("a file has the identity %v", e)
	}
}
