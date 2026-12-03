-- +goose Up
-- A sort title an admin sets on one movie or show: what it is listed as
-- when titles sort by name, used as typed, so "The Tonight Show" can sort
-- under T while the server leaves out articles, or a film series can sort
-- in story order. Empty is none: the title sorts by the server's rule.
-- The upserts from TMDB never write it, so a refresh keeps it; Fix match
-- to another title makes a new row, which starts without one.
ALTER TABLE movies ADD COLUMN sort_title TEXT NOT NULL DEFAULT '';
ALTER TABLE shows ADD COLUMN sort_title TEXT NOT NULL DEFAULT '';
-- The few titles with one are read on every sort by name.
CREATE INDEX movies_sort_title_idx ON movies (id, sort_title) WHERE sort_title <> '';
CREATE INDEX shows_sort_title_idx ON shows (id, sort_title) WHERE sort_title <> '';

-- +goose Down
DROP INDEX shows_sort_title_idx;
DROP INDEX movies_sort_title_idx;
ALTER TABLE shows DROP COLUMN sort_title;
ALTER TABLE movies DROP COLUMN sort_title;
