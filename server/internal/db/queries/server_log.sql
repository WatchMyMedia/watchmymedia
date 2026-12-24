-- The kept log (internal/serverlog) and its key (internal/auth).

-- name: AddLogLine :one
INSERT INTO log_lines (at, level, part, area, source, depth, near_mark, play, session, channel, recording, machine, user_id, text, data)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id;

-- name: NewestLogLine :one
SELECT CAST(COALESCE(MAX(id), 0) AS INTEGER) FROM log_lines;

-- name: ListLogLinesAfter :many
-- What a reader of the log hasn't had yet, oldest first.
SELECT * FROM log_lines WHERE id > ? ORDER BY id LIMIT ?;

-- name: ListLogLinesBefore :many
-- The newest lines between two, neither of them among these. The others that
-- end in Before read the same from an index of fewer.
SELECT * FROM log_lines WHERE id > sqlc.arg(after) AND id < sqlc.arg(before) AND level >= sqlc.arg(level)
ORDER BY id DESC LIMIT sqlc.arg(count);

-- name: ListLogLinesOfPartBefore :many
SELECT * FROM log_lines INDEXED BY log_lines_part_idx
WHERE part = sqlc.arg(part) AND id > sqlc.arg(after) AND id < sqlc.arg(before) AND level >= sqlc.arg(level)
ORDER BY id DESC LIMIT sqlc.arg(count);

-- name: ListUsualLogLinesBefore :many
-- Those kept without detailed logging too, which can be few among a great
-- many of a time it was on. part is '' for every part; a marked moment
-- belongs to each.
SELECT * FROM log_lines INDEXED BY log_lines_usual_idx
WHERE depth & 1 = 0 AND id > sqlc.arg(after) AND id < sqlc.arg(before) AND level >= sqlc.arg(level)
    AND (CAST(sqlc.arg(part) AS TEXT) = '' OR part = sqlc.arg(part) OR source = 'mark')
ORDER BY id DESC LIMIT sqlc.arg(count);

-- name: ListLogWarningsBefore :many
-- Warnings and errors, or errors alone: few among many lines, so they are
-- read from their own index. part is '' for every part, and usual 1 for
-- those kept without detailed logging too.
SELECT * FROM log_lines INDEXED BY log_lines_warnings_idx
WHERE level >= 4 AND id > sqlc.arg(after) AND id < sqlc.arg(before) AND level >= sqlc.arg(level)
    AND (CAST(sqlc.arg(part) AS TEXT) = '' OR part = sqlc.arg(part)) AND (CAST(sqlc.arg(usual) AS INTEGER) = 0 OR depth & 1 = 0)
ORDER BY id DESC LIMIT sqlc.arg(count);

-- name: ListLogMarksBefore :many
-- Marked moments, which belong to every part.
SELECT * FROM log_lines INDEXED BY log_lines_marks_idx
WHERE source = 'mark' AND id > sqlc.arg(after) AND id < sqlc.arg(before) ORDER BY id DESC LIMIT sqlc.arg(count);

-- name: ListLogLinesByID :many
SELECT * FROM log_lines WHERE id IN (sqlc.slice(ids)) ORDER BY id DESC;

-- name: FirstLogLineSince :one
-- Where the lines at or after a time begin: they are read back from the
-- newest until one is older, so only those lines are looked at. An app's says
-- when something happened, before others that were kept by the time it told,
-- so none of those ends it.
SELECT CAST(COALESCE((
    SELECT l.id FROM log_lines l WHERE l.at < sqlc.arg(at) AND l.source <> 'app' ORDER BY l.id DESC LIMIT 1
), 0) + 1 AS INTEGER);

-- name: KeepLogLinesNearMark :exec
UPDATE log_lines SET near_mark = 1 WHERE id >= ? AND near_mark = 0;

-- name: LastLogMark :one
-- When a moment was last marked; '' for never.
SELECT CAST(COALESCE((
    SELECT l.at FROM log_lines l INDEXED BY log_lines_marks_idx WHERE l.source = 'mark' ORDER BY l.id DESC LIMIT 1
), '') AS TEXT);

-- name: CountLogLines :many
-- How many lines there are under each limit. Read once, and then kept count
-- of: it goes through the whole index.
SELECT depth, near_mark, COUNT(*) AS lines FROM log_lines GROUP BY depth, near_mark;

-- name: FirstLogLineKept :one
-- The oldest line under one limit that isn't too old: lines are read from
-- the oldest, so only those that go are looked at. 0 when every line goes.
SELECT CAST(COALESCE((
    SELECT l.id FROM log_lines l INDEXED BY log_lines_limit_idx
    WHERE l.depth = ? AND l.near_mark = ? AND l.at >= ? ORDER BY l.id LIMIT 1
), 0) AS INTEGER);

-- name: DeleteLogLinesBefore :execrows
-- The oldest under one limit, some at a time so nothing else waits long to
-- write.
DELETE FROM log_lines WHERE id IN (
    SELECT l.id FROM log_lines l INDEXED BY log_lines_limit_idx
    WHERE l.depth = ? AND l.near_mark = ? AND l.id < ? ORDER BY l.id LIMIT ?
);

