package watchstate

import (
	"context"

	"watchmymedia/server/internal/db"
)

// Followed is a person's mark that moved with a file to the item the file
// is matched to now.
type Followed struct {
	UserID   int64
	ItemType string
	From, To int64
}

// FollowFile carries each person's state that was made from a file (its
// watch_state.media_file_id) on each move's From item to its To item, in
// the caller's transaction q, which is changing the file's match. Where the
// person already has their own choice on To (a state or a local guard), To
// keeps it and the state on From stays where it is. Other people's state on
// From, made from another file or from none, stays. What arrives is the
// person's own from then on, and From is left as if they never had a
// choice there, guard and all.
//
// Like Move, it queues nothing for Plex and takes nothing off watchlists:
// what the person watched is the same; only the item it is shown on
// changed. Announce the result once q commits.
func FollowFile(ctx context.Context, q *db.Queries, itemType string, fileID int64, moves []Move) ([]Followed, error) {
	var out []Followed
	var rev int64
	for _, m := range moves {
		if m.From == m.To || m.From == 0 || m.To == 0 {
			continue
		}
		states, err := q.ListWatchStatesFromFile(ctx, db.ListWatchStatesFromFileParams{ItemType: itemType, ItemID: m.From, MediaFileID: &fileID})
		if err != nil {
			return nil, err
		}
		for _, st := range states {
			dst, dstState, err := current(ctx, q, st.UserID, itemType, m.To)
			if err != nil {
				return nil, err
			}
			if local(dst, dstState) {
				continue
			}
			if rev == 0 {
				if rev, err = q.NextWatchRevision(ctx); err != nil {
					return nil, err
				}
			}
			if err := q.ReplaceWatchState(ctx, db.ReplaceWatchStateParams{
				UserID: st.UserID, ItemType: itemType, ItemID: m.To, MediaFileID: st.MediaFileID,
				PositionMs: st.PositionMs, DurationMs: st.DurationMs, Completed: st.Completed, UpdatedAt: st.UpdatedAt, HiddenAt: st.HiddenAt,
			}); err != nil {
				return nil, err
			}
			if err := q.DeleteWatchState(ctx, db.DeleteWatchStateParams{UserID: st.UserID, ItemType: itemType, ItemID: m.From}); err != nil {
				return nil, err
			}
			// The person's choice went with the mark: From is as if they
			// never had one, so an import may mark it, and an undo may
			// bring the mark back.
			if err := q.DeleteFollowedWatchGuard(ctx, db.DeleteFollowedWatchGuardParams{UserID: st.UserID, ItemType: itemType, ItemID: m.From}); err != nil {
				return nil, err
			}
			if err := claim(ctx, q, rev, st.UserID, itemType, []int64{m.To}); err != nil {
				return nil, err
			}
			out = append(out, Followed{UserID: st.UserID, ItemType: itemType, From: m.From, To: m.To})
		}
	}
	return out, nil
}

// Announce tells each person's screens that marks followed a file, once
// the change committed.
func (s *Service) Announce(fs []Followed) {
	type key struct {
		user int64
		kind string
	}
	ids := map[key][]int64{}
	var order []key
	for _, f := range fs {
		k := key{f.UserID, f.ItemType}
		if _, ok := ids[k]; !ok {
			order = append(order, k)
		}
		ids[k] = append(ids[k], f.From, f.To)
	}
	for _, k := range order {
		s.publish(k.user, k.kind, ids[k])
	}
}
