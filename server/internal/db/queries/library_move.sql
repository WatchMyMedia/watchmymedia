-- Moving a folder from one library to another. A folder that was its
-- library's only one takes the whole library with it: titles both libraries
-- have become one, by TMDB id, and the rest move as they are. Every query
-- here runs inside the one transaction of the move.

-- name: ListMoviePairs :many
-- The movies two libraries both have: the one that moves and the one it
-- becomes part of. Each side is read from the (library_id, tmdb_id) index.
SELECT a.id AS from_id, b.id AS to_id
FROM movies AS a
CROSS JOIN movies AS b ON b.library_id = sqlc.arg(to_library) AND b.tmdb_id = a.tmdb_id
WHERE a.library_id = sqlc.arg(from_library)
ORDER BY a.id;

-- name: ListShowPairs :many
-- The same for shows.
SELECT a.id AS from_id, b.id AS to_id
FROM shows AS a
CROSS JOIN shows AS b ON b.library_id = sqlc.arg(to_library) AND b.tmdb_id = a.tmdb_id
WHERE a.library_id = sqlc.arg(from_library)
ORDER BY a.id;

-- name: ListSeasonNumbers :many
-- A show's seasons, by number.
SELECT id, number FROM seasons WHERE show_id = ? ORDER BY number;

-- name: ListEpisodeNumbers :many
-- A season's episodes, by number.
SELECT id, number FROM episodes WHERE season_id = ? ORDER BY number;

-- name: MoveSeasonToShow :exec
-- A season the other show lacks goes to it whole.
UPDATE seasons SET show_id = sqlc.arg(show_id) WHERE id = sqlc.arg(id);

-- name: MoveSeasonEpisodesToShow :exec
UPDATE episodes SET show_id = sqlc.arg(show_id) WHERE season_id = sqlc.arg(season_id);

-- name: MoveEpisodeToSeason :exec
-- An episode the other season lacks goes to it.
UPDATE episodes SET season_id = sqlc.arg(season_id), show_id = sqlc.arg(show_id) WHERE id = sqlc.arg(id);

-- name: FoldEpisodeFiles :exec
-- An episode both have keeps the files of both.
INSERT OR IGNORE INTO episode_files (episode_id, media_file_id)
SELECT sqlc.arg(to_id), ef.media_file_id FROM episode_files AS ef WHERE ef.episode_id = sqlc.arg(from_id);

-- name: FoldEpisodeArrivals :exec
UPDATE episode_arrivals SET episode_id = sqlc.arg(to_id) WHERE episode_id = sqlc.arg(from_id);

-- name: FoldMovieFiles :exec
-- A movie both have keeps the files of both, and the trailers.
UPDATE media_files
SET movie_id = CASE WHEN movie_id = sqlc.arg(from_id) THEN sqlc.arg(to_id) ELSE movie_id END,
    extra_of = CASE WHEN extra_of = sqlc.arg(from_id) THEN sqlc.arg(to_id) ELSE extra_of END
WHERE movie_id = sqlc.arg(from_id) OR extra_of = sqlc.arg(from_id);

-- name: GetHistoryItemID :one
-- The history entry for a movie or an episode, if it has been played.
SELECT id FROM history_items WHERE item_type = ? AND item_id = ?;

-- name: MoveHistoryItem :exec
-- A folded title's history entry becomes the kept title's, when that has
-- none of its own.
UPDATE history_items
SET item_id = sqlc.arg(to_id),
    movie_id = CASE WHEN item_type = 'movie' THEN sqlc.arg(to_id) ELSE movie_id END
WHERE id = sqlc.arg(id);

-- name: FoldHistoryPlays :exec
-- Otherwise its plays join the kept title's entry, and the entry goes.
UPDATE plays SET history_item_id = sqlc.arg(to_item) WHERE history_item_id = sqlc.arg(from_item);

