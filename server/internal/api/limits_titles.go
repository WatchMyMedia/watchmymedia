package api

import (
	"context"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/db"
)

// What a person with limits sees of the library's titles and files, for the
// grids, a title's pages, the files list, search and the lookups. Shared
// caches are read as they are and filtered here afterwards, never filled
// with what one person sees.

// browseItemsInLimits leaves out the cards of titles the request's viewer
// can't see, in order. Unmatched cards are left as they are: their files
// were filtered before they became cards.
func browseItemsInLimits(ctx context.Context, items []BrowseItem) []BrowseItem {
	return access.Filter(access.From(ctx), items, func(it BrowseItem) (string, int64) {
		if it.Kind == "unmatched" {
			return "", 0
		}
		return it.Kind, it.ID
	})
}

// mediaFileSeen reports whether v can see a file: within their folders and
// quality, and its movie, or the episode it holds (episodeID, 0 for none),
// one they can see. A trailer goes with its movie; an unmatched file follows
// the no-rating switch.
func mediaFileSeen(v *access.Viewer, f db.MediaFile, episodeID int64) bool {
	if f.ExtraOf != nil {
		return v.FileAllowed(f.Path, f.Height) && v.Movie(*f.ExtraOf)
	}
	return v.File(f.Path, f.Height, deref(f.MovieID), episodeID)
}

// showFilesSeen is what a person with limits sees of a show's files, worked
// out file by file from ListShowFileRefs, for the show page.
type showFilesSeen struct {
	seasonOf  map[int64]int64 // each visible episode's season
	perSeason map[int64]int64 // visible episodes per season
	bestFile  map[int64]int64 // each visible episode's newest visible file
	files     map[int64]bool
	maxHeight int64
	hdr       bool
	size      int64
	addedAt   string
}

func showFilesFor(ctx context.Context, deps Deps, v *access.Viewer, showID int64) (*showFilesSeen, error) {
	refs, err := deps.Queries.ListShowFileRefs(ctx, showID)
	if err != nil {
		return nil, err
	}
	out := &showFilesSeen{seasonOf: map[int64]int64{}, perSeason: map[int64]int64{}, bestFile: map[int64]int64{}, files: map[int64]bool{}}
	for _, r := range refs {
		if !v.File(r.Path, r.Height, 0, r.EpisodeID) {
			continue
		}
		if _, ok := out.seasonOf[r.EpisodeID]; !ok {
			out.seasonOf[r.EpisodeID] = r.SeasonID
			out.perSeason[r.SeasonID]++
		}
		out.bestFile[r.EpisodeID] = max(out.bestFile[r.EpisodeID], r.ID)
		if out.files[r.ID] {
			continue // a file holding two episodes counts once
		}
		out.files[r.ID] = true
		out.maxHeight = max(out.maxHeight, deref(r.Height))
		out.hdr = out.hdr || r.Hdr != ""
		out.size += r.Size
		out.addedAt = max(out.addedAt, r.AddedAt)
	}
	return out, nil
}

// trailersInLimits leaves out the trailer files outside v's folders and
// quality. The movie's own visibility was decided before.
func trailersInLimits(ctx context.Context, deps Deps, v *access.Viewer, trailers []MovieTrailer) ([]MovieTrailer, error) {
	if !v.Limited() || len(trailers) == 0 {
		return trailers, nil
	}
	ids := make([]int64, 0, len(trailers))
	for _, t := range trailers {
		if t.Source == TrailerFile {
			ids = append(ids, t.FileID)
		}
	}
	files, err := deps.Queries.ListMediaFilesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	allowed := map[int64]bool{}
	for _, f := range files {
		allowed[f.ID] = v.FileAllowed(f.Path, f.Height)
	}
	out := trailers[:0:0]
	for _, t := range trailers {
		if t.Source != TrailerFile || allowed[t.FileID] {
			out = append(out, t)
		}
	}
	return out, nil
}

// visibleVersions counts the present files of some movies that v can see.
func visibleVersions(ctx context.Context, deps Deps, v *access.Viewer, movieIDs []int64) (map[int64]int64, error) {
	ids := make([]*int64, len(movieIDs))
	for i := range movieIDs {
		ids[i] = &movieIDs[i]
	}
	refs, err := deps.Queries.ListMovieFileRefs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	for _, r := range refs {
		if id := deref(r.MovieID); v.File(r.Path, r.Height, id, 0) {
			out[id]++
		}
	}
	return out, nil
}

// fileKey is a file by id and status, as the files list and the libraries'
// counts read them for a person with limits without reading its row.
type fileKey struct {
	id     int64
	status string
}

// filesSeen are the ids of the files v can see, in order: a present file by
// its id in their view, a missing one, which their view doesn't hold, by
// what limits read from its row.
func filesSeen(ctx context.Context, deps Deps, v *access.Viewer, keys []fileKey) ([]int64, error) {
	var missing []int64
	for _, k := range keys {
		if k.status != "present" {
			missing = append(missing, k.id)
		}
	}
	seen, err := missingFilesSeen(ctx, deps, v, missing)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(keys))
	for _, k := range keys {
		if (k.status == "present" && v.PresentFile(k.id)) || seen[k.id] {
			ids = append(ids, k.id)
		}
	}
	return ids, nil
}

// missingFilesSeen is which of some files, read row by row, v can see.
func missingFilesSeen(ctx context.Context, deps Deps, v *access.Viewer, ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	err := inChunks(ids, func(chunk []int64) error {
		refs, err := deps.Queries.ListFileRefsByIDs(ctx, chunk)
		for _, r := range refs {
			if v.File(r.Path, r.Height, deref(r.MovieID), r.EpisodeID) {
				out[r.ID] = true
			}
		}
		return err
	})
	return out, err
}
