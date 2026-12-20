-- Workers, the machines converting this server's plays, and the keys they
-- join with (00067_workers.sql).

-- A key for start-up files, kept as the public key of the key pair it
-- stands for: hash is the public key's SHA-256 (00068).
-- name: CreateWorkerKey :one
INSERT INTO worker_keys (name, hash, public_key, shared_id) VALUES (?, ?, ?, ?)
RETURNING *;

-- Binds a key made before to its public key, replacing the key's SHA-256
-- with the public key's. The first bind wins: once bound, or revoked, the
-- key binds nothing more. The keys written are returned, so the server
-- keeps them in memory without reading the keys again.
-- name: BindWorkerKey :many
UPDATE worker_keys SET public_key = ?, hash = ?, shared_id = ?
WHERE id = ? AND machine IS NULL AND public_key IS NULL AND revoked_at IS NULL
RETURNING *;

-- A key of a machine's own, its public key, kept when an admin approved
-- it (00068_worker_machine_keys.sql).
-- name: CreateMachineKey :one
INSERT INTO worker_keys (name, hash, machine, public_key, machine_id) VALUES (?, ?, ?, ?, ?)
RETURNING *;

-- Revoking and renaming return the keys written, as binding does.
-- name: RevokeMachineKeys :many
UPDATE worker_keys SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE machine = ? AND revoked_at IS NULL
RETURNING *;

-- name: RenameMachineKeys :many
UPDATE worker_keys SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name)
RETURNING *;

-- Every key, revoked ones too: the server keeps in memory the hashes of
-- those that still let a worker join, and whether any was ever made.
-- name: ListWorkerKeys :many
SELECT * FROM worker_keys ORDER BY id;

-- name: TouchWorkerKey :exec
UPDATE worker_keys SET last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?;

-- name: RevokeWorkerKey :many
UPDATE worker_keys SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND revoked_at IS NULL
RETURNING *;

-- A worker joined: its record is made the first time, and what it sent
-- replaces what it sent before; the admin's settings for it stay.
-- name: RecordWorkerJoin :one
INSERT INTO workers (name, key_id, first_seen, last_seen, version, capabilities, install, system, machine_id)
VALUES (sqlc.arg(name), sqlc.narg(key_id), sqlc.arg(now), sqlc.arg(now), sqlc.arg(version), sqlc.arg(capabilities), sqlc.arg(install), sqlc.arg(system), sqlc.arg(machine_id))
ON CONFLICT (name) DO UPDATE SET key_id = excluded.key_id, last_seen = excluded.last_seen,
    version = excluded.version, capabilities = excluded.capabilities, install = excluded.install, system = excluded.system,
    machine_id = excluded.machine_id
RETURNING *;

-- A machine an admin approved, before it joins: listed with its key, and
-- what it said when it asked. A record of the name it takes over keeps
-- what the admin set for it.
-- name: RecordWorkerApproved :one
INSERT INTO workers (name, key_id, first_seen, last_seen, version, install, system, machine_id, approved_by, approved_at)
VALUES (sqlc.arg(name), sqlc.arg(key_id), sqlc.arg(now), sqlc.arg(now), sqlc.arg(version), sqlc.arg(install), sqlc.arg(system), sqlc.arg(machine_id),
    sqlc.arg(approved_by), sqlc.arg(now))
ON CONFLICT (name) DO UPDATE SET key_id = excluded.key_id, last_seen = excluded.last_seen,
    version = excluded.version, install = excluded.install, system = excluded.system, machine_id = excluded.machine_id,
    approved_by = excluded.approved_by, approved_at = excluded.approved_at
RETURNING *;

-- name: RenameWorker :execrows
UPDATE workers SET name = sqlc.arg(new_name) WHERE name = sqlc.arg(old_name);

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
-- last_seen is written again while it stays (workers.seenEvery). One with
-- a key of its own that still joins stays, as a machine away for a while
-- comes back with it, until an admin removes it.
-- name: DeleteWorkersSeenBefore :execrows
DELETE FROM workers WHERE last_seen < ?
    AND NOT EXISTS (SELECT 1 FROM worker_keys k WHERE k.machine = workers.name AND k.revoked_at IS NULL);
