package api

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/sorting"
)

// maxExportedTitles is how many titles one export writes at most, which a
// test lowers.
var maxExportedTitles = 100_000

// TitlesQueryInput picks the titles of a list, on a page or in an export.
type TitlesQueryInput struct {
	Days    int    `query:"days" minimum:"0" maximum:"36500" default:"30" doc:"Today and the days before it, so many in all, in the server's time zone; 0 is all time. What was watched is counted over it; never, and year, go by all time."`
	Library int64  `query:"library" doc:"Only one library's titles."`
	Kind    string `query:"kind" enum:",movie,show" doc:"Only movies or only shows."`
	Filter  string `query:"filter" enum:"watched,never,year,left,converted" default:"watched" doc:"watched: watched in the period. never: nobody is known to have watched any of it, ever. year: someone has, but nobody in the last 365 days. left: three viewings or more in the period, of a title nobody ever finished as far as is known: no viewing of it was, in the period or before, and nobody has any of it marked as watched. converted: three viewings or more in the period, none of them played as the file is."`
	Q       string `query:"q" maxLength:"200" doc:"Titles with every one of these words, or parts of words, in them."`
	Sort    string `query:"sort" enum:"title,viewings,people,time,last,finished,played,size" default:"viewings" doc:"finished goes by the share of the viewings that were finished, and played by the share that were converted. A title with nothing to go by (no viewings for those two, no lastAt for last) comes after the others either way. Titles alike go by name."`
	Order   string `query:"order" enum:",asc,desc" doc:"Ascending or descending; absent for the sort's own direction: A to Z for title, the most, newest or largest first for the rest."`
}

// TitlesInput asks for a page of the list.
type TitlesInput struct {
	TitlesQueryInput
	Cursor string `query:"cursor" maxLength:"2000" doc:"nextCursor of the page before, with the same sort and order."`
	Limit  int    `query:"limit" minimum:"1" maximum:"500" default:"50"`
}

type TitlesOutput struct{ Body activity.TitleList }

type StatsTitleInput struct {
	Kind string `path:"kind" enum:"movie,show"`
	ID   int64  `path:"id" doc:"The movie's or the show's id."`
}

type StatsTitleOutput struct{ Body activity.TitleDetail }

// query is the activity package's query for the input, with titles in the
// order the library lists them by name.
func (in *TitlesQueryInput) query(ctx context.Context, deps Deps) (activity.TitlesQuery, error) {
	names, err := loadTitleOrder(ctx, deps)
	return activity.TitlesQuery{Days: in.Days, LibraryID: in.Library, Kind: in.Kind, Filter: in.Filter, Q: in.Q, Sort: in.Sort, Order: in.Order,
		Name: func(kind string, id int64, title string) string { return sorting.Key(names.of(kind, id, title)) }}, err
}

// activityAdmin refuses anyone but an admin what tells of every person, and
// everyone a server that keeps no activity.
func activityAdmin(ctx context.Context, deps Deps) error {
	v, err := viewer(ctx)
	switch {
	case err != nil:
		return err
	case !v.Admin:
		return huma.Error403Forbidden("admin only")
	case deps.Activity == nil:
		return noActivity()
	}
	return nil
}

// registerActivityTitles adds the library's titles with what was watched of
// each, and a title's page. They name every person, so they are an admin's.
func registerActivityTitles(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "listStatsTitles",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/titles",
		Summary:     "The library's titles: what was watched of each, how it played and what it takes on disk (admin)",
		Description: "One line for each movie and each show the library has a file of; a show's counts its episodes' viewings and adds up their files. The first page also has the four figures of the period and the library (figures). Nothing is changed or deleted.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *TitlesInput) (*TitlesOutput, error) {
		if err := activityAdmin(ctx, deps); err != nil {
			return nil, err
		}
		q, err := in.query(ctx, deps)
		if err != nil {
			return nil, err
		}
		q.Cursor, q.Limit = in.Cursor, in.Limit
		page, err := deps.Activity.Titles(ctx, q)
		if errors.Is(err, activity.ErrBadCursor) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		return &TitlesOutput{Body: page}, err
	})

	huma.Register(h, huma.Operation{
		OperationID: "exportStatsTitles",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/titles.csv",
		Summary:     "Export the library's titles as CSV (admin)",
		Description: "The same filters and order as the list of titles, every matching title up to 100,000.",
		Tags:        []string{"activity"},
		Responses:   csvResponse,
	}, func(ctx context.Context, in *TitlesQueryInput) (*huma.StreamResponse, error) {
		if err := activityAdmin(ctx, deps); err != nil {
			return nil, err
		}
		q, err := in.query(ctx, deps)
		if err != nil {
			return nil, err
		}
		q.Limit = maxExportedTitles
		return csvDownload("titles", titleColumns, func(w *csv.Writer) error {
			return deps.Activity.EachTitle(ctx, q, func(l activity.TitleLine) error { return w.Write(csvCells(titleCells(l))) })
		}, deps), nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getStatsTitle",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/titles/{kind}/{id}",
		Summary:     "A movie or a show: who watched it, how it played and its files (admin)",
		Description: "For all the time the history goes back. A title whose files are gone still has its page while the history has a viewing of it.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *StatsTitleInput) (*StatsTitleOutput, error) {
		if err := activityAdmin(ctx, deps); err != nil {
			return nil, err
		}
		d, err := deps.Activity.Title(ctx, in.Kind, in.ID)
		if err != nil {
			return nil, notFound(err, "title not found")
		}
		return &StatsTitleOutput{Body: d}, nil
	})
}

var titleColumns = []string{"title", "year", "type", "library", "viewings", "people", "played_seconds", "last_watched", "ever_watched", "finished",
	"played_as_is", "sound_converted", "picture_converted", "main_reason", "mostly_from", "files", "size_bytes"}

// titleCells is a title's row of the export.
func titleCells(l activity.TitleLine) []string {
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	year, last, reason, from := "", "", "", ""
	if l.Year != 0 {
		year = n(l.Year)
	}
	if l.LastAt != nil {
		last = l.LastAt.Format(time.RFC3339)
	}
	if l.Reason != nil {
		reason = l.Reason.Reason
		if m := l.Reason.Mostly; m != nil && m.Device != nil {
			from = m.Device.Name
		} else if m != nil && m.User != nil {
			from = m.User.Name
		}
	}
	return []string{l.Title, year, l.Kind, l.Library, n(l.Viewings), n(l.People), n(l.PlayedMs / 1000), last, strconv.FormatBool(l.EverWatched), n(l.Finished),
		n(l.Original), n(l.SoundConverted), n(l.PictureConverted), reason, from, n(l.FileCount), n(l.Bytes)}
}
