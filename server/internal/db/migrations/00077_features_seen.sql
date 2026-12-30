-- +goose Up
-- What an admin has seen of the server's features, as three versions of the
-- server: the one Setup & features was last opened on (page), the one
-- whose note on Home of new features was last put away (strip), and the
-- one whose steps on Home of setup left to do were last put away
-- (setup_strip). A feature newer than what an admin has seen is marked New
-- for them, so it is kept with the account and every browser of theirs
-- agrees. An account made from now on starts with the first two at the
-- version that made it, since nothing it had then is new to the account,
-- and the third at '': a new admin has setup's steps left to do. One there
-- already has '' in all three, which the web reads as never.
ALTER TABLE users ADD COLUMN features_seen_page TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN features_seen_strip TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN features_seen_setup_strip TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN features_seen_setup_strip;
ALTER TABLE users DROP COLUMN features_seen_strip;
ALTER TABLE users DROP COLUMN features_seen_page;
