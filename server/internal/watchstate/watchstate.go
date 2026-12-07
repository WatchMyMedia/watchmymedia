// Package watchstate makes every change to people's watch state: progress
// from players, watched and unwatched marks on items, seasons and shows,
// playback starts, rematches and, later, imports from another server.
// Each change runs in one transaction that takes the
// next revision and leaves a guard per user and item saying whether the
// user's own choice or an import decided it. An import may only fill an item
// with no guard, so a local mark, unfinished play, rewatch or unwatch always
// survives it. An unwatch still deletes the watch_state row, as the API has
// always shown it, but keeps its guard.
//
// The service keeps no state of its own: instances over one database share
// its guards, and SQLite's write lock orders their changes.
package watchstate

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
)

// Item types, as watch_state stores them.
const (
	Movie   = "movie"
	Episode = "episode"
)

// Service changes watch state. Use New.
type Service struct {
	q   *db.Queries
	bus *events.Bus
}

// New returns a service over q. Changes are announced on bus after they
// commit; a nil bus announces nothing.
func New(q *db.Queries, bus *events.Bus) *Service {
	return &Service{q: q, bus: bus}
}

// WatchChanged tells a user's screens that their progress or watched marks
// changed, so lists such as Continue watching can refetch.
type WatchChanged struct {
	ItemType string  `json:"itemType" enum:"movie,episode"`
	ItemIDs  []int64 `json:"itemIds" nullable:"false" doc:"The movies or episodes that changed."`
}

// publish sends watch.changed to the user alone. Call it after the change
// commits.
func (s *Service) publish(userID int64, itemType string, ids []int64) {
	if s.bus == nil {
		return
	}
	s.bus.Publish(events.Event{Type: "watch.changed", Data: WatchChanged{ItemType: itemType, ItemIDs: ids}, To: &events.Audience{UserID: userID, Private: true}})
}

// change runs fn in a transaction whose first statement takes the next
// revision. Transactions begin IMMEDIATE (db.Open), so it holds the
// database's write lock from the start: what fn reads cannot change under
// it before it commits.
func (s *Service) change(ctx context.Context, fn func(q *db.Queries, rev int64) error) error {
	return s.q.Transaction(ctx, func(q *db.Queries) error {
		rev, err := q.NextWatchRevision(ctx)
		if err != nil {
			return err
		}
		return fn(q, rev)
	})
}

// claim makes the user's own choice decide each item.
func claim(ctx context.Context, q *db.Queries, rev, userID int64, itemType string, ids []int64) error {
	for _, id := range ids {
		if err := q.ClaimWatchGuard(ctx, db.ClaimWatchGuardParams{UserID: userID, ItemType: itemType, ItemID: id, Revision: rev}); err != nil {
			return err
		}
	}
	return nil
}

// Progress is a player's report of its position in a file.
type Progress struct {
	UserID int64
	// ItemType and ItemIDs are the file's movie, or every episode it holds.
	ItemType   string
	ItemIDs    []int64
	FileID     int64
	PositionMs int64
	DurationMs int64
	// Completed marks the items watched, at position 0.
	Completed bool
	// Playing is a heartbeat from a running play: it announces a change only
	// when an item is started or finished, not at every report.
	Playing bool
}