-- name: DeleteHistoryItem :exec
DELETE FROM history_items WHERE id = ?;

-- name: FoldMovieSortTitle :exec
-- The movie kept keeps its own sort title, or takes the moving one's when it
-- has none.
UPDATE movies SET sort_title = (SELECT f.sort_title FROM movies AS f WHERE f.id = sqlc.arg(from_id))
WHERE movies.id = sqlc.arg(to_id) AND movies.sort_title = '';

-- name: FoldShowSortTitle :exec
-- The show kept keeps its own sort title, or takes the moving one's.
UPDATE shows SET sort_title = (SELECT f.sort_title FROM shows AS f WHERE f.id = sqlc.arg(from_id))
WHERE shows.id = sqlc.arg(to_id) AND shows.sort_title = '';

-- name: FoldContinueHiddenShows :exec
-- A show someone took off Continue watching stays off once folded into the
-- show kept; where they took both off, the later removal stays. The moving
-- show's rows go with it when it is deleted.
INSERT INTO continue_hidden_shows (user_id, show_id, hidden_at)
SELECT h.user_id, sqlc.arg(to_id), h.hidden_at FROM continue_hidden_shows h WHERE h.show_id = sqlc.arg(from_id)
ON CONFLICT (user_id, show_id) DO UPDATE SET hidden_at = excluded.hidden_at
WHERE excluded.hidden_at > continue_hidden_shows.hidden_at;

-- name: FoldShowHistory :exec
-- Episodes that moved keep their history under the show they are now in.
UPDATE history_items SET show_id = sqlc.arg(to_id) WHERE show_id = sqlc.arg(from_id);

-- name: SyncLibraryPlayShows :exec
-- Plays have no index by show, so they follow their history entries in one
-- pass over the library's plays rather than one for each show.
UPDATE plays
SET show_id = (SELECT h.show_id FROM history_items AS h WHERE h.id = plays.history_item_id)
WHERE plays.library_id = sqlc.arg(library_id) AND plays.item_type = 'episode';

-- name: ClearMoveFolds :exec
DELETE FROM library_move_folds;

-- name: AddMoveFold :exec
-- A movie or an episode that became part of another.
INSERT INTO library_move_folds (item_type, from_id, to_id) VALUES (?, ?, ?);

-- The tables below keep a movie's or an episode's id and have no index by
-- it. Each follows every folded title in one pass, looking each row up in
-- library_move_folds by its key.

-- name: FoldProblems :exec
UPDATE problems
SET item_id = (SELECT f.to_id FROM library_move_folds AS f WHERE f.item_type = problems.item_type AND f.from_id = problems.item_id)
WHERE EXISTS (SELECT 1 FROM library_move_folds AS f WHERE f.item_type = problems.item_type AND f.from_id = problems.item_id);

-- name: FoldOfflineDownloads :exec
UPDATE offline_downloads
SET item_id = (SELECT f.to_id FROM library_move_folds AS f WHERE f.item_type = offline_downloads.item_type AND f.from_id = offline_downloads.item_id)
WHERE EXISTS (SELECT 1 FROM library_move_folds AS f WHERE f.item_type = offline_downloads.item_type AND f.from_id = offline_downloads.item_id);

-- name: FoldPlexHistory :exec
UPDATE plex_history_events
SET item_id = (SELECT f.to_id FROM library_move_folds AS f WHERE f.item_type = plex_history_events.item_type AND f.from_id = plex_history_events.item_id)
WHERE EXISTS (SELECT 1 FROM library_move_folds AS f WHERE f.item_type = plex_history_events.item_type AND f.from_id = plex_history_events.item_id);

-- name: FoldPlexRunScope :exec
UPDATE plex_run_scope
SET item_id = (SELECT f.to_id FROM library_move_folds AS f WHERE f.item_type = plex_run_scope.item_type AND f.from_id = plex_run_scope.item_id)
WHERE EXISTS (SELECT 1 FROM library_move_folds AS f WHERE f.item_type = plex_run_scope.item_type AND f.from_id = plex_run_scope.item_id);

