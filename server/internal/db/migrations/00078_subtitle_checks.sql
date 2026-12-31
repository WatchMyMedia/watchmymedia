-- +goose Up
-- What checking a subtitle's timing against its video found, for the ones
-- from outside it: files beside the video and downloads that aren't an exact
-- match. There is one row a track, so a subtitle is checked once, and again
-- only when what it was made from changed: file_size is the video's size,
-- subtitle_size and subtitle_mtime (Unix nanoseconds) the subtitle's, and
-- method the version of the checking itself, 0 for a track that wasn't
-- checked yet and only has a choice made for it.
--
-- track_key names the track as subtitle_timing does. answer is in_step,
-- corrected, not_sure or not_this; reference is what it was found by (text,
-- download or picture). tried lists the references there were, for one that
-- is not sure: it is checked again when there is another. base is the
-- correction served, 0 for the subtitle as it came. use_original is an
-- admin's choice of the subtitle as it came over the correction.
CREATE TABLE subtitle_checks (
    file_id        INTEGER NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
    track_key      TEXT NOT NULL,
    file_size      INTEGER NOT NULL,
    subtitle_size  INTEGER NOT NULL,
    subtitle_mtime INTEGER NOT NULL,
    method         INTEGER NOT NULL,
    answer         TEXT NOT NULL CHECK (answer IN ('in_step', 'corrected', 'not_sure', 'not_this')),
    reference      TEXT NOT NULL DEFAULT '',
    tried          TEXT NOT NULL DEFAULT '',
    base           INTEGER NOT NULL DEFAULT 0,
    use_original   INTEGER NOT NULL DEFAULT 0,
    checked_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (file_id, track_key)
);

-- Every correction a track was given, numbered from 1: each time is
-- multiplied by speed and then shift_ms is added. They are kept when another
-- takes their place, because a play and an offline download keep the version
-- they started with, and people's own timings belong to the version they
-- were made on. subtitle_size and subtitle_mtime are the subtitle's that it
-- was made for: put onto another one it would be wrong.
CREATE TABLE subtitle_corrections (
    file_id        INTEGER NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
    track_key      TEXT NOT NULL,
    base           INTEGER NOT NULL CHECK (base > 0),
    speed          REAL NOT NULL,
    shift_ms       INTEGER NOT NULL,
    subtitle_size  INTEGER NOT NULL,
    subtitle_mtime INTEGER NOT NULL,
    PRIMARY KEY (file_id, track_key, base)
);

-- A timing someone saved applies on top of the version of the track it was
-- made on (base), and only there: 2 s found by hand on a subtitle that was
-- 2 s off would put the corrected one 2 s off again. The timings saved until
-- now were made on subtitles as they came, base 0.
ALTER TABLE subtitle_timing ADD COLUMN base INTEGER NOT NULL DEFAULT 0;
DROP INDEX subtitle_timing_person_idx;
DROP INDEX subtitle_timing_shared_idx;
CREATE UNIQUE INDEX subtitle_timing_person_idx ON subtitle_timing (file_id, track_key, base, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX subtitle_timing_shared_idx ON subtitle_timing (file_id, track_key, base) WHERE user_id IS NULL;

-- The frame rate of the video a download was made for, as its uploader gave
-- it; 0 when not known, as for every one downloaded until now.
ALTER TABLE downloaded_subtitles ADD COLUMN fps REAL NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE downloaded_subtitles DROP COLUMN fps;
DELETE FROM subtitle_timing WHERE base != 0;
DROP INDEX subtitle_timing_person_idx;
DROP INDEX subtitle_timing_shared_idx;
ALTER TABLE subtitle_timing DROP COLUMN base;
CREATE UNIQUE INDEX subtitle_timing_person_idx ON subtitle_timing (file_id, track_key, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX subtitle_timing_shared_idx ON subtitle_timing (file_id, track_key) WHERE user_id IS NULL;
DROP TABLE subtitle_corrections;
DROP TABLE subtitle_checks;
