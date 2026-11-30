package library

import (
	"context"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

// A library has its first folder from the moment it exists, however it was
// made; the folder follows the library's path, and more come after it.
func TestFolders(t *testing.T) {
	_, q := dbtest.Open(t)
	ctx := context.Background()
	lib, err := q.CreateLibrary(ctx, db.CreateLibraryParams{Type: TypeTV, Name: "TV Shows", Path: nat("/mnt/disk1/tv")})
	if err != nil {
		t.Fatal(err)
	}
	folders, err := Folders(ctx, q, lib)
	if err != nil || len(folders) != 1 || folders[0].Path != nat("/mnt/disk1/tv") || folders[0].LibraryID != lib.ID {
		t.Fatalf("a new library's folders: %+v, %v", folders, err)
	}

	if _, err := q.CreateLibraryFolder(ctx, db.CreateLibraryFolderParams{LibraryID: lib.ID, Path: nat("/mnt/disk2/tv")}); err != nil {
		t.Fatal(err)
	}
	if lib, err = q.UpdateLibrary(ctx, db.UpdateLibraryParams{Name: lib.Name, Path: nat("/mnt/disk9/tv"), ID: lib.ID}); err != nil {
		t.Fatal(err)
	}
	roots, err := Roots(ctx, q, lib)
	if err != nil || len(roots) != 2 || roots[0] != nat("/mnt/disk9/tv") || roots[1] != nat("/mnt/disk2/tv") {
		t.Errorf("after the first folder moved and a second was added: %v, %v", roots, err)
	}

	// Two libraries can't hold one folder.
	other, err := q.CreateLibrary(ctx, db.CreateLibraryParams{Type: TypeTV, Name: "More TV", Path: nat("/mnt/disk3/tv")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateLibraryFolder(ctx, db.CreateLibraryFolderParams{LibraryID: other.ID, Path: nat("/mnt/disk2/tv")}); !db.IsUniqueViolation(err) {
		t.Errorf("adding a folder another library holds: %v", err)
	}

	// Removing a library takes its folders with it.
	if err := q.DeleteLibrary(ctx, lib.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := q.ListFolders(ctx); len(left) != 1 || left[0].LibraryID != other.ID {
		t.Errorf("folders after removing a library: %+v", left)
	}
}

func TestRootOfAndBelow(t *testing.T) {
	sep := string(filepath.Separator)
	a, b := filepath.FromSlash("/media/movies"), filepath.FromSlash("/media/movies-4k")
	roots := []string{a, b}
	for _, c := range []struct{ path, root, rel string }{
		{a + sep + "Heat (1995).mkv", a, "Heat (1995).mkv"},
		// A folder whose name starts with another's is not inside it.
		{b + sep + "Heat (1995)" + sep + "Heat.mkv", b, "Heat (1995)" + sep + "Heat.mkv"},
		{b, b, ""},
	} {
		root := RootOf(roots, c.path)
		rel, ok := Below(root, c.path)
		if root != c.root || !ok || rel != c.rel {
			t.Errorf("%s: root %s, rel %q, %v; want %s, %q", c.path, root, rel, ok, c.root, c.rel)
		}
	}
	// A file under no folder is measured from the first, as before.
	if got := RootOf(roots, filepath.FromSlash("/elsewhere/x.mkv")); got != a {
		t.Errorf("a file under no folder: root %s", got)
	}
	if _, ok := Below(a, a+"-4k"+sep+"x.mkv"); ok {
		t.Error("movies-4k counted as below movies")
	}
	// Decomposed on disk, composed as typed.
	typed, onDisk := filepath.FromSlash("/media/Séries"), norm.NFD.String(filepath.FromSlash("/media/Séries"))+sep+"x.mkv"
	if rel, ok := Below(typed, onDisk); !ok || rel != "x.mkv" {
		t.Errorf("a decomposed name below a composed folder: %q, %v", rel, ok)
	}
	if lo, hi := Range(a + sep); lo != a+sep || hi != a+string(filepath.Separator+1) {
		t.Errorf("Range = %q, %q", lo, hi)
	}
}