-- name: MoveLibraryFiles :execrows
-- Everything else of the library that moves takes the other's id.
UPDATE media_files SET library_id = sqlc.arg(to_library), updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE library_id = sqlc.arg(from_library);

-- name: MoveLibraryMovies :exec
UPDATE movies SET library_id = sqlc.arg(to_library) WHERE library_id = sqlc.arg(from_library);

-- name: MoveLibraryShows :exec
UPDATE shows SET library_id = sqlc.arg(to_library) WHERE library_id = sqlc.arg(from_library);

-- name: MoveLibraryHistory :exec
UPDATE history_items SET library_id = sqlc.arg(to_library) WHERE library_id = sqlc.arg(from_library);

-- name: MoveLibraryPlays :exec
UPDATE plays SET library_id = sqlc.arg(to_library) WHERE library_id = sqlc.arg(from_library);

-- name: MoveLibraryPlexScope :exec
UPDATE plex_run_scope SET library_id = sqlc.arg(to_library) WHERE library_id = sqlc.arg(from_library);

-- name: StaleLibraryPlexPreviews :exec
-- A Plex preview made before the library's links moved no longer holds.
UPDATE plex_connections SET generation = generation + 1
WHERE id IN (SELECT connection_id FROM plex_library_links WHERE library_id = ?);

-- name: MoveLibraryPlexLinks :exec
UPDATE plex_library_links SET library_id = sqlc.arg(to_library) WHERE library_id = sqlc.arg(from_library);

-- name: CopyMatchOverrides :exec
-- Matches fixed by hand and season line-ups are kept by folder name. The
-- library moved into keeps its own where both have one for a name.
INSERT OR IGNORE INTO match_overrides (library_id, folder, tmdb_id, created_at)
SELECT sqlc.arg(to_library), m.folder, m.tmdb_id, m.created_at FROM match_overrides AS m WHERE m.library_id = sqlc.arg(from_library);

-- name: CopySeasonMaps :exec
INSERT OR IGNORE INTO season_maps (library_id, folder, from_season, from_episode, tmdb_id, to_season, to_episode, created_at)
SELECT sqlc.arg(to_library), m.folder, m.from_season, m.from_episode, m.tmdb_id, m.to_season, m.to_episode, m.created_at
FROM season_maps AS m WHERE m.library_id = sqlc.arg(from_library);

-- name: MoveLibraryRecordings :exec
-- A recording keeps the library it was saved to in its details, not in a
-- column: no list reads it, and a move is rare enough to read them all.
UPDATE live_tv_recordings
SET data = json_set(data, '$.LibraryID', CAST(sqlc.arg(to_library) AS INTEGER))
WHERE json_extract(data, '$.LibraryID') = CAST(sqlc.arg(from_library) AS INTEGER);

-- name: MoveLibraryLists :exec
-- A list made from a library's filters goes on reading the library its
-- titles are in now.
UPDATE media_lists
SET params = json_set(params, '$.libraryId', CAST(sqlc.arg(to_library) AS INTEGER))
WHERE json_extract(params, '$.libraryId') = CAST(sqlc.arg(from_library) AS INTEGER);

-- name: CountLibraryFiles :one
-- A library's files of every kind, from its index alone.
SELECT COUNT(*) FROM media_files WHERE library_id = ?;

-- name: CountPeopleWithBothMovieMarks :one
-- People with a position or a watched mark on both copies of a movie the
-- two libraries both have.
SELECT COUNT(DISTINCT w.user_id)
FROM movies AS a
CROSS JOIN movies AS b ON b.library_id = sqlc.arg(to_library) AND b.tmdb_id = a.tmdb_id
CROSS JOIN watch_state AS w INDEXED BY watch_state_item_idx ON w.item_type = 'movie' AND w.item_id = a.id
WHERE a.library_id = sqlc.arg(from_library)
  AND EXISTS (SELECT 1 FROM watch_state AS k WHERE k.user_id = w.user_id AND k.item_type = 'movie' AND k.item_id = b.id);

