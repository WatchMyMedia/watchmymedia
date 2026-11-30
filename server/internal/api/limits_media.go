package api

import (
	"context"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/playback"
)

// What a person with limits may have of the library's files, as the routes
// that serve files, plays, downloads and recordings ask it. A file is
// checked where it is served: its folder must be one of theirs, its quality
// within theirs, and its title one they can see. Anything that fails answers
// as a file that doesn't exist, so nothing says limits are there.

// fileSeen reports whether the request's viewer may have a file. It costs
// nothing for someone without limits.
func fileSeen(ctx context.Context, deps Deps, row db.MediaFile) bool {
	return fileSeenBy(ctx, deps.Queries, access.From(ctx), row)
}

// fileSeenBy is fileSeen for viewer v: in v's folders and quality, and its
// movie, one of its episodes, or for a trailer its movie, one v can see. A
// file matched to nothing has no rating, so the no-rating switch decides.
// Should its episodes not read, the file is kept back.
func fileSeenBy(ctx context.Context, q *db.Queries, v *access.Viewer, row db.MediaFile) bool {
	if !v.Limited() {
		return true
	}
	switch {
	case row.ExtraKind != nil:
		return v.File(row.Path, row.Height, deref(row.ExtraOf), 0)
	case row.MovieID != nil:
		return v.File(row.Path, row.Height, *row.MovieID, 0)
	}
	episodes, err := q.ListEpisodeIDsForFile(ctx, row.ID)
	if err != nil {
		return false
	}
	if len(episodes) == 0 {
		return v.File(row.Path, row.Height, 0, 0)
	}
	for _, e := range episodes {
		if v.File(row.Path, row.Height, 0, e) {
			return true
		}
	}
	return false
}

// fileSeenByID is fileSeen for a file known by id: false for one that
// doesn't exist, as for one the viewer may not have.
func fileSeenByID(ctx context.Context, deps Deps, id int64) bool {
	if !access.From(ctx).Limited() {
		return true
	}
	row, err := deps.Queries.GetMediaFile(ctx, id)
	return err == nil && fileSeen(ctx, deps, row)
}

// withinQuality reports whether a picture this tall is within the viewer's
// quality, by the label titles show it with: a file with no height is.
func withinQuality(v *access.Viewer, height int64) bool {
	most := v.MaxHeight()
	return most == 0 || height <= 0 || access.MaxHeight(access.QualityOf(height)) <= most
}

// capToViewer caps a play's profile at the viewer's quality when the file
// is above it, so it plays converted down to that quality and never as it
// is. A file within the quality is left to the profile, original included.
func capToViewer(ctx context.Context, height int64, p playback.Profile) playback.Profile {
	v := access.From(ctx)
	if withinQuality(v, height) {
		return p
	}
	most := v.MaxHeight()
	width := (most*16/9 + 1) / 2 * 2
	if p.MaxHeight <= 0 || p.MaxHeight > most {
		p.MaxHeight = most
	}
	if p.MaxWidth <= 0 || p.MaxWidth > width {
		p.MaxWidth = width
	}
	return p
}

// recordingSeen reports whether the request's viewer may see a recording.
// Once it is a file in a library it is that file; before, it has no title
// and no rating, so the no-rating switch decides, and the folder its file
// is being written in, when path names it.
func recordingSeen(ctx context.Context, deps Deps, r dvr.Recording, path string) bool {
	v := access.From(ctx)
	if !v.Limited() {
		return true
	}
	if r.MediaFileID != nil {
		if f, err := deps.Queries.GetMediaFile(ctx, *r.MediaFileID); err == nil {
			return fileSeen(ctx, deps, f)
		}
	}
	if path != "" {
		return v.File(path, nil, 0, 0)
	}
	return !v.Limits().HideUnrated
}

// liveAdmin is whether u counts as an admin for the household's Live TV
// switch: while an admin sees the server as someone else, whether that
// person is one.
func liveAdmin(ctx context.Context, deps Deps, u auth.User) bool {
	if as := access.SeenAs(ctx); as != 0 {
		p, err := deps.Queries.GetUser(ctx, as)
		return err == nil && p.IsAdmin == 1
	}
	return u.IsAdmin
}
