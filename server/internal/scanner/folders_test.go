package scanner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
)

// addFolder gives the library another folder, as Add a folder does.
func addFolder(t *testing.T, q *db.Queries, lib db.Library) (string, db.LibraryFolder) {
	t.Helper()
	dir := t.TempDir()
	f, err := q.CreateLibraryFolder(context.Background(), db.CreateLibraryFolderParams{LibraryID: lib.ID, Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	return dir, f
}

func status(t *testing.T, q *db.Queries, path string) string {
	t.Helper()
	row, err := q.GetMediaFileByPath(context.Background(), path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return row.Status
}

// A library with two folders has the files of both, each read from its own
// folder, and a file that goes from one is missing without touching the
// other folder's.
func TestScanReadsEveryFolder(t *testing.T) {
	s, q, _, first, lib := setup(t)
	ctx := context.Background()
	second, _ := addFolder(t, q, lib)
	heat, heat4k := filepath.Join(first, "Heat (1995)", "Heat (1995).mkv"), filepath.Join(second, "Heat (1995)", "Heat (1995) 2160p.mkv")
	alien := filepath.Join(second, "Alien (1979).mkv")
	writeOld(t, heat, "a")
	writeOld(t, heat4k, "b")
	writeOld(t, alien, "c")

	sum, err := s.Scan(ctx, lib)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Added != 3 || sum.Partial {
		t.Errorf("first scan of two folders: %+v, want 3 added and not partial", sum)
	}
	for _, p := range []string{heat, heat4k, alien} {
		row, err := q.GetMediaFileByPath(ctx, p)
		if err != nil || row.LibraryID != lib.ID || row.Status != "present" {
			t.Errorf("%s: %+v, %v", p, row.Status, err)
		}
	}
	// The name is read from the folder the file is in, not from the first.
	if row, _ := q.GetMediaFileByPath(ctx, heat4k); !strings.Contains(row.Parsed, `"title":"Heat"`) {
		t.Errorf("a file in the second folder was parsed as %s", row.Parsed)
	}

	if err := os.Remove(alien); err != nil {
		t.Fatal(err)
	}
	if sum, err = s.Scan(ctx, lib); err != nil || sum.Missing != 1 || sum.Unchanged != 2 {
		t.Errorf("after a file left the second folder: %+v, %v", sum, err)
	}
	if status(t, q, alien) != "missing" || status(t, q, heat) != "present" || status(t, q, heat4k) != "present" {
		t.Errorf("statuses: alien %s, heat %s, heat 4K %s", status(t, q, alien), status(t, q, heat), status(t, q, heat4k))
	}
}

// One folder that can't be reached fails alone: its files stay as they are
// and its error is kept, while the library's other folder is scanned.
func TestScanUnreachableFolderFailsAlone(t *testing.T) {
	s, q, _, first, lib := setup(t)
	ctx := context.Background()
	second, folder := addFolder(t, q, lib)
	onSecond := filepath.Join(second, "Alien (1979).mkv")
	writeOld(t, filepath.Join(first, "Heat (1995).mkv"), "a")
	writeOld(t, onSecond, "b")
	if _, err := s.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}

	// The second drive goes away, and a film arrives on the first.
	away := second + "-unmounted"
	if err := os.Rename(second, away); err != nil {
		t.Fatal(err)
	}
	writeOld(t, filepath.Join(first, "Ronin (1998).mkv"), "c")
	sum, err := s.Scan(ctx, lib)
	if err != nil {
		t.Fatalf("a scan with one folder away failed: %v", err)
	}
	if sum.Added != 1 || sum.Missing != 0 {
		t.Errorf("scan with one folder away: %+v, want 1 added and none missing", sum)
	}
	if got := status(t, q, onSecond); got != "present" {
		t.Errorf("a file on the folder that is away is %s; it must stay as it was", got)
	}
	f, _ := q.GetLibraryFolder(ctx, folder.ID)
	if f.LastScanError == nil || !strings.Contains(*f.LastScanError, "not accessible") {
		t.Errorf("the folder's error: %v", f.LastScanError)
	}
	got, _ := q.GetLibrary(ctx, lib.ID)
	if got.LastScanError == nil || !strings.Contains(*got.LastScanError, "not accessible") {
		t.Errorf("the library's error: %v", got.LastScanError)
	}
	folders, _ := q.ListLibraryFolders(ctx, lib.ID)
	if folders[0].LastScanError != nil {
		t.Errorf("the folder that was read has an error: %v", *folders[0].LastScanError)
	}

	// Back again: both errors clear.
	if err := os.Rename(away, second); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	f, _ = q.GetLibraryFolder(ctx, folder.ID)
	got, _ = q.GetLibrary(ctx, lib.ID)
	if f.LastScanError != nil || got.LastScanError != nil {
		t.Errorf("after the folder came back: folder %v, library %v", f.LastScanError, got.LastScanError)
	}
}

// With every folder away the scan fails, as a library's one folder always did.
func TestScanFailsWhenNoFolderCanBeRead(t *testing.T) {
	s, q, _, first, lib := setup(t)
	second, _ := addFolder(t, q, lib)
	for _, dir := range []string{first, second} {
		if err := os.Rename(dir, dir+"-unmounted"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Scan(context.Background(), lib); err == nil {
		t.Fatal("a scan with no folder to read succeeded")
	}
}

// A folder added to a library that has been scanned is on its own first
// scan: its files are dated by the files, not all added today.
func TestScanDatesANewFoldersFilesByTheFiles(t *testing.T) {
	s, q, _, first, lib := setup(t)
	ctx := context.Background()
	writeOld(t, filepath.Join(first, "Heat (1995).mkv"), "a")
	scanned(t, s, q, lib)
	lib, _ = q.GetLibrary(ctx, lib.ID)

	second, _ := addFolder(t, q, lib)
	alien := filepath.Join(second, "Alien (1979).mkv")
	writeOld(t, alien, "b")
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(alien, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	row, err := q.GetMediaFileByPath(ctx, alien)
	if err != nil {
		t.Fatal(err)
	}
	if row.AddedAt != db.FormatTime(old) {
		t.Errorf("a file in a new folder was added %s, want its own date %s", row.AddedAt, db.FormatTime(old))
	}
}

// A changed path is scanned in the folder it is in, and only there.
func TestScanPathsFindsTheFolder(t *testing.T) {
	s, q, fp, first, lib := setup(t)
	ctx := context.Background()
	second, _ := addFolder(t, q, lib)
	writeOld(t, filepath.Join(first, "Heat (1995).mkv"), "a")
	if _, err := s.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	calls := fp.calls()
	alien := filepath.Join(second, "Alien (1979).mkv")
	writeOld(t, alien, "b")
	sum, err := s.ScanPaths(ctx, lib, []string{alien})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.Partial || sum.Added != 1 || sum.Unchanged != 0 || fp.calls() != calls+1 {
		t.Errorf("scan of one path in the second folder: %+v, %d probes", sum, fp.calls()-calls)
	}
}

// The watcher covers every folder of a library, and says so for each.
func TestWatcherFollowsEveryFolder(t *testing.T) {
	s, q, _, first, lib := setup(t)
	s.opts.Debounce = 100 * time.Millisecond
	second, _ := addFolder(t, q, lib)
	writeOld(t, filepath.Join(first, "Heat (1995).mkv"), "a")
	writeOld(t, filepath.Join(second, "Alien (1979)", "Alien (1979).mkv"), "b")
	scanned(t, s, q, lib)
	ctx := t.Context()
	ch, cancel := s.bus.Subscribe()
	defer cancel()
	go s.runWatcher(ctx)
	waitFor(t, s, func() bool { return s.WatchStatus(lib.ID).Folders == 3 })
	if st := s.WatchStatus(lib.ID); st.State != "watching" || st.Unwatched != 0 {
		t.Errorf("the library's watch status: %+v", st)
	}
	if a, b := s.FolderWatchStatus(first), s.FolderWatchStatus(second); a.Folders != 1 || b.Folders != 2 || a.State != "watching" || b.State != "watching" {
		t.Errorf("the folders' watch status: %+v and %+v", a, b)
	}

	writeOld(t, filepath.Join(second, "Ronin (1998).mkv"), "c")
	if f := nextScan(t, ch); !f.Partial || f.Added != 1 || f.LibraryID != lib.ID {
		t.Errorf("scan after a file arrived in the second folder: %+v", f)
	}
}

// A trailer is linked against the folder it is in: one beside a movie in
// the library's second folder finds it, and linking leaves the first
// folder's trailers linked.
func TestLinkTrailersInEveryFolder(t *testing.T) {
	s, q, _, first, lib := setup(t)
	ctx := context.Background()
	second, _ := addFolder(t, q, lib)
	onSecond := db.Library{ID: lib.ID, Type: lib.Type, Path: second}
	for _, p := range []string{
		filepath.Join(first, "Heat (1995)", "Heat (1995).mkv"), filepath.Join(first, "Heat (1995)", "trailer.mp4"),
		filepath.Join(second, "Alien (1979)", "Alien (1979).mkv"), filepath.Join(second, "Alien (1979)", "Trailers", "Teaser.mp4"),
		filepath.Join(second, "Ronin (1998).mkv"), filepath.Join(second, "Ronin (1998)-trailer.mkv"),
	} {
		writeOld(t, p, p)
	}
	if _, err := s.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	heat := movieOf(t, q, lib, "Heat (1995)/Heat (1995).mkv", 949)
	alien := movieOf(t, q, onSecond, "Alien (1979)/Alien (1979).mkv", 348)
	ronin := movieOf(t, q, onSecond, "Ronin (1998).mkv", 8195)

	if n, err := LinkTrailers(ctx, q, lib); err != nil || n != 3 {
		t.Fatalf("LinkTrailers changed %d, %v; want 3", n, err)
	}
	for _, c := range []struct {
		lib   db.Library
		rel   string
		movie int64
	}{
		{lib, "Heat (1995)/trailer.mp4", heat},
		{onSecond, "Alien (1979)/Trailers/Teaser.mp4", alien},
		{onSecond, "Ronin (1998)-trailer.mkv", ronin},
	} {
		if got := linkedTo(fileAt(t, q, c.lib, c.rel)); got != c.movie {
			t.Errorf("%s linked to %d, want %d", c.rel, got, c.movie)
		}
	}
	if n, _ := LinkTrailers(ctx, q, lib); n != 0 {
		t.Errorf("linking again changed %d", n)
	}
}
