package api

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/sorting"
)

// SortSkipsArticles is the Leave out The, A and An setting: on unless an
// admin turned it off.
func SortSkipsArticles(ctx context.Context, store *settings.Store) bool {
	if store == nil {
		return true
	}
	v, _ := store.Get(ctx, settings.KeySortSkipArticles, "1")
	return v != "0"
}

// saveSortSkipsArticles turns leaving out articles on or off. Every sort by
// name reads the switch per request, so the next read is in the new order;
// a library.changed that names no library has every client read again.
func saveSortSkipsArticles(ctx context.Context, deps Deps, skip bool) error {
	if deps.Settings == nil {
		return huma.Error503ServiceUnavailable("settings are not available")
	}
	if skip == deps.Articles.Skip() {
		return nil
	}
	v := "0"
	if skip {
		v = "1"
	}
	if err := deps.Settings.Set(ctx, settings.KeySortSkipArticles, v); err != nil {
		return err
	}
	deps.Articles.Set(skip)
	if deps.Bus != nil {
		deps.Bus.Publish(events.Event{Type: "library.changed", Data: scanner.LibraryChanged{}})
	}
	return nil
}

// sortTitles sets each item's sortTitle: what its title sorts as under the
// switch.
func sortTitles(items []BrowseItem, skip bool) {
	for i := range items {
		items[i].SortTitle = sorting.Title(items[i].Title, skip)
	}
}
