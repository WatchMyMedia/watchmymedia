-- +goose Up
-- What is watched live, as one total for each channel and day: which channels
-- are used, and whether there are tuners enough. Who watched and which
-- programs were on are never written, here or anywhere: a Live TV session is
-- dropped when it ends, and the history has nothing of it.
--
-- viewings are those as long as the shortest play the history keeps, and
-- played_ms is their time, on the day it was watched. refused is how often
-- someone chose the channel and every tuner was in use.
--
-- The channel's number and name are as they last were that day, and there is
-- no foreign key: a tuner that is removed takes its channels with it, not
-- what was watched of them.
CREATE TABLE live_tv_daily (
    local_day  TEXT NOT NULL,
    channel_id TEXT NOT NULL,
    number     TEXT NOT NULL,
    name       TEXT NOT NULL,
    viewings   INTEGER NOT NULL DEFAULT 0,
    played_ms  INTEGER NOT NULL DEFAULT 0,
    refused    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (local_day, channel_id)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE live_tv_daily;
