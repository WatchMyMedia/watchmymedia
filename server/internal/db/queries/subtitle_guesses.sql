-- name: ListSubtitleGuesses :many
SELECT * FROM subtitle_guesses WHERE file_id = ? AND provider = ?;

-- name: AddSubtitleGuess :execrows
-- Takes one of a file's guesses for a language, before it is downloaded so
-- that two plays can't both take the last. No row is added past the most
-- there may be, or for a result guessed before.
INSERT INTO subtitle_guesses (file_id, provider, provider_file_id, language)
SELECT sqlc.arg(file_id), sqlc.arg(provider), sqlc.arg(provider_file_id), sqlc.arg(language)
WHERE (SELECT COUNT(*) FROM subtitle_guesses g WHERE g.file_id = sqlc.arg(file_id) AND g.language = sqlc.arg(language)) < CAST(sqlc.arg(most) AS INTEGER)
ON CONFLICT DO NOTHING;

-- name: DeleteSubtitleGuess :exec
-- Gives a guess back that wasn't downloaded after all.
DELETE FROM subtitle_guesses WHERE file_id = ? AND provider = ? AND provider_file_id = ?;

-- name: ListGuessedSubtitles :many
-- A file's downloads that were guesses, with what the check of each against
-- the file as it is found, empty for nothing yet.
SELECT d.id, CAST(COALESCE(c.answer, '') AS TEXT) AS answer
FROM subtitle_guesses g
JOIN downloaded_subtitles d ON d.media_file_id = g.file_id AND d.provider = g.provider AND d.provider_file_id = g.provider_file_id
LEFT JOIN subtitle_checks c ON c.file_id = d.media_file_id AND c.track_key = 'd' || d.id AND c.file_size = sqlc.arg(file_size)
WHERE g.file_id = sqlc.arg(file_id);
