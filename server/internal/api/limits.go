package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/scanner"
)

// viewAsHeader lets an admin read the server as one person sees it ("See
// as"): their limits apply, nothing personal to them is shown, and only
// reads go through.
const viewAsHeader = "X-View-As"

// viewerMiddleware puts the request's viewer on its context: what the
// signed-in person can see, or, for an admin's read with X-View-As, what
// that person can.
func viewerMiddleware(deps Deps) func(http.Handler) http.Handler {
	refuse := func(w http.ResponseWriter, status int, detail string) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"title": http.StatusText(status), "status": status, "detail": detail})
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := auth.UserFrom(r.Context())
			if !ok || deps.Access == nil {
				next.ServeHTTP(w, r)
				return
			}
			ctx := r.Context()
			id, admin := u.ID, u.IsAdmin
			if as := r.Header.Get(viewAsHeader); as != "" {
				target, err := strconv.ParseInt(as, 10, 64)
				switch {
				case err != nil || target <= 0:
					refuse(w, http.StatusBadRequest, "X-View-As names a person by their id")
					return
				case !effectiveAdmin(ctx, u):
					refuse(w, http.StatusForbidden, "only an admin can see the server as someone else")
					return
				case r.Method != http.MethodGet && r.Method != http.MethodHead:
					refuse(w, http.StatusForbidden, "seeing the server as someone else is read-only")
					return
				}
				person, err := deps.Queries.GetUser(ctx, target)
				if err != nil {
					refuse(w, http.StatusNotFound, "user not found")
					return
				}
				id, admin = person.ID, person.IsAdmin == 1
				ctx = access.SeeingAs(ctx, person.ID)
			}
			v, err := deps.Access.For(ctx, id, admin)
			if err != nil {
				deps.Log.Error("limits: reading what a person can see failed", "user", id, "err", err)
				refuse(w, http.StatusInternalServerError, "")
				return
			}
			next.ServeHTTP(w, r.WithContext(access.WithViewer(ctx, v)))
		})
	}
}

// UserLimits are one person's limits, as an admin reads, checks and saves
// them. Every part left out limits nothing.
type UserLimits struct {
	AllFolders bool    `json:"allFolders" doc:"Every folder, now and later. False: only the folders in folderIds, and a folder added later starts kept back."`
	FolderIDs  []int64 `json:"folderIds,omitempty" required:"false" nullable:"false" doc:"The folders checked (library folder ids), when allFolders is false."`
	// UndecidedFolderIDs round-trips the folders an admin hasn't decided
	// on yet, so saving one part of someone's limits doesn't decide new
	// folders behind the admin's back.
	UndecidedFolderIDs []int64 `json:"undecidedFolderIds,omitempty" required:"false" nullable:"false" doc:"When allFolders is false. Replies: the folders added since the person's folders were chosen, kept back until an admin decides. Saving: the folders to leave undecided (send back what you read); every other folder not in folderIds is saved as unchecked."`
	MaxQuality         string  `json:"maxQuality,omitempty" required:"false" doc:"The highest quality the person can play: SD, 720p, 1080p or 4K. Absent: any."`
	// ConvertAbove makes titles that exist only above the quality play
	// converted down, rather than be hidden.
	ConvertAbove bool   `json:"convertAbove,omitempty" required:"false" doc:"Offer files above maxQuality, converted down as they play. Absent: they are left out, and a title only above it is hidden."`
	RatingBand   string `json:"ratingBand,omitempty" required:"false" doc:"littleKids (G, TV-Y, TV-G), olderKids (adds PG, TV-Y7, TV-PG), teens (adds PG-13, TV-14) or custom. Absent: no rating limit."`
	// HighestMovieRating and HighestShowRating are custom's two choices.
	HighestMovieRating string `json:"highestMovieRating,omitempty" required:"false" doc:"custom only: the highest US movie rating allowed (G, PG, PG-13, R, NC-17). Absent: no limit on movies."`
	HighestShowRating  string `json:"highestShowRating,omitempty" required:"false" doc:"custom only: the highest US TV rating allowed (TV-Y, TV-Y7, TV-G, TV-PG, TV-14, TV-MA). Absent: no limit on shows."`
	// MovieRatings and ShowRatings are filled in on replies.
	MovieRatings []string     `json:"movieRatings,omitempty" required:"false" doc:"Replies: the movie ratings allowed. Absent: no limit on movies."`
	ShowRatings  []string     `json:"showRatings,omitempty" required:"false" doc:"Replies: the TV ratings allowed. Absent: no limit on shows."`
	HideUnrated  bool         `json:"hideUnrated,omitempty" required:"false" doc:"Hide titles with no US rating, unmatched files and recordings. Absent: they are shown."`
	LiveTV       *bool        `json:"liveTv,omitempty" required:"false" doc:"Whether the person can watch Live TV, beside the household's switch. Absent when saving keeps it on."`
	Titles       []LimitTitle `json:"titles" nullable:"false" doc:"Titles allowed or hidden by name; they win over the rating, never over the folders or quality."`
	Version      int64        `json:"version,omitempty" required:"false" doc:"Replies: the limits' version. Saving: the version you opened, absent or 0 when the person had none; a save from an older one is refused (limits-changed)."`
	SavedAt      string       `json:"savedAt,omitempty" required:"false" doc:"Replies: when they were last saved."`
	SavedBy      string       `json:"savedBy,omitempty" required:"false" doc:"Replies: the admin who last saved them."`
}

