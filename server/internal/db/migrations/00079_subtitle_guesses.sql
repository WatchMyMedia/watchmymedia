-- +goose Up
-- The subtitles the server downloaded on a guess: automatic download found
-- no exact match for the file and took the best of the others, for the
-- timing check to say whether it fits. There is a row for each before it is
-- downloaded, and it stays when the download is deleted: a file gets two for
-- a language, ever, and never the same one twice. language is the provider's
-- name for the one that was looked for.
CREATE TABLE subtitle_guesses (
    file_id          INTEGER NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
    provider         TEXT NOT NULL,
    provider_file_id TEXT NOT NULL,
    language         TEXT NOT NULL,
    guessed_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (file_id, provider, provider_file_id)
);

-- +goose Down
DROP TABLE subtitle_guesses;
