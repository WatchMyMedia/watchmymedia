-- Restore keys (00065_restore_keys.sql).

-- name: GetRestoreKeyByCredential :one
SELECT * FROM restore_keys WHERE credential_id = ?;

-- A key signs in only while a sign-in that held it is live: one whose
-- sign-ins all ran out signs in no one, though the hourly sweep of
-- expired sign-ins, which deletes it, hasn't come yet.
-- name: GetLiveRestoreKey :one
SELECT * FROM restore_keys
WHERE credential_id = sqlc.arg(credential_id) AND EXISTS (
    SELECT 1 FROM restore_key_sessions rks
    CROSS JOIN sessions s ON s.token_hash = rks.session_hash
    WHERE rks.key_id = restore_keys.id AND s.expires_at > sqlc.arg(now)
);

-- name: CreateRestoreKey :one
INSERT INTO restore_keys (user_id, credential_id, public_key, algorithm, origin, rp_id, sign_count)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: LinkRestoreKeySession :exec
INSERT OR IGNORE INTO restore_key_sessions (key_id, session_hash) VALUES (?, ?);

-- A sign-in that enrols a new key no longer holds the one it had: the
-- app made the new one in its place.
-- name: DeleteOtherRestoreKeysOfSession :exec
DELETE FROM restore_keys
WHERE id IN (SELECT key_id FROM restore_key_sessions WHERE session_hash = sqlc.arg(session_hash))
  AND credential_id <> sqlc.arg(credential_id);

-- name: TouchRestoreKey :exec
UPDATE restore_keys
SET sign_count = ?, last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = ?;

-- The person's sign-ins that hold a key, for their list of devices.
-- name: ListUserRestoreKeySessions :many
SELECT rks.session_hash FROM restore_keys k
CROSS JOIN restore_key_sessions rks ON rks.key_id = k.id
WHERE k.user_id = ?;

-- name: ListRestoreKeySessions :many
SELECT session_hash FROM restore_key_sessions;

-- Removes the key a sign-in holds, from the list of devices.
-- name: DeleteRestoreKeyOfSession :execrows
DELETE FROM restore_keys
WHERE id IN (
    SELECT rks.key_id FROM sessions s
    CROSS JOIN restore_key_sessions rks ON rks.session_hash = s.token_hash
    WHERE s.public_id = ?
);
