package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"time"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/people"
	"watchmymedia/server/internal/probe"
)

// Movie is a matched movie with at least one present file.
type Movie struct {
	ID            int64           `json:"id"`
	LibraryID     int64           `json:"libraryId"`
	TMDBID        int64           `json:"tmdbId"`
	IMDBID        string          `json:"imdbId,omitempty"`
	Title         string          `json:"title"`
	OriginalTitle string          `json:"originalTitle,omitempty"`
	Year          int64           `json:"year,omitempty"`
	ReleaseDate   string          `json:"releaseDate,omitempty"`
	Overview      string          `json:"overview"`
	Tagline       string          `json:"tagline,omitempty"`
	RuntimeMin    int64           `json:"runtimeMin,omitempty"`
	Genres        []string        `json:"genres" nullable:"false"`
	Rating        float64         `json:"rating,omitempty" doc:"TMDB vote average, 0-10."`
	ContentRating string          `json:"contentRating,omitempty" example:"PG-13" doc:"US certification from TMDB; empty when it has none."`
	PosterPath    string          `json:"posterPath,omitempty" doc:"Image path; fetch via /api/images/{size}{posterPath}. TMDB's, or a picture an admin chose."`
	PosterSource  string          `json:"posterSource,omitempty" required:"false" enum:"tmdb,upload,url" doc:"Set when an admin chose the poster: another of TMDB's, an upload or a link. Absent for the match's own poster."`
	SortTitle     string          `json:"sortTitle,omitempty" required:"false" doc:"The sort title an admin set: what the movie is listed as when titles sort by name, used as typed. Absent when none is set, and the title sorts by the server's rule (Settings.sortSkipArticles)."`
	BackdropPath  string          `json:"backdropPath,omitempty"`
	FileCount     int64           `json:"fileCount"`
	Credits       []people.Credit `json:"credits" nullable:"false"`
	// Watched and Progress are from API level 34, on search's results.
	Watched  *bool   `json:"watched,omitempty" required:"false" doc:"Search results and findMoviesByTMDB: the signed-in person finished it. Absent elsewhere; a movie's page has watch."`
	Progress float64 `json:"progress,omitempty" required:"false" doc:"Search results and findMoviesByTMDB: the fraction watched (0-1) when partway through."`
	// LeadRating is from API level 43, on search's results.
	LeadRating *TitleRating `json:"leadRating,omitempty" required:"false" doc:"Search results: the first of the admin's chosen review scores the movie has, for where one score is shown; without votes or url. Absent while ratings are off, when it has none of them (show rating, TMDB's, then), and elsewhere: a movie's page has ratings."`
}

type MovieList struct {
	Items  []Movie `json:"items" nullable:"false"`
	Total  int64   `json:"total"`
	Limit  int64   `json:"limit"`
	Offset int64   `json:"offset"`
}

type MovieDetail struct {
	Movie
	// Files are the versions on disk, each with its full probe for track
	// lists; files that went missing are left out.
	Files     []MediaFileDetail `json:"files" nullable:"false"`
	Quality   string            `json:"quality,omitempty" enum:",4K,1080p,720p,SD"`
	HDR       bool              `json:"hdr"`
	TotalSize int64             `json:"totalSize"`
	AddedAt   *time.Time        `json:"addedAt,omitempty"`
	Watch     *WatchState       `json:"watch,omitempty" doc:"The signed-in user's progress."`
	// ManagedBy and Download come from Radarr.
	ManagedBy string                 `json:"managedBy,omitempty" required:"false" doc:"The Radarr connection that has the movie."`
	Download  *integrations.Download `json:"download,omitempty" required:"false" doc:"A download of it in Radarr's queue, such as an upgrade."`
	// Trailers are the movie's trailer files in the library, then its
	// YouTube trailers from TMDB, APILevel 20.
	Trailers []MovieTrailer `json:"trailers,omitempty" required:"false" nullable:"false" doc:"The movie's trailers, best first: trailer files in the library, then YouTube trailers while they are on. Apps play the first one whose source they know. Absent when it has none, and on older servers."`
	// Watchlists is from API level 33.
	Watchlists []int64 `json:"watchlists" required:"false" nullable:"false" doc:"The signed-in person's watchlists that hold the movie (by its TMDB id), in the order they were made; empty when none does. Absent on servers below API level 33."`
	// Crew is from API level 34.
	Crew []people.CrewMember `json:"crew" required:"false" nullable:"false" doc:"Its directors, writers, composers and producers, in that order; empty until the server has fetched the movie's credits with person IDs. Absent on servers below API level 34."`
	// Collection is from API level 34.
	Collection *MovieCollection `json:"collection,omitempty" required:"false" doc:"Its TMDB collection, where it falls in it and how many of it this library has (\"Part 2 of 3 · you have all three\"). Absent when it belongs to none."`
	// Ratings and TMDBRating are from API level 43.
	Ratings    []TitleRating `json:"ratings,omitempty" required:"false" nullable:"false" doc:"The admin's chosen review scores the movie has, in the admin's order, for a line of their own under the facts. Absent while ratings are off and when it has none of them: show tmdbRating, or rating, as before."`
	TMDBRating *TitleRating  `json:"tmdbRating,omitempty" required:"false" doc:"TMDB's own score (rating) worded as the review scores are, with its vote count: TMDB 7.8, 1,834 votes. Sent whenever the movie has a TMDB score, whether review scores are on or off; absent when it has none."`
}

