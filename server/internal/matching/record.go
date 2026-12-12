package matching

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/watchstate"
)

// The record of match changes. The matcher calls Record in the
// transaction that writes a file's match, whatever wrote it: a person by
// hand (a file, a group, a line-up, a rematch), an applied proposal, an
// undo, or the server after a scan. A change is a change of what the file
// is matched to; a status or a lock alone isn't one, and neither is a new
// file's first match, which decided nothing a person might want back.
// The files one decision moved to one show or movie are one change.
//
// A person's watched mark made from the file (watch_state.media_file_id)
// follows it to its new episode or movie in the same transaction, unless
// they already have their own choice there; an undo moves it back the
// same way.

// The kinds of By.
const (
	ByHand     = "hand"
	ByProposal = "proposal"
	ByScan     = metadata.ByScan
	ByRule     = metadata.ByRule
	ByUndo     = "undo"
)

// By is who or what makes the changes made under a context.
type By struct {
	Kind   string
	UserID int64
	Name   string
	// Whose is the key a proposal was made on: own or server.
	Whose string
	// RunID is the Find matches run whose proposal is applied.
	RunID int64
	// Undoes is the change an undo undoes.
	Undoes int64
}

type byKey struct{}

// With makes the changes made under ctx by.
func With(ctx context.Context, by By) context.Context { return context.WithValue(ctx, byKey{}, by) }

// byOf is who makes a change: as With says; else the server when the
// matcher matched on its own; else the person signed in, by hand; else
// the server.
func byOf(ctx context.Context, server string) By {
	if by, ok := ctx.Value(byKey{}).(By); ok {
		return by
	}
	if server != "" {
		return By{Kind: server}
	}
	if u, ok := auth.UserFrom(ctx); ok {
		return By{Kind: ByHand, UserID: u.ID, Name: u.Name}
	}
	return By{Kind: ByScan}
}

type batchKey struct{}

// Batch starts a decision on ctx, unless it carries one already.
func (s *Service) Batch(ctx context.Context) context.Context {
	if b, _ := ctx.Value(batchKey{}).(string); b != "" {
		return ctx
	}
	return context.WithValue(ctx, batchKey{}, newBatch())
}

func newBatch() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type pendingKey struct {
	batch string
	file  int64
}

type pendingMarks struct {
	library  int64
	followed []watchstate.Followed
}

func (s *Service) forget(k pendingKey) {
	s.mu.Lock()
	delete(s.pending, k)
	s.mu.Unlock()
}

