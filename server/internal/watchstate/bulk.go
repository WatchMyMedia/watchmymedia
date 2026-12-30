package watchstate

import (
	"context"
	"errors"
	"slices"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/lists"
)

// Several movies and episodes changed at once: marked watched or unwatched,
// or taken off Continue watching and put back. It is one change, as
// marking a season is: one transaction, one revision, one watch.changed for
// each type of item and a mark queued for Plex for each item it turns
// watched. What it replaced is kept in a Snapshot, from which Restore puts
// back exactly what was there, a place partway through included, for each
// row nothing has changed since.

// The bulk actions.
const (
	ActionWatched   = "watched"
	ActionUnwatched = "unwatched"
	ActionHide      = "hide"
	ActionUnhide    = "unhide"
)

// BulkChange is one action on several movies, episodes and shows the
// person can see, each named once. A show is marked as MarkShow marks it,
// by the same queries, so a selection of whole shows costs a few
// statements a show, not a few an episode. Hide and Unhide take movies and
// episodes.
type BulkChange struct {
	UserID   int64
	Action   string
	Movies   []int64
	Episodes []int64
	Shows    []int64
}

// BulkResult counts what a bulk change did.
type BulkResult struct {
	// Changed are the items that weren't as the action leaves them: not
	// watched before a mark, with something to clear before an unmark, on
	// Continue watching before Hide, off it before Unhide.
	Changed int
}

// Snapshot is what a bulk change replaced, for Restore. It holds only the
// rows the change touched.
type Snapshot struct {
	UserID   int64
	Action   string
	Revision int64 // the change's; 0 for Hide and Unhide, which take none
	items    []itemSnap
	shows    []showSnap
	sends    []db.PlexSendQueue
	// entries are the watchlist entries a mark took off, as titles the
	// person finished leave watchlists that remove them.
	entries []db.MediaListEntry
}

// Empty reports whether the change touched nothing, so there is nothing
// to put back.
func (s *Snapshot) Empty() bool {
	return s == nil || len(s.items) == 0 && len(s.shows) == 0
}

// itemSnap is one item's row and guard before and right after the change.
type itemSnap struct {
	itemType      string
	id            int64
	showID        int64 // an episode's show
	before, after *db.WatchState
	guardBefore   *db.WatchGuard
	guardAfter    *db.WatchGuard
}

// showSnap is a show's row off Continue watching before and after.
type showSnap struct {
	showID        int64
	before, after *db.ContinueHiddenShow
}

