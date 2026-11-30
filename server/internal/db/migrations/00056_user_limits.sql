-- +goose Up
-- What each person can watch. A person with no user_limits row has no
-- limits and sees the whole library, as everyone did before. Admins never
-- have one: an admin manages everything, so a limit would only be theatre.
--
-- Four parts. Two decide which files exist for the person: the folders
-- they can watch from and the highest quality. Two decide which titles:
-- the ratings they can watch, then titles allowed or hidden by name, which
-- win over the rating but never bring back a title with no file left.
CREATE TABLE user_limits (
    user_id       INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    -- 1: every folder, now and later. 0: only the folders ticked in
    -- user_limit_folders; a folder with no row there is undecided, and
    -- counts as not ticked, so a folder added later starts kept back.
    all_folders   INTEGER NOT NULL DEFAULT 1,
    -- The highest quality, in the words titles show; '' is no limit.
    max_quality   TEXT NOT NULL DEFAULT '' CHECK (max_quality IN ('', '4K', '1080p', '720p', 'SD')),
    -- 1: files above max_quality are offered and converted down as they
    -- play. 0: they don't exist for the person.
    convert_above INTEGER NOT NULL DEFAULT 0,
    -- The band the admin chose ('' is no rating limit, custom is chosen
    -- rating by rating). movie_ratings and show_ratings hold the US
    -- certifications allowed, comma separated; NULL is no limit.
    rating_band   TEXT NOT NULL DEFAULT '' CHECK (rating_band IN ('', 'littleKids', 'olderKids', 'teens', 'custom')),
    movie_ratings TEXT,
    show_ratings  TEXT,
    -- Titles TMDB has no US rating for, unmatched files and recordings are
    -- shown unless this is 1.
    hide_unrated  INTEGER NOT NULL DEFAULT 0,
    -- Live TV for this person, checked beside the household's switch.
    live_tv       INTEGER NOT NULL DEFAULT 1,
    -- Goes up with every save, so a second admin saving at once is told.
    version       INTEGER NOT NULL DEFAULT 1,
    saved_by      INTEGER REFERENCES users(id) ON DELETE SET NULL,
    saved_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- Each folder an admin has decided on for a person with chosen folders.
CREATE TABLE user_limit_folders (
    user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    folder_id INTEGER NOT NULL REFERENCES library_folders(id) ON DELETE CASCADE,
    allowed   INTEGER NOT NULL,
    PRIMARY KEY (user_id, folder_id)
) WITHOUT ROWID;

-- Titles allowed or hidden by name, held by TMDB id so the choice survives
-- a re-scan, a re-match and a folder moving between libraries, and covers
-- the same title in two libraries.
CREATE TABLE user_limit_titles (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind    TEXT NOT NULL CHECK (kind IN ('movie', 'show')),
    tmdb_id INTEGER NOT NULL,
    allow   INTEGER NOT NULL,
    PRIMARY KEY (user_id, kind, tmdb_id)
) WITHOUT ROWID;

-- Every movie, show and episode a person with limits can see, derived from
-- the three tables above and the library and rebuilt whenever either
-- changes; never edited otherwise. It lists what is visible rather than
-- what is hidden so that a title the scanner adds is absent for the person
-- until the rebuild has decided on it, rather than shown until then.
-- Queries that cut rows to size in SQL probe it for people with limits.
CREATE TABLE user_visible_titles (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind    TEXT NOT NULL CHECK (kind IN ('movie', 'show', 'episode')),
    item_id INTEGER NOT NULL,
    PRIMARY KEY (user_id, kind, item_id)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE user_visible_titles;
DROP TABLE user_limit_titles;
DROP TABLE user_limit_folders;
DROP TABLE user_limits;
