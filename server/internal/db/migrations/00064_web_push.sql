-- +goose Up
-- Web Push: the browsers a person has turned new-episode notifications on
-- in. The server sends to each itself, through the push service of the
-- browser's maker, with a key pair of its own (settings push.vapid_key); no
-- service of ours is in between. A row existing is the switch: it is made
-- when the person turns notifications on in a browser and removed when they
-- turn them off, when that browser's sign-in ends (session_hash, so a
-- browser signed out, or whose sign-in ran out, stops getting the person's
-- notices), or when the push service says the subscription has gone (404
-- or 410). endpoint is the push service's https address for the browser,
-- one row a browser, and a capability that is never logged; p256dh and
-- auth are the keys its messages are encrypted to. after_arrival is the
-- last episode arrival the browser was told about or passed over, as a
-- device's cursor into the new-episodes feed is. last_used_at is the last
-- push the push service took.
CREATE TABLE push_subscriptions (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    public_id     TEXT NOT NULL UNIQUE,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_hash  TEXT NOT NULL REFERENCES sessions(token_hash) ON DELETE CASCADE,
    endpoint      TEXT NOT NULL UNIQUE,
    p256dh        TEXT NOT NULL,
    auth          TEXT NOT NULL,
    label         TEXT NOT NULL,
    after_arrival INTEGER NOT NULL,
    created_at    TEXT NOT NULL,
    last_used_at  TEXT
);
CREATE INDEX push_subscriptions_user_idx ON push_subscriptions (user_id);
-- Ending a sign-in finds its subscription by this, rather than reading them
-- all.
CREATE INDEX push_subscriptions_session_idx ON push_subscriptions (session_hash);

-- +goose Down
DROP TABLE push_subscriptions;
