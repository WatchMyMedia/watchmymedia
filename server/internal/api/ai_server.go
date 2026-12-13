package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/core"
)

// AI on this server, for admins: the master switch, the server's key, a
// switch per feature, each person's access, people's own keys, the monthly
// limit and use. With ai_keys.go this is the keys-and-core area's part of
// the API.
//
// Everything is off until an admin turns AI on (turnOnAI), and nothing is
// sent anywhere until someone then asks for something. Turning on, and
// saving, replacing or removing the server's key, ask for the password
// again away from home (requireConfirmed). Of a person who uses their own
// key an admin learns only that they do: not the provider, the model or
// their use.

// AIFeatureSwitch is a feature's switch for the whole server.
type AIFeatureSwitch struct {
	Feature string `json:"feature" doc:"match, explain, ask, recap, scene or tonight, as getAI names them."`
	On      bool   `json:"on" doc:"The feature is on for the people who have AI features."`
	Admins  bool   `json:"admins" doc:"It is for admins only (match, explain)."`
	Sends   string `json:"sends" example:"file and folder names, file dates and lengths, TMDB's candidates and episode lists" doc:"What the feature sends to the provider of the key in use, in English, to follow \"Sends\"."`
	NotSent string `json:"notSent" example:"watch history, people's names, addresses" doc:"What it never sends, to follow \"Never\"."`
}

// AIPerson is one account's AI access, as an admin sees it.
type AIPerson struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	IsAdmin bool   `json:"isAdmin"`
	Limited bool   `json:"limited" doc:"An admin has limited what the person can watch. Such accounts start with no AI features."`
	Access  string `json:"access" enum:"none,own,server" doc:"What an admin allows the person: none (no AI features), own (their own key only), server (the server's key too; their own, once they add one, is used instead). Admins start on server, accounts with limits on none, everyone else on own."`
	// OwnKey is all an admin learns of a person's own key.
	OwnKey bool `json:"ownKey" doc:"The person uses a key of their own. That is all an admin can see of it: their use isn't counted here."`
	// Share is the person's use of the server's key this month.
	Share *ai.Share `json:"share,omitempty" required:"false" doc:"How much of their monthly share of the server's key the person has used. Absent for a person who doesn't use the server's key."`
}

// AILimit is the server key's monthly limit, counted in tokens.
type AILimit struct {
	MonthlyTokens  int64      `json:"monthlyTokens" minimum:"0" doc:"The most the server's key may use in a calendar month, in tokens; 0 is no limit. At the limit, features on the server's key pause until the month turns."`
	SharePercent   int        `json:"sharePercent" minimum:"1" maximum:"100" doc:"The most one person may use of the monthly limit, as a percentage. Runs an admin starts don't count against a share."`
	MonthlyCostUSD *float64   `json:"monthlyCostUsd,omitempty" required:"false" doc:"About what the monthly limit costs in US dollars, from the provider's listed prices for the server key's model. An estimate. Absent with no limit, no key, or a model whose price isn't known."`
	UsedTokens     int64      `json:"usedTokens" doc:"Tokens the server's key has used this month."`
	UsedCostUSD    *float64   `json:"usedCostUsd,omitempty" required:"false" doc:"About what they cost. An estimate."`
	ReachedAt      *time.Time `json:"reachedAt,omitempty" required:"false" doc:"When the limit was reached this month: the server key's features are paused until until."`
	Until          time.Time  `json:"until" doc:"When the month turns and the count starts again."`
}

// AIPersonUse is one person's use of the server's key in a month.
type AIPersonUse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Runs is apart, since runs don't count against the admin's share.
	Runs     *AIUseRow  `json:"runs,omitempty" required:"false" doc:"Admins: the Fix matches runs they started (times is the number of runs), which don't count against a share. Absent when they started none."`
	Other    AIUseRow   `json:"other" doc:"Everything else they asked, which counts against their share."`
	Share    *ai.Share  `json:"share,omitempty" required:"false" doc:"How much of their share other has used."`
	Features []AIUseRow `json:"features" nullable:"false" doc:"The same use by feature, runs included."`
}

