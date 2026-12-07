-- name: ListTitleRatings :many
-- A title's stored review scores, every source, for its page.
SELECT source, value, score, votes, url FROM title_ratings
WHERE media_type = sqlc.arg(media_type) AND tmdb_id = sqlc.arg(tmdb_id);

-- name: ListRatingsToFetch :many
-- The titles in the libraries whose scores MDBList has never been asked
-- for, newest first, then those due again, oldest due first. A title in
-- two libraries comes once. released is the movie's release date, or the
-- show's latest air date, which set when it is due next.
SELECT media_type, tmdb_id, CAST(released AS TEXT) AS released, CAST(due AS TEXT) AS due FROM (
    SELECT 'movie' AS media_type, m.tmdb_id, MAX(COALESCE(m.release_date, '')) AS released, COALESCE(rf.next_at, '') AS due
    FROM movies m
    LEFT JOIN title_ratings_fetches rf ON rf.media_type = 'movie' AND rf.tmdb_id = m.tmdb_id
    WHERE rf.next_at IS NULL OR rf.next_at <= sqlc.arg(now)
    GROUP BY m.tmdb_id
    UNION ALL
    SELECT 'show' AS media_type, s.tmdb_id, MAX(COALESCE(s.last_air_date, s.first_air_date, '')) AS released, COALESCE(rf.next_at, '') AS due
    FROM shows s
    LEFT JOIN title_ratings_fetches rf ON rf.media_type = 'show' AND rf.tmdb_id = s.tmdb_id
    WHERE rf.next_at IS NULL OR rf.next_at <= sqlc.arg(now)
    GROUP BY s.tmdb_id
)
ORDER BY due != '', due, released DESC
LIMIT sqlc.arg(max_rows);

-- name: ListTMDBScoresToFetch :many
-- ListRatingsToFetch for TMDB's own score and vote count, on the same
-- schedule and kept apart from it, since it is fetched with scores off too.
SELECT media_type, tmdb_id, CAST(released AS TEXT) AS released, CAST(due AS TEXT) AS due FROM (
    SELECT 'movie' AS media_type, m.tmdb_id, MAX(COALESCE(m.release_date, '')) AS released, COALESCE(rf.tmdb_next_at, '') AS due
    FROM movies m
    LEFT JOIN title_ratings_fetches rf ON rf.media_type = 'movie' AND rf.tmdb_id = m.tmdb_id
    WHERE rf.tmdb_next_at IS NULL OR rf.tmdb_next_at <= sqlc.arg(now)
    GROUP BY m.tmdb_id
    UNION ALL
    SELECT 'show' AS media_type, s.tmdb_id, MAX(COALESCE(s.last_air_date, s.first_air_date, '')) AS released, COALESCE(rf.tmdb_next_at, '') AS due
    FROM shows s
    LEFT JOIN title_ratings_fetches rf ON rf.media_type = 'show' AND rf.tmdb_id = s.tmdb_id
    WHERE rf.tmdb_next_at IS NULL OR rf.tmdb_next_at <= sqlc.arg(now)
    GROUP BY s.tmdb_id
)
ORDER BY due != '', due, released DESC
LIMIT sqlc.arg(max_rows);

-- name: ListTitleScores :many
-- A title's page: its stored scores and when MDBList was last asked for
-- them, in one read. No rows, or a NULL fetched_at, is a title never
-- asked for; a row with a NULL source is one asked for that has none.
SELECT rf.fetched_at, r.source, r.value, r.votes, r.url
FROM title_ratings_fetches rf
LEFT JOIN title_ratings r ON r.media_type = rf.media_type AND r.tmdb_id = rf.tmdb_id
WHERE rf.media_type = sqlc.arg(media_type) AND rf.tmdb_id = sqlc.arg(tmdb_id);

-- name: PostponeRatings :exec
-- Puts a title's next fetch off without recording one: MDBList's reply
-- about it couldn't be read, so the titles after it in the order go first.
INSERT INTO title_ratings_fetches (media_type, tmdb_id, next_at)
VALUES (sqlc.arg(media_type), sqlc.arg(tmdb_id), sqlc.arg(next_at))
ON CONFLICT (media_type, tmdb_id) DO UPDATE SET next_at = excluded.next_at;

-- name: DeleteTitleRatings :exec
DELETE FROM title_ratings WHERE media_type = sqlc.arg(media_type) AND tmdb_id = sqlc.arg(tmdb_id);

