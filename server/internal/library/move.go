package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/watchstate"
)

// Moving a folder to another library is how libraries are combined: every
// movie folder ends up in one library, every TV folder in another, and a
// title with files in two folders is one title.
//
// A folder that was its library's only one takes the library with it.
// Titles both libraries have, by TMDB id, become one: the files of both,
// each person's position or watched mark from whichever copy is further
// along, and the history of both. Titles only the moving library has move
// as they are, with their ids. The library left empty is removed.
//
// A folder moved to a library of the other type (a movies folder that was
// added as TV) keeps its files, which are read again as that type: they
// lose their movie or their episodes and wait to be matched. A title left
// with no file goes, with the marks on it.

var (
	// ErrNoFolder is a folder or library that does not exist.
	ErrNoFolder = errors.New("folder not found")
	// ErrAlreadyThere is a folder asked to move to the library it is in.
	ErrAlreadyThere = errors.New("the folder is already in that library")
)

// SplitError is a folder asked to leave a library that would keep others,
// for a library of the same type. A title with files on both sides would
// have to be split in two, which moving does not do.
type SplitError struct {
	Folder  string
	Library string
}

func (e *SplitError) Error() string {
	return fmt.Sprintf("%s can't be moved on its own: %s has other folders, and a title with files in both would have to be split. Move all of its folders together.", e.Folder, e.Library)
}

// MovePlan is what moving some folders into a library does: before it is
// done, what it would do.
type MovePlan struct {
	To      db.Library
	Folders []db.LibraryFolder
	// Files are the files that change library.
	Files int64
	// InBoth are the titles (movies, or shows) both libraries had, which
	// became one. Arrive are the titles only the moving folders had.
	InBoth, Arrive int64
	// PeopleWithBoth had a position or a watched mark on both copies of a
	// title in InBoth.
	PeopleWithBoth int64
	// Removed are the libraries left without a folder, which went.
	Removed []db.Library
	// Reread is set when a folder came from a library of the other type.
	// TitlesGone, EpisodesGone, MarksGone and PeopleLosingMarks count what
	// that takes with it.
	Reread                                                 bool
	TitlesGone, EpisodesGone, MarksGone, PeopleLosingMarks int64
}

// errPreview undoes a move that was only run to see what it does.
var errPreview = errors.New("preview")

// PlanMove says what Move would do, by doing it and undoing it: the answer
// is the move's own, never a second count that could disagree with it.
func PlanMove(ctx context.Context, q *db.Queries, toID int64, folderIDs []int64) (MovePlan, error) {
	plan, err := move(ctx, q, toID, folderIDs, true)
	if errors.Is(err, errPreview) {
		err = nil
	}
	return plan, err
}

// Move puts folders into the library toID, all of them or none.
func Move(ctx context.Context, q *db.Queries, toID int64, folderIDs []int64) (MovePlan, error) {
	return move(ctx, q, toID, folderIDs, false)
}

func move(ctx context.Context, q *db.Queries, toID int64, folderIDs []int64, preview bool) (MovePlan, error) {
	var plan MovePlan
	err := q.Transaction(ctx, func(q *db.Queries) error {
		plan = MovePlan{}
		to, err := q.GetLibrary(ctx, toID)
		if err != nil {
			return notFound(err)
		}
		plan.To = to
		sources, err := movingFrom(ctx, q, to, folderIDs)
		if err != nil {
			return err
		}
		gone := titlesGone{people: map[int64]bool{}}
		for _, src := range sources {
			plan.Folders = append(plan.Folders, src.folders...)
			if src.lib.Type == to.Type {
				err = mergeLibrary(ctx, q, src, to, &plan)
			} else {
				err = rereadFolders(ctx, q, src, to, &plan, &gone)
			}
			if err != nil {
				return err
			}
		}
		plan.TitlesGone, plan.MarksGone, plan.PeopleLosingMarks = gone.titles, gone.marks, int64(len(gone.people))
		if preview {
			return errPreview
		}
		return nil
	})
	return plan, err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoFolder
	}
	return err
}

// source is a library some of whose folders move.
type source struct {
	lib     db.Library
	folders []db.LibraryFolder
	// stays is how many of its folders do not move.
	stays int
}

