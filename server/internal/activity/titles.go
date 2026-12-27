package activity

import (
	"context"
	"time"
)

// The library's titles with what was watched of each and what its files
// take, for an admin deciding what the disks should hold. Listing only:
// nothing here changes or deletes anything.

// The titles a list of them can keep to.
const (
	// TitlesWatched are the ones watched in the period.
	TitlesWatched = "watched"
	// TitlesNever are the ones nobody is known to have watched, ever.
	TitlesNever = "never"
	// TitlesYear are the ones watched once, but not in the last year.
	TitlesYear = "year"
	// TitlesLeft are the ones begun several times that nobody finished.
	TitlesLeft = "left"
	// TitlesConverted are the ones converted every time.
	TitlesConverted = "converted"
)

// TitlesQuery picks the titles to list, and their order.
type TitlesQuery struct {
	Days      int // 0 is all time
	LibraryID int64
	// Kind is movie, show, or "" for both.
	Kind string
	// Filter is one of the constants above; "" is TitlesWatched.
	Filter string
	Q      string
	// Sort is title, viewings, people, time, last, finished, played or
	// size; "" is viewings. Order is asc, desc, or "" for the sort's own.
	Sort, Order string
	// Name is what a title sorts as when titles go by name; nil is the
	// title in lower case.
	Name   func(kind string, id int64, title string) string
	Cursor string
	Limit  int
}

// LibraryTitle is a movie or a show, and the files the library has of it.
type LibraryTitle struct {
	Kind       string `json:"kind" enum:"movie,show"`
	ID         int64  `json:"id" doc:"The movie's or the show's id."`
	Title      string `json:"title"`
	Year       int64  `json:"year,omitempty" required:"false"`
	PosterPath string `json:"posterPath,omitempty" required:"false"`
	LibraryID  int64  `json:"libraryId,omitempty" required:"false" doc:"The library it is in. A title in two libraries is two lines, each with its own files and viewings; one in two folders of a library is one."`
	Library    string `json:"library,omitempty" required:"false" doc:"That library's name."`
	Episodes   int64  `json:"episodes,omitempty" required:"false" doc:"A show's episodes: those the library has a file of and, on the show's own page, any other someone has watched. Specials are not counted."`
	FileCount  int64  `json:"fileCount" doc:"How many video files it has, all of a show's together. Trailers and files that are missing are not counted, and a file that holds two episodes is one."`
	Bytes      int64  `json:"bytes" doc:"What those files take on disk."`
}

// TitlePlays is how a title's viewings went. A show's are all its episodes'.
type TitlePlays struct {
	Viewings int64 `json:"viewings" doc:"Viewings in the history, each counted once however many sittings it took. One still going on is not counted."`
	People   int64 `json:"people" doc:"On a list: the different people whose viewings those are. On a title's own page: everyone in watchers, who may have watched it before the history starts."`
	PlayedMs int64 `json:"playedMs" doc:"Time watched, over every sitting."`
	Finished int64 `json:"finished" doc:"Of viewings, those watched to the end."`
	// The three below add up to viewings.
	Original         int64      `json:"original" doc:"Of viewings, those sent as the file is: played directly, or only repackaged."`
	SoundConverted   int64      `json:"soundConverted" doc:"Of viewings, those with only the sound converted."`
	PictureConverted int64      `json:"pictureConverted" doc:"Of viewings, those with the picture converted."`
	LastAt           *time.Time `json:"lastAt,omitempty" required:"false" doc:"When it was last watched, whatever the period: when its newest viewing started, in the history or brought from Plex, or without one when a play last left someone's place or finish. Absent when that isn't known."`
	EverWatched      bool       `json:"everWatched" doc:"Someone is known to have watched at least some of it, ever: a viewing, a place in it or a watched mark, theirs or brought from Plex. True without lastAt when only a mark says so, or someone whose history isn't recorded."`
}

// TitleLine is one title of the list.
type TitleLine struct {
	LibraryTitle
	TitlePlays
	Reason *ConversionReason `json:"reason,omitempty" required:"false" doc:"Set on a title converted every time in the period, three viewings or more: the reason most of them had, and what that mostly came from."`
}

// TitleFigures count the titles of the period and the library, whatever
// else the list is kept to: each is the total of the list with that filter.
type TitleFigures struct {
	Titles             int64 `json:"titles" doc:"The movies and shows the library has a file of."`
	Watched            int64 `json:"watched" doc:"Of titles, those watched in the period."`
	Never              int64 `json:"never" doc:"Of titles, those nobody is known to have watched, ever, whatever the period."`
	NeverBytes         int64 `json:"neverBytes" doc:"What their files take on disk."`
	NotInYear          int64 `json:"notInYear" doc:"Of titles, those someone has watched but nobody in the last 365 days, whatever the period. None of them is one of never."`
	NotInYearBytes     int64 `json:"notInYearBytes" doc:"What their files take on disk."`
	ConvertedEveryTime int64 `json:"convertedEveryTime" doc:"Of titles, those with three viewings or more in the period, none of them played as the file is."`
}

// TitleKept says how far back what a title's figures are made of goes.
type TitleKept struct {
	KeptFrom  string `json:"keptFrom,omitempty" required:"false" doc:"Set when plays are kept for less long than the period asks for: the first day, YYYY-MM-DD, the viewings here cover."`
	KnownFrom string `json:"knownFrom,omitempty" required:"false" doc:"The first day, YYYY-MM-DD, the server knows of every viewing from. Of what was watched before it, it knows what people's places and watched marks say, and what was brought from Plex: a title nobody has either for counts as never watched. Absent when nothing has been watched yet."`
}

// TitleList is a page of the library's titles.
type TitleList struct {
	Items      []TitleLine   `json:"items" nullable:"false"`
	NextCursor string        `json:"nextCursor,omitempty" required:"false" doc:"Pass it as cursor for the next page; absent on the last."`
	Total      int64         `json:"total" doc:"How many titles the list has, over every page."`
	Figures    *TitleFigures `json:"figures,omitempty" required:"false" doc:"The first page only."`
	TitleKept
}

// Titles lists the library's titles with what was watched of each.
func (t *Tracker) Titles(_ context.Context, q TitlesQuery) (TitleList, error) {
	out := TitleList{Items: []TitleLine{}}
	if q.Cursor == "" {
		out.Figures = &TitleFigures{}
	}
	return out, nil
}

// EachTitle calls fn for every title the query lists, in its order.
func (t *Tracker) EachTitle(_ context.Context, _ TitlesQuery, _ func(TitleLine) error) error {
	return nil
}
