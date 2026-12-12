package metadata

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"golang.org/x/sync/errgroup"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/tmdb"
)

// The record of match changes (internal/matchlog) hooks in here. Every write
// of a file's match goes through record, which reads what the file was
// matched to before and tells the ChangeLog what it becomes, in the same
// transaction: a match by hand, a group, a line-up, a rematch, a scan's
// match and an undo alike. Each exported entry point starts one decision
// (Batch), so the files it moves to one show or movie are one change.

// FileMatch is what a file is matched to, as record writes it.
type FileMatch struct {
	Status string
	Locked bool
	// MovieID is the file's movie; EpisodeIDs its episodes, those named
	// after the file included (an unmatched file plays as them).
	MovieID    *int64
	EpisodeIDs []int64
}

// FileChange is one file's match being written.
type FileChange struct {
	FileID        int64
	Before, After FileMatch
	// Server is set when the server matched the file on its own: ByRule
	// when it went by a show or a line-up a person remembered for the
	// file's folder, ByScan otherwise. Empty for a person's choice.
	Server string
}

// What the server matched a file by, in FileChange.Server.
const (
	ByScan = "scan"
	ByRule = "rule"
)

// ChangeLog keeps the record of match changes.
type ChangeLog interface {
	// Batch returns ctx carrying one decision, unless it carries one
	// already.
	Batch(ctx context.Context) context.Context
	// Record is called in the transaction that writes a file's match,
	// after the write. It runs again when the transaction is tried again.
	Record(ctx context.Context, q *db.Queries, c FileChange) error
	// Done is called once the write committed, or failed for good.
	Done(ctx context.Context, fileID int64, committed bool)
}

// SetChanges gives the matcher the record of match changes; without one,
// nothing is recorded.
func (m *Matcher) SetChanges(c ChangeLog) { m.changes.Store(&c) }

func (m *Matcher) changeLog() ChangeLog {
	if c := m.changes.Load(); c != nil {
		return *c
	}
	return nil
}

// batch starts a decision on ctx, when there is a record to keep.
func (m *Matcher) batch(ctx context.Context) context.Context {
	if c := m.changeLog(); c != nil {
		return c.Batch(ctx)
	}
	return ctx
}

type serverKey struct{}

// byServer marks ctx as the server matching a file on its own, by what a
// person remembered for its folder when ruled.
func byServer(ctx context.Context, ruled bool) context.Context {
	if ruled {
		return context.WithValue(ctx, serverKey{}, ByRule)
	}
	return context.WithValue(ctx, serverKey{}, ByScan)
}

func serverOf(ctx context.Context) string { v, _ := ctx.Value(serverKey{}).(string); return v }

// fileMatch reads what a file is matched to now, with q.
func fileMatch(ctx context.Context, q *db.Queries, fileID int64) (FileMatch, error) {
	f, err := q.GetFileMatchState(ctx, fileID)
	if err != nil {
		return FileMatch{}, err
	}
	eps, err := q.ListEpisodeIDsForFile(ctx, fileID)
	if err != nil {
		return FileMatch{}, err
	}
	slices.Sort(eps)
	return FileMatch{Status: f.MatchStatus, Locked: f.MatchLocked != 0, MovieID: f.MovieID, EpisodeIDs: eps}, nil
}

// EpisodeNumber is an episode by its season and number.
type EpisodeNumber struct {
	Season, Number int
}

// Target is a match by TMDB ids and numbers, which outlives the rows a
// show or movie is stored as.
type Target struct {
	// Movie is a movie's TMDB id; Show a show's, with Episodes.
	Movie    int
	Show     int
	Episodes []EpisodeNumber
}

// Empty reports whether t matches nothing.
func (t Target) Empty() bool { return t.Movie == 0 && (t.Show == 0 || len(t.Episodes) == 0) }

