package watchstate

import (
	"database/sql"
	"errors"
	"testing"

	"watchmymedia/server/internal/db"
)

// A mark made from a file follows the file to its new item, with the
// person's guard; a person's own choice on the new item stays, and so does
// state made from another file.
func TestFollowFile(t *testing.T) {
	t.Parallel()
	f := setup(t)
	from, to, theirs := f.movie(t), f.movie(t), f.movie(t)
	other := f.newUser(t, "other")
	third := f.newUser(t, "third")
	report := func(user, item, file int64) {
		t.Helper()
		if _, err := f.s.Report(f.ctx, Progress{UserID: user, ItemType: Movie, ItemIDs: []int64{item}, FileID: file, PositionMs: 60_000, DurationMs: 600_000}); err != nil {
			t.Fatal(err)
		}
	}
	report(f.user, from.ItemID, f.file)
	report(other, from.ItemID, f.file)
	// other already has their own state on the movie the file goes to.
	report(other, to.ItemID, f.file)
	// third's state on from was made from no file of this one's.
	mf, err := f.q.UpsertMediaFile(f.ctx, db.UpsertMediaFileParams{LibraryID: f.movies.ID, Path: "/m/b.mkv", Size: 1, Mtime: "2026-01-01T00:00:00Z",
		AddedAt: "2026-01-01T00:00:00Z", Parsed: "{}", LastSeenAt: "2026-01-01T00:00:00Z", SeenInScan: 1})
	if err != nil {
		t.Fatal(err)
	}
	report(third, from.ItemID, mf.ID)

	var followed []Followed
	err = f.s.change(f.ctx, func(q *db.Queries, _ int64) error {
		var err error
		followed, err = FollowFile(f.ctx, q, Movie, f.file, []Move{{From: from.ItemID, To: to.ItemID}, {From: theirs.ItemID, To: theirs.ItemID}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(followed) != 1 || followed[0] != (Followed{UserID: f.user, ItemType: Movie, From: from.ItemID, To: to.ItemID}) {
		t.Fatalf("followed = %+v", followed)
	}
	has := func(user, item int64) bool {
		_, err := f.q.GetWatchState(f.ctx, db.GetWatchStateParams{UserID: user, ItemType: Movie, ItemID: item})
		return err == nil
	}
	if !has(f.user, to.ItemID) || has(f.user, from.ItemID) {
		t.Error("the mark didn't move")
	}
	if _, err := f.q.GetWatchGuard(f.ctx, db.GetWatchGuardParams{UserID: f.user, ItemType: Movie, ItemID: from.ItemID}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the guard stayed on the item the mark left: %v", err)
	}
	if g, err := f.q.GetWatchGuard(f.ctx, db.GetWatchGuardParams{UserID: f.user, ItemType: Movie, ItemID: to.ItemID}); err != nil || g.Owner != ownerLocal {
		t.Errorf("no local guard where the mark arrived: %+v %v", g, err)
	}
	if !has(other, from.ItemID) || !has(other, to.ItemID) {
		t.Error("a person's own choice on the new item was overwritten, or their old state lost")
	}
	if !has(third, from.ItemID) || has(third, to.ItemID) {
		t.Error("state made from another file moved")
	}
}
