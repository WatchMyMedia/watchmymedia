-- +goose Up
-- Passkeys: one more way for a person to sign in, beside their password.
-- A passkey belongs to the site name (rp_id) it was made at, the host of
-- the address in the browser, and works there only. origin is that
-- address, scheme and port included, as the browser reported it.
-- credential_id and public_key are what the authenticator gave; nothing
-- here can sign in by itself. sign_count is the authenticator's counter
-- (synced passkeys keep it at 0). backup_eligible and backup_state say
-- whether the passkey is synced by a password manager; user_verified,
-- whether it asked for a fingerprint, face or PIN when it was made.
CREATE TABLE passkeys (
    id               INTEGER PRIMARY KEY,
    public_id        TEXT NOT NULL UNIQUE,
    user_id          INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id    BLOB NOT NULL UNIQUE,
    public_key       BLOB NOT NULL,
    rp_id            TEXT NOT NULL,
    origin           TEXT NOT NULL,
    attestation_type TEXT NOT NULL DEFAULT '',
    transports       TEXT NOT NULL DEFAULT '',
    aaguid           BLOB,
    sign_count       INTEGER NOT NULL DEFAULT 0,
    backup_eligible  INTEGER NOT NULL DEFAULT 0,
    backup_state     INTEGER NOT NULL DEFAULT 0,
    user_verified    INTEGER NOT NULL DEFAULT 0,
    name             TEXT NOT NULL,
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_used_at     TEXT
);
-- A person's passkeys, and whether a site has any.
CREATE INDEX passkeys_user_idx ON passkeys (user_id, rp_id);
CREATE INDEX passkeys_rp_idx ON passkeys (rp_id);

-- The random id an authenticator keeps for a person's account (the user
-- handle). Made the first time they add a passkey, never their name or
-- number. A table of its own, so the users table's columns stay as they are.
CREATE TABLE passkey_handles (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    handle  BLOB NOT NULL UNIQUE
);

-- +goose Down
DROP TABLE passkey_handles;
DROP TABLE passkeys;