// Report saves a position on every item of the file and returns the state
// saved on the last one. Lists change when an item is started, finished or
// left (paused, stopped, or a report from outside a play), so only those
// reports announce a change.
func (s *Service) Report(ctx context.Context, p Progress) (db.WatchState, error) {
	if len(p.ItemIDs) == 0 {
		return db.WatchState{}, errors.New("watchstate: a report needs an item")
	}
	completed := db.BoolInt(p.Completed)
	var last db.WatchState
	notify := !p.Playing
	err := s.change(ctx, func(q *db.Queries, rev int64) error {
		prev, err := q.GetWatchState(ctx, db.GetWatchStateParams{UserID: p.UserID, ItemType: p.ItemType, ItemID: p.ItemIDs[0]})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			notify = true
		case err != nil:
			return err
		case prev.Completed != completed:
			notify = true
		}
		fileID := p.FileID
		for _, id := range p.ItemIDs {
			// A play that turns an item watched goes to Plex; later
			// reports while the credits roll find it watched already.
			var finished bool
			if p.Completed {
				was, err := wasWatched(ctx, q, p.UserID, p.ItemType, id)
				if err != nil {
					return err
				}
				finished = !was
			}
			last, err = q.UpsertWatchState(ctx, db.UpsertWatchStateParams{
				UserID: p.UserID, ItemType: p.ItemType, ItemID: id, MediaFileID: &fileID, PositionMs: p.PositionMs, DurationMs: p.DurationMs, Completed: completed,
			})
			if err != nil {
				return err
			}
			if finished {
				if err := queueSend(ctx, q, rev, p.UserID, p.ItemType, id, SendPlay, time.Now()); err != nil {
					return err
				}
			}
		}
		if err := bringBack(ctx, q, p.UserID, p.ItemType, p.ItemIDs); err != nil {
			return err
		}
		return claim(ctx, q, rev, p.UserID, p.ItemType, p.ItemIDs)
	})
	if err != nil {
		return db.WatchState{}, err
	}
	if notify {
		s.publish(p.UserID, p.ItemType, p.ItemIDs)
	}
	if p.Completed {
		s.leaveWatchlists(ctx, p.UserID, p.ItemType, p.ItemIDs)
	}
	return last, nil
}

// Claim records that the user started playing the items, before any
// progress is saved: an import arriving before the first report, or with
// none at all, leaves them alone.
func (s *Service) Claim(ctx context.Context, userID int64, itemType string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	return s.change(ctx, func(q *db.Queries, rev int64) error {
		return claim(ctx, q, rev, userID, itemType, ids)
	})
}

// MarkWatched marks an item watched and clears its position.
func (s *Service) MarkWatched(ctx context.Context, userID int64, itemType string, id int64) error {
	err := s.change(ctx, func(q *db.Queries, rev int64) error {
		was, err := wasWatched(ctx, q, userID, itemType, id)
		if err != nil {
			return err
		}
		if _, err := q.UpsertWatchState(ctx, db.UpsertWatchStateParams{UserID: userID, ItemType: itemType, ItemID: id, Completed: 1}); err != nil {
			return err
		}
		if !was {
			if err := queueSend(ctx, q, rev, userID, itemType, id, SendMark, time.Now()); err != nil {
				return err
			}
		}
		if err := bringBack(ctx, q, userID, itemType, []int64{id}); err != nil {
			return err
		}
		return claim(ctx, q, rev, userID, itemType, []int64{id})
	})
	if err == nil {
		s.publish(userID, itemType, []int64{id})
		s.leaveWatchlists(ctx, userID, itemType, []int64{id})
	}
	return err
}

// MarkUnwatched clears an item's progress and watched mark. Its guard stays,
// so no import marks it watched again.
func (s *Service) MarkUnwatched(ctx context.Context, userID int64, itemType string, id int64) error {
	err := s.change(ctx, func(q *db.Queries, rev int64) error {
		if err := q.DeleteWatchState(ctx, db.DeleteWatchStateParams{UserID: userID, ItemType: itemType, ItemID: id}); err != nil {
			return err
		}
		if err := dropSends(ctx, q, userID, itemType, []int64{id}); err != nil {
			return err
		}
		return claim(ctx, q, rev, userID, itemType, []int64{id})
	})
	if err == nil {
		s.publish(userID, itemType, []int64{id})
	}
	return err
}