-- name: InsertTitleRating :exec
INSERT INTO title_ratings (media_type, tmdb_id, source, value, score, votes, url)
VALUES (sqlc.arg(media_type), sqlc.arg(tmdb_id), sqlc.arg(source), sqlc.arg(value), sqlc.arg(score), sqlc.arg(votes), sqlc.arg(url));

-- name: SetRatingsFetched :exec
-- Records a fetch from MDBList and the title's lead score, keeping when
-- TMDB's score was fetched.
INSERT INTO title_ratings_fetches (media_type, tmdb_id, fetched_at, next_at, missing, lead_source, lead_value)
VALUES (sqlc.arg(media_type), sqlc.arg(tmdb_id), sqlc.arg(fetched_at), sqlc.arg(next_at), sqlc.arg(missing), sqlc.narg(lead_source), sqlc.narg(lead_value))
ON CONFLICT (media_type, tmdb_id) DO UPDATE SET fetched_at = excluded.fetched_at, next_at = excluded.next_at,
    missing = excluded.missing, lead_source = excluded.lead_source, lead_value = excluded.lead_value;

-- name: SetTMDBScoreFetched :exec
-- Records a fetch of TMDB's score, keeping MDBList's.
INSERT INTO title_ratings_fetches (media_type, tmdb_id, tmdb_fetched_at, tmdb_next_at)
VALUES (sqlc.arg(media_type), sqlc.arg(tmdb_id), sqlc.arg(fetched_at), sqlc.arg(next_at))
ON CONFLICT (media_type, tmdb_id) DO UPDATE SET tmdb_fetched_at = excluded.tmdb_fetched_at, tmdb_next_at = excluded.tmdb_next_at;

-- name: SetMovieTMDBScore :exec
-- TMDB's average and vote count for every library's copy of a movie.
UPDATE movies SET rating = sqlc.arg(rating), rating_votes = sqlc.arg(votes) WHERE tmdb_id = sqlc.arg(tmdb_id);

-- name: SetShowTMDBScore :exec
UPDATE shows SET rating = sqlc.arg(rating), rating_votes = sqlc.arg(votes) WHERE tmdb_id = sqlc.arg(tmdb_id);

-- name: ClearRatingLeads :exec
-- Scores turned off: no card shows one. The scores themselves stay, so
-- turning them on again fetches nothing.
UPDATE title_ratings_fetches SET lead_source = NULL, lead_value = NULL WHERE lead_source IS NOT NULL;

-- name: RecomputeRatingLeads :exec
-- Every title's lead score from its stored scores: the first of the chosen
-- sources it has, sources being them in order between commas
-- (",tomatoes,popcorn,imdb,"). A title has each source once, so the
-- earliest position names one row.
UPDATE title_ratings_fetches SET
    lead_source = (SELECT r.source FROM title_ratings r
        WHERE r.media_type = title_ratings_fetches.media_type AND r.tmdb_id = title_ratings_fetches.tmdb_id
            AND instr(CAST(sqlc.arg(sources) AS TEXT), ',' || r.source || ',') = (SELECT MIN(instr(CAST(sqlc.arg(sources) AS TEXT), ',' || o.source || ',')) FROM title_ratings o
                WHERE o.media_type = r.media_type AND o.tmdb_id = r.tmdb_id AND instr(CAST(sqlc.arg(sources) AS TEXT), ',' || o.source || ',') > 0)),
    lead_value = (SELECT r.value FROM title_ratings r
        WHERE r.media_type = title_ratings_fetches.media_type AND r.tmdb_id = title_ratings_fetches.tmdb_id
            AND instr(CAST(sqlc.arg(sources) AS TEXT), ',' || r.source || ',') = (SELECT MIN(instr(CAST(sqlc.arg(sources) AS TEXT), ',' || o.source || ',')) FROM title_ratings o
                WHERE o.media_type = r.media_type AND o.tmdb_id = r.tmdb_id AND instr(CAST(sqlc.arg(sources) AS TEXT), ',' || o.source || ',') > 0));

-- name: CountRatingSources :many
-- How many titles in the libraries have a score from each source.
SELECT r.source, COUNT(*) AS titles FROM title_ratings r
WHERE (r.media_type = 'movie' AND EXISTS (SELECT 1 FROM movies m WHERE m.tmdb_id = r.tmdb_id))
    OR (r.media_type = 'show' AND EXISTS (SELECT 1 FROM shows s WHERE s.tmdb_id = r.tmdb_id))
GROUP BY r.source;

