-- The record of match changes, its undo, and the server's checks of
-- matched files (internal/matching).

-- name: GetFileMatchState :one
-- A file's match as the record of changes reads it before and after a
-- change.
SELECT id, library_id, path, parsed, status, match_status, match_locked, movie_id
FROM media_files WHERE id = ?;

-- name: ListEpisodeTargets :many
-- Episodes by TMDB ids and numbers, with what a list says of them.
SELECT e.id, e.number AS episode_number, e.title AS episode_title, e.air_date, e.runtime_min, e.file_named,
    se.number AS season_number, sh.id AS show_id, sh.tmdb_id AS show_tmdb_id, sh.title AS show_title, sh.year AS show_year
FROM episodes e
CROSS JOIN seasons se ON se.id = e.season_id
CROSS JOIN shows sh ON sh.id = e.show_id
WHERE e.id IN (sqlc.slice(ids))
ORDER BY se.number, e.number;

-- name: GetMovieTarget :one
SELECT id, tmdb_id, title, year, runtime_min, release_date FROM movies WHERE id = ?;

-- name: FindMatchChange :one
SELECT id FROM match_changes WHERE batch = ? AND group_key = ?;

-- name: InsertMatchChange :one
INSERT INTO match_changes (at, by_kind, user_id, user_name, whose, run_id, batch, group_key, undoes)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: GetMatchChange :one
SELECT * FROM match_changes WHERE id = ?;

-- name: PutMatchChangeFile :exec
-- A file recorded twice in one decision keeps what it was before the
-- first.
INSERT INTO match_change_files (change_id, media_file_id, before_json, after_json) VALUES (?, ?, ?, ?)
ON CONFLICT (change_id, media_file_id) DO UPDATE SET after_json = excluded.after_json;

-- name: PutMatchChangeMark :exec
INSERT OR IGNORE INTO match_change_marks (change_id, media_file_id, user_id, item_type, from_item, to_item)
VALUES (?, ?, ?, ?, ?, ?);

-- name: CountLibraryMatchChanges :one
-- The changes with a file in the library now.
SELECT COUNT(*) FROM match_changes c
WHERE EXISTS (SELECT 1 FROM match_change_files cf CROSS JOIN media_files f ON f.id = cf.media_file_id
              WHERE cf.change_id = c.id AND f.library_id = ?);

-- name: ListLibraryMatchChanges :many
-- A page of them, newest first, a run's changes together at its newest.
SELECT c.id, c.at, c.by_kind, c.user_id, c.user_name, c.whose, c.run_id, c.batch, c.group_key, c.undoes, c.undone_at, c.undone_by,
    CAST(COALESCE((SELECT MAX(c2.id) FROM match_changes c2 WHERE c2.run_id = c.run_id), c.id) AS INTEGER) AS sort_id
FROM match_changes c
WHERE EXISTS (SELECT 1 FROM match_change_files cf CROSS JOIN media_files f ON f.id = cf.media_file_id
              WHERE cf.change_id = c.id AND f.library_id = sqlc.arg(library_id))
ORDER BY sort_id DESC, c.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ListMatchChangesByIDs :many
SELECT * FROM match_changes WHERE id IN (sqlc.slice(ids)) ORDER BY id;

-- name: ListBatchMatchChanges :many
SELECT * FROM match_changes WHERE batch = ? ORDER BY id;

-- name: ListRunMatchChanges :many
SELECT * FROM match_changes WHERE run_id = ? ORDER BY id;

-- name: ListMatchChangeFiles :many
SELECT cf.change_id, cf.media_file_id, cf.before_json, cf.after_json, f.path, f.library_id, f.status
FROM match_change_files cf
CROSS JOIN media_files f ON f.id = cf.media_file_id
WHERE cf.change_id IN (sqlc.slice(ids))
ORDER BY cf.change_id, f.path;

-- name: CountMatchChangeMarks :many
SELECT change_id, COUNT(*) AS marks, COUNT(DISTINCT user_id) AS people, COUNT(DISTINCT media_file_id) AS files
FROM match_change_marks WHERE change_id IN (sqlc.slice(ids))
GROUP BY change_id;

-- name: LatestFileChanges :many
-- Each file's newest change, for whether something since stands in an
-- undo's way.
SELECT media_file_id, CAST(MAX(change_id) AS INTEGER) AS change_id
FROM match_change_files WHERE media_file_id IN (sqlc.slice(ids))
GROUP BY media_file_id;

-- name: MarkMatchChangeUndone :execrows
UPDATE match_changes SET undone_at = ?, undone_by = ? WHERE id = ? AND undone_at IS NULL;

