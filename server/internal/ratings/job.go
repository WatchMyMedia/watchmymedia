package ratings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/tmdb"
)

const (
	day = 24 * time.Hour
	// missingAgain is when a title MDBList didn't have is asked for again.
	missingAgain = 30 * day
	// refusedAgain is how long a refused key waits before it is tried
	// again without a new key.
	refusedAgain = 6 * time.Hour
	// sweepEvery is how often scores of titles no library holds go.
	sweepEvery = 7 * day
	// busyWait is how long a write waits out another writer.
	busyWait = time.Minute
)

// NextAt is when a title's scores are due again: every 2 days in its
// first 60 days (and before it is out), weekly in its first year, monthly
// after. released is a date (2006-01-02); a title without one is monthly.
func NextAt(released string, now time.Time) time.Time {
	if len(released) >= 10 {
		if d, err := time.Parse(time.DateOnly, released[:10]); err == nil {
			switch age := now.Sub(d); {
			case age < 60*day:
				return now.Add(2 * day)
			case age < 365*day:
				return now.Add(7 * day)
			}
		}
	}
	return now.Add(30 * day)
}

// Run fetches Delay after it starts, Soon after a title is asked for,
// every Delay while titles are left and every Every otherwise, until ctx
// ends.
func (s *Service) Run(ctx context.Context) {
	timer := time.NewTimer(s.Delay)
	defer timer.Stop()
	s.setNextRun(time.Now().Add(s.Delay))
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			if time.Until(s.nextRunAt()) > s.Soon {
				timer.Reset(s.Soon)
				s.setNextRun(time.Now().Add(s.Soon))
			}
			continue
		case <-timer.C:
		}
		more, err := s.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("could not fetch review scores", "err", err)
		}
		wait := s.Every
		if more {
			wait = s.Delay
		}
		timer.Reset(wait)
		s.setNextRun(time.Now().Add(wait))
	}
}

func (s *Service) setNextRun(t time.Time) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.nextRun = t
}

func (s *Service) nextRunAt() time.Time {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.nextRun
}

// RunOnce fetches what is due: review scores from MDBList while they are
// on, then TMDB's own scores, which are refreshed with scores off too. It
// says whether titles are left over.
func (s *Service) RunOnce(ctx context.Context) (more bool, err error) {
	now := s.Now()
	if err := s.sweep(ctx, now); err != nil {
		return false, err
	}
	scoresLeft, scoresErr := s.fetchScores(ctx, now)
	s.stateMu.Lock()
	s.left = scoresLeft
	s.stateMu.Unlock()
	tmdbLeft, tmdbErr := s.fetchTMDB(ctx, now)
	return scoresLeft || tmdbLeft, errors.Join(scoresErr, tmdbErr)
}

// sweep deletes, once a week, the scores of titles no library holds.
func (s *Service) sweep(ctx context.Context, now time.Time) error {
	s.stateMu.Lock()
	due := now.Sub(s.swept) >= sweepEvery
	s.stateMu.Unlock()
	if !due {
		return nil
	}
	err := db.RetryBusy(ctx, busyWait, func() error {
		return s.q.Transaction(ctx, func(q *db.Queries) error {
			if err := q.DeleteRatingsOutsideLibraries(ctx); err != nil {
				return err
			}
			return q.DeleteRatingsFetchesOutsideLibraries(ctx)
		})
	})
	if err == nil {
		s.stateMu.Lock()
		s.swept = now
		s.stateMu.Unlock()
	}
	return err
}

// title is one title to fetch.
type title struct {
	kind, released string
	tmdbID         int64
	again          bool // an admin asked for it again
}

// stored is one score as kept.
type stored struct {
	source string
	value  float64
	score  int64
	votes  int64
	url    string
}

