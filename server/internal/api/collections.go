package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/sorting"
	"watchmymedia/server/internal/tmdb"
)

// LibraryCollection is a TMDB collection a library has two films of or
// more.
type LibraryCollection struct {
	ID           int64  `json:"id" doc:"TMDB collection ID; listLibraryItems takes it as collection."`
	Name         string `json:"name"`
	Count        int64  `json:"count" doc:"Its movies in this library with a present file."`
	Total        int64  `json:"total,omitempty" doc:"The films TMDB lists in it; absent until the server has fetched the collection."`
	PosterPath   string `json:"posterPath,omitempty" doc:"The collection's own picture, else its first film's."`
	BackdropPath string `json:"backdropPath,omitempty"`
	FirstYear    int64  `json:"firstYear,omitempty" doc:"The year of its earliest film in the library."`
	LastYear     int64  `json:"lastYear,omitempty"`
}

type LibraryCollections struct {
	Items []LibraryCollection `json:"items" nullable:"false" doc:"By name."`
}

// LibraryCollectionDetail is a collection's films: the library's, and the
// ones it lacks, to request.
type LibraryCollectionDetail struct {
	LibraryCollection
	Movies  []BrowseItem  `json:"movies" nullable:"false" doc:"The library's films of it with a present file, in release order, marked for the signed-in person as cards are."`
	Missing []Requestable `json:"missing" nullable:"false" doc:"The films TMDB lists in it that this library lacks, in release order, each with where it stands as request search says it (available when another library has it). Request opens createRequest as from search. Empty until the server has fetched the collection."`
}

type CollectionInput struct {
	ID           int64 `path:"id" doc:"Library ID."`
	CollectionID int64 `path:"collectionId" doc:"TMDB collection ID."`
}

// MovieCollection is where a movie falls in its TMDB collection.
type MovieCollection struct {
	ID    int64  `json:"id" doc:"TMDB collection ID."`
	Name  string `json:"name"`
	Part  int64  `json:"part,omitempty" doc:"Its place among the collection's films by release, from 1; absent until the server has fetched the collection."`
	Total int64  `json:"total,omitempty" doc:"The films TMDB lists in it; absent until fetched."`
	Have  int64  `json:"have" doc:"The collection's films in this movie's library with a present file, it included."`
}

func registerCollections(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "listLibraryCollections",
		Method:      http.MethodGet,
		Path:        Prefix + "/libraries/{id}/collections",
		Summary:     "A movie library's TMDB collections",
		Description: "The collections the library has two films of or more. Empty for a TV library. From API level 34.",
		Tags:        []string{"browse"},
	}, func(ctx context.Context, in *LibraryIDInput) (*struct{ Body LibraryCollections }, error) {
		lib, err := getLibrary(ctx, deps, in.ID)
		if err != nil {
			return nil, err
		}
		out := LibraryCollections{Items: []LibraryCollection{}}
		if lib.Type != library.TypeMovie {
			return &struct{ Body LibraryCollections }{Body: out}, nil
		}
		rows, err := deps.Queries.ListLibraryCollections(ctx, db.ListLibraryCollectionsParams{LibraryID: lib.ID, Viewer: viewerParam(ctx)})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out.Items = append(out.Items, collectionFromRow(r))
		}
		skip := deps.Articles.Skip()
		sort.SliceStable(out.Items, func(i, j int) bool {
			return sorting.Key(sorting.Title(out.Items[i].Name, skip)) < sorting.Key(sorting.Title(out.Items[j].Name, skip))
		})
		return &struct{ Body LibraryCollections }{Body: out}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getLibraryCollection",
		Method:      http.MethodGet,
		Path:        Prefix + "/libraries/{id}/collections/{collectionId}",
		Summary:     "A collection's films: the library's, and the ones it lacks to request",
		Description: "404 when the library has fewer than two of its films. The reply never waits on TMDB. From API level 34.",
		Tags:        []string{"browse"},
	}, func(ctx context.Context, in *CollectionInput) (*struct{ Body LibraryCollectionDetail }, error) {
		out, err := libraryCollection(ctx, deps, in.ID, in.CollectionID)
		if err != nil {
			return nil, err
		}
		return &struct{ Body LibraryCollectionDetail }{Body: out}, nil
	})
}