-- name: GetRatingsOverview :one
-- Settings' summary: the titles in the libraries, how many have been
-- fetched and have a score, when MDBList was last asked and when the next
-- fetched title is due again, how many titles MDBList has no entry for,
-- and how many the last fetch brought scores for. A run stores every
-- title it fetched with the same time, so the last fetch's titles are
-- those with the latest.
SELECT
    (SELECT COUNT(DISTINCT m.tmdb_id) FROM movies m) + (SELECT COUNT(DISTINCT s.tmdb_id) FROM shows s) AS titles,
    (SELECT COUNT(*) FROM title_ratings_fetches rf WHERE rf.fetched_at IS NOT NULL
        AND ((rf.media_type = 'movie' AND EXISTS (SELECT 1 FROM movies m WHERE m.tmdb_id = rf.tmdb_id))
            OR (rf.media_type = 'show' AND EXISTS (SELECT 1 FROM shows s WHERE s.tmdb_id = rf.tmdb_id)))) AS fetched,
    (SELECT COUNT(*) FROM title_ratings_fetches rf WHERE EXISTS (SELECT 1 FROM title_ratings r WHERE r.media_type = rf.media_type AND r.tmdb_id = rf.tmdb_id)
        AND ((rf.media_type = 'movie' AND EXISTS (SELECT 1 FROM movies m WHERE m.tmdb_id = rf.tmdb_id))
            OR (rf.media_type = 'show' AND EXISTS (SELECT 1 FROM shows s WHERE s.tmdb_id = rf.tmdb_id)))) AS with_scores,
    CAST(COALESCE((SELECT MAX(rf.fetched_at) FROM title_ratings_fetches rf), '') AS TEXT) AS last_fetch,
    CAST(COALESCE((SELECT MIN(rf.next_at) FROM title_ratings_fetches rf WHERE rf.next_at IS NOT NULL), '') AS TEXT) AS next_due,
    (SELECT COUNT(*) FROM title_ratings_fetches rf WHERE rf.missing = 1
        AND ((rf.media_type = 'movie' AND EXISTS (SELECT 1 FROM movies m WHERE m.tmdb_id = rf.tmdb_id))
            OR (rf.media_type = 'show' AND EXISTS (SELECT 1 FROM shows s WHERE s.tmdb_id = rf.tmdb_id)))) AS missing,
    (SELECT COUNT(*) FROM title_ratings_fetches rf WHERE rf.fetched_at = (SELECT MAX(f.fetched_at) FROM title_ratings_fetches f)
        AND EXISTS (SELECT 1 FROM title_ratings r WHERE r.media_type = rf.media_type AND r.tmdb_id = rf.tmdb_id)) AS last_fetch_titles;

-- name: CountRatingsDue :one
-- The titles in the libraries whose scores are due by at: never fetched,
-- or due again by then, as ListRatingsToFetch picks them. A title in two
-- libraries counts once.
SELECT
    (SELECT COUNT(DISTINCT m.tmdb_id) FROM movies m
        LEFT JOIN title_ratings_fetches rf ON rf.media_type = 'movie' AND rf.tmdb_id = m.tmdb_id
        WHERE rf.next_at IS NULL OR rf.next_at <= sqlc.arg(at))
    + (SELECT COUNT(DISTINCT s.tmdb_id) FROM shows s
        LEFT JOIN title_ratings_fetches rf ON rf.media_type = 'show' AND rf.tmdb_id = s.tmdb_id
        WHERE rf.next_at IS NULL OR rf.next_at <= sqlc.arg(at)) AS due;

-- name: DeleteRatingsOutsideLibraries :exec
-- The weekly sweep: scores of titles no library holds any more.
DELETE FROM title_ratings
WHERE (media_type = 'movie' AND NOT EXISTS (SELECT 1 FROM movies m WHERE m.tmdb_id = title_ratings.tmdb_id))
    OR (media_type = 'show' AND NOT EXISTS (SELECT 1 FROM shows s WHERE s.tmdb_id = title_ratings.tmdb_id));

-- name: DeleteRatingsFetchesOutsideLibraries :exec
DELETE FROM title_ratings_fetches
WHERE (media_type = 'movie' AND NOT EXISTS (SELECT 1 FROM movies m WHERE m.tmdb_id = title_ratings_fetches.tmdb_id))
    OR (media_type = 'show' AND NOT EXISTS (SELECT 1 FROM shows s WHERE s.tmdb_id = title_ratings_fetches.tmdb_id));
