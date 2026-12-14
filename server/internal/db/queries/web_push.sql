-- name: DeletePushSubscriptionByEndpoint :exec
-- A browser subscribing again, or another person signed in to it
-- subscribing, replaces the row its address had.
DELETE FROM push_subscriptions WHERE endpoint = ?;

-- name: CountPushSubscriptions :one
SELECT COUNT(*) FROM push_subscriptions WHERE user_id = ?;

-- name: InsertPushSubscription :one
INSERT INTO push_subscriptions (public_id, user_id, session_hash, endpoint, p256dh, auth, label, after_arrival, created_at)
VALUES (sqlc.arg(public_id), sqlc.arg(user_id), sqlc.arg(session_hash), sqlc.arg(endpoint), sqlc.arg(p256dh), sqlc.arg(auth),
    sqlc.arg(label), sqlc.arg(after_arrival), sqlc.arg(created_at))
RETURNING *;

-- name: ListPushSubscriptions :many
-- A person's browsers, newest first.
SELECT * FROM push_subscriptions WHERE user_id = ? ORDER BY id DESC;

-- name: DeletePushSubscription :execrows
DELETE FROM push_subscriptions WHERE user_id = ? AND public_id = ?;

-- name: DeletePushSubscriptionByID :exec
DELETE FROM push_subscriptions WHERE id = ?;

-- name: ListPushSubscribers :many
-- Every browser to check for new episodes, a person's together: those
-- whose sign-in has not run out (one that has is deleted with its session
-- later), with whether the person is an admin, whom limits never apply to.
SELECT p.id, p.user_id, p.endpoint, p.p256dh, p.auth, p.after_arrival, u.is_admin
FROM push_subscriptions p
CROSS JOIN sessions s ON s.token_hash = p.session_hash
CROSS JOIN users u ON u.id = p.user_id
WHERE s.expires_at > sqlc.arg(now)
ORDER BY p.user_id, p.id;

-- name: AdvancePushSubscription :exec
-- Where the browser's next check starts, and when the push service last
-- took a push for it (unchanged when used_at is NULL).
UPDATE push_subscriptions SET after_arrival = sqlc.arg(after_arrival),
    last_used_at = COALESCE(sqlc.narg(used_at), last_used_at)
WHERE id = sqlc.arg(id);
