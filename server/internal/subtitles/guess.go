package subtitles

import (
	"context"
	"errors"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/opensubtitles"
)

// Automatic download takes an exact match. Where there is none and the
// server checks subtitles' timing (package subcheck), it may take the best of
// the others on a guess, for the check to say whether it fits. A guess can be
// wrong and still spends one of the day's downloads, so there are few.

const (
	// maxGuesses is how many a file gets for a language, ever. When two of
	// the best don't fit, the file is most likely another cut.
	maxGuesses = 2
	// keptForPicks is how many of the day's downloads guesses leave, for
	// what people pick themselves. A server without an account has five a
	// day, so it never guesses.
	keptForPicks = 5
)

// ErrNoGuess refuses a guess: the file has had its share for the language, or
// had this one.
var ErrNoGuess = errors.New("subtitles: no guess left for this file")

// Guessed are the results guessed before for a file, whether or not the
// download is still there. more is whether another may be made for language,
// as the provider names it.
func (s *Service) Guessed(ctx context.Context, fileID int64, language string) (results map[string]bool, more bool, err error) {
	rows, err := s.q.ListSubtitleGuesses(ctx, db.ListSubtitleGuessesParams{FileID: fileID, Provider: Provider})
	if err != nil {
		return nil, false, err
	}
	results, made := map[string]bool{}, 0
	for _, r := range rows {
		results[r.ProviderFileID] = true
		if r.Language == language {
			made++
		}
	}
	return results, made < maxGuesses, nil
}

// CanGuess reports whether the day's downloads allow for a guess. It asks the
// provider: what is known here may be from before the day's were given anew.
func (s *Service) CanGuess(ctx context.Context) bool {
	if !s.Available() || s.provider.Username() == "" {
		return false
	}
	a, err := s.provider.Status(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "could not read how many subtitle downloads are left", "err", err)
		return false
	}
	return a != nil && a.RemainingDownload > keptForPicks
}

// Guess is Download for a guess, which it counts first. One that spent none of
// the day's downloads, because the provider refused it or didn't answer, is
// given back for a later play to make.
func (s *Service) Guess(ctx context.Context, fileID int64, resultID, language string, userID int64) (db.DownloadedSubtitle, error) {
	n, err := s.q.AddSubtitleGuess(ctx, db.AddSubtitleGuessParams{FileID: fileID, Provider: Provider, ProviderFileID: resultID, Language: language, Most: maxGuesses})
	if err != nil {
		return db.DownloadedSubtitle{}, err
	}
	if n == 0 {
		return db.DownloadedSubtitle{}, ErrNoGuess
	}
	row, err := s.Download(ctx, fileID, resultID, userID)
	var spent *opensubtitles.SpentError
	if err != nil && !errors.As(err, &spent) {
		// Whoever asked may have run out of time, and that is no guess either.
		if err := s.q.DeleteSubtitleGuess(context.WithoutCancel(ctx), db.DeleteSubtitleGuessParams{FileID: fileID, Provider: Provider, ProviderFileID: resultID}); err != nil {
			s.log.WarnContext(ctx, "could not give back a subtitle guess", "file", fileID, "err", err)
		}
	}
	return row, err
}