// AIServerUse is the server key's use in a month. People who use their own
// key aren't in it: their use is theirs alone to see.
type AIServerUse struct {
	Month  string        `json:"month" example:"2026-12" doc:"The calendar month, YYYY-MM, in the server's time zone."`
	People []AIPersonUse `json:"people" nullable:"false" doc:"Each person who used the server's key that month, the most tokens first."`
	Total  AIUseRow      `json:"total"`
}

// AIKept is what stays stored when AI is turned off.
type AIKept struct {
	OwnKeys int64 `json:"ownKeys" doc:"People's own keys stored on the server, which stay, unused, until their owners remove them."`
	Recaps  int64 `json:"recaps" doc:"Recaps already made, which stay."`
}

// ServerAI is Settings › Server › AI.
type ServerAI struct {
	On             bool              `json:"on" doc:"AI features are on for this server. Off, which is how every server starts, nothing is sent to any AI service and no one can add a key."`
	TurnedOnAt     *time.Time        `json:"turnedOnAt,omitempty" required:"false"`
	Key            *AIKey            `json:"key,omitempty" required:"false" doc:"The server's key, never the key itself. Absent with none: people use keys of their own, and the admin features use the acting admin's own key."`
	OwnKeysAllowed bool              `json:"ownKeysAllowed" doc:"People may add keys of their own. Turned off, their keys stop being used and stay stored until their owners remove them."`
	Features       []AIFeatureSwitch `json:"features" nullable:"false" doc:"Every feature with its switch and what it sends, in the order Settings shows them. While AI is off: as turning it on would start them."`
	People         []AIPerson        `json:"people" nullable:"false" doc:"Every account with its access. While AI is off: as turning it on would start them."`
	Limit          AILimit           `json:"limit"`
	Use            AIServerUse       `json:"use" doc:"The server key's use this month."`
	Kept           AIKept            `json:"kept" doc:"What turning AI off leaves stored."`
	UnmatchedFiles int64             `json:"unmatchedFiles" doc:"Files waiting on libraries' Unmatched pages, for which Find matches can propose a match."`
}

type ServerAIOutput struct{ Body ServerAI }

// ServerAIKeyBody is the server's key as it is typed in.
type ServerAIKeyBody struct {
	Provider string `json:"provider" enum:"anthropic,openai,google,compatible" doc:"Where the key is from. compatible is another address that speaks the OpenAI format, for a model the admin runs; only the server's key can be one, so no account can point the server at a machine on its network."`
	Key      string `json:"key,omitempty" required:"false" maxLength:"512" doc:"The key, whole. It is never returned. Needed for all but a compatible address that takes none."`
	Address  string `json:"address,omitempty" required:"false" maxLength:"512" example:"http://10.0.0.20:11434/v1" doc:"compatible: the address to call, with its port. Not for the others."`
}

type CheckServerAIKeyInput struct{ Body ServerAIKeyBody }

// ServerAIKeyWithModel is the server's key with the model to answer with.
type ServerAIKeyWithModel struct {
	ServerAIKeyBody
	Model string `json:"model" minLength:"1" maxLength:"128" doc:"The model to answer with, one of those checkServerAIKey listed. One model answers everything on the key."`
}

type SaveServerAIKeyInput struct{ Body ServerAIKeyWithModel }

// AIAccessBody sets one person's access.
type AIAccessBody struct {
	UserID int64  `json:"userId"`
	Access string `json:"access" enum:"none,own,server"`
}

// AILimitBody sets the server key's limit.
type AILimitBody struct {
	MonthlyTokens int64 `json:"monthlyTokens" minimum:"0" doc:"Tokens a calendar month; 0 is no limit."`
	SharePercent  int   `json:"sharePercent" minimum:"1" maximum:"100" doc:"The most one person may use of it, as a percentage."`
}

