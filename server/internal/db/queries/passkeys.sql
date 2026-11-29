-- name: CreatePasskey :exec
INSERT INTO passkeys (public_id, user_id, credential_id, public_key, rp_id, origin, attestation_type, transports,
                      aaguid, sign_count, backup_eligible, backup_state, user_verified, name)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListUserPasskeys :many
SELECT * FROM passkeys WHERE user_id = ? ORDER BY created_at, id;

-- name: ListUserPasskeysForSite :many
SELECT * FROM passkeys WHERE user_id = ? AND rp_id = ? ORDER BY created_at, id;

-- name: CountUserPasskeys :one
SELECT COUNT(*) FROM passkeys WHERE user_id = ?;

-- name: CountUserPasskeysForSite :one
-- How many of a person's passkeys work at a site, for auth status: read
-- from passkeys_user_idx alone, without the rows.
SELECT COUNT(*) FROM passkeys WHERE user_id = ? AND rp_id = ?;

-- name: CountPasskeysByUser :many
SELECT user_id, COUNT(*) AS passkeys FROM passkeys GROUP BY user_id;

-- name: SiteHasPasskeys :one
SELECT EXISTS (SELECT 1 FROM passkeys WHERE rp_id = ?) AS has;

-- name: GetPasskeyByCredential :one
SELECT * FROM passkeys WHERE credential_id = ?;

-- name: TouchPasskey :exec
UPDATE passkeys SET sign_count = ?, backup_state = ?, last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?;

-- name: RenamePasskey :execrows
UPDATE passkeys SET name = ? WHERE public_id = ? AND user_id = ?;

-- name: GetUserPasskey :one
SELECT * FROM passkeys WHERE public_id = ? AND user_id = ?;

-- name: DeletePasskey :execrows
DELETE FROM passkeys WHERE public_id = ? AND user_id = ?;

-- name: DeleteUserPasskeys :execrows
DELETE FROM passkeys WHERE user_id = ?;

-- name: CreatePasskeyHandle :exec
INSERT INTO passkey_handles (user_id, handle) VALUES (?, ?) ON CONFLICT (user_id) DO NOTHING;

-- name: GetPasskeyHandle :one
SELECT handle FROM passkey_handles WHERE user_id = ?;