// Bulk makes the change. Ids are expected to name movies, episodes and
// shows that exist; one that doesn't has nothing written for it.
func (s *Service) Bulk(ctx context.Context, c BulkChange) (BulkResult, *Snapshot, error) {
	if c.Action != ActionWatched && c.Action != ActionUnwatched && c.Action != ActionHide && c.Action != ActionUnhide {
		return BulkResult{}, nil, errors.New("watchstate: a bulk change is watched, unwatched, hide or unhide")
	}
	marks := c.Action == ActionWatched || c.Action == ActionUnwatched
	var res BulkResult
	snap := &Snapshot{UserID: c.UserID, Action: c.Action}
	var movies, episodes, finishedMovies, finishedEpisodes []int64
	apply := func(q *db.Queries, rev int64) error {
		res, finishedMovies, finishedEpisodes = BulkResult{}, nil, nil
		snap.Revision, snap.items, snap.shows, snap.sends = rev, nil, nil, nil
		// The episodes a show's own queries mark or clear, which the
		// episodes named alone leave to them.
		covered := map[int64]bool{}
		var showEpisodes []int64
		if marks {
			for _, id := range c.Shows {
				all, err := q.ListShowEpisodeIDs(ctx, id)
				if err != nil {
					return err
				}
				showEpisodes = append(showEpisodes, all...)
				touched := all
				if c.Action == ActionWatched {
					if touched, err = q.ListMarkableShowEpisodeIDs(ctx, db.ListMarkableShowEpisodeIDsParams{ShowID: id, Today: today()}); err != nil {
						return err
					}
				}
				for _, e := range touched {
					covered[e] = true
				}
			}
		}
		var alone []int64
		for _, id := range c.Episodes {
			if !covered[id] {
				alone = append(alone, id)
			}
		}
		movies, episodes = c.Movies, union(c.Episodes, showEpisodes)
		shows, err := episodeShows(ctx, q, episodes)
		if err != nil {
			return err
		}
		// A mark brings a show back to Continue watching, and Hide and
		// Unhide take it off and put it back: Undo needs its row too.
		var showIDs []int64
		if c.Action != ActionUnwatched {
			seen := map[int64]bool{}
			for _, id := range episodes {
				if sh, ok := shows[id]; ok && !seen[sh] {
					seen[sh] = true
					showIDs = append(showIDs, sh)
				}
			}
		}
		hiddenBefore, err := hiddenShows(ctx, q, c.UserID, showIDs)
		if err != nil {
			return err
		}
		before := map[string]itemRows{}
		for _, k := range []typedIDs{{Movie, movies}, {Episode, episodes}} {
			if before[k.itemType], err = readItems(ctx, q, c.UserID, k, marks); err != nil {
				return err
			}
			snap.sends = append(snap.sends, before[k.itemType].sends...)
		}
		n, err := s.writeItems(ctx, q, rev, c, Movie, movies)
		if err != nil {
			return err
		}
		res.Changed += n
		if n, err = s.writeItems(ctx, q, rev, c, Episode, alone); err != nil {
			return err
		}
		res.Changed += n
		if marks {
			for _, id := range c.Shows {
				if err := markShow(ctx, q, rev, c.UserID, id, c.Action == ActionWatched); err != nil {
					return err
				}
			}
			if c.Action == ActionWatched {
				if _, err := inChunks(episodes, func(ids []int64) ([]struct{}, error) { return nil, bringBack(ctx, q, c.UserID, Episode, ids) }); err != nil {
					return err
				}
			} else {
				if err := dropSendsChunked(ctx, q, c.UserID, Movie, movies); err != nil {
					return err
				}
				if err := dropSendsChunked(ctx, q, c.UserID, Episode, alone); err != nil {
					return err
				}
			}
		}
		for _, k := range []typedIDs{{Movie, movies}, {Episode, episodes}} {
			after, err := readItems(ctx, q, c.UserID, k, false)
			if err != nil {
				return err
			}
			b := before[k.itemType]
			for _, id := range k.ids {
				it := itemSnap{itemType: k.itemType, id: id, showID: shows[id], before: b.states[id], after: after.states[id],
					guardBefore: b.guards[id], guardAfter: after.guards[id]}
				if sameState(it.before, it.after) && sameGuard(it.guardBefore, it.guardAfter) {
					continue
				}
				snap.items = append(snap.items, it)
				if !marks {
					continue
				}
				// A mark's or an unmark's count is what it turned.
				turned := c.Action == ActionWatched && (it.before == nil || it.before.Completed == 0) && it.after != nil && it.after.Completed == 1 ||
					c.Action == ActionUnwatched && it.before != nil && it.after == nil
				if !turned {
					continue
				}
				res.Changed++
				if c.Action == ActionWatched && k.itemType == Movie {
					finishedMovies = append(finishedMovies, id)
				} else if c.Action == ActionWatched {
					finishedEpisodes = append(finishedEpisodes, id)
				}
			}
		}
		hiddenAfter, err := hiddenShows(ctx, q, c.UserID, showIDs)
		if err != nil {
			return err
		}
		for _, id := range showIDs {
			b, a := hiddenBefore[id], hiddenAfter[id]
			if !sameHidden(b, a) {
				snap.shows = append(snap.shows, showSnap{showID: id, before: b, after: a})
			}
		}
		return nil
	}
	var err error
	if marks {
		err = s.change(ctx, apply)
	} else {
		// Taking an item off Continue watching keeps its place and takes
		// no revision, as Hide does.
		err = s.q.Transaction(ctx, func(q *db.Queries) error { return apply(q, 0) })
	}
	if err != nil {
		return BulkResult{}, nil, err
	}
	for _, k := range []typedIDs{{Movie, movies}, {Episode, episodes}} {
		ids := k.ids
		if !marks {
			// As Hide and Unhide do, only what came off the row or went
			// back on it.
			ids = nil
			for _, it := range snap.items {
				if it.itemType == k.itemType {
					ids = append(ids, it.id)
				}
			}
		}
		if len(ids) > 0 {
			s.publish(c.UserID, k.itemType, ids)
		}
	}
	snap.entries = append(snap.entries, s.leaveWatchlistsKeeping(ctx, c.UserID, Movie, finishedMovies)...)
	snap.entries = append(snap.entries, s.leaveWatchlistsKeeping(ctx, c.UserID, Episode, finishedEpisodes)...)
	return res, snap, nil
}

