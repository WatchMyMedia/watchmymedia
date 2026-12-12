package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/auth"
)

// The AI features are three areas, each with its own files here, its own
// queries and its own packages, so they are built and changed apart:
//
//   - keys and the core (ai_keys.go, ai_server.go): a person's own key,
//     the server's key, the switches, each person's access, the limit and
//     use. The Gateway behind them is internal/ai's.
//   - matching and a play's log (ai_matching.go, ai_playlog.go): the record
//     of match changes and undo, the server's checks of matched files, the
//     evidence, Find matches and its proposals; a play's log lines and
//     Explain this play.
//   - what viewers see (ai_recap.go, ai_ask.go, library_filters.go,
//     ai_tonight.go, ai_scene.go): Recap, Ask the library and the library
//     filters it reads with, Tonight, and questions while watching.
//
// This file is what they share: change it only by adding to it.

// AIDeps are the AI features' services. Each area's own are in its file.
type AIDeps struct {
	// Gateway is the one place a feature asks a model through; nil is
	// ai.Off.
	Gateway ai.Gateway
	// Keys, Matching and Viewing are each area's services
	// (AIKeysDeps in ai_keys.go, AIMatchingDeps in ai_matching.go,
	// AIViewingDeps in ai_viewing.go).
	Keys     AIKeysDeps
	Matching AIMatchingDeps
	Viewing  AIViewingDeps
}

func (d *AIDeps) defaults() {
	if d.Gateway == nil {
		d.Gateway = ai.Off{}
	}
	d.Viewing.defaults()
}

// Tags of the AI operations.
const (
	aiTag       = "ai"
	matchingTag = "matching"
)

func registerAI(h huma.API, r chi.Router, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "getAI",
		Method:      http.MethodGet,
		Path:        Prefix + "/ai",
		Summary:     "Which AI features the signed-in person has",
		Description: "For apps' entry points: each feature, whether the person has it and why not, and the key in use for them (never the key itself). Off on a server where an admin hasn't turned AI features on, which is the default. getMe carries the same as user.ai while AI is on. From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body ai.Status }, error) {
		p, err := aiPerson(ctx)
		if err != nil {
			return nil, err
		}
		s, err := deps.AI.Gateway.Status(ctx, p)
		if err != nil {
			return nil, err
		}
		return &struct{ Body ai.Status }{Body: s}, nil
	})
	registerAIKeys(h, deps)
	registerServerAI(h, deps)
	registerMatching(h, deps)
	registerPlayLog(h, deps)
	registerRecap(h, deps)
	registerAsk(h, deps)
	registerTonight(h, deps)
	registerScene(h, r, deps)
}

// aiPerson is the signed-in person as a Gateway call names them.
func aiPerson(ctx context.Context) (ai.Person, error) {
	u, err := currentUser(ctx)
	if err != nil {
		return ai.Person{}, err
	}
	return ai.Person{ID: u.ID, Admin: effectiveAdmin(ctx, u)}, nil
}

// aiStatusFor is what getMe and the auth status carry as user.ai: the
// person's AI status while AI is on for the server, and nothing while it is
// off, so a released app sees the reply it always did. A status that can't
// be read leaves it out rather than fail the sign-in.
func aiStatusFor(ctx context.Context, deps Deps, u auth.User) *ai.Status {
	s, err := deps.AI.Gateway.Status(ctx, ai.Person{ID: u.ID, Admin: effectiveAdmin(ctx, u)})
	if err != nil {
		deps.Log.WarnContext(ctx, "could not read the person's AI status", "user_id", u.ID, "err", err)
		return nil
	}
	if s.State == ai.StateOff {
		return nil
	}
	return &s
}

// AIFailure is why an AI answer couldn't be made, in a reply that shows it
// in place (a recap, an answer while watching, an explanation, Ask, a Find
// matches run).
type AIFailure struct {
	Reason       string     `json:"reason" doc:"limit (the server's key, or the person's share of it, is used up until until), key-refused (the provider refused the key in use), provider (the provider failed or didn't answer in time), declined (the provider declined to answer this). A plain string: show a general failure for one you don't know."`
	Whose        string     `json:"whose,omitempty" required:"false" enum:"own,server" doc:"Whose key the call used: own or server."`
	Provider     string     `json:"provider,omitempty" required:"false" doc:"anthropic, openai, google or compatible. A plain string."`
	ProviderName string     `json:"providerName,omitempty" required:"false" example:"Anthropic" doc:"The provider as pages show it, for words such as \"Anthropic didn't answer\"."`
	Until        *time.Time `json:"until,omitempty" required:"false" doc:"limit: when the month turns and answers work again."`
	Detail       string     `json:"detail,omitempty" required:"false" doc:"Words for people about what went wrong. Never holds a key."`
}

// aiOutcome sorts an error from the Gateway or a feature's service: a
// failed call (the limit, a refused key, the provider failing or
// declining) comes back as a failure to show in place, with a nil error; a
// feature the person can't use at all is a 403 refusal of type
// ai-unavailable, after which an app reads getAI again and leaves the entry
// point out; any other error is returned as it is.
func aiOutcome(err error) (*AIFailure, error) {
	e, ok := errors.AsType[*ai.Error](err)
	if !ok {
		return nil, err
	}
	if e.Reason.Unavailable() {
		return nil, aiUnavailable(e)
	}
	f := &AIFailure{Reason: string(e.Reason), Detail: e.Detail}
	if e.Key != nil {
		f.Whose, f.Provider, f.ProviderName = string(e.Key.Whose), string(e.Key.Provider), e.Key.Provider.Name()
	}
	if !e.Until.IsZero() {
		until := e.Until.UTC()
		f.Until = &until
	}
	return f, nil
}

// aiUnavailable is the refusal of a feature the person can't use, with the
// reason in its words.
func aiUnavailable(e *ai.Error) error {
	words := map[ai.Reason]string{
		ai.ReasonOff:         "AI features are off on this server",
		ai.ReasonFeatureOff:  "an admin turned this AI feature off",
		ai.ReasonNoAccess:    "an admin turned AI features off for your account",
		ai.ReasonAdminOnly:   "this AI feature is for admins",
		ai.ReasonTurnedOff:   "you turned this AI feature off",
		ai.ReasonNoKey:       "there is no AI key you can use: add your own in Settings",
		ai.ReasonOwnKeysOff:  "an admin turned people's own AI keys off",
		ai.ReasonUnsupported: "the AI model in use can't do this",
	}[e.Reason]
	if words == "" {
		words = "this AI feature isn't available: " + string(e.Reason)
	}
	return problem(http.StatusForbidden, aiUnavailableType, words)
}

// notBuilt is the answer of an AI operation whose work isn't built yet.
func notBuilt(what string) error {
	return problem(http.StatusNotImplemented, notBuiltType, what+" is not built on this server yet")
}
