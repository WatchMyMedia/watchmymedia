package ratings

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/tmdb"
)

// Errors the settings and the fetch-again action answer with.
var (
	// ErrNoKey is turning scores on with no MDBList key stored.
	ErrNoKey = errors.New("add an MDBList key before turning review scores on")
	// ErrOff is asking for a title's scores again while scores are off.
	ErrOff = errors.New("review scores are off")
	// ErrKeyRefused is asking for a title's scores again while MDBList
	// refuses the stored key.
	ErrKeyRefused = errors.New("MDBList refused the stored key")
)

// PausedError is asking for a title's scores again while fetching waits
// out MDBList's limit, the requests kept for lists or an error. Words is
// the pause's sentence, as Settings shows it.
type PausedError struct {
	Words string
	Until time.Time
}

func (e *PausedError) Error() string { return e.Words }

// What a fetch's failure was, for the next step Settings offers.
const (
	KindRefused     = "refused"
	KindLimit       = "limit"
	KindUnreachable = "unreachable"
	KindOther       = "other"
)

// Options make a Service.
type Options struct {
	Queries *db.Queries
	// MDBList is the client lists use too, with the admin's key.
	MDBList *mdblist.Client
	// TMDB refreshes TMDB's own score; nil, or without a key, it isn't.
	TMDB *tmdb.Client
	// Changed is told when every card's lead changed (scores turned on or
	// off, the order changed), so apps read their screens again; nil tells
	// no one.
	Changed func()
	// Fetched is told when a fetch stored new scores, so apps showing
	// scores read them again; nil tells no one.
	Fetched func()
	Log     *slog.Logger
}

// Service is the review scores: whether they are on, which sources are
// shown and in what order, the scores of each title, and the job that
// fetches them (Run).
type Service struct {
	q       *db.Queries
	mdb     *mdblist.Client
	tmdb    *tmdb.Client
	changed func()
	fetched func()
	log     *slog.Logger
	wake    chan struct{}

	// mu is held to change the switch or the order and while titles'
	// lead scores are written, so a fetch never writes a lead after scores
	// were turned off or reordered under it. Readers read the two without
	// it, so a page never waits for a fetch's write.
	mu      sync.Mutex
	enabled atomic.Bool
	chosen  atomic.Pointer[[]string]

	wantMu sync.Mutex
	wanted map[want]bool // true: asked for again by an admin
	order  []want

	// stateMu guards what Settings shows about the job.
	stateMu     sync.Mutex
	pausedUntil time.Time
	lastError   string
	errorKind   string
	errorAt     time.Time
	// failures are the errors in a row, other than limits, since a fetch
	// last worked: each doubles the wait before the next.
	failures int
	nextRun  time.Time
	swept    time.Time
	// capDay is the UTC day capLeft counts, and capLeft the lookups scores
	// may still send that day: half of the requests MDBList first said
	// were left that day.
	capDay  time.Time
	capLeft int64
	// left is whether the last run left titles for the next, a few
	// minutes on.
	left bool
	// running is set while a run sends lookups.
	running atomic.Bool

	// Delay is how long after start the first run waits, and the pause
	// between runs while titles are left.
	Delay time.Duration
	// Soon is how long after a page or an admin asks for a title the job
	// runs.
	Soon time.Duration
	// Every is how often it runs otherwise.
	Every time.Duration
	// Requests is the most MDBList requests a run sends: 50 lookups of
	// 100 titles cover a large library.
	Requests int
	// TMDBBatch is the most titles whose TMDB score a run refreshes.
	TMDBBatch int
	// Reserve is the requests left to lists: scores stop while fewer are
	// left today, and use at most half of what is left above it.
	Reserve int64
	// Now is the clock; tests set it.
	Now func() time.Time
}

type want struct {
	kind     string // movie or show
	tmdbID   int64
	released string
}

// maxWanted bounds the titles waiting because a page or an admin asked.
const maxWanted = 512

