-- Watched marks made here, sent to the person's own Plex server: the rows
-- the watch-state service queues with a mark, the send worker's leases and
-- outcomes, the switches, and the index from local items to Plex items.

-- name: QueuePlexSend :exec
-- One item turned watched here, queued for each Plex server the person is
-- linked to with sending on and not turned off by them. Run in the mark's
-- own transaction. A row still waiting for the item is replaced.
INSERT OR REPLACE INTO plex_send_queue (connection_id, user_id, plex_user_id, item_type, item_id, kind, revision, changed_at, queued_at, due_at)
SELECT l.connection_id, l.user_id, l.plex_user_id, sqlc.arg(item_type), sqlc.arg(item_id), sqlc.arg(kind), sqlc.arg(revision),
    sqlc.arg(changed_at), sqlc.arg(queued_at), sqlc.arg(due_at)
FROM plex_user_links l
WHERE l.user_id = sqlc.arg(user_id) AND l.send_watched = 1
  AND NOT EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = l.user_id AND p.off = 1);

-- name: QueuePlexSendsForSeason :exec
-- The episodes MarkSeasonWatched turns watched, queued as marks: the ones
-- it marks that weren't watched before. Run before it, in its transaction.
INSERT OR REPLACE INTO plex_send_queue (connection_id, user_id, plex_user_id, item_type, item_id, kind, revision, changed_at, queued_at, due_at)
SELECT l.connection_id, l.user_id, l.plex_user_id, 'episode', e.id, 'mark', sqlc.arg(revision),
    sqlc.arg(queued_at), sqlc.arg(queued_at), sqlc.arg(due_at)
FROM plex_user_links l
CROSS JOIN episodes e
WHERE l.user_id = sqlc.arg(user_id) AND l.send_watched = 1
  AND NOT EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = l.user_id AND p.off = 1)
  AND e.season_id = sqlc.arg(season_id)
  AND ((e.air_date <> '' AND e.air_date <= sqlc.arg(today))
    OR EXISTS (SELECT 1 FROM episode_files ef CROSS JOIN media_files f ON f.id = ef.media_file_id
        WHERE ef.episode_id = e.id AND f.status = 'present'))
  AND NOT EXISTS (SELECT 1 FROM watch_state w
      WHERE w.user_id = l.user_id AND w.item_type = 'episode' AND w.item_id = e.id AND w.completed = 1);

-- name: QueuePlexSendsForShow :exec
-- QueuePlexSendsForSeason for MarkShowWatched.
INSERT OR REPLACE INTO plex_send_queue (connection_id, user_id, plex_user_id, item_type, item_id, kind, revision, changed_at, queued_at, due_at)
SELECT l.connection_id, l.user_id, l.plex_user_id, 'episode', e.id, 'mark', sqlc.arg(revision),
    sqlc.arg(queued_at), sqlc.arg(queued_at), sqlc.arg(due_at)
FROM plex_user_links l
CROSS JOIN episodes e
WHERE l.user_id = sqlc.arg(user_id) AND l.send_watched = 1
  AND NOT EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = l.user_id AND p.off = 1)
  AND e.show_id = sqlc.arg(show_id)
  AND ((e.air_date <> '' AND e.air_date <= sqlc.arg(today))
    OR EXISTS (SELECT 1 FROM episode_files ef CROSS JOIN media_files f ON f.id = ef.media_file_id
        WHERE ef.episode_id = e.id AND f.status = 'present'))
  AND NOT EXISTS (SELECT 1 FROM watch_state w
      WHERE w.user_id = l.user_id AND w.item_type = 'episode' AND w.item_id = e.id AND w.completed = 1);

-- name: DropWaitingPlexSends :exec
-- Rows not yet sent for items a later change replaces, or unmarks.
DELETE FROM plex_send_queue
WHERE status = 'waiting' AND user_id = sqlc.arg(user_id) AND item_type = sqlc.arg(item_type)
  AND item_id IN (sqlc.slice(item_ids));

-- name: DropWaitingPlexSendsForSeason :exec
DELETE FROM plex_send_queue
WHERE status = 'waiting' AND user_id = sqlc.arg(user_id) AND item_type = 'episode'
  AND item_id IN (SELECT e.id FROM episodes e WHERE e.season_id = sqlc.arg(season_id));

