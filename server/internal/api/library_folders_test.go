package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"watchmymedia/server/internal/db"
)

// seedFile indexes a present file at path in a library, as a scan would.
func seedFile(t *testing.T, srv *testEnv, lib db.Library, path string) db.MediaFile {
	t.Helper()
	f, err := srv.q.UpsertMediaFile(t.Context(), db.UpsertMediaFileParams{LibraryID: lib.ID, Path: path, Size: 1,
		Mtime: "2026-01-01T00:00:00.000Z", Parsed: "{}", LastSeenAt: "2026-01-01T00:00:00.000Z", AddedAt: "2026-01-01T00:00:00.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func seedMovie(t *testing.T, srv *testEnv, lib db.Library, tmdbID int64, title string, files ...db.MediaFile) db.Movie {
	t.Helper()
	m, err := srv.q.UpsertMovie(t.Context(), db.UpsertMovieParams{LibraryID: lib.ID, TmdbID: tmdbID, Title: title, Genres: "[]", Credits: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := srv.q.SetMediaFileMatch(t.Context(), db.SetMediaFileMatchParams{MatchStatus: "matched", MovieID: &m.ID, ID: f.ID}); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

// newLibrary makes a library on a folder that exists.
func newLibrary(t *testing.T, srv *testEnv, typ, name string) db.Library {
	t.Helper()
	lib, err := srv.q.CreateLibrary(t.Context(), db.CreateLibraryParams{Type: typ, Name: name, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func firstFolder(t *testing.T, srv *testEnv, lib db.Library) db.LibraryFolder {
	t.Helper()
	folders, err := srv.q.ListLibraryFolders(t.Context(), lib.ID)
	if err != nil || len(folders) == 0 {
		t.Fatal(folders, err)
	}
	return folders[0]
}

// A library's reply lists its folders, the first being its path, and counts
// each folder's files when asked. A folder is added to it, and one that is
// in or around a folder some library already has is refused.
func TestLibraryFolders(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	lib := newLibrary(t, srv, "movie", "Films")
	second := t.TempDir()
	seedFile(t, srv, lib, filepath.Join(lib.Path, "Heat (1995).mkv"))
	seedFile(t, srv, lib, filepath.Join(lib.Path, "Ronin (1998).mkv"))

	url := fmt.Sprintf("%s/api/libraries/%d", srv.URL, lib.ID)
	var got Library
	doJSON(t, srv.client, http.MethodGet, url, "", &got)
	if len(got.Folders) != 1 || got.Folders[0].Path != lib.Path || got.Path != lib.Path || got.Folders[0].FileCount != nil {
		t.Fatalf("a library of one folder: %+v", got.Folders)
	}

	add := func(path string) reply {
		return doJSON(t, srv.client, http.MethodPost, url+"/folders", fmt.Sprintf(`{"path":%q}`, path), &got)
	}
	if r := add(second); r.StatusCode != http.StatusCreated || len(got.Folders) != 2 || got.Folders[1].Path != second || got.Path != lib.Path {
		t.Fatalf("adding a folder: %d %s", r.StatusCode, r.Body)
	}
	seedFile(t, srv, lib, filepath.Join(second, "Alien (1979).mkv"))

	inside := filepath.Join(second, "Extras")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		path string
		code int
	}{
		"the same folder again":            {second, http.StatusConflict},
		"a folder inside one it has":       {inside, http.StatusConflict},
		"a folder that holds one it has":   {filepath.Dir(second), http.StatusConflict},
		"a folder that isn't there":        {filepath.Join(second, "missing"), http.StatusUnprocessableEntity},
		"a path that isn't absolute":       {"movies", http.StatusUnprocessableEntity},
		"a folder another library is on":   {newLibrary(t, srv, "tv", "Shows").Path, http.StatusConflict},
		"a folder inside the first folder": {mkdir(t, filepath.Join(lib.Path, "More")), http.StatusConflict},
	} {
		if r := add(c.path); r.StatusCode != c.code {
			t.Errorf("%s: %d %s, want %d", name, r.StatusCode, r.Body, c.code)
		}
	}

	var list LibraryList
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries?folderCounts=true", "", &list)
	var counted *Library
	for i := range list.Items {
		if list.Items[i].ID == lib.ID {
			counted = &list.Items[i]
		}
	}
	if counted == nil || len(counted.Folders) != 2 || counted.Folders[0].FileCount == nil || *counted.Folders[0].FileCount != 2 ||
		counted.Folders[1].FileCount == nil || *counted.Folders[1].FileCount != 1 || counted.FileCount != 3 {
		t.Errorf("the folders' file counts: %+v", counted)
	}
	var plain LibraryList
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries", "", &plain)
	for _, l := range plain.Items {
		if len(l.Folders) == 0 || l.Folders[0].FileCount != nil {
			t.Errorf("without folderCounts, %s: %+v", l.Name, l.Folders)
		}
	}
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// Removing a folder says first what goes, takes its files out of the
// library, and is refused for a library's only folder and for a folder of
// another library.
func TestRemoveLibraryFolder(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ctx := t.Context()
	lib := newLibrary(t, srv, "movie", "Films")
	other := newLibrary(t, srv, "movie", "More films")
	second, err := srv.q.CreateLibraryFolder(ctx, db.CreateLibraryFolderParams{LibraryID: lib.ID, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	heat := seedMovie(t, srv, lib, 949, "Heat", seedFile(t, srv, lib, filepath.Join(lib.Path, "Heat (1995).mkv")), seedFile(t, srv, lib, filepath.Join(second.Path, "Heat (1995) 2160p.mkv")))
	alien := seedMovie(t, srv, lib, 348, "Alien", seedFile(t, srv, lib, filepath.Join(second.Path, "Alien (1979).mkv")))

	url := fmt.Sprintf("%s/api/libraries/%d/folders/%d", srv.URL, lib.ID, second.ID)
	var removal LibraryFolderRemoval
	if r := doJSON(t, srv.client, http.MethodGet, url+"/removal", "", &removal); r.StatusCode != http.StatusOK || removal.Files != 2 || removal.Titles != 1 {
		t.Fatalf("what removing it would remove: %d %+v", r.StatusCode, removal)
	}
	if _, err := srv.q.GetMovie(ctx, alien.ID); err != nil {
		t.Fatalf("asking removed a movie: %v", err)
	}

	wrong := fmt.Sprintf("%s/api/libraries/%d/folders/%d", srv.URL, other.ID, second.ID)
	if r := doJSON(t, srv.client, http.MethodDelete, wrong, "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("removing a folder through another library: %d", r.StatusCode)
	}
	if r := doJSON(t, srv.client, http.MethodDelete, url, "", nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("removing the folder: %d %s", r.StatusCode, r.Body)
	}
	if _, err := srv.q.GetMovie(ctx, alien.ID); err == nil {
		t.Error("a movie with no file left is still there")
	}
	if files, _ := srv.q.ListMovieFiles(ctx, &heat.ID); len(files) != 1 {
		t.Errorf("a movie with a file in the folder that stays has %d files", len(files))
	}

	only := fmt.Sprintf("%s/api/libraries/%d/folders/%d", srv.URL, lib.ID, firstFolder(t, srv, lib).ID)
	for _, u := range []string{only, only + "/removal"} {
		method := http.MethodDelete
		if strings.HasSuffix(u, "/removal") {
			method = http.MethodGet
		}
		if r := doJSON(t, srv.client, method, u, "", nil); r.StatusCode != http.StatusConflict || !strings.Contains(string(r.Body), "only folder") {
			t.Errorf("%s on a library's only folder: %d %s", method, r.StatusCode, r.Body)
		}
	}
}

// Moving a library's folder into another of its type says first what it
// would do, then makes one library of the two: a film both have is one, the
// library left empty goes with the rows people arranged on its page, and
// the reply counts both.
func TestMoveLibraryFolders(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ctx := t.Context()
	movies, uhd := newLibrary(t, srv, "movie", "Films"), newLibrary(t, srv, "movie", "Films 4K")
	heat := seedMovie(t, srv, movies, 949, "Heat", seedFile(t, srv, movies, filepath.Join(movies.Path, "Heat (1995).mkv")))
	seedMovie(t, srv, uhd, 949, "Heat", seedFile(t, srv, uhd, filepath.Join(uhd.Path, "Heat (1995) 2160p.mkv")))
	seedMovie(t, srv, uhd, 348, "Alien", seedFile(t, srv, uhd, filepath.Join(uhd.Path, "Alien (1979).mkv")))
	// Someone arranged the rows on the 4K library's page.
	ref := screenRef{Name: libraryScreenName(uhd.ID), LibraryID: uhd.ID}
	if _, err := srv.conn.ExecContext(ctx, `INSERT INTO user_preferences (user_id, key, value) SELECT id, ?, '{}' FROM users LIMIT 1`, ref.prefKey()); err != nil {
		t.Fatal(err)
	}
	folder := firstFolder(t, srv, uhd)

	url := fmt.Sprintf("%s/api/libraries/%d/folders/move", srv.URL, movies.ID)
	check := func(what string, r reply, m LibraryFolderMove) {
		t.Helper()
		if r.StatusCode != http.StatusOK || m.Library.ID != movies.ID || m.Files != 2 || m.InBoth != 1 || m.Arrive != 1 || m.Reread ||
			len(m.Folders) != 1 || m.Folders[0] != folder.Path || len(m.Removed) != 1 || m.Removed[0].Name != "Films 4K" || m.Layouts != 1 {
			t.Errorf("%s: %d %s", what, r.StatusCode, r.Body)
		}
	}
	var plan LibraryFolderMove
	check("the preview", doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s?folders=%d", url, folder.ID), "", &plan), plan)
	if _, err := srv.q.GetLibrary(ctx, uhd.ID); err != nil {
		t.Fatalf("the preview removed the library: %v", err)
	}

	var done LibraryFolderMove
	check("the move", doJSON(t, srv.client, http.MethodPost, url, fmt.Sprintf(`{"folders":[%d]}`, folder.ID), &done), done)
	if _, err := srv.q.GetLibrary(ctx, uhd.ID); err == nil {
		t.Error("the library left empty is still there")
	}
	if files, _ := srv.q.ListMovieFiles(ctx, &heat.ID); len(files) != 2 {
		t.Errorf("Heat has %d files, want both versions", len(files))
	}
	var prefs int
	if err := srv.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_preferences WHERE key = ?`, ref.prefKey()).Scan(&prefs); err != nil || prefs != 0 {
		t.Errorf("%d layouts of the library that went are left (%v)", prefs, err)
	}
	var lib Library
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/libraries/%d", srv.URL, movies.ID), "", &lib)
	if len(lib.Folders) != 2 || lib.Folders[1].Path != folder.Path {
		t.Errorf("the library's folders after the move: %+v", lib.Folders)
	}

	// Moving it again, a folder that isn't there, and one of two folders of
	// a library of the same type are refused in words.
	kids := newLibrary(t, srv, "movie", "Kids")
	kids2, err := srv.q.CreateLibraryFolder(ctx, db.CreateLibraryFolderParams{LibraryID: kids.ID, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		folders string
		code    int
		says    string
	}{
		"a folder already there": {fmt.Sprint(folder.ID), http.StatusConflict, "already in that library"},
		"a folder that isn't":    {"99999", http.StatusNotFound, "not found"},
		"one of two folders":     {fmt.Sprint(kids2.ID), http.StatusConflict, "Move all of its folders together"},
	} {
		for _, r := range []reply{
			doJSON(t, srv.client, http.MethodGet, url+"?folders="+c.folders, "", nil),
			doJSON(t, srv.client, http.MethodPost, url, `{"folders":[`+c.folders+`]}`, nil),
		} {
			if r.StatusCode != c.code || !strings.Contains(string(r.Body), c.says) {
				t.Errorf("%s: %d %s, want %d saying %q", name, r.StatusCode, r.Body, c.code, c.says)
			}
		}
	}
}

// A folder moved to a library of the other type is read again as that type.
func TestMoveLibraryFolderToOtherType(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ctx := t.Context()
	movies, tv := newLibrary(t, srv, "movie", "Films"), newLibrary(t, srv, "tv", "Shows")
	docs, err := srv.q.CreateLibraryFolder(ctx, db.CreateLibraryFolderParams{LibraryID: tv.ID, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	f := seedFile(t, srv, tv, filepath.Join(docs.Path, "Tide Tables (2020).mkv"))

	var done LibraryFolderMove
	r := doJSON(t, srv.client, http.MethodPost, fmt.Sprintf("%s/api/libraries/%d/folders/move", srv.URL, movies.ID), fmt.Sprintf(`{"folders":[%d]}`, docs.ID), &done)
	if r.StatusCode != http.StatusOK || !done.Reread || done.Files != 1 || len(done.Removed) != 0 {
		t.Fatalf("moving a TV folder into Movies: %d %s", r.StatusCode, r.Body)
	}
	row, err := srv.q.GetMediaFile(ctx, f.ID)
	if err != nil || row.LibraryID != movies.ID || row.MatchStatus != "pending" {
		t.Errorf("the file after the move: library %d, match %s, %v", row.LibraryID, row.MatchStatus, err)
	}
	if _, err := srv.q.GetLibrary(ctx, tv.ID); err != nil {
		t.Errorf("the library that kept a folder went: %v", err)
	}
}