// fetchScores asks MDBList for the titles a page or an admin asked for,
// then those never fetched (newest first), then those due, in lookups of
// up to 100 titles of a kind. It does nothing while scores are off,
// without a key, while paused, or with fewer than Reserve requests left
// today, and spends at most half of what is left above that.
func (s *Service) fetchScores(ctx context.Context, now time.Time) (more bool, err error) {
	if !s.Enabled() || !s.mdb.Configured() {
		return false, nil
	}
	s.stateMu.Lock()
	paused := now.Before(s.pausedUntil)
	s.stateMu.Unlock()
	if paused {
		return false, nil
	}
	var queue []title
	asked, again := s.takeWanted()
	for _, w := range asked {
		if !again[want{w.kind, w.tmdbID, ""}] {
			if before, err := s.fetchedBefore(ctx, w.kind, w.tmdbID); err != nil || before {
				if err != nil {
					s.putBack(asked, again)
					return false, err
				}
				continue
			}
		}
		queue = append(queue, title{kind: w.kind, tmdbID: w.tmdbID, released: w.released, again: again[want{w.kind, w.tmdbID, ""}]})
	}
	// The titles asked for go first, in lookups of their own.
	batches := batch(queue)
	wanted := len(batches)
	most := max(s.Requests, 1) * mdblist.MaxBatch
	rows, err := s.q.ListRatingsToFetch(ctx, db.ListRatingsToFetchParams{Now: new(db.FormatTime(now)), MaxRows: int64(most)})
	if err != nil {
		s.putBack(asked, again)
		return false, err
	}
	rest := make([]title, 0, len(rows))
	for _, r := range rows {
		if !slices.ContainsFunc(queue, func(t title) bool { return t.kind == r.MediaType && t.tmdbID == r.TmdbID }) {
			rest = append(rest, title{kind: r.MediaType, tmdbID: r.TmdbID, released: r.Released})
		}
	}
	batches = append(batches, batch(rest)...)
	if len(batches) == 0 {
		// Nothing due: MDBList isn't asked, not even for the quota.
		return false, nil
	}
	budget, err := s.budget(ctx, now)
	if err != nil || budget == 0 {
		s.putBackFrom(batches[:wanted])
		return false, s.failed(now, err)
	}
	more = len(rows) == most || len(batches) > budget
	s.running.Store(true)
	defer s.running.Store(false)
	fetched := 0
	defer func() {
		if fetched > 0 {
			s.log.Info("review scores fetched", "titles", fetched)
			if s.fetched != nil {
				s.fetched()
			}
		}
	}()
	for i, b := range batches {
		if i >= budget || !s.Enabled() {
			s.putBackFrom(batches[min(i, wanted):wanted])
			return true, nil
		}
		// Each lookup checks the quota again: lists and other apps on the
		// same account spend it too.
		if q, ok := s.mdb.Quota(); ok && q.Remaining <= s.Reserve {
			s.putBackFrom(batches[min(i, wanted):wanted])
			return true, s.failed(now, s.reserved(q))
		}
		got, err := s.mdb.Scores(ctx, b[0].kind, ids(b))
		if err != nil {
			s.putBackFrom(batches[min(i, wanted):wanted])
			return true, s.failed(now, err)
		}
		if err := s.store(ctx, b, got, now); err != nil {
			return true, err
		}
		fetched += len(b)
	}
	s.clearError()
	return more, nil
}

// putBack queues titles taken for a run that stopped before asking for
// them, so an admin's Fetch again isn't lost to a busy day.
func (s *Service) putBack(asked []want, again map[want]bool) {
	for _, w := range asked {
		s.requeue(w, again[want{w.kind, w.tmdbID, ""}])
	}
}

func (s *Service) putBackFrom(batches [][]title) {
	for _, b := range batches {
		for _, t := range b {
			s.requeue(want{t.kind, t.tmdbID, t.released}, t.again)
		}
	}
}

// requeue is want without waking the job: it runs again when the pause
// that stopped it ends.
func (s *Service) requeue(w want, again bool) {
	s.wantMu.Lock()
	defer s.wantMu.Unlock()
	key := want{w.kind, w.tmdbID, ""}
	if _, have := s.wanted[key]; !have && len(s.wanted) < maxWanted {
		s.wanted[key] = again
		s.order = append(s.order, w)
	} else if have && again {
		s.wanted[key] = true
	}
}

