-- name: GetUserLimits :one
SELECT * FROM user_limits WHERE user_id = ?;

-- name: ListUserLimits :many
SELECT * FROM user_limits ORDER BY user_id;

-- name: InsertUserLimits :exec
INSERT INTO user_limits (user_id, all_folders, max_quality, convert_above, rating_band, movie_ratings, show_ratings, hide_unrated, live_tv, version, saved_by, saved_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));

-- name: UpdateUserLimits :execrows
UPDATE user_limits
SET all_folders = ?, max_quality = ?, convert_above = ?, rating_band = ?, movie_ratings = ?, show_ratings = ?,
    hide_unrated = ?, live_tv = ?, version = version + 1, saved_by = ?, saved_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE user_id = ? AND version = ?;

-- name: TouchUserLimits :exec
UPDATE user_limits SET version = version + 1, saved_by = ?, saved_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE user_id = ?;

-- name: DeleteUserLimits :exec
DELETE FROM user_limits WHERE user_id = ?;

-- name: ListUserLimitFolders :many
SELECT folder_id, allowed FROM user_limit_folders WHERE user_id = ? ORDER BY folder_id;

-- name: DeleteUserLimitFolders :exec
DELETE FROM user_limit_folders WHERE user_id = ?;

-- name: InsertUserLimitFolder :exec
INSERT INTO user_limit_folders (user_id, folder_id, allowed) VALUES (?, ?, ?);

-- name: ListUserLimitTitles :many
SELECT kind, tmdb_id, allow FROM user_limit_titles WHERE user_id = ? ORDER BY kind, tmdb_id;

-- name: DeleteUserLimitTitles :exec
DELETE FROM user_limit_titles WHERE user_id = ?;

-- name: UpsertUserLimitTitle :exec
INSERT INTO user_limit_titles (user_id, kind, tmdb_id, allow) VALUES (?, ?, ?, ?)
ON CONFLICT (user_id, kind, tmdb_id) DO UPDATE SET allow = excluded.allow;

-- name: DeleteUserLimitTitle :exec
DELETE FROM user_limit_titles WHERE user_id = ? AND kind = ? AND tmdb_id = ?;

-- name: DeleteUserVisibleTitles :exec
DELETE FROM user_visible_titles WHERE user_id = ?;

-- name: InsertUserVisibleTitle :exec
INSERT INTO user_visible_titles (user_id, kind, item_id) VALUES (?, ?, ?);

-- name: ListUserVisibleTitles :many
SELECT kind, item_id FROM user_visible_titles WHERE user_id = ?;

-- name: ListLimitFiles :many
-- Every present file that plays (trailer files apart) with what limits read
-- from it: its path for the folder, its height for the quality, and its
-- movie or episode and show.
SELECT f.id, f.path, f.height, f.movie_id,
       CAST(COALESCE(ef.episode_id, 0) AS INTEGER) AS episode_id,
       CAST(COALESCE(e.show_id, 0) AS INTEGER) AS show_id
FROM media_files f
LEFT JOIN episode_files ef ON ef.media_file_id = f.id
LEFT JOIN episodes e ON e.id = ef.episode_id
WHERE f.status = 'present' AND f.extra_kind IS NULL;

-- name: ListLimitMovies :many
SELECT id, tmdb_id, title, year, poster_path, content_rating FROM movies;

-- name: ListLimitShows :many
SELECT id, tmdb_id, title, year, poster_path, content_rating FROM shows;

-- name: DeleteUserVisibleTitle :exec
DELETE FROM user_visible_titles WHERE user_id = ? AND kind = ? AND item_id = ?;
