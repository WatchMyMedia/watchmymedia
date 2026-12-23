-- +goose Up
-- A sheet of seek thumbnails that ran out of time was recorded as the
-- file's failure, and the file not tried again until it changed, even when
-- the machine was so busy that ffmpeg got almost no CPU. The server now
-- tells a starved sheet from a slow file and records only the slow file.
-- Nothing says which the ones recorded before were, so each is tried once
-- more. Other failures are about the file, and stay.
DELETE FROM trickplay WHERE status = 'failed' AND error LIKE 'sheet % took over %';

-- +goose Down
-- A file without a row is one still to do, which every version makes.
SELECT 1;
