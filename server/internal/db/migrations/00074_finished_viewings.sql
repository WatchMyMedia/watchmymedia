-- +goose Up
-- The index the statistics read a period's plays from, with whether each was
-- watched to the end, for how many of a title's viewings were finished.
-- Without it that one column would open the row of every play of the period.
-- It is last, so what the index was read for before is read as it was.
DROP INDEX plays_stats_idx;
CREATE INDEX plays_stats_idx ON plays (started_at, user_id, history_item_id, show_id, device_id, item_type, mode, played_ms, group_latest, stopped_at, library_id, completed);

-- +goose Down
DROP INDEX plays_stats_idx;
CREATE INDEX plays_stats_idx ON plays (started_at, user_id, history_item_id, show_id, device_id, item_type, mode, played_ms, group_latest, stopped_at, library_id);
