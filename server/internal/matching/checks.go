package matching

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/parser"
)

// The server's own checks of matched files. Each matched file that no
// person matched by hand or accepted is compared with what it is matched
// to: TV episodes by the episode title in the name (when it is another
// episode's title in the same show), by the file's date against the air
// date, and by length against TMDB's running time; movies by date alone,
// since cuts of one film differ in length. Only files that fail one, and
// files a person accepted, have a row in match_checks; matching a file
// again deletes its row.

// The checks.
const (
	CheckTitle  = "title"
	CheckDate   = "date"
	CheckLength = "length"
)

// CheckFailure is one check a file fails.
type CheckFailure struct {
	Check string `json:"check"`
	Words string `json:"words"`
}

// CheckFile is a matched file that fails a check.
type CheckFile struct {
	FileID       int64
	RelativePath string
	Matched      Target
	Failures     []CheckFailure
	DurationMs   int64
	FileDate     *time.Time
}

// CheckList is a page of a library's failing files.
type CheckList struct {
	Items     []CheckFile
	Total     int64
	CheckedAt *time.Time
	Running   bool
}

// checkRunner runs a library's checks one at a time, once more when asked
// again while they run.
type checkRunner struct {
	mu      sync.Mutex
	running map[int64]bool
	again   map[int64]bool
	idle    *sync.Cond
}

func (r *checkRunner) init() {
	r.running = map[int64]bool{}
	r.again = map[int64]bool{}
	r.idle = sync.NewCond(&r.mu)
}

// RunChecks runs a library's checks in the background, or once more after
// the run in hand.
func (s *Service) RunChecks(libraryID int64) {
	r := &s.checks
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running[libraryID] {
		r.again[libraryID] = true
		return
	}
	r.running[libraryID] = true
	s.goBackground(func(ctx context.Context) {
		for {
			changed, err := s.checkLibrary(ctx, libraryID)
			if err != nil && ctx.Err() == nil {
				s.log.Warn("checking matched files", "library", libraryID, "err", err)
			}
			if changed {
				s.libraryChanged(libraryID)
			}
			r.mu.Lock()
			if r.again[libraryID] && ctx.Err() == nil {
				r.again[libraryID] = false
				r.mu.Unlock()
				continue
			}
			delete(r.running, libraryID)
			delete(r.again, libraryID)
			r.idle.Broadcast()
			r.mu.Unlock()
			return
		}
	})
}

// ChecksRunning reports whether a library's checks are running.
func (s *Service) ChecksRunning(libraryID int64) bool {
	s.checks.mu.Lock()
	defer s.checks.mu.Unlock()
	return s.checks.running[libraryID]
}

// WaitChecks waits until no library's checks are running.
func (s *Service) WaitChecks() {
	r := &s.checks
	r.mu.Lock()
	for len(r.running) > 0 {
		r.idle.Wait()
	}
	r.mu.Unlock()
}

// checksAfterChange runs a library's checks after a file's match changed.
func (s *Service) checksAfterChange(libraryID int64) {
	if libraryID != 0 {
		s.RunChecks(libraryID)
	}
}

func checkedKey(libraryID int64) string {
	return "matching.checked_at." + strconv.FormatInt(libraryID, 10)
}

