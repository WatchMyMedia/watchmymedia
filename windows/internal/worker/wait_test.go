package worker

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The app waits for a program that stopped answering to write its control
// file again, as it does when it starts, rather than trying the old one on
// a short timer; it still tries again once the wait has passed, and it
// hears of a folder made after it began.
func TestTheAppWaitsForTheControlFileToBeWrittenAgain(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, ControlFile)
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := written(path)

	start := time.Now()
	if err := waitFile(ctx, dir, ControlFile, old, 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 300*time.Millisecond {
		t.Errorf("tried the file it had tried after %v", took)
	}
	if err := waitFile(ctx, dir, ControlFile, time.Time{}, time.Hour); err != nil {
		t.Fatal(err) // any file will do the first time
	}

	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = os.WriteFile(path, []byte("{}"), 0o600)
		_ = os.Chtimes(path, old.Add(time.Second), old.Add(time.Second))
	}()
	start = time.Now()
	if err := waitFile(ctx, dir, ControlFile, old, time.Hour); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("heard of the new file after %v", took)
	}

	later := filepath.Join(dir, "later")
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = os.Mkdir(later, 0o700)
		time.Sleep(50 * time.Millisecond)
		_ = os.WriteFile(filepath.Join(later, ControlFile), []byte("{}"), 0o600)
	}()
	start = time.Now()
	if err := waitFile(ctx, later, ControlFile, time.Time{}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("heard of the folder's file after %v", took)
	}

	ended, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if waitFile(ended, dir, ControlFile, written(path), time.Hour) == nil {
		t.Error("kept waiting once told to stop")
	}
}
