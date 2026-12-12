package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// Tonight: a row of picks from the library, each with a reason, that a
// person turns on for themselves, since it sends what they watched. Part
// of the viewers' area (ai_viewing.go).
//
// The row is a list of its own kind among the rows people arrange, so
// getHome sends it with the others and Edit rows places and removes it.
// Its picks are made at most once a day, on a day the person opens Home:
// Home is answered at once with the last picks, and tonight.changed
// follows when the new ones are in. The server chooses the shortlist the
// model picks from, out of what the person can see and hasn't finished,
// and drops any pick that isn't on it.

// TonightChangedEvent is the tonight.changed event.
const TonightChangedEvent = "tonight.changed"

// TonightChanged is sent to a person when their Tonight row has new picks,
// or was turned on or off. Read getHome, or getTonight, again.
type TonightChanged struct{}

// TonightAsk is a title the library lacks that the picks' taste suggests.
type TonightAsk struct {
	Requestable
	Reason string `json:"reason" doc:"Why it was suggested, at most 14 words, as plain text. Made by AI."`
}

// TonightRow is what a Tonight row carries beside its cards.
type TonightRow struct {
	State string `json:"state" enum:"off,offer,on,stale" doc:"off: the person has Tonight and it is off; nothing is drawn on Home (never on a row). offer: they have it, it is off and they haven't answered the offer: the row has no cards and style offer, and draws the offer to turn it on, with what it sends. on: the picks. stale: today's picks couldn't be made, and the last ones are kept: draw them with a line saying so, from failure."`
	// Day, Evening and PickedAt word "for Friday evening · picked today".
	Day         string       `json:"day,omitempty" required:"false" example:"2026-12-11" doc:"on, stale: the day the picks were made for, in the server's time zone."`
	Evening     bool         `json:"evening,omitempty" required:"false" doc:"They were picked for an evening."`
	PickedAt    *time.Time   `json:"pickedAt,omitempty" required:"false" doc:"When they were made."`
	Requestable []TonightAsk `json:"requestable" nullable:"false" doc:"Worth asking for: titles the library lacks, found on TMDB, with their request state. Empty unless requests are on for the person; never holds a title that is in the library or asked for by them already."`
	Failure     *AIFailure   `json:"failure,omitempty" required:"false" doc:"stale: why today's picks couldn't be made."`
}

// Tonight is the signed-in person's Tonight row on its own.
type Tonight struct {
	TonightRow
	ListID int64        `json:"listId,omitempty" required:"false" doc:"on, stale: the list the row is, as Edit rows names it (list:<id>)."`
	Picks  []BrowseItem `json:"picks" nullable:"false" doc:"The picks, each with its reason (BrowseItem.reason), in order: about twelve, all from what the person can see. Made by AI from what they finished lately and a shortlist the server chose."`
}

type TonightOutput struct{ Body Tonight }

type SetTonightInput struct {
	Body struct {
		On bool `json:"on" doc:"true: turn Tonight on, which places its row on Home; the first picks follow with tonight.changed. false: turn it off, or answer the offer with Not now: the row and its picks go, and the offer isn't made again."`
	}
}

func registerTonight(h huma.API, _ Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "getTonight",
		Method:      http.MethodGet,
		Path:        Prefix + "/me/tonight",
		Summary:     "The signed-in person's Tonight row: whether it is on, and its picks",
		Description: "Makes nothing and sends nothing; getHome carries the same row among the others, and is what starts a day's picks. 403 ai-unavailable while the person can't have Tonight (their own switch being off is state off or offer, not a refusal). From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *struct{}) (*TonightOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("Tonight")
	})

	huma.Register(h, huma.Operation{
		OperationID: "setTonight",
		Method:      http.MethodPut,
		Path:        Prefix + "/me/tonight",
		Summary:     "Turn the signed-in person's Tonight row on or off",
		Description: "The same switch as the person's tonight switch in updateMyAI, with the row's place on Home and the offer's answer. Turning it on sends, from then on and at most once a day, the last 30 titles the person finished and a shortlist of the library to a model, on the key the person's calls use. 403 ai-unavailable while the person can't have Tonight. From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *SetTonightInput) (*TonightOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("Tonight")
	})
}