-- name: ForgetLogMarks :execrows
-- The oldest lines of a depth that are kept for a marked moment go back
-- under the depth's own limit, some at a time.
UPDATE log_lines SET near_mark = 0 WHERE id IN (
    SELECT l.id FROM log_lines l INDEXED BY log_lines_limit_idx
    WHERE l.depth = ? AND l.near_mark = 1 ORDER BY l.id LIMIT ?
);

-- name: ListLogPlays :many
-- Whose play a line is about and what of, for an admin reading it, and the
-- kind of device it is on, which is all a reader with the key learns.
SELECT p.public_id, p.id, CAST(COALESCE(p.group_id, p.id) AS INTEGER) AS group_id, CAST(COALESCE(u.name, p.user_name) AS TEXT) AS user_name,
    h.item_type, h.title, CAST(COALESCE(h.show_title, '') AS TEXT) AS show_title, h.season_number, h.episode_number,
    CAST(COALESCE(d.name, '') AS TEXT) AS device_name, CAST(COALESCE(d.product, '') AS TEXT) AS device_product, CAST(COALESCE(d.platform, '') AS TEXT) AS device_platform
FROM plays p
JOIN history_items h ON h.id = p.history_item_id
LEFT JOIN users u ON u.id = p.user_id
LEFT JOIN devices d ON d.id = p.device_id
WHERE p.public_id IN (sqlc.slice(plays));

-- name: ListLogPeople :many
SELECT id, name FROM users WHERE id IN (sqlc.slice(ids));

-- name: ListLogNames :many
-- The names lines are kept without: of people, of the machines that convert
-- and the server's own.
SELECT CAST('person' AS TEXT) AS kind, u.name FROM users u
UNION ALL SELECT 'machine', w.name FROM workers w
UNION ALL SELECT 'server', s.value FROM settings s WHERE s.key = 'server.name';

-- name: StartLogRun :one
INSERT INTO log_runs (parts, started_at, started_by, after_line, salt) VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: SetLogRunParts :exec
UPDATE log_runs SET parts = ? WHERE id = ?;

-- name: EndLogRun :exec
UPDATE log_runs SET ended_at = ? WHERE id = ? AND ended_at IS NULL;

-- name: LastLogRun :one
SELECT * FROM log_runs ORDER BY id DESC LIMIT 1;

-- name: LastEndedLogRun :one
SELECT * FROM log_runs WHERE ended_at IS NOT NULL ORDER BY id DESC LIMIT 1;

-- name: ListOpenLogRuns :many
SELECT * FROM log_runs WHERE ended_at IS NULL;

-- name: PruneLogRuns :exec
-- The last run stays, however old: the page says when it was.
DELETE FROM log_runs WHERE log_runs.ended_at < ? AND log_runs.id < (SELECT MAX(r.id) FROM log_runs r);

-- name: PutLogFound :one
INSERT INTO log_found (run_id, kind, about, text, play, session, channel, recording, machine, first_at, last_at, times, lines)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (run_id, kind, about) DO UPDATE SET text = excluded.text, session = excluded.session, last_at = excluded.last_at, times = excluded.times, lines = excluded.lines
RETURNING id;

-- name: ListLogFound :many
SELECT * FROM log_found WHERE run_id = ?;

-- name: CountLogFound :one
SELECT COUNT(*) FROM log_found WHERE run_id = ?;

-- name: GetLogFound :one
SELECT * FROM log_found WHERE id = ?;

-- name: PutLogKey :exec
INSERT INTO log_key (singleton, token_hash, hint, name, run_id, user_id, created_at) VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT (singleton) DO UPDATE SET token_hash = excluded.token_hash, hint = excluded.hint, name = excluded.name,
    run_id = excluded.run_id, user_id = excluded.user_id, created_at = excluded.created_at, last_used_at = NULL;

-- name: GetLogKey :one
-- The key, for the account that made it: it goes when that stops being an
-- admin's.
SELECT k.*, u.name AS user_name FROM log_key k JOIN users u ON u.id = k.user_id WHERE k.singleton = 1 AND u.is_admin = 1;

-- name: UseLogKey :exec
UPDATE log_key SET last_used_at = ? WHERE token_hash = ?;

-- name: DeleteLogKey :many
DELETE FROM log_key WHERE singleton = 1 RETURNING name;

-- name: DeleteLogKeyOfOtherRuns :exec
-- What is left of a run that has ended; 0 leaves no key at all.
DELETE FROM log_key WHERE run_id <> ?;

-- name: SawLogMachine :exec
INSERT INTO log_machines (name, seen_at) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET seen_at = excluded.seen_at;

-- name: ListLogMachines :many
SELECT * FROM log_machines;

-- name: PruneLogMachines :exec
DELETE FROM log_machines WHERE seen_at < ?;
