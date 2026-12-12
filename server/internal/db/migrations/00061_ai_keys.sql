-- +goose Up
-- AI features: the switches, each person's access, the keys' records and the
-- count of what each call used. Everything is off until an admin turns AI on
-- (ai_settings.enabled), and nothing here is read by a play.
--
-- No key is in the database. A key is a file in the key store under the data
-- folder, which backups leave out; ai_keys holds its opaque reference, where
-- it is from, its model and its last four characters, which is all that is
-- ever shown of it again. A backup's copy of the database drops these rows,
-- since it holds no key for them to refer to.
CREATE TABLE ai_settings (
    id               INTEGER PRIMARY KEY CHECK (id = 1),
    enabled          INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    turned_on_at     TEXT NOT NULL DEFAULT '',
    -- People may add keys of their own. Off, their keys stay stored, unused.
    own_keys         INTEGER NOT NULL DEFAULT 1 CHECK (own_keys IN (0, 1)),
    -- The server key's limit for a calendar month, in tokens (0 is none),
    -- and the most one person may use of it, as a percentage.
    monthly_tokens   INTEGER NOT NULL DEFAULT 5000000 CHECK (monthly_tokens >= 0),
    share_percent    INTEGER NOT NULL DEFAULT 20 CHECK (share_percent BETWEEN 1 AND 100),
    -- When a call last took the month's use to the limit.
    limit_reached_at TEXT NOT NULL DEFAULT ''
);
INSERT INTO ai_settings (id) VALUES (1);

-- A feature's switch for the whole server. A feature with no row is on.
CREATE TABLE ai_feature_switches (
    feature TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1))
) WITHOUT ROWID;

-- What an admin allows a person: none, their own key only, or the server's
-- key too. A person with no row has what their account starts with: admins
-- the server's key, accounts with limits nothing, everyone else their own.
CREATE TABLE ai_access (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    access  TEXT NOT NULL CHECK (access IN ('none', 'own', 'server'))
);

-- A person's own switch for a feature. With no row a feature is on, except
-- Tonight, which each person turns on for themselves.
CREATE TABLE ai_user_switches (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    feature TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    PRIMARY KEY (user_id, feature)
) WITHOUT ROWID;

-- A saved key's record: the server's (user_id NULL, at most one) or a
-- person's own (one each). Deleting an account deletes its record; the key's
-- file is removed first by the server, and swept if that was missed.
CREATE TABLE ai_keys (
    id           INTEGER PRIMARY KEY,
    whose        TEXT NOT NULL CHECK (whose IN ('own', 'server')),
    user_id      INTEGER UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    key_ref      TEXT NOT NULL UNIQUE,
    provider     TEXT NOT NULL,
    model        TEXT NOT NULL,
    model_name   TEXT NOT NULL,
    pictures     INTEGER NOT NULL DEFAULT 0 CHECK (pictures IN (0, 1)),
    forms        INTEGER NOT NULL DEFAULT 0 CHECK (forms IN (0, 1)),
    last4        TEXT NOT NULL DEFAULT '',
    -- Another address in OpenAI's format, for the server's key only.
    address      TEXT NOT NULL DEFAULT '',
    added_at     TEXT NOT NULL,
    last_used_at TEXT NOT NULL DEFAULT '',
    -- Set while the provider refuses the key, with why: refused, no-credit
    -- or other.
    refused_at   TEXT NOT NULL DEFAULT '',
    refusal      TEXT NOT NULL DEFAULT '',
    CHECK ((whose = 'server') = (user_id IS NULL))
);
CREATE UNIQUE INDEX ai_keys_server_idx ON ai_keys (whose) WHERE whose = 'server';

-- One row a call: when, for whom, whose key, the feature, the model, the
-- tokens, how it ended and how long it took. Never what was sent or what
-- came back. A deleted account's rows stay in the server key's totals.
CREATE TABLE ai_calls (
    id                 INTEGER PRIMARY KEY,
    at                 TEXT NOT NULL,
    user_id            INTEGER REFERENCES users(id) ON DELETE SET NULL,
    whose              TEXT NOT NULL CHECK (whose IN ('own', 'server')),
    feature            TEXT NOT NULL,
    provider           TEXT NOT NULL,
    model              TEXT NOT NULL,
    input_tokens       INTEGER NOT NULL DEFAULT 0,
    output_tokens      INTEGER NOT NULL DEFAULT 0,
    cache_read_tokens  INTEGER NOT NULL DEFAULT 0,
    cache_write_tokens INTEGER NOT NULL DEFAULT 0,
    -- ok, length, declined, key-refused or provider.
    outcome            TEXT NOT NULL,
    duration_ms        INTEGER NOT NULL DEFAULT 0,
    -- The run a call belongs to, such as one Find matches run; '' for a
    -- call of its own. An admin's runs don't count against their share.
    run                TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ai_calls_whose_at_idx ON ai_calls (whose, at);
CREATE INDEX ai_calls_user_at_idx ON ai_calls (user_id, at);

-- +goose Down
DROP TABLE ai_calls;
DROP TABLE ai_keys;
DROP TABLE ai_user_switches;
DROP TABLE ai_access;
DROP TABLE ai_feature_switches;
DROP TABLE ai_settings;
