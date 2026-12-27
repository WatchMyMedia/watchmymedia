package replace

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// files writes the file a reader has open and the one that replaces it.
func files(t *testing.T) (tmp, path string) {
	t.Helper()
	dir := t.TempDir()
	tmp, path = filepath.Join(dir, "r1.m3u8.tmp"), filepath.Join(dir, "r1.m3u8")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	return tmp, path
}

// A file a reader holds open is replaced once the reader closes it. On
// Windows the rename is refused until then, and tried again; elsewhere it
// goes through at once, and the reader goes on reading what it opened.
func TestReplaceWhileRead(t *testing.T) {
	tmp, path := files(t)
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	var waits []time.Duration
	err = rename(tmp, path, func(d time.Duration) {
		if len(waits) == 1 {
			_ = reader.Close() // done with it, as readers close at once
		}
		waits = append(waits, d)
	})
	if err != nil {
		t.Fatalf("replacing a file a reader held: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "new" {
		t.Errorf("after: %q %v", b, err)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("the replacement is still there: %v", err)
	}
	if runtime.GOOS != "windows" {
		if len(waits) != 0 {
			t.Errorf("waited %v", waits)
		}
		return
	}
	if len(waits) != 2 || waits[0] != firstWait || waits[1] != 2*firstWait {
		t.Errorf("waited %v, want %v then %v", waits, firstWait, 2*firstWait)
	}
}

// A folder that is there, or isn't, and what is in it are left as they were.
func TestSyncFolder(t *testing.T) {
	tmp, path := files(t)
	SyncFolder(filepath.Dir(path))
	SyncFolder(filepath.Join(filepath.Dir(path), "no such folder"))
	for _, name := range []string{tmp, path} {
		if _, err := os.Stat(name); err != nil {
			t.Error(err)
		}
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 2 {
		t.Errorf("the folder has %v, %v", entries, err)
	}
}

// A reader that never lets go has the rename refused after a bounded
// number of tries, each wait longer than the last up to lastWait, and
// the replacement is left for the caller.
func TestReplaceGivesUp(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses a rename over an open file")
	}
	tmp, path := files(t)
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	var waits []time.Duration
	if err := rename(tmp, path, func(d time.Duration) { waits = append(waits, d) }); err == nil {
		t.Fatalf("held throughout: %v", err)
	}
	var total time.Duration
	for i, d := range waits {
		if i > 0 && d < waits[i-1] || d > lastWait {
			t.Errorf("waits %v", waits)
		}
		total += d
	}
	if len(waits) != tries-1 || total > 400*time.Millisecond {
		t.Errorf("%d waits, %v in all", len(waits), total)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "old" {
		t.Errorf("the file held: %q %v", b, err)
	}
	if _, err := os.Stat(tmp); err != nil {
		t.Errorf("the replacement: %v", err)
	}
}
