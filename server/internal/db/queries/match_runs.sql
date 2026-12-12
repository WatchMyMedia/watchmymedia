-- Find matches: runs and their proposals (internal/matching).

-- name: InsertMatchRun :one
INSERT INTO match_runs (library_id, scope, state, started_at, user_id, user_name, key_json, files, group_count)
VALUES (?, ?, 'running', ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetMatchRun :one
SELECT * FROM match_runs WHERE id = ?;

-- name: LatestMatchRun :one
SELECT * FROM match_runs WHERE library_id = ? ORDER BY id DESC LIMIT 1;

-- name: ListMatchRunsByIDs :many
SELECT * FROM match_runs WHERE id IN (sqlc.slice(ids));

-- name: SetMatchRunProgress :exec
UPDATE match_runs SET groups_done = ?, current_group = ?, tokens = ?, cost_usd = ? WHERE id = ?;

-- name: FinishMatchRun :exec
UPDATE match_runs SET state = ?, finished_at = ?, failure = ?, current_group = NULL WHERE id = ?;

-- name: StopMatchRun :execrows
UPDATE match_runs SET state = 'stopping' WHERE id = ? AND state = 'running';

-- name: StopLeftMatchRuns :execrows
-- Runs the last start of the server left running: their proposals stay.
UPDATE match_runs SET state = 'stopped', finished_at = ?, current_group = NULL WHERE state IN ('running', 'stopping');

-- name: DiscardMatchRun :exec
UPDATE match_runs SET discarded = 1 WHERE id = ?;

-- name: SetMatchRunApplied :exec
UPDATE match_runs SET applied_at = ?, applied_by = ? WHERE id = ?;

-- name: SetMatchRunUndone :exec
UPDATE match_runs SET undone_at = ? WHERE id = ?;

-- name: InsertMatchProposal :one
INSERT INTO match_proposals (run_id, position, verdict, body) VALUES (?, ?, ?, ?)
RETURNING *;

-- name: ListMatchProposals :many
SELECT * FROM match_proposals WHERE run_id = ? ORDER BY position, id;

-- name: GetMatchProposal :one
SELECT * FROM match_proposals WHERE id = ?;

-- name: SetMatchProposalState :exec
UPDATE match_proposals SET state = ?, change_id = ? WHERE id = ?;

-- name: DismissOpenProposals :exec
UPDATE match_proposals SET state = 'dismissed' WHERE run_id = ? AND state = 'open';

-- name: CountLibraryUnmatched :one
-- What the Unmatched page counts: files waiting for or without a match,
-- not ignored.
SELECT COUNT(*) FROM media_files INDEXED BY media_files_match_idx
WHERE library_id = ? AND match_status IN ('pending', 'unmatched', 'failed') AND extra_kind IS NULL AND status = 'present'
  AND match_ignored = 0;

-- name: ListFindMatchFiles :many
-- The files Find matches works through for a library's unmatched files:
-- present, unmatched or failed, not ignored, and not left so by a person.
SELECT * FROM media_files INDEXED BY media_files_match_idx
WHERE library_id = ? AND match_status IN ('unmatched', 'failed') AND extra_kind IS NULL AND status = 'present'
  AND match_ignored = 0 AND match_locked = 0
ORDER BY path;

-- name: ListFindMatchHeldIDs :many
-- The unmatched files Find matches leaves out because an admin's own choice
-- holds them: present, unmatched or failed, not ignored, and locked so, as
-- an undone match leaves a file.
SELECT id FROM media_files INDEXED BY media_files_match_idx
WHERE library_id = ? AND match_status IN ('unmatched', 'failed') AND extra_kind IS NULL AND status = 'present'
  AND match_ignored = 0 AND match_locked = 1
ORDER BY id;

-- name: ListFilesInFolder :many
-- A library's present files under a folder, from lo up to hi (library.Range),
-- through the path index.
SELECT * FROM media_files
WHERE path >= sqlc.arg(lo) AND path < sqlc.arg(hi) AND +library_id = sqlc.arg(library_id) AND +status = 'present' AND extra_kind IS NULL
ORDER BY path
LIMIT 2000;

-- name: CountMarksInBatches :one
-- People and files whose watched marks moved in some decisions.
SELECT CAST(COUNT(DISTINCT m.user_id) AS INTEGER) AS people, CAST(COUNT(DISTINCT m.media_file_id) AS INTEGER) AS files
FROM match_changes c INDEXED BY match_changes_batch_idx
CROSS JOIN match_change_marks m ON m.change_id = c.id
WHERE c.batch IN (sqlc.slice(batches));

-- name: CountOtherMovieFiles :one
-- Present files on a library's movie other than ids, for whether a
-- proposal's movie already has a file.
SELECT COUNT(*) FROM movies m
CROSS JOIN media_files f ON f.movie_id = m.id
WHERE m.library_id = sqlc.arg(library_id) AND m.tmdb_id = sqlc.arg(tmdb_id) AND f.status = 'present' AND f.extra_kind IS NULL
  AND f.id NOT IN (sqlc.slice(ids));

-- name: ListMatchRunsForLibrary :many
SELECT * FROM match_runs WHERE library_id = ? ORDER BY id;
