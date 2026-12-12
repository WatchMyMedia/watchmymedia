package matching

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/parser"
	"watchmymedia/server/internal/tmdb"
)

// The evidence a match for a group of files is judged on: the files, what
// the files beside them are matched to, the server's own suggestions and
// TMDB's candidates. A person matching by hand sees it, and Find matches
// sends it.

// Parsed is what the server read from a file's name.
type Parsed struct {
	Title        string
	Year         int
	Season       *int
	Episodes     []int
	EpisodeTitle string
	AirDate      string
}

// EvidenceFile is one file as a match is judged on.
type EvidenceFile struct {
	ID           int64
	RelativePath string
	Name         string
	FileDate     *time.Time
	AddedAt      time.Time
	DurationMs   int64
	Size         int64
	Parsed       Parsed
	MatchStatus  string
	Locked       bool
	Matched      *Target
}

// Neighbour is what files beside the asked-for ones are matched to.
type Neighbour struct {
	Folder  string
	Files   int64
	Matched Target
}

// Suggestion is one of the server's own suggestions.
type Suggestion struct {
	Source string
	Words  string
	Target Target
}

// The sources of a Suggestion.
const (
	FromLineUp      = "lineup"
	FromRemembered  = "remembered"
	FromIntegration = "integration"
	FromName        = "name"
	FromSearch      = "search"
)

// Evidence is what a match for a group of files is judged on.
type Evidence struct {
	Files       []EvidenceFile
	Neighbours  []Neighbour
	Suggestions []Suggestion
	Candidates  []metadata.Candidate
}

// MaxEvidenceFiles is the most files evidence is gathered for at once.
const MaxEvidenceFiles = 500

const (
	maxNeighbourFiles = 300
	maxNeighbours     = 20
	maxCandidates     = 8
)

// EvidenceFor gathers the evidence for files of a library, by id or every
// file under a folder (from the library folder it is in).
func (s *Service) EvidenceFor(ctx context.Context, libraryID int64, fileIDs []int64, folder string) (Evidence, error) {
	lib, err := s.q.GetLibrary(ctx, libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return Evidence{}, ErrNotFound
	}
	if err != nil {
		return Evidence{}, err
	}
	roots, err := library.Roots(ctx, s.q, lib)
	if err != nil {
		return Evidence{}, err
	}
	var files []db.MediaFile
	switch {
	case len(fileIDs) > 0:
		for part := range slices.Chunk(fileIDs, 500) {
			rows, err := s.q.ListMediaFilesByIDs(ctx, part)
			if err != nil {
				return Evidence{}, err
			}
			for _, f := range rows {
				if f.LibraryID == libraryID {
					files = append(files, f)
				}
			}
		}
	case folder != "":
		clean := filepath.Clean(filepath.FromSlash(strings.Trim(folder, "/")))
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
			return Evidence{}, ErrNotFound
		}
		for _, root := range roots {
			lo, hi := library.Range(filepath.Join(root, clean))
			rows, err := s.q.ListFilesInFolder(ctx, db.ListFilesInFolderParams{Lo: lo, Hi: hi, LibraryID: libraryID})
			if err != nil {
				return Evidence{}, err
			}
			files = append(files, rows...)
		}
	}
	if len(files) == 0 {
		return Evidence{}, ErrNotFound
	}
	slices.SortFunc(files, func(a, b db.MediaFile) int { return strings.Compare(a.Path, b.Path) })
	if len(files) > MaxEvidenceFiles {
		files = files[:MaxEvidenceFiles]
	}
	return s.evidence(ctx, lib, roots, files)
}

