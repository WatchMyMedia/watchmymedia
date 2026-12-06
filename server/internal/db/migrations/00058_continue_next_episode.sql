-- +goose Up
-- Continue watching can offer the next episode of a show the person is
-- watching. Such an episode has no watch_state row to hide, so removing
-- its card records the show here instead: it stays off the row until the
-- person plays or marks one of its episodes here (Report and the marks
-- delete the row), or puts it back.
CREATE TABLE continue_hidden_shows (
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    show_id    INTEGER NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
    hidden_at  TEXT NOT NULL,
    PRIMARY KEY (user_id, show_id)
) WITHOUT ROWID;
-- Deleting a show (with its library) finds its rows by this.
CREATE INDEX continue_hidden_shows_show_idx ON continue_hidden_shows (show_id);

-- A new season's first episode is offered whenever it arrives, however
-- long ago the person finished the season before it. Continue watching
-- finds the shows that had one arrive lately by this index: announced
-- arrivals only, since a quiet one (an old file found, a library added)
-- is no new season.
CREATE INDEX episode_arrivals_premiere_idx ON episode_arrivals (arrived_at)
    WHERE quiet = 0 AND number = 1 AND season > 1;

-- +goose Down
DROP INDEX episode_arrivals_premiere_idx;
DROP INDEX continue_hidden_shows_show_idx;
DROP TABLE continue_hidden_shows;
