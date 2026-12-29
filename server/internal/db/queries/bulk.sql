-- Acting on several titles at once: marking and taking them off Continue
-- watching in one change, putting back exactly what was there on Undo, and
-- finding which of the ids a selection sends name anything here.

-- name: ListExistingMovieIDs :many
SELECT id FROM movies WHERE id IN (sqlc.slice(ids));

-- name: ListExistingEpisodeIDs :many
SELECT id FROM episodes WHERE id IN (sqlc.slice(ids));

-- name: ListExistingShowIDs :many
SELECT id FROM shows WHERE id IN (sqlc.slice(ids));

-- name: ListMarkableShowEpisodeIDs :many
-- The episodes MarkShowWatched marks: those that have aired by today, and
-- those with a file present, specials included.
SELECT e.id FROM episodes e
WHERE e.show_id = sqlc.arg(show_id)
  AND ((e.air_date <> '' AND e.air_date <= sqlc.arg(today))
    OR EXISTS (SELECT 1 FROM episode_files ef CROSS JOIN media_files f ON f.id = ef.media_file_id
        WHERE ef.episode_id = e.id AND f.status = 'present'))
ORDER BY e.id;

-- name: ListMarkableEpisodesBefore :many
-- Mark watched up to here: the episodes of a show's numbered seasons that
-- come before one (an earlier season, or the same season and a lower
-- number) and can have been watched, as MarkSeasonWatched judges it.
-- Specials are left out.
SELECT e.id FROM seasons se
CROSS JOIN episodes e ON e.season_id = se.id
WHERE se.show_id = sqlc.arg(show_id) AND se.number > 0
  AND (se.number < sqlc.arg(season_number) OR (se.number = sqlc.arg(season_number) AND e.number < sqlc.arg(episode_number)))
  AND ((e.air_date <> '' AND e.air_date <= sqlc.arg(today))
    OR EXISTS (SELECT 1 FROM episode_files ef CROSS JOIN media_files f ON f.id = ef.media_file_id
        WHERE ef.episode_id = e.id AND f.status = 'present'))
ORDER BY se.number, e.number;

-- name: ListEpisodeShowPairs :many
-- Each of some episodes with its show.
SELECT id, show_id FROM episodes WHERE id IN (sqlc.slice(ids));

-- name: ListWatchStatesFor :many
SELECT * FROM watch_state
WHERE user_id = sqlc.arg(user_id) AND item_type = sqlc.arg(item_type) AND item_id IN (sqlc.slice(item_ids));

-- name: ListWatchGuardsFor :many
SELECT * FROM watch_guards
WHERE user_id = sqlc.arg(user_id) AND item_type = sqlc.arg(item_type) AND item_id IN (sqlc.slice(item_ids));

-- name: ListHiddenShowsFor :many
SELECT * FROM continue_hidden_shows
WHERE user_id = sqlc.arg(user_id) AND show_id IN (sqlc.slice(show_ids));

-- name: ListWaitingPlexSendsFor :many
-- The marks still waiting to go to Plex for some items, which a change
-- replaces or drops and its Undo puts back.
SELECT * FROM plex_send_queue
WHERE status = 'waiting' AND user_id = sqlc.arg(user_id) AND item_type = sqlc.arg(item_type)
  AND item_id IN (sqlc.slice(item_ids));

-- name: RestoreWatchGuard :exec
-- Puts a guard back as it was before a change that Undo takes back.
INSERT OR REPLACE INTO watch_guards (user_id, item_type, item_id, owner, revision, import_run, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: DeleteWatchGuard :exec
DELETE FROM watch_guards WHERE user_id = ? AND item_type = ? AND item_id = ?;

-- name: RestoreHiddenShow :exec
-- Puts back a show's place off Continue watching, while the show is here.
INSERT OR REPLACE INTO continue_hidden_shows (user_id, show_id, hidden_at)
SELECT sqlc.arg(user_id), s.id, sqlc.arg(hidden_at) FROM shows s WHERE s.id = sqlc.arg(show_id);

-- name: DeleteHiddenShow :exec
DELETE FROM continue_hidden_shows WHERE user_id = ? AND show_id = ?;

-- name: RestorePlexSend :exec
-- Puts back a mark that was waiting to go to Plex, while the person is
-- still linked to the same Plex person with sending on. A newer row
-- waiting for the item wins.
INSERT OR IGNORE INTO plex_send_queue (connection_id, user_id, plex_user_id, item_type, item_id, kind, revision,
    changed_at, queued_at, due_at, attempts, attempted_at, attempt_views, outcome)
SELECT l.connection_id, l.user_id, l.plex_user_id, sqlc.arg(item_type), sqlc.arg(item_id), sqlc.arg(kind), sqlc.arg(revision),
    sqlc.arg(changed_at), sqlc.arg(queued_at), sqlc.arg(due_at), sqlc.arg(attempts), sqlc.arg(attempted_at),
    sqlc.arg(attempt_views), sqlc.arg(outcome)
FROM plex_user_links l
WHERE l.connection_id = sqlc.arg(connection_id) AND l.user_id = sqlc.arg(user_id)
  AND l.plex_user_id = sqlc.arg(plex_user_id) AND l.send_watched = 1;

-- name: GetMediaListEntry :one
SELECT * FROM media_list_entries WHERE list_id = ? AND rank = ?;

-- name: RestoreWatchlistEntry :execrows
-- Puts a title back on a watchlist at its place, while the watchlist is
-- here and nothing else holds that place.
INSERT OR IGNORE INTO media_list_entries (list_id, rank, media_type, tmdb_id, imdb_id, title, year, poster_path, added_at)
SELECT l.id, sqlc.arg(rank), sqlc.arg(media_type), sqlc.narg(tmdb_id), sqlc.narg(imdb_id), sqlc.arg(title), sqlc.narg(year),
    sqlc.narg(poster_path), sqlc.narg(added_at)
FROM media_lists l WHERE l.id = sqlc.arg(list_id) AND l.source_kind = 'watchlist';