func collectionFromRow(r db.ListLibraryCollectionsRow) LibraryCollection {
	c := LibraryCollection{ID: deref(r.CollectionID), Name: r.CollectionName, Count: r.Movies, FirstYear: toInt64(r.FirstYear), LastYear: toInt64(r.LastYear),
		PosterPath: deref(r.FirstPosterPath), BackdropPath: deref(r.FirstBackdropPath)}
	if r.TmdbName != nil && *r.TmdbName != "" {
		c.Name = *r.TmdbName
	}
	if p := deref(r.PosterPath); p != "" {
		c.PosterPath = p
	}
	if p := deref(r.BackdropPath); p != "" {
		c.BackdropPath = p
	}
	if r.Parts != nil {
		c.Total = int64(len(collectionParts(*r.Parts)))
	}
	return c
}

// collectionParts reads what a kept collection lists; anything unreadable
// is nothing.
func collectionParts(raw string) []tmdb.CollectionPart {
	var parts []tmdb.CollectionPart
	if err := json.Unmarshal([]byte(raw), &parts); err != nil {
		return nil
	}
	// TMDB lists them in no set order: by release, with the unreleased
	// (no date) last.
	sort.SliceStable(parts, func(i, j int) bool {
		a, b := parts[i].ReleaseDate, parts[j].ReleaseDate
		if (a == "") != (b == "") {
			return b == ""
		}
		return a < b
	})
	return parts
}

func libraryCollection(ctx context.Context, deps Deps, libraryID, collectionID int64) (LibraryCollectionDetail, error) {
	lib, err := getLibrary(ctx, deps, libraryID)
	if err != nil {
		return LibraryCollectionDetail{}, err
	}
	notFound := huma.Error404NotFound("the library has fewer than two films of this collection")
	if lib.Type != library.TypeMovie {
		return LibraryCollectionDetail{}, notFound
	}
	// For a person with limits only the films they can see count, so a
	// collection of fewer than two of those is not there for them.
	rows, err := deps.Queries.ListLibraryCollections(ctx, db.ListLibraryCollectionsParams{LibraryID: lib.ID, Viewer: viewerParam(ctx)})
	if err != nil {
		return LibraryCollectionDetail{}, err
	}
	var out LibraryCollectionDetail
	found := false
	for _, r := range rows {
		if deref(r.CollectionID) == collectionID {
			out.LibraryCollection, found = collectionFromRow(r), true
			break
		}
	}
	if !found {
		return LibraryCollectionDetail{}, notFound
	}
	out.Movies, out.Missing = []BrowseItem{}, []Requestable{}
	ids, err := collectionMovieIDs(ctx, deps, lib.ID, collectionID)
	if err != nil {
		return out, err
	}
	// A film the person can't see is one the library lacks, for them: it
	// is among the films to request, as it would be on a server without it.
	have := map[int64]bool{}
	if len(ids) > 0 {
		cards, err := deps.Queries.ListMovieCardsByIDs(ctx, ids)
		if err != nil {
			return out, err
		}
		for _, r := range cards {
			it := movieItem(db.ListMovieItemsRow(r))
			out.Movies = append(out.Movies, it)
			have[it.TMDBID] = true
		}
	}
	sort.SliceStable(out.Movies, func(i, j int) bool {
		a, b := out.Movies[i].ReleaseDate, out.Movies[j].ReleaseDate
		if a != b {
			return a < b
		}
		return out.Movies[i].ID < out.Movies[j].ID
	})
	marks, err := loadWatchMarks(ctx, deps)
	if err != nil {
		return out, err
	}
	marks.apply(out.Movies)

	kept, err := deps.Queries.GetTMDBCollection(ctx, collectionID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return out, nil
	case err != nil:
		return out, err
	}
	var missing []Requestable
	for _, p := range collectionParts(kept.Parts) {
		if p.ID <= 0 || have[int64(p.ID)] {
			continue
		}
		missing = append(missing, Requestable{MediaType: "movie", TMDBID: int64(p.ID), Title: p.Title, Year: int64(tmdb.Year(p.ReleaseDate)),
			Overview: p.Overview, PosterPath: p.PosterPath})
	}
	out.Missing = collectionRequestStates(ctx, deps, missing)
	return out, markWatchlisted(ctx, deps, out.Missing)
}