// LimitTitle is a title allowed or hidden by name.
type LimitTitle struct {
	Type   string `json:"type" enum:"movie,show"`
	TmdbID int64  `json:"tmdbId" minimum:"1"`
	Allow  bool   `json:"allow" doc:"True allows the title whatever its rating; false hides it."`
	// The rest is filled in on replies, from the library.
	ID         int64  `json:"id,omitempty" required:"false" doc:"Replies: the title's id here, absent when the library no longer has it."`
	Title      string `json:"title,omitempty" required:"false"`
	Year       int64  `json:"year,omitempty" required:"false"`
	PosterPath string `json:"posterPath,omitempty" required:"false"`
	Rating     string `json:"rating,omitempty" required:"false"`
	// NoFiles marks a title allowed by name that stays absent, because
	// none of its files is within the person's folders and quality.
	NoFiles bool `json:"noFiles,omitempty" required:"false" doc:"Replies: allowed by name, but none of its files is within the folders and quality, so it stays absent."`
}

// LimitCounts count titles.
type LimitCounts struct {
	Movies   int `json:"movies"`
	Shows    int `json:"shows"`
	Episodes int `json:"episodes"`
}

func limitCounts(c access.Counts) LimitCounts {
	return LimitCounts{Movies: c.Movies, Shows: c.Shows, Episodes: c.Episodes}
}

// LimitFolder is a library folder as the folder step shows it.
type LimitFolder struct {
	ID          int64  `json:"id"`
	LibraryID   int64  `json:"libraryId"`
	LibraryName string `json:"libraryName"`
	LibraryType string `json:"libraryType" doc:"movie or tv"`
	Path        string `json:"path"`
	Files       int    `json:"files"`
	Movies      int    `json:"movies"`
	Shows       int    `json:"shows"`
	Allowed     bool   `json:"allowed" doc:"The person can watch from it."`
	Undecided   bool   `json:"undecided,omitempty" required:"false" doc:"Added since the person's folders were chosen: kept back until an admin decides."`
}

// UserLimitsState is a person's limits and what they mean.
type UserLimitsState struct {
	UserID           int64         `json:"userId"`
	Limits           *UserLimits   `json:"limits,omitempty" required:"false" doc:"Absent: the person has no limits."`
	Folders          []LimitFolder `json:"folders" nullable:"false" doc:"Every library folder, with whether the person can watch from it."`
	UndecidedFolders int           `json:"undecidedFolders" doc:"Folders added since the person's folders were chosen."`
	Visible          LimitCounts   `json:"visible" doc:"What the person can see now."`
	Library          LimitCounts   `json:"library" doc:"The whole library."`
}

type UserLimitsStateOutput struct{ Body UserLimitsState }

// LimitBand is what one rating band would leave.
type LimitBand struct {
	Band         string      `json:"band" doc:"littleKids, olderKids, teens, or none for no rating limit."`
	MovieRatings []string    `json:"movieRatings" nullable:"false"`
	ShowRatings  []string    `json:"showRatings" nullable:"false"`
	Counts       LimitCounts `json:"counts"`
}

// LimitQuality is what one highest quality would leave.
type LimitQuality struct {
	Quality string      `json:"quality" doc:"SD, 720p, 1080p, 4K, or any for no limit."`
	Counts  LimitCounts `json:"counts"`
}

// LimitTitleRef names a title in the check's lists.
type LimitTitleRef struct {
	Type       string `json:"type" enum:"movie,show"`
	ID         int64  `json:"id"`
	TmdbID     int64  `json:"tmdbId"`
	Title      string `json:"title"`
	Year       int64  `json:"year,omitempty" required:"false"`
	PosterPath string `json:"posterPath,omitempty" required:"false"`
	Rating     string `json:"rating,omitempty" required:"false"`
}

// LimitStops is what saving would stop for the person now.
type LimitStops struct {
	Plays            int `json:"plays" doc:"Plays of titles that would be hidden, which stop on save."`
	Downloads        int `json:"downloads" doc:"Downloads of titles that would be hidden, removed from the device at its next sync."`
	ContinueWatching int `json:"continueWatching" doc:"Titles that would leave Continue watching, their place kept."`
}

// LimitProblem is something wrong with limits that aren't saved yet.
type LimitProblem struct {
	Code    string `json:"code" doc:"noFolders (folders chosen, none checked), folderGone (a checked folder no longer exists), titleGone (a title by name is no longer in the library), nothingVisible (the person would see nothing). A plain string: show message for codes you don't know."`
	Message string `json:"message"`
}

