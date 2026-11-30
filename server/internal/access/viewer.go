package access

import (
	"context"

	"watchmymedia/server/internal/library"
)

// Viewer is what one person with limits can see, as every route asks it. A
// nil *Viewer is someone without limits (and every admin): each method
// answers yes and costs nothing, so call sites never check for nil.
type Viewer struct {
	UserID int64
	limits *Limits
	// folders are the paths of the folders the person can watch from; nil
	// with every folder.
	folders  []string
	movies   map[int64]struct{}
	shows    map[int64]struct{}
	episodes map[int64]struct{}
	// files are the present files the person can play, so counts of a
	// whole library ask by id rather than read every file's row.
	files map[int64]struct{}
}

func newViewer(userID int64, l *Limits, lib *Library, d *Decision) *Viewer {
	v := &Viewer{UserID: userID, limits: l, movies: d.Movies, shows: d.Shows, episodes: d.Episodes, files: playable(lib, l, d)}
	if !l.AllFolders {
		v.folders = []string{}
		for _, fo := range lib.Folders {
			if l.Folders[fo.ID] {
				v.folders = append(v.folders, fo.Path)
			}
		}
	}
	return v
}

// playable are the files of lib that File allows under l, given what d
// decided of their titles.
func playable(lib *Library, l *Limits, d *Decision) map[int64]struct{} {
	lib.index()
	out := make(map[int64]struct{}, len(lib.Files))
	for _, f := range lib.Files {
		if !l.folderAllows(lib.folderOf[f.ID]) || !l.qualityAllows(QualityOf(f.Height)) {
			continue
		}
		ok := !l.HideUnrated
		switch {
		case f.MovieID != 0:
			_, ok = d.Movies[f.MovieID]
		case f.EpisodeID != 0:
			_, ok = d.Episodes[f.EpisodeID]
		}
		if ok {
			out[f.ID] = struct{}{}
		}
	}
	return out
}

// Limited reports whether the viewer has limits at all.
func (v *Viewer) Limited() bool { return v != nil }

// Limits are the viewer's limits; nil without any.
func (v *Viewer) Limits() *Limits {
	if v == nil {
		return nil
	}
	return v.limits
}

// Movie reports whether the person can see a movie.
func (v *Viewer) Movie(id int64) bool {
	if v == nil {
		return true
	}
	_, ok := v.movies[id]
	return ok
}

// Show reports whether the person can see a show: one with at least one
// episode they can watch.
func (v *Viewer) Show(id int64) bool {
	if v == nil {
		return true
	}
	_, ok := v.shows[id]
	return ok
}

// Episode reports whether the person can see an episode.
func (v *Viewer) Episode(id int64) bool {
	if v == nil {
		return true
	}
	_, ok := v.episodes[id]
	return ok
}

// Title reports whether the person can see a movie or show by kind
// ("movie", or "show" and "tv").
func (v *Viewer) Title(kind string, id int64) bool {
	switch kind {
	case KindMovie:
		return v.Movie(id)
	case KindShow, "tv":
		return v.Show(id)
	case "episode":
		return v.Episode(id)
	}
	return v == nil
}

// FileAllowed reports whether a file at path with this height is within the
// person's folders and quality, whatever its title.
func (v *Viewer) FileAllowed(path string, height *int64) bool {
	if v == nil {
		return true
	}
	if v.folders != nil {
		in := false
		for _, f := range v.folders {
			if _, ok := library.Below(f, path); ok {
				in = true
				break
			}
		}
		if !in {
			return false
		}
	}
	var h int64
	if height != nil {
		h = *height
	}
	return v.limits.qualityAllows(QualityOf(h))
}

// File reports whether the person can play a file: it is within their
// folders and quality, and its movie or episode is one they can see. An
// unmatched file has no rating, so it follows the no-rating switch.
func (v *Viewer) File(path string, height *int64, movieID, episodeID int64) bool {
	if v == nil {
		return true
	}
	if !v.FileAllowed(path, height) {
		return false
	}
	switch {
	case movieID != 0:
		return v.Movie(movieID)
	case episodeID != 0:
		return v.Episode(episodeID)
	}
	return !v.limits.HideUnrated
}

// PresentFile reports, by id, whether a file that was present when the
// person's view was last worked out is one File allows. A file found since
// is not, until the view is worked out again, as a title found since isn't.
func (v *Viewer) PresentFile(id int64) bool {
	if v == nil {
		return true
	}
	_, ok := v.files[id]
	return ok
}

// MaxQuality is the highest quality the person can play, "" for any.
func (v *Viewer) MaxQuality() string {
	if v == nil {
		return ""
	}
	return v.limits.MaxQuality
}

// MaxHeight caps a play: the tallest picture the person's quality allows,
// 0 for no cap.
func (v *Viewer) MaxHeight() int {
	return MaxHeight(v.MaxQuality())
}

// LiveTV reports whether the person's own Live TV switch is on.
func (v *Viewer) LiveTV() bool {
	return v == nil || v.limits.LiveTV
}

// Visible counts the movies, shows and episodes the person can see.
func (v *Viewer) Visible() Counts {
	if v == nil {
		return Counts{}
	}
	return Counts{Movies: len(v.movies), Shows: len(v.shows), Episodes: len(v.episodes)}
}

type viewerKey struct{}

// WithViewer puts the request's viewer on its context.
func WithViewer(ctx context.Context, v *Viewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, v)
}

// From is the request's viewer: nil for someone without limits.
func From(ctx context.Context) *Viewer {
	v, _ := ctx.Value(viewerKey{}).(*Viewer)
	return v
}

type asKey struct{}

// SeeingAs marks a request an admin makes as another person, read-only.
func SeeingAs(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, asKey{}, userID)
}

// SeenAs is the person an admin's request sees the server as, 0 for none.
// Rows personal to someone (Continue watching, their lists) are left out
// of such a request.
func SeenAs(ctx context.Context) int64 {
	id, _ := ctx.Value(asKey{}).(int64)
	return id
}

// Filter keeps the items the viewer can see, in order. id names each
// item's kind and id; an item with kind "" is kept.
func Filter[T any](v *Viewer, items []T, id func(T) (kind string, id int64)) []T {
	if v == nil {
		return items
	}
	out := items[:0:0]
	for _, it := range items {
		kind, n := id(it)
		if kind == "" || v.Title(kind, n) {
			out = append(out, it)
		}
	}
	return out
}
