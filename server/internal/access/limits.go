// Package access decides what each person can watch. An admin sets a
// person's limits in four parts: the folders they can watch from and the
// highest quality decide which files exist for them; the ratings they can
// watch and titles allowed or hidden by name decide which titles. A title
// outside someone's limits is absent for them everywhere, as if it were not
// on the server, so every route asks here rather than deciding for itself.
//
// A person without limits, and every admin, gets a nil *Viewer, whose
// methods answer yes at no cost.
package access

import (
	"path/filepath"
	"slices"
	"strings"

	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/sorting"
)

// Qualities are the highest qualities a person can be limited to, lowest
// first, in the words every app shows a title's best file in.
var Qualities = []string{"SD", "720p", "1080p", "4K"}

// QualityOf names a file's quality from its height, as titles are labelled
// everywhere else. A file with no height (not probed, or no video) is ""
// and counts as within every limit.
func QualityOf(height int64) string {
	switch {
	case height >= 2000:
		return "4K"
	case height >= 1000:
		return "1080p"
	case height >= 700:
		return "720p"
	case height > 0:
		return "SD"
	}
	return ""
}

func qualityRank(q string) int { return slices.Index(Qualities, q) + 1 }

// MaxHeight is the tallest picture a quality allows, for capping a play:
// 2160 for 4K, 1080, 720 and 480 for SD. 0 is no limit.
func MaxHeight(q string) int {
	switch q {
	case "4K":
		return 2160
	case "1080p":
		return 1080
	case "720p":
		return 720
	case "SD":
		return 480
	}
	return 0
}

// Rating bands. Each includes the ones before it, and each names its
// ratings, so nothing is hidden behind a name.
const (
	BandNone       = ""
	BandLittleKids = "littleKids"
	BandOlderKids  = "olderKids"
	BandTeens      = "teens"
	BandCustom     = "custom"
)

// Bands are the three bands with a limit, narrowest first.
var Bands = []string{BandLittleKids, BandOlderKids, BandTeens}

// MovieRatings and ShowRatings are TMDB's US certifications in order.
var (
	MovieRatings = []string{"G", "PG", "PG-13", "R", "NC-17"}
	ShowRatings  = []string{"TV-Y", "TV-Y7", "TV-G", "TV-PG", "TV-14", "TV-MA"}
)

// BandRatings are the ratings a band allows: movies', then shows'. Nil for
// no limit or an unknown band.
func BandRatings(band string) (movies, shows []string) {
	switch band {
	case BandLittleKids:
		return []string{"G"}, []string{"TV-Y", "TV-G"}
	case BandOlderKids:
		return []string{"G", "PG"}, []string{"TV-Y", "TV-Y7", "TV-G", "TV-PG"}
	case BandTeens:
		return []string{"G", "PG", "PG-13"}, []string{"TV-Y", "TV-Y7", "TV-G", "TV-PG", "TV-14"}
	}
	return nil, nil
}

// UpTo is every rating of the system up to and including highest, for
// choosing ratings by hand ("Choose ratings myself"): nil when highest is
// not one of them.
func UpTo(system []string, highest string) []string {
	i := slices.Index(system, highest)
	if i < 0 {
		return nil
	}
	return slices.Clone(system[:i+1])
}

// knownRating reports whether r is a certification the bands know. Any
// other ("NR", "Unrated", another country's) counts as no rating.
func knownRating(r string) bool {
	return slices.Contains(MovieRatings, r) || slices.Contains(ShowRatings, r)
}

// Rating is a title's rating as limits read it: "" for none, not looked up
// yet, or one the bands don't know.
func Rating(r *string) string {
	if r == nil {
		return ""
	}
	v := strings.TrimSpace(*r)
	if !knownRating(v) {
		return ""
	}
	return v
}

// Kinds of title a name rule holds.
const (
	KindMovie = "movie"
	KindShow  = "show"
)

// TitleRule allows or hides one title by name, held by its TMDB id.
type TitleRule struct {
	Kind   string
	TMDBID int64
	Allow  bool
}

// Limits are one person's limits. The zero value limits nothing.
type Limits struct {
	// AllFolders: every folder, now and later. Otherwise Folders holds the
	// folders decided on (true is ticked); one missing is undecided and
	// counts as not ticked.
	AllFolders bool
	Folders    map[int64]bool
	// MaxQuality is one of Qualities, or "" for none. ConvertAbove offers
	// files above it, converted down as they play, rather than leaving
	// them out.
	MaxQuality   string
	ConvertAbove bool
	// RatingBand is the band chosen; MovieRatings and ShowRatings hold the
	// ratings allowed (nil: no limit).
	RatingBand   string
	MovieRatings []string
	ShowRatings  []string
	// HideUnrated hides titles with no rating, unmatched files and
	// recordings; off, they are shown.
	HideUnrated bool
	// LiveTV is whether the person can watch Live TV, beside the
	// household's switch.
	LiveTV bool
	Titles []TitleRule

	Version int64
	SavedBy *int64
	SavedAt string
}