// LimitsCheck is a dry run of limits that aren't saved.
type LimitsCheck struct {
	Library      LimitCounts `json:"library" doc:"The whole library."`
	AfterFolders LimitCounts `json:"afterFolders" doc:"Left after the folders."`
	AfterQuality LimitCounts `json:"afterQuality" doc:"Left after the folders and the quality."`
	AfterRating  LimitCounts `json:"afterRating" doc:"Left after the rating too, before names."`
	Visible      LimitCounts `json:"visible" doc:"What the person would see: after names too."`
	// QualityOnly counts movies and episodes that exist only above the
	// quality within the folders.
	QualityOnly    LimitCounts     `json:"qualityOnly" doc:"Movies and episodes in the folders that exist only above the quality: hidden unless converted."`
	Unrated        LimitCounts     `json:"unrated" doc:"Titles with no rating within the folders and quality."`
	Bands          []LimitBand     `json:"bands" nullable:"false" doc:"What each rating band would leave, with these folders, quality and names."`
	Qualities      []LimitQuality  `json:"qualities" nullable:"false" doc:"What each highest quality would leave with these folders, before the rating."`
	Folders        []LimitFolder   `json:"folders" nullable:"false"`
	Titles         []LimitTitle    `json:"titles" nullable:"false" doc:"The titles by name, filled in from the library."`
	HiddenByRating []LimitTitleRef `json:"hiddenByRating" nullable:"false" doc:"Titles within the folders and quality that the rating hides, by name; at most 60."`
	UnratedShown   []LimitTitleRef `json:"unratedShown" nullable:"false" doc:"Titles with no rating that would be shown; at most 60."`
	Stops          LimitStops      `json:"stops"`
	Problems       []LimitProblem  `json:"problems" nullable:"false"`
}

type LimitsCheckOutput struct{ Body LimitsCheck }

type UserLimitsInput struct {
	ID   int64 `path:"id"`
	Body UserLimits
}

type UserLimitTitleInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Type   string `json:"type" enum:"movie,show"`
		TmdbID int64  `json:"tmdbId" minimum:"1"`
		Rule   string `json:"rule" enum:"allow,hide,clear" doc:"allow shows the title whatever its rating; hide hides it; clear goes back to the rating."`
	}
}

// UserLimitTitlesInput allows, hides or clears several titles for a
// person at once.
type UserLimitTitlesInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Titles []UserLimitTitle `json:"titles" nullable:"false" doc:"Each title once; a title named again takes the last rule given."`
	}
}

// UserLimitTitle is one title's rule, as setUserLimitTitle takes it.
type UserLimitTitle struct {
	Type   string `json:"type" enum:"movie,show"`
	TmdbID int64  `json:"tmdbId" minimum:"1"`
	Rule   string `json:"rule" enum:"allow,hide,clear" doc:"allow shows the title whatever its rating; hide hides it; clear goes back to the rating."`
}

// LimitSummary is a person's limits in a line, for the Users list.
type LimitSummary struct {
	Movies           int    `json:"movies" doc:"Movies they can see."`
	Shows            int    `json:"shows" doc:"Shows they can see."`
	AllFolders       bool   `json:"allFolders"`
	Folders          int    `json:"folders" doc:"Folders they can watch from."`
	UndecidedFolders int    `json:"undecidedFolders,omitempty" required:"false"`
	MaxQuality       string `json:"maxQuality,omitempty" required:"false"`
	RatingBand       string `json:"ratingBand,omitempty" required:"false"`
	HideUnrated      bool   `json:"hideUnrated,omitempty" required:"false"`
	Titles           int    `json:"titles,omitempty" required:"false" doc:"Titles allowed or hidden by name."`
	LiveTV           bool   `json:"liveTv"`
}

// TitleViewer is whether one person can watch a title.
type TitleViewer struct {
	UserID   int64  `json:"userId"`
	Name     string `json:"name"`
	IsAdmin  bool   `json:"isAdmin"`
	CanWatch bool   `json:"canWatch"`
	Reason   string `json:"reason" doc:"admin, noLimits, withinLimits, allowedByName, hiddenByName, rating (above theirs), unrated (they hide titles with none), folders (no file in their folders), quality (only above their quality), notInLibrary. A plain string."`
	Rule     string `json:"rule,omitempty" required:"false" enum:"allow,hide" doc:"The title is allowed or hidden for them by name."`
}

type TitleViewersOutput struct {
	Body struct {
		Items []TitleViewer `json:"items" nullable:"false"`
	}
}

type TitleIDInput struct {
	ID int64 `path:"id"`
}

// toLimits reads limits as an admin sent them. With chosen folders, every
// folder on the server (folders) is decided: ticked when in folderIds,
// unticked otherwise, except those the admin left undecided.
func toLimits(in UserLimits, folders []int64) (*access.Limits, error) {
	l := &access.Limits{AllFolders: in.AllFolders, Folders: map[int64]bool{}, MaxQuality: in.MaxQuality, ConvertAbove: in.ConvertAbove,
		RatingBand: in.RatingBand, HideUnrated: in.HideUnrated, LiveTV: in.LiveTV == nil || *in.LiveTV}
	if !l.AllFolders {
		for _, id := range folders {
			if !slices.Contains(in.UndecidedFolderIDs, id) {
				l.Folders[id] = false
			}
		}
		for _, id := range in.FolderIDs {
			l.Folders[id] = true
		}
	}
	if l.MaxQuality != "" && !slices.Contains(access.Qualities, l.MaxQuality) {
		return nil, huma.Error422UnprocessableEntity("maxQuality is SD, 720p, 1080p or 4K")
	}
	if !l.ConvertAbove || l.MaxQuality == "" {
		l.ConvertAbove = false
	}
	switch in.RatingBand {
	case access.BandNone, access.BandLittleKids, access.BandOlderKids, access.BandTeens:
	case access.BandCustom:
		if in.HighestMovieRating != "" {
			if l.MovieRatings = access.UpTo(access.MovieRatings, in.HighestMovieRating); l.MovieRatings == nil {
				return nil, huma.Error422UnprocessableEntity("highestMovieRating is one of G, PG, PG-13, R, NC-17")
			}
		}
		if in.HighestShowRating != "" {
			if l.ShowRatings = access.UpTo(access.ShowRatings, in.HighestShowRating); l.ShowRatings == nil {
				return nil, huma.Error422UnprocessableEntity("highestShowRating is one of TV-Y, TV-Y7, TV-G, TV-PG, TV-14, TV-MA")
			}
		}
	default:
		return nil, huma.Error422UnprocessableEntity("ratingBand is littleKids, olderKids, teens or custom")
	}
	if l.RatingBand != access.BandCustom {
		l.MovieRatings, l.ShowRatings = access.BandRatings(l.RatingBand)
	}
	for _, t := range in.Titles {
		l.Titles = append(l.Titles, access.TitleRule{Kind: t.Type, TMDBID: t.TmdbID, Allow: t.Allow})
	}
	return l, nil
}

