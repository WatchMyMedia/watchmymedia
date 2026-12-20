//go:build unix

package macupdate

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// The record is read only from the installer's own file: a link at its
// name, or a pipe, is no record.
func TestTheRecordIsReadOnlyFromItsFile(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	var r Record
	r.Failed("3.3.1", CodeDownload, "", "x", now)
	elsewhere := t.TempDir()
	if err := r.save(elsewhere); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(elsewhere, recordName), filepath.Join(dir, recordName)); err != nil {
		t.Fatal(err)
	}
	if got := loadRecord(dir); len(got.Tries) != 0 {
		t.Errorf("read through a link: %+v", got)
	}
	if got := loadRecord(elsewhere); len(got.Tries) != 1 {
		t.Fatalf("the record itself: %+v", got)
	}
	pipe := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(pipe, recordName), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan Record, 1)
	go func() { done <- loadRecord(pipe) }()
	select {
	case got := <-done:
		if len(got.Tries) != 0 {
			t.Errorf("read a pipe: %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a pipe at the record's name holds the installer up")
	}
}

// Saving leaves the record and nothing else, whether or not it could be
// written.
func TestSaveLeavesNoTemporaryFile(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	var r Record
	r.Failed("3.3.1", CodeDownload, "", "x", now)
	dir := t.TempDir()
	// One left by a save that stopped part way.
	if err := os.WriteFile(filepath.Join(dir, recordName+".tmp"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	if names := entryNames(t, dir); !slices.Equal(names, []string{recordName}) {
		t.Errorf("saved, the folder holds %v", names)
	}
	// The record's name taken by a folder that isn't empty: the rename
	// fails.
	stuck := t.TempDir()
	if err := os.MkdirAll(filepath.Join(stuck, recordName, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := r.save(stuck); err == nil {
		t.Fatal("saved over a folder")
	}
	if names := entryNames(t, stuck); !slices.Equal(names, []string{recordName}) {
		t.Errorf("after a failed save, the folder holds %v", names)
	}
}

func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// A record saved is on the disk, its folder's names included, before
// save returns: the record saved before a swap is there whatever becomes
// of the swap.
func TestSaveWritesTheFolderToTheDisk(t *testing.T) {
	was := syncFolder
	t.Cleanup(func() { syncFolder = was })
	dir := t.TempDir()
	var synced []string
	syncFolder = func(path string) error {
		if _, err := os.Stat(filepath.Join(path, recordName)); err != nil {
			t.Errorf("the folder was written before the record was in it: %v", err)
		}
		synced = append(synced, path)
		return was(path)
	}
	r := Record{Kept: &Kept{Version: "3.3.1", Swapping: true}}
	if err := r.save(dir); err != nil || !slices.Equal(synced, []string{dir}) {
		t.Errorf("save: %v; synced %v", err, synced)
	}
}