type TurnOnAIInput struct {
	Body struct {
		Features       []string              `json:"features" nullable:"false" doc:"The features to turn on, as getAI names them; the others start off."`
		Key            *ServerAIKeyWithModel `json:"key,omitempty" required:"false" doc:"The server's key, checked first with checkServerAIKey, saved only if everything else is. Absent: no server key, and only people who add their own get the features."`
		OwnKeysAllowed bool                  `json:"ownKeysAllowed" doc:"People may add keys of their own."`
		People         []AIAccessBody        `json:"people,omitempty" required:"false" nullable:"false" doc:"Each person's access. People left out start as low as makes sense: admins on server, accounts with limits on none, everyone else on own."`
		Limit          *AILimitBody          `json:"limit,omitempty" required:"false" doc:"The server key's limit. Absent: 5 million tokens a month, 20% a person."`
	}
}

type UpdateServerAIInput struct {
	Body struct {
		Features       map[string]bool `json:"features,omitempty" required:"false" doc:"Feature switches to change, by feature: true on, false off. Features left out stay as they are."`
		OwnKeysAllowed *bool           `json:"ownKeysAllowed,omitempty" required:"false"`
		Limit          *AILimitBody    `json:"limit,omitempty" required:"false"`
	}
}

type AIPersonOutput struct{ Body AIPerson }

type SetUserAIInput struct {
	ID   int64 `path:"id" doc:"The account."`
	Body struct {
		Access string `json:"access" enum:"none,own,server"`
	}
}

type ServerAIUseInput struct {
	Month string `query:"month" required:"false" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" example:"2026-12" doc:"The calendar month, YYYY-MM; absent for this month."`
}

type ServerAIUseOutput struct{ Body AIServerUse }

// What each feature sends to the provider of the key in use, and never
// does, as an admin reads it before turning the feature on. The features
// are held to these lines: one that sends more has to change them first.
var aiSends = map[ai.Feature][2]string{
	ai.Match:   {"file and folder names, file dates and lengths, TMDB's candidates and episode lists", "watch history, people's names, addresses"},
	ai.Explain: {"one play's record and log lines, the file's name and format, the device's model", "addresses, tokens, folder paths, the person's name"},
	ai.Ask:     {"the question, and this server's genres and ratings", "titles, watch history"},
	ai.Recap:   {"one show's description and cast, its episode summaries up to the person's place and the subtitles of the last episode they finished", "anything about the person"},
	ai.Scene:   {"one frame of the picture, the title and its description, the subtitles up to that moment, the cast with who plays them, earlier summaries and the question", "anything about the person"},
	ai.Tonight: {fmt.Sprintf("about %d titles with a line each, the last %d titles the person watched with how long ago, and which of their last picks they didn't start", tonightShortlist, tonightFinished), "the person's name, the rest of the library"},
}

// The limit a server starts with: 5 million tokens a month, a fifth of it
// a person.
const (
	aiDefaultMonthlyTokens = 5_000_000
	aiDefaultSharePercent  = 20
)

// adminAICore is the core for the admin's settings, or the refusal of a
// server built without one.
func adminAICore(deps Deps) (*core.Service, error) {
	if deps.AI.Keys.Core == nil {
		return nil, huma.Error503ServiceUnavailable("AI features aren't set up on this server")
	}
	return deps.AI.Keys.Core, nil
}

func aiPersonOf(p core.Person) AIPerson {
	return AIPerson{ID: p.ID, Name: p.Name, IsAdmin: p.Admin, Limited: p.Limited, Access: p.Access, OwnKey: p.OwnKey, Share: p.Share}
}

func aiServerUse(u core.ServerUse) AIServerUse {
	out := AIServerUse{Month: u.Month, People: make([]AIPersonUse, 0, len(u.People)), Total: aiUseRow(u.Total)}
	for _, p := range u.People {
		person := AIPersonUse{ID: p.ID, Name: p.Name, Other: aiUseRow(p.Other), Share: p.Share, Features: aiUseRows(p.Features)}
		if p.Runs != nil {
			runs := aiUseRow(*p.Runs)
			person.Runs = &runs
		}
		out.People = append(out.People, person)
	}
	return out
}