// folderIDs are every library folder's id.
func folderIDs(ctx context.Context, deps Deps) ([]int64, error) {
	folders, err := deps.Queries.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(folders))
	for _, f := range folders {
		ids = append(ids, f.ID)
	}
	return ids, nil
}

// foldersExist refuses limits that tick a folder the server no longer has.
func foldersExist(ctx context.Context, deps Deps, l *access.Limits) error {
	ids, err := folderIDs(ctx, deps)
	if err != nil {
		return err
	}
	for id, ticked := range l.Folders {
		if ticked && !slices.Contains(ids, id) {
			return huma.Error422UnprocessableEntity("a folder checked here is no longer on the server: open the folders again")
		}
	}
	return nil
}

// readLimits reads limits as an admin sent them, against the folders the
// server has now.
func readLimits(ctx context.Context, deps Deps, in UserLimits) (*access.Limits, error) {
	ids, err := folderIDs(ctx, deps)
	if err != nil {
		return nil, err
	}
	return toLimits(in, ids)
}

// fromLimits writes limits for a reply, naming their titles from lib.
func fromLimits(ctx context.Context, deps Deps, l *access.Limits, lib *access.Library) *UserLimits {
	live := l.LiveTV
	out := &UserLimits{AllFolders: l.AllFolders, FolderIDs: []int64{}, MaxQuality: l.MaxQuality, ConvertAbove: l.ConvertAbove,
		RatingBand: l.RatingBand, MovieRatings: l.MovieRatings, ShowRatings: l.ShowRatings, HideUnrated: l.HideUnrated,
		LiveTV: &live, Titles: limitTitles(lib, l), Version: l.Version, SavedAt: l.SavedAt}
	if !l.AllFolders {
		for id, ok := range l.Folders {
			if ok {
				out.FolderIDs = append(out.FolderIDs, id)
			}
		}
		slices.Sort(out.FolderIDs)
		for _, fo := range lib.Folders {
			if _, decided := l.Folders[fo.ID]; !decided {
				out.UndecidedFolderIDs = append(out.UndecidedFolderIDs, fo.ID)
			}
		}
	}
	if l.RatingBand == access.BandCustom {
		if n := len(l.MovieRatings); n > 0 {
			out.HighestMovieRating = l.MovieRatings[n-1]
		}
		if n := len(l.ShowRatings); n > 0 {
			out.HighestShowRating = l.ShowRatings[n-1]
		}
	}
	if l.SavedBy != nil {
		if u, err := deps.Queries.GetUser(ctx, *l.SavedBy); err == nil {
			out.SavedBy = u.Name
		}
	}
	return out
}

// limitTitles fills in the titles by name from the library.
func limitTitles(lib *access.Library, l *access.Limits) []LimitTitle {
	byTMDB := map[string]access.Title{}
	for _, t := range lib.Movies {
		byTMDB[access.KindMovie+strconv.FormatInt(t.TMDBID, 10)] = t
	}
	for _, t := range lib.Shows {
		byTMDB[access.KindShow+strconv.FormatInt(t.TMDBID, 10)] = t
	}
	d := access.Decide(lib, l)
	out := make([]LimitTitle, 0, len(l.Titles))
	for _, r := range l.Titles {
		lt := LimitTitle{Type: r.Kind, TmdbID: r.TMDBID, Allow: r.Allow}
		if t, ok := byTMDB[r.Kind+strconv.FormatInt(r.TMDBID, 10)]; ok {
			lt.ID, lt.Title, lt.Year, lt.PosterPath, lt.Rating = t.ID, t.Name, t.Year, t.Poster, t.Rating
			if r.Allow {
				_, visible := d.Movies[t.ID]
				if r.Kind == access.KindShow {
					_, visible = d.Shows[t.ID]
				}
				lt.NoFiles = !visible
			}
		}
		out = append(out, lt)
	}
	slices.SortFunc(out, func(a, b LimitTitle) int {
		if a.Allow != b.Allow {
			if a.Allow {
				return -1
			}
			return 1
		}
		if a.Title < b.Title {
			return -1
		}
		if a.Title > b.Title {
			return 1
		}
		return 0
	})
	return out
}