// markShow is MarkShow's writes, inside a bulk change's transaction.
func markShow(ctx context.Context, q *db.Queries, rev, userID, showID int64, watched bool) error {
	if !watched {
		if err := q.UnmarkShowWatched(ctx, db.UnmarkShowWatchedParams{UserID: userID, ShowID: showID}); err != nil {
			return err
		}
		if err := q.DropWaitingPlexSendsForShow(ctx, db.DropWaitingPlexSendsForShowParams{UserID: userID, ShowID: showID}); err != nil {
			return err
		}
		return q.ClaimShowWatchGuards(ctx, db.ClaimShowWatchGuardsParams{UserID: userID, Revision: rev, ShowID: showID})
	}
	day := today()
	queued, due := sendTimes()
	if err := q.QueuePlexSendsForShow(ctx, db.QueuePlexSendsForShowParams{Revision: rev, QueuedAt: queued, DueAt: due, UserID: userID, ShowID: showID, Today: day}); err != nil {
		return err
	}
	if err := q.MarkShowWatched(ctx, db.MarkShowWatchedParams{UserID: userID, ShowID: showID, Today: day}); err != nil {
		return err
	}
	return q.ClaimMarkedShowWatchGuards(ctx, db.ClaimMarkedShowWatchGuardsParams{UserID: userID, Revision: rev, ShowID: showID, Today: day})
}

// writeItems makes the change to items named one by one, and returns how
// many Hide or Unhide changed.
func (s *Service) writeItems(ctx context.Context, q *db.Queries, rev int64, c BulkChange, itemType string, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	states, _, err := rows(ctx, q, c.UserID, itemType, ids)
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, id := range ids {
		var n int64
		switch c.Action {
		case ActionWatched:
			if _, err = q.UpsertWatchState(ctx, db.UpsertWatchStateParams{UserID: c.UserID, ItemType: itemType, ItemID: id, Completed: 1}); err != nil {
				return 0, err
			}
			if was := states[id]; was == nil || was.Completed == 0 {
				err = queueSend(ctx, q, rev, c.UserID, itemType, id, SendMark, time.Now())
			}
		case ActionUnwatched:
			err = q.DeleteWatchState(ctx, db.DeleteWatchStateParams{UserID: c.UserID, ItemType: itemType, ItemID: id})
		case ActionHide:
			stamp := db.FormatTime(time.Now())
			n, err = q.HideFromContinueWatching(ctx, db.HideFromContinueWatchingParams{HiddenAt: &stamp, UserID: c.UserID, ItemType: itemType, ItemID: id})
			if err == nil && itemType == Episode {
				var shown int64
				shown, err = q.HideShowFromContinueWatching(ctx, db.HideShowFromContinueWatchingParams{UserID: c.UserID, HiddenAt: stamp, EpisodeID: id})
				n += shown
			}
		case ActionUnhide:
			n, err = q.UnhideFromContinueWatching(ctx, db.UnhideFromContinueWatchingParams{UserID: c.UserID, ItemType: itemType, ItemID: id})
			if err == nil && itemType == Episode {
				var shown int64
				shown, err = q.UnhideShowFromContinueWatching(ctx, db.UnhideShowFromContinueWatchingParams{UserID: c.UserID, EpisodeID: id})
				n += shown
			}
		}
		if err != nil {
			return 0, err
		}
		if n > 0 {
			changed++
		}
	}
	if c.Action == ActionWatched || c.Action == ActionUnwatched {
		if err := claim(ctx, q, rev, c.UserID, itemType, ids); err != nil {
			return 0, err
		}
	}
	return changed, nil
}

// itemRows are some items' rows, guards and the marks waiting to go to
// Plex for them.
type itemRows struct {
	states map[int64]*db.WatchState
	guards map[int64]*db.WatchGuard
	sends  []db.PlexSendQueue
}

func readItems(ctx context.Context, q *db.Queries, userID int64, k typedIDs, withSends bool) (itemRows, error) {
	var r itemRows
	if len(k.ids) == 0 {
		return r, nil
	}
	var err error
	if r.states, r.guards, err = rows(ctx, q, userID, k.itemType, k.ids); err != nil || !withSends {
		return r, err
	}
	// A mark replaces a mark still waiting to go to Plex, and an unmark
	// drops it: Undo puts it back.
	r.sends, err = inChunks(k.ids, func(ids []int64) ([]db.PlexSendQueue, error) {
		return q.ListWaitingPlexSendsFor(ctx, db.ListWaitingPlexSendsForParams{UserID: userID, ItemType: k.itemType, ItemIds: ids})
	})
	return r, err
}

