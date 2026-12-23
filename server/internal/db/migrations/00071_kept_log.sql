-- +goose Up
-- The server's own log, kept so an admin, or an assistant with the log's
-- key, can read it wherever the server runs (internal/serverlog).
--
-- log_lines are the lines, cleaned before they are written: no address,
-- folder, secret or person's name is in one. id only goes up and is never
-- used again, so a reader carries on from the last it read. level is the
-- log's own (-4 debug, 0 info, 4 warning, 8 error); source is server, app
-- (a player's own event) or mark (a moment an admin marked). detailed is 1
-- for a line kept only because detailed logging was on, which are kept for
-- less time and in greater number, and near_mark for one within two
-- minutes of a marked moment, which the limit by number leaves alone. What
-- a line is about is '' or NULL for none: play is a play's public ID
-- (plays.public_id) and user_id an account's ID, looked up when an admin
-- reads the line; neither is a reference, as a line outlives both.
CREATE TABLE log_lines (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    at        TEXT NOT NULL,
    level     INTEGER NOT NULL,
    part      TEXT NOT NULL,
    area      TEXT NOT NULL,
    source    TEXT NOT NULL,
    detailed  INTEGER NOT NULL DEFAULT 0,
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
-- Both end in the row's id, so each reads its lines in order: of one depth
-- for the limits, and of one part.
CREATE INDEX log_lines_detailed_idx ON log_lines (detailed);
CREATE INDEX log_lines_part_idx ON log_lines (part);
CREATE INDEX log_lines_warnings_idx ON log_lines (id) WHERE level >= 4;
CREATE INDEX log_lines_marks_idx ON log_lines (id) WHERE source = 'mark';

-- log_runs are the times detailed logging was on: the parts it covered
-- (JSON), who turned it on, the newest line before it began and when it
-- ended (NULL while it is on; when it is to end is in the settings,
-- log.detailed).
CREATE TABLE log_runs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    parts      TEXT NOT NULL,
    started_at TEXT NOT NULL,
    started_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    after_line INTEGER NOT NULL,
    ended_at   TEXT
);

-- log_found is what the server's rules found in a run's lines: one row for
-- each kind of thing and what it is about, with how often it was seen and
-- its lines' ids (JSON: the first and the newest of them; for a marked
-- moment, the first and the last line of the time around it).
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
-- name it was given and the admin who made it. It goes with the run, with
-- the account, and when the account stops being an admin's (the trigger),
-- so making the person an admin again brings no old key back.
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

-- +goose Down
DROP TRIGGER log_key_maker_not_admin;
DROP TABLE log_key;
DROP TABLE log_found;
DROP TABLE log_runs;
DROP TABLE log_lines;
DELETE FROM settings WHERE key = 'log.detailed';
