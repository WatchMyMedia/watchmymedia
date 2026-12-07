// Package ratings keeps review scores beside TMDB's: Rotten Tomatoes'
// critics and audience, IMDb, Metacritic and the others MDBList gives,
// fetched with the admin's MDBList key while an admin has them on, and
// TMDB's own score and vote count, refreshed on the same schedule. It
// words every score the apps show, so a new source needs no app change.
package ratings

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Rating is one source's score for a title, worded for the apps.
type Rating struct {
	// Source is MDBList's name for it: tomatoes, popcorn, imdb.
	Source string
	// Label goes before the number: RT, RT Audience, IMDb. Never a logo.
	Label string
	// Name is the source's full name, for hover text.
	Name string
	// Display is the score in the source's own scale: 92%, 7.8, 73, 3.5/4.
	Display string
	// Spoken is the full name and the score, for screen readers:
	// "Rotten Tomatoes, 92 percent", "IMDb, 7.8 out of 10".
	Spoken string
	// Score is 0 to 100, for comparing sources.
	Score int64
	// Votes is how many reviews or votes the score is from, 0 when the
	// source doesn't say; VotesText words it as the source counts them.
	Votes     int64
	VotesText string
	// URL is the title's page on the source's site, or "".
	URL string
}

// source is how one source's scores are read and worded.
type source struct {
	name  string // MDBList's
	label string // before the number
	full  string // the full name, for hover text and screen readers
	// spoken is the name screen readers say, when not full: RT's audience
	// score is "Rotten Tomatoes audience" aloud.
	spoken string
	// top is the top of the source's own scale.
	top float64
	// decimals the number shows with: 0 for 73, 1 for 7.8.
	decimals int
	// percent shows the number as 92% and says "92 percent".
	percent bool
	// outOf shows the scale's top after the number, as 3.5/4.
	outOf bool
	// votes is what the source counts, singular and plural; empty when
	// it counts nothing (one critic).
	votes [2]string
	// host is the site its pages are on; links elsewhere are dropped.
	host string
	// example is a score in its scale, and exampleVotes the reviews or
	// votes it is from, for Settings' preview.
	example      float64
	exampleVotes int64
	// note is what Settings says about what the source scores, when it
	// doesn't score everything: Letterboxd scores films only.
	note string
}

var (
	reviews = [2]string{"review", "reviews"}
	ratings = [2]string{"rating", "ratings"}
	votes   = [2]string{"vote", "votes"}
)

// sources are every source the server words, in the order Settings lists
// those not chosen. A source MDBList adds later is stored and shown once
// it has a row here. Rotten Tomatoes is RT in words (no logo, no
// Tomatometer); every other source is labelled by its own name.
var sources = []source{
	{name: "tomatoes", label: "RT", full: "Rotten Tomatoes", top: 100, percent: true, votes: reviews, host: "rottentomatoes.com", example: 92, exampleVotes: 312},
	{name: "popcorn", label: "RT Audience", full: "Rotten Tomatoes Audience", spoken: "Rotten Tomatoes audience", top: 100, percent: true, votes: ratings, host: "rottentomatoes.com", example: 88, exampleVotes: 5214},
	{name: "imdb", label: "IMDb", full: "IMDb", top: 10, decimals: 1, votes: votes, host: "imdb.com", example: 7.8, exampleVotes: 184210},
	{name: "metacritic", label: "Metacritic", full: "Metacritic", top: 100, votes: reviews, host: "metacritic.com", example: 73, exampleVotes: 52},
	{name: "metacriticuser", label: "Metacritic Users", full: "Metacritic Users", spoken: "Metacritic users", top: 10, decimals: 1, votes: ratings, host: "metacritic.com", example: 8.1, exampleVotes: 1204},
	{name: "letterboxd", label: "Letterboxd", full: "Letterboxd", top: 5, decimals: 1, votes: ratings, host: "letterboxd.com", example: 4.1, exampleVotes: 90512, note: "films only"},
	{name: "trakt", label: "Trakt", full: "Trakt", top: 100, percent: true, votes: votes, host: "trakt.tv", example: 81, exampleVotes: 12840},
	{name: "tmdb", label: "TMDB", full: "The Movie Database", top: 10, decimals: 1, votes: votes, host: "themoviedb.org", example: 7.8, exampleVotes: 1834},
	{name: "rogerebert", label: "Roger Ebert", full: "Roger Ebert", top: 4, decimals: 1, outOf: true, host: "rogerebert.com", example: 3.5},
	{name: "myanimelist", label: "MyAnimeList", full: "MyAnimeList", top: 10, decimals: 1, votes: ratings, host: "myanimelist.net", example: 8.6, exampleVotes: 312455},
}

// DefaultSources are shown until an admin picks others: Letterboxd and the
// rest are stored but not shown, since Letterboxd scores films only and a
// fifth score wraps a phone's line.
var DefaultSources = []string{"tomatoes", "popcorn", "imdb", "metacritic"}

// MaxSources is the most sources an admin can choose.
const MaxSources = 20

