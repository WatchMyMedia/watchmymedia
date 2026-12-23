-- +goose Up
-- What went wrong during a play, kept with it: how often and how long it
-- waited for the server, how long it took to start, and where along the
-- title it jumped and waited. The server knew these while the play ran and
-- dropped them when it ended.
--
-- waits and waited_ms are the waits that count (internal/activity,
-- play_events.go): not the start, nor for a change the viewer chose, nor a
-- short one straight after a jump. The group columns are the group's totals,
-- on its newest play, as group_played_ms is. They are written once, when the
-- play ends. All are NULL for a play from before they were kept and for one
-- whose end the server missed, as in a crash, which is not known to have
-- played well or badly.
ALTER TABLE plays ADD COLUMN waits INTEGER;
ALTER TABLE plays ADD COLUMN waited_ms INTEGER;
ALTER TABLE plays ADD COLUMN startup_ms INTEGER;
ALTER TABLE plays ADD COLUMN group_waits INTEGER;
ALTER TABLE plays ADD COLUMN group_waited_ms INTEGER;
ALTER TABLE plays ADD COLUMN group_startup_ms INTEGER;

-- The history of plays that had trouble reads only the few that waited at
-- all, in the history's order. It carries whose, what and where so a person's
-- or a search's are found in it, and group_played_ms so the count and its
-- total time need no rows.
CREATE INDEX plays_waited_idx ON plays (started_at, id, user_id, history_item_id, device_id, group_waits, group_waited_ms, group_played_ms)
    WHERE group_latest = 1 AND group_waits > 0;

-- The reasons of converted plays are searched too now, sitting by sitting as
-- well as by viewing, so their index holds every sitting's and no longer only
-- a viewing's newest.
DROP INDEX plays_conversions_idx;
CREATE INDEX plays_conversions_idx ON plays (started_at, user_id, library_id, group_latest, mode, quality, auto, reasons)
    WHERE mode != 'direct';

-- A search looks titles up by trigrams, whose index keeps these letters
-- apart from the ones people type for them: ss, and i with or without its
-- dot. The titles with one are few, and are compared one by one
-- (internal/db/fold.go has the same condition).
CREATE INDEX history_items_letters_idx ON history_items (id)
    WHERE title || show_title GLOB '*[ßẞıİ]*';

-- A play's jumps, waits and changes of stream the viewer chose, numbered in
-- the order they happened, up to a limit the server keeps and one more, which
-- says that there were others: rows of their own,
-- because a play's log lines (which also tell of them) keep only its first
-- and newest.
CREATE TABLE play_events (
    play_id       INTEGER NOT NULL REFERENCES plays(id) ON DELETE CASCADE,
    n             INTEGER NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('jump', 'wait', 'switch')),
    at            TEXT NOT NULL,
    -- Where it jumped from, or where it waited or changed.
    position_ms   INTEGER NOT NULL,
    -- Where a jump landed.
    to_ms         INTEGER,
    -- How long a wait lasted, that for a changed stream too, and where the
    -- jump it came straight after landed, when it did.
    waited_ms     INTEGER NOT NULL DEFAULT 0,
    after_jump_ms INTEGER,
    PRIMARY KEY (play_id, n)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE play_events;
DROP INDEX history_items_letters_idx;
DROP INDEX plays_conversions_idx;
CREATE INDEX plays_conversions_idx ON plays (started_at, user_id, library_id, group_latest, mode, quality, auto, reasons)
    WHERE group_latest = 1 AND mode != 'direct';
DROP INDEX plays_waited_idx;
ALTER TABLE plays DROP COLUMN group_startup_ms;
ALTER TABLE plays DROP COLUMN group_waited_ms;
ALTER TABLE plays DROP COLUMN group_waits;
ALTER TABLE plays DROP COLUMN startup_ms;
ALTER TABLE plays DROP COLUMN waited_ms;
ALTER TABLE plays DROP COLUMN waits;
