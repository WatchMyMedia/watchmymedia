-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: CreateUser :one
-- features_seen_page and features_seen_strip are the server's version as
-- the account is made: nothing it had then is new to the account. Its
-- features_seen_setup_strip stays '': it has setup's steps still to see.
INSERT INTO users (id, name, password_hash, is_admin, features_seen_page, features_seen_strip)
VALUES ((SELECT last_id + 1 FROM account_sequence WHERE singleton = 1), ?, ?, ?, ?, ?) RETURNING *;

-- name: GetFeaturesSeen :one
SELECT features_seen_page, features_seen_strip, features_seen_setup_strip FROM users WHERE id = ?;

-- name: MarkFeaturesSeen :exec
-- Sets the version of what was seen: the page's, the strip's, the setup
-- strip's, or any of them together.
UPDATE users SET
    features_seen_page = CASE WHEN CAST(sqlc.arg(page) AS INTEGER) = 1 THEN CAST(sqlc.arg(version) AS TEXT) ELSE features_seen_page END,
    features_seen_strip = CASE WHEN CAST(sqlc.arg(strip) AS INTEGER) = 1 THEN CAST(sqlc.arg(version) AS TEXT) ELSE features_seen_strip END,
    features_seen_setup_strip = CASE WHEN CAST(sqlc.arg(setup_strip) AS INTEGER) = 1 THEN CAST(sqlc.arg(version) AS TEXT) ELSE features_seen_setup_strip END
WHERE id = sqlc.arg(id);

-- name: CountLanguageFollowers :one
-- The accounts, and those of them with no language list of their own,
-- audio or subtitles, who play with the household's. A list kept empty,
-- or one that can't be read, is none, as the playback preferences read it.
-- One look in user_preferences' key for each account.
SELECT CAST(COUNT(*) AS INTEGER) AS people,
    CAST(COALESCE(SUM(CASE WHEN EXISTS (
        SELECT 1 FROM user_preferences p
        WHERE p.user_id = users.id
          AND p.key IN ('audio.languages', 'subtitles.languages')
          AND json_valid(p.value) AND json_type(p.value) = 'array' AND json_array_length(p.value) > 0
    ) THEN 0 ELSE 1 END), 0) AS INTEGER) AS on_household
FROM users;

-- name: ListSignInAddressesSince :many
-- The addresses sign-ins used since a time, for whether anyone reached the
-- server from outside: sessions are few, so the table is read whole.
SELECT DISTINCT last_ip FROM sessions WHERE last_seen_at >= ? AND last_ip != '';

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserByName :one
SELECT * FROM users WHERE name = ?;

-- name: ListUsers :many
SELECT * FROM users ORDER BY name COLLATE NOCASE;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = ?;

-- name: UpdateUserPassword :exec
UPDATE users SET password_hash = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, public_id, user_id, user_agent, expires_at, kind, device_key, name, product, platform, version, last_ip, model, for_approval)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetSession :one
SELECT s.token_hash, s.public_id, s.user_id, s.kind, s.last_seen_at, s.last_ip, s.expires_at, u.name, u.is_admin, s.for_approval
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = ? AND s.expires_at > ?;

-- name: TouchSession :exec
-- A sign-in for an approval keeps its expiry: use never lengthens it.
UPDATE sessions SET last_seen_at = ?, expires_at = CASE WHEN for_approval = '' THEN ? ELSE expires_at END, last_ip = ? WHERE token_hash = ?;

-- name: DeleteApprovalSessions :many
-- The sign-ins made to approve request ID for_approval, whose request
-- ended.
DELETE FROM sessions WHERE for_approval = ? AND for_approval != '' RETURNING public_id, user_id;

-- name: DeleteEveryApprovalSession :many
-- Every sign-in made for an approval, as the server starts: the requests
-- they were for were kept in memory.
DELETE FROM sessions WHERE for_approval != '' RETURNING public_id, user_id;

-- name: ListSessions :many
SELECT s.token_hash, s.public_id, s.user_id, s.user_agent, s.created_at, s.last_seen_at, s.expires_at,
       s.kind, s.device_key, s.name, s.product, s.platform, s.version, s.last_ip, s.model, u.name AS user_name
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.expires_at > ?
ORDER BY s.last_seen_at DESC;

-- name: ListUserSessions :many
SELECT s.token_hash, s.public_id, s.user_id, s.user_agent, s.created_at, s.last_seen_at, s.expires_at,
       s.kind, s.device_key, s.name, s.product, s.platform, s.version, s.last_ip, s.model, u.name AS user_name
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.user_id = ? AND s.expires_at > ?
ORDER BY s.last_seen_at DESC;

-- name: GetSessionOwner :one
SELECT user_id FROM sessions WHERE public_id = ?;

-- name: DeleteSessionByPublicID :exec
DELETE FROM sessions WHERE public_id = ?;

-- name: DeleteUserSessionsExcept :exec
DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = ?;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = ?;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= ?;

-- name: SetUserRecordHistory :exec
UPDATE users SET record_history = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?;

-- name: SetUserSeerrUser :exec
UPDATE users SET seerr_user_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?;

-- name: GetActiveSessionByID :one
SELECT s.public_id, s.user_id, u.name, u.is_admin
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.public_id = ? AND s.expires_at > ?;