-- name: DropWaitingPlexSendsForShow :exec
DELETE FROM plex_send_queue
WHERE status = 'waiting' AND user_id = sqlc.arg(user_id) AND item_type = 'episode'
  AND item_id IN (SELECT e.id FROM episodes e WHERE e.show_id = sqlc.arg(show_id));

-- name: NextDuePlexSend :one
-- The person whose waiting row is due first.
SELECT connection_id, user_id FROM plex_send_queue INDEXED BY plex_send_queue_due_idx
WHERE status = 'waiting' AND due_at <= sqlc.arg(now)
ORDER BY due_at, id
LIMIT 1;

-- name: NextExpiredPlexSend :one
-- A person whose rows were being sent when the lease ran out: the server
-- stopped part way.
SELECT connection_id, user_id FROM plex_send_queue INDEXED BY plex_send_queue_due_idx
WHERE status = 'sending' AND lease_until <= sqlc.arg(now)
ORDER BY due_at, id
LIMIT 1;

-- name: LeasePlexSends :many
-- A batch of one person's due rows, oldest first, leased for sending.
UPDATE plex_send_queue
SET status = 'sending', attempts = attempts + 1, lease_until = sqlc.arg(lease_until)
WHERE id IN (
    SELECT b.id FROM plex_send_queue b INDEXED BY plex_send_queue_user_idx
    WHERE b.user_id = sqlc.arg(user_id) AND b.status = 'waiting' AND b.due_at <= sqlc.arg(now)
      AND b.connection_id = sqlc.arg(connection_id)
    ORDER BY b.due_at, b.id
    LIMIT sqlc.arg(batch))
RETURNING *;

-- name: LeaseStalePlexSends :many
-- A person's rows whose lease ran out while they were being sent (the
-- server stopped part way), leased again. Each is checked against Plex
-- before it is sent.
UPDATE plex_send_queue
SET attempts = attempts + 1, lease_until = sqlc.arg(lease_until)
WHERE id IN (
    SELECT b.id FROM plex_send_queue b INDEXED BY plex_send_queue_user_idx
    WHERE b.user_id = sqlc.arg(user_id) AND b.status = 'sending' AND b.lease_until <= sqlc.arg(now)
      AND b.connection_id = sqlc.arg(connection_id)
    ORDER BY b.due_at, b.id
    LIMIT sqlc.arg(batch))
RETURNING *;

-- name: ReleasePlexSendLeases :exec
-- At start-up no send is running: rows a stopped server left sending are
-- due again at once, and each is checked against Plex before it is sent.
UPDATE plex_send_queue SET lease_until = '' WHERE status = 'sending';

-- name: MarkPlexSendAttempted :exec
-- A mark is about to go to one of the row's Plex items: from now on Plex
-- may have taken it even if its reply is lost. The row keeps when it was
-- first tried, and each item's view count from just before its last try.
UPDATE plex_send_queue
SET attempted_at = CASE WHEN attempted_at = '' THEN sqlc.arg(now) ELSE attempted_at END,
    attempt_views = sqlc.arg(attempt_views)
WHERE id = sqlc.arg(id) AND status = 'sending';

-- name: GetPlexSendRow :one
SELECT * FROM plex_send_queue WHERE id = ?;

-- name: HasWaitingPlexSend :one
-- A newer row waits for the same person, item and Plex server.
SELECT EXISTS (SELECT 1 FROM plex_send_queue
    WHERE status = 'waiting' AND user_id = ? AND item_type = ? AND item_id = ? AND connection_id = ?);

-- name: DeletePlexSend :exec
DELETE FROM plex_send_queue WHERE id = ?;

-- name: WaitPlexSend :execrows
-- A row that couldn't be sent now goes back to waiting until due.
UPDATE plex_send_queue SET status = 'waiting', due_at = ?, outcome = ?, lease_until = ''
WHERE id = ? AND status = 'sending';

-- name: FinishPlexSend :execrows
UPDATE plex_send_queue
SET status = 'done', outcome = ?, plex_keys = ?, sent_at = ?, finished_at = ?, lease_until = ''
WHERE id = ? AND status IN ('waiting', 'sending');