// evidence gathers what a group of files' match is judged on. Without
// TMDB the suggestions and candidates that need it are left out.
func (s *Service) evidence(ctx context.Context, lib db.Library, roots []string, files []db.MediaFile) (Evidence, error) {
	ev := Evidence{Files: []EvidenceFile{}, Neighbours: []Neighbour{}, Suggestions: []Suggestion{}, Candidates: []metadata.Candidate{}}
	asked := map[int64]bool{}
	for _, f := range files {
		asked[f.ID] = true
		item := EvidenceFile{
			ID: f.ID, RelativePath: relativePath(roots, f.Path), Name: filepath.Base(f.Path), AddedAt: db.ParseTime(f.AddedAt),
			DurationMs: deref(f.DurationMs), Size: f.Size, MatchStatus: f.MatchStatus, Locked: f.MatchLocked != 0,
		}
		if t, ok := fileDate(f.Mtime); ok {
			item.FileDate = &t
		}
		g := guessOf(f)
		item.Parsed = Parsed{Title: g.Title, Season: g.Season, Episodes: g.Episodes, EpisodeTitle: g.EpisodeTitle, AirDate: g.AirDate}
		if g.Year != nil {
			item.Parsed.Year = *g.Year
		}
		if f.MatchStatus == metadata.StatusMatched {
			st, err := s.currentState(ctx, s.q, f.ID)
			if err != nil {
				return ev, err
			}
			t := summarize([]fileState{st})
			item.Matched = &t
		}
		ev.Files = append(ev.Files, item)
	}
	if err := s.neighbours(ctx, lib, roots, files, asked, &ev); err != nil {
		return ev, err
	}
	for _, f := range files {
		if f.MatchCandidates == nil {
			continue
		}
		var c []metadata.Candidate
		if json.Unmarshal([]byte(*f.MatchCandidates), &c) == nil && len(c) > 0 {
			ev.Candidates = c
			break
		}
	}
	if !s.o.Matcher.Configured() {
		return ev, nil
	}
	first := files[0]
	g := guessOf(first)
	if len(ev.Candidates) == 0 && g.Title != "" {
		c, err := s.o.Matcher.Search(ctx, lib.Type, g.Title, g.Year)
		if err != nil && !isTMDBMiss(err) {
			return ev, err
		}
		ev.Candidates = c
	}
	if len(ev.Candidates) > maxCandidates {
		ev.Candidates = ev.Candidates[:maxCandidates]
	}
	if ev.Candidates == nil {
		ev.Candidates = []metadata.Candidate{}
	}
	err := s.suggestions(ctx, library.At(lib, roots, first.Path), files, &ev)
	return ev, err
}

func guessOf(f db.MediaFile) parser.Guess {
	var g parser.Guess
	_ = json.Unmarshal([]byte(f.Parsed), &g)
	return g
}

func isTMDBMiss(err error) bool {
	return errors.Is(err, tmdb.ErrNotFound)
}

// neighbours reads what the other files in the asked-for files' show or
// movie folder are matched to.
func (s *Service) neighbours(ctx context.Context, lib db.Library, roots []string, files []db.MediaFile, asked map[int64]bool, ev *Evidence) error {
	var folders []string
	for _, f := range files {
		root := library.RootOf(roots, f.Path)
		rel, ok := library.Below(root, f.Path)
		if !ok {
			continue
		}
		dir := filepath.Dir(rel)
		if dir == "." {
			continue
		}
		if lib.Type == library.TypeTV {
			dir = strings.Split(dir, string(filepath.Separator))[0]
		}
		folder := filepath.Join(root, dir)
		if !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
		if len(folders) == 3 {
			break
		}
	}
	type key struct{ folder, class string }
	type acc struct {
		states []fileState
	}
	var order []key
	groups := map[key]*acc{}
	seen := 0
	for _, folder := range folders {
		lo, hi := library.Range(folder)
		rows, err := s.q.ListFilesInFolder(ctx, db.ListFilesInFolderParams{Lo: lo, Hi: hi, LibraryID: lib.ID})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if asked[r.ID] || r.MatchStatus != metadata.StatusMatched || seen >= maxNeighbourFiles {
				continue
			}
			seen++
			st, err := s.currentState(ctx, s.q, r.ID)
			if err != nil {
				return err
			}
			k := key{filepath.ToSlash(filepath.Dir(relativePath(roots, r.Path))) + "/", st.class()}
			if groups[k] == nil {
				groups[k] = &acc{}
				order = append(order, k)
			}
			groups[k].states = append(groups[k].states, st)
		}
	}
	for _, k := range order {
		if len(ev.Neighbours) == maxNeighbours {
			break
		}
		ev.Neighbours = append(ev.Neighbours, Neighbour{Folder: k.folder, Files: int64(len(groups[k].states)), Matched: summarize(groups[k].states)})
	}
	return nil
}

