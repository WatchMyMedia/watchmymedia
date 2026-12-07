-- +goose Up
-- Watched marks made here, sent to the person's own Plex server, the
-- reverse of the Plex import. Nothing is sent until an admin turns sending
-- on for a linked person (plex_user_links.send_watched), and each person
-- can turn it off for themselves (plex_send_preferences), which is kept
-- when they are unlinked and linked again. The watch-state service writes a
-- row to plex_send_queue in the same transaction as a mark made here, so a
-- mark that rolls back queues nothing and one that commits can't be lost;
-- the send worker in plexsync sends it two minutes later. No row holds a
-- title: the person, the item, the kind, the times, the Plex keys sent and
-- the outcome.
ALTER TABLE plex_user_links ADD COLUMN send_watched INTEGER NOT NULL DEFAULT 0 CHECK (send_watched IN (0, 1));
-- The admin who last turned it on or off, and when.
ALTER TABLE plex_user_links ADD COLUMN send_set_by INTEGER REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE plex_user_links ADD COLUMN send_set_at TEXT NOT NULL DEFAULT '';

CREATE TABLE plex_send_preferences (
    user_id    INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    off        INTEGER NOT NULL DEFAULT 0 CHECK (off IN (0, 1)),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE plex_send_queue (
    id            INTEGER PRIMARY KEY,
    connection_id INTEGER NOT NULL REFERENCES plex_connections(id) ON DELETE CASCADE,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- The Plex person the account was linked to when the mark was made. A
    -- link to anyone else since drops the row.
    plex_user_id  INTEGER NOT NULL,
    item_type     TEXT NOT NULL CHECK (item_type IN ('movie', 'episode')),
    item_id       INTEGER NOT NULL,
    -- play: a play here reached the end, sent even when Plex shows the
    -- item watched. mark: marked watched, sent only when Plex shows it
    -- unwatched.
    kind          TEXT NOT NULL CHECK (kind IN ('play', 'mark')),
    -- The mark's watch revision: the row is sent only while the item is
    -- still watched with a local guard at least this new.
    revision      INTEGER NOT NULL,
    -- When the change was made (a device's own time for an offline one),
    -- when it was queued here, and when it may first be sent.
    changed_at    TEXT NOT NULL,
    queued_at     TEXT NOT NULL,
    due_at        TEXT NOT NULL,
    attempts      INTEGER NOT NULL DEFAULT 0,
    -- When a mark for the row could first have reached Plex, and the view
    -- count each Plex item had just before its last try, as
    -- section:ratingKey=count, comma-separated (no count is 0). A send cut
    -- off by a stop or a lost reply arrived when the item's last viewed
    -- time is at or after attempted_at and its count is above the one
    -- kept: a play started in Plex moves the time but not the count, so it
    -- isn't taken for the mark. Such a send is not made twice.
    attempted_at  TEXT NOT NULL DEFAULT '',
    attempt_views TEXT NOT NULL DEFAULT '',
    lease_until   TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sending', 'done')),
    -- While waiting, why the last try didn't send ('' before any); once
    -- done, what happened.
    outcome       TEXT NOT NULL DEFAULT '',
    -- The Plex items marked, as section:ratingKey, comma-separated.
    plex_keys     TEXT NOT NULL DEFAULT '',
    sent_at       TEXT NOT NULL DEFAULT '',
    finished_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX plex_send_queue_due_idx ON plex_send_queue (status, due_at);
CREATE INDEX plex_send_queue_finished_idx ON plex_send_queue (status, finished_at);
CREATE INDEX plex_send_queue_user_idx ON plex_send_queue (user_id, status, due_at);
-- A person's latest outcomes of one kind, for Settings.
CREATE INDEX plex_send_queue_outcome_idx ON plex_send_queue (user_id, status, outcome, finished_at);
-- At most one waiting row per person, item and Plex server: a later change
-- replaces it.
CREATE UNIQUE INDEX plex_send_queue_waiting_idx ON plex_send_queue (user_id, item_type, item_id, connection_id) WHERE status = 'waiting';

-- What was sent, and why the rest wasn't, per person, for as long as the
-- connection lasts. The rows themselves are kept seven days.
CREATE TABLE plex_send_counts (
    connection_id      INTEGER NOT NULL REFERENCES plex_connections(id) ON DELETE CASCADE,
    user_id            INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sent               INTEGER NOT NULL DEFAULT 0,
    already_watched    INTEGER NOT NULL DEFAULT 0,
    not_on_plex        INTEGER NOT NULL DEFAULT 0,
    needs_closer_match INTEGER NOT NULL DEFAULT 0,
    no_access          INTEGER NOT NULL DEFAULT 0,
    couldnt_send       INTEGER NOT NULL DEFAULT 0,
    dropped            INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (connection_id, user_id)
);
CREATE INDEX plex_send_counts_user_idx ON plex_send_counts (user_id);

-- Each Plex item in a linked library and the local item it matches, by the
-- import's own matcher run on the owner's read of the library: the way
-- from a local mark to the Plex items to mark. Rating keys belong to the
-- server, so one index serves everyone. exact: the import's match.
-- edition: a Plex edition of the movie, left out. doubt: the IDs or
-- numbers point here, but the import wouldn't trust them (conflicting IDs,
-- several matches, specials, another episode order, air dates that
-- differ). Only exact items are marked; the others say why not.
CREATE TABLE plex_item_index (
    connection_id INTEGER NOT NULL REFERENCES plex_connections(id) ON DELETE CASCADE,
    source_epoch  TEXT NOT NULL,
    section_id    INTEGER NOT NULL,
    rating_key    INTEGER NOT NULL,
    library_id    INTEGER NOT NULL,
    item_type     TEXT NOT NULL CHECK (item_type IN ('movie', 'episode')),
    item_id       INTEGER NOT NULL,
    match         TEXT NOT NULL CHECK (match IN ('exact', 'edition', 'doubt')),
    fingerprint   TEXT NOT NULL,
    PRIMARY KEY (connection_id, section_id, rating_key, item_type, item_id)
);
CREATE INDEX plex_item_index_item_idx ON plex_item_index (item_type, item_id);

-- The last complete read of each linked library into the index. A library
-- linked since, linked to another local library, or read under an older
-- source epoch (before a rebaseline) has no usable index until it is read
-- again, and sends wait for that.
CREATE TABLE plex_item_index_sections (
    connection_id INTEGER NOT NULL REFERENCES plex_connections(id) ON DELETE CASCADE,
    section_id    INTEGER NOT NULL,
    section_uuid  TEXT NOT NULL,
    library_id    INTEGER NOT NULL,
    source_epoch  TEXT NOT NULL,
    read_at       TEXT NOT NULL,
    PRIMARY KEY (connection_id, section_id)
);

-- +goose Down
DROP TABLE plex_item_index_sections;
DROP INDEX plex_item_index_item_idx;
DROP TABLE plex_item_index;
DROP INDEX plex_send_counts_user_idx;
DROP TABLE plex_send_counts;
DROP INDEX plex_send_queue_waiting_idx;
DROP INDEX plex_send_queue_outcome_idx;
DROP INDEX plex_send_queue_user_idx;
DROP INDEX plex_send_queue_finished_idx;
DROP INDEX plex_send_queue_due_idx;
DROP TABLE plex_send_queue;
DROP TABLE plex_send_preferences;
ALTER TABLE plex_user_links DROP COLUMN send_set_at;
ALTER TABLE plex_user_links DROP COLUMN send_set_by;
ALTER TABLE plex_user_links DROP COLUMN send_watched;
