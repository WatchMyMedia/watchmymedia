-- name: ListLibraries :many
SELECT * FROM libraries ORDER BY type, name;

-- name: GetLibrary :one
SELECT * FROM libraries WHERE id = ?;

-- name: UpsertLibrary :one
INSERT INTO libraries (type, name, path)
VALUES (?, ?, ?)
ON CONFLICT (path) DO UPDATE SET
    type = excluded.type,
    name = excluded.name,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
RETURNING *;

-- name: HasLibraries :one
SELECT EXISTS (SELECT 1 FROM libraries);

-- A full scan that finished clears the last scan's error.
-- name: SetLibraryScannedAt :exec
UPDATE libraries
SET last_scanned_at = ?, last_scan_error = NULL, last_scan_error_at = NULL,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = ?;

-- name: SetLibraryScanError :exec
UPDATE libraries
SET last_scan_error = ?, last_scan_error_at = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = ?;

-- name: CountLibraryRemoval :one
-- What removing a library takes with it: its movies, shows and episodes,
-- and its video files, present or missing (trailer files go too but are
-- not counted, as the library's own counts leave them out). Each count
-- reads an index that starts with library_id or show_id, never the rows.
SELECT
    (SELECT COUNT(*) FROM movies WHERE movies.library_id = sqlc.arg(library_id)) AS movies,
    (SELECT COUNT(*) FROM shows WHERE shows.library_id = sqlc.arg(library_id)) AS shows,
    (SELECT COUNT(*) FROM shows AS s CROSS JOIN episodes AS e ON e.show_id = s.id
        WHERE s.library_id = sqlc.arg(library_id)) AS episodes,
    (SELECT COUNT(*) FROM media_files INDEXED BY media_files_library_status_idx
        WHERE media_files.library_id = sqlc.arg(library_id) AND media_files.extra_kind IS NULL) AS files;

-- name: CountLibraryWatchState :one
-- The watched marks and resume points removing a library deletes (by the
-- movies_delete_watch and episodes_delete_watch triggers), and how many
-- people they belong to. Each item seeks watch_state_item_idx.
SELECT
    CAST(COALESCE(SUM(w.completed != 0), 0) AS INTEGER) AS watched,
    CAST(COALESCE(SUM(w.completed = 0), 0) AS INTEGER) AS in_progress,
    COUNT(DISTINCT w.user_id) AS people
FROM (
    SELECT ws.user_id, ws.completed
    FROM movies AS m CROSS JOIN watch_state AS ws INDEXED BY watch_state_item_idx
        ON ws.item_type = 'movie' AND ws.item_id = m.id
    WHERE m.library_id = sqlc.arg(library_id)
    UNION ALL
    SELECT ws.user_id, ws.completed
    FROM shows AS s CROSS JOIN episodes AS e ON e.show_id = s.id
        CROSS JOIN watch_state AS ws INDEXED BY watch_state_item_idx
        ON ws.item_type = 'episode' AND ws.item_id = e.id
    WHERE s.library_id = sqlc.arg(library_id)
) AS w;

-- name: ListLibraryFolders :many
-- A library's folders, the first (libraries.path) first.
SELECT * FROM library_folders WHERE library_id = ? ORDER BY position, id;

-- name: ListFolders :many
-- Every library's folders, each library's in order.
SELECT * FROM library_folders ORDER BY library_id, position, id;

-- name: GetLibraryFolder :one
SELECT * FROM library_folders WHERE id = ?;

-- name: CreateLibraryFolder :one
-- Adds a folder after the library's others.
INSERT INTO library_folders (library_id, path, position)
VALUES (sqlc.arg(library_id), sqlc.arg(path),
    (SELECT COALESCE(MAX(f.position), -1) + 1 FROM library_folders AS f WHERE f.library_id = sqlc.arg(library_id)))
RETURNING *;

-- name: DeleteLibraryFolder :exec
DELETE FROM library_folders WHERE id = ?;

-- name: MoveLibraryFolder :exec
-- Puts a folder in another library, after that library's own.
UPDATE library_folders
SET library_id = sqlc.arg(library_id),
    position = (SELECT COALESCE(MAX(f.position), -1) + 1 FROM library_folders AS f WHERE f.library_id = sqlc.arg(library_id)),
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE library_folders.id = sqlc.arg(id);

-- name: SetLibraryFolderUnscanned :exec
-- A folder that is to be read from the start: its first scan comes again.
UPDATE library_folders
SET last_scanned_at = NULL, last_scan_error = NULL, last_scan_error_at = NULL,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = ?;

-- name: SetLibraryPath :exec
-- Names the library's first folder after its folders changed.
UPDATE libraries SET path = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?;

-- A full scan of a folder that finished clears its last error.
-- name: SetLibraryFolderScannedAt :exec
UPDATE library_folders
SET last_scanned_at = ?, last_scan_error = NULL, last_scan_error_at = NULL,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = ?;

-- name: SetLibraryFolderScanError :exec
UPDATE library_folders
SET last_scan_error = ?, last_scan_error_at = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = ?;

-- name: ListFileStatusKeys :many
-- Every library's files (trailers apart) by id and status, for a person
-- with limits to count the ones they can see: a present file by its id in
-- their view, a missing one, which their view doesn't hold, by its row. The
-- library index holds every column, so no row is read here.
SELECT id, library_id, status FROM media_files INDEXED BY media_files_library_status_idx
WHERE extra_kind IS NULL;

-- name: ListFilesToMatchKeys :many
-- CountMediaFilesByMatch's files by id, for a person with limits to count
-- the ones they can see.
SELECT id, library_id, match_status
FROM media_files INDEXED BY media_files_match_idx
WHERE match_status IN ('pending', 'unmatched', 'failed') AND extra_kind IS NULL AND status = 'present' AND match_ignored = 0;

-- name: ListPresentFileFolders :many
-- ListLibraryPresentPaths for every library with each file's id, for a
-- person with limits to count the files of each folder they can see.
SELECT id, library_id, path FROM media_files INDEXED BY media_files_library_status_idx
WHERE status = 'present' AND extra_kind IS NULL;

-- name: ListLibraryFileKeys :many
-- ListMediaFiles' files by id and status without the page cut, for a person
-- with limits: their page is cut once the files they can't see are left
-- out, so it stays full. Only the path is read from each row, which comes
-- before the probe.
SELECT f.id, f.status
FROM media_files f
WHERE f.library_id = sqlc.arg('library_id') AND f.extra_kind IS NULL
  AND (sqlc.narg('status') IS NULL OR f.status = sqlc.narg('status'))
  AND (sqlc.narg('match_status') IS NULL OR f.match_status = sqlc.narg('match_status'))
  AND (sqlc.narg(path_like) IS NULL OR f.path LIKE CAST(sqlc.narg(path_like) AS TEXT) OR f.path LIKE CAST(sqlc.narg(path_like_nfd) AS TEXT))
ORDER BY f.path;

-- name: ListUnreadableFileKeys :many
-- ListLibraryFileKeys for the files ffprobe could not read, through their
-- own small index, as ListUnreadableMediaFiles reads them.
SELECT f.id, f.status
FROM media_files f INDEXED BY media_files_unreadable_idx
WHERE f.library_id = sqlc.arg('library_id') AND f.probe_error IS NOT NULL AND f.extra_kind IS NULL
  AND (sqlc.narg('status') IS NULL OR f.status = sqlc.narg('status'))
  AND (sqlc.narg('match_status') IS NULL OR f.match_status = sqlc.narg('match_status'))
  AND (sqlc.narg(path_like) IS NULL OR f.path LIKE CAST(sqlc.narg(path_like) AS TEXT) OR f.path LIKE CAST(sqlc.narg(path_like_nfd) AS TEXT))
ORDER BY f.path;

-- name: ListFileRefsByIDs :many
-- What a person's limits read from some files: their path for the folder,
-- their height for the quality, their movie or first episode for the title.
SELECT f.id, f.path, f.height, f.movie_id,
    CAST(COALESCE((SELECT MIN(ef.episode_id) FROM episode_files ef WHERE ef.media_file_id = f.id), 0) AS INTEGER) AS episode_id
FROM media_files f
WHERE f.id IN (sqlc.slice(ids));

-- The path prefix replacements below are for a drive letter a Windows
-- service can't see, replaced by the \\computer\share path it stood for
-- (internal/library/drivemap.go). The prefix is compared without case, as
-- Windows does, and only at a folder boundary: old_prefix is the letter
-- ("Z:") or a folder, and what follows it is nothing or a backslash.

-- name: ReplaceFolderPathPrefix :execrows
UPDATE library_folders
SET path = CAST(sqlc.arg(new_prefix) AS TEXT) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)
WHERE lower(path) = lower(CAST(sqlc.arg(old_prefix) AS TEXT))
   OR lower(substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)) = lower(CAST(sqlc.arg(old_prefix) AS TEXT) || '\');

-- name: ReplaceLibraryPathPrefix :execrows
UPDATE libraries
SET path = CAST(sqlc.arg(new_prefix) AS TEXT) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)
WHERE lower(path) = lower(CAST(sqlc.arg(old_prefix) AS TEXT))
   OR lower(substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)) = lower(CAST(sqlc.arg(old_prefix) AS TEXT) || '\');

-- name: ReplaceFilePathPrefix :execrows
UPDATE media_files
SET path = CAST(sqlc.arg(new_prefix) AS TEXT) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)
WHERE lower(substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)) = lower(CAST(sqlc.arg(old_prefix) AS TEXT) || '\');

-- name: ReplaceRecordingPathPrefix :execrows
UPDATE live_tv_recordings
SET path = CAST(sqlc.arg(new_prefix) AS TEXT) || substr(path, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)
WHERE path IS NOT NULL
  AND lower(substr(path, 1, length(CAST(sqlc.arg(old_prefix) AS TEXT)) + 1)) = lower(CAST(sqlc.arg(old_prefix) AS TEXT) || '\');