// suggestions are the server's own: what a person remembered for the
// folder, what Radarr or Sonarr know it as, the name's own numbers on the
// folder's show, TMDB's best result, and season line-ups.
func (s *Service) suggestions(ctx context.Context, lib db.Library, files []db.MediaFile, ev *Evidence) error {
	m := s.o.Matcher
	first := files[0]
	g := guessOf(first)
	tv := lib.Type == library.TypeTV
	var shows []int
	add := func(src, words string, t Target) {
		ev.Suggestions = append(ev.Suggestions, Suggestion{Source: src, Words: words, Target: t})
		if tv && t.TMDBID != 0 && !slices.Contains(shows, int(t.TMDBID)) {
			shows = append(shows, int(t.TMDBID))
		}
	}
	if id, ok := m.FolderOverride(ctx, lib, first); ok {
		t, err := s.titleTarget(ctx, lib, id)
		if err != nil {
			return err
		}
		add(FromRemembered, "Remembered for the folder: "+t.Words, t)
	}
	if tv {
		if rule, ok := m.FolderLineUp(ctx, lib, first); ok {
			t, err := s.titleTarget(ctx, lib, rule.TMDBID)
			if err != nil {
				return err
			}
			t = ruleTarget(t, rule)
			add(FromRemembered, fmt.Sprintf("Remembered line-up: %s from Episode %d here is %s", SeasonWords(rule.FromSeason), rule.FromEpisode, t.Words), t)
		}
	}
	if id, _ := m.Hint(lib, first.Path); id != 0 {
		t, err := s.titleTarget(ctx, lib, id)
		if err != nil {
			return err
		}
		who := "Radarr"
		if tv {
			who = "Sonarr"
		}
		add(FromIntegration, who+" knows the folder as "+t.Words, t)
	}
	if tv && g.Season != nil && len(g.Episodes) > 0 {
		if id, ok := m.FolderShow(ctx, lib, first); ok {
			t, err := s.titleTarget(ctx, lib, id)
			if err != nil {
				return err
			}
			var eps []metadata.EpisodeNumber
			for _, f := range files {
				fg := guessOf(f)
				if fg.Season == nil {
					continue
				}
				for _, e := range fg.Episodes {
					eps = append(eps, metadata.EpisodeNumber{Season: *fg.Season, Number: e})
				}
			}
			t.Kind = KindEpisodes
			t.Words = EpisodeWords(t.Title, eps)
			add(FromName, "The names' own numbers on "+t.Words, t)
		}
	}
	if len(ev.Candidates) > 0 {
		c := ev.Candidates[0]
		t := Target{Kind: KindMovie, Words: titleWords(c.Title, int64(c.Year)), TMDBID: int64(c.TMDBID), Title: c.Title, Year: int64(c.Year)}
		if tv {
			t.Kind = KindEpisodes
		}
		add(FromSearch, fmt.Sprintf("TMDB’s best result for “%s”", g.Title), t)
	}
	if !tv || len(shows) == 0 {
		return nil
	}
	lineUps, err := m.SuggestSeasons(ctx, lib, files, shows[0])
	if err != nil {
		if isTMDBMiss(err) {
			return nil
		}
		return err
	}
	for _, lu := range lineUps {
		sg := lu.Suggestion
		if sg == nil {
			continue
		}
		t, err := s.titleTarget(ctx, lib, sg.Rule.TMDBID)
		if err != nil {
			return err
		}
		t = ruleTarget(t, sg.Rule)
		words := fmt.Sprintf("%s from Episode %d lines up with %s", SeasonWords(lu.Season), lu.FromEpisode, t.Words)
		if sg.Detail != "" {
			words += ": " + sg.Detail
		}
		add(FromLineUp, words, t)
	}
	return nil
}

