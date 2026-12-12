package api

import (
	"context"
	"slices"
	"strings"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
)

// The library grid's filters by length, cast, several genres, a range of
// years and finished titles, which Ask the library reads questions as and
// which the library pages can offer with no AI. Part of the viewers' area
// (ai_viewing.go): listLibraryItems declares them in ItemsInput and calls
// filterItemsMore before its other filters.

// hasMoreFilters reports whether the request uses a filter this file
// applies.
func (in *ItemsInput) hasMoreFilters() bool {
	return in.RuntimeMin != 0 || in.RuntimeMax != 0 || len(in.People) > 0 || len(in.Genres) > 0 || in.YearFrom != 0 || in.YearTo != 0 ||
		in.Filter == "watched" || slices.Contains(in.Filters, "watched")
}

// titleFilter is what this file's filters keep by. The zero value keeps
// everything.
type titleFilter struct {
	runtimeMin, runtimeMax int
	// people are TMDB person IDs, all of whom must be in a title's billed
	// cast.
	people []int64
	// genres must all be a title's, compared without case.
	genres           []string
	yearFrom, yearTo int
	// watched is the person's own watch state: watched (finished),
	// unwatched (not finished) or inProgress; "" for either.
	watched string
	// sortsByRuntime reads shows' lengths for a sort by length, which
	// filters nothing.
	sortsByRuntime bool
}

func (f titleFilter) empty() bool {
	return f.runtimeMin == 0 && f.runtimeMax == 0 && len(f.people) == 0 && len(f.genres) == 0 && f.yearFrom == 0 && f.yearTo == 0 && f.watched == ""
}

// titleFacts are what the filters need beyond a card: each show's usual
// episode length, and the titles each person asked for is in.
type titleFacts struct {
	showRuntime map[int64]int64
	// movies and shows are, for each person, the movies and shows they
	// are in the billed cast of.
	movies, shows map[int64]map[int64]bool
}

// loadTitleFacts reads what f needs for libs' items: show lengths only for
// a filter by length, and cast only for one by people.
func loadTitleFacts(ctx context.Context, deps Deps, libs []db.Library, f titleFilter) (titleFacts, error) {
	facts := titleFacts{showRuntime: map[int64]int64{}, movies: map[int64]map[int64]bool{}, shows: map[int64]map[int64]bool{}}
	if f.runtimeMin != 0 || f.runtimeMax != 0 || f.sortsByRuntime {
		for _, lib := range libs {
			if lib.Type != library.TypeTV {
				continue
			}
			rows, err := deps.Queries.ListShowEpisodeRuntimes(ctx, lib.ID)
			if err != nil {
				return facts, err
			}
			for _, r := range rows {
				facts.showRuntime[r.ShowID] = r.RuntimeMin
			}
		}
	}
	for _, p := range f.people {
		if _, ok := facts.movies[p]; ok {
			continue
		}
		movies, shows := map[int64]bool{}, map[int64]bool{}
		mc, err := deps.Queries.ListPersonMovieCast(ctx, p)
		if err != nil {
			return facts, err
		}
		for _, c := range mc {
			movies[c.MovieID] = true
		}
		sc, err := deps.Queries.ListPersonShowCast(ctx, p)
		if err != nil {
			return facts, err
		}
		for _, c := range sc {
			shows[c.ShowID] = true
		}
		facts.movies[p], facts.shows[p] = movies, shows
	}
	return facts, nil
}

// runtimeOf is an item's length as the filter reads it: a movie's, or a
// show's usual episode; 0 when TMDB gives none.
func (facts titleFacts) runtimeOf(it BrowseItem) int64 {
	if it.Kind == "show" {
		return facts.showRuntime[it.ID]
	}
	return it.RuntimeMin
}

// keeps reports whether f keeps it. Items for unmatched files have none of
// what these filters read, so any of them leaves them out.
func (f titleFilter) keeps(it BrowseItem, facts titleFacts) bool {
	if f.empty() {
		return true
	}
	if it.Kind == "unmatched" {
		return false
	}
	if f.runtimeMin != 0 || f.runtimeMax != 0 {
		rt := facts.runtimeOf(it)
		if rt <= 0 || (f.runtimeMin != 0 && rt < int64(f.runtimeMin)) || (f.runtimeMax != 0 && rt > int64(f.runtimeMax)) {
			return false
		}
	}
	if (f.yearFrom != 0 && it.Year < int64(f.yearFrom)) || (f.yearTo != 0 && (it.Year == 0 || it.Year > int64(f.yearTo))) {
		return false
	}
	for _, g := range f.genres {
		if !containsFold(it.Genres, g) {
			return false
		}
	}
	for _, p := range f.people {
		in := facts.movies[p]
		if it.Kind == "show" {
			in = facts.shows[p]
		}
		if !in[it.ID] {
			return false
		}
	}
	switch f.watched {
	case "watched":
		return it.Watched
	case "unwatched":
		return !it.Watched
	case "inProgress":
		return inProgress(it)
	}
	return true
}

// filterOf is a library grid request's filters of this file.
func filterOf(in *ItemsInput) titleFilter {
	f := titleFilter{runtimeMin: in.RuntimeMin, runtimeMax: in.RuntimeMax, people: in.People, yearFrom: in.YearFrom, yearTo: in.YearTo}
	for _, g := range in.Genres {
		if g = strings.TrimSpace(g); g != "" {
			f.genres = append(f.genres, g)
		}
	}
	if in.Filter == "watched" || slices.Contains(in.Filters, "watched") {
		f.watched = "watched"
	}
	return f
}

// filterItemsMore keeps the items that meet the request's filters by
// length, cast, genres, years and finished titles. The items carry the
// signed-in person's watch marks already.
func filterItemsMore(ctx context.Context, deps Deps, lib db.Library, in *ItemsInput, items []BrowseItem) ([]BrowseItem, error) {
	if !in.hasMoreFilters() {
		return items, nil
	}
	f := filterOf(in)
	facts, err := loadTitleFacts(ctx, deps, []db.Library{lib}, f)
	if err != nil {
		return nil, err
	}
	out := items[:0:0]
	for _, it := range items {
		if f.keeps(it, facts) {
			out = append(out, it)
		}
	}
	return out, nil
}
