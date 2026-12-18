-- +goose Up
-- Keys other machines on the local network join this server with, to
-- convert its plays (workers). A key is 32 random bytes, shown once when it
-- is made; only its SHA-256 is kept, which is all a random key needs. A
-- revoked key stays listed with when it was revoked, and joins nothing. The
-- key in the server's configuration (WATCHMYMEDIA_WORKERS_KEY) is not here.
CREATE TABLE worker_keys (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    hash         BLOB NOT NULL UNIQUE,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_used_at TEXT,
    revoked_at   TEXT
);

-- The workers that joined, by the name each goes by, so that a machine
-- taking another's place under its name (a replaced pod) keeps what the
-- admin set for it: paused, its own limit of plays (NULL: what its speed
-- gives), and whether it may convert without a GPU. key_id is the key it
-- last joined with (NULL: the configuration's), capabilities what its tests
-- found, as it sent them. Who is connected and converting now is kept in
-- memory; a worker not seen for a week is forgotten.
CREATE TABLE workers (
    name           TEXT PRIMARY KEY,
    key_id         INTEGER REFERENCES worker_keys(id) ON DELETE SET NULL,
    first_seen     TEXT NOT NULL,
    last_seen      TEXT NOT NULL,
    version        TEXT NOT NULL DEFAULT '',
    capabilities   TEXT NOT NULL DEFAULT '',
    paused         INTEGER NOT NULL DEFAULT 0,
    max_plays      INTEGER,
    allow_software INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;

-- +goose Down
DROP TABLE workers;
DROP TABLE worker_keys;