// ruleTarget is a line-up as a Target.
func ruleTarget(t Target, rule metadata.SeasonRule) Target {
	season := int64(rule.ToSeason)
	t.Kind = KindSeason
	t.Season = &season
	t.FirstEpisode = int64(rule.ToEpisode)
	t.Words = fmt.Sprintf("%s, %s", t.Title, SeasonWords(rule.ToSeason))
	if rule.ToEpisode > 1 {
		t.Words += fmt.Sprintf(" from Episode %d", rule.ToEpisode)
	}
	return t
}

// titleTarget is a TMDB show or movie by its id, as the library has it,
// or as TMDB has it.
func (s *Service) titleTarget(ctx context.Context, lib db.Library, tmdbID int) (Target, error) {
	if lib.Type == library.TypeTV {
		t := Target{Kind: KindEpisodes, TMDBID: int64(tmdbID)}
		if sh, err := s.q.GetShowByTMDB(ctx, db.GetShowByTMDBParams{LibraryID: lib.ID, TmdbID: int64(tmdbID)}); err == nil {
			t.Title, t.Year, t.ShowID = sh.Title, deref(sh.Year), sh.ID
		} else {
			tv, err := s.o.Matcher.TV(ctx, tmdbID)
			if err != nil && !isTMDBMiss(err) {
				return t, err
			}
			if tv != nil {
				t.Title, t.Year = tv.Name, yearOf(tv.FirstAirDate)
			}
		}
		if t.Title == "" {
			t.Title = fmt.Sprintf("TMDB show %d", tmdbID)
		}
		t.Words = titleWords(t.Title, t.Year)
		return t, nil
	}
	t := Target{Kind: KindMovie, TMDBID: int64(tmdbID)}
	mv, err := s.o.Matcher.Movie(ctx, tmdbID)
	if err != nil && !isTMDBMiss(err) {
		return t, err
	}
	if mv != nil {
		t.Title, t.Year, t.RuntimeMin, t.AiredFrom = mv.Title, yearOf(mv.ReleaseDate), int64(mv.Runtime), mv.ReleaseDate
	} else {
		t.Title = fmt.Sprintf("TMDB movie %d", tmdbID)
	}
	t.Words = titleWords(t.Title, t.Year)
	return t, nil
}

func yearOf(date string) int64 {
	if len(date) < 4 {
		return 0
	}
	var y int64
	_, _ = fmt.Sscanf(date[:4], "%d", &y)
	return y
}

// ShowEpisodes is a TMDB show's whole episode list, specials first.
type ShowEpisodes struct {
	TMDBID  int64
	Title   string
	Year    int64
	Seasons []*tmdb.Season
}

// TMDBShowEpisodes reads a TMDB show's seasons and episodes.
func (s *Service) TMDBShowEpisodes(ctx context.Context, tmdbID int) (ShowEpisodes, error) {
	tv, seasons, err := s.o.Matcher.ShowEpisodes(ctx, tmdbID)
	if err != nil {
		if isTMDBMiss(err) {
			return ShowEpisodes{}, ErrNotFound
		}
		return ShowEpisodes{}, err
	}
	return ShowEpisodes{TMDBID: int64(tv.ID), Title: tv.Name, Year: yearOf(tv.FirstAirDate), Seasons: seasons}, nil
}
