-- What viewers see of the AI features: recaps, Ask the library's filters,
-- Tonight and questions while watching. Keep this file to ASCII (sqlc
-- swaps parameters by byte offset).

-- name: GetLastFinishedEpisode :one
-- A person's place in a show: the furthest episode they finished outside
-- Specials (the highest season, then episode), as Continue watching reads
-- it. CROSS JOIN starts from the show's episodes rather than everyone's
-- watch state.
SELECT e.id, e.title, se.number AS season_number, e.number AS episode_number
FROM episodes e
CROSS JOIN watch_state w ON w.user_id = sqlc.arg(user_id) AND w.item_type = 'episode' AND w.item_id = e.id
JOIN seasons se ON se.id = e.season_id
WHERE e.show_id = sqlc.arg(show_id) AND w.completed = 1 AND se.number > 0
ORDER BY se.number DESC, e.number DESC
LIMIT 1;

-- name: GetShowLastWatchedAt :one
-- When a person last watched any episode of a show.
SELECT CAST(COALESCE(MAX(w.updated_at), '') AS TEXT) AS last_watched_at
FROM episodes e
CROSS JOIN watch_state w ON w.user_id = sqlc.arg(user_id) AND w.item_type = 'episode' AND w.item_id = e.id
WHERE e.show_id = sqlc.arg(show_id);

-- name: ListShowStoryEpisodes :many
-- A show's episodes outside Specials, in order, with their summaries: what
-- a recap and a question about an episode read up to a place.
SELECT e.id, se.number AS season_number, e.number AS episode_number, e.title, e.overview, e.air_date
FROM episodes e
JOIN seasons se ON se.id = e.season_id
WHERE e.show_id = ? AND se.number > 0
ORDER BY se.number, e.number;

-- name: GetRecap :one
SELECT * FROM ai_recaps
WHERE show_tmdb_id = ? AND season_number = ? AND episode_number = ? AND language = ?;

