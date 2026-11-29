package library

import (
	"context"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"

	"watchmymedia/server/internal/db"
)

// Folders are the folders a library reads, its first (lib.Path) first. A
// library always has one; should its rows ever be missing, its path stands
// in, so nothing that walks a library's folders finds none.
func Folders(ctx context.Context, q *db.Queries, lib db.Library) ([]db.LibraryFolder, error) {
	folders, err := q.ListLibraryFolders(ctx, lib.ID)
	if err != nil {
		return nil, err
	}
	if len(folders) == 0 {
		folders = []db.LibraryFolder{{LibraryID: lib.ID, Path: lib.Path, LastScannedAt: lib.LastScannedAt,
			LastScanError: lib.LastScanError, LastScanErrorAt: lib.LastScanErrorAt}}
	}
	return folders, nil
}

// Roots are a library's folders as cleaned paths, in the folders' order.
func Roots(ctx context.Context, q *db.Queries, lib db.Library) ([]string, error) {
	folders, err := Folders(ctx, q, lib)
	if err != nil {
		return nil, err
	}
	roots := make([]string, len(folders))
	for i, f := range folders {
		roots[i] = filepath.Clean(f.Path)
	}
	return roots, nil
}

// RootOf is the one of roots that holds p: the folder a file is read from,
// which its path relative to the library is measured from. When none does
// (a file indexed before its folder was moved), the first stands in, as
// the library's one folder always did.
func RootOf(roots []string, p string) string {
	best := ""
	for _, r := range roots {
		if _, ok := Below(r, p); ok && len(r) > len(best) {
			best = r
		}
	}
	if best == "" && len(roots) > 0 {
		return roots[0]
	}
	return best
}

// At is lib as read from the one of its folders (roots) that holds p: its
// Path is that folder. Code written for a library of one folder, such as a
// file's path relative to the library or the folder that names its show,
// takes it, so each file is read against the folder it is in.
func At(lib db.Library, roots []string, p string) db.Library {
	lib.Path = RootOf(roots, p)
	return lib
}

// EachFolder lists every library once for each folder it has, as read from
// that folder (At). Code that asks which library holds a path walks it as
// it walked the libraries when each had one folder.
func EachFolder(ctx context.Context, q *db.Queries) ([]db.Library, error) {
	libs, err := q.ListLibraries(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := q.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	paths := map[int64][]string{}
	for _, f := range folders {
		paths[f.LibraryID] = append(paths[f.LibraryID], f.Path)
	}
	out := make([]db.Library, 0, len(folders))
	for _, lib := range libs {
		if len(paths[lib.ID]) == 0 {
			out = append(out, lib)
			continue
		}
		for _, p := range paths[lib.ID] {
			view := lib
			view.Path = p
			out = append(out, view)
		}
	}
	return out, nil
}

// Below returns p relative to dir, when p is dir or below it ("" for dir
// itself). Names are compared as NFC when the bytes differ: folder names on
// real servers are often decomposed while what was typed is not.
func Below(dir, p string) (string, bool) {
	if rel, ok := below(dir, p); ok {
		return rel, true
	}
	return below(norm.NFC.String(dir), norm.NFC.String(p))
}

func below(dir, p string) (string, bool) {
	sep := string(filepath.Separator)
	if p == dir {
		return "", true
	}
	prefix := strings.TrimSuffix(dir, sep) + sep
	if len(p) > len(prefix) && strings.HasPrefix(p, prefix) {
		return p[len(prefix):], true
	}
	return "", false
}

// Range bounds the paths below dir in the path index: from dir and a
// separator up to dir and the byte after it, so "Show" does not take in
// "Show 2".
func Range(dir string) (lo, hi string) {
	sep := filepath.Separator
	dir = strings.TrimSuffix(filepath.Clean(dir), string(sep))
	return dir + string(sep), dir + string(sep+1)
}
