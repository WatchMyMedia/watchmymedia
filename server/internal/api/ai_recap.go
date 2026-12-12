package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// Recap: a show's story so far, up to the last episode the person
// finished. Part of the viewers' area (ai_viewing.go).
//
// The server sends only the summaries of the episodes at or before the
// person's place, in the order Continue watching uses; later episodes are
// never sent. A recap is kept by show, episode and language, and shown to
// everyone at that place, whoever's key made it.

// RecapChangedEvent is the recap.changed event.
const RecapChangedEvent = "recap.changed"

// RecapChanged is sent to the people waiting for a show's recap when it is
// ready or couldn't be made. Read getShowRecap again.
type RecapChanged struct {
	ShowID int64 `json:"showId"`
}

// RecapEpisode names an episode of the show a recap is about.
type RecapEpisode struct {
	EpisodeID     int64  `json:"episodeId"`
	SeasonNumber  int64  `json:"seasonNumber"`
	EpisodeNumber int64  `json:"episodeNumber"`
	Title         string `json:"title"`
}

// ShowRecap is a show's recap for the signed-in person.
type ShowRecap struct {
	State string `json:"state" enum:"none,making,ready,failed" doc:"none: not made yet for the person's place: offer the button, when upTo is set. making: someone's request is making it now; recap.changed follows. ready: story and lastTime are set. failed: the last try couldn't make it, and failure says why."`
	// UpTo is the person's place.
	UpTo          *RecapEpisode `json:"upTo,omitempty" required:"false" doc:"The last episode the person finished, in the order Continue watching uses: the recap goes up to it and no further. Absent when they have finished none, and then there is no recap to offer."`
	Summaries     int64         `json:"summaries" doc:"How many episode summaries the recap is, or would be, made from: those at or before upTo."`
	LastWatchedAt *time.Time    `json:"lastWatchedAt,omitempty" required:"false" doc:"When the person last watched the show; make the button stand out after two weeks."`
	Story         string        `json:"story,omitempty" required:"false" doc:"ready: the story so far, about 120 words, as plain text. Made by AI from the episode summaries up to upTo, in language."`
	LastTime      string        `json:"lastTime,omitempty" required:"false" doc:"ready: what happened in upTo itself, about 40 words, as plain text."`
	Language      string        `json:"language,omitempty" required:"false" example:"en" doc:"ready: the language it is in."`
	MadeAt        *time.Time    `json:"madeAt,omitempty" required:"false"`
	Failure       *AIFailure    `json:"failure,omitempty" required:"false" doc:"failed: why. Nothing was saved."`
}

type ShowRecapOutput struct{ Body ShowRecap }

type ShowRecapInput struct {
	ID       int64  `path:"id" doc:"Show ID."`
	Language string `query:"language" required:"false" maxLength:"35" example:"en-GB" doc:"The language to read it in, as the app's (BCP 47). Absent: the server's."`
}

type ReportShowRecapInput struct {
	ID   int64 `path:"id" doc:"Show ID."`
	Body struct {
		Kind     string `json:"kind" enum:"spoiler,mistake" doc:"spoiler: it gives away something after the person's place; mistake: it says something wrong."`
		Note     string `json:"note,omitempty" required:"false" maxLength:"500" doc:"What is wrong, in the person's words."`
		Language string `json:"language,omitempty" required:"false" maxLength:"35" doc:"The language of the recap they read."`
	}
}

func registerRecap(h huma.API, _ Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "getShowRecap",
		Method:      http.MethodGet,
		Path:        Prefix + "/shows/{id}/recap",
		Summary:     "A show's recap up to the person's place, and whether it is made",
		Description: "Makes nothing and sends nothing. 403 ai-unavailable while the person has no Recap; 404 for a show they can't see. From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *ShowRecapInput) (*ShowRecapOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("Recap")
	})

	huma.Register(h, huma.Operation{
		OperationID: "makeShowRecap",
		Method:      http.MethodPost,
		Path:        Prefix + "/shows/{id}/recap",
		Summary:     "Make a show's recap up to the person's place",
		Description: "Returns the one kept for the show, episode and language when there is one; else sends the episode summaries up to the person's place to a model, on the key the person's calls use, and waits for the answer, a few seconds. A call that fails is state failed with the failure, not an error. A person who left the page gets recap.changed when it ends. 403 ai-unavailable while the person has no Recap; 404 for a show they can't see; 409 when they have finished no episode of it. From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *ShowRecapInput) (*ShowRecapOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("Recap")
	})

	huma.Register(h, huma.Operation{
		OperationID:   "reportShowRecap",
		Method:        http.MethodPost,
		Path:          Prefix + "/shows/{id}/recap/report",
		Summary:       "Report a spoiler or a mistake in a show's recap",
		Description:   "Throws the kept recap for the person's place away, so the next ask makes it again, and tells admins as a reported problem does. 404 for a show they can't see or with no recap at their place. From API level 44.",
		Tags:          []string{aiTag},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, _ *ReportShowRecapInput) (*struct{}, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("reporting a recap")
	})
}
