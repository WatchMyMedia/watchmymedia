package api

import (
	"context"
	"slices"

	"watchmymedia/server/internal/db"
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

// filterItemsMore keeps the items that meet the request's filters by
// length, cast, genres, years and finished titles. The items carry the
// signed-in person's watch marks already.
func filterItemsMore(_ context.Context, _ Deps, _ db.Library, in *ItemsInput, items []BrowseItem) ([]BrowseItem, error) {
	if !in.hasMoreFilters() {
		return items, nil
	}
	return nil, notBuilt("filtering a library by length, cast, several genres, years or finished titles")
}