// Record keeps one file's change, in the matcher's transaction q.
func (s *Service) Record(ctx context.Context, q *db.Queries, c metadata.FileChange) error {
	// Done finds the marks by the decision and the file; a write outside
	// any decision (every entry point of the matcher starts one) is a
	// change of its own.
	batch, _ := ctx.Value(batchKey{}).(string)
	key := pendingKey{batch, c.FileID}
	s.forget(key)
	if c.Before.Status == metadata.StatusPending && c.Before.MovieID == nil && len(c.Before.EpisodeIDs) == 0 {
		return nil
	}
	before, err := describe(ctx, q, c.Before)
	if err != nil {
		return err
	}
	after, err := describe(ctx, q, c.After)
	if err != nil {
		return err
	}
	if before.identity() == after.identity() {
		return nil
	}
	by := byOf(ctx, c.Server)
	if batch == "" {
		batch = newBatch()
	}
	group := by.Kind + "|" + after.class()
	id, err := q.FindMatchChange(ctx, db.FindMatchChangeParams{Batch: batch, GroupKey: group})
	if errors.Is(err, sql.ErrNoRows) {
		id, err = q.InsertMatchChange(ctx, db.InsertMatchChangeParams{
			At: s.stamp(), ByKind: by.Kind, UserID: nonZero(by.UserID), UserName: by.Name, Whose: by.Whose,
			RunID: nonZero(by.RunID), Batch: batch, GroupKey: group, Undoes: nonZero(by.Undoes),
		})
	}
	if err != nil {
		return err
	}
	bj, err := json.Marshal(before)
	if err != nil {
		return err
	}
	aj, err := json.Marshal(after)
	if err != nil {
		return err
	}
	if err := q.PutMatchChangeFile(ctx, db.PutMatchChangeFileParams{ChangeID: id, MediaFileID: c.FileID, BeforeJson: string(bj), AfterJson: string(aj)}); err != nil {
		return err
	}
	// A file matched again is checked again: an accepted match no longer
	// stands for the new one.
	if err := q.DeleteMatchCheck(ctx, c.FileID); err != nil {
		return err
	}
	itemType, moves := markMoves(before, after)
	followed, err := watchstate.FollowFile(ctx, q, itemType, c.FileID, moves)
	if err != nil {
		return err
	}
	for _, f := range followed {
		if err := q.PutMatchChangeMark(ctx, db.PutMatchChangeMarkParams{ChangeID: id, MediaFileID: c.FileID, UserID: f.UserID, ItemType: f.ItemType, FromItem: f.From, ToItem: f.To}); err != nil {
			return err
		}
	}
	f, err := q.GetFileMatchState(ctx, c.FileID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.pending[key] = pendingMarks{library: f.LibraryID, followed: followed}
	s.mu.Unlock()
	return nil
}

// Done announces the marks a committed change moved, and has the checks
// look at the library again.
func (s *Service) Done(ctx context.Context, fileID int64, committed bool) {
	batch, _ := ctx.Value(batchKey{}).(string)
	key := pendingKey{batch, fileID}
	s.mu.Lock()
	p, ok := s.pending[key]
	delete(s.pending, key)
	s.mu.Unlock()
	if !ok || !committed {
		return
	}
	if s.o.Watch != nil && len(p.followed) > 0 {
		s.o.Watch.Announce(p.followed)
	}
	s.checksAfterChange(p.library)
}

// markMoves pairs the items a file was on with those it is on now, in
// episode order, for the marks made from it to follow.
func markMoves(before, after fileState) (string, []watchstate.Move) {
	if before.Movie != nil && after.Movie != nil && before.Movie.id != 0 && after.Movie.id != 0 {
		return watchstate.Movie, []watchstate.Move{{From: before.Movie.id, To: after.Movie.id}}
	}
	var moves []watchstate.Move
	for i, b := range before.Episodes {
		if i >= len(after.Episodes) {
			break
		}
		if b.id != 0 && after.Episodes[i].id != 0 {
			moves = append(moves, watchstate.Move{From: b.id, To: after.Episodes[i].id})
		}
	}
	return watchstate.Episode, chainOrder(moves)
}

// chainOrder orders moves so that none lands on an item a later one still
// has to move away: moving a file from episodes 5 and 6 to 6 and 7 carries
// 6 to 7 before 5 to 6.
func chainOrder(moves []watchstate.Move) []watchstate.Move {
	out := make([]watchstate.Move, 0, len(moves))
	left := slices.Clone(moves)
	for len(left) > 0 {
		pick := -1
		for i, m := range left {
			if !slices.ContainsFunc(left, func(o watchstate.Move) bool { return o.From == m.To && o != m }) {
				pick = i
				break
			}
		}
		if pick < 0 {
			// A swap: in order, as the guards then allow.
			return append(out, left...)
		}
		out = append(out, left[pick])
		left = slices.Delete(left, pick, pick+1)
	}
	return out
}

func nonZero(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

// fileRow is one file of a change as a list reads it.
type fileRow struct {
	id      int64
	path    string
	library int64
	status  string
	before  fileState
	after   fileState
}

// changeFiles reads the files of changes, by change.
func (s *Service) changeFiles(ctx context.Context, q *db.Queries, ids []int64) (map[int64][]fileRow, error) {
	out := map[int64][]fileRow{}
	for part := range slices.Chunk(ids, 500) {
		rows, err := q.ListMatchChangeFiles(ctx, part)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			f := fileRow{id: r.MediaFileID, path: r.Path, library: r.LibraryID, status: r.Status}
			if err := json.Unmarshal([]byte(r.BeforeJson), &f.before); err != nil {
				return nil, err
			}
			if err := json.Unmarshal([]byte(r.AfterJson), &f.after); err != nil {
				return nil, err
			}
			out[r.ChangeID] = append(out[r.ChangeID], f)
		}
	}
	for _, fs := range out {
		slices.SortFunc(fs, func(a, b fileRow) int { return cmp.Compare(a.path, b.path) })
	}
	return out, nil
}
