-- name: ListSubtitleCorrections :many
-- The corrections a file's tracks are served with now: of the video as it
-- is, unless an admin chose the subtitle as it came. The caller compares the
-- subtitle's own size and time.
SELECT k.* FROM subtitle_checks c
JOIN subtitle_corrections k ON k.file_id = c.file_id AND k.track_key = c.track_key AND k.base = c.base
WHERE c.file_id = sqlc.arg(file_id) AND c.file_size = sqlc.arg(file_size) AND c.use_original = 0;

-- name: GetSubtitleCorrection :one
SELECT * FROM subtitle_corrections WHERE file_id = ? AND track_key = ? AND base = ?;

-- name: LastSubtitleCorrection :one
-- The number of a track's newest correction, 0 for none.
SELECT CAST(COALESCE(MAX(base), 0) AS INTEGER) AS base FROM subtitle_corrections WHERE file_id = ? AND track_key = ?;

-- name: InsertSubtitleCorrection :exec
INSERT INTO subtitle_corrections (file_id, track_key, base, speed, shift_ms, subtitle_size, subtitle_mtime) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetSubtitleCheck :one
SELECT * FROM subtitle_checks WHERE file_id = ? AND track_key = ?;

-- name: SaveSubtitleCheck :exec
INSERT INTO subtitle_checks (file_id, track_key, file_size, subtitle_size, subtitle_mtime, method, answer, reference, tried, base, use_original)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (file_id, track_key) DO UPDATE SET file_size = excluded.file_size, subtitle_size = excluded.subtitle_size,
    subtitle_mtime = excluded.subtitle_mtime, method = excluded.method, answer = excluded.answer, reference = excluded.reference,
    tried = excluded.tried, base = excluded.base, use_original = excluded.use_original, checked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now');

-- name: SetSubtitleOriginal :exec
-- An admin's choice between a track as it came (1) and corrected (0).
UPDATE subtitle_checks SET use_original = ? WHERE file_id = ? AND track_key = ?;

-- name: DeleteSubtitleCheck :exec
DELETE FROM subtitle_checks WHERE file_id = ? AND track_key = ?;

-- name: DeleteSubtitleCorrections :exec
DELETE FROM subtitle_corrections WHERE file_id = ? AND track_key = ?;
