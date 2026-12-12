-- A play's own log lines and its explanation (internal/playlog).

-- name: StartPlayLog :one
INSERT INTO play_log_plays (play, started_at) VALUES (?, ?)
ON CONFLICT (play) DO UPDATE SET play = excluded.play
RETURNING *;

-- name: AddPlayLogLine :exec
INSERT INTO play_log_lines (play, n, at, level, area, line, data) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: SetPlayLogCount :exec
UPDATE play_log_plays SET next_n = ?, kept = ? WHERE play = ?;

-- name: FirstPlayLogLineAfter :one
-- Over the lines a play keeps, the oldest after its first ones goes.
SELECT CAST(COALESCE(MIN(n), 0) AS INTEGER) FROM play_log_lines WHERE play = ? AND n > ?;

-- name: DeletePlayLogLine :exec
DELETE FROM play_log_lines WHERE play = ? AND n = ?;

-- name: ListPlayLog :many
SELECT * FROM play_log_lines WHERE play = ? ORDER BY n;

-- name: PruneOrphanPlayLogs :execrows
-- Lines of a play that never reached Activity, once old.
DELETE FROM play_log_plays
WHERE play_log_plays.started_at < ? AND NOT EXISTS (SELECT 1 FROM plays WHERE plays.public_id = play_log_plays.play);

-- name: GetPlayForLog :one
-- A play's record as Explain this play reads it, with its device and file.
SELECT p.id, p.public_id, p.user_name, p.item_type, p.state, p.started_at, p.stopped_at, p.played_ms, p.paused_ms, p.buffering_ms,
    p.start_position_ms, p.end_position_ms, p.max_position_ms, p.duration_ms, p.completed, p.end_reason, p.mode, p.reasons,
    p.source, p.stream, p.encoder, p.quality, p.bytes_sent, p.network, p.auto,
    CAST(COALESCE(d.product, '') AS TEXT) AS device_product, CAST(COALESCE(d.platform, '') AS TEXT) AS device_platform,
    CAST(COALESCE(d.name, '') AS TEXT) AS device_name,
    CAST(COALESCE(f.path, '') AS TEXT) AS file_path, f.probe AS file_probe, f.container AS file_container
FROM plays p
LEFT JOIN devices d ON d.id = p.device_id
LEFT JOIN media_files f ON f.id = p.media_file_id
WHERE p.id = ?;

-- name: GetPlayExplanation :one
SELECT * FROM play_explanations WHERE play_id = ?;

-- name: PutPlayExplanation :exec
INSERT INTO play_explanations (play_id, body, made_at) VALUES (?, ?, ?)
ON CONFLICT (play_id) DO NOTHING;