// movingFrom groups the folders that move by the library they are in, and
// refuses what a move can't do.
func movingFrom(ctx context.Context, q *db.Queries, to db.Library, folderIDs []int64) ([]source, error) {
	var sources []source
	seen := map[int64]bool{}
	for _, id := range folderIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		f, err := q.GetLibraryFolder(ctx, id)
		if err != nil {
			return nil, notFound(err)
		}
		if f.LibraryID == to.ID {
			return nil, ErrAlreadyThere
		}
		i := slices.IndexFunc(sources, func(s source) bool { return s.lib.ID == f.LibraryID })
		if i < 0 {
			lib, err := q.GetLibrary(ctx, f.LibraryID)
			if err != nil {
				return nil, notFound(err)
			}
			all, err := q.ListLibraryFolders(ctx, lib.ID)
			if err != nil {
				return nil, err
			}
			sources = append(sources, source{lib: lib, stays: len(all)})
			i = len(sources) - 1
		}
		sources[i].folders = append(sources[i].folders, f)
		sources[i].stays--
	}
	if len(sources) == 0 {
		return nil, ErrNoFolder
	}
	for _, s := range sources {
		if s.lib.Type == to.Type && s.stays > 0 {
			return nil, &SplitError{Folder: s.folders[0].Path, Library: s.lib.Name}
		}
	}
	return sources, nil
}