-- name: ListShowEpisodeNumbers :many
-- A library's show's episodes by number, TMDB's and those named after
-- files, with each present file on them.
SELECT e.id, se.number AS season_number, e.number AS episode_number, e.title, e.air_date, e.runtime_min, e.file_named,
    CAST(COALESCE((SELECT GROUP_CONCAT(ef.media_file_id) FROM episode_files ef CROSS JOIN media_files f ON f.id = ef.media_file_id
                   WHERE ef.episode_id = e.id AND f.status = 'present'), '') AS TEXT) AS files
FROM shows sh
CROSS JOIN episodes e ON e.show_id = sh.id
CROSS JOIN seasons se ON se.id = e.season_id
WHERE sh.library_id = ? AND sh.tmdb_id = ?
ORDER BY se.number, e.number;

-- name: ListCheckEpisodeFiles :many
-- Matched TV files of a library that no person locked, with each episode
-- they are on, for the server's checks.
SELECT f.id, f.path, f.parsed, f.mtime, f.duration_ms, e.id AS episode_id, e.show_id, se.number AS season_number,
    e.number AS episode_number, e.title AS episode_title, e.air_date, e.runtime_min
FROM media_files f INDEXED BY media_files_match_idx
CROSS JOIN episode_files ef ON ef.media_file_id = f.id
CROSS JOIN episodes e ON e.id = ef.episode_id
CROSS JOIN seasons se ON se.id = e.season_id
WHERE f.library_id = ? AND f.match_status = 'matched' AND f.extra_kind IS NULL AND f.status = 'present' AND f.match_locked = 0
ORDER BY f.id, se.number, e.number;

-- name: ListCheckMovieFiles :many
-- Matched movie files of a library that no person locked.
SELECT f.id, f.path, f.parsed, f.mtime, f.duration_ms, m.id AS movie_id, m.title, m.release_date, m.runtime_min
FROM media_files f INDEXED BY media_files_match_idx
CROSS JOIN movies m ON m.id = f.movie_id
WHERE f.library_id = ? AND f.match_status = 'matched' AND f.extra_kind IS NULL AND f.status = 'present' AND f.match_locked = 0
ORDER BY f.id;

-- name: ListLibraryEpisodeTitles :many
-- Every TMDB episode title of a library's shows, for the check that a
-- file's name gives another episode's title.
SELECT e.show_id, se.number AS season_number, e.number AS episode_number, e.title
FROM shows sh
CROSS JOIN episodes e ON e.show_id = sh.id
CROSS JOIN seasons se ON se.id = e.season_id
WHERE sh.library_id = ? AND e.file_named = 0 AND e.title <> '';

-- name: ListLibraryMatchChecks :many
SELECT mc.media_file_id, mc.failures, mc.checked_at, mc.accepted_at
FROM media_files f INDEXED BY media_files_match_idx
CROSS JOIN match_checks mc ON mc.media_file_id = f.id
WHERE f.library_id = ? AND f.match_status = 'matched';

-- name: ListFailingMatchChecks :many
-- The files the checks list: failing, not accepted, matched and not
-- locked now.
SELECT f.id, f.path, f.mtime, f.duration_ms, mc.failures
FROM media_files f INDEXED BY media_files_match_idx
CROSS JOIN match_checks mc ON mc.media_file_id = f.id
WHERE f.library_id = ? AND f.match_status = 'matched' AND f.extra_kind IS NULL AND f.status = 'present' AND f.match_locked = 0
  AND mc.accepted_at IS NULL AND mc.failures <> '[]'
ORDER BY f.path;

-- name: PutMatchCheck :exec
INSERT INTO match_checks (media_file_id, failures, checked_at) VALUES (?, ?, ?)
ON CONFLICT (media_file_id) DO UPDATE SET failures = excluded.failures, checked_at = excluded.checked_at;

-- name: AcceptMatchCheck :exec
INSERT INTO match_checks (media_file_id, failures, checked_at, accepted_at) VALUES (?, ?, ?, ?)
ON CONFLICT (media_file_id) DO UPDATE SET accepted_at = excluded.accepted_at;

-- name: DeleteMatchCheck :exec
DELETE FROM match_checks WHERE media_file_id = ?;

-- name: ListWatchStatesFromFile :many
-- Every person's state on an item that was made from a file.
SELECT * FROM watch_state WHERE item_type = ? AND item_id = ? AND media_file_id = ?;

-- name: DeleteFollowedWatchGuard :exec
-- A person's guard on an item their mark left with its file: their choice
-- went with the mark.
DELETE FROM watch_guards WHERE user_id = ? AND item_type = ? AND item_id = ?;
