package db

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Moving a folder between libraries reads titles, files and watch state by
// their indexes. The server never runs ANALYZE, so these are the plans a
// real library gets: a pair of libraries is matched title by title, a
// folder's files come off the path index, and watch state is looked up by
// item, never read whole.
func TestLibraryMoveQueriesUseIndexes(t *testing.T) {
	ctx := context.Background()
	conn, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		query string
		// each of these has to be in some step of the plan
		want []string
	}{
		"ListLibraryFolders":              {listLibraryFolders, []string{"library_folders_library_idx (library_id=?)"}},
		"ListMoviePairs":                  {listMoviePairs, []string{"a USING", "(library_id=?)", "b USING", "(library_id=? AND tmdb_id=?)"}},
		"ListShowPairs":                   {listShowPairs, []string{"a USING", "(library_id=?)", "b USING", "(library_id=? AND tmdb_id=?)"}},
		"CountPeopleWithBothMovieMarks":   {countPeopleWithBothMovieMarks, []string{"(library_id=? AND tmdb_id=?)", "watch_state_item_idx (item_type=? AND item_id=?)"}},
		"CountPeopleWithBothEpisodeMarks": {countPeopleWithBothEpisodeMarks, []string{"(library_id=? AND tmdb_id=?)", "(show_id=? AND number=?)", "(season_id=? AND number=?)", "watch_state_item_idx (item_type=? AND item_id=?)"}},
		"ListFolderFileIDs":               {listFolderFileIDs, []string{"(path>? AND path<?)"}},
		"ListMoviesWithoutFiles":          {listMoviesWithoutFiles, []string{"(library_id=?)", "media_files_movie_idx (movie_id=?)"}},
		"ListShowsWithoutFiles":           {listShowsWithoutFiles, []string{"(library_id=?)", "(show_id=?)", "(episode_id=?)"}},
		"ListMovieWatchUsers":             {listMovieWatchUsers, []string{"(item_type=? AND item_id=?)"}},
		"ListShowWatchUsers":              {listShowWatchUsers, []string{"(show_id=?)", "watch_state_item_idx (item_type=? AND item_id=?)"}},
		"FoldMovieFiles":                  {foldMovieFiles, []string{"media_files_movie_idx (movie_id=?)", "media_files_extra_of_idx (extra_of=?)"}},
		"FoldShowHistory":                 {foldShowHistory, []string{"history_items_show_idx (show_id=?)"}},
		"FoldEpisodeArrivals":             {foldEpisodeArrivals, []string{"episode_arrivals_episode_id_idx (episode_id=?)"}},
		// One pass over the table, each row looked up among the folds by its key.
		"FoldPlexHistory":      {foldPlexHistory, []string{"(item_type=? AND from_id=?)"}},
		"FoldPlexRunScope":     {foldPlexRunScope, []string{"(item_type=? AND from_id=?)"}},
		"FoldProblems":         {foldProblems, []string{"(item_type=? AND from_id=?)"}},
		"FoldOfflineDownloads": {foldOfflineDownloads, []string{"(item_type=? AND from_id=?)"}},
	} {
		plan := queryPlan(t, conn, name, c.query)
		all := strings.Join(plan, "\n  ")
		for _, step := range plan {
			for _, table := range []string{"media_files", "movies", "shows", "seasons", "episodes", "episode_files", "watch_state", "history_items"} {
				if strings.HasPrefix(step, "SCAN "+table) || strings.Contains(step, "SCAN "+table+" ") {
					t.Errorf("%s reads all of %s:\n  %s", name, table, all)
				}
			}
		}
		for _, w := range c.want {
			if !strings.Contains(all, w) {
				t.Errorf("%s: no step with %q:\n  %s", name, w, all)
			}
		}
	}
}