// budget is how many lookups this run may send: at most half of the
// requests left today above the reserve, and at most Requests. MDBList's
// /user says how many are left when no reply has today.
func (s *Service) budget(ctx context.Context, now time.Time) (int, error) {
	q, ok := s.mdb.Quota()
	if !ok {
		var err error
		if q, err = s.mdb.Usage(ctx); err != nil {
			return 0, err
		}
	}
	if q.Remaining <= s.Reserve {
		return 0, s.reserved(q)
	}
	return int(min(int64(s.Requests), q.Remaining/2, q.Remaining-s.Reserve)), nil
}

// reservedError is the day's requests down to the reserve kept for lists.
type reservedError struct{ until time.Time }

func (e *reservedError) Error() string { return "MDBList requests left today are kept for lists" }

func (s *Service) reserved(q mdblist.Quota) error { return &reservedError{until: q.Reset} }

// failed notes why a run stopped, pauses it as the cause asks, and
// returns the error to log: none for a pause, which Settings shows.
func (s *Service) failed(now time.Time, err error) error {
	if err == nil {
		return nil
	}
	var until time.Time
	var words string
	kind := KindLimit
	logged := error(nil)
	limit, isLimit := errors.AsType[*mdblist.LimitError](err)
	reserved, isReserved := errors.AsType[*reservedError](err)
	switch {
	case isReserved:
		until, words = reserved.until, "MDBList requests left today are kept for lists; scores are fetched again "+after(reserved.until)
	case isLimit && limit.Daily:
		until = now.Add(limit.RetryAfter)
		words = "MDBList's daily limit is used up; scores are fetched again " + after(until)
	case isLimit:
		until, words = now.Add(limit.RetryAfter), "MDBList asked for fewer requests; scores are fetched again shortly"
	case errors.Is(err, mdblist.ErrKey):
		until, words, kind = now.Add(refusedAgain), "MDBList refused the key", KindRefused
	case errors.Is(err, mdblist.ErrDenied):
		until, words, kind = now.Add(day), "MDBList refused to look up scores with this key", KindRefused
	case errors.Is(err, mdblist.ErrNoKey):
		words, kind = "Add an MDBList key to fetch review scores", KindOther
	case errors.Is(err, context.Canceled):
		return err
	default:
		words, kind, logged = "Couldn't reach MDBList; scores are fetched again later", KindUnreachable, err
	}
	s.stateMu.Lock()
	s.lastError, s.errorKind, s.errorAt = words, kind, now
	if until.After(s.pausedUntil) {
		s.pausedUntil = until
	}
	s.stateMu.Unlock()
	return logged
}

// clearError forgets the last failure after a fetch that worked.
func (s *Service) clearError() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.lastError, s.errorKind, s.errorAt = "", "", time.Time{}
}

// after words when a pause ends: "after midnight UTC", "at 15:00 UTC".
func after(t time.Time) string {
	t = t.UTC()
	if t.Equal(t.Truncate(day)) {
		return "after midnight UTC"
	}
	return "at " + t.Format("15:04") + " UTC"
}

// batch splits titles into lookups of one kind and at most MaxBatch each,
// in the order of their first title.
func batch(titles []title) [][]title {
	var out [][]title
	open := map[string]int{}
	for _, t := range titles {
		i, ok := open[t.kind]
		if !ok || len(out[i]) == mdblist.MaxBatch {
			out = append(out, nil)
			i = len(out) - 1
			open[t.kind] = i
		}
		out[i] = append(out[i], t)
	}
	return out
}

func ids(b []title) []int64 {
	out := make([]int64, len(b))
	for i, t := range b {
		out[i] = t.tmdbID
	}
	return out
}

