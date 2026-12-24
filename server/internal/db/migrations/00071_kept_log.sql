-- +goose Up
-- The server's own log, kept so an admin, or an assistant with the log's
-- key, can read it wherever the server runs (internal/serverlog).
--
-- log_lines are the lines, cleaned before they are written: no address,
-- folder, secret or person's name is in one. id only goes up and is never
-- used again, so a reader carries on from the last it read. level is the
-- log's own (-4 debug, 0 info, 4 warning, 8 error); source is server, app
-- (a player's own event) or mark (a moment an admin marked). depth is what
-- the line is kept as, each with a limit of its own: 0 the usual log, 1 a
-- line kept only because detailed logging was on, and 2 and 3 the same of
-- what somebody who never signed in had logged, which must not push the
-- others out, and 5 what an app's player told, for the same. near_mark is 1 within two minutes of a marked moment: those
-- lines don't count to the limit, until there are too many of them and the
-- oldest are lines like any others again. A machine's name in text, channel,
-- recording or data is between U+0002 and U+0003, so that the log's key can
-- be told something else in its place. What a line is about is '' or NULL
-- for none: play is a play's public ID (plays.public_id) and user_id an
-- account's ID, looked up when an admin reads the line; neither is a
-- reference, as a line outlives both.
CREATE TABLE log_lines (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    at        TEXT NOT NULL,
    level     INTEGER NOT NULL,
    part      TEXT NOT NULL,
    area      TEXT NOT NULL,
    source    TEXT NOT NULL,
    depth     INTEGER NOT NULL DEFAULT 0,
    near_mark INTEGER NOT NULL DEFAULT 0,
    play      TEXT NOT NULL DEFAULT '',
    session   TEXT NOT NULL DEFAULT '',
    channel   TEXT NOT NULL DEFAULT '',
    recording TEXT NOT NULL DEFAULT '',
    machine   TEXT NOT NULL DEFAULT '',
    user_id   INTEGER,
    text      TEXT NOT NULL,
    data      TEXT
);
-- Both end in the row's id, so each reads its lines in order: those with one
-- limit, those of one part, and those the usual log has.
CREATE INDEX log_lines_limit_idx ON log_lines (depth, near_mark);
CREATE INDEX log_lines_part_idx ON log_lines (part);
CREATE INDEX log_lines_usual_idx ON log_lines (id) WHERE depth & 1 = 0;
CREATE INDEX log_lines_warnings_idx ON log_lines (id) WHERE level >= 4;
CREATE INDEX log_lines_marks_idx ON log_lines (id) WHERE source = 'mark';

-- log_runs are the times detailed logging was on: the parts it covered
-- (JSON), who turned it on, the newest line before it began and when it
-- ended (NULL while it is on; when it is to end is in the settings,
-- log.detailed). salt is random, and goes into what the log's key is told in
-- place of a machine's name, so nobody can try names on it.
CREATE TABLE log_runs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    parts      TEXT NOT NULL,
    started_at TEXT NOT NULL,
    started_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    after_line INTEGER NOT NULL,
    salt       TEXT NOT NULL,
    ended_at   TEXT
);

-- log_machines are the names of other machines that lines were about, those
-- that have since been renamed or removed too, so they are still known where
-- a line has one. seen_at is when a line last was, right to a day.
CREATE TABLE log_machines (
    name    TEXT PRIMARY KEY,
    seen_at TEXT NOT NULL
) WITHOUT ROWID;

-- log_found is what the server's rules found in a run's lines: one row for
-- each kind of thing and what it is about, with how often it was seen and
-- its lines' ids (JSON: the first and the newest of them; for a marked
-- moment, the first and the last line of the time around it). A machine's
-- name in its text, channel or recording is marked as in a line.
CREATE TABLE log_found (
    id        INTEGER PRIMARY KEY,
    run_id    INTEGER NOT NULL REFERENCES log_runs(id) ON DELETE CASCADE,
    kind      TEXT NOT NULL,
    about     TEXT NOT NULL,
    text      TEXT NOT NULL,
    play      TEXT NOT NULL DEFAULT '',
    session   TEXT NOT NULL DEFAULT '',
    channel   TEXT NOT NULL DEFAULT '',
    recording TEXT NOT NULL DEFAULT '',
    machine   TEXT NOT NULL DEFAULT '',
    first_at  TEXT NOT NULL,
    last_at   TEXT NOT NULL,
    times     INTEGER NOT NULL,
    lines     TEXT NOT NULL,
    UNIQUE (run_id, kind, about)
);

-- log_key is the one key that reads the log and nothing else, for the run
-- it was made in: the SHA-256 of the key, its last four characters, the
-- name it was given and the admin who made it. It goes with the run and with
-- the account, and by the triggers when the account stops being an admin's,
-- when its password changes and when its last sign-in ends, so nothing done
-- to shut somebody out leaves them a key.
CREATE TABLE log_key (
    singleton    INTEGER PRIMARY KEY CHECK (singleton = 1),
    token_hash   TEXT NOT NULL,
    hint         TEXT NOT NULL,
    name         TEXT NOT NULL,
    run_id       INTEGER NOT NULL REFERENCES log_runs(id) ON DELETE CASCADE,
    user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at   TEXT NOT NULL,
    last_used_at TEXT
);

-- +goose StatementBegin
CREATE TRIGGER log_key_maker_not_admin AFTER UPDATE OF is_admin ON users
WHEN NEW.is_admin = 0
BEGIN
    DELETE FROM log_key WHERE user_id = NEW.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER log_key_maker_password AFTER UPDATE OF password_hash ON users
BEGIN
    DELETE FROM log_key WHERE user_id = NEW.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER log_key_maker_signed_out AFTER DELETE ON sessions
WHEN NOT EXISTS (SELECT 1 FROM sessions s WHERE s.user_id = OLD.user_id)
BEGIN
    DELETE FROM log_key WHERE user_id = OLD.user_id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER log_key_maker_signed_out;
DROP TRIGGER log_key_maker_password;
DROP TRIGGER log_key_maker_not_admin;
DROP TABLE log_key;
DROP TABLE log_machines;
DROP TABLE log_found;
DROP TABLE log_runs;
DROP TABLE log_lines;
DELETE FROM settings WHERE key = 'log.detailed';
