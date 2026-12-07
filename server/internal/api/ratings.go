package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/ratings"
	"watchmymedia/server/internal/scanner"
)

// TitleRating is one review site's score for a movie or a show, as the
// apps show it. The server words every part of it, so a source the apps
// have never heard of needs no app change (API level 43).
type TitleRating struct {
	Source    string `json:"source" example:"tomatoes" doc:"MDBList's name for the source: tomatoes (Rotten Tomatoes' critics), popcorn (its audience), imdb, metacritic, metacriticuser, letterboxd, trakt, tmdb, rogerebert or myanimelist. A plain string: apps show whatever the server sends."`
	Label     string `json:"label" example:"RT" doc:"What goes before the number, in words: RT, RT Audience, IMDb, Metacritic. Never a logo."`
	Name      string `json:"name" example:"Rotten Tomatoes" doc:"The source's full name, for hover text."`
	Display   string `json:"display" example:"92%" doc:"The score in the source's own scale, ready to show: 92%, 7.8, 73, 4.1, 3.5/4."`
	Spoken    string `json:"spoken" example:"Rotten Tomatoes, 92 percent" doc:"The full name and the score, for VoiceOver, TalkBack and screen readers."`
	Score     int64  `json:"score" minimum:"0" maximum:"100" doc:"The score from 0 to 100, for comparing sources."`
	Votes     int64  `json:"votes,omitempty" required:"false" doc:"How many reviews or votes the score is from, when the source says."`
	VotesText string `json:"votesText,omitempty" required:"false" example:"312 reviews" doc:"Votes in words, as the source counts them: 312 reviews, 5,214 ratings, 184,210 votes. Absent with votes."`
	URL       string `json:"url,omitempty" required:"false" doc:"The title's page on the source's site, when known. The web links it; TVs don't."`
}

// RatingSource is one source on Settings › Server › Ratings.
type RatingSource struct {
	Source  string      `json:"source" example:"tomatoes"`
	Label   string      `json:"label" example:"RT"`
	Name    string      `json:"name" example:"Rotten Tomatoes"`
	Example TitleRating `json:"example" doc:"A score in the source's scale worded in full, as a title's page would have it, for the page's preview of a movie's line."`
	Note    string      `json:"note,omitempty" required:"false" example:"films only" doc:"What the source scores, when it doesn't score everything: films only for Letterboxd. Absent otherwise."`
	Chosen  bool        `json:"chosen" doc:"Shown on movie and show pages (Settings.ratingsSources)."`
	Titles  int64       `json:"titles" doc:"Movies and shows in the libraries with a score from this source."`
}

// RatingsOverview is what Settings › Server › Ratings shows about the
// scores.
type RatingsOverview struct {
	Sources          []RatingSource `json:"sources" nullable:"false" doc:"Every source the server can show: the chosen ones first, in the admin's order, then the rest."`
	Titles           int64          `json:"titles" doc:"Movies and shows in the libraries."`
	TitlesWithScores int64          `json:"titlesWithScores" doc:"Of those, the titles with at least one stored score."`
	LastFetchAt      *time.Time     `json:"lastFetchAt,omitempty" required:"false" doc:"When scores were last fetched from MDBList."`
	NextFetchAt      *time.Time     `json:"nextFetchAt,omitempty" required:"false" doc:"When the next titles are due. Absent while ratings are off or no MDBList key is stored."`
	RequestsLeft     *int64         `json:"requestsLeft,omitempty" required:"false" doc:"MDBList requests left today on the key's account, as MDBList last said. Lists and scores share them."`
	LastError        string         `json:"lastError,omitempty" required:"false" doc:"Why the last fetch failed, in words for the admin. Absent after a fetch that worked."`
	// Fetching and the fields after it are from API level 43 too, added
	// before any app read this reply.
	Fetching        bool       `json:"fetching" doc:"Scores are being fetched now: a fetch is running, or titles are left and the next fetch follows within minutes. False while ratings are off and while a limit or an error holds fetching back."`
	RequestsPerDay  int64      `json:"requestsPerDay,omitempty" required:"false" doc:"MDBList requests a day on the key's account, as MDBList last said. Absent until MDBList has said."`
	LastFetchTitles int64      `json:"lastFetchTitles,omitempty" required:"false" doc:"Titles the last fetch brought scores for. Absent before the first."`
	NextFetchTitles int64      `json:"nextFetchTitles,omitempty" required:"false" doc:"Titles due at nextFetchAt: those never fetched and those due by then. Absent with nextFetchAt."`
	TitlesMissing   int64      `json:"titlesMissing" doc:"Titles in the libraries MDBList has no entry for; each is asked about again after 30 days."`
	LastErrorKind   string     `json:"lastErrorKind,omitempty" required:"false" enum:"refused,limit,unreachable,other" doc:"What lastError was, for the next step to offer: refused (MDBList refused the key), limit (the day's requests are used up or down to those kept for lists, or MDBList asked for fewer for a while), unreachable (MDBList couldn't be reached or answered with an error) or other. Absent with lastError."`
	LastErrorAt     *time.Time `json:"lastErrorAt,omitempty" required:"false" doc:"When the fetch that lastError describes failed. Absent with lastError."`
}