// collectionRequestStates says where each of a collection's missing films
// stands, as list rows say it: available when another library has it,
// requested or downloading when a request is open, else requestable. Open
// requests are read once for all of them; with Seerr, whose state comes one
// title at a time, they are requestable here and the request dialog's
// lookup says more. Without a request service, or when the person may not
// request movies, only the library's own state.
func collectionRequestStates(ctx context.Context, deps Deps, items []Requestable) []Requestable {
	requests := false
	open := map[int64]string{}
	if s := deps.Integrations; s != nil {
		if user, ok := auth.UserFrom(ctx); ok {
			if s.Seerr() {
				requests = s.SeerrAccess(ctx, person(ctx, user)).Movies
			} else {
				requests, _ = s.Requests()
				rows, err := deps.Queries.ListOpenRequests(ctx)
				if err != nil {
					deps.Log.WarnContext(ctx, "could not read open requests for a collection", "err", err)
				}
				for _, r := range rows {
					if r.MediaType != "movie" {
						continue
					}
					if r.Status == "approved" {
						open[r.TmdbID] = "downloading"
					} else if open[r.TmdbID] == "" {
						open[r.TmdbID] = "requested"
					}
				}
			}
		}
	}
	out := make([]Requestable, 0, len(items))
	for _, r := range items {
		r.State = "requestable"
		if err := libraryStateInLimits(ctx, deps, &r); err != nil {
			deps.Log.WarnContext(ctx, "could not read the library's copies of a collection's film", "err", err)
		}
		if r.State == "requestable" && requests {
			if st, ok := open[r.TMDBID]; ok {
				r.State = st
			}
		}
		out = append(out, r)
	}
	return out
}

// movieCollection is where a movie falls in its collection, from what the
// library has and what is kept of TMDB's collection.
func movieCollection(ctx context.Context, deps Deps, m db.Movie) (*MovieCollection, error) {
	if m.CollectionID == nil {
		return nil, nil
	}
	out := &MovieCollection{ID: *m.CollectionID, Name: strings.TrimSpace(deref(m.CollectionName))}
	ids, err := collectionMovieIDs(ctx, deps, m.LibraryID, *m.CollectionID)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		cards, err := deps.Queries.ListMovieCardsByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		out.Have = int64(len(cards))
	}
	kept, err := deps.Queries.GetTMDBCollection(ctx, *m.CollectionID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return out, nil
	case err != nil:
		return nil, err
	}
	if kept.Name != "" {
		out.Name = kept.Name
	}
	parts := collectionParts(kept.Parts)
	out.Total = int64(len(parts))
	for i, p := range parts {
		if int64(p.ID) == m.TmdbID {
			out.Part = int64(i + 1)
			break
		}
	}
	return out, nil
}

// collectionMovieIDs are a library's films of a collection that the
// request's viewer can see.
func collectionMovieIDs(ctx context.Context, deps Deps, libraryID, collectionID int64) ([]int64, error) {
	ids, err := deps.Queries.ListLibraryCollectionMovieIDs(ctx, db.ListLibraryCollectionMovieIDsParams{LibraryID: libraryID, CollectionID: &collectionID})
	if err != nil {
		return nil, err
	}
	return access.Filter(access.From(ctx), ids, func(id int64) (string, int64) { return access.KindMovie, id }), nil
}

// libraryStateInLimits is libraryState for the request's viewer: a title
// they can't see is not in the library for them, unless another library's
// copy is one they can.
func libraryStateInLimits(ctx context.Context, deps Deps, r *Requestable) error {
	libraryState(ctx, deps, r)
	v := access.From(ctx)
	if r.State != "available" || !v.Limited() {
		return nil
	}
	if r.MovieID != 0 && !v.Movie(r.MovieID) {
		copies, err := deps.Queries.ListMoviesByTMDB(ctx, r.TMDBID)
		if err != nil {
			return err
		}
		r.MovieID = 0
		for _, m := range copies {
			if v.Movie(m.ID) {
				r.MovieID = m.ID
				break
			}
		}
	}
	if r.ShowID != 0 && !v.Show(r.ShowID) {
		copies, err := deps.Queries.ListShowsByTMDB(ctx, r.TMDBID)
		if err != nil {
			return err
		}
		r.ShowID = 0
		for _, s := range copies {
			if v.Show(s.ID) {
				r.ShowID = s.ID
				break
			}
		}
	}
	if r.MovieID == 0 && r.ShowID == 0 {
		r.State = "requestable"
	}
	return nil
}
