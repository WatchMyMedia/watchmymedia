package scanner

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/sidecars"
)

// A full scan gives the index every folder it reads, with its subtitle files
// (links and other files left out), and a folder with none as known.
func TestScanRecordsEachFoldersSubtitles(t *testing.T) {
	s, _, _, root, lib := setup(t)
	idx := sidecars.New()
	s.opts.Sidecars = idx
	heat := filepath.Join(root, "Heat (1995)")
	writeOld(t, filepath.Join(heat, "Heat (1995).mkv"), "a")
	writeOld(t, filepath.Join(heat, "Heat (1995).en.srt"), "1")
	writeOld(t, filepath.Join(heat, "notes.txt"), "x")
	if err := os.Symlink(filepath.Join(heat, "Heat (1995).en.srt"), filepath.Join(heat, "Heat (1995).fr.srt")); err != nil {
		t.Fatal(err)
	}
	ronin := filepath.Join(root, "Ronin (1998)")
	writeOld(t, filepath.Join(ronin, "Ronin (1998).mkv"), "b")
	if _, err := s.Scan(t.Context(), lib); err != nil {
		t.Fatal(err)
	}
	if names, ok := idx.Names(heat); !ok || !slices.Equal(names, []string{"Heat (1995).en.srt"}) {
		t.Fatalf("Heat: %v %v", names, ok)
	}
	if names, ok := idx.Names(ronin); !ok || len(names) != 0 {
		t.Fatalf("Ronin: %v %v", names, ok)
	}
}

// The watcher reads a folder's subtitle files again when one arrives or
// goes, without scanning: a play start then finds it without listing.
func TestWatcherRefreshesAFoldersSubtitles(t *testing.T) {
	s, q, _, root, lib := setup(t)
	idx := sidecars.New()
	s.opts.Sidecars = idx
	s.opts.Debounce = 100 * time.Millisecond
	heat := filepath.Join(root, "Heat (1995)")
	writeOld(t, filepath.Join(heat, "Heat (1995).mkv"), "a")
	scanned(t, s, q, lib)
	go s.runWatcher(t.Context())
	waitFor(t, s, func() bool { return s.WatchStatus(lib.ID).State == "watching" })
	sub := filepath.Join(heat, "Heat (1995).en.srt")
	writeOld(t, sub, "1")
	known := func(want bool) bool {
		names, _ := idx.Names(heat)
		return slices.Contains(names, "Heat (1995).en.srt") == want
	}
	deadline := time.Now().Add(15 * time.Second)
	for !known(true) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !known(true) {
		t.Fatal("a new subtitle file never reached the index")
	}
	if err := os.Remove(sub); err != nil {
		t.Fatal(err)
	}
	for !known(false) && time.Now().Before(deadline.Add(15*time.Second)) {
		time.Sleep(50 * time.Millisecond)
	}
	if !known(false) {
		t.Fatal("a removed subtitle file stayed in the index")
	}
}