-- name: CountPeopleWithBothEpisodeMarks :one
-- The same for an episode of a show the two libraries both have.
SELECT COUNT(DISTINCT w.user_id)
FROM shows AS a
CROSS JOIN shows AS b ON b.library_id = sqlc.arg(to_library) AND b.tmdb_id = a.tmdb_id
CROSS JOIN seasons AS sa ON sa.show_id = a.id
CROSS JOIN seasons AS sb ON sb.show_id = b.id AND sb.number = sa.number
CROSS JOIN episodes AS ea ON ea.season_id = sa.id
CROSS JOIN episodes AS eb ON eb.season_id = sb.id AND eb.number = ea.number
CROSS JOIN watch_state AS w INDEXED BY watch_state_item_idx ON w.item_type = 'episode' AND w.item_id = ea.id
WHERE a.library_id = sqlc.arg(from_library)
  AND EXISTS (SELECT 1 FROM watch_state AS k WHERE k.user_id = w.user_id AND k.item_type = 'episode' AND k.item_id = eb.id);

-- Moving a folder to a library of the other type: its files stay, and are
-- read again as that type.

-- name: ListFolderFileIDs :many
-- The files under a folder, by the path index. lo and hi bound the paths
-- below it (the folder and a separator, the folder and the next byte); the
-- + keeps SQLite, which has no statistics here, off the library_id index.
SELECT id FROM media_files
WHERE +library_id = sqlc.arg(library_id) AND path >= sqlc.arg(lo) AND path < sqlc.arg(hi);

-- name: UnlinkFilesForOtherType :execrows
-- Files that are to be read as the other type lose their movie or their
-- episodes and wait to be matched again.
UPDATE media_files
SET library_id = sqlc.arg(to_library), movie_id = NULL, extra_of = NULL, match_status = 'pending',
    match_locked = 0, match_ignored = 0, match_candidates = NULL, match_error = NULL,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id IN (sqlc.slice('ids'));

-- name: DeleteEpisodeFilesForFiles :execrows
DELETE FROM episode_files WHERE media_file_id IN (sqlc.slice('ids'));

-- name: ListMoviesWithoutFiles :many
-- A library's movies no file is left of.
SELECT m.id FROM movies AS m
WHERE m.library_id = ? AND NOT EXISTS (SELECT 1 FROM media_files AS f WHERE f.movie_id = m.id);

-- name: ListShowsWithoutFiles :many
-- A library's shows no episode has a file of. Episodes without files are
-- usual (the ones a show is missing), so only whole shows go.
SELECT s.id FROM shows AS s
WHERE s.library_id = ? AND NOT EXISTS (
    SELECT 1 FROM episodes AS e CROSS JOIN episode_files AS ef ON ef.episode_id = e.id WHERE e.show_id = s.id);

-- name: ListMovieWatchUsers :many
-- Whose position or watched mark is on a movie, one row for each.
SELECT user_id FROM watch_state WHERE item_type = 'movie' AND item_id = ?;

-- name: ListShowWatchUsers :many
-- The same over a show's episodes: one row for each mark.
SELECT w.user_id
FROM episodes AS e
CROSS JOIN watch_state AS w INDEXED BY watch_state_item_idx ON w.item_type = 'episode' AND w.item_id = e.id
WHERE e.show_id = ?;

-- Removing a folder from a library that keeps others.

-- name: DeleteFilesByID :execrows
-- The files indexed from a folder that is removed. What hangs on a file
-- (its episodes, subtitles, thumbnails, skip markers) goes with it.
DELETE FROM media_files WHERE id IN (sqlc.slice('ids'));
