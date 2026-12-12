// Package matching keeps the record of every change to what files are
// matched to, with undo; runs the server's own checks of matched files;
// gathers the evidence a match is judged on; and runs Find matches, which
// asks a model to propose matches that the server checks and an admin
// applies. A model only proposes: nothing here changes a match except
// through the matcher's own paths, on a person's request.
package matching

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/metadata"
)

// Target is what a file or a group of files is, was or would be matched
// to. Its fields are the API's MatchTarget's, in the same order, so the
// API converts one into the other.
type Target struct {
	Kind         string `json:"kind"`
	Words        string `json:"words"`
	TMDBID       int64  `json:"tmdbId,omitempty"`
	Title        string `json:"title,omitempty"`
	Year         int64  `json:"year,omitempty"`
	MovieID      int64  `json:"movieId,omitempty"`
	ShowID       int64  `json:"showId,omitempty"`
	Season       *int64 `json:"season,omitempty"`
	FirstEpisode int64  `json:"firstEpisode,omitempty"`
	LastEpisode  int64  `json:"lastEpisode,omitempty"`
	EpisodeTitle string `json:"episodeTitle,omitempty"`
	EpisodeCount int64  `json:"episodeCount,omitempty"`
	AiredFrom    string `json:"airedFrom,omitempty"`
	AiredTo      string `json:"airedTo,omitempty"`
	RuntimeMin   int64  `json:"runtimeMin,omitempty"`
}

// The kinds of Target.
const (
	KindUnmatched = "unmatched"
	KindMovie     = "movie"
	KindEpisodes  = "episodes"
	KindSeason    = "season"
)

// fileState is a file's match as the record keeps it: by TMDB ids and
// numbers, which outlive the rows a show or movie is stored as, with the
// titles as they were, so the record reads the same after a show is
// removed.
type fileState struct {
	Status   string    `json:"status"`
	Locked   bool      `json:"locked,omitempty"`
	Movie    *titleRef `json:"movie,omitempty"`
	Show     *titleRef `json:"show,omitempty"`
	Episodes []epRef   `json:"episodes,omitempty"`
}

type titleRef struct {
	// id is the row, when read from the database now; never kept.
	id      int64
	TMDB    int64  `json:"tmdb"`
	Title   string `json:"title"`
	Year    int64  `json:"year,omitempty"`
	Runtime int64  `json:"runtime,omitempty"`
	Date    string `json:"date,omitempty"`
}

type epRef struct {
	id      int64
	Season  int64  `json:"s"`
	Number  int64  `json:"n"`
	Title   string `json:"title,omitempty"`
	Aired   string `json:"aired,omitempty"`
	Runtime int64  `json:"runtime,omitempty"`
	// Named is an episode named after the file, which TMDB doesn't list:
	// an unmatched file plays as it.
	Named bool `json:"named,omitempty"`
}

// tmdbEpisodes are the episodes TMDB lists, leaving out those named after
// the file.
func (s fileState) tmdbEpisodes() []epRef {
	var out []epRef
	for _, e := range s.Episodes {
		if !e.Named {
			out = append(out, e)
		}
	}
	return out
}

// identity is what the file is matched to, apart from its status and
// lock: a change is a change of identity.
func (s fileState) identity() string {
	switch {
	case s.Movie != nil:
		return "movie:" + strconv.FormatInt(s.Movie.TMDB, 10)
	case s.Show != nil:
		eps := s.tmdbEpisodes()
		if len(eps) == 0 {
			return ""
		}
		var b strings.Builder
		b.WriteString("show:" + strconv.FormatInt(s.Show.TMDB, 10))
		for _, e := range eps {
			fmt.Fprintf(&b, ":%d.%d", e.Season, e.Number)
		}
		return b.String()
	}
	return ""
}

// class is the show or movie the file is matched to, which a decision's
// files are grouped by.
func (s fileState) class() string {
	switch {
	case s.Movie != nil:
		return "movie:" + strconv.FormatInt(s.Movie.TMDB, 10)
	case s.Show != nil && len(s.tmdbEpisodes()) > 0:
		return "show:" + strconv.FormatInt(s.Show.TMDB, 10)
	}
	return "none"
}