// Hide takes an item off the user's Continue watching and keeps its place:
// the position, the watched mark and the guard stay as they are, so it
// takes no revision. A progress report on the item, here or from offline,
// brings it back; an import does not. For an episode Continue watching
// offers as its show's next, one not started after one finished, it takes
// the show off until the user plays or marks one of the show's episodes
// here. Nothing happens for any other item with no state, or one off the
// row already.
func (s *Service) Hide(ctx context.Context, userID int64, itemType string, id int64) error {
	now := db.FormatTime(time.Now())
	n, err := s.q.HideFromContinueWatching(ctx, db.HideFromContinueWatchingParams{
		HiddenAt: &now, UserID: userID, ItemType: itemType, ItemID: id,
	})
	if err == nil && itemType == Episode {
		var shows int64
		shows, err = s.q.HideShowFromContinueWatching(ctx, db.HideShowFromContinueWatchingParams{UserID: userID, HiddenAt: now, EpisodeID: id})
		n += shows
	}
	if err == nil && n > 0 {
		s.publish(userID, itemType, []int64{id})
	}
	return err
}

// Unhide puts an item Hide took off Continue watching back on it, or the
// show Hide took off at that episode.
func (s *Service) Unhide(ctx context.Context, userID int64, itemType string, id int64) error {
	n, err := s.q.UnhideFromContinueWatching(ctx, db.UnhideFromContinueWatchingParams{UserID: userID, ItemType: itemType, ItemID: id})
	if err == nil && itemType == Episode {
		var shows int64
		shows, err = s.q.UnhideShowFromContinueWatching(ctx, db.UnhideShowFromContinueWatchingParams{UserID: userID, EpisodeID: id})
		n += shows
	}
	if err == nil && n > 0 {
		s.publish(userID, itemType, []int64{id})
	}
	return err
}

// bringBack puts the shows of episodes the user played or marked watched
// here back on their Continue watching, if Hide took them off.
func bringBack(ctx context.Context, q *db.Queries, userID int64, itemType string, ids []int64) error {
	if itemType != Episode || len(ids) == 0 {
		return nil
	}
	return q.ClearHiddenShowsForEpisodes(ctx, db.ClearHiddenShowsForEpisodesParams{UserID: userID, EpisodeIds: ids})
}

// today is the date an episode must have aired by to be marked watched with
// its season or show, as Episode.aired reads it (UTC).
func today() *string { return new(time.Now().UTC().Format(time.DateOnly)) }

// MarkSeason marks a season's episodes watched, or clears their marks and
// progress. Marking leaves out what can't have been watched: an episode
// TMDB lists that hasn't aired (no air date, or a later one) and has no
// file here, so it is unwatched and new when it comes. What is marked, or
// on clearing every episode of the season, is the user's choice from now
// on, including episodes that had no state.
func (s *Service) MarkSeason(ctx context.Context, userID, seasonID int64, watched bool) error {
	ids := []int64{}
	err := s.change(ctx, func(q *db.Queries, rev int64) error {
		var err error
		day := today()
		if watched {
			// Queued first: the episodes it turns watched are the ones not
			// watched yet.
			queued, due := sendTimes()
			err = q.QueuePlexSendsForSeason(ctx, db.QueuePlexSendsForSeasonParams{Revision: rev, QueuedAt: queued, DueAt: due, UserID: userID, SeasonID: seasonID, Today: day})
			if err == nil {
				err = q.MarkSeasonWatched(ctx, db.MarkSeasonWatchedParams{UserID: userID, SeasonID: seasonID, Today: day})
			}
			if err == nil {
				err = q.ClaimMarkedSeasonWatchGuards(ctx, db.ClaimMarkedSeasonWatchGuardsParams{UserID: userID, Revision: rev, SeasonID: seasonID, Today: day})
			}
		} else if err = q.UnmarkSeasonWatched(ctx, db.UnmarkSeasonWatchedParams{UserID: userID, SeasonID: seasonID}); err == nil {
			if err = q.DropWaitingPlexSendsForSeason(ctx, db.DropWaitingPlexSendsForSeasonParams{UserID: userID, SeasonID: seasonID}); err == nil {
				err = q.ClaimSeasonWatchGuards(ctx, db.ClaimSeasonWatchGuardsParams{UserID: userID, Revision: rev, SeasonID: seasonID})
			}
		}
		if err != nil {
			return err
		}
		eps, err := q.ListSeasonEpisodes(ctx, seasonID)
		if err != nil {
			return err
		}
		for _, e := range eps {
			ids = append(ids, e.ID)
		}
		if watched {
			return bringBack(ctx, q, userID, Episode, ids)
		}
		return nil
	})
	if err == nil {
		s.publish(userID, Episode, ids)
		if watched {
			s.leaveWatchlists(ctx, userID, Episode, ids)
		}
	}
	return err
}

