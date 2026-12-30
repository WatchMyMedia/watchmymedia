-- +goose Up
-- What an admin has seen of the server's features, as two versions of the
-- server: the one Setup & features was last opened on (page), and the one
-- whose note on Home was last put away (strip). A feature newer than what
-- an admin has seen is marked New for them, so it is kept with the account
-- and every browser of theirs agrees. An account made from now on starts
-- with both at the version that made it; one there already has '', which
-- the web reads as never opened.
ALTER TABLE users ADD COLUMN features_seen_page TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN features_seen_strip TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN features_seen_strip;
ALTER TABLE users DROP COLUMN features_seen_page;