// RatingsOverviewOutput is getRatingSources' reply.
type RatingsOverviewOutput struct{ Body RatingsOverview }

// RefreshRatingsInput names the movie or show whose scores to fetch again.
type RefreshRatingsInput struct {
	ID int64 `path:"id"`
}

func registerRatings(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "getRatingSources", Method: http.MethodGet, Path: Prefix + "/rating-sources",
		Summary:     "The review score sources, how many titles have each, and how fetching them is going",
		Description: "Admin only. From API level 43.",
		Tags:        []string{"settings"},
	}, func(ctx context.Context, _ *struct{}) (*RatingsOverviewOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		o, err := deps.Ratings.Overview(ctx)
		if err != nil {
			return nil, err
		}
		out := &RatingsOverviewOutput{Body: RatingsOverview{Sources: make([]RatingSource, 0, len(o.Sources)), Titles: o.Titles,
			TitlesWithScores: o.TitlesWithScores, LastFetchAt: o.LastFetchAt, NextFetchAt: o.NextFetchAt, RequestsLeft: o.RequestsLeft, LastError: o.LastError,
			Fetching: o.Fetching, RequestsPerDay: o.RequestsPerDay, LastFetchTitles: o.LastFetchTitles, TitlesMissing: o.TitlesMissing,
			LastErrorKind: o.LastErrorKind, LastErrorAt: o.LastErrorAt}}
		if o.NextFetchAt != nil {
			out.Body.NextFetchTitles = o.NextFetchTitles
		}
		for _, src := range o.Sources {
			ex := src.Example
			out.Body.Sources = append(out.Body.Sources, RatingSource{Source: ex.Source, Label: ex.Label, Name: ex.Name, Example: titleRating(ex),
				Note: src.Note, Chosen: src.Chosen, Titles: src.Titles})
		}
		return out, nil
	})
	refresh := func(id, path, kind string) {
		huma.Register(h, huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: Prefix + path, DefaultStatus: http.StatusAccepted,
			Summary:     "Fetch the " + kind + "'s review scores again, soon",
			Description: "Admin only. The scores arrive in the background, usually within a minute; read the page again for them. 409, with a sentence that says why and what to do, while ratings are off, while MDBList refuses the stored key, and while fetching waits out MDBList's daily limit, the requests kept for lists or an error. From API level 43.",
			Tags:        []string{"settings"},
		}, func(ctx context.Context, in *RefreshRatingsInput) (*struct{}, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			var tmdbID int64
			var released string
			if kind == "movie" {
				m, err := deps.Queries.GetMovie(ctx, in.ID)
				if err != nil {
					return nil, notFound(err, "movie not found")
				}
				tmdbID, released = m.TmdbID, movieReleased(m)
			} else {
				sh, err := deps.Queries.GetShow(ctx, in.ID)
				if err != nil {
					return nil, notFound(err, "show not found")
				}
				tmdbID, released = sh.TmdbID, showReleased(sh)
			}
			err := deps.Ratings.Refresh(kind, tmdbID, released)
			paused, isPaused := errors.AsType[*ratings.PausedError](err)
			switch {
			case isPaused:
				return nil, huma.Error409Conflict(paused.Words + ".")
			case errors.Is(err, ratings.ErrOff):
				return nil, huma.Error409Conflict("Review scores are off. Turn them on in Settings › Server › Ratings.")
			case errors.Is(err, ratings.ErrKeyRefused):
				return nil, huma.Error409Conflict("MDBList refused the stored key. Enter a new one in Settings › Server › Ratings.")
			case err != nil:
				return nil, err
			}
			return nil, nil
		})
	}
	refresh("refreshMovieRatings", "/movies/{id}/ratings/refresh", "movie")
	refresh("refreshShowRatings", "/shows/{id}/ratings/refresh", "show")
}

