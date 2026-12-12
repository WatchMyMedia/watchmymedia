package matching

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/metadata"
)

// Change is one change as the list shows it.
type Change struct {
	ID          int64
	LibraryID   int64
	At          time.Time
	By          By
	RunID       int64
	Subject     string
	Files       int64
	FileIDs     []int64
	Before      Target
	After       Target
	MarksMoved  int64
	UndoneAt    *time.Time
	UndoneBy    string
	CanUndo     bool
	UndoBlocked string
}

// RunSummary is a Find matches run as the list of changes shows it.
type RunSummary struct {
	ID         int64
	AppliedAt  time.Time
	By         string
	Whose      string
	Proposals  int64
	Files      int64
	MarksFiles int64
	UndoneAt   *time.Time
	CanUndo    bool
}

// ChangePage is a page of a library's changes.
type ChangePage struct {
	Items []Change
	Runs  []RunSummary
	// Next is the offset of the next page; 0 on the last.
	Next  int64
	Total int64
}

// fileIDsShown is how many of a change's files a list names.
const fileIDsShown = 100

// Changes lists a page of a library's changes, newest first, a run's
// together.
func (s *Service) Changes(ctx context.Context, libraryID, offset, limit int64) (ChangePage, error) {
	var page ChangePage
	total, err := s.q.CountLibraryMatchChanges(ctx, libraryID)
	if err != nil {
		return page, err
	}
	page.Total = total
	rows, err := s.q.ListLibraryMatchChanges(ctx, db.ListLibraryMatchChangesParams{LibraryID: libraryID, Lim: limit, Off: offset})
	if err != nil {
		return page, err
	}
	changes := make([]db.MatchChange, len(rows))
	for i, r := range rows {
		changes[i] = db.MatchChange{ID: r.ID, At: r.At, ByKind: r.ByKind, UserID: r.UserID, UserName: r.UserName, Whose: r.Whose,
			RunID: r.RunID, Batch: r.Batch, GroupKey: r.GroupKey, Undoes: r.Undoes, UndoneAt: r.UndoneAt, UndoneBy: r.UndoneBy}
	}
	page.Items, err = s.build(ctx, s.q, changes)
	if err != nil {
		return page, err
	}
	if next := offset + int64(len(rows)); int64(len(rows)) == limit && next < total {
		page.Next = next
	}
	var runIDs []int64
	for _, c := range page.Items {
		if c.RunID != 0 && !slices.Contains(runIDs, c.RunID) {
			runIDs = append(runIDs, c.RunID)
		}
	}
	for _, id := range runIDs {
		sum, err := s.runSummary(ctx, id)
		if err != nil {
			return page, err
		}
		if sum != nil {
			page.Runs = append(page.Runs, *sum)
		}
	}
	return page, nil
}