-- name: PutRecap :exec
INSERT INTO ai_recaps (show_tmdb_id, season_number, episode_number, language, story, last_time, summaries, made_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (show_tmdb_id, season_number, episode_number, language) DO UPDATE
SET story = excluded.story, last_time = excluded.last_time, summaries = excluded.summaries, made_at = excluded.made_at;

-- name: DeleteRecap :execrows
DELETE FROM ai_recaps
WHERE show_tmdb_id = ? AND season_number = ? AND episode_number = ? AND language = ?;

-- name: CountRecaps :one
SELECT COUNT(*) FROM ai_recaps;

-- name: ListShowEpisodeRuntimes :many
-- Each show's usual episode length in a library: the average of the
-- lengths TMDB gives, for the library's filter by length.
SELECT e.show_id, CAST(AVG(e.runtime_min) AS INTEGER) AS runtime_min
FROM shows s
CROSS JOIN episodes e ON e.show_id = s.id
WHERE s.library_id = ? AND e.runtime_min > 0
GROUP BY e.show_id;

-- name: FindCastByName :many
-- People in the library's billed cast whose name is this one, ignoring
-- case, with how many titles each is in, the most first.
SELECT c.person_id, CAST(MAX(c.name) AS TEXT) AS name, COUNT(*) AS titles FROM (
    SELECT mc.person_id, mc.name FROM movie_cast mc WHERE mc.name = CAST(sqlc.arg(wanted) AS TEXT) COLLATE NOCASE
    UNION ALL
    SELECT sc.person_id, sc.name FROM show_cast sc WHERE sc.name = CAST(sqlc.arg(wanted) AS TEXT) COLLATE NOCASE
) AS c
GROUP BY c.person_id
ORDER BY titles DESC, c.person_id
LIMIT 5;

-- name: GetCastPerson :one
-- A person in the library's billed cast, by TMDB's person ID: their name.
SELECT c.name FROM (
    SELECT mc.name FROM movie_cast mc INDEXED BY movie_cast_person_idx WHERE mc.person_id = CAST(sqlc.arg(person) AS INTEGER)
    UNION ALL
    SELECT sc.name FROM show_cast sc INDEXED BY show_cast_person_idx WHERE sc.person_id = CAST(sqlc.arg(person) AS INTEGER)
) AS c
LIMIT 1;

-- name: ListMovieCastFor :many
SELECT person_id, name, character, profile_path FROM movie_cast WHERE movie_id = ? ORDER BY billing;

-- name: ListShowCastFor :many
SELECT person_id, name, character, profile_path FROM show_cast WHERE show_id = ? ORDER BY billing;

-- name: ListFinishedTitles :many
-- The titles a person finished lately, newest first: movies they finished,
-- and shows with an episode they finished, each once, at its latest. From
-- the person's own watch state by its time.
SELECT kind, id, CAST(at AS TEXT) AS at FROM (
    SELECT 'movie' AS kind, w.item_id AS id, MAX(w.updated_at) AS at
    FROM watch_state w
    WHERE w.user_id = sqlc.arg(user_id) AND w.item_type = 'movie' AND w.completed = 1
    GROUP BY w.item_id
    UNION ALL
    SELECT 'show' AS kind, e.show_id AS id, MAX(w.updated_at) AS at
    FROM watch_state w
    CROSS JOIN episodes e ON e.id = w.item_id
    WHERE w.user_id = sqlc.arg(user_id) AND w.item_type = 'episode' AND w.completed = 1
    GROUP BY e.show_id
)
ORDER BY at DESC
LIMIT sqlc.arg(max_titles);

-- name: GetTonightList :one
-- A person's Tonight row's list.
SELECT * FROM media_lists WHERE owner_id = ? AND source_kind = 'tonight' ORDER BY id LIMIT 1;

-- name: GetTonight :one
SELECT * FROM ai_tonight WHERE user_id = ?;

-- name: AnswerTonight :exec
-- The person answered the offer (turned Tonight on, or Not now), and the
-- list its row is while it is on.
INSERT INTO ai_tonight (user_id, answered, list_id) VALUES (sqlc.arg(user_id), 1, sqlc.narg(list_id))
ON CONFLICT (user_id) DO UPDATE SET answered = 1, list_id = excluded.list_id;

-- name: SetTonightPicked :exec
UPDATE ai_tonight
SET day = sqlc.arg(day), evening = sqlc.arg(evening), picked_at = sqlc.arg(picked_at), shortlist = sqlc.arg(shortlist),
    finished = sqlc.arg(finished), tried_day = sqlc.arg(day), failure = NULL
WHERE user_id = sqlc.arg(user_id);

-- name: SetTonightFailed :exec
UPDATE ai_tonight SET tried_day = sqlc.arg(tried_day), failure = sqlc.arg(failure) WHERE user_id = sqlc.arg(user_id);

-- name: ClearTonight :exec
-- Tonight turned off: its picks go, and the offer stays answered.
UPDATE ai_tonight
SET list_id = NULL, day = '', evening = 0, picked_at = NULL, shortlist = 0, finished = 0, tried_day = '', failure = NULL
WHERE user_id = ?;

-- name: DeleteTonightPicks :exec
DELETE FROM ai_tonight_picks WHERE user_id = ?;

-- name: InsertTonightPick :exec
INSERT INTO ai_tonight_picks (user_id, rank, media_type, tmdb_id, reason) VALUES (?, ?, ?, ?, ?);

-- name: ListTonightPicks :many
SELECT * FROM ai_tonight_picks WHERE user_id = ? ORDER BY rank;

-- name: DeleteTonightAsks :exec
DELETE FROM ai_tonight_asks WHERE user_id = ?;

-- name: InsertTonightAsk :exec
INSERT INTO ai_tonight_asks (user_id, rank, media_type, tmdb_id, title, year, overview, poster_path, reason)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListTonightAsks :many
SELECT * FROM ai_tonight_asks WHERE user_id = ? ORDER BY rank;
