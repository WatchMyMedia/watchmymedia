-- +goose Up
-- Review scores from MDBList beside TMDB's: Rotten Tomatoes' critics and
-- audience, IMDb, Metacritic and the rest MDBList gives, fetched with the
-- admin's MDBList key while an admin has them on. Kept by the work (movie
-- or show and its TMDB ID), not the library row, so a title in two
-- libraries, or matched again, keeps its scores. A fetch replaces a
-- title's rows, so a source that drops a score loses it. Every score
-- MDBList sends is kept; which are shown is a setting.
CREATE TABLE title_ratings (
    media_type TEXT    NOT NULL CHECK (media_type IN ('movie', 'show')),
    tmdb_id    INTEGER NOT NULL,
    -- MDBList's name for the source: tomatoes, popcorn, imdb, metacritic.
    source     TEXT    NOT NULL,
    -- In the source's own scale: 92 for RT, 7.8 for IMDb, 4.1 for
    -- Letterboxd.
    value      REAL    NOT NULL,
    -- 0 to 100, for comparing sources.
    score      INTEGER NOT NULL,
    votes      INTEGER NOT NULL DEFAULT 0,
    -- The title's page on the source's site, or '' when MDBList gave none.
    url        TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (media_type, tmdb_id, source)
) WITHOUT ROWID;

-- When each title's scores were fetched, from MDBList and from TMDB, and
-- when they are due again: every 2 days in a title's first 60 days, weekly
-- in its first year, monthly after, and 30 days after MDBList didn't have
-- it (missing). TMDB's own score and vote count (movies.rating and
-- rating_votes) are refreshed on the same schedule whether or not MDBList
-- is, so they keep their own columns.
--
-- lead_source and lead_value are the title's lead score: the first of the
-- admin's chosen sources it has, shown where one score is (cards, search),
-- kept here so a card's query reads it with one lookup by the primary key.
-- They are NULL while scores are off; turning them on, off or changing
-- the order rewrites every row in one statement.
CREATE TABLE title_ratings_fetches (
    media_type      TEXT    NOT NULL CHECK (media_type IN ('movie', 'show')),
    tmdb_id         INTEGER NOT NULL,
    fetched_at      TEXT,
    next_at         TEXT,
    missing         INTEGER NOT NULL DEFAULT 0,
    lead_source     TEXT,
    lead_value      REAL,
    tmdb_fetched_at TEXT,
    tmdb_next_at    TEXT,
    PRIMARY KEY (media_type, tmdb_id)
) WITHOUT ROWID;

-- TMDB's vote count, beside its average in rating, so a 10.0 from three
-- votes can be told from a classic. NULL until the title's score is
-- fetched again.
ALTER TABLE movies ADD COLUMN rating_votes INTEGER;
ALTER TABLE shows ADD COLUMN rating_votes INTEGER;

-- +goose Down
ALTER TABLE shows DROP COLUMN rating_votes;
ALTER TABLE movies DROP COLUMN rating_votes;
DROP TABLE title_ratings_fetches;
DROP TABLE title_ratings;