// runSummary sums up a run's applied proposals; nil for one with none.
func (s *Service) runSummary(ctx context.Context, runID int64) (*RunSummary, error) {
	run, err := s.q.GetMatchRun(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListRunMatchChanges(ctx, &runID)
	if err != nil {
		return nil, err
	}
	changes, err := s.build(ctx, s.q, rows)
	if err != nil {
		return nil, err
	}
	props, err := s.q.ListMatchProposals(ctx, runID)
	if err != nil {
		return nil, err
	}
	sum := &RunSummary{ID: runID, UndoneAt: db.ParseTimePtr(run.UndoneAt), By: derefS(run.AppliedBy)}
	if run.AppliedAt != nil {
		sum.AppliedAt = db.ParseTime(*run.AppliedAt)
	}
	for _, p := range props {
		if p.State == "applied" {
			sum.Proposals++
		}
	}
	ids := make([]int64, 0, len(changes))
	for _, c := range changes {
		ids = append(ids, c.ID)
		sum.Files += c.Files
		sum.CanUndo = sum.CanUndo || c.CanUndo
		if sum.Whose == "" {
			sum.Whose = c.By.Whose
		}
		if sum.By == "" {
			sum.By = c.By.Name
		}
		if sum.AppliedAt.IsZero() || c.At.After(sum.AppliedAt) {
			sum.AppliedAt = c.At
		}
	}
	marks, err := s.q.CountMatchChangeMarks(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, m := range marks {
		sum.MarksFiles += m.Files
	}
	if sum.Whose == "" {
		sum.Whose = "server"
	}
	return sum, nil
}

// build reads changes as the list shows them, with whether each can be
// undone as things are now.
func (s *Service) build(ctx context.Context, q *db.Queries, changes []db.MatchChange) ([]Change, error) {
	out := make([]Change, 0, len(changes))
	if len(changes) == 0 {
		return out, nil
	}
	ids := make([]int64, len(changes))
	for i, c := range changes {
		ids[i] = c.ID
	}
	files, err := s.changeFiles(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	marks := map[int64]int64{}
	for part := range slices.Chunk(ids, 500) {
		rows, err := q.CountMatchChangeMarks(ctx, part)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			marks[r.ChangeID] = r.Marks
		}
	}
	var fileIDs []int64
	for _, fs := range files {
		for _, f := range fs {
			fileIDs = append(fileIDs, f.id)
		}
	}
	latest, err := latestChanges(ctx, q, fileIDs)
	if err != nil {
		return nil, err
	}
	taken := takenEpisodes{q: q, cache: map[[2]int64]map[[2]int64][]int64{}}
	for _, c := range changes {
		fs := files[c.ID]
		ch := Change{
			ID: c.ID, At: db.ParseTime(c.At), RunID: deref(c.RunID), Files: int64(len(fs)), MarksMoved: marks[c.ID],
			By:       By{Kind: c.ByKind, UserID: deref(c.UserID), Name: c.UserName, Whose: c.Whose, RunID: deref(c.RunID), Undoes: deref(c.Undoes)},
			UndoneAt: db.ParseTimePtr(c.UndoneAt), UndoneBy: derefS(c.UndoneBy),
		}
		befores := make([]fileState, len(fs))
		afters := make([]fileState, len(fs))
		paths := make([]string, len(fs))
		for i, f := range fs {
			befores[i], afters[i], paths[i] = f.before, f.after, f.path
			if i < fileIDsShown {
				ch.FileIDs = append(ch.FileIDs, f.id)
			}
		}
		if ch.FileIDs == nil {
			ch.FileIDs = []int64{}
		}
		if len(fs) > 0 {
			ch.LibraryID = fs[0].library
		}
		ch.Subject = subject(paths)
		ch.Before, ch.After = summarize(befores), summarize(afters)
		blocked, err := undoBlocked(ctx, c, fs, latest, &taken)
		if err != nil {
			return nil, err
		}
		ch.UndoBlocked = blocked
		ch.CanUndo = c.UndoneAt == nil && c.ByKind != ByUndo && len(fs) > 0 && blocked == ""
		out = append(out, ch)
	}
	return out, nil
}

// subject names what changed: the file, or the folder its files share.
func subject(paths []string) string {
	switch len(paths) {
	case 0:
		return ""
	case 1:
		return filepath.Base(paths[0])
	}
	dir := filepath.Dir(paths[0])
	for _, p := range paths[1:] {
		for dir != "." && dir != string(filepath.Separator) {
			if _, ok := strings.CutPrefix(p, dir+string(filepath.Separator)); ok {
				break
			}
			dir = filepath.Dir(dir)
		}
	}
	parent := filepath.Base(filepath.Dir(dir))
	if parent == "." || parent == string(filepath.Separator) || parent == "" {
		return filepath.Base(dir)
	}
	return parent + "/" + filepath.Base(dir)
}

func latestChanges(ctx context.Context, q *db.Queries, fileIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	for part := range slices.Chunk(fileIDs, 500) {
		rows, err := q.LatestFileChanges(ctx, part)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.MediaFileID] = r.ChangeID
		}
	}
	return out, nil
}

// takenEpisodes reads which files are on a library's show's episodes now,
// once a show.
type takenEpisodes struct {
	q     *db.Queries
	cache map[[2]int64]map[[2]int64][]int64
}