// Show is a matched series with at least one present episode file.
type Show struct {
	ID            int64           `json:"id"`
	LibraryID     int64           `json:"libraryId"`
	TMDBID        int64           `json:"tmdbId"`
	Title         string          `json:"title"`
	OriginalTitle string          `json:"originalTitle,omitempty"`
	Year          int64           `json:"year,omitempty"`
	FirstAirDate  string          `json:"firstAirDate,omitempty"`
	Overview      string          `json:"overview"`
	Status        string          `json:"status,omitempty" example:"Ended"`
	Genres        []string        `json:"genres" nullable:"false"`
	Rating        float64         `json:"rating,omitempty"`
	ContentRating string          `json:"contentRating,omitempty" example:"TV-14" doc:"US certification from TMDB; empty when it has none."`
	PosterPath    string          `json:"posterPath,omitempty"`
	PosterSource  string          `json:"posterSource,omitempty" required:"false" enum:"tmdb,upload,url" doc:"Set when an admin chose the poster; absent for the match's own."`
	SortTitle     string          `json:"sortTitle,omitempty" required:"false" doc:"The sort title an admin set: what the show is listed as when titles sort by name, used as typed. Absent when none is set, and the title sorts by the server's rule (Settings.sortSkipArticles)."`
	BackdropPath  string          `json:"backdropPath,omitempty"`
	EpisodeCount  int64           `json:"episodeCount" doc:"Episodes with a present file."`
	LastAirDate   string          `json:"lastAirDate,omitempty"`
	NextAirDate   string          `json:"nextAirDate,omitempty"`
	Credits       []people.Credit `json:"credits" nullable:"false"`
	// Watched, UnwatchedCount and SeasonCount are from API level 34, on
	// search's results.
	Watched        *bool  `json:"watched,omitempty" required:"false" doc:"Search results and findShowsByTMDB: the signed-in person has watched every episode with a present file."`
	UnwatchedCount *int64 `json:"unwatchedCount,omitempty" required:"false" doc:"Search results and findShowsByTMDB: episodes with a present file they haven't finished, as on cards."`
	SeasonCount    int64  `json:"seasonCount,omitempty" required:"false" doc:"Search results and findShowsByTMDB: seasons with a present episode, specials left out, as on cards."`
	// LeadRating is from API level 43, on search's results.
	LeadRating *TitleRating `json:"leadRating,omitempty" required:"false" doc:"Search results: the first of the admin's chosen review scores the show has, for where one score is shown; without votes or url. Absent while ratings are off, when it has none of them (show rating, TMDB's, then), and elsewhere: a show's page has ratings."`
}

type ShowList struct {
	Items  []Show `json:"items" nullable:"false"`
	Total  int64  `json:"total"`
	Limit  int64  `json:"limit"`
	Offset int64  `json:"offset"`
}

type Season struct {
	ID             int64  `json:"id"`
	ShowID         int64  `json:"showId"`
	Number         int64  `json:"number"`
	Name           string `json:"name"`
	Overview       string `json:"overview"`
	AirDate        string `json:"airDate,omitempty"`
	PosterPath     string `json:"posterPath,omitempty"`
	PosterSource   string `json:"posterSource,omitempty" required:"false" enum:"tmdb,upload,url" doc:"Set when an admin chose the poster; absent for the match's own."`
	EpisodeCount   int64  `json:"episodeCount" doc:"Episodes TMDB lists for the season, and those named after files because TMDB does not list them."`
	AvailableCount int64  `json:"availableCount" doc:"Episodes with a present file."`
	WatchedCount   int64  `json:"watchedCount" doc:"Episodes the signed-in user has watched."`
	// Monitored and Request come from Sonarr and requests.
	Monitored *bool                      `json:"monitored,omitempty" required:"false" doc:"Sonarr monitors the season; absent when no Sonarr has the show."`
	Request   *integrations.RequestState `json:"request,omitempty" required:"false" doc:"The newest request for the season."`
}