// New returns a service with scores off; Load reads the settings.
func New(opts Options) *Service {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.MDBList == nil {
		opts.MDBList = mdblist.New("", mdblist.Options{})
	}
	if opts.TMDB == nil {
		opts.TMDB = tmdb.New("", "")
	}
	s := &Service{q: opts.Queries, mdb: opts.MDBList, tmdb: opts.TMDB, changed: opts.Changed, fetched: opts.Fetched, log: opts.Log,
		wake: make(chan struct{}, 1), wanted: map[want]bool{},
		Delay: 2 * time.Minute, Soon: 10 * time.Second, Every: time.Hour, Requests: 50, TMDBBatch: 200, Reserve: 200, Now: time.Now}
	s.chosen.Store(new(slices.Clone(DefaultSources)))
	return s
}

// Load reads the switch and the order, and makes every title's lead score
// agree with them, unless the leads were last made with the same ones.
// Scores stay off without an MDBList key.
func (s *Service) Load(ctx context.Context) error {
	on, _ := s.q.GetSetting(ctx, settings.KeyRatingsEnabled)
	list, _ := s.q.GetSetting(ctx, settings.KeyRatingsSources)
	made, _ := s.q.GetSetting(ctx, settings.KeyRatingsLeads)
	s.mu.Lock()
	defer s.mu.Unlock()
	if chosen := parseSources(list); len(chosen) > 0 {
		s.chosen.Store(&chosen)
	}
	s.enabled.Store(on == "1" && s.mdb.Configured())
	if made == leadsMadeWith(s.enabled.Load(), s.Sources()) {
		return nil
	}
	return s.q.Transaction(ctx, func(q *db.Queries) error { return s.syncLeads(ctx, q, s.enabled.Load(), s.Sources()) })
}

// leadsMadeWith is KeyRatingsLeads' value for the switch and the sources.
func leadsMadeWith(on bool, chosen []string) string {
	if !on {
		return "off"
	}
	return strings.Join(chosen, ",")
}

