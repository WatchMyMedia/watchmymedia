package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// Ask the library: a question in plain words, read as a filter and
// answered with titles from the library. Part of the viewers' area
// (ai_viewing.go).
//
// The model turns the question into a filter and nothing else. It is sent
// the question, the library's genres and content ratings, the date and the
// person's language: no titles and no history. The server checks the form
// that comes back, finds the people in its own cast, and runs the filter
// as the person who asked, so their limits apply. Typing never calls a
// model; only askLibrary does.

// AskPerson is someone a question names, found in the library's cast.
type AskPerson struct {
	PersonID int64  `json:"personId" doc:"TMDB's person ID, as getPerson takes."`
	Name     string `json:"name"`
}

// AskFilter is a question read as a filter. Each part left out filters
// nothing.
type AskFilter struct {
	Kind           string      `json:"kind,omitempty" required:"false" enum:"movie,show" doc:"Movies or shows only. Absent: both."`
	Genres         []string    `json:"genres,omitempty" required:"false" nullable:"false" doc:"Genres a title must all have, as the library names them."`
	YearFrom       int         `json:"yearFrom,omitempty" required:"false" doc:"Released in this year or after."`
	YearTo         int         `json:"yearTo,omitempty" required:"false" doc:"Released in this year or before."`
	RuntimeMin     int         `json:"runtimeMin,omitempty" required:"false" doc:"At least this many minutes long."`
	RuntimeMax     int         `json:"runtimeMax,omitempty" required:"false" doc:"At most this many minutes long."`
	ContentRatings []string    `json:"contentRatings,omitempty" required:"false" nullable:"false" doc:"Content ratings to keep, as listLibraryItems' contentRating."`
	People         []AskPerson `json:"people,omitempty" required:"false" nullable:"false" doc:"People who must all be in a title's billed cast."`
	Watched        string      `json:"watched,omitempty" required:"false" enum:"unwatched,watched,inProgress" doc:"By the person's own watch state: unwatched (not finished by them), watched (finished) or inProgress."`
	Sort           string      `json:"sort,omitempty" required:"false" enum:"rating,year,added,runtime,title" doc:"The order. Absent: rating, the highest score first."`
	Order          string      `json:"order,omitempty" required:"false" enum:"asc,desc" doc:"Absent: the sort's own direction, as listLibraryItems' order."`
	Titles         []string    `json:"titles,omitempty" required:"false" nullable:"false" maxItems:"10" doc:"Titles the question seems to mean by name or by description. With some, the answer is those the library has, and requestable carries the others found on TMDB."`
}

// AskPart is one part of a filter in words, which an app shows as a chip
// that can be taken off.
type AskPart struct {
	Part  string `json:"part" doc:"Which part of the filter it is: kind, genres, years, length, contentRatings, people, watched, sort or titles. To take it off, clear that part of filter (years is yearFrom and yearTo, length is runtimeMin and runtimeMax) and send the rest to filterLibrary. A plain string: draw one you don't know with no way to take it off."`
	Label string `json:"label" example:"Length" doc:"What the part is. Empty for a part whose value says it all, such as watched."`
	Value string `json:"value" example:"Under 1 h 40 min" doc:"What it was read as."`
}

// AskWiden says what taking one part off would find, when nothing fits
// them all.
type AskWiden struct {
	Part  string `json:"part" doc:"The part to take off, as AskPart.part."`
	Label string `json:"label" example:"Any length" doc:"The offer in words."`
	Total int64  `json:"total" doc:"Titles that fit the other parts."`
}

// AskAnswer is a question's answer: what it was read as, and the titles.
type AskAnswer struct {
	Question string `json:"question" doc:"The question as asked. Empty from filterLibrary without one."`
	Outcome  string `json:"outcome" enum:"results,none,unclear" doc:"results: items fit. none: the question was understood and nothing in the library fits every part; widen says what would. unclear: it couldn't be read as a filter, because the model couldn't tell or the call failed (failure), and items are plain title matches for its words, as search finds them."`
	// Filter and Parts are the question as read.
	Filter *AskFilter   `json:"filter,omitempty" required:"false" doc:"What the question was read as. Absent when unclear."`
	Parts  []AskPart    `json:"parts" nullable:"false" doc:"The filter in words, a chip each, in the order to show them. Made by AI from the question; the titles are the library's own."`
	Items  []BrowseItem `json:"items" nullable:"false" doc:"The titles that fit, from what the person can see, in the filter's order; at most limit."`
	Total  int64        `json:"total" doc:"How many fit in all."`
	Widen  []AskWiden   `json:"widen" nullable:"false" doc:"none: for each part whose removal finds something, how many titles the others fit."`
	// Requestable are titles named that the library lacks.
	Requestable []Requestable `json:"requestable" nullable:"false" doc:"Titles the question seems to mean that the library lacks, found on TMDB, each with its request state. Empty unless requests are on for the person."`
	Failure     *AIFailure    `json:"failure,omitempty" required:"false" doc:"unclear because the call failed: why."`
}

type AskAnswerOutput struct{ Body AskAnswer }

type AskLibraryInput struct {
	Body struct {
		Question string `json:"question" minLength:"3" maxLength:"300" doc:"The question, in the person's own words."`
		Language string `json:"language,omitempty" required:"false" maxLength:"35" example:"en-GB" doc:"The app's language (BCP 47), for the words in parts. Absent: the server's."`
		Limit    int64  `json:"limit,omitempty" required:"false" minimum:"1" maximum:"200" default:"60" doc:"The most titles to send."`
	}
}

type FilterLibraryInput struct {
	Body struct {
		Question string    `json:"question,omitempty" required:"false" maxLength:"300" doc:"The question the filter came from, sent back in the answer."`
		Filter   AskFilter `json:"filter" doc:"The filter to run: an answer's, with a part taken off or changed."`
		Language string    `json:"language,omitempty" required:"false" maxLength:"35"`
		Limit    int64     `json:"limit,omitempty" required:"false" minimum:"1" maximum:"200" default:"60"`
	}
}

func registerAsk(h huma.API, _ Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "askLibrary",
		Method:      http.MethodPost,
		Path:        Prefix + "/ask",
		Summary:     "Ask the library a question in plain words",
		Description: "Sends the question, with the library's genres and content ratings, to a model on the key the person's calls use, and answers with what it was read as and the titles that fit, from what the person can see. Search offers it once a few words are typed; nothing is sent until the person presses it. A call that fails is outcome unclear with the failure and plain title matches, not an error. 403 ai-unavailable while the person has no Ask the library. From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *AskLibraryInput) (*AskAnswerOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("Ask the library")
	})

	huma.Register(h, huma.Operation{
		OperationID: "filterLibrary",
		Method:      http.MethodPost,
		Path:        Prefix + "/ask/filter",
		Summary:     "Run a filter an answer was read as, with a part taken off or changed",
		Description: "Calls no model and sends nothing: the titles that fit the filter, across the libraries the person can see, as askLibrary answers. 422 for a filter that names a genre, rating or person the library doesn't have. From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *FilterLibraryInput) (*AskAnswerOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("running a filter")
	})
}
