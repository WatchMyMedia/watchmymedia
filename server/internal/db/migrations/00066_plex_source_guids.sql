-- +goose Up
-- The Plex item's own ID (its guid, such as plex://movie/…) beside the
-- identity recorded for its rating key. Plex refreshing an item's details
-- (an IMDb ID found, the show's numbering set) changes that identity but not
-- this ID, and a sync then takes the new details instead of skipping the
-- item from then on. Empty for rows recorded before it was kept, until a
-- sync records it.
ALTER TABLE plex_source_items ADD COLUMN guid TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE plex_source_items DROP COLUMN guid;
