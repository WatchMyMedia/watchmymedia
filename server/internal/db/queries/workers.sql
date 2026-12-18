-- Workers, the machines converting this server's plays, and the keys they
-- join with (00066_workers.sql).

-- name: CreateWorkerKey :one
INSERT INTO worker_keys (name, hash) VALUES (?, ?)
RETURNING *;

-- name: ListWorkerKeys :many
SELECT * FROM worker_keys ORDER BY id;

-- The keys that still let a worker join, which the server keeps in memory.
-- name: ListLiveWorkerKeys :many
SELECT id, hash FROM worker_keys WHERE revoked_at IS NULL ORDER BY id;

-- name: TouchWorkerKey :exec
UPDATE worker_keys SET last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?;

-- name: RevokeWorkerKey :execrows
UPDATE worker_keys SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND revoked_at IS NULL;

-- A worker joined: its record is made the first time, and what it sent
-- replaces what it sent before; the admin's settings for it stay.
-- name: RecordWorkerJoin :one
INSERT INTO workers (name, key_id, first_seen, last_seen, version, capabilities)
VALUES (sqlc.arg(name), sqlc.narg(key_id), sqlc.arg(now), sqlc.arg(now), sqlc.arg(version), sqlc.arg(capabilities))
ON CONFLICT (name) DO UPDATE SET key_id = excluded.key_id, last_seen = excluded.last_seen,
    version = excluded.version, capabilities = excluded.capabilities
RETURNING *;

-- name: SeenWorker :exec
UPDATE workers SET last_seen = ? WHERE name = ?;

-- name: SetWorkerCapabilities :exec
UPDATE workers SET capabilities = ?, last_seen = ? WHERE name = ?;

-- name: GetWorker :one
SELECT * FROM workers WHERE name = ?;

-- name: ListWorkers :many
SELECT * FROM workers ORDER BY name;

-- name: SetWorkerPaused :execrows
UPDATE workers SET paused = ? WHERE name = ?;

-- name: SetWorkerMaxPlays :execrows
UPDATE workers SET max_plays = ? WHERE name = ?;

-- name: SetWorkerAllowSoftware :execrows
UPDATE workers SET allow_software = ? WHERE name = ?;

-- name: DeleteWorker :execrows
DELETE FROM workers WHERE name = ?;

-- Workers not seen since a week ago leave the list. A joined worker's
-- last_seen is written again while it stays (workers.seenEvery).
-- name: DeleteWorkersSeenBefore :execrows
DELETE FROM workers WHERE last_seen < ?;