// mergeLibrary moves all of a library into another of its type.
func mergeLibrary(ctx context.Context, q *db.Queries, src source, to db.Library, plan *MovePlan) error {
	from := src.lib
	pair := db.ListMoviePairsParams{FromLibrary: from.ID, ToLibrary: to.ID}
	had, err := q.CountLibraryRemoval(ctx, from.ID)
	if err != nil {
		return err
	}
	files, err := q.CountLibraryFiles(ctx, from.ID)
	if err != nil {
		return err
	}
	plan.Files += files

	var folded int64
	switch from.Type {
	case TypeMovie:
		people, err := q.CountPeopleWithBothMovieMarks(ctx, db.CountPeopleWithBothMovieMarksParams(pair))
		if err != nil {
			return err
		}
		plan.PeopleWithBoth += people
		if folded, err = foldMovies(ctx, q, pair); err != nil {
			return err
		}
		plan.Arrive += had.Movies - folded
	case TypeTV:
		people, err := q.CountPeopleWithBothEpisodeMarks(ctx, db.CountPeopleWithBothEpisodeMarksParams(pair))
		if err != nil {
			return err
		}
		plan.PeopleWithBoth += people
		if folded, err = foldShows(ctx, q, db.ListShowPairsParams(pair)); err != nil {
			return err
		}
		plan.Arrive += had.Shows - folded
	}
	plan.InBoth += folded

	// Everything that is left moves as it is.
	move := db.MoveLibraryFilesParams{FromLibrary: from.ID, ToLibrary: to.ID}
	for _, step := range []func() error{
		func() error { return q.MoveLibraryMovies(ctx, db.MoveLibraryMoviesParams(move)) },
		func() error { return q.MoveLibraryShows(ctx, db.MoveLibraryShowsParams(move)) },
		// Before the plays change library: they are found by the one they are in.
		func() error { return q.SyncLibraryPlayShows(ctx, &from.ID) },
		func() error { _, err := q.MoveLibraryFiles(ctx, move); return err },
		func() error {
			return q.MoveLibraryHistory(ctx, db.MoveLibraryHistoryParams{FromLibrary: &from.ID, ToLibrary: &to.ID})
		},
		func() error {
			return q.MoveLibraryPlays(ctx, db.MoveLibraryPlaysParams{FromLibrary: &from.ID, ToLibrary: &to.ID})
		},
		func() error { return q.MoveLibraryPlexScope(ctx, db.MoveLibraryPlexScopeParams(move)) },
		func() error { return q.StaleLibraryPlexPreviews(ctx, from.ID) },
		func() error { return q.MoveLibraryPlexLinks(ctx, db.MoveLibraryPlexLinksParams(move)) },
		func() error { return q.CopyMatchOverrides(ctx, db.CopyMatchOverridesParams(move)) },
		func() error { return q.CopySeasonMaps(ctx, db.CopySeasonMapsParams(move)) },
		func() error { return q.MoveLibraryRecordings(ctx, db.MoveLibraryRecordingsParams(move)) },
		func() error { return q.MoveLibraryLists(ctx, db.MoveLibraryListsParams(move)) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	for _, f := range src.folders {
		if err := q.MoveLibraryFolder(ctx, db.MoveLibraryFolderParams{LibraryID: to.ID, ID: f.ID}); err != nil {
			return err
		}
	}
	plan.Removed = append(plan.Removed, from)
	return q.DeleteLibrary(ctx, from.ID)
}

// foldMovies makes one movie of each the two libraries both have, and
// returns how many.
func foldMovies(ctx context.Context, q *db.Queries, arg db.ListMoviePairsParams) (int64, error) {
	pairs, err := q.ListMoviePairs(ctx, arg)
	if err != nil {
		return 0, err
	}
	moves := make([]watchstate.Move, 0, len(pairs))
	for _, p := range pairs {
		if err := q.FoldMovieFiles(ctx, db.FoldMovieFilesParams{FromID: &p.FromID, ToID: &p.ToID}); err != nil {
			return 0, err
		}
		if err := q.FoldMovieSortTitle(ctx, db.FoldMovieSortTitleParams(p)); err != nil {
			return 0, err
		}
		if err := foldItem(ctx, q, watchstate.Movie, p.FromID, p.ToID); err != nil {
			return 0, err
		}
		moves = append(moves, watchstate.Move{From: p.FromID, To: p.ToID})
	}
	if err := followFolds(ctx, q); err != nil {
		return 0, err
	}
	if err := watchstate.Fold(ctx, q, watchstate.Movie, moves); err != nil {
		return 0, err
	}
	for _, p := range pairs {
		if err := q.DeleteMovie(ctx, p.FromID); err != nil {
			return 0, err
		}
	}
	return int64(len(pairs)), nil
}

// foldShows makes one show of each the two libraries both have: a season
// or an episode only the moving show has goes over as it is, and an
// episode both have keeps the files of both. It returns how many shows.
func foldShows(ctx context.Context, q *db.Queries, arg db.ListShowPairsParams) (int64, error) {
	pairs, err := q.ListShowPairs(ctx, arg)
	if err != nil {
		return 0, err
	}
	var moves []watchstate.Move
	for _, p := range pairs {
		seasons, err := q.ListSeasonNumbers(ctx, p.FromID)
		if err != nil {
			return 0, err
		}
		kept, err := q.ListSeasonNumbers(ctx, p.ToID)
		if err != nil {
			return 0, err
		}
		keptSeason := map[int64]int64{}
		for _, s := range kept {
			keptSeason[s.Number] = s.ID
		}
		for _, s := range seasons {
			to, ok := keptSeason[s.Number]
			if !ok {
				if err := q.MoveSeasonToShow(ctx, db.MoveSeasonToShowParams{ShowID: p.ToID, ID: s.ID}); err != nil {
					return 0, err
				}
				if err := q.MoveSeasonEpisodesToShow(ctx, db.MoveSeasonEpisodesToShowParams{ShowID: p.ToID, SeasonID: s.ID}); err != nil {
					return 0, err
				}
				continue
			}
			folded, err := foldSeason(ctx, q, s.ID, to, p.ToID)
			if err != nil {
				return 0, err
			}
			moves = append(moves, folded...)
		}
		if err := q.FoldShowHistory(ctx, db.FoldShowHistoryParams{FromID: &p.FromID, ToID: &p.ToID}); err != nil {
			return 0, err
		}
		if err := q.FoldShowSortTitle(ctx, db.FoldShowSortTitleParams(p)); err != nil {
			return 0, err
		}
		if err := q.FoldContinueHiddenShows(ctx, db.FoldContinueHiddenShowsParams{FromID: p.FromID, ToID: p.ToID}); err != nil {
			return 0, err
		}
	}
	if err := followFolds(ctx, q); err != nil {
		return 0, err
	}
	if err := watchstate.Fold(ctx, q, watchstate.Episode, moves); err != nil {
		return 0, err
	}
	// What is left of each moving show is what was folded away.
	for _, p := range pairs {
		if err := q.DeleteShow(ctx, p.FromID); err != nil {
			return 0, err
		}
	}
	return int64(len(pairs)), nil
}

// foldSeason moves a season's episodes into the same season of the show
// that is kept, and returns the episodes both had.
func foldSeason(ctx context.Context, q *db.Queries, from, to, show int64) ([]watchstate.Move, error) {
	episodes, err := q.ListEpisodeNumbers(ctx, from)
	if err != nil {
		return nil, err
	}
	kept, err := q.ListEpisodeNumbers(ctx, to)
	if err != nil {
		return nil, err
	}
	keptEpisode := map[int64]int64{}
	for _, e := range kept {
		keptEpisode[e.Number] = e.ID
	}
	var moves []watchstate.Move
	for _, e := range episodes {
		k, ok := keptEpisode[e.Number]
		if !ok {
			if err := q.MoveEpisodeToSeason(ctx, db.MoveEpisodeToSeasonParams{SeasonID: to, ShowID: show, ID: e.ID}); err != nil {
				return nil, err
			}
			continue
		}
		if err := q.FoldEpisodeFiles(ctx, db.FoldEpisodeFilesParams{ToID: k, FromID: e.ID}); err != nil {
			return nil, err
		}
		if err := q.FoldEpisodeArrivals(ctx, db.FoldEpisodeArrivalsParams{ToID: &k, FromID: &e.ID}); err != nil {
			return nil, err
		}
		if err := foldItem(ctx, q, watchstate.Episode, e.ID, k); err != nil {
			return nil, err
		}
		moves = append(moves, watchstate.Move{From: e.ID, To: k})
	}
	return moves, nil
}

// foldItem carries a movie's or an episode's history to the copy that
// stays (the kept copy's own entry takes the plays when it has one), and
// notes the fold for followFolds.
func foldItem(ctx context.Context, q *db.Queries, itemType string, from, to int64) error {
	entry, err := q.GetHistoryItemID(ctx, db.GetHistoryItemIDParams{ItemType: itemType, ItemID: from})
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		kept, err := q.GetHistoryItemID(ctx, db.GetHistoryItemIDParams{ItemType: itemType, ItemID: to})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			err = q.MoveHistoryItem(ctx, db.MoveHistoryItemParams{ToID: to, ID: entry})
		case err == nil:
			if err = q.FoldHistoryPlays(ctx, db.FoldHistoryPlaysParams{ToItem: kept, FromItem: entry}); err == nil {
				err = q.DeleteHistoryItem(ctx, entry)
			}
		}
		if err != nil {
			return err
		}
	}
	return q.AddMoveFold(ctx, db.AddMoveFoldParams{ItemType: itemType, FromID: from, ToID: to})
}

