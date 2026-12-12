-- AI features' switches, access, key records and use counts. No key is in
-- the database: ai_keys.key_ref names a file in the key store.

-- name: GetAISettings :one
SELECT * FROM ai_settings WHERE id = 1;

-- name: TurnAIOn :exec
UPDATE ai_settings SET enabled = 1, turned_on_at = ? WHERE id = 1;

-- name: TurnAIOff :exec
UPDATE ai_settings SET enabled = 0 WHERE id = 1;

-- name: SetAIOwnKeys :exec
UPDATE ai_settings SET own_keys = ? WHERE id = 1;

-- name: SetAILimit :exec
UPDATE ai_settings SET monthly_tokens = ?, share_percent = ? WHERE id = 1;

-- name: SetAILimitReached :exec
UPDATE ai_settings SET limit_reached_at = ? WHERE id = 1;

-- name: ListAIFeatureSwitches :many
SELECT feature, enabled FROM ai_feature_switches;

-- name: SetAIFeatureSwitch :exec
INSERT INTO ai_feature_switches (feature, enabled) VALUES (?, ?)
ON CONFLICT (feature) DO UPDATE SET enabled = excluded.enabled;

-- name: SetAIAccess :exec
INSERT INTO ai_access (user_id, access) VALUES (?, ?)
ON CONFLICT (user_id) DO UPDATE SET access = excluded.access;

-- name: ListAIUserSwitches :many
SELECT feature, enabled FROM ai_user_switches WHERE user_id = ?;

-- name: SetAIUserSwitch :exec
INSERT INTO ai_user_switches (user_id, feature, enabled) VALUES (?, ?, ?)
ON CONFLICT (user_id, feature) DO UPDATE SET enabled = excluded.enabled;

-- name: GetAIPerson :one
-- An account as the AI features see it: whether it is an admin's, whether
-- an admin has limited what it can watch, the access an admin set ('' for
-- none set) and whether it has a key of its own.
SELECT u.id, u.name, u.is_admin,
    CAST(EXISTS (SELECT 1 FROM user_limits l WHERE l.user_id = u.id) AS INTEGER) AS limited,
    CAST(COALESCE((SELECT a.access FROM ai_access a WHERE a.user_id = u.id), '') AS TEXT) AS access,
    CAST(EXISTS (SELECT 1 FROM ai_keys k WHERE k.user_id = u.id) AS INTEGER) AS own_key
FROM users u
WHERE u.id = ?;

-- name: ListAIPeople :many
SELECT u.id, u.name, u.is_admin,
    CAST(EXISTS (SELECT 1 FROM user_limits l WHERE l.user_id = u.id) AS INTEGER) AS limited,
    CAST(COALESCE((SELECT a.access FROM ai_access a WHERE a.user_id = u.id), '') AS TEXT) AS access,
    CAST(EXISTS (SELECT 1 FROM ai_keys k WHERE k.user_id = u.id) AS INTEGER) AS own_key
FROM users u
ORDER BY u.name COLLATE NOCASE;

-- name: GetAIAdminName :one
-- An admin to name in words such as "Ask Robin": the first made.
SELECT name FROM users WHERE is_admin = 1 ORDER BY id LIMIT 1;

-- name: GetAIServerKey :one
SELECT * FROM ai_keys WHERE whose = 'server';

-- name: GetAIUserKey :one
SELECT * FROM ai_keys WHERE user_id = ?;

-- name: InsertAIKey :one
INSERT INTO ai_keys (whose, user_id, key_ref, provider, model, model_name, pictures, forms, last4, address, added_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: DeleteAIServerKey :exec
DELETE FROM ai_keys WHERE whose = 'server';

-- name: DeleteAIUserKey :exec
DELETE FROM ai_keys WHERE user_id = ?;

-- name: SetAIKeyModel :exec
UPDATE ai_keys SET model = ?, model_name = ?, pictures = ?, forms = ? WHERE id = ?;

-- name: TouchAIKey :exec
UPDATE ai_keys SET last_used_at = ? WHERE id = ?;

-- name: SetAIKeyRefused :exec
-- Both '' when the key works again.
UPDATE ai_keys SET refused_at = ?, refusal = ? WHERE id = ?;

-- name: ListAIKeyRefs :many
SELECT key_ref FROM ai_keys;

-- name: CountAIOwnKeys :one
SELECT COUNT(*) FROM ai_keys WHERE whose = 'own';

-- name: InsertAICall :exec
INSERT INTO ai_calls (at, user_id, whose, feature, provider, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, outcome, duration_ms, run)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: SumAIServerTokens :one
-- Every token the server's key used in a month, the unit its limit counts.
SELECT CAST(COALESCE(SUM(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0) AS INTEGER) AS tokens
FROM ai_calls
WHERE whose = 'server' AND at >= sqlc.arg(since) AND at < sqlc.arg(until);

-- name: SumAIShareTokens :one
-- What one person used of the server's key in a month that counts against
-- their share: calls of their own, not the runs they started.
SELECT CAST(COALESCE(SUM(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0) AS INTEGER) AS tokens
FROM ai_calls
WHERE user_id = sqlc.arg(user_id) AND whose = 'server' AND run = '' AND at >= sqlc.arg(since) AND at < sqlc.arg(until);

-- name: ListAIShareTokens :many
-- SumAIShareTokens for everyone at once.
SELECT user_id, CAST(SUM(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens) AS INTEGER) AS tokens
FROM ai_calls
WHERE whose = 'server' AND run = '' AND user_id IS NOT NULL AND at >= sqlc.arg(since) AND at < sqlc.arg(until)
GROUP BY user_id;

-- name: ListAIOwnUse :many
-- One person's use of their own key in a month, by feature and model, for
-- them alone to see: the calls made, and for calls in runs the runs.
SELECT feature, provider, model, CAST(run <> '' AS INTEGER) AS in_run,
    COUNT(*) AS calls,
    COUNT(DISTINCT run) AS runs,
    CAST(SUM(input_tokens) AS INTEGER) AS input_tokens,
    CAST(SUM(output_tokens) AS INTEGER) AS output_tokens,
    CAST(SUM(cache_read_tokens) AS INTEGER) AS cache_read_tokens,
    CAST(SUM(cache_write_tokens) AS INTEGER) AS cache_write_tokens
FROM ai_calls
WHERE user_id = sqlc.arg(user_id) AND whose = 'own' AND at >= sqlc.arg(since) AND at < sqlc.arg(until)
GROUP BY feature, provider, model, in_run;

-- name: ListAIServerUse :many
-- The server key's use in a month, by person, feature and model. People on
-- their own keys are not in it.
SELECT user_id, feature, provider, model, CAST(run <> '' AS INTEGER) AS in_run,
    COUNT(*) AS calls,
    COUNT(DISTINCT run) AS runs,
    CAST(SUM(input_tokens) AS INTEGER) AS input_tokens,
    CAST(SUM(output_tokens) AS INTEGER) AS output_tokens,
    CAST(SUM(cache_read_tokens) AS INTEGER) AS cache_read_tokens,
    CAST(SUM(cache_write_tokens) AS INTEGER) AS cache_write_tokens
FROM ai_calls
WHERE whose = 'server' AND at >= sqlc.arg(since) AND at < sqlc.arg(until)
GROUP BY user_id, feature, provider, model, in_run;

-- name: DeleteAICallsBefore :exec
DELETE FROM ai_calls WHERE at < ?;