-- name: AddPlexSendCount :exec
INSERT INTO plex_send_counts (connection_id, user_id, sent, already_watched, not_on_plex, needs_closer_match, no_access, couldnt_send, dropped)
VALUES (sqlc.arg(connection_id), sqlc.arg(user_id),
    CASE WHEN sqlc.arg(outcome) = 'sent' THEN sqlc.arg(n) ELSE 0 END,
    CASE WHEN sqlc.arg(outcome) = 'already_watched' THEN sqlc.arg(n) ELSE 0 END,
    CASE WHEN sqlc.arg(outcome) = 'not_on_plex' THEN sqlc.arg(n) ELSE 0 END,
    CASE WHEN sqlc.arg(outcome) = 'needs_closer_match' THEN sqlc.arg(n) ELSE 0 END,
    CASE WHEN sqlc.arg(outcome) = 'no_access' THEN sqlc.arg(n) ELSE 0 END,
    CASE WHEN sqlc.arg(outcome) = 'couldnt_send' THEN sqlc.arg(n) ELSE 0 END,
    CASE WHEN sqlc.arg(outcome) = 'dropped' THEN sqlc.arg(n) ELSE 0 END)
ON CONFLICT (connection_id, user_id) DO UPDATE SET
    sent = sent + excluded.sent,
    already_watched = already_watched + excluded.already_watched,
    not_on_plex = not_on_plex + excluded.not_on_plex,
    needs_closer_match = needs_closer_match + excluded.needs_closer_match,
    no_access = no_access + excluded.no_access,
    couldnt_send = MAX(0, couldnt_send + excluded.couldnt_send),
    dropped = dropped + excluded.dropped;

-- name: GetPlexSendFacts :one
-- What decides whether a row may still be sent: the person still linked to
-- the same Plex person with sending on, not turned off by them, and the
-- item still watched here under a local guard.
SELECT
    CAST(EXISTS (SELECT 1 FROM plex_user_links l
        WHERE l.connection_id = q.connection_id AND l.user_id = q.user_id AND l.plex_user_id = q.plex_user_id AND l.send_watched = 1) AS INTEGER) AS sending_on,
    CAST(EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = q.user_id AND p.off = 1) AS INTEGER) AS turned_off,
    CAST(EXISTS (SELECT 1 FROM watch_state w
        WHERE w.user_id = q.user_id AND w.item_type = q.item_type AND w.item_id = q.item_id AND w.completed = 1) AS INTEGER) AS watched,
    CAST(COALESCE((SELECT g.owner FROM watch_guards g
        WHERE g.user_id = q.user_id AND g.item_type = q.item_type AND g.item_id = q.item_id), '') AS TEXT) AS guard_owner,
    CAST(COALESCE((SELECT g.revision FROM watch_guards g
        WHERE g.user_id = q.user_id AND g.item_type = q.item_type AND g.item_id = q.item_id), 0) AS INTEGER) AS guard_revision
FROM plex_send_queue q
WHERE q.id = ?;

-- name: ListExpiredPlexSends :many
-- Rows queued more than seven days ago and still not sent.
SELECT * FROM plex_send_queue INDEXED BY plex_send_queue_due_idx
WHERE status = 'waiting' AND queued_at < sqlc.arg(before)
ORDER BY due_at, id
LIMIT 500;

-- name: DeleteFinishedPlexSends :exec
-- Outcomes are kept seven days; the counts stay.
DELETE FROM plex_send_queue
WHERE status = 'done' AND finished_at < sqlc.arg(before);

-- name: CountWaitingPlexSendsToDrop :many
-- The waiting rows DropWaitingPlexSendsFor would drop, per person.
SELECT plex_send_queue.connection_id, plex_send_queue.user_id, COUNT(*) AS n FROM plex_send_queue INDEXED BY plex_send_queue_due_idx
WHERE plex_send_queue.status = 'waiting' AND plex_send_queue.connection_id = sqlc.arg(connection_id)
  AND (CAST(sqlc.arg(user_id) AS INTEGER) = 0 OR plex_send_queue.user_id = sqlc.arg(user_id))
  AND NOT EXISTS (SELECT 1 FROM plex_user_links l
      WHERE l.connection_id = plex_send_queue.connection_id AND l.user_id = plex_send_queue.user_id
        AND l.plex_user_id = plex_send_queue.plex_user_id AND l.send_watched = 1
        AND NOT EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = l.user_id AND p.off = 1))