// store keeps a lookup's scores: each title's replace its old ones, and a
// title MDBList didn't send is marked missing and asked again in 30 days,
// keeping the scores it had. Leads are written under mu, so they follow
// the switch and the order as they are when written.
func (s *Service) store(ctx context.Context, b []title, got []mdblist.Title, now time.Time) error {
	byID := make(map[int64][]stored, len(got))
	for _, t := range got {
		var scores []stored
		for _, sc := range t.Scores {
			v, ok := Normalize(sc.Source, sc.Value, sc.Score)
			if !ok || slices.ContainsFunc(scores, func(r stored) bool { return r.source == sc.Source }) {
				continue
			}
			scores = append(scores, stored{source: sc.Source, value: v, score: Score(sc.Source, v, sc.Score), votes: sc.Votes, url: sc.URL})
		}
		byID[t.TMDBID] = scores
	}
	at := db.FormatTime(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	return db.RetryBusy(ctx, busyWait, func() error {
		return s.q.Transaction(ctx, func(q *db.Queries) error {
			for _, t := range b {
				scores, found := byID[t.tmdbID]
				p := db.SetRatingsFetchedParams{MediaType: t.kind, TmdbID: t.tmdbID, FetchedAt: &at, NextAt: new(db.FormatTime(NextAt(t.released, now)))}
				if !found {
					p.Missing, p.NextAt = 1, new(db.FormatTime(now.Add(missingAgain)))
					rows, err := q.ListTitleRatings(ctx, db.ListTitleRatingsParams{MediaType: t.kind, TmdbID: t.tmdbID})
					if err != nil {
						return err
					}
					for _, r := range rows {
						scores = append(scores, stored{source: r.Source, value: r.Value})
					}
				} else {
					if err := q.DeleteTitleRatings(ctx, db.DeleteTitleRatingsParams{MediaType: t.kind, TmdbID: t.tmdbID}); err != nil {
						return err
					}
					for _, r := range scores {
						if err := q.InsertTitleRating(ctx, db.InsertTitleRatingParams{MediaType: t.kind, TmdbID: t.tmdbID, Source: r.source,
							Value: r.value, Score: r.score, Votes: r.votes, Url: r.url}); err != nil {
							return err
						}
					}
				}
				p.LeadSource, p.LeadValue = s.lead(scores)
				if err := q.SetRatingsFetched(ctx, p); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// fetchTMDB refreshes TMDB's own score and vote count on the same
// schedule, from the server's TMDB key, whether or not review scores are
// on: it sends TMDB nothing matching didn't. A title TMDB no longer has
// keeps its score and is asked again in 30 days.
func (s *Service) fetchTMDB(ctx context.Context, now time.Time) (more bool, err error) {
	if !s.tmdb.Configured() || s.TMDBBatch <= 0 {
		return false, nil
	}
	rows, err := s.q.ListTMDBScoresToFetch(ctx, db.ListTMDBScoresToFetchParams{Now: new(db.FormatTime(now)), MaxRows: int64(s.TMDBBatch)})
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		score, err := s.tmdb.GetScore(ctx, r.MediaType, int(r.TmdbID))
		next := NextAt(r.Released, now)
		switch {
		case errors.Is(err, tmdb.ErrNotFound):
			next = now.Add(missingAgain)
		case err != nil:
			return false, fmt.Errorf("TMDB score: %w", err)
		}
		werr := db.RetryBusy(ctx, busyWait, func() error {
			return s.q.Transaction(ctx, func(q *db.Queries) error {
				if err == nil {
					rating, votes := new(score.VoteAverage), new(score.VoteCount)
					var serr error
					if r.MediaType == "movie" {
						serr = q.SetMovieTMDBScore(ctx, db.SetMovieTMDBScoreParams{Rating: rating, Votes: votes, TmdbID: r.TmdbID})
					} else {
						serr = q.SetShowTMDBScore(ctx, db.SetShowTMDBScoreParams{Rating: rating, Votes: votes, TmdbID: r.TmdbID})
					}
					if serr != nil {
						return serr
					}
				}
				return q.SetTMDBScoreFetched(ctx, db.SetTMDBScoreFetchedParams{MediaType: r.MediaType, TmdbID: r.TmdbID,
					FetchedAt: new(db.FormatTime(now)), NextAt: new(db.FormatTime(next))})
			})
		})
		if werr != nil {
			return false, werr
		}
	}
	return len(rows) == s.TMDBBatch, nil
}
