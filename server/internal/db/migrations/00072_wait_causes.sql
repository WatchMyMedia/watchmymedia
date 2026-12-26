-- +goose Up
-- What a wait was down to, kept with it. When a player waits, the server
-- holds what says why: whether the stream it is making was ahead of the
-- viewer, and how fast the link was against what the stream needs
-- (internal/activity, cause.go). Both were dropped when the play ended.
--
-- cause is 'server' (the stream being made was not ahead of the viewer),
-- 'connection' (the link was slower than the stream needs) or '', not known,
-- which every wait from before is. link_bps and needs_bps are the two rates
-- it was told from, NULL when not known.
ALTER TABLE play_events ADD COLUMN cause TEXT NOT NULL DEFAULT '';
ALTER TABLE play_events ADD COLUMN link_bps INTEGER;
ALTER TABLE play_events ADD COLUMN needs_bps INTEGER;

-- A sitting's counted waiting, by cause, and the cause most of it had; then
-- the same for the viewing, on its newest play, as its waits are. They are
-- written once, when the play ends.
ALTER TABLE plays ADD COLUMN waited_server_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE plays ADD COLUMN waited_connection_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE plays ADD COLUMN cause TEXT NOT NULL DEFAULT '';
ALTER TABLE plays ADD COLUMN group_cause TEXT NOT NULL DEFAULT '';

-- The transcoding worker that made the play's stream, by name; '' for this
-- server. It was known only while the play ran.
ALTER TABLE plays ADD COLUMN machine TEXT NOT NULL DEFAULT '';

-- The playback statistics and the devices' figures read finished plays only,
-- a period at a time: how each started and waited, on what and from where,
-- what it sent and which machine made it. All of that is here, so neither
-- reads a row; nor does a library's daily series, which the daily totals
-- can't give. A running play is not in it, so its reports write nothing
-- here until it ends.
CREATE INDEX plays_playback_idx ON plays (started_at, user_id, library_id, device_id, network, mode, item_type, group_latest,
        played_ms, startup_ms, group_waits, group_waited_ms, group_cause, bytes_sent, machine, stopped_at, local_day)
    WHERE stopped_at IS NOT NULL;

-- The history of what waited is kept to one cause too, so its index holds
-- each viewing's.
DROP INDEX plays_waited_idx;
CREATE INDEX plays_waited_idx ON plays (started_at, id, user_id, history_item_id, device_id, group_waits, group_waited_ms, group_played_ms, group_cause)
    WHERE group_latest = 1 AND group_waits > 0;

-- Why plays were converted is said by device too now, so the reasons' index
-- holds each play's device.
DROP INDEX plays_conversions_idx;
CREATE INDEX plays_conversions_idx ON plays (started_at, user_id, library_id, group_latest, mode, quality, auto, reasons, device_id)
    WHERE mode != 'direct';

-- +goose Down
DROP INDEX plays_waited_idx;
CREATE INDEX plays_waited_idx ON plays (started_at, id, user_id, history_item_id, device_id, group_waits, group_waited_ms, group_played_ms)
    WHERE group_latest = 1 AND group_waits > 0;
DROP INDEX plays_conversions_idx;
CREATE INDEX plays_conversions_idx ON plays (started_at, user_id, library_id, group_latest, mode, quality, auto, reasons)
    WHERE mode != 'direct';
DROP INDEX plays_playback_idx;
ALTER TABLE plays DROP COLUMN machine;
ALTER TABLE plays DROP COLUMN group_cause;
ALTER TABLE plays DROP COLUMN cause;
ALTER TABLE plays DROP COLUMN waited_connection_ms;
ALTER TABLE plays DROP COLUMN waited_server_ms;
ALTER TABLE play_events DROP COLUMN needs_bps;
ALTER TABLE play_events DROP COLUMN link_bps;
ALTER TABLE play_events DROP COLUMN cause;