// limitFolders lists every folder with its counts and whether l allows it.
func limitFolders(ctx context.Context, deps Deps, lib *access.Library, l *access.Limits) ([]LimitFolder, int, error) {
	libs, err := deps.Queries.ListLibraries(ctx)
	if err != nil {
		return nil, 0, err
	}
	byID := map[int64]db.Library{}
	for _, li := range libs {
		byID[li.ID] = li
	}
	counts := access.FolderCounts(lib)
	out := make([]LimitFolder, 0, len(lib.Folders))
	undecided := 0
	for _, fo := range lib.Folders {
		li := byID[fo.LibraryID]
		c := counts[fo.ID]
		f := LimitFolder{ID: fo.ID, LibraryID: fo.LibraryID, LibraryName: li.Name, LibraryType: li.Type, Path: fo.Path,
			Files: c.Files, Movies: c.Movies, Shows: c.Shows, Allowed: true}
		if l != nil && !l.AllFolders {
			allowed, decided := l.Folders[fo.ID]
			f.Allowed = allowed
			if !decided {
				f.Undecided = true
				undecided++
			}
		}
		out = append(out, f)
	}
	return out, undecided, nil
}

// limitsState reads a person's limits and what they mean.
func limitsState(ctx context.Context, deps Deps, userID int64) (*UserLimitsState, error) {
	l, err := deps.Access.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	lib, err := access.LoadLibrary(ctx, deps.Queries)
	if err != nil {
		return nil, err
	}
	all := access.Decide(lib, access.Unlimited())
	st := &UserLimitsState{UserID: userID, Library: limitCounts(all.Final), Visible: limitCounts(all.Final)}
	st.Folders, st.UndecidedFolders, err = limitFolders(ctx, deps, lib, l)
	if err != nil {
		return nil, err
	}
	if l != nil {
		st.Limits = fromLimits(ctx, deps, l, lib)
		st.Visible = limitCounts(access.Decide(lib, l).Final)
	}
	return st, nil
}

// limitedPerson is the person limits are set on: refused for an admin.
func limitedPerson(ctx context.Context, deps Deps, id int64) (db.User, error) {
	u, err := deps.Queries.GetUser(ctx, id)
	if err != nil {
		return u, notFound(err, "user not found")
	}
	if u.IsAdmin == 1 {
		return u, huma.Error409Conflict("admins can't be limited: an admin manages everything")
	}
	return u, nil
}

func limitsSaveError(err error) error {
	switch {
	case errors.Is(err, access.ErrStale):
		return problem(http.StatusConflict, limitsChangedType, "someone else changed these limits since you opened them: open them again to see what they are now")
	case errors.Is(err, access.ErrAdmin):
		return huma.Error409Conflict("admins can't be limited: an admin manages everything")
	}
	return err
}