GROUP BY plex_send_queue.connection_id, plex_send_queue.user_id;

-- name: DropWaitingPlexSendsFor :exec
-- Waiting rows of people no longer linked to the same Plex person with
-- sending on: unlinked, linked to someone else, or turned off by the admin
-- or by themselves. user_id 0 means everyone on the connection.
UPDATE plex_send_queue SET status = 'done', outcome = 'dropped', finished_at = sqlc.arg(now), lease_until = ''
WHERE plex_send_queue.status = 'waiting' AND plex_send_queue.connection_id = sqlc.arg(connection_id)
  AND (CAST(sqlc.arg(user_id) AS INTEGER) = 0 OR plex_send_queue.user_id = sqlc.arg(user_id))
  AND NOT EXISTS (SELECT 1 FROM plex_user_links l
      WHERE l.connection_id = plex_send_queue.connection_id AND l.user_id = plex_send_queue.user_id
        AND l.plex_user_id = plex_send_queue.plex_user_id AND l.send_watched = 1
        AND NOT EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = l.user_id AND p.off = 1));

-- name: ListPlexSendLinks :many
-- The linked people and their sending switches, with their names.
SELECT l.connection_id, l.plex_user_id, l.kind, l.user_id, l.send_watched, l.send_set_by, l.send_set_at,
    u.name AS user_name,
    CAST(EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = l.user_id AND p.off = 1) AS INTEGER) AS turned_off
FROM plex_user_links l
JOIN users u ON u.id = l.user_id
WHERE l.connection_id = ?
ORDER BY l.plex_user_id;

-- name: SetPlexSendSwitch :execrows
-- Who set the switch, and when, change only when the switch does.
UPDATE plex_user_links
SET send_set_by = CASE WHEN send_watched = sqlc.arg(send_watched) THEN send_set_by ELSE sqlc.narg(send_set_by) END,
    send_set_at = CASE WHEN send_watched = sqlc.arg(send_watched) THEN send_set_at ELSE sqlc.arg(send_set_at) END,
    send_watched = sqlc.arg(send_watched)
WHERE connection_id = sqlc.arg(connection_id) AND user_id = sqlc.arg(user_id);

-- name: CarryPlexSendSwitch :exec
-- Links are saved as a whole; a person linked to the same Plex person as
-- before keeps the admin's switch.
UPDATE plex_user_links SET send_watched = ?, send_set_by = ?, send_set_at = ?
WHERE connection_id = ? AND user_id = ? AND plex_user_id = ? AND kind = ?;

-- name: HasPlexSending :one
-- Whether anyone on the connection has sending on: the index is kept only then.
SELECT EXISTS (SELECT 1 FROM plex_user_links l
    WHERE l.connection_id = ? AND l.send_watched = 1
      AND NOT EXISTS (SELECT 1 FROM plex_send_preferences p WHERE p.user_id = l.user_id AND p.off = 1));

-- name: GetPlexSendPreference :one
SELECT CAST(COALESCE((SELECT off FROM plex_send_preferences WHERE user_id = ?), 0) AS INTEGER) AS off;

-- name: SetPlexSendPreference :exec
INSERT INTO plex_send_preferences (user_id, off) VALUES (?, ?)
ON CONFLICT (user_id) DO UPDATE SET off = excluded.off, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now');

-- name: ListPlexUserSendLinks :many
-- The links of one local account, for the person's own page: the Plex
-- server's name, and who turned the admin's switch to what it is.
SELECT l.connection_id, l.plex_user_id, l.kind, l.send_watched, c.name AS server_name,
    CAST(COALESCE((SELECT u.name FROM users u WHERE u.id = l.send_set_by), '') AS TEXT) AS set_by_name