func (t *takenEpisodes) files(ctx context.Context, library, show int64) (map[[2]int64][]int64, error) {
	k := [2]int64{library, show}
	if m, ok := t.cache[k]; ok {
		return m, nil
	}
	rows, err := t.q.ListShowEpisodeNumbers(ctx, db.ListShowEpisodeNumbersParams{LibraryID: library, TmdbID: show})
	if err != nil {
		return nil, err
	}
	m := map[[2]int64][]int64{}
	for _, r := range rows {
		for f := range strings.SplitSeq(r.Files, ",") {
			if id, err := strconv.ParseInt(f, 10, 64); err == nil {
				m[[2]int64{r.SeasonNumber, r.EpisodeNumber}] = append(m[[2]int64{r.SeasonNumber, r.EpisodeNumber}], id)
			}
		}
	}
	t.cache[k] = m
	return m, nil
}

// undoBlocked says in words what stands in an undo's way now, or "".
func undoBlocked(ctx context.Context, c db.MatchChange, fs []fileRow, latest map[int64]int64, taken *takenEpisodes) (string, error) {
	if c.UndoneAt != nil || c.ByKind == ByUndo {
		return "", nil
	}
	if len(fs) == 0 {
		return "Its files are gone", nil
	}
	var missing, since []fileRow
	mine := map[int64]bool{}
	for _, f := range fs {
		mine[f.id] = true
		if f.status != "present" {
			missing = append(missing, f)
		}
		if latest[f.id] > c.ID {
			since = append(since, f)
		}
	}
	switch {
	case len(missing) == 1 && len(fs) == 1:
		return filepath.Base(missing[0].path) + " is missing now", nil
	case len(missing) > 0:
		return fmt.Sprintf("%d of its files are missing now", len(missing)), nil
	case len(since) == 1 && len(fs) == 1:
		return filepath.Base(since[0].path) + " was matched again since", nil
	case len(since) == 1:
		return filepath.Base(since[0].path) + " was matched again since", nil
	case len(since) > 0:
		return fmt.Sprintf("%d of its files were matched again since", len(since)), nil
	}
	seasons := map[int64]bool{}
	for _, f := range fs {
		for _, e := range f.before.tmdbEpisodes() {
			seasons[e.Season] = true
		}
	}
	for _, f := range fs {
		if f.before.Show == nil {
			continue
		}
		on, err := taken.files(ctx, f.library, f.before.Show.TMDB)
		if err != nil {
			return "", err
		}
		for _, e := range f.before.tmdbEpisodes() {
			for _, other := range on[[2]int64{e.Season, e.Number}] {
				if !mine[other] {
					ep := fmt.Sprintf("Episode %d", e.Number)
					if len(seasons) > 1 || e.Season == 0 {
						ep = SeasonWords(int(e.Season)) + ", " + ep
					}
					return ep + " has a newer file now", nil
				}
			}
		}
	}
	return "", nil
}

// Undo is what an undo put back.
type Undo struct {
	Changes    []Change
	Files      int64
	MarksMoved int64
	Skipped    []Change
}

// UndoChange puts the files of one change, and the marks that moved with
// them, back as they were, as a change of its own by who.
func (s *Service) UndoChange(ctx context.Context, id int64, who auth.User) (Undo, error) {
	var res Undo
	c, err := s.q.GetMatchChange(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return res, ErrNotFound
	}
	if err != nil {
		return res, err
	}
	switch {
	case c.UndoneAt != nil:
		return res, conflict("It was undone already")
	case c.ByKind == ByUndo:
		return res, conflict("An undo isn't undone: match the files again instead")
	}
	n, batch, err := s.undoOne(ctx, c, who)
	if err != nil {
		return res, err
	}
	res.Files = n
	if res.MarksMoved, err = s.batchMarks(ctx, batch); err != nil {
		return res, err
	}
	c, err = s.q.GetMatchChange(ctx, id)
	if err != nil {
		return res, err
	}
	if res.Changes, err = s.build(ctx, s.q, []db.MatchChange{c}); err != nil {
		return res, err
	}
	res.Skipped = []Change{}
	return res, nil
}