// followFolds carries what else is kept by a folded title's id, in tables
// with no index by it: reported problems, downloads and what was imported
// from Plex. Each is read once for every fold noted, however many.
func followFolds(ctx context.Context, q *db.Queries) error {
	for _, follow := range []func(context.Context) error{q.FoldProblems, q.FoldOfflineDownloads, q.FoldPlexHistory, q.FoldPlexRunScope, q.ClearMoveFolds} {
		if err := follow(ctx); err != nil {
			return err
		}
	}
	return nil
}

// rereadBatch is how many files one statement names.
const rereadBatch = 500

// rereadFolders moves folders to a library of the other type.
func rereadFolders(ctx context.Context, q *db.Queries, src source, to db.Library, plan *MovePlan, gone *titlesGone) error {
	from := src.lib
	plan.Reread = true
	for _, f := range src.folders {
		lo, hi := Range(f.Path)
		ids, err := q.ListFolderFileIDs(ctx, db.ListFolderFileIDsParams{LibraryID: from.ID, Lo: lo, Hi: hi})
		if err != nil {
			return err
		}
		plan.Files += int64(len(ids))
		for batch := range slices.Chunk(ids, rereadBatch) {
			links, err := q.DeleteEpisodeFilesForFiles(ctx, batch)
			if err != nil {
				return err
			}
			plan.EpisodesGone += links
			if _, err := q.UnlinkFilesForOtherType(ctx, db.UnlinkFilesForOtherTypeParams{ToLibrary: to.ID, Ids: batch}); err != nil {
				return err
			}
		}
		if err := q.MoveLibraryFolder(ctx, db.MoveLibraryFolderParams{LibraryID: to.ID, ID: f.ID}); err != nil {
			return err
		}
		if err := q.SetLibraryFolderUnscanned(ctx, f.ID); err != nil {
			return err
		}
	}
	if err := dropTitlesWithoutFiles(ctx, q, from, gone); err != nil {
		return err
	}
	if src.stays == 0 {
		plan.Removed = append(plan.Removed, from)
		return q.DeleteLibrary(ctx, from.ID)
	}
	return nameFirstFolder(ctx, q, from.ID)
}