// target is s as the matcher's Put takes it.
func (s fileState) target() metadata.Target {
	switch {
	case s.Movie != nil:
		return metadata.Target{Movie: int(s.Movie.TMDB)}
	case s.Show != nil:
		var eps []metadata.EpisodeNumber
		for _, e := range s.tmdbEpisodes() {
			eps = append(eps, metadata.EpisodeNumber{Season: int(e.Season), Number: int(e.Number)})
		}
		if len(eps) > 0 {
			return metadata.Target{Show: int(s.Show.TMDB), Episodes: eps}
		}
	}
	return metadata.Target{}
}

// describe reads what m points at into a fileState, with q.
func describe(ctx context.Context, q *db.Queries, m metadata.FileMatch) (fileState, error) {
	s := fileState{Status: m.Status, Locked: m.Locked}
	if m.MovieID != nil {
		mv, err := q.GetMovieTarget(ctx, *m.MovieID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return s, err
		default:
			s.Movie = &titleRef{id: mv.ID, TMDB: mv.TmdbID, Title: mv.Title, Year: deref(mv.Year), Runtime: deref(mv.RuntimeMin), Date: derefS(mv.ReleaseDate)}
		}
	}
	if len(m.EpisodeIDs) > 0 {
		rows, err := q.ListEpisodeTargets(ctx, m.EpisodeIDs)
		if err != nil {
			return s, err
		}
		for _, r := range rows {
			if s.Show == nil {
				s.Show = &titleRef{TMDB: r.ShowTmdbID, Title: r.ShowTitle, Year: deref(r.ShowYear)}
			}
			s.Episodes = append(s.Episodes, epRef{id: r.ID, Season: r.SeasonNumber, Number: r.EpisodeNumber, Title: r.EpisodeTitle, Aired: derefS(r.AirDate), Runtime: deref(r.RuntimeMin), Named: r.FileNamed != 0})
		}
	}
	return s, nil
}

// summarize sums up several files' states as one Target, as a list of
// changes shows what they were or became.
func summarize(states []fileState) Target {
	type group struct {
		class  string
		states []fileState
	}
	var groups []*group
	byClass := map[string]*group{}
	for _, s := range states {
		c := s.class()
		g := byClass[c]
		if g == nil {
			g = &group{class: c}
			byClass[c] = g
			groups = append(groups, g)
		}
		g.states = append(g.states, s)
	}
	if len(groups) == 0 {
		return Target{Kind: KindUnmatched, Words: "Unmatched"}
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return cmp.Compare(len(b.states), len(a.states)) })
	t := groupTarget(groups[0].states)
	switch len(groups) {
	case 1:
	case 2:
		t.Words += " and " + lowerFirst(groupTarget(groups[1].states).Words)
	default:
		t.Words += fmt.Sprintf(" and %d others", len(groups)-1)
	}
	return t
}

func lowerFirst(s string) string {
	if s == "Unmatched" {
		return "unmatched"
	}
	return s
}

// groupTarget is the Target of states that share a class.
func groupTarget(states []fileState) Target {
	first := states[0]
	switch {
	case first.Movie != nil:
		m := first.Movie
		return Target{Kind: KindMovie, Words: titleWords(m.Title, m.Year), TMDBID: m.TMDB, Title: m.Title, Year: m.Year, RuntimeMin: m.Runtime, AiredFrom: m.Date}
	case first.Show != nil && len(first.tmdbEpisodes()) > 0:
		var eps []epRef
		seen := map[[2]int64]bool{}
		for _, s := range states {
			for _, e := range s.tmdbEpisodes() {
				if k := [2]int64{e.Season, e.Number}; !seen[k] {
					seen[k] = true
					eps = append(eps, e)
				}
			}
		}
		return episodesTarget(first.Show, eps)
	}
	return Target{Kind: KindUnmatched, Words: "Unmatched"}
}