func aiLimitInput(l *AILimitBody) *core.LimitInput {
	if l == nil {
		return nil
	}
	return &core.LimitInput{MonthlyTokens: l.MonthlyTokens, SharePercent: l.SharePercent}
}

// serverAI reads the admin's AI page.
func serverAI(ctx context.Context, deps Deps) (*ServerAIOutput, error) {
	c, err := adminAICore(deps)
	if err != nil {
		return nil, err
	}
	sv, err := c.Server(ctx)
	if err != nil {
		return nil, err
	}
	out := ServerAI{
		On: sv.On, Key: aiKey(sv.Key), OwnKeysAllowed: sv.OwnKeysAllowed,
		Features: make([]AIFeatureSwitch, 0, len(sv.Features)), People: make([]AIPerson, 0, len(sv.People)),
		Limit: AILimit{MonthlyTokens: sv.Limit.MonthlyTokens, SharePercent: sv.Limit.SharePercent, MonthlyCostUSD: cents(sv.Limit.MonthlyCost),
			UsedTokens: sv.Limit.UsedTokens, UsedCostUSD: cents(sv.Limit.UsedCost), Until: sv.Limit.Until.UTC()},
		Use:  aiServerUse(sv.Use),
		Kept: AIKept{OwnKeys: sv.OwnKeys},
	}
	if sv.TurnedOnAt != nil {
		t := sv.TurnedOnAt.UTC()
		out.TurnedOnAt = &t
	}
	if sv.Limit.ReachedAt != nil {
		t := sv.Limit.ReachedAt.UTC()
		out.Limit.ReachedAt = &t
	}
	for _, f := range sv.Features {
		words := aiSends[f.Feature]
		out.Features = append(out.Features, AIFeatureSwitch{Feature: string(f.Feature), On: f.On, Admins: f.Feature.AdminOnly(), Sends: words[0], NotSent: words[1]})
	}
	for _, p := range sv.People {
		out.People = append(out.People, aiPersonOf(p))
	}
	if out.Kept.Recaps, err = recapsKept(ctx, deps); err != nil {
		return nil, err
	}
	// The files on libraries' Unmatched pages: present, not a trailer,
	// not set aside, and still without a match.
	waiting, err := deps.Queries.CountMediaFilesByMatch(ctx)
	if err != nil {
		return nil, err
	}
	for _, w := range waiting {
		out.UnmatchedFiles += w.Count
	}
	return &ServerAIOutput{Body: out}, nil
}