func find(name string) (source, bool) {
	i := slices.IndexFunc(sources, func(s source) bool { return s.name == name })
	if i < 0 {
		return source{}, false
	}
	return sources[i], true
}

// Known reports whether the server words name's scores.
func Known(name string) bool {
	_, ok := find(name)
	return ok
}

// All is every source the server words, in Settings' order.
func All() []string {
	out := make([]string, len(sources))
	for i, s := range sources {
		out[i] = s.name
	}
	return out
}

// Example is a score of name's worded in full, for Settings' preview, and
// what the source scores when it doesn't score everything ("films only").
func Example(name string) (example Rating, note string, ok bool) {
	s, ok := find(name)
	if !ok {
		return Rating{}, "", false
	}
	example, _ = Format(name, s.example, s.exampleVotes, "")
	return example, s.note, true
}

// TMDB is TMDB's own score and vote count worded as the others are; false
// without a score.
func TMDB(rating float64, votes int64) (Rating, bool) {
	if rating <= 0 {
		return Rating{}, false
	}
	return Format("tmdb", rating, votes, "")
}

// Validate checks an admin's choice of sources: known ones, each once, at
// least one and at most MaxSources.
func Validate(names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("choose at least one source")
	}
	if len(names) > MaxSources {
		return fmt.Errorf("choose at most %d sources", MaxSources)
	}
	for i, n := range names {
		if !Known(n) {
			return fmt.Errorf("%q isn't a source the server knows", n)
		}
		if slices.Contains(names[:i], n) {
			return fmt.Errorf("%q is chosen twice", n)
		}
	}
	return nil
}

// Normalize puts a score MDBList sent into the source's own scale. value
// is the source's number, score MDBList's 0-100. MDBList has sent some
// sources on another scale (Letterboxd out of 10 in batch replies, TMDB
// out of 100), so a value that disagrees with the score, or is past the
// scale's top, is read from the score, or from the nearest wider scale.
// A source the server doesn't word keeps the value as sent.
func Normalize(name string, value, score *float64) (float64, bool) {
	s, known := find(name)
	switch {
	case !known && value != nil:
		return *value, true
	case !known && score != nil:
		return *score, true
	case !known:
		return 0, false
	}
	if score != nil && *score > 0 && *score <= 100 && (value == nil || math.Abs(*value/s.top*100-*score) > 2) {
		return *score * s.top / 100, true
	}
	if value == nil || *value < 0 {
		return 0, false
	}
	v := *value
	for _, wider := range []float64{10, 100} {
		if v > s.top && wider > s.top && v <= wider {
			return v * s.top / wider, true
		}
	}
	return v, v <= s.top
}

// Score is a value in name's own scale as 0 to 100; for a source the
// server doesn't word, MDBList's score.
func Score(name string, value float64, mdbScore *float64) int64 {
	s, ok := find(name)
	if !ok {
		if mdbScore != nil {
			return int64(math.Round(min(max(*mdbScore, 0), 100)))
		}
		return 0
	}
	return int64(math.Round(min(max(value/s.top*100, 0), 100)))
}

// Format words a stored score; false for a source the server doesn't
// word, which isn't shown until it does.
func Format(name string, value float64, votes int64, link string) (Rating, bool) {
	s, ok := find(name)
	if !ok {
		return Rating{}, false
	}
	shown := s.display(value)
	r := Rating{Source: s.name, Label: s.label, Name: s.full, Display: shown, Spoken: s.say(value), Score: Score(name, value, nil), URL: s.link(link)}
	if votes > 0 && s.votes[0] != "" {
		r.Votes = votes
		word := s.votes[1]
		if votes == 1 {
			word = s.votes[0]
		}
		r.VotesText = thousands(votes) + " " + word
	}
	return r, true
}

// Lead is a title's lead score as cards show it, without votes or link;
// nil when it has none.
func Lead(name *string, value *float64) *Rating {
	if name == nil || value == nil {
		return nil
	}
	r, ok := Format(*name, *value, 0, "")
	if !ok {
		return nil
	}
	return &r
}

func (s source) number(v float64) string {
	p := math.Pow(10, float64(s.decimals))
	v = math.Round(v*p) / p
	if s.outOf {
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return strconv.FormatFloat(v, 'f', s.decimals, 64)
}

func (s source) display(v float64) string {
	switch {
	case s.percent:
		return s.number(v) + "%"
	case s.outOf:
		return s.number(v) + "/" + strconv.FormatFloat(s.top, 'f', -1, 64)
	}
	return s.number(v)
}

func (s source) say(v float64) string {
	name := s.spoken
	if name == "" {
		name = s.full
	}
	if s.percent {
		return name + ", " + s.number(v) + " percent"
	}
	return name + ", " + s.number(v) + " out of " + strconv.FormatFloat(s.top, 'f', -1, 64)
}

// link is an https address on the source's own site, or "": apps open it.
func (s source) link(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != s.host && !strings.HasSuffix(host, "."+s.host) {
		return ""
	}
	return u.String()
}

// thousands writes n with commas: 184,210.
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}