// nameFirstFolder keeps libraries.path the library's first folder after
// one of its folders left.
func nameFirstFolder(ctx context.Context, q *db.Queries, libraryID int64) error {
	left, err := q.ListLibraryFolders(ctx, libraryID)
	if err != nil {
		return err
	}
	return q.SetLibraryPath(ctx, db.SetLibraryPathParams{Path: left[0].Path, ID: libraryID})
}

// titlesGone counts the titles removed because no file was left of them,
// and the watch state that went with them.
type titlesGone struct {
	titles, marks int64
	people        map[int64]bool
}

// dropTitlesWithoutFiles removes a library's movies or shows that no file
// is left of, counting them and the watch state that goes with them.
func dropTitlesWithoutFiles(ctx context.Context, q *db.Queries, lib db.Library, gone *titlesGone) error {
	list, marks, drop := q.ListMoviesWithoutFiles, q.ListMovieWatchUsers, q.DeleteMovie
	if lib.Type == TypeTV {
		list, marks, drop = q.ListShowsWithoutFiles, q.ListShowWatchUsers, q.DeleteShow
	}
	ids, err := list(ctx, lib.ID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		users, err := marks(ctx, id)
		if err != nil {
			return err
		}
		gone.marks += int64(len(users))
		for _, u := range users {
			gone.people[u] = true
		}
		if err := drop(ctx, id); err != nil {
			return err
		}
	}
	gone.titles += int64(len(ids))
	return nil
}

// ErrLastFolder is a library's only folder asked to be removed: the
// library is removed instead.
var ErrLastFolder = errors.New("a library keeps at least one folder")

// Removal is what removing a folder from its library takes with it. The
// files on disk are not touched.
type Removal struct {
	Library db.Library
	Folder  db.LibraryFolder
	// Files are the files indexed from the folder. Titles are the movies
	// or shows no file is left of, which go; Episodes, the episodes that
	// lose a file. Marks and People are the watch state on those titles.
	Files, Titles, Episodes, Marks, People int64
}

// PlanRemoveFolder says what RemoveFolder would remove, by doing it and
// undoing it.
func PlanRemoveFolder(ctx context.Context, q *db.Queries, folderID int64) (Removal, error) {
	out, err := removeFolder(ctx, q, folderID, true)
	if errors.Is(err, errPreview) {
		err = nil
	}
	return out, err
}

// RemoveFolder takes a folder out of a library that has others: its files
// leave the library, and a title with no file left elsewhere goes, with
// the watch state on it.
func RemoveFolder(ctx context.Context, q *db.Queries, folderID int64) (Removal, error) {
	return removeFolder(ctx, q, folderID, false)
}

func removeFolder(ctx context.Context, q *db.Queries, folderID int64, preview bool) (Removal, error) {
	var out Removal
	err := q.Transaction(ctx, func(q *db.Queries) error {
		out = Removal{}
		folder, err := q.GetLibraryFolder(ctx, folderID)
		if err != nil {
			return notFound(err)
		}
		lib, err := q.GetLibrary(ctx, folder.LibraryID)
		if err != nil {
			return notFound(err)
		}
		out.Library, out.Folder = lib, folder
		all, err := q.ListLibraryFolders(ctx, lib.ID)
		if err != nil {
			return err
		}
		if len(all) < 2 {
			return ErrLastFolder
		}
		lo, hi := Range(folder.Path)
		ids, err := q.ListFolderFileIDs(ctx, db.ListFolderFileIDsParams{LibraryID: lib.ID, Lo: lo, Hi: hi})
		if err != nil {
			return err
		}
		for batch := range slices.Chunk(ids, rereadBatch) {
			links, err := q.DeleteEpisodeFilesForFiles(ctx, batch)
			if err != nil {
				return err
			}
			out.Episodes += links
			n, err := q.DeleteFilesByID(ctx, batch)
			if err != nil {
				return err
			}
			out.Files += n
		}
		gone := titlesGone{people: map[int64]bool{}}
		if err := dropTitlesWithoutFiles(ctx, q, lib, &gone); err != nil {
			return err
		}
		out.Titles, out.Marks, out.People = gone.titles, gone.marks, int64(len(gone.people))
		if err := q.DeleteLibraryFolder(ctx, folder.ID); err != nil {
			return err
		}
		if err := nameFirstFolder(ctx, q, lib.ID); err != nil {
			return err
		}
		if preview {
			return errPreview
		}
		return nil
	})
	return out, err
}