func registerLimits(h huma.API, deps Deps) {
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getUserLimits",
		Method:      http.MethodGet,
		Path:        Prefix + "/users/{id}/limits",
		Summary:     "What a person can watch (admin)",
		Description: "Their limits (absent for none), every library folder with whether they can watch from it, and how much of the library they can see.",
		Tags:        []string{"users"},
	}), func(ctx context.Context, in *UserIDInput) (*UserLimitsStateOutput, error) {
		if _, err := deps.Queries.GetUser(ctx, in.ID); err != nil {
			return nil, notFound(err, "user not found")
		}
		st, err := limitsState(ctx, deps, in.ID)
		if err != nil {
			return nil, err
		}
		return &UserLimitsStateOutput{Body: *st}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "checkUserLimits",
		Method:      http.MethodPost,
		Path:        Prefix + "/users/{id}/limits/check",
		Summary:     "Check limits before saving them (admin)",
		Description: "A dry run: what the limits would leave after each part, each band and quality, the titles at the line, what saving would stop, and what is wrong. Changes nothing and never asks for the password. Use id 0 for a person not added yet.",
		Tags:        []string{"users"},
	}), func(ctx context.Context, in *UserLimitsInput) (*LimitsCheckOutput, error) {
		if in.ID != 0 {
			if _, err := limitedPerson(ctx, deps, in.ID); err != nil {
				return nil, err
			}
		}
		l, err := readLimits(ctx, deps, in.Body)
		if err != nil {
			return nil, err
		}
		out, err := checkLimits(ctx, deps, in.ID, l)
		if err != nil {
			return nil, err
		}
		return &LimitsCheckOutput{Body: *out}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "saveUserLimits",
		Method:      http.MethodPut,
		Path:        Prefix + "/users/{id}/limits",
		Summary:     "Set what a person can watch (admin)",
		Description: "Replaces the person's limits. Applies at once on every device: plays of titles now hidden stop, their downloads are removed at the device's next sync, and they leave Continue watching with their place kept. Send the version you opened; a save from an older one is refused (limits-changed). Away from trusted networks requires HTTPS and password confirmation.",
		Tags:        []string{"users"},
	}), func(ctx context.Context, in *UserLimitsInput) (*UserLimitsStateOutput, error) {
		if err := requireConfirmed(ctx, deps, "saveUserLimits", in.ID); err != nil {
			return nil, err
		}
		if _, err := limitedPerson(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		me, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		l, err := readLimits(ctx, deps, in.Body)
		if err != nil {
			return nil, err
		}
		if err := foldersExist(ctx, deps, l); err != nil {
			return nil, err
		}
		if _, err := deps.Access.Save(ctx, in.ID, me.ID, l, in.Body.Version); err != nil {
			return nil, limitsSaveError(err)
		}
		limitsChanged(ctx, deps, in.ID)
		st, err := limitsState(ctx, deps, in.ID)
		if err != nil {
			return nil, err
		}
		return &UserLimitsStateOutput{Body: *st}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "removeUserLimits",
		Method:        http.MethodDelete,
		Path:          Prefix + "/users/{id}/limits",
		Summary:       "Remove a person's limits (admin)",
		Description:   "They see the whole library again, on every device. Away from trusted networks requires HTTPS and password confirmation.",
		Tags:          []string{"users"},
		DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *UserIDInput) (*struct{}, error) {
		if err := requireConfirmed(ctx, deps, "removeUserLimits", in.ID); err != nil {
			return nil, err
		}
		if _, err := deps.Queries.GetUser(ctx, in.ID); err != nil {
			return nil, notFound(err, "user not found")
		}
		if err := deps.Access.Remove(ctx, in.ID); err != nil {
			return nil, err
		}
		limitsChanged(ctx, deps, in.ID)
		return nil, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "setUserLimitTitle",
		Method:      http.MethodPut,
		Path:        Prefix + "/users/{id}/limits/titles",
		Summary:     "Allow or hide one title for a person (admin)",
		Description: "Allows or hides a movie or show by its TMDB id, or clears that so its rating decides. A person without limits gets limits of that one title. Applies at once, as saving limits does. Away from trusted networks requires HTTPS and password confirmation.",
		Tags:        []string{"users"},
	}), func(ctx context.Context, in *UserLimitTitleInput) (*UserLimitsStateOutput, error) {
		if err := requireConfirmed(ctx, deps, "setUserLimitTitle", in.ID); err != nil {
			return nil, err
		}
		if _, err := limitedPerson(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		me, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		rule := in.Body.Rule
		if rule == "clear" {
			rule = ""
		}
		if _, err := deps.Access.SetTitle(ctx, in.ID, me.ID, in.Body.Type, in.Body.TmdbID, rule); err != nil {
			return nil, limitsSaveError(err)
		}
		limitsChanged(ctx, deps, in.ID)
		st, err := limitsState(ctx, deps, in.ID)
		if err != nil {
			return nil, err
		}
		return &UserLimitsStateOutput{Body: *st}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "setUserLimitTitles",
		Method:      http.MethodPut,
		Path:        Prefix + "/users/{id}/limits/titles/bulk",
		Summary:     "Allow or hide several titles for a person (admin)",
		Description: fmt.Sprintf("setUserLimitTitle for up to %d titles at once (selection-too-large), saved together: all of them or, when someone else saved the person's limits in between, none (limits-changed). "+
			"Away from trusted networks requires HTTPS and password confirmation. From API level 52.", maxSelection),
		Tags: []string{"users"},
	}), func(ctx context.Context, in *UserLimitTitlesInput) (*UserLimitsStateOutput, error) {
		if err := requireConfirmed(ctx, deps, "setUserLimitTitles", in.ID); err != nil {
			return nil, err
		}
		if len(in.Body.Titles) > maxSelection {
			return nil, tooMany()
		}
		if _, err := limitedPerson(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		me, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		rules := make([]access.TitleChange, 0, len(in.Body.Titles))
		for _, t := range in.Body.Titles {
			rule := t.Rule
			if rule == "clear" {
				rule = ""
			}
			rules = append(rules, access.TitleChange{Kind: t.Type, TMDBID: t.TmdbID, Rule: rule})
		}
		if _, err := deps.Access.SetTitles(ctx, in.ID, me.ID, rules); err != nil {
			return nil, limitsSaveError(err)
		}
		limitsChanged(ctx, deps, in.ID)
		st, err := limitsState(ctx, deps, in.ID)
		if err != nil {
			return nil, err
		}
		return &UserLimitsStateOutput{Body: *st}, nil
	})

	viewers := func(kind string) func(context.Context, *TitleIDInput) (*TitleViewersOutput, error) {
		return func(ctx context.Context, in *TitleIDInput) (*TitleViewersOutput, error) {
			var tmdbID int64
			if kind == access.KindMovie {
				m, err := deps.Queries.GetMovie(ctx, in.ID)
				if err != nil {
					return nil, notFound(err, "movie not found")
				}
				tmdbID = m.TmdbID
			} else {
				s, err := deps.Queries.GetShow(ctx, in.ID)
				if err != nil {
					return nil, notFound(err, "show not found")
				}
				tmdbID = s.TmdbID
			}
			users, err := deps.Queries.ListUsers(ctx)
			if err != nil {
				return nil, err
			}
			all, err := deps.Access.All(ctx)
			if err != nil {
				return nil, err
			}
			lib, err := access.LoadLibrary(ctx, deps.Queries)
			if err != nil {
				return nil, err
			}
			out := &TitleViewersOutput{}
			out.Body.Items = make([]TitleViewer, 0, len(users))
			for _, u := range users {
				tv := TitleViewer{UserID: u.ID, Name: u.Name, IsAdmin: u.IsAdmin == 1}
				l := all[u.ID]
				switch {
				case tv.IsAdmin:
					tv.CanWatch, tv.Reason = true, access.ReasonAdmin
				case l == nil:
					tv.CanWatch, tv.Reason = true, access.ReasonNoLimits
				default:
					tv.CanWatch, tv.Reason = access.Explain(lib, l, kind, in.ID)
					for _, r := range l.Titles {
						if r.Kind == kind && r.TMDBID == tmdbID {
							tv.Rule = map[bool]string{true: "allow", false: "hide"}[r.Allow]
						}
					}
				}
				out.Body.Items = append(out.Body.Items, tv)
			}
			return out, nil
		}
	}
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getMovieViewers",
		Method:      http.MethodGet,
		Path:        Prefix + "/movies/{id}/viewers",
		Summary:     "Who can watch a movie (admin)",
		Description: "Everyone on the server, whether they can watch the movie, and why.",
		Tags:        []string{"users"},
	}), viewers(access.KindMovie))
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getShowViewers",
		Method:      http.MethodGet,
		Path:        Prefix + "/shows/{id}/viewers",
		Summary:     "Who can watch a show (admin)",
		Description: "Everyone on the server, whether they can watch the show, and why.",
		Tags:        []string{"users"},
	}), viewers(access.KindShow))
}