type ShowDetail struct {
	Show
	Seasons       []Season   `json:"seasons" nullable:"false"`
	TotalEpisodes int64      `json:"totalEpisodes" doc:"Episodes across all seasons, as the seasons' episodeCount counts them."`
	Quality       string     `json:"quality,omitempty" enum:",4K,1080p,720p,SD"`
	HDR           bool       `json:"hdr"`
	TotalSize     int64      `json:"totalSize"`
	FileCount     int64      `json:"fileCount"`
	AddedAt       *time.Time `json:"addedAt,omitempty"`
	// NextEpisode is the first unwatched episode on disk, for "Play next".
	NextEpisode *NextEpisode `json:"nextEpisode,omitempty"`
	ManagedBy   string       `json:"managedBy,omitempty" required:"false" doc:"The Sonarr connection that has the show."`
	// Following is from API level 29.
	Following bool `json:"following" required:"false" doc:"The signed-in person follows the show (followShow). Absent on servers below API level 29."`
	// Watchlists is from API level 33.
	Watchlists []int64 `json:"watchlists" required:"false" nullable:"false" doc:"The signed-in person's watchlists that hold the show (by its TMDB id), in the order they were made; empty when none does. Absent on servers below API level 33."`
	// Crew is from API level 34.
	Crew []people.CrewMember `json:"crew" required:"false" nullable:"false" doc:"Its creators, job Creator; empty until the server has fetched the show's credits with person IDs. Absent on servers below API level 34."`
	// Tracks is from API level 34.
	Tracks *ShowTracks `json:"tracks,omitempty" required:"false" doc:"The sound and subtitles the signed-in person picked for the show (setShowTracks), which its episodes start with. Absent when they have none, and on older servers."`
	// Ratings and TMDBRating are from API level 43.
	Ratings    []TitleRating `json:"ratings,omitempty" required:"false" nullable:"false" doc:"The admin's chosen review scores the show has, in the admin's order, for a line of their own under the facts. Absent while ratings are off and when it has none of them: show tmdbRating, or rating, as before."`
	TMDBRating *TitleRating  `json:"tmdbRating,omitempty" required:"false" doc:"TMDB's own score (rating) worded as the review scores are, with its vote count: TMDB 7.8, 1,834 votes. Sent whenever the show has a TMDB score, whether review scores are on or off; absent when it has none."`
}

type NextEpisode struct {
	EpisodeID     int64  `json:"episodeId"`
	SeasonNumber  int64  `json:"seasonNumber"`
	EpisodeNumber int64  `json:"episodeNumber"`
	Title         string `json:"title"`
	FileID        int64  `json:"fileId"`
}

type Episode struct {
	ID         int64       `json:"id"`
	SeasonID   int64       `json:"seasonId"`
	Number     int64       `json:"number"`
	Title      string      `json:"title"`
	Overview   string      `json:"overview"`
	AirDate    string      `json:"airDate,omitempty"`
	StillPath  string      `json:"stillPath,omitempty"`
	RuntimeMin int64       `json:"runtimeMin,omitempty"`
	Rating     float64     `json:"rating,omitempty"`
	Files      []MediaFile `json:"files" nullable:"false"`
	HasFile    bool        `json:"hasFile"`
	Aired      bool        `json:"aired" doc:"Air date is today or earlier; always for an episode named after a file, which has no air date."`
	AddedAt    *time.Time  `json:"addedAt,omitempty" doc:"When its newest file was added: its date on disk when first found."`
	IsNew      bool        `json:"isNew"`
	Watch      *WatchState `json:"watch,omitempty"`
	// Monitored, Download and Request say why a missing episode is missing.
	Monitored *bool                      `json:"monitored,omitempty" required:"false" doc:"Sonarr monitors the episode; absent when no Sonarr has the show."`
	Download  *integrations.Download     `json:"download,omitempty" required:"false" doc:"Its download in Sonarr's queue."`
	Request   *integrations.RequestState `json:"request,omitempty" required:"false" doc:"The newest request for its season."`
}