// checkLibrary runs the checks over a library and keeps what they find,
// reporting whether the list changed.
func (s *Service) checkLibrary(ctx context.Context, libraryID int64) (bool, error) {
	lib, err := s.q.GetLibrary(ctx, libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var found map[int64][]CheckFailure
	switch lib.Type {
	case library.TypeTV:
		found, err = s.checkEpisodes(ctx, libraryID)
	case library.TypeMovie:
		found, err = s.checkMovies(ctx, libraryID)
	default:
		return false, nil
	}
	if err != nil {
		return false, err
	}
	existing, err := s.q.ListLibraryMatchChecks(ctx, libraryID)
	if err != nil {
		return false, err
	}
	now := s.stamp()
	changed := false
	err = db.RetryBusy(ctx, time.Minute, func() error {
		changed = false
		tx, err := s.o.Conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		q := s.q.WithTx(tx)
		had := map[int64]db.MatchCheck{}
		for _, e := range existing {
			had[e.MediaFileID] = e
		}
		for id, fails := range found {
			body, err := json.Marshal(fails)
			if err != nil {
				return err
			}
			if old, ok := had[id]; ok && old.Failures == string(body) {
				continue
			}
			if _, ok := had[id]; !ok || had[id].AcceptedAt == nil {
				changed = true
			}
			if err := q.PutMatchCheck(ctx, db.PutMatchCheckParams{MediaFileID: id, Failures: string(body), CheckedAt: now}); err != nil {
				return err
			}
		}
		for id, old := range had {
			if _, ok := found[id]; ok {
				continue
			}
			if old.AcceptedAt != nil {
				// An accepted match that passes now keeps its acceptance.
				if old.Failures != "[]" {
					if err := q.PutMatchCheck(ctx, db.PutMatchCheckParams{MediaFileID: id, Failures: "[]", CheckedAt: now}); err != nil {
						return err
					}
				}
				continue
			}
			changed = true
			if err := q.DeleteMatchCheck(ctx, id); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
	if err != nil {
		return false, err
	}
	if s.o.Settings != nil {
		if err := s.o.Settings.Set(ctx, checkedKey(libraryID), now); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// fileDate is a file's own date, when it is one worth judging by.
func fileDate(mtime string) (time.Time, bool) {
	t := db.ParseTime(mtime)
	if t.IsZero() || t.Year() < 1990 {
		return time.Time{}, false
	}
	return t, true
}

func (s *Service) checkEpisodes(ctx context.Context, libraryID int64) (map[int64][]CheckFailure, error) {
	rows, err := s.q.ListCheckEpisodeFiles(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	titles, err := s.q.ListLibraryEpisodeTitles(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	type numbered struct{ season, number int64 }
	byName := map[int64]map[string][]numbered{}
	for _, t := range titles {
		k := metadata.NameKey(t.Title)
		if k == "" {
			continue
		}
		if byName[t.ShowID] == nil {
			byName[t.ShowID] = map[string][]numbered{}
		}
		byName[t.ShowID][k] = append(byName[t.ShowID][k], numbered{t.SeasonNumber, t.EpisodeNumber})
	}
	found := map[int64][]CheckFailure{}
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && rows[j].ID == rows[i].ID {
			j++
		}
		eps := rows[i:j]
		i = j
		f := eps[0]
		var fails []CheckFailure
		var guess parser.Guess
		_ = json.Unmarshal([]byte(f.Parsed), &guess)
		if k := metadata.NameKey(guess.EpisodeTitle); k != "" {
			own := slices.ContainsFunc(eps, func(e db.ListCheckEpisodeFilesRow) bool { return metadata.NameKey(e.EpisodeTitle) == k })
			others := byName[f.ShowID][k]
			if !own && len(others) > 0 {
				o := others[0]
				which := fmt.Sprintf("Episode %d", o.number)
				if o.season != eps[0].SeasonNumber {
					which = SeasonWords(int(o.season)) + ", " + which
				}
				fails = append(fails, CheckFailure{Check: CheckTitle, Words: fmt.Sprintf("The name says “%s”, which is %s's title.", guess.EpisodeTitle, which)})
			}
		}
		var aired string
		var runtime int64
		for _, e := range eps {
			if a := derefS(e.AirDate); a != "" && (aired == "" || a < aired) {
				aired = a
			}
			runtime += deref(e.RuntimeMin)
		}
		if w := dateFailure(f.Mtime, aired, episodeDate, s.o.Now()); w != "" {
			fails = append(fails, CheckFailure{Check: CheckDate, Words: w})
		}
		if w := lengthFailure(deref(f.DurationMs), runtime); w != "" {
			fails = append(fails, CheckFailure{Check: CheckLength, Words: w})
		}
		if len(fails) > 0 {
			found[f.ID] = fails
		}
	}
	return found, nil
}

func (s *Service) checkMovies(ctx context.Context, libraryID int64) (map[int64][]CheckFailure, error) {
	rows, err := s.q.ListCheckMovieFiles(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	found := map[int64][]CheckFailure{}
	for _, f := range rows {
		if w := dateFailure(f.Mtime, derefS(f.ReleaseDate), movieDate, s.o.Now()); w != "" {
			found[f.ID] = []CheckFailure{{Check: CheckDate, Words: w}}
		}
	}
	return found, nil
}

// dateWords is what a match's date is, as a date failure ends: when it is
// past, and when it is still to come.
type dateWords struct{ past, future string }

var (
	episodeDate = dateWords{"the episode aired", "the episode airs"}
	movieDate   = dateWords{"the movie came out", "the movie comes out"}
)

// dateFailure words a file older than its match, by more than a day for
// time zones: "The file is from 2 March 2021, twelve days before the
// episode aired." A match that is still to come by now is said so: "…,
// 38 days before the episode airs."
func dateFailure(mtime, aired string, what dateWords, now time.Time) string {
	got, ok := fileDate(mtime)
	if !ok || aired == "" {
		return ""
	}
	day, err := time.Parse(time.DateOnly, aired)
	if err != nil {
		return ""
	}
	days := int(day.Sub(got.UTC()).Hours() / 24)
	if days < 2 {
		return ""
	}
	when := what.past
	if day.After(now.UTC()) {
		when = what.future
	}
	return fmt.Sprintf("The file is from %s, %s before %s.", got.UTC().Format("2 January 2006"), daysWords(days), when)
}

// dateFails says whether a file is older than its match, as dateFailure
// finds it.
func dateFails(mtime, aired string) bool {
	return dateFailure(mtime, aired, dateWords{}, time.Time{}) != ""
}

var smallNumbers = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}

func daysWords(n int) string {
	switch {
	case n == 1:
		return "a day"
	case n < len(smallNumbers):
		return smallNumbers[n] + " days"
	case n < 60:
		return fmt.Sprintf("%d days", n)
	case n < 730:
		return fmt.Sprintf("%d months", n/30)
	}
	return fmt.Sprintf("%d years", n/365)
}

// lengthFailure words a file whose length is far from TMDB's running time:
// more than 15% or five minutes, whichever is more.
func lengthFailure(durationMs, runtimeMin int64) string {
	if durationMs <= 0 || runtimeMin <= 0 {
		return ""
	}
	want := float64(runtimeMin) * 60000
	off := float64(durationMs) - want
	allow := max(0.15*want, 5*60000)
	if off <= allow && -off <= allow {
		return ""
	}
	runs := fmt.Sprintf("The file runs %s, and TMDB gives %s.", DurationWords(durationMs), DurationWords(runtimeMin*60000))
	switch {
	case float64(durationMs) >= 1.7*want:
		return runs + " It may hold two episodes."
	case float64(durationMs) <= 0.6*want:
		return runs + " It may be an extra."
	}
	return runs
}

// DurationWords is a length as "1 h 54 min" or "54 min".
func DurationWords(ms int64) string {
	m := (ms + 30000) / 60000
	if m >= 60 {
		if m%60 == 0 {
			return fmt.Sprintf("%d h", m/60)
		}
		return fmt.Sprintf("%d h %d min", m/60, m%60)
	}
	return fmt.Sprintf("%d min", m)
}

// Checks lists a page of the library's matched files that fail a check.
func (s *Service) Checks(ctx context.Context, libraryID, offset, limit int64) (CheckList, error) {
	out := CheckList{Items: []CheckFile{}, Running: s.ChecksRunning(libraryID)}
	lib, err := s.q.GetLibrary(ctx, libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if s.o.Settings != nil {
		at, err := s.o.Settings.Get(ctx, checkedKey(libraryID), "")
		if err != nil {
			return out, err
		}
		out.CheckedAt = db.ParseTimePtr(&at)
	}
	rows, err := s.q.ListFailingMatchChecks(ctx, libraryID)
	if err != nil {
		return out, err
	}
	out.Total = int64(len(rows))
	if offset >= int64(len(rows)) {
		return out, nil
	}
	rows = rows[offset:min(int64(len(rows)), offset+limit)]
	roots, err := library.Roots(ctx, s.q, lib)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		item := CheckFile{FileID: r.ID, RelativePath: relativePath(roots, r.Path), DurationMs: deref(r.DurationMs)}
		if t, ok := fileDate(r.Mtime); ok {
			item.FileDate = &t
		}
		if err := json.Unmarshal([]byte(r.Failures), &item.Failures); err != nil {
			return out, err
		}
		state, err := s.currentState(ctx, s.q, r.ID)
		if err != nil {
			return out, err
		}
		item.Matched = summarize([]fileState{state})
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// currentState is what a file is matched to now.
func (s *Service) currentState(ctx context.Context, q *db.Queries, fileID int64) (fileState, error) {
	f, err := q.GetFileMatchState(ctx, fileID)
	if err != nil {
		return fileState{}, err
	}
	eps, err := q.ListEpisodeIDsForFile(ctx, fileID)
	if err != nil {
		return fileState{}, err
	}
	return describe(ctx, q, metadata.FileMatch{Status: f.MatchStatus, Locked: f.MatchLocked != 0, MovieID: f.MovieID, EpisodeIDs: eps})
}

// relativePath is a file's path from the library folder it is in.
func relativePath(roots []string, p string) string {
	if rel, ok := library.Below(library.RootOf(roots, p), p); ok {
		return rel
	}
	return p
}

// Accept keeps a matched file's match and leaves it off the list until
// it is matched again.
func (s *Service) Accept(ctx context.Context, fileID int64) (int64, error) {
	f, err := s.q.GetFileMatchState(ctx, fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if f.MatchStatus != metadata.StatusMatched {
		return f.LibraryID, conflict("The file isn't matched")
	}
	now := s.stamp()
	if err := s.q.AcceptMatchCheck(ctx, db.AcceptMatchCheckParams{MediaFileID: fileID, Failures: "[]", CheckedAt: now, AcceptedAt: &now}); err != nil {
		return f.LibraryID, err
	}
	s.libraryChanged(f.LibraryID)
	return f.LibraryID, nil
}