type typedIDs struct {
	itemType string
	ids      []int64
}

// union is a then the ids of b it lacks, each once.
func union(a, b []int64) []int64 {
	seen := make(map[int64]bool, len(a)+len(b))
	out := make([]int64, 0, len(a)+len(b))
	for _, id := range slices.Concat(a, b) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// dropSendsChunked is dropSends for however many items.
func dropSendsChunked(ctx context.Context, q *db.Queries, userID int64, itemType string, ids []int64) error {
	_, err := inChunks(ids, func(ids []int64) ([]struct{}, error) { return nil, dropSends(ctx, q, userID, itemType, ids) })
	return err
}

// RestoreResult counts what Restore put back.
type RestoreResult struct {
	// Restored are the movies and episodes put back as they were.
	Restored int
	// Kept are those changed again since (played, marked, deleted), which
	// stay as they are now.
	Kept int
	// Shows are the shows put back off Continue watching, or back on it.
	Shows int
}

// Restore puts back what a bulk change replaced, row by row: each item's
// state and guard, the marks that were waiting to go to Plex, a show's
// place off Continue watching and the watchlist entries the change took
// off. An item whose row or guard is no longer what the change left, or
// which is gone, is left as it is now, and so are the show and its
// watchlist entries.
func (s *Service) Restore(ctx context.Context, snap *Snapshot) (RestoreResult, error) {
	var res RestoreResult
	var restored []typedIDs
	keptTitles := map[string][]int64{} // a kept item's movie or show, by type
	err := s.change(ctx, func(q *db.Queries, _ int64) (err error) {
		res, restored = RestoreResult{}, nil
		clear(keptTitles)
		keptShows := map[int64]bool{}
		for _, typ := range []string{Movie, Episode} {
			var items []itemSnap
			var ids []int64
			for _, it := range snap.items {
				if it.itemType == typ {
					items, ids = append(items, it), append(ids, it.id)
				}
			}
			if len(ids) == 0 {
				continue
			}
			states, guards, err := rows(ctx, q, snap.UserID, typ, ids)
			if err != nil {
				return err
			}
			here, err := existing(ctx, q, typ, ids)
			if err != nil {
				return err
			}
			var back, kept []int64
			for _, it := range items {
				if !here[it.id] || !sameState(states[it.id], it.after) || !sameGuard(guards[it.id], it.guardAfter) {
					res.Kept++
					kept = append(kept, it.id)
					keptShows[it.showID] = it.showID != 0
					continue
				}
				if err := putBack(ctx, q, snap.UserID, it); err != nil {
					return err
				}
				back = append(back, it.id)
			}
			res.Restored += len(back)
			if len(back) > 0 {
				restored = append(restored, typedIDs{typ, back})
				if err := s.restoreSends(ctx, q, snap, typ, back); err != nil {
					return err
				}
			}
			if len(kept) > 0 {
				if keptTitles[typ], err = keptTitleIDs(ctx, q, typ, kept); err != nil {
					return err
				}
			}
		}
		res.Shows, err = restoreShows(ctx, q, snap, keptShows)
		return err
	})
	if err != nil {
		return RestoreResult{}, err
	}
	for _, k := range restored {
		s.publish(snap.UserID, k.itemType, k.ids)
	}
	entries := slices.DeleteFunc(slices.Clone(snap.entries), func(e db.MediaListEntry) bool {
		typ := Movie
		if e.MediaType == "tv" {
			typ = Episode
		}
		return e.TmdbID == nil || slices.Contains(keptTitles[typ], *e.TmdbID)
	})
	if len(entries) > 0 {
		back, _, err := lists.RestoreEntries(ctx, s.q, entries)
		if err != nil {
			return res, err
		}
		s.publishLists(snap.UserID, back)
	}
	return res, nil
}

// putBack writes an item's row and guard as they were before the change.
func putBack(ctx context.Context, q *db.Queries, userID int64, it itemSnap) error {
	var err error
	if b := it.before; b == nil {
		err = q.DeleteWatchState(ctx, db.DeleteWatchStateParams{UserID: userID, ItemType: it.itemType, ItemID: it.id})
	} else {
		err = q.ReplaceWatchState(ctx, db.ReplaceWatchStateParams{UserID: userID, ItemType: it.itemType, ItemID: it.id, MediaFileID: b.MediaFileID,
			PositionMs: b.PositionMs, DurationMs: b.DurationMs, Completed: b.Completed, UpdatedAt: b.UpdatedAt, HiddenAt: b.HiddenAt})
	}
	if err != nil {
		return err
	}
	if g := it.guardBefore; g == nil {
		return q.DeleteWatchGuard(ctx, db.DeleteWatchGuardParams{UserID: userID, ItemType: it.itemType, ItemID: it.id})
	} else if !sameGuard(g, it.guardAfter) {
		return q.RestoreWatchGuard(ctx, db.RestoreWatchGuardParams{UserID: userID, ItemType: it.itemType, ItemID: it.id, Owner: g.Owner,
			Revision: g.Revision, ImportRun: g.ImportRun, UpdatedAt: g.UpdatedAt})
	}
	return nil
}

// restoreSends drops what the change queued for Plex for items put back and
// puts back what was waiting for them before it.
func (s *Service) restoreSends(ctx context.Context, q *db.Queries, snap *Snapshot, typ string, ids []int64) error {
	if err := dropSendsChunked(ctx, q, snap.UserID, typ, ids); err != nil {
		return err
	}
	back := make(map[int64]bool, len(ids))
	for _, id := range ids {
		back[id] = true
	}
	for _, r := range snap.sends {
		if r.ItemType != typ || !back[r.ItemID] {
			continue
		}
		if err := q.RestorePlexSend(ctx, db.RestorePlexSendParams{ItemType: r.ItemType, ItemID: r.ItemID, Kind: r.Kind, Revision: r.Revision,
			ChangedAt: r.ChangedAt, QueuedAt: r.QueuedAt, DueAt: r.DueAt, Attempts: r.Attempts, AttemptedAt: r.AttemptedAt,
			AttemptViews: r.AttemptViews, Outcome: r.Outcome, ConnectionID: r.ConnectionID, UserID: r.UserID, PlexUserID: r.PlexUserID}); err != nil {
			return err
		}
	}
	return nil
}

// restoreShows puts back each show's place off Continue watching that is
// still as the change left it, unless one of its episodes was kept.
func restoreShows(ctx context.Context, q *db.Queries, snap *Snapshot, keptShows map[int64]bool) (int, error) {
	if len(snap.shows) == 0 {
		return 0, nil
	}
	ids := make([]int64, 0, len(snap.shows))
	for _, sh := range snap.shows {
		ids = append(ids, sh.showID)
	}
	current, err := hiddenShows(ctx, q, snap.UserID, ids)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, sh := range snap.shows {
		if keptShows[sh.showID] || !sameHidden(current[sh.showID], sh.after) {
			continue
		}
		if sh.before == nil {
			err = q.DeleteHiddenShow(ctx, db.DeleteHiddenShowParams{UserID: snap.UserID, ShowID: sh.showID})
		} else {
			err = q.RestoreHiddenShow(ctx, db.RestoreHiddenShowParams{UserID: snap.UserID, HiddenAt: sh.before.HiddenAt, ShowID: sh.showID})
		}
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// rows reads a person's state and guard on some items, by id.
func rows(ctx context.Context, q *db.Queries, userID int64, itemType string, ids []int64) (map[int64]*db.WatchState, map[int64]*db.WatchGuard, error) {
	states, err := inChunks(ids, func(ids []int64) ([]db.WatchState, error) {
		return q.ListWatchStatesFor(ctx, db.ListWatchStatesForParams{UserID: userID, ItemType: itemType, ItemIds: ids})
	})
	if err != nil {
		return nil, nil, err
	}
	guards, err := inChunks(ids, func(ids []int64) ([]db.WatchGuard, error) {
		return q.ListWatchGuardsFor(ctx, db.ListWatchGuardsForParams{UserID: userID, ItemType: itemType, ItemIds: ids})
	})
	if err != nil {
		return nil, nil, err
	}
	byState := make(map[int64]*db.WatchState, len(states))
	for i := range states {
		byState[states[i].ItemID] = &states[i]
	}
	byGuard := make(map[int64]*db.WatchGuard, len(guards))
	for i := range guards {
		byGuard[guards[i].ItemID] = &guards[i]
	}
	return byState, byGuard, nil
}

// hiddenShows reads a person's rows off Continue watching for some shows.
func hiddenShows(ctx context.Context, q *db.Queries, userID int64, showIDs []int64) (map[int64]*db.ContinueHiddenShow, error) {
	if len(showIDs) == 0 {
		return nil, nil
	}
	got, err := inChunks(showIDs, func(ids []int64) ([]db.ContinueHiddenShow, error) {
		return q.ListHiddenShowsFor(ctx, db.ListHiddenShowsForParams{UserID: userID, ShowIds: ids})
	})
	out := make(map[int64]*db.ContinueHiddenShow, len(got))
	for i := range got {
		out[got[i].ShowID] = &got[i]
	}
	return out, err
}

// episodeShows is each episode's show.
func episodeShows(ctx context.Context, q *db.Queries, ids []int64) (map[int64]int64, error) {
	got, err := inChunks(ids, func(ids []int64) ([]db.ListEpisodeShowPairsRow, error) { return q.ListEpisodeShowPairs(ctx, ids) })
	out := make(map[int64]int64, len(got))
	for _, r := range got {
		out[r.ID] = r.ShowID
	}
	return out, err
}

// existing says which of some movies or episodes are still here.
func existing(ctx context.Context, q *db.Queries, itemType string, ids []int64) (map[int64]bool, error) {
	got, err := inChunks(ids, func(ids []int64) ([]int64, error) {
		if itemType == Movie {
			return q.ListExistingMovieIDs(ctx, ids)
		}
		return q.ListExistingEpisodeIDs(ctx, ids)
	})
	out := make(map[int64]bool, len(got))
	for _, id := range got {
		out[id] = true
	}
	return out, err
}

// keptTitleIDs are the TMDB ids of the movies, or the episodes' shows, of
// items Restore left as they are.
func keptTitleIDs(ctx context.Context, q *db.Queries, itemType string, ids []int64) ([]int64, error) {
	return inChunks(ids, func(ids []int64) ([]int64, error) {
		if itemType == Movie {
			return q.ListMovieTMDBIDs(ctx, ids)
		}
		return q.ListEpisodeShowTMDBIDs(ctx, ids)
	})
}

// chunkSize keeps a query's list of ids well inside SQLite's limit on
// parameters.
const chunkSize = 500

// inChunks runs fn over ids a chunk at a time and joins what it returns.
func inChunks[T any](ids []int64, fn func([]int64) ([]T, error)) ([]T, error) {
	var out []T
	for chunk := range slices.Chunk(ids, chunkSize) {
		got, err := fn(chunk)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

func sameState(a, b *db.WatchState) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.PositionMs == b.PositionMs && a.DurationMs == b.DurationMs && a.Completed == b.Completed && a.UpdatedAt == b.UpdatedAt &&
		samePtr(a.MediaFileID, b.MediaFileID) && samePtr(a.HiddenAt, b.HiddenAt)
}

func sameGuard(a, b *db.WatchGuard) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Owner == b.Owner && a.Revision == b.Revision && a.UpdatedAt == b.UpdatedAt && samePtr(a.ImportRun, b.ImportRun)
}

func sameHidden(a, b *db.ContinueHiddenShow) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.HiddenAt == b.HiddenAt
}

func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ShowEpisodes are the episodes a bulk change takes a show as: for a mark,
// those marking the show marks (aired by today or with a file here,
// specials included); for an unmark, every one.
func (s *Service) ShowEpisodes(ctx context.Context, showID int64, watched bool) ([]int64, error) {
	if !watched {
		return s.q.ListShowEpisodeIDs(ctx, showID)
	}
	return s.q.ListMarkableShowEpisodeIDs(ctx, db.ListMarkableShowEpisodeIDsParams{ShowID: showID, Today: today()})
}

// Through are the episodes Mark watched up to here marks for an episode:
// itself and, in the show's numbered seasons, every one before it that has
// aired or has a file here, earlier seasons included. Specials are left
// out, and a special marks only itself.
func (s *Service) Through(ctx context.Context, episodeID int64) ([]int64, error) {
	e, err := s.q.GetEpisode(ctx, episodeID)
	if err != nil {
		return nil, err
	}
	season, err := s.q.GetSeason(ctx, e.SeasonID)
	if err != nil {
		return nil, err
	}
	if season.Number <= 0 {
		return []int64{episodeID}, nil
	}
	before, err := s.q.ListMarkableEpisodesBefore(ctx, db.ListMarkableEpisodesBeforeParams{ShowID: e.ShowID,
		SeasonNumber: season.Number, EpisodeNumber: e.Number, Today: today()})
	if err != nil {
		return nil, err
	}
	return append(before, episodeID), nil
}
