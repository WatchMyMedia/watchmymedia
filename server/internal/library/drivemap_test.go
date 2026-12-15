package library

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

// A service can't see the letters someone mapped: Z:\Movies becomes the
// share Z: stood for, for the folder, the library and every file, and a
// folder on another letter, or on a letter that only starts the same, stays.
func TestApplyDriveMap(t *testing.T) {
	_, q := dbtest.Open(t)
	ctx := context.Background()
	dir := t.TempDir()
	movies, err := q.CreateLibrary(ctx, db.CreateLibraryParams{Type: TypeMovie, Name: "Movies", Path: `Z:\Movies`})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateLibraryFolder(ctx, db.CreateLibraryFolderParams{LibraryID: movies.ID, Path: `D:\Films`}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{`Z:\Movies\The Long Field (2001)\The Long Field (2001).mkv`, `D:\Films\Harbour Lights (1999).mkv`} {
		if _, err := q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: movies.ID, Path: p, Mtime: "2026-12-14T00:00:00Z", Parsed: "{}", LastSeenAt: "2026-12-14T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, DriveMapFile), []byte(`[{"drive":"z:","remote":"\\\\media-nas\\Movies\\"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if err := ApplyDriveMap(ctx, q, dir, slog.New(slog.NewTextHandler(&log, nil))); err != nil {
		t.Fatal(err)
	}
	folders, err := q.ListLibraryFolders(ctx, movies.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range folders {
		got[f.Path] = true
	}
	if !got[`\\media-nas\Movies\Movies`] || !got[`D:\Films`] || len(got) != 2 {
		t.Fatalf("folders: %v", got)
	}
	lib, err := q.GetLibrary(ctx, movies.ID)
	if err != nil || lib.Path != `\\media-nas\Movies\Movies` {
		t.Fatalf("library path %q, %v", lib.Path, err)
	}
	if _, err := q.GetMediaFileByPath(ctx, `\\media-nas\Movies\Movies\The Long Field (2001)\The Long Field (2001).mkv`); err != nil {
		t.Fatalf("file not moved: %v", err)
	}
	if _, err := q.GetMediaFileByPath(ctx, `D:\Films\Harbour Lights (1999).mkv`); err != nil {
		t.Fatalf("file on another drive moved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, DriveMapFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("drive map left: %v", err)
	}
	if !bytes.Contains(log.Bytes(), []byte("folders=1 files=1")) {
		t.Fatalf("log: %s", log.String())
	}
	// Nothing to do the next time.
	if err := ApplyDriveMap(ctx, q, dir, slog.Default()); err != nil {
		t.Fatal(err)
	}
}
