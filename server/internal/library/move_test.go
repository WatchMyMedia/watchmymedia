package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

// nat is a path as this system writes it. The scanner stores files under a
// folder with the system's separator, and a folder's files are found as a
// range of those paths, so the tests' paths are written the same way.
func nat(p string) string { return filepath.FromSlash(p) }

// world is a small library to move folders around in.
type world struct {
	t    *testing.T
	ctx  context.Context
	conn *sql.DB
	q    *db.Queries
}

func newWorld(t *testing.T) world {
	t.Helper()
	conn, q := dbtest.Open(t)
	return world{t: t, ctx: context.Background(), conn: conn, q: q}
}

func (w world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w world) library(typ, name, path string) db.Library {
	w.t.Helper()
	lib, err := w.q.CreateLibrary(w.ctx, db.CreateLibraryParams{Type: typ, Name: name, Path: path})
	w.must(err)
	return lib
}

func (w world) folder(lib db.Library, path string) db.LibraryFolder {
	w.t.Helper()
	f, err := w.q.CreateLibraryFolder(w.ctx, db.CreateLibraryFolderParams{LibraryID: lib.ID, Path: path})
	w.must(err)
	return f
}

func (w world) firstFolder(lib db.Library) db.LibraryFolder {
	w.t.Helper()
	folders, err := w.q.ListLibraryFolders(w.ctx, lib.ID)
	w.must(err)
	return folders[0]
}

func (w world) file(lib db.Library, path string) db.MediaFile {
	w.t.Helper()
	f, err := w.q.UpsertMediaFile(w.ctx, db.UpsertMediaFileParams{LibraryID: lib.ID, Path: path, Size: 1,
		Mtime: "2026-01-01T00:00:00.000Z", Parsed: "{}", LastSeenAt: "2026-01-01T00:00:00.000Z", AddedAt: "2026-01-01T00:00:00.000Z"})
	w.must(err)
	return f
}

func (w world) movie(lib db.Library, tmdbID int64, title string, files ...db.MediaFile) db.Movie {
	w.t.Helper()
	m, err := w.q.UpsertMovie(w.ctx, db.UpsertMovieParams{LibraryID: lib.ID, TmdbID: tmdbID, Title: title, Genres: "[]", Credits: "{}"})
	w.must(err)
	for _, f := range files {
		w.must(w.q.SetMediaFileMatch(w.ctx, db.SetMediaFileMatchParams{MatchStatus: "matched", MovieID: &m.ID, ID: f.ID}))
	}
	return m
}

func (w world) show(lib db.Library, tmdbID int64, title string) db.Show {
	w.t.Helper()
	s, err := w.q.UpsertShow(w.ctx, db.UpsertShowParams{LibraryID: lib.ID, TmdbID: tmdbID, Title: title, Genres: "[]", Credits: "{}"})
	w.must(err)
	return s
}

// episode makes the episode, and its season when the show lacks it, with
// the files given; with none it is one the show is missing.
func (w world) episode(show db.Show, season, number int64, files ...db.MediaFile) db.Episode {
	w.t.Helper()
	s, err := w.q.UpsertSeason(w.ctx, db.UpsertSeasonParams{ShowID: show.ID, Number: season, Name: fmt.Sprintf("Season %d", season)})
	w.must(err)
	e, err := w.q.UpsertEpisode(w.ctx, db.UpsertEpisodeParams{SeasonID: s.ID, ShowID: show.ID, Number: number, Title: fmt.Sprintf("Episode %d", number)})
	w.must(err)
	for _, f := range files {
		w.must(w.q.InsertEpisodeFile(w.ctx, db.InsertEpisodeFileParams{EpisodeID: e.ID, MediaFileID: f.ID}))
		w.must(w.q.SetMediaFileMatch(w.ctx, db.SetMediaFileMatchParams{MatchStatus: "matched", ID: f.ID}))
	}
	return e
}

func (w world) user(name string) db.User {
	w.t.Helper()
	u, err := w.q.CreateUser(w.ctx, db.CreateUserParams{Name: name, PasswordHash: "x"})
	w.must(err)
	return u
}

// watched saves a person's place in a movie or an episode, at a time.
func (w world) watched(u db.User, itemType string, id int64, finished bool, at string) {
	w.t.Helper()
	done := int64(0)
	if finished {
		done = 1
	}
	w.must(w.q.ReplaceWatchState(w.ctx, db.ReplaceWatchStateParams{UserID: u.ID, ItemType: itemType, ItemID: id,
		PositionMs: 1000, DurationMs: 9000, Completed: done, UpdatedAt: at}))
}