// Unlimited is a fresh set of limits that limits nothing: every folder,
// any quality and rating, Live TV on.
func Unlimited() *Limits {
	return &Limits{AllFolders: true, LiveTV: true}
}

// rule returns the name rule for a title, if there is one.
func (l *Limits) rule(kind string, tmdbID int64) (TitleRule, bool) {
	if tmdbID == 0 {
		return TitleRule{}, false
	}
	for _, r := range l.Titles {
		if r.Kind == kind && r.TMDBID == tmdbID {
			return r, true
		}
	}
	return TitleRule{}, false
}

// ratingAllows says whether a title with this rating is within the
// ratings, before any name rule. The rating's own system decides which
// list it is checked against, so a film TMDB rates TV-PG is read as TV.
func (l *Limits) ratingAllows(rating string) bool {
	if rating == "" {
		return !l.HideUnrated
	}
	allowed := l.MovieRatings
	if slices.Contains(ShowRatings, rating) {
		allowed = l.ShowRatings
	}
	if allowed == nil {
		return true
	}
	return slices.Contains(allowed, rating)
}

// titleAllows says whether a title that has a file within the limits can
// be watched: hidden by name, no; allowed by name, yes; otherwise its
// rating decides.
func (l *Limits) titleAllows(kind string, tmdbID int64, rating string) bool {
	if r, ok := l.rule(kind, tmdbID); ok {
		return r.Allow
	}
	return l.ratingAllows(rating)
}

// folderAllows says whether a folder's files are within the limits.
func (l *Limits) folderAllows(id int64) bool {
	return l.AllFolders || l.Folders[id]
}

// qualityAllows says whether a file of quality q is offered.
func (l *Limits) qualityAllows(q string) bool {
	if l.MaxQuality == "" || q == "" || l.ConvertAbove {
		return true
	}
	return qualityRank(q) <= qualityRank(l.MaxQuality)
}

// Limited reports whether the limits limit anything.
func (l *Limits) Limited() bool {
	return l != nil && (!l.AllFolders || l.MaxQuality != "" || l.MovieRatings != nil || l.ShowRatings != nil ||
		l.HideUnrated || !l.LiveTV || len(l.Titles) > 0)
}

// Under reports whether path is dir or below it. On Windows either
// separator counts, so a folder typed as D:/Media holds the scanner's
// D:\Media\film.mkv: a limit that missed it would hide the whole folder.
func Under(dir, path string) bool {
	if _, ok := library.Below(dir, path); ok {
		return true
	}
	if filepath.Separator == '/' {
		return false
	}
	dir, path = filepath.ToSlash(dir), filepath.ToSlash(path)
	if path == dir {
		return true
	}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	return len(path) > len(prefix) && strings.HasPrefix(path, prefix)
}

// Folder is a library folder as limits read it.
type Folder struct {
	ID        int64
	LibraryID int64
	Path      string
}

// File is a file that plays, as limits read it.
type File struct {
	ID        int64
	Path      string
	Height    int64
	MovieID   int64
	EpisodeID int64
	ShowID    int64
}

// Title is a movie or a show as limits read it.
type Title struct {
	Kind   string
	ID     int64
	TMDBID int64
	Name   string
	Year   int64
	Poster string
	Rating string
}

// Library is what limits are decided against: its folders, its files and
// its titles.
type Library struct {
	Folders []Folder
	Files   []File
	Movies  map[int64]Title
	Shows   map[int64]Title
	// folderOf is each file's folder id (0 for none), filled by index.
	folderOf map[int64]int64
}

// index finds each file's folder once.
func (lib *Library) index() {
	if lib.folderOf != nil {
		return
	}
	lib.folderOf = make(map[int64]int64, len(lib.Files))
	for _, f := range lib.Files {
		lib.folderOf[f.ID] = lib.FolderOf(f.Path)
	}
}

// FolderOf is the id of the folder that holds path, 0 for none. Folders
// don't overlap, but the deepest wins should two ever do.
func (lib *Library) FolderOf(path string) int64 {
	var best int64
	bestLen := -1
	for _, fo := range lib.Folders {
		if Under(fo.Path, path) && len(fo.Path) > bestLen {
			best, bestLen = fo.ID, len(fo.Path)
		}
	}
	return best
}

// Counts are how many movies and shows (and their episodes) are watchable.
type Counts struct {
	Movies   int
	Shows    int
	Episodes int
}

