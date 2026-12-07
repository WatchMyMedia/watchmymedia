package watchstate

import (
	"context"
	"time"

	"watchmymedia/server/internal/db"
)

// Watched marks made here go to the person's own Plex server when an admin
// has turned sending on for them and they haven't turned it off. The row to
// send is written in the same transaction as the mark, so a mark that rolls
// back queues nothing and one that commits can't be lost; plexsync sends it
// PlexSendDelay later. Only changes the person made here queue: a play
// reaching the end, Mark as watched, a season or show marked watched, and
// the same from a device that was offline. Imports, their undo, rematches
// and folds never do. Unwatching sends nothing and drops a row still
// waiting for the item, so a mark undone within the delay sends nothing.

// PlexSendDelay is how long a mark made here waits before it is sent to
// Plex.
const PlexSendDelay = 2 * time.Minute

// The kinds of row. A play reached the end here and is sent even when Plex
// shows the item watched, since it is a viewing; a mark is sent only when
// Plex shows the item unwatched.
const (
	SendPlay = "play"
	SendMark = "mark"
)

// queueSend queues one item turned watched here, replacing a row still
// waiting for it. changed is when the change was made: now, or a device's
// own time for an offline one.
func queueSend(ctx context.Context, q *db.Queries, rev, userID int64, itemType string, id int64, kind string, changed time.Time) error {
	now := time.Now()
	return q.QueuePlexSend(ctx, db.QueuePlexSendParams{
		ItemType: itemType, ItemID: id, Kind: kind, Revision: rev,
		ChangedAt: db.FormatTime(changed), QueuedAt: db.FormatTime(now), DueAt: db.FormatTime(now.Add(PlexSendDelay)),
		UserID: userID,
	})
}

// dropSends drops the rows still waiting for items marked unwatched here.
func dropSends(ctx context.Context, q *db.Queries, userID int64, itemType string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	return q.DropWaitingPlexSends(ctx, db.DropWaitingPlexSendsParams{UserID: userID, ItemType: itemType, ItemIds: ids})
}

// wasWatched says whether the user had an item watched before a change.
func wasWatched(ctx context.Context, q *db.Queries, userID int64, itemType string, id int64) (bool, error) {
	_, state, err := current(ctx, q, userID, itemType, id)
	return state != nil && state.Completed == 1, err
}

// sendTimes are the queued and due times for a season or show marked
// watched now.
func sendTimes() (queued, due string) {
	now := time.Now()
	return db.FormatTime(now), db.FormatTime(now.Add(PlexSendDelay))
}
