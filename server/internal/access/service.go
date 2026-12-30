package access

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
)

// ErrStale refuses a save made from limits another admin has changed since.
var ErrStale = errors.New("these limits were changed by someone else since you opened them")

// ErrAdmin refuses limits for an admin.
var ErrAdmin = errors.New("admins can't be limited")

// Service keeps people's limits and what each person with limits can see.
// Each person's visible set is kept in user_visible_titles, for queries that
// cut rows to size in SQL, and as a Viewer in memory for everything else.
type Service struct {
	q    *db.Queries
	conn *sql.DB
	log  *slog.Logger

	mu      sync.Mutex
	viewers map[int64]*Viewer // nil value: no limits
	// rebuildMu keeps one rebuild at a time, so two never write the same
	// person's rows at once.
	rebuildMu sync.Mutex
}

// New makes the service. conn runs the rebuilds' transactions.
func New(q *db.Queries, conn *sql.DB, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{q: q, conn: conn, log: log, viewers: map[int64]*Viewer{}}
}

// For is the viewer for a person: nil for an admin and for someone without
// limits. It is cached until their limits or the library change.
func (s *Service) For(ctx context.Context, userID int64, admin bool) (*Viewer, error) {
	if s == nil || admin {
		return nil, nil
	}
	s.mu.Lock()
	v, ok := s.viewers[userID]
	s.mu.Unlock()
	if ok {
		return v, nil
	}
	return s.rebuild(ctx, userID)
}