func (w world) state(u db.User, itemType string, id int64) (finished bool, at string, ok bool) {
	w.t.Helper()
	s, err := w.q.GetWatchState(w.ctx, db.GetWatchStateParams{UserID: u.ID, ItemType: itemType, ItemID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", false
	}
	w.must(err)
	return s.Completed == 1, s.UpdatedAt, true
}

// played records a play of a movie or an episode, as watching it does.
func (w world) played(u db.User, itemType string, id, libraryID int64) {
	w.t.Helper()
	_, err := w.conn.ExecContext(w.ctx, `INSERT OR IGNORE INTO history_items (item_type, item_id, library_id, title) VALUES (?, ?, ?, 'x')`, itemType, id, libraryID)
	w.must(err)
	_, err = w.conn.ExecContext(w.ctx, `INSERT INTO plays (public_id, user_id, user_name, history_item_id, library_id, item_type, started_at, last_seen_at, mode, local_day, local_hour, local_weekday)
		SELECT lower(hex(randomblob(8))), ?, ?, id, ?, item_type, '2026-01-01', '2026-01-01', 'direct', '2026-01-01', 0, 0 FROM history_items WHERE item_type = ? AND item_id = ?`,
		u.ID, u.Name, libraryID, itemType, id)
	w.must(err)
}

func (w world) count(query string, args ...any) int64 {
	w.t.Helper()
	var n int64
	w.must(w.conn.QueryRowContext(w.ctx, query, args...).Scan(&n))
	return n
}

func (w world) libraryOf(path string) int64 {
	w.t.Helper()
	f, err := w.q.GetMediaFileByPath(w.ctx, path)
	w.must(err)
	return f.LibraryID
}

// Two movie libraries become one: a film both have is one film with both
// files, each person keeps the mark that is further along, the history of
// both copies is one, and what only the moving library had moves as it is.
func TestMoveCombinesMovieLibraries(t *testing.T) {
	w := newWorld(t)
	movies, uhd := w.library(TypeMovie, "Movies", nat("/media/movies")), w.library(TypeMovie, "Movies 4K", nat("/media/movies-4k"))
	heat := w.movie(movies, 949, "Heat", w.file(movies, nat("/media/movies/Heat (1995).mkv")))
	w.movie(movies, 8195, "Ronin", w.file(movies, nat("/media/movies/Ronin (1998).mkv")))
	heat4k := w.movie(uhd, 949, "Heat", w.file(uhd, nat("/media/movies-4k/Heat (1995) 2160p.mkv")))
	alien := w.movie(uhd, 348, "Alien", w.file(uhd, nat("/media/movies-4k/Alien (1979).mkv")))
	w.file(uhd, nat("/media/movies-4k/unmatched.mkv"))
	w.must(w.q.UpsertMatchOverride(w.ctx, db.UpsertMatchOverrideParams{LibraryID: uhd.ID, Folder: "Blade Runner", TmdbID: 78}))

	// Ana finished the 4K copy after starting the other; Ben finished the
	// first and later started the 4K one; Cy only started the 4K one.
	ana, ben, cy := w.user("ana"), w.user("ben"), w.user("cy")
	w.watched(ana, "movie", heat.ID, false, "2026-01-01T00:00:00.000Z")
	w.watched(ana, "movie", heat4k.ID, true, "2026-01-02T00:00:00.000Z")
	w.watched(ben, "movie", heat.ID, true, "2026-01-03T00:00:00.000Z")
	w.watched(ben, "movie", heat4k.ID, false, "2026-01-04T00:00:00.000Z")
	w.watched(cy, "movie", heat4k.ID, false, "2026-01-05T00:00:00.000Z")
	w.watched(cy, "movie", alien.ID, true, "2026-01-05T00:00:00.000Z")
	w.played(ana, "movie", heat.ID, movies.ID)
	w.played(ana, "movie", heat4k.ID, uhd.ID)
	w.played(cy, "movie", alien.ID, uhd.ID)

	// A recording saved to the library that moves, and a list made from it.
	_, err := w.conn.ExecContext(w.ctx, `INSERT INTO live_tv_recordings (id, source_id, channel_id, number, start_at, end_at, priority, state, section, data, created_at, updated_at)
		VALUES ('r1', 's', 'c', '1', 1, 2, 0, 'done', 'movies', json_object('LibraryID', ?, 'Kind', 'movie'), 0, 0)`, uhd.ID)
	w.must(err)
	_, err = w.conn.ExecContext(w.ctx, `INSERT INTO media_lists (screen, name, source_kind, params, media_type) VALUES ('home', 'New in 4K', 'library', json_object('libraryId', ?, 'sort', 'added'), 'movie')`, uhd.ID)
	w.must(err)

	// A problem reported on the 4K copy, a download of it, and what a Plex
	// import recorded for it: all kept by the film's id.
	for _, q := range []string{
		`INSERT INTO problems (user_id, item_type, item_id, kind) VALUES (?1, 'movie', ?2, 'video')`,
		`INSERT INTO offline_downloads (public_id, user_id, device_key, item_type, item_id, file_size, file_mtime, mode, request) VALUES ('d1', ?1, 'k', 'movie', ?2, 1, 'x', 'direct', '{}')`,
		`INSERT INTO plex_connections (id, machine_identifier, origin, owner_plex_id) VALUES (1, 'm', 'http://plex.test', 1)`,
		`INSERT INTO plex_sync_runs (id, connection_id, generation, machine_identifier, source_epoch, status, started_at) VALUES (1, 1, 1, 'm', 'e', 'complete', '2026-01-01')`,
		`INSERT INTO plex_history_events (machine_identifier, source_epoch, user_id, plex_user_id, source_key, fingerprint, item_type, item_id, title, viewed_at, imported_at) VALUES ('m', 'e', ?1, 1, 'k', 'f', 'movie', ?2, 'Heat', 'x', 'x')`,
		`INSERT INTO plex_run_scope (run_id, user_id, plex_user_id, kind, section_id, section_uuid, remote_key, fingerprint, item_type, item_id, library_id, tmdb_id, season, episode, category) VALUES (1, ?1, 1, 'watched', 1, 'u', 'k', 'f', 'movie', ?2, ?3, 949, 0, 0, 'c')`,
	} {
		_, err := w.conn.ExecContext(w.ctx, q, ana.ID, heat4k.ID, uhd.ID)
		w.must(err)
	}

	moving := []int64{w.firstFolder(uhd).ID}
	check := func(plan MovePlan, what string) {
		t.Helper()
		if plan.InBoth != 1 || plan.Arrive != 1 || plan.Files != 3 || plan.PeopleWithBoth != 2 || plan.Reread ||
			len(plan.Removed) != 1 || plan.Removed[0].ID != uhd.ID || len(plan.Folders) != 1 || plan.To.ID != movies.ID {
			t.Errorf("%s: %+v", what, plan)
		}
	}

	// Asking what it would do changes nothing.
	plan, err := PlanMove(w.ctx, w.q, movies.ID, moving)
	w.must(err)
	check(plan, "the preview")
	if n := w.count(`SELECT COUNT(*) FROM live_tv_recordings WHERE json_extract(data, '$.LibraryID') = ?`, uhd.ID); n != 1 {
		t.Fatal("the preview moved a recording")
	}
	if _, err := w.q.GetLibrary(w.ctx, uhd.ID); err != nil {
		t.Fatalf("the preview removed the library: %v", err)
	}
	if got := w.libraryOf(nat("/media/movies-4k/Alien (1979).mkv")); got != uhd.ID {
		t.Fatalf("the preview moved a file to library %d", got)
	}
	if _, _, ok := w.state(cy, "movie", heat4k.ID); !ok {
		t.Fatal("the preview moved a watched mark")
	}

	plan, err = Move(w.ctx, w.q, movies.ID, moving)
	w.must(err)
	check(plan, "the move")

	if _, err := w.q.GetLibrary(w.ctx, uhd.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the library left empty is still there: %v", err)
	}
	lib, _ := w.q.GetLibrary(w.ctx, movies.ID)
	roots, _ := Roots(w.ctx, w.q, lib)
	if !slices.Equal(roots, []string{nat("/media/movies"), nat("/media/movies-4k")}) || lib.Path != nat("/media/movies") {
		t.Errorf("Movies' folders: %v, first %s", roots, lib.Path)
	}
	for _, p := range []string{nat("/media/movies-4k/Heat (1995) 2160p.mkv"), nat("/media/movies-4k/Alien (1979).mkv"), nat("/media/movies-4k/unmatched.mkv")} {
		if got := w.libraryOf(p); got != movies.ID {
			t.Errorf("%s is in library %d", p, got)
		}
	}
	if files, _ := w.q.ListMovieFiles(w.ctx, &heat.ID); len(files) != 2 {
		t.Errorf("Heat has %d files, want both versions", len(files))
	}
	if _, err := w.q.GetMovie(w.ctx, heat4k.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the second Heat is still there: %v", err)
	}
	if m, err := w.q.GetMovie(w.ctx, alien.ID); err != nil || m.LibraryID != movies.ID {
		t.Errorf("Alien kept its id in Movies: %+v, %v", m.LibraryID, err)
	}

	if done, at, _ := w.state(ana, "movie", heat.ID); !done || at != "2026-01-02T00:00:00.000Z" {
		t.Errorf("Ana's Heat: finished %v at %s; the finished 4K copy was further along", done, at)
	}
	if done, at, _ := w.state(ben, "movie", heat.ID); !done || at != "2026-01-03T00:00:00.000Z" {
		t.Errorf("Ben's Heat: finished %v at %s; finished beats a later start", done, at)
	}
	if done, _, ok := w.state(cy, "movie", heat.ID); !ok || done {
		t.Errorf("Cy's place in the 4K copy did not come over: %v, %v", done, ok)
	}
	if done, _, ok := w.state(cy, "movie", alien.ID); !ok || !done {
		t.Error("Cy's mark on a film that moved as it is was lost")
	}
	if n := w.count(`SELECT COUNT(*) FROM watch_state WHERE item_id = ?`, heat4k.ID); n != 0 {
		t.Errorf("%d marks are left on the film that was folded away", n)
	}

	if n := w.count(`SELECT COUNT(*) FROM history_items WHERE item_type = 'movie' AND item_id IN (?, ?)`, heat.ID, heat4k.ID); n != 1 {
		t.Errorf("Heat has %d history entries, want one", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM plays p JOIN history_items h ON h.id = p.history_item_id WHERE h.item_id = ?`, heat.ID); n != 2 {
		t.Errorf("Heat's entry has %d plays, want both copies'", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM plays WHERE library_id = ?`, uhd.ID) + w.count(`SELECT COUNT(*) FROM history_items WHERE library_id = ?`, uhd.ID); n != 0 {
		t.Errorf("%d plays or history entries still name the library that went", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM match_overrides WHERE library_id = ? AND folder = 'Blade Runner'`, movies.ID); n != 1 {
		t.Error("a match fixed by hand did not come over")
	}
	for _, table := range []string{"problems", "offline_downloads", "plex_history_events", "plex_run_scope"} {
		if n := w.count(`SELECT COUNT(*) FROM `+table+` WHERE item_type = 'movie' AND item_id = ?`, heat.ID); n != 1 {
			t.Errorf("%s does not name the film that was kept", table)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM plex_run_scope WHERE library_id = ?`, movies.ID); n != 1 {
		t.Error("a Plex run's scope still names the library that went")
	}
	if n := w.count(`SELECT COUNT(*) FROM library_move_folds`); n != 0 {
		t.Errorf("%d folds were left noted after the move", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM live_tv_recordings WHERE json_extract(data, '$.LibraryID') = ? AND json_extract(data, '$.Kind') = 'movie'`, movies.ID); n != 1 {
		t.Error("a recording does not name the library its file is in now")
	}
	if n := w.count(`SELECT COUNT(*) FROM media_lists WHERE json_extract(params, '$.libraryId') = ? AND json_extract(params, '$.sort') = 'added'`, movies.ID); n != 1 {
		t.Error("a list made from the library does not read the library its titles are in now")
	}
}

// Three TV drives become one library: a show with seasons on two of them is
// one show, an episode both have keeps both files, and a missing episode
// the other drive has is no longer missing.
func TestMoveCombinesShows(t *testing.T) {
	w := newWorld(t)
	one, two := w.library(TypeTV, "TV Shows", nat("/mnt/disk1/tv")), w.library(TypeTV, "TV Shows", nat("/mnt/disk2/tv"))
	x1 := w.show(one, 100, "Harbor Lights")
	e11 := w.episode(x1, 1, 1, w.file(one, nat("/mnt/disk1/tv/Harbor Lights/S01E01.mkv")))
	e12 := w.episode(x1, 1, 2) // listed, with no file here
	w.episode(x1, 2, 1, w.file(one, nat("/mnt/disk1/tv/Harbor Lights/S02E01.mkv")))

	x2 := w.show(two, 100, "Harbor Lights")
	f11 := w.episode(x2, 1, 1, w.file(two, nat("/mnt/disk2/tv/Harbor Lights/S01E01.mkv")))
	f12 := w.episode(x2, 1, 2, w.file(two, nat("/mnt/disk2/tv/Harbor Lights/S01E02.mkv")))
	f31 := w.episode(x2, 3, 1, w.file(two, nat("/mnt/disk2/tv/Harbor Lights/S03E01.mkv")))
	y := w.show(two, 200, "Quiet Field")
	y11 := w.episode(y, 1, 1, w.file(two, nat("/mnt/disk2/tv/Quiet Field/S01E01.mkv")))

	ana := w.user("ana")
	w.watched(ana, "episode", f12.ID, true, "2026-01-02T00:00:00.000Z")
	w.watched(ana, "episode", f11.ID, false, "2026-01-02T00:00:00.000Z")
	w.watched(ana, "episode", e11.ID, true, "2026-01-01T00:00:00.000Z")
	w.watched(ana, "episode", y11.ID, true, "2026-01-01T00:00:00.000Z")
	_, err := w.conn.ExecContext(w.ctx, `INSERT INTO episode_arrivals (tmdb_id, season, number, episode_id, arrived_at) VALUES (100, 1, 2, ?, '2026-01-01')`, f12.ID)
	w.must(err)

	plan, err := Move(w.ctx, w.q, one.ID, []int64{w.firstFolder(two).ID})
	w.must(err)
	if plan.InBoth != 1 || plan.Arrive != 1 || plan.Files != 4 || plan.PeopleWithBoth != 1 || len(plan.Removed) != 1 {
		t.Errorf("the move: %+v", plan)
	}

	if n := w.count(`SELECT COUNT(*) FROM shows`); n != 2 {
		t.Errorf("%d shows, want Harbor Lights once and Quiet Field", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM seasons WHERE show_id = ?`, x1.ID); n != 3 {
		t.Errorf("Harbor Lights has %d seasons, want the three from both drives", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM episode_files WHERE episode_id = ?`, e11.ID); n != 2 {
		t.Errorf("an episode on both drives has %d files, want both", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM episode_files WHERE episode_id = ?`, e12.ID); n != 1 {
		t.Errorf("the episode that was missing here has %d files", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM episodes WHERE id IN (?, ?)`, f11.ID, f12.ID); n != 0 {
		t.Errorf("%d folded episodes are left", n)
	}
	// A season only the moving show had moved whole, its episode keeping its id.
	if n := w.count(`SELECT COUNT(*) FROM episodes e JOIN seasons s ON s.id = e.season_id WHERE e.id = ? AND e.show_id = ? AND s.show_id = ? AND s.number = 3`, f31.ID, x1.ID, x1.ID); n != 1 {
		t.Error("season 3 did not move to the kept show with its episode")
	}
	if s, err := w.q.GetShowByTMDB(w.ctx, db.GetShowByTMDBParams{LibraryID: one.ID, TmdbID: 200}); err != nil || s.ID != y.ID {
		t.Errorf("Quiet Field kept its id in the library: %v", err)
	}

	if done, _, ok := w.state(ana, "episode", e12.ID); !ok || !done {
		t.Error("a watched mark on the moving copy of an episode did not come over")
	}
	if done, at, _ := w.state(ana, "episode", e11.ID); !done || at != "2026-01-01T00:00:00.000Z" {
		t.Errorf("a finished episode lost to a later start: finished %v at %s", done, at)
	}
	if done, _, ok := w.state(ana, "episode", y11.ID); !ok || !done {
		t.Error("a mark on a show that moved as it is was lost")
	}
	if n := w.count(`SELECT COUNT(*) FROM episode_arrivals WHERE episode_id = ?`, e12.ID); n != 1 {
		t.Error("the arrival of an episode no longer names the episode")
	}
	if n := w.count(`SELECT COUNT(*) FROM media_files WHERE library_id <> ?`, one.ID); n != 0 {
		t.Errorf("%d files are outside the one library", n)
	}
}

// A folder can't leave a library of the same type that keeps others, and
// can when every folder of it moves together.
func TestMoveRefusesASplit(t *testing.T) {
	w := newWorld(t)
	movies, kids := w.library(TypeMovie, "Movies", nat("/media/movies")), w.library(TypeMovie, "Kids", nat("/media/kids"))
	second := w.folder(kids, nat("/media/kids-2"))
	w.movie(kids, 1, "One", w.file(kids, nat("/media/kids/One.mkv")), w.file(kids, nat("/media/kids-2/One 4K.mkv")))

	_, err := Move(w.ctx, w.q, movies.ID, []int64{second.ID})
	var split *SplitError
	if !errors.As(err, &split) || split.Library != "Kids" || !strings.Contains(err.Error(), nat("/media/kids-2")) {
		t.Fatalf("moving one of two folders: %v", err)
	}
	if got := w.libraryOf(nat("/media/kids-2/One 4K.mkv")); got != kids.ID {
		t.Errorf("a refused move moved a file to library %d", got)
	}

	plan, err := Move(w.ctx, w.q, movies.ID, []int64{second.ID, w.firstFolder(kids).ID, second.ID})
	if err != nil || len(plan.Folders) != 2 || plan.Arrive != 1 || len(plan.Removed) != 1 {
		t.Fatalf("moving both folders together: %+v, %v", plan, err)
	}
}

// A folder added as the wrong type is moved to the other: its files stay,
// with their ids, and wait to be matched as the new type. A show only that
// folder had goes with the marks on it; one with files elsewhere stays.
func TestMoveToTheOtherType(t *testing.T) {
	w := newWorld(t)
	tv, movies := w.library(TypeTV, "TV Shows", nat("/media/documentaries")), w.library(TypeMovie, "Movies", nat("/media/movies"))
	w.folder(tv, nat("/mnt/disk1/tv"))
	docs := w.firstFolder(tv)

	d := w.show(tv, 300, "Tide Tables")
	onlyHere := w.file(tv, nat("/media/documentaries/Tide Tables (2020).mkv"))
	d11 := w.episode(d, 1, 1, onlyHere)
	x := w.show(tv, 100, "Harbor Lights")
	x11 := w.episode(x, 1, 1, w.file(tv, nat("/mnt/disk1/tv/Harbor Lights/S01E01.mkv")))
	w.episode(x, 1, 2, w.file(tv, nat("/media/documentaries/Harbor Lights S01E02.mkv")))
	ana := w.user("ana")
	w.watched(ana, "episode", d11.ID, true, "2026-01-01T00:00:00.000Z")
	w.watched(ana, "episode", x11.ID, true, "2026-01-01T00:00:00.000Z")

	plan, err := Move(w.ctx, w.q, movies.ID, []int64{docs.ID})
	w.must(err)
	if !plan.Reread || plan.Files != 2 || plan.TitlesGone != 1 || plan.EpisodesGone != 2 || plan.MarksGone != 1 || plan.PeopleLosingMarks != 1 || len(plan.Removed) != 0 {
		t.Errorf("the move: %+v", plan)
	}

	f, err := w.q.GetMediaFileByPath(w.ctx, onlyHere.Path)
	w.must(err)
	if f.ID != onlyHere.ID || f.LibraryID != movies.ID || f.MatchStatus != "pending" || f.MovieID != nil {
		t.Errorf("a moved file: id %d (was %d), library %d, match %s", f.ID, onlyHere.ID, f.LibraryID, f.MatchStatus)
	}
	if n := w.count(`SELECT COUNT(*) FROM episode_files WHERE media_file_id = ?`, onlyHere.ID); n != 0 {
		t.Error("a moved file is still an episode's")
	}
	if n := w.count(`SELECT COUNT(*) FROM shows WHERE id = ?`, d.ID); n != 0 {
		t.Error("a show with no file left is still there")
	}
	if _, _, ok := w.state(ana, "episode", d11.ID); ok {
		t.Error("a mark on a show that went is still there")
	}
	if done, _, ok := w.state(ana, "episode", x11.ID); !ok || !done || w.count(`SELECT COUNT(*) FROM shows WHERE id = ?`, x.ID) != 1 {
		t.Error("a show with a file in another folder lost the show or a mark")
	}

	// The library that keeps a folder is named after the one it keeps.
	left, _ := w.q.GetLibrary(w.ctx, tv.ID)
	if left.Path != nat("/mnt/disk1/tv") {
		t.Errorf("TV Shows' first folder is %s", left.Path)
	}
	moved, _ := w.q.GetLibraryFolder(w.ctx, docs.ID)
	if moved.LibraryID != movies.ID || moved.LastScannedAt != nil || moved.Position != 1 {
		t.Errorf("the moved folder: %+v", moved)
	}
}

func TestMoveRefusals(t *testing.T) {
	w := newWorld(t)
	movies := w.library(TypeMovie, "Movies", nat("/media/movies"))
	if _, err := Move(w.ctx, w.q, movies.ID, []int64{w.firstFolder(movies).ID}); !errors.Is(err, ErrAlreadyThere) {
		t.Errorf("moving a folder to its own library: %v", err)
	}
	for _, c := range []struct {
		to      int64
		folders []int64
	}{{movies.ID, []int64{999}}, {999, []int64{w.firstFolder(movies).ID}}, {movies.ID, nil}} {
		if _, err := Move(w.ctx, w.q, c.to, c.folders); !errors.Is(err, ErrNoFolder) {
			t.Errorf("moving %v to %d: %v", c.folders, c.to, err)
		}
	}
}

// Every column that holds a library's, movie's, show's, season's or
// episode's id is something a move has to carry or leave on purpose. A
// column added later fails here until it is given a line, so a table can't
// be forgotten when libraries are combined.
// A title both libraries have keeps the kept copy's sort title, or takes
// the moving copy's when the kept one has none.
func TestMoveFoldsSortTitles(t *testing.T) {
	w := newWorld(t)
	movies, uhd := w.library(TypeMovie, "Movies", nat("/media/movies")), w.library(TypeMovie, "Movies 4K", nat("/media/movies-4k"))
	harbor := w.movie(movies, 11, "The Harbor", w.file(movies, nat("/media/movies/The Harbor (2001).mkv")))
	field := w.movie(movies, 12, "An Empty Field", w.file(movies, nat("/media/movies/An Empty Field (2017).mkv")))
	harbor4k := w.movie(uhd, 11, "The Harbor", w.file(uhd, nat("/media/movies-4k/The Harbor (2001) 2160p.mkv")))
	field4k := w.movie(uhd, 12, "An Empty Field", w.file(uhd, nat("/media/movies-4k/An Empty Field (2017) 2160p.mkv")))
	set := func(id int64, title string) {
		n, err := w.q.SetMovieSortTitle(w.ctx, db.SetMovieSortTitleParams{SortTitle: title, ID: id})
		w.must(err)
		if n != 1 {
			t.Fatalf("set %d: %d rows", id, n)
		}
	}
	set(harbor4k.ID, "The Harbor")
	set(field.ID, "Empty Field 1")
	set(field4k.ID, "Empty Field 2")
	_, err := Move(w.ctx, w.q, movies.ID, []int64{w.firstFolder(uhd).ID})
	w.must(err)
	for _, c := range []struct {
		id   int64
		want string
	}{{harbor.ID, "The Harbor"}, {field.ID, "Empty Field 1"}} {
		if m, err := w.q.GetMovie(w.ctx, c.id); err != nil || m.SortTitle != c.want {
			t.Errorf("movie %d sorts as %q (%v), want %q", c.id, m.SortTitle, err, c.want)
		}
	}

	tv, more := w.library(TypeTV, "TV Shows", nat("/media/tv")), w.library(TypeTV, "More TV", nat("/media/more-tv"))
	desk := w.show(tv, 21, "The Night Desk")
	w.episode(desk, 1, 1, w.file(tv, nat("/media/tv/The Night Desk/S01E01.mkv")))
	desk2 := w.show(more, 21, "The Night Desk")
	w.episode(desk2, 1, 2, w.file(more, nat("/media/more-tv/The Night Desk/S01E02.mkv")))
	n, err := w.q.SetShowSortTitle(w.ctx, db.SetShowSortTitleParams{SortTitle: "The Night Desk", ID: desk2.ID})
	w.must(err)
	if n != 1 {
		t.Fatalf("set the show's: %d rows", n)
	}
	_, err = Move(w.ctx, w.q, tv.ID, []int64{w.firstFolder(more).ID})
	w.must(err)
	if s, err := w.q.GetShow(w.ctx, desk.ID); err != nil || s.SortTitle != "The Night Desk" {
		t.Errorf("the kept show sorts as %q (%v)", s.SortTitle, err)
	}
}

func TestMoveKnowsEveryColumnThatNamesATitle(t *testing.T) {
	w := newWorld(t)
	handled := map[string]string{
		"continue_hidden_shows.show_id":       "FoldContinueHiddenShows",
		"episode_arrivals.episode_id":         "FoldEpisodeArrivals",
		"episode_files.episode_id":            "FoldEpisodeFiles; the rest go with the episode",
		"episodes.season_id":                  "MoveEpisodeToSeason",
		"episodes.show_id":                    "MoveSeasonEpisodesToShow, MoveEpisodeToSeason",
		"history_items.item_id":               "foldItem",
		"history_items.movie_id":              "MoveHistoryItem",
		"history_items.show_id":               "FoldShowHistory",
		"history_items.library_id":            "MoveLibraryHistory",
		"library_folders.library_id":          "MoveLibraryFolder",
		"match_overrides.library_id":          "CopyMatchOverrides",
		"match_runs.library_id":               "stays: a Find matches run is the library's it ran on, and a proposal whose files moved is refused",
		"media_files.library_id":              "MoveLibraryFiles, UnlinkFilesForOtherType",
		"media_files.movie_id":                "FoldMovieFiles",
		"media_files.extra_of":                "FoldMovieFiles",
		"movie_cast.movie_id":                 "goes with the folded movie; the kept one has its own",
		"movie_tags.movie_id":                 "goes with the folded movie; the kept one has its own",
		"movies.library_id":                   "MoveLibraryMovies",
		"offline_downloads.item_id":           "followFolds (FoldOfflineDownloads)",
		"plays.history_item_id":               "FoldHistoryPlays",
		"plays.library_id":                    "MoveLibraryPlays",
		"plays.show_id":                       "SyncLibraryPlayShows",
		"plex_exclusions.item_id":             "watchstate.Fold",
		"plex_history_events.item_id":         "followFolds (FoldPlexHistory)",
		"plex_item_index.item_id":             "an index for sending to Plex: a library whose link moved is read again (usableIndex), and every send matches the Plex item to the local one again",
		"plex_item_index.library_id":          "as plex_item_index.item_id",
		"plex_item_index_sections.library_id": "as plex_item_index.item_id",
		"plex_library_links.library_id":       "MoveLibraryPlexLinks",
		"plex_run_scope.item_id":              "followFolds (FoldPlexRunScope)",
		"plex_run_scope.library_id":           "MoveLibraryPlexScope",
		"plex_send_queue.item_id":             "checked when sent: an item folded away isn't watched any more, and its row is dropped",
		"problems.item_id":                    "followFolds (FoldProblems)",
		"season_maps.library_id":              "CopySeasonMaps",
		"seasons.show_id":                     "MoveSeasonToShow",
		"show_cast.show_id":                   "goes with the folded show; the kept one has its own",
		"show_tags.show_id":                   "goes with the folded show; the kept one has its own",
		"shows.library_id":                    "MoveLibraryShows",
		"user_visible_titles.item_id":         "derived from the library: access rebuilds it after library.changed, and a title it doesn't know yet is absent",
		"watch_guards.item_id":                "watchstate.Fold",
		"watch_state.item_id":                 "watchstate.Fold",
	}
	rows, err := w.conn.QueryContext(w.ctx, `
SELECT m.name || '.' || p.name FROM sqlite_master AS m JOIN pragma_table_info(m.name) AS p
WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.name NOT LIKE '%_search%'
  AND p.name IN ('library_id', 'movie_id', 'show_id', 'season_id', 'episode_id', 'item_id', 'history_item_id', 'extra_of')
ORDER BY 1`)
	w.must(err)
	defer func() { _ = rows.Close() }()
	seen := map[string]bool{}
	for rows.Next() {
		var column string
		w.must(rows.Scan(&column))
		seen[column] = true
		if handled[column] == "" {
			t.Errorf("%s names a library or a title and moving a folder does not know it: carry it in internal/library/move.go, then list it here", column)
		}
	}
	w.must(rows.Err())
	for column := range handled {
		if !seen[column] {
			t.Errorf("%s is listed here and no longer exists", column)
		}
	}
}

// Removing one of a library's folders takes its files out of the library:
// a show only that folder had goes with the marks on it, and one with
// files elsewhere stays. Asking first changes nothing.
func TestRemoveFolder(t *testing.T) {
	w := newWorld(t)
	tv := w.library(TypeTV, "TV Shows", nat("/mnt/disk1/tv"))
	second := w.folder(tv, nat("/mnt/disk2/tv"))
	x := w.show(tv, 100, "Harbor Lights")
	x1 := w.episode(x, 1, 1, w.file(tv, nat("/mnt/disk1/tv/Harbor Lights/S01E01.mkv")))
	x2 := w.episode(x, 1, 2, w.file(tv, nat("/mnt/disk2/tv/Harbor Lights/S01E02.mkv")))
	y := w.show(tv, 200, "Quiet Field")
	y1 := w.episode(y, 1, 1, w.file(tv, nat("/mnt/disk2/tv/Quiet Field/S01E01.mkv")))
	ana := w.user("ana")
	w.watched(ana, "episode", y1.ID, true, "2026-01-01T00:00:00.000Z")
	w.watched(ana, "episode", x2.ID, true, "2026-01-01T00:00:00.000Z")

	check := func(r Removal, what string) {
		t.Helper()
		if r.Files != 2 || r.Titles != 1 || r.Episodes != 2 || r.Marks != 1 || r.People != 1 || r.Library.ID != tv.ID || r.Folder.ID != second.ID {
			t.Errorf("%s: %+v", what, r)
		}
	}
	plan, err := PlanRemoveFolder(w.ctx, w.q, second.ID)
	w.must(err)
	check(plan, "the preview")
	if n := w.count(`SELECT COUNT(*) FROM media_files`) + w.count(`SELECT COUNT(*) FROM shows`) + w.count(`SELECT COUNT(*) FROM library_folders`); n != 3+2+2 {
		t.Fatalf("the preview removed something: %d rows left", n)
	}

	done, err := RemoveFolder(w.ctx, w.q, second.ID)
	w.must(err)
	check(done, "the removal")
	if n := w.count(`SELECT COUNT(*) FROM media_files WHERE path LIKE '%disk2%'`); n != 0 {
		t.Errorf("%d files of the removed folder are left", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM shows WHERE id = ?`, y.ID); n != 0 {
		t.Error("a show with no file left is still there")
	}
	if _, _, ok := w.state(ana, "episode", y1.ID); ok {
		t.Error("a mark on a show that went is still there")
	}
	if n := w.count(`SELECT COUNT(*) FROM episode_files WHERE episode_id = ?`, x1.ID); n != 1 {
		t.Error("an episode in the folder that stays lost its file")
	}
	if _, _, ok := w.state(ana, "episode", x2.ID); !ok {
		t.Error("a mark on a show that stays was removed with one episode's file")
	}
	if _, err := w.q.GetLibraryFolder(w.ctx, second.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the folder is still there: %v", err)
	}

	// A library's only folder is not removed: the library is.
	if _, err := RemoveFolder(w.ctx, w.q, w.firstFolder(tv).ID); !errors.Is(err, ErrLastFolder) {
		t.Errorf("removing a library's only folder: %v", err)
	}
	if _, err := RemoveFolder(w.ctx, w.q, 999); !errors.Is(err, ErrNoFolder) {
		t.Errorf("removing a folder that isn't there: %v", err)
	}

	// With its first folder removed, the library is named after the next.
	movies := w.library(TypeMovie, "Movies", nat("/media/a"))
	w.folder(movies, nat("/media/b"))
	if _, err := RemoveFolder(w.ctx, w.q, w.firstFolder(movies).ID); err != nil {
		t.Fatal(err)
	}
	if lib, _ := w.q.GetLibrary(w.ctx, movies.ID); lib.Path != nat("/media/b") {
		t.Errorf("the library's first folder is %s", lib.Path)
	}
}