// Put matches a file to t as a person's choice, locked so automatic runs
// leave it alone, or with an empty t leaves it with status (unmatched or
// failed) and no match, locked too: an undo or a proposal is a person's
// decision about the file, which the daily retry must not undo. The
// episodes are found through the matcher's own paths, so a show that was
// removed since is stored again.
func (m *Matcher) Put(ctx context.Context, lib db.Library, f db.MediaFile, t Target, status string, note string) error {
	ctx = m.batch(ctx)
	lib, _ = m.rooted(ctx, lib, []db.MediaFile{f})
	if t.Empty() {
		if status == StatusMatched || status == StatusPending || status == "" {
			status = StatusUnmatched
		}
		var msg *string
		if note != "" {
			msg = &note
		}
		return m.record(ctx, f.ID, status, nil, nil, nil, msg, true)
	}
	if t.Movie != 0 {
		if lib.Type != library.TypeMovie {
			return fmt.Errorf("a movie can't go in a %s library", lib.Type)
		}
		id, err := m.storeMovie(ctx, lib, t.Movie)
		if err != nil {
			return err
		}
		if err := m.record(ctx, f.ID, StatusMatched, &id, nil, nil, nil, true); err != nil {
			return err
		}
		m.linkTrailers(ctx, lib)
		return nil
	}
	if lib.Type != library.TypeTV {
		return fmt.Errorf("episodes can't go in a %s library", lib.Type)
	}
	bySeason := map[int][]int{}
	for _, e := range t.Episodes {
		bySeason[e.Season] = append(bySeason[e.Season], e.Number)
	}
	seasons := make([]int, 0, len(bySeason))
	for s := range bySeason {
		seasons = append(seasons, s)
	}
	sort.Ints(seasons)
	var ids []int64
	for _, s := range seasons {
		got, err := m.linkEpisodes(ctx, lib, t.Show, s, bySeason[s])
		if err != nil {
			return err
		}
		if len(got) != len(bySeason[s]) {
			return noMatch("TMDB no longer lists every one of season %d's episodes %v", s, bySeason[s])
		}
		ids = append(ids, got...)
	}
	return m.record(ctx, f.ID, StatusMatched, nil, ids, nil, nil, true)
}

// ShowEpisodes is a TMDB show and each of its seasons with their episodes,
// specials included, reused for ten minutes as line-ups are. A season TMDB
// lists without a page of its own comes back with no episodes.
func (m *Matcher) ShowEpisodes(ctx context.Context, tmdbID int) (*tmdb.TVShow, []*tmdb.Season, error) {
	tv, err := m.getTV(ctx, tmdbID)
	if err != nil {
		return nil, nil, err
	}
	seasons := make([]*tmdb.Season, len(tv.Seasons))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(seasonFetches)
	for i, s := range tv.Seasons {
		g.Go(func() error {
			got, err := m.seasonList(gctx, tv.ID, s.SeasonNumber)
			switch {
			case errors.Is(err, tmdb.ErrNotFound):
				got = &tmdb.Season{SeasonNumber: s.SeasonNumber, Name: s.Name, AirDate: s.AirDate}
			case err != nil:
				return err
			}
			seasons[i] = got
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, nil, err
	}
	sort.SliceStable(seasons, func(a, b int) bool { return seasons[a].SeasonNumber < seasons[b].SeasonNumber })
	return tv, seasons, nil
}

// TV is a TMDB show's details, reused for ten minutes as line-ups reuse
// them.
func (m *Matcher) TV(ctx context.Context, tmdbID int) (*tmdb.TVShow, error) {
	return m.getTV(ctx, tmdbID)
}

// Movie is a TMDB movie's details.
func (m *Matcher) Movie(ctx context.Context, tmdbID int) (*tmdb.Movie, error) {
	return m.tmdb.GetMovie(ctx, tmdbID)
}

// Hint is the movie or show Radarr or Sonarr knows a file's folder as, by
// TMDB id, or zeros.
func (m *Matcher) Hint(lib db.Library, path string) (tmdbID, tvdbID int) {
	if h := m.hints.Load(); h != nil && *h != nil {
		return (*h)(lib, path)
	}
	return 0, 0
}

// SameName reports whether an episode title in a file's name is TMDB's
// title, as line-ups compare them.
func SameName(tmdbName, fileName string) bool { return sameName(tmdbName, fileName) }

// NameKey is an episode title as line-ups compare titles, with the spaces
// taken out: two titles with the same key are the same name.
func NameKey(s string) string { return strings.ReplaceAll(normalize(s), " ", "") }

// FolderOverride is the TMDB id a person chose for a file's folder, if
// any; lib is as read from the folder the file is in (library.At).
func (m *Matcher) FolderOverride(ctx context.Context, lib db.Library, f db.MediaFile) (int, bool) {
	if id := m.folderOverride(ctx, lib, f); id != nil {
		return *id, true
	}
	return 0, false
}

// FolderLineUp is the line-up a person remembered for a file's folder that
// covers its season and first episode, if any.
func (m *Matcher) FolderLineUp(ctx context.Context, lib db.Library, f db.MediaFile) (SeasonRule, bool) {
	return m.seasonRule(ctx, lib, f, guessOf(f))
}

// FolderShow is the TMDB show the other episodes in a file's folder are
// linked to, if any.
func (m *Matcher) FolderShow(ctx context.Context, lib db.Library, f db.MediaFile) (int, bool) {
	return m.folderShow(ctx, lib, f)
}