// titleRating is a worded score as the API sends it.
func titleRating(r ratings.Rating) TitleRating {
	return TitleRating{Source: r.Source, Label: r.Label, Name: r.Name, Display: r.Display, Spoken: r.Spoken,
		Score: r.Score, Votes: r.Votes, VotesText: r.VotesText, URL: r.URL}
}

// tmdbRating is TMDB's own score worded as the review scores are, or nil
// while the title has none.
func tmdbRating(rating *float64, votes *int64) *TitleRating {
	r, ok := ratings.TMDB(deref(rating), deref(votes))
	if !ok {
		return nil
	}
	return new(titleRating(r))
}

// leadRating is a card's lead score from the two columns its query reads,
// which are NULL while scores are off.
func leadRating(source *string, value *float64) *TitleRating {
	r := ratings.Lead(source, value)
	if r == nil {
		return nil
	}
	return new(titleRating(*r))
}

// titleRatings is a title's chosen scores for its page, or nil.
func titleRatings(ctx context.Context, deps Deps, kind string, tmdbID int64, released string) ([]TitleRating, error) {
	rs, err := deps.Ratings.ForTitle(ctx, kind, tmdbID, released)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	out := make([]TitleRating, len(rs))
	for i, r := range rs {
		out[i] = titleRating(r)
	}
	return out, nil
}

// movieReleased and showReleased date a title for how often its scores
// are fetched: a movie by its release, a show by its latest episode.
func movieReleased(m db.Movie) string { return deref(m.ReleaseDate) }

func showReleased(s db.Show) string {
	if d := deref(s.LastAirDate); d != "" {
		return d
	}
	return deref(s.FirstAirDate)
}

// RatingsChangedPublisher tells every client to read its screens again
// when every card's lead changed: scores turned on or off, or their order.
func RatingsChangedPublisher(bus *events.Bus) func() {
	return func() {
		if bus != nil {
			bus.Publish(events.Event{Type: "library.changed", Data: scanner.LibraryChanged{}})
		}
	}
}

// RatingsChangedEvent is published when a background fetch stored new
// review scores (API level 43). Clients showing scores, a title's page and
// cards' leads, read them again; the rest of the library is unchanged, so
// it isn't library.changed, which every client and job reads as a reason
// to read everything again.
const RatingsChangedEvent = "ratings.changed"

// RatingsChanged is ratings.changed's data: none.
type RatingsChanged struct{}

// RatingsFetchedPublisher tells every client that a fetch stored new
// review scores.
func RatingsFetchedPublisher(bus *events.Bus) func() {
	return func() {
		if bus != nil {
			bus.Publish(events.Event{Type: RatingsChangedEvent, Data: RatingsChanged{}})
		}
	}
}