FROM plex_user_links l
JOIN plex_connections c ON c.id = l.connection_id
WHERE l.user_id = ?
ORDER BY l.connection_id;

-- name: CountPlexSendsByOutcome :many
-- Per person: rows waiting, and rows finished since a time, by outcome.
SELECT user_id, status, outcome, COUNT(*) AS n
FROM plex_send_queue INDEXED BY plex_send_queue_user_idx
WHERE connection_id = sqlc.arg(connection_id) AND user_id = sqlc.arg(user_id)
  AND (status IN ('waiting', 'sending') OR (status = 'done' AND finished_at >= sqlc.arg(since)))
GROUP BY user_id, status, outcome;

-- name: GetPlexSendCounts :one
SELECT * FROM plex_send_counts WHERE connection_id = ? AND user_id = ?;

-- name: ListPlexSendExamples :many
-- A person's latest finished rows with an outcome, and what they were, for
-- the settings page. Titles are read here, never stored with the rows.
SELECT q.id, q.item_type, q.item_id, q.kind, q.outcome, q.finished_at,
    CAST(COALESCE(m.title, e.title, '') AS TEXT) AS title,
    CAST(COALESCE(s.title, '') AS TEXT) AS show_title,
    CAST(COALESCE(se.number, 0) AS INTEGER) AS season,
    CAST(COALESCE(e.number, 0) AS INTEGER) AS episode
FROM plex_send_queue q INDEXED BY plex_send_queue_outcome_idx
LEFT JOIN movies m ON q.item_type = 'movie' AND m.id = q.item_id
LEFT JOIN episodes e ON q.item_type = 'episode' AND e.id = q.item_id
LEFT JOIN seasons se ON se.id = e.season_id
LEFT JOIN shows s ON s.id = e.show_id
WHERE q.user_id = sqlc.arg(user_id) AND q.status = 'done' AND q.outcome = sqlc.arg(outcome)
  AND q.finished_at >= sqlc.arg(since) AND q.connection_id = sqlc.arg(connection_id)
ORDER BY q.finished_at DESC, q.id DESC
LIMIT sqlc.arg(limit);

-- name: CountRetryablePlexSends :many
-- Rows that couldn't be sent, per person, that Send again would queue.
SELECT plex_send_queue.user_id, COUNT(*) AS n FROM plex_send_queue INDEXED BY plex_send_queue_due_idx
WHERE plex_send_queue.status = 'done' AND plex_send_queue.outcome = 'couldnt_send' AND plex_send_queue.connection_id = sqlc.arg(connection_id)
  AND (CAST(sqlc.arg(user_id) AS INTEGER) = 0 OR plex_send_queue.user_id = sqlc.arg(user_id))
  AND NOT EXISTS (SELECT 1 FROM plex_send_queue o
      WHERE o.status = 'waiting' AND o.user_id = plex_send_queue.user_id AND o.item_type = plex_send_queue.item_type
        AND o.item_id = plex_send_queue.item_id AND o.connection_id = plex_send_queue.connection_id)
GROUP BY plex_send_queue.user_id;

-- name: RetryPlexSends :exec
-- Send again: rows that couldn't be sent wait again, for another seven
-- days. Their first attempt is kept, so a mark Plex took after all isn't
-- sent twice.
UPDATE plex_send_queue
SET status = 'waiting', outcome = '', queued_at = sqlc.arg(now), due_at = sqlc.arg(now), finished_at = '', attempts = 0
WHERE plex_send_queue.status = 'done' AND plex_send_queue.outcome = 'couldnt_send' AND plex_send_queue.connection_id = sqlc.arg(connection_id)
  AND (CAST(sqlc.arg(user_id) AS INTEGER) = 0 OR plex_send_queue.user_id = sqlc.arg(user_id))
  AND NOT EXISTS (SELECT 1 FROM plex_send_queue o
      WHERE o.status = 'waiting' AND o.user_id = plex_send_queue.user_id AND o.item_type = plex_send_queue.item_type
        AND o.item_id = plex_send_queue.item_id AND o.connection_id = plex_send_queue.connection_id);