// Get reads a person's limits; nil when they have none.
func (s *Service) Get(ctx context.Context, userID int64) (*Limits, error) {
	row, err := s.q.GetUserLimits(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l := fromRow(row)
	folders, err := s.q.ListUserLimitFolders(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		l.Folders[f.FolderID] = f.Allowed == 1
	}
	titles, err := s.q.ListUserLimitTitles(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, t := range titles {
		l.Titles = append(l.Titles, TitleRule{Kind: t.Kind, TMDBID: t.TmdbID, Allow: t.Allow == 1})
	}
	return l, nil
}

// All reads everyone's limits, by person.
func (s *Service) All(ctx context.Context) (map[int64]*Limits, error) {
	rows, err := s.q.ListUserLimits(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]*Limits, len(rows))
	for _, r := range rows {
		l, err := s.Get(ctx, r.UserID)
		if err != nil {
			return nil, err
		}
		if l != nil {
			out[r.UserID] = l
		}
	}
	return out, nil
}

func fromRow(r db.UserLimit) *Limits {
	l := &Limits{
		AllFolders: r.AllFolders == 1, Folders: map[int64]bool{}, MaxQuality: r.MaxQuality, ConvertAbove: r.ConvertAbove == 1,
		RatingBand: r.RatingBand, MovieRatings: splitRatings(r.MovieRatings), ShowRatings: splitRatings(r.ShowRatings),
		HideUnrated: r.HideUnrated == 1, LiveTV: r.LiveTv == 1, Version: r.Version, SavedBy: r.SavedBy, SavedAt: r.SavedAt,
	}
	return l
}

func splitRatings(s *string) []string {
	if s == nil {
		return nil
	}
	if *s == "" {
		return []string{}
	}
	return strings.Split(*s, ",")
}

func joinRatings(r []string) *string {
	if r == nil {
		return nil
	}
	v := strings.Join(r, ",")
	return &v
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Save stores a person's limits, replacing what they had, and rebuilds
// what they can see. version is the version the admin opened (0 when they
// had none); a save from an older one is refused with ErrStale.
func (s *Service) Save(ctx context.Context, userID int64, savedBy int64, l *Limits, version int64) (*Limits, error) {
	user, err := s.q.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.IsAdmin == 1 {
		return nil, ErrAdmin
	}
	if err := normalize(l); err != nil {
		return nil, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	by := &savedBy
	current, err := q.GetUserLimits(ctx, userID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if version != 0 {
			return nil, ErrStale
		}
		err = q.InsertUserLimits(ctx, db.InsertUserLimitsParams{
			UserID: userID, AllFolders: flag(l.AllFolders), MaxQuality: l.MaxQuality, ConvertAbove: flag(l.ConvertAbove),
			RatingBand: l.RatingBand, MovieRatings: joinRatings(l.MovieRatings), ShowRatings: joinRatings(l.ShowRatings),
			HideUnrated: flag(l.HideUnrated), LiveTv: flag(l.LiveTV), SavedBy: by,
		})
	case err != nil:
	default:
		if current.Version != version {
			return nil, ErrStale
		}
		var n int64
		n, err = q.UpdateUserLimits(ctx, db.UpdateUserLimitsParams{
			AllFolders: flag(l.AllFolders), MaxQuality: l.MaxQuality, ConvertAbove: flag(l.ConvertAbove),
			RatingBand: l.RatingBand, MovieRatings: joinRatings(l.MovieRatings), ShowRatings: joinRatings(l.ShowRatings),
			HideUnrated: flag(l.HideUnrated), LiveTv: flag(l.LiveTV), SavedBy: by, UserID: userID, Version: version,
		})
		if err == nil && n == 0 {
			return nil, ErrStale
		}
	}
	if err != nil {
		return nil, err
	}
	if err := q.DeleteUserLimitFolders(ctx, userID); err != nil {
		return nil, err
	}
	if !l.AllFolders {
		ids := make([]int64, 0, len(l.Folders))
		for id := range l.Folders {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			if err := q.InsertUserLimitFolder(ctx, db.InsertUserLimitFolderParams{UserID: userID, FolderID: id, Allowed: flag(l.Folders[id])}); err != nil {
				return nil, err
			}
		}
	}
	if err := q.DeleteUserLimitTitles(ctx, userID); err != nil {
		return nil, err
	}
	for _, t := range l.Titles {
		if err := q.UpsertUserLimitTitle(ctx, db.UpsertUserLimitTitleParams{UserID: userID, Kind: t.Kind, TmdbID: t.TMDBID, Allow: flag(t.Allow)}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if _, err := s.rebuild(ctx, userID); err != nil {
		return nil, err
	}
	return s.Get(ctx, userID)
}

// normalize checks limits before they are saved and fills in a band's
// ratings, so a band always means the same ratings.
func normalize(l *Limits) error {
	if l.MaxQuality != "" && qualityRank(l.MaxQuality) == 0 {
		return errors.New("unknown quality " + l.MaxQuality)
	}
	switch l.RatingBand {
	case BandNone:
		l.MovieRatings, l.ShowRatings = nil, nil
	case BandLittleKids, BandOlderKids, BandTeens:
		l.MovieRatings, l.ShowRatings = BandRatings(l.RatingBand)
	case BandCustom:
		for _, r := range l.MovieRatings {
			if !slices.Contains(MovieRatings, r) {
				return errors.New("unknown movie rating " + r)
			}
		}
		for _, r := range l.ShowRatings {
			if !slices.Contains(ShowRatings, r) {
				return errors.New("unknown show rating " + r)
			}
		}
	default:
		return errors.New("unknown rating band " + l.RatingBand)
	}
	if l.Folders == nil {
		l.Folders = map[int64]bool{}
	}
	seen := map[TitleRule]bool{}
	titles := l.Titles[:0:0]
	for _, t := range l.Titles {
		if t.Kind != KindMovie && t.Kind != KindShow {
			return errors.New("a title by name is a movie or a show")
		}
		key := TitleRule{Kind: t.Kind, TMDBID: t.TMDBID}
		if t.TMDBID <= 0 || seen[key] {
			continue
		}
		seen[key] = true
		titles = append(titles, t)
	}
	l.Titles = titles
	return nil
}

// Remove takes away a person's limits: they see everything again.
func (s *Service) Remove(ctx context.Context, userID int64) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	for _, del := range []func(context.Context, int64) error{q.DeleteUserLimitTitles, q.DeleteUserLimitFolders, q.DeleteUserVisibleTitles, q.DeleteUserLimits} {
		if err := del(ctx, userID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	s.viewers[userID] = nil
	s.mu.Unlock()
	return nil
}

// SetTitle allows, hides ("allow", "hide") or clears ("") one title by name
// for a person, giving them limits of that one title if they had none.
func (s *Service) SetTitle(ctx context.Context, userID, savedBy int64, kind string, tmdbID int64, rule string) (*Limits, error) {
	l, err := s.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	version := int64(0)
	if l == nil {
		l = Unlimited()
	} else {
		version = l.Version
	}
	l.Titles = slices.DeleteFunc(l.Titles, func(t TitleRule) bool { return t.Kind == kind && t.TMDBID == tmdbID })
	switch rule {
	case "allow", "hide":
		l.Titles = append(l.Titles, TitleRule{Kind: kind, TMDBID: tmdbID, Allow: rule == "allow"})
	case "":
	default:
		return nil, errors.New("a title is allowed, hidden or cleared")
	}
	return s.Save(ctx, userID, savedBy, l, version)
}

// SetTitles is SetTitle for several titles at once, saved together: one
// read and one save, so it applies whole or, when someone else saved the
// person's limits in between, not at all (ErrStale).
func (s *Service) SetTitles(ctx context.Context, userID, savedBy int64, rules []TitleChange) (*Limits, error) {
	for _, r := range rules {
		if r.Rule != "allow" && r.Rule != "hide" && r.Rule != "" {
			return nil, errors.New("a title is allowed, hidden or cleared")
		}
	}
	l, err := s.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	version := int64(0)
	if l == nil {
		l = Unlimited()
	} else {
		version = l.Version
	}
	for _, r := range rules {
		l.Titles = slices.DeleteFunc(l.Titles, func(t TitleRule) bool { return t.Kind == r.Kind && t.TMDBID == r.TMDBID })
		if r.Rule != "" {
			l.Titles = append(l.Titles, TitleRule{Kind: r.Kind, TMDBID: r.TMDBID, Allow: r.Rule == "allow"})
		}
	}
	return s.Save(ctx, userID, savedBy, l, version)
}

// TitleChange is one title's rule in SetTitles: "allow", "hide", or ""
// to clear it.
type TitleChange struct {
	Kind   string
	TMDBID int64
	Rule   string
}

// LoadLibrary reads what limits are decided against.
func LoadLibrary(ctx context.Context, q *db.Queries) (*Library, error) {
	folders, err := q.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	files, err := q.ListLimitFiles(ctx)
	if err != nil {
		return nil, err
	}
	movies, err := q.ListLimitMovies(ctx)
	if err != nil {
		return nil, err
	}
	shows, err := q.ListLimitShows(ctx)
	if err != nil {
		return nil, err
	}
	lib := &Library{Folders: make([]Folder, 0, len(folders)), Files: make([]File, 0, len(files)),
		Movies: make(map[int64]Title, len(movies)), Shows: make(map[int64]Title, len(shows))}
	for _, f := range folders {
		lib.Folders = append(lib.Folders, Folder{ID: f.ID, LibraryID: f.LibraryID, Path: f.Path})
	}
	for _, f := range files {
		lib.Files = append(lib.Files, File{ID: f.ID, Path: f.Path, Height: deref(f.Height), MovieID: deref(f.MovieID), EpisodeID: f.EpisodeID, ShowID: f.ShowID})
	}
	for _, m := range movies {
		lib.Movies[m.ID] = Title{Kind: KindMovie, ID: m.ID, TMDBID: m.TmdbID, Name: m.Title, Year: deref(m.Year), Poster: derefS(m.PosterPath), Rating: Rating(m.ContentRating)}
	}
	for _, sh := range shows {
		lib.Shows[sh.ID] = Title{Kind: KindShow, ID: sh.ID, TMDBID: sh.TmdbID, Name: sh.Title, Year: deref(sh.Year), Poster: derefS(sh.PosterPath), Rating: Rating(sh.ContentRating)}
	}
	return lib, nil
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func derefS(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// rebuild works out what one person can see now and stores it.
func (s *Service) rebuild(ctx context.Context, userID int64) (*Viewer, error) {
	s.rebuildMu.Lock()
	defer s.rebuildMu.Unlock()
	l, err := s.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	if l == nil {
		s.mu.Lock()
		s.viewers[userID] = nil
		s.mu.Unlock()
		return nil, nil
	}
	lib, err := LoadLibrary(ctx, s.q)
	if err != nil {
		return nil, err
	}
	return s.store(ctx, userID, l, lib)
}

// store writes a person's visible set, changing only the rows that differ,
// and caches their viewer.
func (s *Service) store(ctx context.Context, userID int64, l *Limits, lib *Library) (*Viewer, error) {
	d := Decide(lib, l)
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	have, err := q.ListUserVisibleTitles(ctx, userID)
	if err != nil {
		return nil, err
	}
	want := map[string]map[int64]struct{}{KindMovie: d.Movies, KindShow: d.Shows, "episode": d.Episodes}
	old := map[string]map[int64]struct{}{KindMovie: {}, KindShow: {}, "episode": {}}
	for _, h := range have {
		if _, ok := want[h.Kind][h.ItemID]; ok {
			old[h.Kind][h.ItemID] = struct{}{}
			continue
		}
		if err := q.DeleteUserVisibleTitle(ctx, db.DeleteUserVisibleTitleParams{UserID: userID, Kind: h.Kind, ItemID: h.ItemID}); err != nil {
			return nil, err
		}
	}
	for kind, ids := range want {
		for id := range ids {
			if _, ok := old[kind][id]; ok {
				continue
			}
			if err := q.InsertUserVisibleTitle(ctx, db.InsertUserVisibleTitleParams{UserID: userID, Kind: kind, ItemID: id}); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	v := newViewer(userID, l, lib, d)
	s.mu.Lock()
	s.viewers[userID] = v
	s.mu.Unlock()
	return v, nil
}

// RebuildAll works out again what everyone with limits can see: at start,
// and after the library changes.
func (s *Service) RebuildAll(ctx context.Context) error {
	s.rebuildMu.Lock()
	defer s.rebuildMu.Unlock()
	all, err := s.All(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	for id := range s.viewers {
		if _, ok := all[id]; !ok {
			s.viewers[id] = nil
		}
	}
	s.mu.Unlock()
	if len(all) == 0 {
		return nil
	}
	lib, err := LoadLibrary(ctx, s.q)
	if err != nil {
		return err
	}
	for id, l := range all {
		if _, err := s.store(ctx, id, l, lib); err != nil {
			return err
		}
	}
	return nil
}

// Forget drops a person's cached viewer, for when their account goes.
func (s *Service) Forget(userID int64) {
	s.mu.Lock()
	delete(s.viewers, userID)
	s.mu.Unlock()
}

// libraryEvents are the events after which what people can see may have
// changed: a scan or a match finished, or folders changed.
var libraryEvents = map[string]bool{"scan.finished": true, "match.finished": true, "library.changed": true}

// Watch rebuilds everyone's visible sets after the library changes, at most
// once per wait however many changes come together, until ctx ends. Until
// a rebuild has run, a title the scanner added is absent for people with
// limits, never shown.
func (s *Service) Watch(ctx context.Context, bus *events.Bus, wait time.Duration) {
	if bus == nil {
		return
	}
	ch, cancel := bus.Subscribe()
	defer cancel()
	var timer <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			if libraryEvents[e.Type] && e.To == nil && timer == nil {
				timer = time.After(wait)
			}
		case <-timer:
			timer = nil
			if err := s.RebuildAll(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("limits: rebuilding what people can see failed", "err", err)
			}
		}
	}
}
