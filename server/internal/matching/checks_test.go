package matching

import (
	"strings"
	"testing"
	"time"
)

// What Check matches says of a file: whole sentences, each with the
// lengths or dates it compares, and in the tense of the match's own date.
func TestCheckWords(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct{ got, want string }{
		"aired": {dateFailure("2007-06-01T00:00:00Z", "2008-01-20", episodeDate, now),
			"The file is from 1 June 2007, 7 months before the episode aired."},
		"airs": {dateFailure("2026-12-05T00:00:00Z", "2027-01-12", episodeDate, now),
			"The file is from 5 December 2026, 38 days before the episode airs."},
		"came out": {dateFailure("2019-03-01T00:00:00Z", "2019-03-20", movieDate, now),
			"The file is from 1 March 2019, 19 days before the movie came out."},
		"comes out": {dateFailure("2026-12-01T00:00:00Z", "2026-12-25", movieDate, now),
			"The file is from 1 December 2026, 24 days before the movie comes out."},
		"an extra": {lengthFailure(3*60000, 42),
			"The file runs 3 min, and TMDB gives 42 min. It may be an extra."},
		"two episodes": {lengthFailure(85*60000, 42),
			"The file runs 1 h 25 min, and TMDB gives 42 min. It may hold two episodes."},
		"off": {lengthFailure(30*60000, 42),
			"The file runs 30 min, and TMDB gives 42 min."},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q\nwant %q", name, c.got, c.want)
		}
	}
	// A proposal's own check fails the same files, whatever the date.
	if !dateFails("2026-12-05T00:00:00Z", "2027-01-12") || dateFails("2027-01-12T00:00:00Z", "2027-01-12") {
		t.Error("dateFails disagrees with dateFailure")
	}
	if lengthFailure(42*60000, 42) != "" || dateFailure("2008-01-20T00:00:00Z", "2008-01-20", episodeDate, now) != "" {
		t.Error("a file that agrees fails")
	}
}

// What a run says it sends, and never sends, are phrases a page puts in
// its own sentences, with the straight apostrophe the server's other
// words use.
func TestRunSendsWords(t *testing.T) {
	t.Parallel()
	for _, w := range []string{Sends, NotSent} {
		if w == "" || strings.ContainsAny(w, ".’") || w != strings.ToLower(w[:1])+w[1:] {
			t.Errorf("%q is not a phrase to follow \"It sends\"", w)
		}
	}
}