// MarkShow marks a show's episodes watched, specials included, or clears
// their marks and progress, as MarkSeason does for each season: marking
// leaves out episodes that haven't aired and aren't here. One
// watch.changed lists every episode.
func (s *Service) MarkShow(ctx context.Context, userID, showID int64, watched bool) error {
	var ids []int64
	err := s.change(ctx, func(q *db.Queries, rev int64) error {
		var err error
		day := today()
		if watched {
			queued, due := sendTimes()
			err = q.QueuePlexSendsForShow(ctx, db.QueuePlexSendsForShowParams{Revision: rev, QueuedAt: queued, DueAt: due, UserID: userID, ShowID: showID, Today: day})
			if err == nil {
				err = q.MarkShowWatched(ctx, db.MarkShowWatchedParams{UserID: userID, ShowID: showID, Today: day})
			}
			if err == nil {
				err = q.ClaimMarkedShowWatchGuards(ctx, db.ClaimMarkedShowWatchGuardsParams{UserID: userID, Revision: rev, ShowID: showID, Today: day})
			}
		} else if err = q.UnmarkShowWatched(ctx, db.UnmarkShowWatchedParams{UserID: userID, ShowID: showID}); err == nil {
			if err = q.DropWaitingPlexSendsForShow(ctx, db.DropWaitingPlexSendsForShowParams{UserID: userID, ShowID: showID}); err == nil {
				err = q.ClaimShowWatchGuards(ctx, db.ClaimShowWatchGuardsParams{UserID: userID, Revision: rev, ShowID: showID})
			}
		}
		if err != nil {
			return err
		}
		if ids, err = q.ListShowEpisodeIDs(ctx, showID); err != nil || !watched {
			return err
		}
		return bringBack(ctx, q, userID, Episode, ids)
	})
	if err == nil {
		s.publish(userID, Episode, ids)
		if watched {
			s.leaveWatchlists(ctx, userID, Episode, ids)
		}
	}
	return err
}

// Move is one item's watch state moving to the item that replaces it in a
// rematch. To 0 means nothing replaces it and its state is cleared.
type Move struct {
	From, To int64
}

// Move carries every user's state and guard on each From item to its To
// item, then clears From. Where To already holds the user's own choice
// (state or a local guard), To keeps it, as rematches always kept the
// destination's state. Otherwise the user's state on From replaces To's,
// and a guard-only unwatch on From clears To. What arrives is the user's
// own from then on: an import's ownership does not survive a rematch, since
// it was for the old item's identity.
func (s *Service) Move(ctx context.Context, itemType string, moves []Move) error {
	if len(moves) == 0 {
		return nil
	}
	return s.change(ctx, func(q *db.Queries, rev int64) error {
		return moveAll(ctx, q, rev, itemType, moves, nil)
	})
}

// Fold is Move for two copies of one title becoming one, as when a folder
// joins a library that already has the title. It runs inside the caller's
// transaction, q, so the copies and their state change together. Where the
// user has state on both copies the further along stays: finished over
// unfinished, the later of two finished, the later saved of two unfinished.
func Fold(ctx context.Context, q *db.Queries, itemType string, moves []Move) error {
	if len(moves) == 0 {
		return nil
	}
	rev, err := q.NextWatchRevision(ctx)
	if err != nil {
		return err
	}
	return moveAll(ctx, q, rev, itemType, moves, further)
}