-- name: InsertPlexSendNow :execrows
-- An earlier mark an admin chose to send after checking it: due at once.
-- A row already waiting for the item stays as it is.
INSERT OR IGNORE INTO plex_send_queue (connection_id, user_id, plex_user_id, item_type, item_id, kind, revision, changed_at, queued_at, due_at)
VALUES (?, ?, ?, ?, ?, 'mark', ?, ?, ?, ?);

-- name: ListLocalWatched :many
-- A person's watched movies and episodes in one local library, with the
-- guard that says who decided each: what checking earlier marks compares
-- with Plex.
SELECT w.item_type, w.item_id, CAST(COALESCE(g.owner, '') AS TEXT) AS owner, CAST(COALESCE(g.revision, 0) AS INTEGER) AS revision
FROM watch_state w
CROSS JOIN movies m ON m.id = w.item_id
LEFT JOIN watch_guards g ON g.user_id = w.user_id AND g.item_type = w.item_type AND g.item_id = w.item_id
WHERE w.user_id = sqlc.arg(user_id) AND w.item_type = 'movie' AND w.completed = 1 AND m.library_id = sqlc.arg(library_id)
UNION ALL
SELECT w.item_type, w.item_id, CAST(COALESCE(g.owner, '') AS TEXT) AS owner, CAST(COALESCE(g.revision, 0) AS INTEGER) AS revision
FROM watch_state w
CROSS JOIN episodes e ON e.id = w.item_id
CROSS JOIN shows s ON s.id = e.show_id
LEFT JOIN watch_guards g ON g.user_id = w.user_id AND g.item_type = w.item_type AND g.item_id = w.item_id
WHERE w.user_id = sqlc.arg(user_id) AND w.item_type = 'episode' AND w.completed = 1 AND s.library_id = sqlc.arg(library_id);

-- name: ListPlexIndexForItem :many
-- The Plex items a local item matches, in libraries still linked as they
-- were when read, from the current source epoch.
SELECT x.section_id, x.rating_key, x.library_id, x.match, x.fingerprint
FROM plex_item_index x INDEXED BY plex_item_index_item_idx
CROSS JOIN plex_item_index_sections s
    ON s.connection_id = x.connection_id AND s.section_id = x.section_id AND s.source_epoch = x.source_epoch AND s.library_id = x.library_id
CROSS JOIN plex_library_links l
    ON l.connection_id = s.connection_id AND l.section_id = s.section_id AND l.section_uuid = s.section_uuid AND l.library_id = s.library_id
WHERE x.item_type = sqlc.arg(item_type) AND x.item_id = sqlc.arg(item_id)
  AND x.connection_id = sqlc.arg(connection_id) AND x.source_epoch = sqlc.arg(source_epoch);

-- name: ListPlexIndexSections :many
SELECT * FROM plex_item_index_sections WHERE connection_id = ? ORDER BY section_id;

-- name: ListPlexIndexSection :many
SELECT * FROM plex_item_index WHERE connection_id = ? AND section_id = ?;

-- name: UpsertPlexIndexEntry :exec
INSERT INTO plex_item_index (connection_id, source_epoch, section_id, rating_key, library_id, item_type, item_id, match, fingerprint)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (connection_id, section_id, rating_key, item_type, item_id) DO UPDATE SET
    source_epoch = excluded.source_epoch, library_id = excluded.library_id,
    match = excluded.match, fingerprint = excluded.fingerprint;

-- name: DeletePlexIndexEntry :exec
DELETE FROM plex_item_index
WHERE connection_id = ? AND section_id = ? AND rating_key = ? AND item_type = ? AND item_id = ?;

-- name: SavePlexIndexSection :exec
INSERT INTO plex_item_index_sections (connection_id, section_id, section_uuid, library_id, source_epoch, read_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (connection_id, section_id) DO UPDATE SET
    section_uuid = excluded.section_uuid, library_id = excluded.library_id,
    source_epoch = excluded.source_epoch, read_at = excluded.read_at;

-- name: ClearPlexIndex :exec
-- A rebaseline: Plex's keys may name other items now.
DELETE FROM plex_item_index WHERE connection_id = ?;

-- name: ClearPlexIndexSections :exec
DELETE FROM plex_item_index_sections WHERE connection_id = ?;
