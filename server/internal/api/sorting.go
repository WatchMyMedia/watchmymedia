package api

import (
	"context"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/db"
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

// titleOrder is how titles sort by name on one request: the sort titles
// admins set on movies and shows, used as typed, and for every other title
// the Leave out The, A and An switch (skip).
type titleOrder struct {
	skip          bool
	movies, shows map[int64]string
}

// of is what a title sorts as: its sort title if an admin set one, else the
// title under the switch. kind and id name a movie or show; other kinds
// (an unmatched file, a collection, a title the library lacks) have none.
func (o titleOrder) of(kind string, id int64, title string) string {
	custom := ""
	switch kind {
	case "movie":
		custom = o.movies[id]
	case "show":
		custom = o.shows[id]
	}
	if custom != "" {
		return custom
	}
	return sorting.Title(title, o.skip)
}

// articlesOnly is the order for titles that can't have a sort title of
// their own, and for sorts that don't go by name.
func articlesOnly(deps Deps) titleOrder { return titleOrder{skip: deps.Articles.Skip()} }

// loadTitleOrder reads the switch and every sort title admins set: a few
// rows, from indexes that hold only them.
func loadTitleOrder(ctx context.Context, deps Deps) (titleOrder, error) {
	o := articlesOnly(deps)
	movies, err := deps.Queries.ListMovieSortTitles(ctx)
	if err != nil {
		return o, err
	}
	shows, err := deps.Queries.ListShowSortTitles(ctx)
	if err != nil {
		return o, err
	}
	o.movies = make(map[int64]string, len(movies))
	for _, r := range movies {
		o.movies[r.ID] = r.SortTitle
	}
	o.shows = make(map[int64]string, len(shows))
	for _, r := range shows {
		o.shows[r.ID] = r.SortTitle
	}
	return o, nil
}

// titleOrderFor is the order a sort needs: sort titles are read only when
// it goes by name ("title", or none, which is title).
func titleOrderFor(ctx context.Context, deps Deps, by string) (titleOrder, error) {
	if by != "" && by != "title" {
		return articlesOnly(deps), nil
	}
	return loadTitleOrder(ctx, deps)
}

// sortTitles sets each item's sortTitle: what its title sorts as.
func sortTitles(items []BrowseItem, o titleOrder) {
	for i := range items {
		items[i].SortTitle = o.of(items[i].Kind, items[i].ID, items[i].Title)
	}
}

// maxSortTitle is the longest sort title, in characters.
const maxSortTitle = 200

// cleanSortTitle is an admin's sort title as kept: without the spaces
// around it, at most maxSortTitle characters and with no line breaks or
// other control characters. Empty clears it.
func cleanSortTitle(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxSortTitle {
		return "", huma.Error422UnprocessableEntity("A sort title can be 200 characters at most.")
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", huma.Error422UnprocessableEntity("A sort title can't hold line breaks or other control characters.")
	}
	return s, nil
}

// SortTitleInput sets or clears a movie's or show's sort title.
type SortTitleInput struct {
	ID   int64 `path:"id"`
	Body struct {
		SortTitle string `json:"sortTitle" maxLength:"1000" doc:"What the title is listed as when titles sort by name, used as typed: \"The Tonight Show\" sorts under T even while the server leaves out articles. At most 200 characters once the spaces around it are trimmed; empty clears it, and the title sorts by the server's rule again."`
	}
}

// SortTitleResult is the sort title now set.
type SortTitleResult struct {
	SortTitle string `json:"sortTitle,omitempty" doc:"The sort title kept; absent once cleared."`
}

type SortTitleOutput struct{ Body SortTitleResult }

func registerSortTitles(h huma.API, deps Deps) {
	for _, k := range []struct{ kind, name, path, a string }{
		{"movie", "Movie", "/movies/{id}", "a movie"},
		{"show", "Show", "/shows/{id}", "a show"},
	} {
		huma.Register(h, adminOp(h, huma.Operation{
			OperationID: "set" + k.name + "SortTitle",
			Method:      http.MethodPut,
			Path:        Prefix + k.path + "/sort-title",
			Summary:     "Set or clear " + k.a + "'s sort title",
			Description: "What it is listed as when titles sort by name, for everyone; refreshes from TMDB keep it, and Fix match to another title starts without one. Sends library.changed for its library. Admins only.",
			Tags:        []string{"browse"},
		}), func(ctx context.Context, in *SortTitleInput) (*SortTitleOutput, error) {
			title, err := cleanSortTitle(in.Body.SortTitle)
			if err != nil {
				return nil, err
			}
			libraryID, err := setSortTitle(ctx, deps, k.kind, in.ID, title)
			if err != nil {
				return nil, err
			}
			if deps.Bus != nil {
				deps.Bus.Publish(events.Event{Type: "library.changed", Data: scanner.LibraryChanged{LibraryID: libraryID}})
			}
			return &SortTitleOutput{Body: SortTitleResult{SortTitle: title}}, nil
		})
	}
}

// setSortTitle stores a movie's or show's sort title and returns its
// library.
func setSortTitle(ctx context.Context, deps Deps, kind string, id int64, title string) (int64, error) {
	var libraryID int64
	var n int64
	var err error
	if kind == "movie" {
		m, gerr := deps.Queries.GetMovie(ctx, id)
		if gerr != nil {
			return 0, notFound(gerr, "movie not found")
		}
		libraryID = m.LibraryID
		n, err = deps.Queries.SetMovieSortTitle(ctx, db.SetMovieSortTitleParams{SortTitle: title, ID: id})
	} else {
		s, gerr := deps.Queries.GetShow(ctx, id)
		if gerr != nil {
			return 0, notFound(gerr, "show not found")
		}
		libraryID = s.LibraryID
		n, err = deps.Queries.SetShowSortTitle(ctx, db.SetShowSortTitleParams{SortTitle: title, ID: id})
	}
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, huma.Error404NotFound(kind + " not found")
	}
	return libraryID, nil
}