// Decision is what a person with some limits can see, with the counts left
// after each part, in the order the parts apply.
type Decision struct {
	Movies   map[int64]struct{}
	Shows    map[int64]struct{}
	Episodes map[int64]struct{}

	// The whole library, then what is left after the folders, after the
	// quality, after the rating and after the names (the final count).
	All, AfterFolders, AfterQuality, AfterRating, Final Counts
	// QualityOnly are the movies and episodes that exist only above the
	// quality, within the folders: hidden unless converted.
	QualityOnly Counts
	// Unrated are the titles with no rating within the folders and quality.
	Unrated Counts
}

// stage counts the titles whose files pass a file test and whose title
// passes a title test.
func stage(lib *Library, fileOK func(File) bool, titleOK func(kind string, t Title) bool) (Counts, map[int64]struct{}, map[int64]struct{}, map[int64]struct{}) {
	movies := map[int64]struct{}{}
	shows := map[int64]struct{}{}
	episodes := map[int64]struct{}{}
	for _, f := range lib.Files {
		if !fileOK(f) {
			continue
		}
		switch {
		case f.MovieID != 0:
			t, ok := lib.Movies[f.MovieID]
			if ok && titleOK(KindMovie, t) {
				movies[f.MovieID] = struct{}{}
			}
		case f.EpisodeID != 0:
			t, ok := lib.Shows[f.ShowID]
			if ok && titleOK(KindShow, t) {
				episodes[f.EpisodeID] = struct{}{}
				shows[f.ShowID] = struct{}{}
			}
		}
	}
	return Counts{Movies: len(movies), Shows: len(shows), Episodes: len(episodes)}, movies, shows, episodes
}

// Decide works out what a person with limits l can see in lib.
func Decide(lib *Library, l *Limits) *Decision {
	lib.index()
	everyFile := func(File) bool { return true }
	inFolders := func(f File) bool { return l.folderAllows(lib.folderOf[f.ID]) }
	inQuality := func(f File) bool { return inFolders(f) && l.qualityAllows(QualityOf(f.Height)) }
	strict := *l
	strict.ConvertAbove = false
	belowQuality := func(f File) bool { return inFolders(f) && strict.qualityAllows(QualityOf(f.Height)) }
	everyTitle := func(string, Title) bool { return true }
	byRating := func(_ string, t Title) bool { return l.ratingAllows(t.Rating) }
	byName := func(kind string, t Title) bool { return l.titleAllows(kind, t.TMDBID, t.Rating) }
	unrated := func(_ string, t Title) bool { return t.Rating == "" }

	d := &Decision{}
	d.All, _, _, _ = stage(lib, everyFile, everyTitle)
	d.AfterFolders, _, _, _ = stage(lib, inFolders, everyTitle)
	d.AfterQuality, _, _, _ = stage(lib, inQuality, everyTitle)
	d.AfterRating, _, _, _ = stage(lib, inQuality, byRating)
	d.Final, d.Movies, d.Shows, d.Episodes = stage(lib, inQuality, byName)
	d.Unrated, _, _, _ = stage(lib, inQuality, unrated)
	// What exists in the folders but only above the quality.
	_, fm, _, fe := stage(lib, inFolders, everyTitle)
	_, bm, _, be := stage(lib, belowQuality, everyTitle)
	for id := range fm {
		if _, ok := bm[id]; !ok {
			d.QualityOnly.Movies++
		}
	}
	for id := range fe {
		if _, ok := be[id]; !ok {
			d.QualityOnly.Episodes++
		}
	}
	return d
}

// BandCounts counts, for each band and no limit, what a person with l's
// folders and quality could see with that band (names and the no-rating
// switch as in l).
func BandCounts(lib *Library, l *Limits) map[string]Counts {
	out := map[string]Counts{}
	for _, band := range append(slices.Clone(Bands), BandNone) {
		try := *l
		try.RatingBand = band
		try.MovieRatings, try.ShowRatings = BandRatings(band)
		out[band] = Decide(lib, &try).Final
	}
	return out
}

// QualityCounts counts, for each quality and no limit, what a person with
// l's folders could see at that quality, before any rating.
func QualityCounts(lib *Library, l *Limits) map[string]Counts {
	out := map[string]Counts{}
	for _, q := range append(slices.Clone(Qualities), "") {
		try := *l
		try.MaxQuality = q
		out[q] = Decide(lib, &try).AfterQuality
	}
	return out
}

