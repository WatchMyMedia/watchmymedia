-- +goose Up
-- Matching, for admins, and a play's own log lines.
--
-- match_changes is the record of every change to what files are matched
-- to, whoever made it: a person by hand, a person applying a proposal, the
-- server after a scan or by a rule remembered for a folder, or an undo.
-- Each change is one decision; match_change_files holds each file's state
-- before and after it, by TMDB ids and numbers rather than rows, so an undo
-- can put it back through the matcher even after a show was removed or a
-- library's folders moved. A change belongs to the library its files are
-- in now: it keeps no library of its own, and follows its files when a
-- folder moves. match_change_marks are the watched marks that moved with a
-- file to its new episode, so an undo moves them back.
--
-- match_checks are the matched files that fail the server's own checks
-- (the episode title in the name, the file's date against the air date,
-- its length against TMDB's), and the ones a person said are right.
--
-- match_runs and match_proposals are Find matches: a run over a library's
-- files, and for each group of files a model's proposal with the server's
-- own checks of it. Nothing in the library changes until an admin applies
-- one, which is then a match change like any other.
--
-- play_log_lines are the lines the server wrote while serving a play, kept
-- for as long as Activity keeps the play, and play_log_plays numbers them.
-- A play's lines start before the play's row exists (the session starts
-- before the player reports), so they are kept by the play's public id,
-- and leave with the play's row by trigger. play_explanations keeps Explain this play's
-- answer with the play, so it is made once.
CREATE TABLE match_runs (
    id          INTEGER PRIMARY KEY,
    library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    scope       TEXT NOT NULL CHECK (scope IN ('unmatched', 'checks')),
    state       TEXT NOT NULL CHECK (state IN ('running', 'stopping', 'stopped', 'done', 'failed')),
    started_at  TEXT NOT NULL,
    finished_at TEXT,
    user_id     INTEGER REFERENCES users(id) ON DELETE SET NULL,
    user_name   TEXT NOT NULL,
    -- The key and model the run uses, as people may see it: never the key.
    key_json    TEXT,
    files       INTEGER NOT NULL DEFAULT 0,
    group_count INTEGER NOT NULL DEFAULT 0,
    groups_done INTEGER NOT NULL DEFAULT 0,
    current_group TEXT,
    tokens      INTEGER NOT NULL DEFAULT 0,
    cost_usd    REAL,
    failure     TEXT,
    discarded   INTEGER NOT NULL DEFAULT 0,
    applied_at  TEXT,
    applied_by  TEXT,
    undone_at   TEXT
);
CREATE INDEX match_runs_library_idx ON match_runs (library_id, id);

CREATE TABLE match_changes (
    id         INTEGER PRIMARY KEY,
    at         TEXT NOT NULL,
    by_kind    TEXT NOT NULL CHECK (by_kind IN ('hand', 'proposal', 'scan', 'rule', 'undo')),
    user_id    INTEGER REFERENCES users(id) ON DELETE SET NULL,
    user_name  TEXT NOT NULL DEFAULT '',
    whose      TEXT NOT NULL DEFAULT '',
    run_id     INTEGER REFERENCES match_runs(id) ON DELETE SET NULL,
    -- The decision the change was made in, and the part of it: the files
    -- one decision moved to one show or movie are one change.
    -- What the files were and are matched to is in match_change_files,
    -- which a list sums up.
    batch      TEXT NOT NULL,
    group_key  TEXT NOT NULL,
    -- An undo names the change it undid; the undone change names when and
    -- by whom.
    undoes     INTEGER REFERENCES match_changes(id) ON DELETE SET NULL,
    undone_at  TEXT,
    undone_by  TEXT
);
CREATE INDEX match_changes_batch_idx ON match_changes (batch, group_key);
CREATE INDEX match_changes_run_idx ON match_changes (run_id) WHERE run_id IS NOT NULL;

CREATE TABLE match_change_files (
    change_id     INTEGER NOT NULL REFERENCES match_changes(id) ON DELETE CASCADE,
    media_file_id INTEGER NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
    -- The file's match before and after (JSON): its status, whether a
    -- person locked it, and its movie or episodes by TMDB ids and numbers.
    before_json   TEXT NOT NULL,
    after_json    TEXT NOT NULL,
    PRIMARY KEY (change_id, media_file_id)
);
CREATE INDEX match_change_files_file_idx ON match_change_files (media_file_id, change_id);

CREATE TABLE match_change_marks (
    change_id     INTEGER NOT NULL REFERENCES match_changes(id) ON DELETE CASCADE,
    media_file_id INTEGER NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item_type     TEXT NOT NULL CHECK (item_type IN ('movie', 'episode')),
    from_item     INTEGER NOT NULL,
    to_item       INTEGER NOT NULL,
    PRIMARY KEY (change_id, user_id, item_type, from_item)
);

CREATE TABLE match_checks (
    media_file_id INTEGER PRIMARY KEY REFERENCES media_files(id) ON DELETE CASCADE,
    -- The checks the file fails (JSON); '[]' for one a person accepted
    -- that fails none now.
    failures      TEXT NOT NULL,
    checked_at    TEXT NOT NULL,
    -- A person said the match is right: the file is left off the list
    -- until it is matched again, which deletes the row.
    accepted_at   TEXT
);

CREATE TABLE match_proposals (
    id        INTEGER PRIMARY KEY,
    run_id    INTEGER NOT NULL REFERENCES match_runs(id) ON DELETE CASCADE,
    position  INTEGER NOT NULL,
    verdict   TEXT NOT NULL CHECK (verdict IN ('ready', 'look', 'unsure')),
    state     TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'applied', 'dismissed')),
    -- The proposal as the server made and checked it (JSON).
    body      TEXT NOT NULL,
    change_id INTEGER REFERENCES match_changes(id) ON DELETE SET NULL
);
CREATE INDEX match_proposals_run_idx ON match_proposals (run_id, position);

CREATE TABLE play_log_plays (
    play       TEXT PRIMARY KEY,
    started_at TEXT NOT NULL,
    next_n     INTEGER NOT NULL DEFAULT 1,
    kept       INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE play_log_lines (
    play  TEXT NOT NULL REFERENCES play_log_plays(play) ON DELETE CASCADE,
    n     INTEGER NOT NULL,
    at    TEXT NOT NULL,
    level INTEGER NOT NULL DEFAULT 0,
    area  TEXT NOT NULL,
    line  TEXT NOT NULL,
    -- A wait's position and length, when the line is one (JSON).
    data  TEXT,
    PRIMARY KEY (play, n)
) WITHOUT ROWID;

-- +goose StatementBegin
CREATE TRIGGER play_logs_leave_with_plays AFTER DELETE ON plays
BEGIN
    DELETE FROM play_log_plays WHERE play = old.public_id;
END;
-- +goose StatementEnd

CREATE TABLE play_explanations (
    play_id INTEGER PRIMARY KEY REFERENCES plays(id) ON DELETE CASCADE,
    body    TEXT NOT NULL,
    made_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE play_explanations;
DROP TRIGGER play_logs_leave_with_plays;
DROP TABLE play_log_lines;
DROP TABLE play_log_plays;
DROP TABLE match_proposals;
DROP TABLE match_checks;
DROP TABLE match_change_marks;
DROP TABLE match_change_files;
DROP TABLE match_changes;
DROP TABLE match_runs;