// UndoRun undoes each of a run's changes that can be, newest first; the
// others come back in Skipped.
func (s *Service) UndoRun(ctx context.Context, runID int64, who auth.User) (Undo, error) {
	res := Undo{Changes: []Change{}, Skipped: []Change{}}
	run, err := s.q.GetMatchRun(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return res, ErrNotFound
	}
	if err != nil {
		return res, err
	}
	rows, err := s.q.ListRunMatchChanges(ctx, &runID)
	if err != nil {
		return res, err
	}
	slices.Reverse(rows)
	var undone, skipped []int64
	for _, c := range rows {
		if c.UndoneAt != nil || c.ByKind == ByUndo {
			continue
		}
		n, batch, err := s.undoOne(ctx, c, who)
		if _, ok := errors.AsType[*Conflict](err); ok {
			skipped = append(skipped, c.ID)
			continue
		}
		if err != nil {
			return res, err
		}
		res.Files += n
		m, err := s.batchMarks(ctx, batch)
		if err != nil {
			return res, err
		}
		res.MarksMoved += m
		undone = append(undone, c.ID)
	}
	if len(skipped) == 0 && len(undone) > 0 && run.UndoneAt == nil {
		now := s.stamp()
		if err := s.q.SetMatchRunUndone(ctx, db.SetMatchRunUndoneParams{UndoneAt: &now, ID: runID}); err != nil {
			return res, err
		}
	}
	for _, list := range []struct {
		ids []int64
		to  *[]Change
	}{{undone, &res.Changes}, {skipped, &res.Skipped}} {
		if len(list.ids) == 0 {
			continue
		}
		cs, err := s.q.ListMatchChangesByIDs(ctx, list.ids)
		if err != nil {
			return res, err
		}
		built, err := s.build(ctx, s.q, cs)
		if err != nil {
			return res, err
		}
		*list.to = built
	}
	if len(undone) > 0 {
		s.runChanged(run.LibraryID, runID)
	}
	return res, nil
}

// undoOne undoes c after checking nothing stands in the way, and returns
// how many files it put back and the decision the undo was.
func (s *Service) undoOne(ctx context.Context, c db.MatchChange, who auth.User) (int64, string, error) {
	built, err := s.build(ctx, s.q, []db.MatchChange{c})
	if err != nil {
		return 0, "", err
	}
	if b := built[0].UndoBlocked; b != "" {
		return 0, "", conflict(b)
	}
	files, err := s.changeFiles(ctx, s.q, []int64{c.ID})
	if err != nil {
		return 0, "", err
	}
	ctx = context.WithValue(ctx, batchKey{}, newBatch())
	batch, _ := ctx.Value(batchKey{}).(string)
	ctx = With(ctx, By{Kind: ByUndo, UserID: who.ID, Name: who.Name, Undoes: c.ID})
	libs := map[int64]db.Library{}
	var n int64
	for _, f := range files[c.ID] {
		row, err := s.q.GetMediaFile(ctx, f.id)
		if err != nil {
			return n, batch, err
		}
		lib, ok := libs[row.LibraryID]
		if !ok {
			if lib, err = s.q.GetLibrary(ctx, row.LibraryID); err != nil {
				return n, batch, err
			}
			libs[row.LibraryID] = lib
		}
		status := f.before.Status
		if f.before.target().Empty() && status == metadata.StatusMatched {
			status = metadata.StatusUnmatched
		}
		if err := s.o.Matcher.Put(ctx, lib, row, f.before.target(), status, ""); err != nil {
			return n, batch, fmt.Errorf("putting %s back: %w", filepath.Base(f.path), err)
		}
		n++
	}
	now := s.stamp()
	name := who.Name
	if _, err := s.q.MarkMatchChangeUndone(ctx, db.MarkMatchChangeUndoneParams{UndoneAt: &now, UndoneBy: &name, ID: c.ID}); err != nil {
		return n, batch, err
	}
	for id := range libs {
		s.libraryChanged(id)
	}
	return n, batch, nil
}

// batchMarks counts the marks a decision moved.
func (s *Service) batchMarks(ctx context.Context, batch string) (int64, error) {
	rows, err := s.q.ListBatchMatchChanges(ctx, batch)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	marks, err := s.q.CountMatchChangeMarks(ctx, ids)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, m := range marks {
		n += m.Marks
	}
	return n, nil
}
