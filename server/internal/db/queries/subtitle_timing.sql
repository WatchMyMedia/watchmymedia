-- name: ListSubtitleTimings :many
-- A person's own timings and the shared ones for a file as it is now: rows
-- saved for another size of the file are left out. Each belongs to one
-- version of its track (base).
SELECT user_id, track_key, base, timing_ms FROM subtitle_timing
WHERE file_id = sqlc.arg(file_id) AND file_size = sqlc.arg(file_size)
    AND (user_id = sqlc.arg(user_id) OR user_id IS NULL);

-- name: DeleteSubtitleTiming :exec
-- A person's own timing for one version of a track, whatever size of the
-- file it was saved for.
DELETE FROM subtitle_timing WHERE file_id = ? AND track_key = ? AND base = ? AND user_id = ?;

-- name: DeleteSharedSubtitleTiming :exec
-- The timing saved for everyone for one version of a track.
DELETE FROM subtitle_timing WHERE file_id = ? AND track_key = ? AND base = ? AND user_id IS NULL;

-- name: HasSharedSubtitleTiming :one
-- Whether an admin timed a track of the file, as it is now, for everyone.
SELECT EXISTS (SELECT 1 FROM subtitle_timing WHERE file_id = ? AND track_key = ? AND file_size = ? AND user_id IS NULL);

-- name: DeleteSubtitleTrackTimings :exec
-- Everyone's timings for a track that is gone.
DELETE FROM subtitle_timing WHERE file_id = ? AND track_key = ?;

-- name: InsertSubtitleTiming :exec
-- user_id NULL saves it for everyone (never 0). Delete the version's row
-- first: there is one row a person and one shared row.
INSERT INTO subtitle_timing (user_id, file_id, track_key, base, timing_ms, file_size) VALUES (?, ?, ?, ?, ?, ?);