// FolderCounts counts each folder's files, movies and shows.
func FolderCounts(lib *Library) map[int64]FolderCount {
	lib.index()
	out := map[int64]FolderCount{}
	movies := map[int64]map[int64]struct{}{}
	shows := map[int64]map[int64]struct{}{}
	for _, f := range lib.Files {
		id := lib.folderOf[f.ID]
		c := out[id]
		c.Files++
		out[id] = c
		if f.MovieID != 0 {
			if movies[id] == nil {
				movies[id] = map[int64]struct{}{}
			}
			movies[id][f.MovieID] = struct{}{}
		}
		if f.ShowID != 0 {
			if shows[id] == nil {
				shows[id] = map[int64]struct{}{}
			}
			shows[id][f.ShowID] = struct{}{}
		}
	}
	for id, c := range out {
		c.Movies, c.Shows = len(movies[id]), len(shows[id])
		out[id] = c
	}
	return out
}

// FolderCount is what one folder holds.
type FolderCount struct {
	Files  int
	Movies int
	Shows  int
}

// Reasons a person can or can't watch a title, for an admin's "Who can
// watch this".
const (
	ReasonAdmin      = "admin"         // an admin: everything
	ReasonNoLimits   = "noLimits"      // no limits: everything
	ReasonWithin     = "withinLimits"  // within their folders, quality and rating
	ReasonAllowed    = "allowedByName" // allowed by name
	ReasonHidden     = "hiddenByName"  // hidden by name
	ReasonRating     = "rating"        // its rating is above theirs
	ReasonUnrated    = "unrated"       // it has no rating and they hide those
	ReasonFolders    = "folders"       // none of its files is in their folders
	ReasonQuality    = "quality"       // its files in their folders are all above their quality
	ReasonNotLibrary = "notInLibrary"  // it has no file at all
)

// Explain says whether a person with limits l can watch a movie or show,
// and why.
func Explain(lib *Library, l *Limits, kind string, id int64) (bool, string) {
	lib.index()
	var t Title
	var ok bool
	if kind == KindMovie {
		t, ok = lib.Movies[id]
	} else {
		t, ok = lib.Shows[id]
	}
	if !ok {
		return false, ReasonNotLibrary
	}
	has, inFolders, inQuality := false, false, false
	for _, f := range lib.Files {
		if (kind == KindMovie && f.MovieID != id) || (kind == KindShow && f.ShowID != id) {
			continue
		}
		has = true
		if l.folderAllows(lib.folderOf[f.ID]) {
			inFolders = true
			if l.qualityAllows(QualityOf(f.Height)) {
				inQuality = true
			}
		}
	}
	switch {
	case !has:
		return false, ReasonNotLibrary
	case !inFolders:
		return false, ReasonFolders
	case !inQuality:
		return false, ReasonQuality
	}
	if r, ok := l.rule(kind, t.TMDBID); ok {
		if r.Allow {
			return true, ReasonAllowed
		}
		return false, ReasonHidden
	}
	if l.ratingAllows(t.Rating) {
		return true, ReasonWithin
	}
	if t.Rating == "" {
		return false, ReasonUnrated
	}
	return false, ReasonRating
}

// Preview is the viewer limits l would make, without saving anything: for
// counting what a save would stop, and for seeing as a person.
func Preview(userID int64, l *Limits, lib *Library) *Viewer {
	return newViewer(userID, l, lib, Decide(lib, l))
}

// Hidden lists the movies and shows within the folders and quality that the
// rating or a name hides, and the unrated ones shown, for the admin's lists
// at the line, in name order: sortAs is what a title sorts as by name, its
// kind, ID and name given (its sort title, or the name under the Leave out
// The, A and An switch).
func Hidden(lib *Library, l *Limits, sortAs func(kind string, id int64, name string) string) (byRating, unratedShown []Title) {
	lib.index()
	inQuality := func(f File) bool { return l.folderAllows(lib.folderOf[f.ID]) && l.qualityAllows(QualityOf(f.Height)) }
	_, movies, shows, _ := stage(lib, inQuality, func(string, Title) bool { return true })
	add := func(kind string, t Title) {
		if _, named := l.rule(kind, t.TMDBID); named {
			return
		}
		switch {
		case !l.ratingAllows(t.Rating) && t.Rating != "":
			byRating = append(byRating, t)
		case t.Rating == "" && !l.HideUnrated:
			unratedShown = append(unratedShown, t)
		}
	}
	for id := range movies {
		add(KindMovie, lib.Movies[id])
	}
	for id := range shows {
		add(KindShow, lib.Shows[id])
	}
	sortTitles(byRating, sortAs)
	sortTitles(unratedShown, sortAs)
	return byRating, unratedShown
}

// sortTitles puts titles in name order, as the library sorts them, then
// year.
func sortTitles(ts []Title, sortAs func(kind string, id int64, name string) string) {
	slices.SortFunc(ts, func(a, b Title) int {
		if c := strings.Compare(sorting.Key(sortAs(a.Kind, a.ID, a.Name)), sorting.Key(sortAs(b.Kind, b.ID, b.Name))); c != 0 {
			return c
		}
		return int(a.Year - b.Year)
	})
}