// further reports whether src is further along than dst.
func further(src, dst db.WatchState) bool {
	if src.Completed != dst.Completed {
		return src.Completed != 0
	}
	return src.UpdatedAt > dst.UpdatedAt
}

// moveAll carries state from each From item to its To item and clears
// From. prefer, when set, lets From's state replace the user's own on To.
func moveAll(ctx context.Context, q *db.Queries, rev int64, itemType string, moves []Move, prefer func(src, dst db.WatchState) bool) error {
	for _, m := range moves {
		if m.From == m.To {
			continue
		}
		if m.To != 0 {
			if err := q.MovePlexExclusions(ctx, db.MovePlexExclusionsParams{ToID: m.To, ItemType: itemType, FromID: m.From}); err != nil {
				return err
			}
			users, err := q.ListItemWatchUsers(ctx, db.ListItemWatchUsersParams{ItemType: itemType, ItemID: m.From})
			if err != nil {
				return err
			}
			for _, u := range users {
				if err := move(ctx, q, rev, u, itemType, m, prefer); err != nil {
					return err
				}
			}
		}
		if err := q.DeleteWatchStatesForItem(ctx, db.DeleteWatchStatesForItemParams{ItemType: itemType, ItemID: m.From}); err != nil {
			return err
		}
		if err := q.DeleteWatchGuardsForItem(ctx, db.DeleteWatchGuardsForItemParams{ItemType: itemType, ItemID: m.From}); err != nil {
			return err
		}
	}
	return nil
}

func move(ctx context.Context, q *db.Queries, rev, userID int64, itemType string, m Move, prefer func(src, dst db.WatchState) bool) error {
	src, srcState, err := current(ctx, q, userID, itemType, m.From)
	if err != nil {
		return err
	}
	dst, dstState, err := current(ctx, q, userID, itemType, m.To)
	if err != nil {
		return err
	}
	if local(dst, dstState) && (prefer == nil || srcState == nil || dstState == nil || !prefer(*srcState, *dstState)) {
		return nil
	}
	switch {
	case srcState != nil:
		if err := q.ReplaceWatchState(ctx, db.ReplaceWatchStateParams{
			UserID: userID, ItemType: itemType, ItemID: m.To, MediaFileID: srcState.MediaFileID,
			PositionMs: srcState.PositionMs, DurationMs: srcState.DurationMs, Completed: srcState.Completed, UpdatedAt: srcState.UpdatedAt,
			HiddenAt: srcState.HiddenAt,
		}); err != nil {
			return err
		}
	case src != nil && src.Owner == ownerLocal:
		if err := q.DeleteWatchState(ctx, db.DeleteWatchStateParams{UserID: userID, ItemType: itemType, ItemID: m.To}); err != nil {
			return err
		}
	default:
		return nil
	}
	return claim(ctx, q, rev, userID, itemType, []int64{m.To})
}

// ownerLocal is a guard's owner when the user's own choice decides the item.
const ownerLocal = "local"

// current reads a user's guard and state on an item; either may be nil.
func current(ctx context.Context, q *db.Queries, userID int64, itemType string, id int64) (*db.WatchGuard, *db.WatchState, error) {
	g, err := q.GetWatchGuard(ctx, db.GetWatchGuardParams{UserID: userID, ItemType: itemType, ItemID: id})
	guard := &g
	if errors.Is(err, sql.ErrNoRows) {
		guard, err = nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	w, err := q.GetWatchState(ctx, db.GetWatchStateParams{UserID: userID, ItemType: itemType, ItemID: id})
	state := &w
	if errors.Is(err, sql.ErrNoRows) {
		state, err = nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return guard, state, nil
}

// local says whether the user's own choice decides an item: a local guard,
// or state without a guard, which only an older server could have written.
func local(g *db.WatchGuard, w *db.WatchState) bool {
	return (g != nil && g.Owner == ownerLocal) || (g == nil && w != nil)
}