func registerServerAI(h huma.API, deps Deps) {
	admin := func(id, method, path, summary, description string) huma.Operation {
		return adminOp(h, huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary + " (admin)", Description: description + " From API level 44.", Tags: []string{aiTag}})
	}
	// change runs an admin's change, then answers with the page as it now
	// stands.
	change := func(ctx context.Context, do func(c *core.Service) error) (*ServerAIOutput, error) {
		c, err := adminAICore(deps)
		if err != nil {
			return nil, err
		}
		if err := aiCoreError(do(c)); err != nil {
			return nil, err
		}
		return serverAI(ctx, deps)
	}

	huma.Register(h, admin("getServerAI", http.MethodGet, "/settings/ai", "AI on this server",
		"The master switch, the server's key (never the key itself), each feature's switch with what it sends, every account's access, whether people may add their own keys, the monthly limit and this month's use of the server's key. While AI is off, features and people are as turning it on would start them, for the steps that turn it on."),
		func(ctx context.Context, _ *struct{}) (*ServerAIOutput, error) {
			return serverAI(ctx, deps)
		})

	huma.Register(h, admin("turnOnAI", http.MethodPost, "/settings/ai/on", "Turn AI features on for this server",
		"The last of the steps that turn AI on: the features, the server's key or none, who can use them and the limit, saved together or not at all. Nothing is sent to a provider by turning on but the check of the key. Away from trusted networks requires HTTPS and password confirmation (403 confirm-password). 422 when the provider refuses the key. Sends ai.changed to everyone."),
		func(ctx context.Context, in *TurnOnAIInput) (*ServerAIOutput, error) {
			if err := requireConfirmed(ctx, deps, "turnOnAI", nil); err != nil {
				return nil, err
			}
			on := core.TurnOnInput{OwnKeysAllowed: in.Body.OwnKeysAllowed,
				Limit: &core.LimitInput{MonthlyTokens: aiDefaultMonthlyTokens, SharePercent: aiDefaultSharePercent}}
			for _, f := range in.Body.Features {
				on.Features = append(on.Features, ai.Feature(f))
			}
			for _, p := range in.Body.People {
				on.People = append(on.People, core.PersonAccess{UserID: p.UserID, Access: p.Access})
			}
			if in.Body.Limit != nil {
				on.Limit = aiLimitInput(in.Body.Limit)
			}
			if k := in.Body.Key; k != nil {
				key := aiKeyInput(k.Provider, k.Key, k.Address)
				on.Key, on.Model = &key, k.Model
			}
			return change(ctx, func(c *core.Service) error { return c.TurnOn(ctx, on) })
		})

	huma.Register(h, admin("turnOffAI", http.MethodPost, "/settings/ai/off", "Turn AI features off for this server",
		"Nothing more is sent from the server to any AI service, starting now, and the features leave every app. Nothing is deleted: the server's key and people's own stay stored and unused, and recaps and applied matches stay, so turning on again needs no setup. Sends ai.changed to everyone."),
		func(ctx context.Context, _ *struct{}) (*ServerAIOutput, error) {
			return change(ctx, func(c *core.Service) error { return c.TurnOff(ctx) })
		})

	huma.Register(h, admin("updateServerAI", http.MethodPut, "/settings/ai", "Change feature switches, own keys and the limit",
		"A switch saves at once. Turning own keys off stops people's keys being used and removes none. 409 while AI is off: turn it on first. Sends ai.changed to everyone."),
		func(ctx context.Context, in *UpdateServerAIInput) (*ServerAIOutput, error) {
			update := core.UpdateInput{OwnKeysAllowed: in.Body.OwnKeysAllowed, Limit: aiLimitInput(in.Body.Limit)}
			if len(in.Body.Features) > 0 {
				update.Features = make(map[ai.Feature]bool, len(in.Body.Features))
				for f, on := range in.Body.Features {
					update.Features[ai.Feature(f)] = on
				}
			}
			return change(ctx, func(c *core.Service) error { return c.Update(ctx, update) })
		})

	huma.Register(h, admin("checkServerAIKey", http.MethodPost, "/settings/ai/key/check", "Check a key for the server without saving it",
		"Asks the provider, or the address, which models the key can use, which costs nothing, and saves nothing. A key that is refused, or an address where nothing answers, is ok false with the problem, not an error."),
		func(ctx context.Context, in *CheckServerAIKeyInput) (*AIKeyCheckOutput, error) {
			c, err := adminAICore(deps)
			if err != nil {
				return nil, err
			}
			check, err := c.CheckKey(ctx, aiKeyInput(in.Body.Provider, in.Body.Key, in.Body.Address), true)
			if err != nil {
				return nil, aiCoreError(err)
			}
			return aiKeyCheck(check), nil
		})

	huma.Register(h, admin("saveServerAIKey", http.MethodPut, "/settings/ai/key", "Save or replace the server's key",
		"Checks the key once more, then keeps it; no reply carries it again. Away from trusted networks requires HTTPS and password confirmation (403 confirm-password). 422 when it is refused or the model isn't one it can use; 409 while AI is off, where turnOnAI saves the key. Sends ai.changed to everyone."),
		func(ctx context.Context, in *SaveServerAIKeyInput) (*ServerAIOutput, error) {
			if err := requireConfirmed(ctx, deps, "saveServerAIKey", nil); err != nil {
				return nil, err
			}
			key := aiKeyInput(in.Body.Provider, in.Body.Key, in.Body.Address)
			return change(ctx, func(c *core.Service) error { return c.SaveServerKey(ctx, key, in.Body.Model) })
		})

	huma.Register(h, admin("listServerAIKeyModels", http.MethodGet, "/settings/ai/key/models", "The models the server's key can use",
		"For Change model: asks the provider with the saved key. 404 without a server key; 502 when the provider can't be asked."),
		func(ctx context.Context, _ *struct{}) (*AIModelListOutput, error) {
			c, err := adminAICore(deps)
			if err != nil {
				return nil, err
			}
			models, err := c.KeyModels(ctx, nil)
			if err != nil {
				return nil, aiCoreError(err)
			}
			return &AIModelListOutput{Body: AIModelList{Models: aiModels(models)}}, nil
		})

	huma.Register(h, admin("setServerAIKeyModel", http.MethodPut, "/settings/ai/key/model", "Choose another model for the server's key",
		"Keeps the key. 404 without a server key; 422 for a model it can't use. Sends ai.changed to everyone, since what the model can do may differ."),
		func(ctx context.Context, in *SetAIKeyModelInput) (*ServerAIOutput, error) {
			return change(ctx, func(c *core.Service) error { return c.SetKeyModel(ctx, nil, in.Body.Model) })
		})

	huma.Register(h, admin("recheckServerAIKey", http.MethodPost, "/settings/ai/key/recheck", "Check the server's saved key again",
		"After the provider refused it: asks the provider again, and the key works again when it answers. The reply's key says how it went. 404 without a server key."),
		func(ctx context.Context, _ *struct{}) (*ServerAIOutput, error) {
			return change(ctx, func(c *core.Service) error { return c.RecheckKey(ctx, nil) })
		})

	huma.Register(h, admin("removeServerAIKey", http.MethodDelete, "/settings/ai/key", "Remove the server's key",
		"Deleted at once. People with their own keys carry on; everyone else loses the features. Away from trusted networks requires HTTPS and password confirmation (403 confirm-password). 404 without a server key. Sends ai.changed to everyone."),
		func(ctx context.Context, _ *struct{}) (*ServerAIOutput, error) {
			if err := requireConfirmed(ctx, deps, "removeServerAIKey", nil); err != nil {
				return nil, err
			}
			return change(ctx, func(c *core.Service) error { return c.RemoveKey(ctx, nil) })
		})

	huma.Register(h, admin("getServerAIUse", http.MethodGet, "/settings/ai/use", "The server key's use in a month",
		"By person and feature. People who use their own key aren't listed."),
		func(ctx context.Context, in *ServerAIUseInput) (*ServerAIUseOutput, error) {
			c, err := adminAICore(deps)
			if err != nil {
				return nil, err
			}
			use, err := c.ServerUseIn(ctx, in.Month)
			if err != nil {
				return nil, aiCoreError(err)
			}
			return &ServerAIUseOutput{Body: aiServerUse(use)}, nil
		})

	huma.Register(h, admin("getUserAI", http.MethodGet, "/users/{id}/ai", "One person's AI access",
		"Their access, whether they use a key of their own (all an admin learns of it), and their share of the server's key. 404 for no such account."),
		func(ctx context.Context, in *UserIDInput) (*AIPersonOutput, error) {
			c, err := adminAICore(deps)
			if err != nil {
				return nil, err
			}
			p, err := c.Person(ctx, in.ID)
			if err != nil {
				return nil, aiCoreError(err)
			}
			return &AIPersonOutput{Body: aiPersonOf(p)}, nil
		})

	huma.Register(h, admin("setUserAI", http.MethodPut, "/users/{id}/ai", "Set one person's AI access",
		"none, own or server. Their own key, when they have one, is never removed by this: on none it stops being used. 404 for no such account. Sends ai.changed to the person."),
		func(ctx context.Context, in *SetUserAIInput) (*AIPersonOutput, error) {
			c, err := adminAICore(deps)
			if err != nil {
				return nil, err
			}
			if err := c.SetAccess(ctx, in.ID, in.Body.Access); err != nil {
				return nil, aiCoreError(err)
			}
			p, err := c.Person(ctx, in.ID)
			if err != nil {
				return nil, aiCoreError(err)
			}
			return &AIPersonOutput{Body: aiPersonOf(p)}, nil
		})
}