// checkLimits works out what limits l would mean for person id (0 for one
// not added yet).
func checkLimits(ctx context.Context, deps Deps, id int64, l *access.Limits) (*LimitsCheck, error) {
	lib, err := access.LoadLibrary(ctx, deps.Queries)
	if err != nil {
		return nil, err
	}
	d := access.Decide(lib, l)
	out := &LimitsCheck{
		Library: limitCounts(d.All), AfterFolders: limitCounts(d.AfterFolders), AfterQuality: limitCounts(d.AfterQuality),
		AfterRating: limitCounts(d.AfterRating), Visible: limitCounts(d.Final), QualityOnly: limitCounts(d.QualityOnly),
		Unrated: limitCounts(d.Unrated), Titles: limitTitles(lib, l), Problems: []LimitProblem{},
	}
	bands := access.BandCounts(lib, l)
	for _, b := range append(slices.Clone(access.Bands), access.BandNone) {
		m, s := access.BandRatings(b)
		name := b
		if name == access.BandNone {
			name = "none"
		}
		out.Bands = append(out.Bands, LimitBand{Band: name, MovieRatings: nonNil(m), ShowRatings: nonNil(s), Counts: limitCounts(bands[b])})
	}
	qualities := access.QualityCounts(lib, l)
	for _, q := range append(slices.Clone(access.Qualities), "") {
		name := q
		if name == "" {
			name = "any"
		}
		out.Qualities = append(out.Qualities, LimitQuality{Quality: name, Counts: limitCounts(qualities[q])})
	}
	out.Folders, _, err = limitFolders(ctx, deps, lib, l)
	if err != nil {
		return nil, err
	}
	order, err := loadTitleOrder(ctx, deps)
	if err != nil {
		return nil, err
	}
	byRating, unrated := access.Hidden(lib, l, order.of)
	out.HiddenByRating = titleRefs(byRating, 60)
	out.UnratedShown = titleRefs(unrated, 60)
	if id != 0 {
		out.Stops, err = limitStops(ctx, deps, id, access.Preview(id, l, lib))
		if err != nil {
			return nil, err
		}
	}
	// What is wrong.
	if !l.AllFolders {
		ticked := 0
		for fid, ok := range l.Folders {
			if !ok {
				continue
			}
			ticked++
			if !slices.ContainsFunc(lib.Folders, func(f access.Folder) bool { return f.ID == fid }) {
				out.Problems = append(out.Problems, LimitProblem{Code: "folderGone", Message: "a folder checked here is no longer on the server"})
			}
		}
		if ticked == 0 {
			out.Problems = append(out.Problems, LimitProblem{Code: "noFolders", Message: "check at least one folder, or choose every folder"})
		}
	}
	for _, t := range out.Titles {
		if t.ID == 0 {
			out.Problems = append(out.Problems, LimitProblem{Code: "titleGone", Message: "a title chosen by name is no longer in the library"})
			break
		}
	}
	if d.Final.Movies == 0 && d.Final.Shows == 0 {
		out.Problems = append(out.Problems, LimitProblem{Code: "nothingVisible", Message: "with these limits the person would see nothing"})
	}
	return out, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func titleRefs(ts []access.Title, most int) []LimitTitleRef {
	out := make([]LimitTitleRef, 0, min(len(ts), most))
	for _, t := range ts[:min(len(ts), most)] {
		out = append(out, LimitTitleRef{Type: t.Kind, ID: t.ID, TmdbID: t.TMDBID, Title: t.Name, Year: t.Year, PosterPath: t.Poster, Rating: t.Rating})
	}
	return out
}

// limitSummaries are the Users list's lines, by person.
func limitSummaries(ctx context.Context, deps Deps) (map[int64]*LimitSummary, error) {
	if deps.Access == nil {
		return nil, nil
	}
	all, err := deps.Access.All(ctx)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	lib, err := access.LoadLibrary(ctx, deps.Queries)
	if err != nil {
		return nil, err
	}
	out := map[int64]*LimitSummary{}
	for id, l := range all {
		d := access.Decide(lib, l)
		s := &LimitSummary{Movies: d.Final.Movies, Shows: d.Final.Shows, AllFolders: l.AllFolders, MaxQuality: l.MaxQuality,
			RatingBand: l.RatingBand, HideUnrated: l.HideUnrated, Titles: len(l.Titles), LiveTV: l.LiveTV}
		if !l.AllFolders {
			for _, fo := range lib.Folders {
				allowed, decided := l.Folders[fo.ID]
				if allowed {
					s.Folders++
				}
				if !decided {
					s.UndecidedFolders++
				}
			}
		} else {
			s.Folders = len(lib.Folders)
		}
		out[id] = s
	}
	return out, nil
}

// hiddenTitleMessage is what a player shows when its title is taken out of
// the person's limits mid-play: the words a removed title gets, so nothing
// says limits exist.
const hiddenTitleMessage = "This title isn't available any more."

// playHidden reports whether a play in progress is of something v hides.
func playHidden(v *access.Viewer, it activity.Item) bool {
	switch it.Type {
	case "movie":
		return !v.Movie(it.ItemID)
	case "episode":
		return !v.Episode(it.ItemID)
	}
	return false
}

// limitStops counts what saving limits that make viewer next would stop for
// person id now: only what they can see today and next would hide, so a
// title already outside their limits isn't counted again on every save.
func limitStops(ctx context.Context, deps Deps, id int64, next *access.Viewer) (LimitStops, error) {
	var out LimitStops
	now, err := deps.Access.For(ctx, id, false)
	if err != nil {
		return out, err
	}
	if deps.Activity != nil {
		plays, _ := deps.Activity.Live(activity.Viewer{UserID: id})
		for _, p := range plays {
			if p.User.ID == id && !playHidden(now, p.Item) && playHidden(next, p.Item) {
				out.Plays++
			}
		}
	}
	downloads, err := deps.Queries.ListUserOfflineDownloads(ctx, id)
	if err != nil {
		return out, err
	}
	for _, d := range downloads {
		if d.State == offlineRevoked {
			continue
		}
		hiddenNow, err := downloadHidden(ctx, deps.Queries, now, d)
		if err != nil {
			return out, err
		}
		hiddenNext, err := downloadHidden(ctx, deps.Queries, next, d)
		if err != nil {
			return out, err
		}
		if !hiddenNow && hiddenNext {
			out.Downloads++
		}
	}
	cw, err := deps.Queries.ListContinueWatching(ctx, db.ListContinueWatchingParams{UserID: id, Limit: 500})
	if err != nil {
		return out, err
	}
	for _, w := range cw {
		if now.Title(w.ItemType, w.ItemID) && !next.Title(w.ItemType, w.ItemID) {
			out.ContinueWatching++
		}
	}
	return out, nil
}

// limitsChanged applies a person's new limits at once: their plays of
// titles now hidden stop, their downloads of them are revoked for the next
// sync, their Live TV stops when their switch is off, and their apps are
// told to read the library again. Nothing is deleted from their history,
// marks or Continue watching, which simply stop showing what is hidden.
func limitsChanged(ctx context.Context, deps Deps, id int64) {
	v, err := deps.Access.For(ctx, id, false)
	if err != nil {
		deps.Log.Warn("limits: applying a change failed", "user", id, "err", err)
		return
	}
	if v.Limited() {
		if deps.Activity != nil {
			plays, _ := deps.Activity.Live(activity.Viewer{UserID: id})
			for _, p := range plays {
				if p.User.ID == id && playHidden(v, p.Item) {
					_ = deps.Activity.Terminate(ctx, p.ID, hiddenTitleMessage)
				}
			}
		}
		if downloads, err := deps.Queries.ListUserOfflineDownloads(ctx, id); err == nil {
			for _, d := range downloads {
				// A file matched to nothing has no title: its file decides.
				if hidden, err := downloadHidden(ctx, deps.Queries, v, d); d.State != offlineRevoked && err == nil && hidden {
					_ = deps.Queries.RevokeOfflineDownload(ctx, db.RevokeOfflineDownloadParams{RevokedBy: "access", ID: d.ID})
				}
			}
		}
		if !v.LiveTV() && deps.LiveSessions != nil {
			deps.LiveSessions.StopUser(id, "access_changed")
		}
	}
	if deps.Bus != nil {
		deps.Bus.Publish(events.Event{Type: "library.changed", Data: scanner.LibraryChanged{}, To: &events.Audience{UserID: id, Private: true}})
	}
}

// viewerParam is the request's viewer as a query parameter: the limited
// person's id, whose rows in user_visible_titles a query probes, or 0 for
// someone without limits, for whom the probe is skipped. Queries that cut
// rows to size in SQL take it as
//
//	AND (sqlc.arg(viewer) = 0 OR EXISTS (SELECT 1 FROM user_visible_titles v
//	     WHERE v.user_id = sqlc.arg(viewer) AND v.kind = 'movie' AND v.item_id = m.id))
//
// so a row stays full rather than coming up short after a filter.
func viewerParam(ctx context.Context) int64 {
	if v := access.From(ctx); v.Limited() {
		return v.UserID
	}
	return 0
}

// personal reports whether rows personal to the signed-in person (Continue
// watching, watchlists, follows, history, requests) may be shown: not while
// an admin sees the server as someone else.
func personal(ctx context.Context) bool {
	return access.SeenAs(ctx) == 0
}