// parseSources reads the setting, keeping the sources the server knows.
func parseSources(v string) []string {
	var out []string
	for n := range strings.SplitSeq(v, ",") {
		if n = strings.TrimSpace(n); Known(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// syncLeads makes every lead score agree with the switch and the order:
// the first chosen source each title has, or none while scores are off.
// mu is held.
func (s *Service) syncLeads(ctx context.Context, q *db.Queries, on bool, chosen []string) error {
	var err error
	if on {
		err = q.RecomputeRatingLeads(ctx, ","+strings.Join(chosen, ",")+",")
	} else {
		err = q.ClearRatingLeads(ctx)
	}
	if err != nil {
		return err
	}
	return q.SetSetting(ctx, db.SetSettingParams{Key: settings.KeyRatingsLeads, Value: leadsMadeWith(on, chosen)})
}

// Enabled reports whether scores are on: fetched, and shown.
func (s *Service) Enabled() bool {
	return s != nil && s.enabled.Load()
}

// Sources are the sources shown, in order.
func (s *Service) Sources() []string {
	if s == nil {
		return slices.Clone(DefaultSources)
	}
	return slices.Clone(*s.chosen.Load())
}

// SetEnabled turns scores on or off. On needs an MDBList key; off keeps
// the stored scores, so turning them on again fetches nothing it has.
func (s *Service) SetEnabled(ctx context.Context, on bool) error {
	s.mu.Lock()
	if on == s.enabled.Load() {
		s.mu.Unlock()
		return nil
	}
	if on && !s.mdb.Configured() {
		s.mu.Unlock()
		return ErrNoKey
	}
	v := "0"
	if on {
		v = "1"
	}
	err := s.q.Transaction(ctx, func(q *db.Queries) error {
		if err := q.SetSetting(ctx, db.SetSettingParams{Key: settings.KeyRatingsEnabled, Value: v}); err != nil {
			return err
		}
		return s.syncLeads(ctx, q, on, s.Sources())
	})
	if err == nil {
		s.enabled.Store(on)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if on {
		s.clearPause()
		s.Wake()
	}
	s.notify()
	return nil
}

// SetSources changes the sources shown and their order, and every title's
// lead score with them, in one statement.
func (s *Service) SetSources(ctx context.Context, names []string) error {
	if err := Validate(names); err != nil {
		return err
	}
	s.mu.Lock()
	if slices.Equal(names, s.Sources()) {
		s.mu.Unlock()
		return nil
	}
	on := s.enabled.Load()
	err := s.q.Transaction(ctx, func(q *db.Queries) error {
		if err := q.SetSetting(ctx, db.SetSettingParams{Key: settings.KeyRatingsSources, Value: strings.Join(names, ",")}); err != nil {
			return err
		}
		return s.syncLeads(ctx, q, on, names)
	})
	if err == nil {
		s.chosen.Store(new(slices.Clone(names)))
	}
	s.mu.Unlock()
	if err == nil && on {
		s.notify()
	}
	return err
}

// KeyChanged is told that the MDBList key changed: with a key, the job
// tries again at once; with none, scores turn off.
func (s *Service) KeyChanged(ctx context.Context) error {
	if !s.mdb.Configured() {
		return s.SetEnabled(ctx, false)
	}
	s.clearPause()
	s.Wake()
	return nil
}

func (s *Service) notify() {
	if s.changed != nil {
		s.changed()
	}
}

// ForTitle is a title's chosen scores, in the admin's order, for its
// page; nil while scores are off or when it has none of them. A title
// MDBList was never asked for is asked for soon (released dates it, for
// the schedule); one it was asked for waits until it is due, scores or
// not.
func (s *Service) ForTitle(ctx context.Context, kind string, tmdbID int64, released string) ([]Rating, error) {
	if !s.Enabled() {
		return nil, nil
	}
	rows, err := s.q.ListTitleScores(ctx, db.ListTitleScoresParams{MediaType: kind, TmdbID: tmdbID})
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(rows, func(r db.ListTitleScoresRow) bool { return r.FetchedAt != nil }) {
		s.want(want{kind, tmdbID, released}, false)
	}
	var out []Rating
	for _, name := range s.Sources() {
		i := slices.IndexFunc(rows, func(r db.ListTitleScoresRow) bool { return r.Source != nil && *r.Source == name && r.Value != nil })
		if i < 0 {
			continue
		}
		r := rows[i]
		if rating, ok := Format(name, *r.Value, deref(r.Votes), deref(r.Url)); ok {
			out = append(out, rating)
		}
	}
	return out, nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// Refresh asks for a title's scores again soon, though they aren't due:
// an admin's Fetch again.
func (s *Service) Refresh(kind string, tmdbID int64, released string) error {
	if !s.Enabled() {
		return ErrOff
	}
	if s.mdb.Refused() {
		return ErrKeyRefused
	}
	s.stateMu.Lock()
	until, words := s.pausedUntil, s.lastError
	s.stateMu.Unlock()
	if s.Now().Before(until) {
		return &PausedError{Words: words, Until: until}
	}
	s.want(want{kind, tmdbID, released}, true)
	return nil
}

// want queues a title for the next run and wakes the job.
func (s *Service) want(w want, again bool) {
	s.wantMu.Lock()
	key := want{w.kind, w.tmdbID, ""}
	forced, have := s.wanted[key]
	switch {
	case !have && len(s.wanted) < maxWanted:
		s.wanted[key] = again
		s.order = append(s.order, w)
	case have && again && !forced:
		s.wanted[key] = true
	}
	s.wantMu.Unlock()
	s.Wake()
}

// takeWanted removes and returns every queued title, oldest first, and
// whether an admin asked for each.
func (s *Service) takeWanted() ([]want, map[want]bool) {
	s.wantMu.Lock()
	defer s.wantMu.Unlock()
	out, again := s.order, s.wanted
	s.order, s.wanted = nil, map[want]bool{}
	return out, again
}

// Wake runs the job soon.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Overview is what Settings shows about the scores.
type Overview struct {
	Sources          []SourceInfo
	Titles           int64
	TitlesWithScores int64
	LastFetchAt      *time.Time
	NextFetchAt      *time.Time
	RequestsLeft     *int64
	LastError        string
	// LastErrorKind is KindRefused, KindLimit, KindUnreachable or
	// KindOther, with LastError.
	LastErrorKind string
	// LastErrorAt is when that fetch failed, with LastError.
	LastErrorAt *time.Time
	// Fetching is a run sending lookups, or titles left for the next run
	// a few minutes on, while nothing holds fetching back.
	Fetching        bool
	RequestsPerDay  int64
	LastFetchTitles int64
	NextFetchTitles int64
	TitlesMissing   int64
}

// SourceInfo is one source on Settings: an example score worded in full,
// what the source scores when it doesn't score everything, whether it is
// chosen and how many titles have it.
type SourceInfo struct {
	Example Rating
	Note    string
	Chosen  bool
	Titles  int64
}

// Overview is every source (the chosen first, in order), how many titles
// have each, and how fetching is going.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	counts, err := s.q.CountRatingSources(ctx)
	if err != nil {
		return Overview{}, err
	}
	sum, err := s.q.GetRatingsOverview(ctx)
	if err != nil {
		return Overview{}, err
	}
	chosen := s.Sources()
	order := append(slices.Clone(chosen), slices.DeleteFunc(All(), func(n string) bool { return slices.Contains(chosen, n) })...)
	out := Overview{Titles: sum.Titles, TitlesWithScores: sum.WithScores, TitlesMissing: sum.Missing, LastFetchTitles: sum.LastFetchTitles,
		RequestsPerDay: s.mdb.PerDay(), Sources: make([]SourceInfo, 0, len(order))}
	for _, n := range order {
		example, note, _ := Example(n)
		info := SourceInfo{Example: example, Note: note, Chosen: slices.Contains(chosen, n)}
		if i := slices.IndexFunc(counts, func(c db.CountRatingSourcesRow) bool { return c.Source == n }); i >= 0 {
			info.Titles = counts[i].Titles
		}
		out.Sources = append(out.Sources, info)
	}
	if sum.LastFetch != "" {
		out.LastFetchAt = new(db.ParseTime(sum.LastFetch))
	}
	if q, ok := s.mdb.Quota(); ok {
		out.RequestsLeft = new(q.Remaining)
	}
	s.stateMu.Lock()
	out.LastError, out.LastErrorKind = s.lastError, s.errorKind
	if !s.errorAt.IsZero() {
		out.LastErrorAt = new(s.errorAt)
	}
	paused, next, left := s.pausedUntil, s.nextRun, s.left
	s.stateMu.Unlock()
	if s.Enabled() && s.mdb.Configured() {
		held := s.Now().Before(paused) || out.LastError != ""
		out.Fetching = s.running.Load() || (left && !held)
		// The next title due, or the next run when some were never
		// fetched or are overdue, and never before a pause ends.
		due := next
		if d := db.ParseTime(sum.NextDue); sum.Fetched >= sum.Titles && d.After(due) {
			due = d
		}
		if paused.After(due) {
			due = paused
		}
		if !due.IsZero() {
			out.NextFetchAt = &due
			n, err := s.q.CountRatingsDue(ctx, new(db.FormatTime(due)))
			if err != nil {
				return Overview{}, err
			}
			out.NextFetchTitles = n
		}
	}
	return out, nil
}

// clearPause lets the next run ask MDBList again.
func (s *Service) clearPause() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.pausedUntil = time.Time{}
}

// lead is the first of the chosen sources among scores, for a title's
// lead; mu is held.
func (s *Service) lead(scores []stored) (*string, *float64) {
	if !s.enabled.Load() {
		return nil, nil
	}
	for _, name := range *s.chosen.Load() {
		if i := slices.IndexFunc(scores, func(r stored) bool { return r.source == name }); i >= 0 {
			return &scores[i].source, &scores[i].value
		}
	}
	return nil, nil
}
