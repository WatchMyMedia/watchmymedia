package plexsync

import (
	"context"
	"time"
)

// Checking earlier marks: what people watched here before sending was on
// is never sent by itself. An admin checks what would be sent, sees the
// counts and examples, and Send queues exactly what the check found. A
// check runs in the background, is held 15 minutes, belongs to the admin's
// session and is used once, as previews are.

// PlexSendCheckStart says whose earlier marks to check.
type PlexSendCheckStart struct {
	UserIDs []int64 `json:"userIds" maxItems:"200" nullable:"false" doc:"Linked people with sending on; empty for all of them."`
}

// PlexSendCheck is a check of earlier marks.
type PlexSendCheck struct {
	ID         string                `json:"id"`
	Status     string                `json:"status" enum:"running,complete,failed,stale,sent" doc:"stale: the links or the switches changed since; start another. sent: Send used it."`
	Reason     string                `json:"reason,omitempty" doc:"Why it failed, as a reason code."`
	Generation int64                 `json:"generation" doc:"The links' generation it was made from."`
	StartedAt  time.Time             `json:"startedAt"`
	FinishedAt *time.Time            `json:"finishedAt,omitempty"`
	ExpiresAt  *time.Time            `json:"expiresAt,omitempty" doc:"Send refuses it from then on."`
	People     []PlexSendCheckPerson `json:"people" nullable:"false" doc:"One per person checked, once complete."`
}

// PlexSendCheckPerson is one person's earlier marks.
type PlexSendCheckPerson struct {
	UserID     int64                  `json:"userId"`
	UserName   string                 `json:"userName"`
	PlexUserID int64                  `json:"plexUserId"`
	Status     string                 `json:"status" enum:"complete,incomplete,failed" doc:"incomplete: some linked libraries couldn't be read, and their marks are left out. failed: nothing could be read for this person."`
	Reason     string                 `json:"reason" doc:"Why it isn't complete, as a reason code; empty when it is."`
	Counts     PlexSendCheckCounts    `json:"counts"`
	Examples   []PlexSendCheckExample `json:"examples" nullable:"false" doc:"Up to five of each category."`
}

// PlexSendCheckCounts sort a person's watched movies and episodes in the
// linked libraries.
type PlexSendCheckCounts struct {
	WillSend         int64 `json:"willSend" doc:"Marked watched here, matched on Plex and unwatched there: Send marks them played."`
	AlreadyWatched   int64 `json:"alreadyWatched" doc:"Plex shows them watched already."`
	NotOnPlex        int64 `json:"notOnPlex" doc:"No item in a linked Plex library matches them."`
	NeedsCloserMatch int64 `json:"needsCloserMatch" doc:"Only Plex editions, or items the import wouldn't trust, match them."`
	NoAccess         int64 `json:"noAccess" doc:"The matching Plex library isn't one this person can see in Plex."`
	FromPlex         int64 `json:"fromPlex" doc:"Marks the Plex import brought here: never sent back."`
}

// PlexSendCheckExample is one item in a category. Titles are this server's.
type PlexSendCheckExample struct {
	Category string `json:"category" enum:"willSend,alreadyWatched,notOnPlex,needsCloserMatch,noAccess,fromPlex"`
	ItemType string `json:"itemType" enum:"movie,episode"`
	ItemID   int64  `json:"itemId"`
	Title    string `json:"title"`
	Show     string `json:"show" doc:"The episode's show; empty for a movie."`
	Season   int64  `json:"season"`
	Episode  int64  `json:"episode"`
}

// StartSendCheck checks the earlier marks of linked people with sending on.
func (s *Service) StartSendCheck(ctx context.Context, id int64, who Requester, in PlexSendCheckStart) (PlexSendCheck, error) {
	return PlexSendCheck{}, fail(Conflict, "not_ready")
}

// GetSendCheck reads a check.
func (s *Service) GetSendCheck(ctx context.Context, id int64, checkID string) (PlexSendCheck, error) {
	return PlexSendCheck{}, fail(NotFound, "check_not_found")
}

// SendChecked queues what a complete check found, once.
func (s *Service) SendChecked(ctx context.Context, id int64, who Requester, checkID string) (PlexSendQueued, error) {
	return PlexSendQueued{}, fail(NotFound, "check_not_found")
}