type SeasonDetail struct {
	Season
	Show     Show      `json:"show"`
	Episodes []Episode `json:"episodes" nullable:"false"`
}

type PageInput struct {
	ID     int64 `path:"id" doc:"Library ID."`
	Limit  int64 `query:"limit" default:"100" minimum:"1" maximum:"500"`
	Offset int64 `query:"offset" default:"0" minimum:"0"`
}

type ListMoviesOutput struct{ Body MovieList }
type GetMovieOutput struct{ Body MovieDetail }
type ListShowsOutput struct{ Body ShowList }
type GetShowOutput struct{ Body ShowDetail }
type GetSeasonOutput struct{ Body SeasonDetail }

type MovieIDInput struct {
	ID int64 `path:"id" doc:"Movie ID."`
}

type ShowIDInput struct {
	ID int64 `path:"id" doc:"Show ID."`
}

type SeasonInput struct {
	ID     int64 `path:"id" doc:"Show ID."`
	Number int64 `path:"number" minimum:"0" doc:"Season number; 0 is specials."`
}

func registerBrowse(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "listMovies",
		Method:      http.MethodGet,
		Path:        Prefix + "/libraries/{id}/movies",
		Summary:     "List matched movies in a library",
		Tags:        []string{"browse"},
	}, func(ctx context.Context, in *PageInput) (*ListMoviesOutput, error) {
		if _, err := getLibrary(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		viewer := viewerParam(ctx)
		total, err := deps.Queries.CountMovies(ctx, db.CountMoviesParams{LibraryID: in.ID, Viewer: viewer})
		if err != nil {
			return nil, err
		}
		rows, err := deps.Queries.ListMovies(ctx, db.ListMoviesParams{LibraryID: in.ID, Viewer: viewer, Limit: in.Limit, Offset: in.Offset})
		if err != nil {
			return nil, err
		}
		// A person with limits is offered only the versions within them.
		var versions map[int64]int64
		if v := access.From(ctx); v.Limited() && len(rows) > 0 {
			ids := make([]int64, 0, len(rows))
			for _, r := range rows {
				ids = append(ids, r.Movie.ID)
			}
			if versions, err = visibleVersions(ctx, deps, v, ids); err != nil {
				return nil, err
			}
		}
		out := &ListMoviesOutput{}
		out.Body.Total, out.Body.Limit, out.Body.Offset = total, in.Limit, in.Offset
		out.Body.Items = make([]Movie, 0, len(rows))
		for _, r := range rows {
			m := movieFromDB(r.Movie)
			m.FileCount = r.FileCount
			if versions != nil {
				m.FileCount = versions[m.ID]
			}
			out.Body.Items = append(out.Body.Items, m)
		}
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getMovie",
		Method:      http.MethodGet,
		Path:        Prefix + "/movies/{id}",
		Summary:     "Get a movie with its files",
		Tags:        []string{"browse"},
	}, func(ctx context.Context, in *MovieIDInput) (*GetMovieOutput, error) {
		row, err := deps.Queries.GetMovie(ctx, in.ID)
		if err != nil {
			return nil, notFound(err, "movie not found")
		}
		// A movie outside the person's limits is not there for them, in
		// the words a movie that isn't there gets.
		v := access.From(ctx)
		if !v.Movie(row.ID) {
			return nil, huma.Error404NotFound("movie not found")
		}
		lib, err := deps.Queries.GetLibrary(ctx, row.LibraryID)
		if err != nil {
			return nil, err
		}
		files, err := deps.Queries.ListMovieFiles(ctx, &row.ID)
		if err != nil {
			return nil, err
		}
		// A movie's versions may be in different folders of its library.
		roots, err := library.Roots(ctx, deps.Queries, lib)
		if err != nil {
			return nil, err
		}
		out := &GetMovieOutput{Body: MovieDetail{Movie: movieFromDB(row), Files: make([]MediaFileDetail, 0, len(files)), Watchlists: []int64{}, Crew: people.Crew(row.Crew)}}
		out.Body.TMDBRating = tmdbRating(row.Rating, row.RatingVotes)
		if out.Body.Ratings, err = titleRatings(ctx, deps, "movie", row.TmdbID, movieReleased(row)); err != nil {
			return nil, err
		}
		var maxHeight int64
		for _, f := range files {
			// Only present files, as on the season page: one that went
			// missing (deleted on disk or in Radarr) is not a version to
			// pick. The apps list every file here as a version. A person
			// with limits is offered only the versions within them.
			if f.Status != "present" || !mediaFileSeen(v, f, 0) {
				continue
			}
			d := MediaFileDetail{MediaFile: mediaFileFromDB(f, library.RootOf(roots, f.Path))}
			if f.Probe != nil {
				if info, err := probe.Parse(*f.Probe); err == nil {
					d.Probe = info
				}
			}
			out.Body.Files = append(out.Body.Files, d)
			out.Body.TotalSize += f.Size
			maxHeight = max(maxHeight, deref(f.Height))
			if f.Hdr != "" {
				out.Body.HDR = true
			}
			if t := db.ParseTime(f.AddedAt); out.Body.AddedAt == nil || t.After(*out.Body.AddedAt) {
				out.Body.AddedAt = &t
			}
		}
		out.Body.FileCount = int64(len(out.Body.Files))
		out.Body.Quality = qualityLabel(maxHeight)
		if out.Body.Trailers, err = fileTrailers(ctx, deps, row.ID); err != nil {
			return nil, err
		}
		if out.Body.Trailers, err = trailersInLimits(ctx, deps, v, out.Body.Trailers); err != nil {
			return nil, err
		}
		out.Body.Trailers = append(out.Body.Trailers, movieTrailers(deps, row.Trailers)...)
		if out.Body.Collection, err = movieCollection(ctx, deps, row); err != nil {
			return nil, err
		}
		if user, ok := auth.UserFrom(ctx); ok {
			w, err := deps.Queries.GetWatchState(ctx, db.GetWatchStateParams{UserID: user.ID, ItemType: "movie", ItemID: row.ID})
			switch {
			case err == nil:
				ws := watchFromDB(w)
				out.Body.Watch = &ws
			case !errors.Is(err, sql.ErrNoRows):
				return nil, err
			}
			if out.Body.Watchlists, err = watchlistsHolding(ctx, deps, user.ID, "movie", row.TmdbID); err != nil {
				return nil, err
			}
		}
		if s := deps.Integrations; s != nil {
			paths := make([]string, 0, len(files))
			for _, f := range files {
				paths = append(paths, f.Path)
			}
			if st := s.Movie(ctx, integrations.Item{LibraryPaths: roots, TMDBID: int(row.TmdbID), Files: paths}); st != nil {
				out.Body.ManagedBy, out.Body.Download = st.Connection, st.Download
			}
		}
		var recordingFiles []*MediaFile
		for i := range out.Body.Files {
			recordingFiles = append(recordingFiles, &out.Body.Files[i].MediaFile)
		}
		if err := decorateRecordingFiles(ctx, deps, recordingFiles); err != nil {
			return nil, err
		}
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "listShows",
		Method:      http.MethodGet,
		Path:        Prefix + "/libraries/{id}/shows",
		Summary:     "List matched shows in a library",
		Tags:        []string{"browse"},
	}, func(ctx context.Context, in *PageInput) (*ListShowsOutput, error) {
		if _, err := getLibrary(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		viewer := viewerParam(ctx)
		total, err := deps.Queries.CountShows(ctx, db.CountShowsParams{LibraryID: in.ID, Viewer: viewer})
		if err != nil {
			return nil, err
		}
		rows, err := deps.Queries.ListShows(ctx, db.ListShowsParams{LibraryID: in.ID, Viewer: viewer, Limit: in.Limit, Offset: in.Offset})
		if err != nil {
			return nil, err
		}
		out := &ListShowsOutput{}
		out.Body.Total, out.Body.Limit, out.Body.Offset = total, in.Limit, in.Offset
		out.Body.Items = make([]Show, 0, len(rows))
		for _, r := range rows {
			s := showFromDB(r.Show)
			s.EpisodeCount = r.EpisodeCount
			out.Body.Items = append(out.Body.Items, s)
		}
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getShow",
		Method:      http.MethodGet,
		Path:        Prefix + "/shows/{id}",
		Summary:     "Get a show with its seasons",
		Tags:        []string{"browse"},
	}, func(ctx context.Context, in *ShowIDInput) (*GetShowOutput, error) {
		row, err := deps.Queries.GetShow(ctx, in.ID)
		if err != nil {
			return nil, notFound(err, "show not found")
		}
		v := access.From(ctx)
		if !v.Show(row.ID) {
			return nil, huma.Error404NotFound("show not found")
		}
		// For a person with limits the page is counted from the files they
		// can see, file by file: an episode whose files are all outside
		// their folders or quality is missing for them, as if it weren't
		// on the server.
		var seen *showFilesSeen
		if v.Limited() {
			if seen, err = showFilesFor(ctx, deps, v, row.ID); err != nil {
				return nil, err
			}
		}
		seasons, err := deps.Queries.ListShowSeasons(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		out := &GetShowOutput{Body: ShowDetail{Show: showFromDB(row), Seasons: make([]Season, 0, len(seasons)), Watchlists: []int64{}, Crew: people.Crew(row.Crew)}}
		out.Body.TMDBRating = tmdbRating(row.Rating, row.RatingVotes)
		if out.Body.Ratings, err = titleRatings(ctx, deps, "show", row.TmdbID, showReleased(row)); err != nil {
			return nil, err
		}
		for _, s := range seasons {
			// Episodes named after files are the season's too, though TMDB's
			// count leaves them out: "6 of 3" would read as nonsense.
			s.Season.EpisodeCount += s.FileNamedCount
			available := s.AvailableCount
			if seen != nil {
				available = seen.perSeason[s.Season.ID]
			}
			out.Body.Seasons = append(out.Body.Seasons, seasonFromDB(s.Season, available))
			out.Body.EpisodeCount += available
			out.Body.TotalEpisodes += s.Season.EpisodeCount
		}
		if seen != nil {
			out.Body.Quality, out.Body.HDR, out.Body.TotalSize = qualityLabel(seen.maxHeight), seen.hdr, seen.size
			if t := db.ParseTime(seen.addedAt); !t.IsZero() {
				out.Body.AddedAt = &t
			}
			out.Body.FileCount = int64(len(seen.files))
		} else {
			stats, err := deps.Queries.GetShowFileStats(ctx, row.ID)
			if err != nil {
				return nil, err
			}
			out.Body.Quality, out.Body.HDR = qualityLabel(toInt64(stats.MaxHeight)), toInt64(stats.HasHdr) == 1
			out.Body.TotalSize = toInt64(stats.TotalSize)
			if t := db.ParseTime(toString(stats.AddedAt)); !t.IsZero() {
				out.Body.AddedAt = &t
			}
			if out.Body.FileCount, err = deps.Queries.ListShowFiles(ctx, row.ID); err != nil {
				return nil, err
			}
		}
		if user, ok := auth.UserFrom(ctx); ok {
			watchedBySeason := map[int64]int64{}
			if seen != nil {
				// Only the episodes they can see, as the season's count has it.
				states, err := deps.Queries.ListShowWatchStates(ctx, db.ListShowWatchStatesParams{UserID: user.ID, ShowID: row.ID})
				if err != nil {
					return nil, err
				}
				for _, w := range states {
					if season, ok := seen.seasonOf[w.ItemID]; ok && w.Completed == 1 {
						watchedBySeason[season]++
					}
				}
			} else {
				counts, err := deps.Queries.ListSeasonWatchedCounts(ctx, db.ListSeasonWatchedCountsParams{UserID: user.ID, ShowID: row.ID})
				if err != nil {
					return nil, err
				}
				for _, c := range counts {
					watchedBySeason[c.SeasonID] = c.Watched
				}
			}
			for i := range out.Body.Seasons {
				out.Body.Seasons[i].WatchedCount = watchedBySeason[out.Body.Seasons[i].ID]
			}
			if out.Body.Following, err = deps.Queries.IsFollowingShow(ctx, db.IsFollowingShowParams{UserID: user.ID, TmdbID: row.TmdbID}); err != nil {
				return nil, err
			}
			if out.Body.Watchlists, err = watchlistsHolding(ctx, deps, user.ID, "tv", row.TmdbID); err != nil {
				return nil, err
			}
			if out.Body.Tracks, err = showTracks(ctx, deps, user.ID, row.TmdbID); err != nil {
				return nil, err
			}
			n, err := deps.Queries.NextUnwatchedEpisode(ctx, db.NextUnwatchedEpisodeParams{UserID: user.ID, ShowID: row.ID, Viewer: viewerParam(ctx)})
			switch {
			case err == nil:
				out.Body.NextEpisode = &NextEpisode{EpisodeID: n.EpisodeID, SeasonNumber: n.SeasonNumber, EpisodeNumber: n.EpisodeNumber, Title: n.Title, FileID: toInt64(n.FileID)}
				if seen != nil {
					// Its newest file they can play. The query skipped the
					// episodes they can't see; one whose files all left
					// their view since offers no Play next.
					if id, ok := seen.bestFile[n.EpisodeID]; ok {
						out.Body.NextEpisode.FileID = id
					} else {
						out.Body.NextEpisode = nil
					}
				}
			case !errors.Is(err, sql.ErrNoRows):
				return nil, err
			}
		}
		if s := deps.Integrations; s != nil {
			reqs := seasonRequests(ctx, s, row.TmdbID)
			var monitored map[int]bool
			if it, ok := libraryShowItem(ctx, deps, row.ID); ok {
				out.Body.ManagedBy, monitored = s.SeriesSeasons(it)
			}
			for i := range out.Body.Seasons {
				n := int(out.Body.Seasons[i].Number)
				if m, ok := monitored[n]; ok {
					out.Body.Seasons[i].Monitored = &m
				}
				out.Body.Seasons[i].Request = reqs[n]
			}
		}
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getSeason",
		Method:      http.MethodGet,
		Path:        Prefix + "/shows/{id}/seasons/{number}",
		Summary:     "Get a season with its episodes and files",
		Tags:        []string{"browse"},
	}, func(ctx context.Context, in *SeasonInput) (*GetSeasonOutput, error) {
		show, err := deps.Queries.GetShow(ctx, in.ID)
		if err != nil {
			return nil, notFound(err, "show not found")
		}
		v := access.From(ctx)
		if !v.Show(show.ID) {
			return nil, huma.Error404NotFound("show not found")
		}
		lib, err := deps.Queries.GetLibrary(ctx, show.LibraryID)
		if err != nil {
			return nil, err
		}
		season, err := deps.Queries.GetSeasonByNumber(ctx, db.GetSeasonByNumberParams{ShowID: show.ID, Number: in.Number})
		if err != nil {
			return nil, notFound(err, "season not found")
		}
		episodes, err := deps.Queries.ListSeasonEpisodes(ctx, season.ID)
		if err != nil {
			return nil, err
		}
		fileRows, err := deps.Queries.ListSeasonFiles(ctx, season.ID)
		if err != nil {
			return nil, err
		}
		roots, err := library.Roots(ctx, deps.Queries, lib)
		if err != nil {
			return nil, err
		}
		filesByEpisode := map[int64][]MediaFile{}
		for _, r := range fileRows {
			// A person with limits is offered only the files within them; an
			// episode left with none is missing for them.
			if !mediaFileSeen(v, r.MediaFile, r.EpisodeID) {
				continue
			}
			filesByEpisode[r.EpisodeID] = append(filesByEpisode[r.EpisodeID], mediaFileFromDB(r.MediaFile, library.RootOf(roots, r.MediaFile.Path)))
		}
		var recordingFiles []*MediaFile
		for id, files := range filesByEpisode {
			for i := range files {
				recordingFiles = append(recordingFiles, &files[i])
			}
			filesByEpisode[id] = files
		}
		if err := decorateRecordingFiles(ctx, deps, recordingFiles); err != nil {
			return nil, err
		}

		out := &GetSeasonOutput{Body: SeasonDetail{Show: showFromDB(show), Episodes: make([]Episode, 0, len(episodes))}}
		available, fileNamed := int64(0), int64(0)
		today := time.Now().UTC().Format("2006-01-02")
		watch := map[int64]WatchState{}
		if user, ok := auth.UserFrom(ctx); ok {
			states, err := deps.Queries.ListShowWatchStates(ctx, db.ListShowWatchStatesParams{UserID: user.ID, ShowID: show.ID})
			if err != nil {
				return nil, err
			}
			for _, w := range states {
				watch[w.ItemID] = watchFromDB(w)
			}
		}
		for _, e := range episodes {
			// Only present files: one that went missing (deleted in Sonarr or
			// on disk) leaves the episode missing, as the season's count has it.
			files := []MediaFile{}
			for _, f := range filesByEpisode[e.ID] {
				if f.Status == "present" {
					files = append(files, f)
				}
			}
			if len(files) > 0 {
				available++
			}
			ep := Episode{
				ID: e.ID, SeasonID: e.SeasonID, Number: e.Number, Title: e.Title, Overview: e.Overview,
				AirDate: deref(e.AirDate), StillPath: deref(e.StillPath), RuntimeMin: deref(e.RuntimeMin), Rating: deref(e.Rating),
				Files: files, HasFile: len(files) > 0,
			}
			ep.Aired = ep.AirDate != "" && ep.AirDate <= today
			if e.FileNamed != 0 {
				// Named after a file because TMDB doesn't list it: it has no
				// air date, but the file says it is out, not coming.
				ep.Aired = true
				fileNamed++
			}
			for _, f := range files {
				if f.Status != "present" {
					continue
				}
				t := f.AddedAt
				if ep.AddedAt == nil || t.After(*ep.AddedAt) {
					ep.AddedAt = &t
				}
			}
			w, seen := watch[e.ID]
			ep.IsNew = ep.AddedAt != nil && time.Since(*ep.AddedAt) < newWindow && (!seen || !w.Completed)
			if seen {
				ep.Watch = &w
				if w.Completed {
					out.Body.WatchedCount++
				}
			}
			out.Body.Episodes = append(out.Body.Episodes, ep)
		}
		season.EpisodeCount += fileNamed // TMDB's count leaves them out, as on the show
		out.Body.Season = seasonFromDB(season, available)
		if s := deps.Integrations; s != nil {
			req := seasonRequests(ctx, s, show.TmdbID)[int(season.Number)]
			out.Body.Request = req
			paths := make([]string, 0, 3)
			for _, r := range fileRows {
				if r.MediaFile.Status == "present" && len(paths) < 3 {
					paths = append(paths, r.MediaFile.Path)
				}
			}
			if len(paths) == 0 {
				paths, _ = deps.Queries.ListShowFilePaths(ctx, show.ID)
			}
			st := s.Series(ctx, integrations.Item{LibraryPaths: roots, TMDBID: int(show.TmdbID), Files: paths})
			if st != nil {
				if m, ok := st.Seasons[int(season.Number)]; ok {
					out.Body.Monitored = &m
				}
			}
			for i := range out.Body.Episodes {
				ep := &out.Body.Episodes[i]
				if st != nil {
					if es, ok := st.Episodes[[2]int{int(season.Number), int(ep.Number)}]; ok {
						m := es.Monitored
						ep.Monitored, ep.Download = &m, es.Download
					}
				}
				if !ep.HasFile {
					ep.Request = req
				}
			}
		}
		return out, nil
	})
}

func genres(raw string) []string {
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func movieFromDB(r db.Movie) Movie {
	return Movie{
		ID: r.ID, LibraryID: r.LibraryID, TMDBID: r.TmdbID, IMDBID: deref(r.ImdbID), Title: r.Title,
		OriginalTitle: deref(r.OriginalTitle), Year: deref(r.Year), ReleaseDate: deref(r.ReleaseDate), Overview: r.Overview,
		Tagline: deref(r.Tagline), RuntimeMin: deref(r.RuntimeMin), Genres: genres(r.Genres), Rating: deref(r.Rating),
		PosterPath: deref(r.PosterPath), BackdropPath: deref(r.BackdropPath), Credits: credits(r.Credits),
		ContentRating: deref(r.ContentRating), PosterSource: r.PosterSource, SortTitle: r.SortTitle,
	}
}

func showFromDB(r db.Show) Show {
	return Show{
		ID: r.ID, LibraryID: r.LibraryID, TMDBID: r.TmdbID, Title: r.Title, OriginalTitle: deref(r.OriginalTitle),
		Year: deref(r.Year), FirstAirDate: deref(r.FirstAirDate), Overview: r.Overview, Status: deref(r.Status),
		Genres: genres(r.Genres), Rating: deref(r.Rating), PosterPath: deref(r.PosterPath), BackdropPath: deref(r.BackdropPath),
		LastAirDate: deref(r.LastAirDate), NextAirDate: deref(r.NextAirDate), Credits: credits(r.Credits),
		ContentRating: deref(r.ContentRating), PosterSource: r.PosterSource, SortTitle: r.SortTitle,
	}
}

// seasonFromDB is a season with available of its episodes on disk.
func seasonFromDB(s db.Season, available int64) Season {
	return Season{
		ID: s.ID, ShowID: s.ShowID, Number: s.Number, Name: s.Name, Overview: s.Overview, AirDate: deref(s.AirDate),
		PosterPath: deref(s.PosterPath), PosterSource: s.PosterSource, EpisodeCount: s.EpisodeCount, AvailableCount: available,
	}
}
