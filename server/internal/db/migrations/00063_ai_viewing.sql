-- +goose Up
-- What viewers see of the AI features that is kept: recaps, and each
-- person's Tonight row. Questions while watching and Ask the library keep
-- nothing: their questions, pictures and answers are not stored.
--
-- A recap is kept by the show's TMDB id and the place it goes up to (the
-- season and episode numbers), in one language, so it outlives a library
-- moved or the show matched again, and everyone at that place reads the
-- same one, whoever's key made it. It holds the story as the model wrote
-- it and how many episode summaries it was made from.
CREATE TABLE ai_recaps (
    show_tmdb_id   INTEGER NOT NULL,
    season_number  INTEGER NOT NULL,
    episode_number INTEGER NOT NULL,
    language       TEXT NOT NULL,
    story          TEXT NOT NULL,
    last_time      TEXT NOT NULL,
    summaries      INTEGER NOT NULL,
    made_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (show_tmdb_id, season_number, episode_number, language)
);

-- Each person's Tonight: whether they answered the offer to turn it on
-- (answered, which Not now sets too, so the offer isn't made again), the
-- list its row is (a media_lists row of kind tonight, owned by them), and
-- the last picks: the day they were made for, whether for an evening, when,
-- and how many titles they were picked from. tried_day is the last day a
-- try was made, so a day whose try failed isn't tried again until the
-- next, and failure is why it failed, as the API words it (JSON), until a
-- try works. The person's switch itself is the AI core's.
CREATE TABLE ai_tonight (
    user_id     INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    answered    INTEGER NOT NULL DEFAULT 0 CHECK (answered IN (0, 1)),
    list_id     INTEGER REFERENCES media_lists(id) ON DELETE SET NULL,
    day         TEXT NOT NULL DEFAULT '',
    evening     INTEGER NOT NULL DEFAULT 0 CHECK (evening IN (0, 1)),
    picked_at   TEXT,
    shortlist   INTEGER NOT NULL DEFAULT 0,
    finished    INTEGER NOT NULL DEFAULT 0,
    tried_day   TEXT NOT NULL DEFAULT '',
    failure     TEXT
);

-- The picks, in order, each with the reason the model gave. A pick names
-- its title by TMDB id, as the list's entries do, so the row's cards are
-- matched to the library as any list's are.
CREATE TABLE ai_tonight_picks (
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rank       INTEGER NOT NULL,
    media_type TEXT NOT NULL CHECK (media_type IN ('movie', 'tv')),
    tmdb_id    INTEGER NOT NULL,
    reason     TEXT NOT NULL,
    PRIMARY KEY (user_id, rank)
);

-- Titles worth asking for, which the library lacks: what TMDB said of each
-- when it was looked up, and the reason the model gave. Where each request
-- stands is read when the row is.
CREATE TABLE ai_tonight_asks (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rank        INTEGER NOT NULL,
    media_type  TEXT NOT NULL CHECK (media_type IN ('movie', 'tv')),
    tmdb_id     INTEGER NOT NULL,
    title       TEXT NOT NULL,
    year        INTEGER NOT NULL DEFAULT 0,
    overview    TEXT NOT NULL DEFAULT '',
    poster_path TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL,
    PRIMARY KEY (user_id, rank)
);

-- Ask the library finds the people a question names in the billed cast by
-- name, ignoring case: without these it read every cast row of the library
-- for each name.
CREATE INDEX movie_cast_name_idx ON movie_cast(name COLLATE NOCASE);
CREATE INDEX show_cast_name_idx ON show_cast(name COLLATE NOCASE);

-- +goose Down
DROP INDEX show_cast_name_idx;
DROP INDEX movie_cast_name_idx;
DROP TABLE ai_tonight_asks;
DROP TABLE ai_tonight_picks;
DROP TABLE ai_tonight;
DROP TABLE ai_recaps;
