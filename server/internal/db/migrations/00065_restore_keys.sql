-- +goose Up
-- Restore keys: a key the Android app keeps in the phone's backups, so that
-- a new phone the person moves to signs in again without their password.
-- Not a passkey: never listed, counted or used as one. The app makes one
-- key for its install and enrols it with each server; here a key belongs
-- to one person. public_key is the key as SubjectPublicKeyInfo (DER) and
-- algorithm its COSE number; nothing here signs in by itself. origin is
-- the app's origin as the key's replies gave it at enrolment
-- (android:apk-key-hash: and its signing certificate's hash) and rp_id the
-- label this server named then: every sign-in must give both again.
-- sign_count is the key's counter, 0 for a key that keeps none.
CREATE TABLE restore_keys (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id BLOB NOT NULL UNIQUE,
    public_key    BLOB NOT NULL,
    algorithm     INTEGER NOT NULL,
    origin        TEXT NOT NULL,
    rp_id         TEXT NOT NULL,
    sign_count    INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_used_at  TEXT
);
CREATE INDEX restore_keys_user_idx ON restore_keys (user_id);

-- The device sign-ins that have held a key: the one that enrolled it and
-- each one it signed in. Any phone among them may still hold the key, so
-- the key ends with any of them: signing one out, revoking it, its running
-- out, a password reset or the account's deletion removes its row here, and
-- the trigger then deletes the key (and so its other rows).
CREATE TABLE restore_key_sessions (
    key_id       INTEGER NOT NULL REFERENCES restore_keys(id) ON DELETE CASCADE,
    session_hash TEXT NOT NULL REFERENCES sessions(token_hash) ON DELETE CASCADE,
    PRIMARY KEY (key_id, session_hash)
) WITHOUT ROWID;
CREATE INDEX restore_key_sessions_session_idx ON restore_key_sessions (session_hash);

-- +goose StatementBegin
CREATE TRIGGER restore_key_sessions_end AFTER DELETE ON restore_key_sessions
BEGIN
    DELETE FROM restore_keys WHERE id = OLD.key_id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER restore_key_sessions_end;
DROP TABLE restore_key_sessions;
DROP TABLE restore_keys;