// episodesTarget is a show's episodes as a Target.
func episodesTarget(show *titleRef, eps []epRef) Target {
	slices.SortFunc(eps, func(a, b epRef) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Number, b.Number))
	})
	t := Target{Kind: KindEpisodes, TMDBID: show.TMDB, Title: show.Title, Year: show.Year}
	t.Words = EpisodeWords(show.Title, numbers(eps))
	seasons := map[int64]bool{}
	for _, e := range eps {
		seasons[e.Season] = true
	}
	if len(seasons) == 1 {
		s := eps[0].Season
		t.Season = &s
		t.FirstEpisode = eps[0].Number
		if len(eps) > 1 {
			t.LastEpisode = eps[len(eps)-1].Number
		}
	}
	if len(eps) == 1 {
		t.EpisodeTitle = eps[0].Title
		t.RuntimeMin = eps[0].Runtime
	}
	for _, e := range eps {
		if e.Aired == "" {
			continue
		}
		if t.AiredFrom == "" || e.Aired < t.AiredFrom {
			t.AiredFrom = e.Aired
		}
		if e.Aired > t.AiredTo {
			t.AiredTo = e.Aired
		}
	}
	if t.AiredTo == t.AiredFrom {
		t.AiredTo = ""
	}
	return t
}

func numbers(eps []epRef) []metadata.EpisodeNumber {
	out := make([]metadata.EpisodeNumber, len(eps))
	for i, e := range eps {
		out[i] = metadata.EpisodeNumber{Season: int(e.Season), Number: int(e.Number)}
	}
	return out
}

// titleWords is a title with its year.
func titleWords(title string, year int64) string {
	if year > 0 {
		return fmt.Sprintf("%s (%d)", title, year)
	}
	return title
}

// SeasonWords is a season by its number: Specials for 0.
func SeasonWords(n int) string {
	if n == 0 {
		return "Specials"
	}
	return fmt.Sprintf("Season %d", n)
}

// EpisodeWords names a show's episodes: "Harbor Lights, Season 1, Episode
// 5", "…, Season 1, Episodes 1 to 8", "…, Seasons 1 and 2".
func EpisodeWords(show string, eps []metadata.EpisodeNumber) string {
	if len(eps) == 0 {
		return show
	}
	var seasons []int
	by := map[int][]int{}
	for _, e := range eps {
		if _, ok := by[e.Season]; !ok {
			seasons = append(seasons, e.Season)
		}
		by[e.Season] = append(by[e.Season], e.Number)
	}
	slices.Sort(seasons)
	if len(seasons) > 1 {
		return show + ", " + seasonsWords(seasons)
	}
	s := seasons[0]
	return show + ", " + SeasonWords(s) + ", " + episodeRange(by[s])
}

func seasonsWords(seasons []int) string {
	nonzero := seasons
	specials := false
	if seasons[0] == 0 {
		specials = true
		nonzero = seasons[1:]
	}
	var w string
	switch {
	case len(nonzero) == 1:
		w = SeasonWords(nonzero[0])
	case len(nonzero) == 2:
		w = fmt.Sprintf("Seasons %d and %d", nonzero[0], nonzero[1])
	case nonzero[len(nonzero)-1]-nonzero[0] == len(nonzero)-1:
		w = fmt.Sprintf("Seasons %d to %d", nonzero[0], nonzero[len(nonzero)-1])
	default:
		w = fmt.Sprintf("%d seasons", len(nonzero))
	}
	if specials {
		w = "Specials and " + strings.ToLower(w[:1]) + w[1:]
	}
	return w
}

// episodeRange words episode numbers of one season.
func episodeRange(ns []int) string {
	ns = slices.Clone(ns)
	slices.Sort(ns)
	ns = slices.Compact(ns)
	switch {
	case len(ns) == 1:
		return fmt.Sprintf("Episode %d", ns[0])
	case len(ns) == 2:
		return fmt.Sprintf("Episodes %d and %d", ns[0], ns[1])
	case ns[len(ns)-1]-ns[0] == len(ns)-1:
		return fmt.Sprintf("Episodes %d to %d", ns[0], ns[len(ns)-1])
	}
	return fmt.Sprintf("%d episodes from %d to %d", len(ns), ns[0], ns[len(ns)-1])
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func derefS(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
