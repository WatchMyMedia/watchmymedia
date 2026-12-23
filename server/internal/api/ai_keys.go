package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/core"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/ai/provider"
	"watchmymedia/server/internal/events"
)

// A person's own AI key, and what they see of AI in Settings › You › AI.
// With ai_server.go this is the keys-and-core area's part of the API.
//
// A key comes in once, in the body of saveMyAIKey (or checkMyAIKey, which
// keeps nothing), and no reply ever carries one: its owner sees where it
// is from, its model, its last four characters and when it was added and
// last used. Nobody else sees any of that, admins included; an admin
// learns only that the person uses a key of their own. The server uses it
// only for calls its owner causes.

// AIKeysDeps are the services behind the keys, the switches, the access
// and the limits.
type AIKeysDeps struct {
	// Core is the Gateway with what Settings reads and changes of it: the
	// same value as AIDeps.Gateway on a running server. Nil is a server
	// built without one (a test of another area, the API document), where
	// AI is off and can't be turned on.
	Core *core.Service
}

// PublishAIChanged is what the core calls when what a person has of the AI
// features may have changed: ai.changed to that person's own devices, or
// to everyone for 0.
func PublishAIChanged(bus *events.Bus) func(userID int64) {
	return func(userID int64) {
		if bus == nil {
			return
		}
		e := events.Event{Type: AIChangedEvent, Data: AIChanged{}}
		if userID != 0 {
			e.To = &events.Audience{UserID: userID, Private: true}
		}
		bus.Publish(e)
	}
}

// AIChangedEvent is the ai.changed event.
const AIChangedEvent = "ai.changed"

// AIChanged is sent when what a person has of the AI features may have
// changed: to everyone when the server's switches, key or limit change, and
// to one person's own devices when their key, access or own switches do.
// Apps read getAI again.
type AIChanged struct{}

// AIModel is a model a key can use.
type AIModel struct {
	ID        string `json:"id" example:"claude-opus-5-5" doc:"The provider's name for the model: send it back as model."`
	Name      string `json:"name" example:"Claude Opus 5.5" doc:"The model as pages show it."`
	Suggested bool   `json:"suggested" doc:"The one to choose unless the key's owner prefers another: the provider's most capable general model."`
	Pictures  bool   `json:"pictures" doc:"It reads pictures. Without, questions while watching are answered from the subtitles alone."`
	Forms     bool   `json:"forms" doc:"It fills in forms, which Ask the library, Tonight and Fix matches need."`
	Note      string `json:"note,omitempty" required:"false" example:"Quicker, and about half the price a question." doc:"A line about the model, when the server has one."`
}

// AIKeyCheck is what checking a key found. Nothing is saved by a check,
// and asking a provider for its models costs nothing.
type AIKeyCheck struct {
	OK           bool      `json:"ok" doc:"The provider accepted the key, and models lists what it can use."`
	Provider     string    `json:"provider" doc:"anthropic, openai, google or compatible."`
	ProviderName string    `json:"providerName" example:"Anthropic"`
	Problem      string    `json:"problem,omitempty" required:"false" doc:"When not ok: refused (the provider doesn't know the key: deleted there, or copied with a character missing), no-credit (accepted, but it won't answer until credit is added), unreachable (the server couldn't reach the provider, or nothing answered at the address) or other. A plain string."`
	Detail       string    `json:"detail,omitempty" required:"false" doc:"Words for people about the problem. Never holds the key."`
	Models       []AIModel `json:"models" nullable:"false" doc:"The models the key can use, the suggested one first. Empty when not ok."`
}

// AIKey is a saved key as its owner sees it, or the server's key as an
// admin does. Never the key.
type AIKey struct {
	Provider     string     `json:"provider" doc:"anthropic, openai, google or compatible (the server's key only: another address, for a model an admin runs). A plain string."`
	ProviderName string     `json:"providerName" example:"Anthropic"`
	Model        string     `json:"model" example:"claude-opus-5-5"`
	ModelName    string     `json:"modelName" example:"Claude Opus 5.5"`
	Pictures     bool       `json:"pictures" doc:"The model reads pictures."`
	Forms        bool       `json:"forms" doc:"The model fills in forms."`
	Last4        string     `json:"last4" example:"7Q2f" doc:"The key's last four characters, all of it that is ever shown again. Empty for an address that takes no key."`
	Address      string     `json:"address,omitempty" required:"false" example:"http://10.0.0.20:11434/v1" doc:"compatible: the address the server calls."`
	AddedAt      time.Time  `json:"addedAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty" required:"false" doc:"When a call last used it. Absent until one has."`
	State        string     `json:"state" enum:"working,refused" doc:"refused: the provider refused it the last time it was used or checked, and the features that need it are off until it works; a person's own key is not replaced by the server's."`
	RefusedAt    *time.Time `json:"refusedAt,omitempty" required:"false" doc:"refused: when."`
	Refusal      string     `json:"refusal,omitempty" required:"false" doc:"refused: why, as checkMyAIKey's problem: refused, no-credit or other."`
}

// AIUseRow is calls counted together: one feature's, or a total.
type AIUseRow struct {
	Feature string   `json:"feature,omitempty" required:"false" doc:"The feature these calls were for, as getAI names them. Absent on a total."`
	Times   int64    `json:"times" doc:"Calls made, or for Fix matches the runs started."`
	Tokens  int64    `json:"tokens" doc:"Tokens read and written, the unit providers bill and limits count in."`
	CostUSD *float64 `json:"costUsd,omitempty" required:"false" doc:"About what they cost in US dollars, from the provider's listed prices for the model. An estimate: the provider's bill is the real figure. Absent when the model's price isn't known."`
}

// AIUse is one key's use in a month.
type AIUse struct {
	Month    string     `json:"month" example:"2026-12" doc:"The calendar month, YYYY-MM, in the server's time zone."`
	Features []AIUseRow `json:"features" nullable:"false" doc:"By feature, the most tokens first; features not used are left out."`
	Total    AIUseRow   `json:"total"`
}

// AIMySwitch is a person's own switch for one feature.
type AIMySwitch struct {
	Feature string `json:"feature" doc:"ask, recap, scene or tonight, as getAI names them."`
	On      bool   `json:"on" doc:"The person has it on. Tonight is off until they turn it on, because it sends what they watched; the others start on."`
	Sends   string `json:"sends" example:"your question, and this server's genres and ratings" doc:"What the feature sends to the provider, in English, to follow \"Sends\"."`
	NotSent string `json:"notSent,omitempty" required:"false" example:"titles or what you watched" doc:"What it never sends, to follow \"Never\"."`
}

// MyAI is Settings › You › AI for the signed-in person.
type MyAI struct {
	ai.Status
	OwnKeysAllowed bool         `json:"ownKeysAllowed" doc:"The person may add a key of their own: AI is on for the server, an admin allows own keys, and hasn't turned AI off for this person."`
	ServerKey      bool         `json:"serverKey" doc:"An admin lets this person use the server's key, and it has one: removing their own key returns them to it."`
	OwnKey         *AIKey       `json:"ownKey,omitempty" required:"false" doc:"The person's own key, when they have saved one; it stays stored, unused, while own keys are turned off."`
	Switches       []AIMySwitch `json:"switches" nullable:"false" doc:"The person's own switch for each feature they could have. Empty while AI is off for them."`
	Use            *AIUse       `json:"use,omitempty" required:"false" doc:"This month's use of their own key, by feature. Absent without one. Their use of the server's key is share."`
}

type MyAIOutput struct{ Body MyAI }

type UpdateMyAIInput struct {
	Body struct {
		Switches map[string]bool `json:"switches" doc:"The switches to change, by feature (ask, recap, scene, tonight): true on, false off. Features left out stay as they are."`
	}
}

// AIKeyBody is a key as it is typed in. The only place a person's key
// enters the server.
type AIKeyBody struct {
	Provider string `json:"provider" enum:"anthropic,openai,google" doc:"Where the key is from."`
	Key      string `json:"key" minLength:"8" maxLength:"512" doc:"The key, whole. It is never returned."`
}

type CheckMyAIKeyInput struct{ Body AIKeyBody }

type AIKeyCheckOutput struct{ Body AIKeyCheck }

type SaveMyAIKeyInput struct {
	Body struct {
		AIKeyBody
		Model string `json:"model" minLength:"1" maxLength:"128" doc:"The model to answer with, one of those checkMyAIKey listed for the key."`
	}
}

type AIModelBody struct {
	Model string `json:"model" minLength:"1" maxLength:"128" doc:"One of the models the saved key can use."`
}

type SetAIKeyModelInput struct{ Body AIModelBody }

type AIModelList struct {
	Models []AIModel `json:"models" nullable:"false"`
}

type AIModelListOutput struct{ Body AIModelList }

// forgetAIKey removes a person's own key, when they have one: an admin who
// sets someone's password must not gain their key with the account, and a
// deleted account leaves none behind. It is called before the password is
// set or the account deleted, and an error stops either.
func forgetAIKey(ctx context.Context, deps Deps, userID int64) error {
	if deps.AI.Keys.Core == nil {
		return nil
	}
	return deps.AI.Keys.Core.ForgetKey(ctx, userID)
}

// setAISwitch turns one of a person's own feature switches on or off, as
// updateMyAI does, and tells their devices (ai.changed). Tonight's own
// route (setTonight) turns its switch through it, so the switch is kept in
// one place.
func setAISwitch(ctx context.Context, deps Deps, userID int64, feature ai.Feature, on bool) error {
	c, err := aiCore(deps)
	if err != nil {
		return err
	}
	return aiCoreError(c.SetSwitches(ctx, userID, map[ai.Feature]bool{feature: on}))
}

// aiCore is the core, or the refusal of a server without one: AI is off.
func aiCore(deps Deps) (*core.Service, error) {
	if deps.AI.Keys.Core == nil {
		return nil, aiUnavailable(ai.ErrOff)
	}
	return deps.AI.Keys.Core, nil
}

// aiCoreError words the core's refusals of a change for the API: 403
// ai-unavailable for what the person may not do, 404 for no saved key or
// account, 409 while AI is off, 422 for what can't be saved as asked, and
// 502 when the provider couldn't be asked.
func aiCoreError(err error) error {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*ai.Error](err); ok && e.Reason.Unavailable() {
		return aiUnavailable(e)
	}
	if e, ok := errors.AsType[*core.Invalid](err); ok {
		return huma.Error422UnprocessableEntity(e.Message)
	}
	if e, ok := errors.AsType[*core.Unasked](err); ok {
		return otherService("the AI provider", huma.Error502BadGateway(e.Message))
	}
	switch {
	case errors.Is(err, core.ErrNoSavedKey):
		return huma.Error404NotFound("there is no saved key")
	case errors.Is(err, core.ErrNoAccount):
		return huma.Error404NotFound("user not found")
	case errors.Is(err, core.ErrAIOff):
		return huma.Error409Conflict("AI features are off on this server: turn them on first")
	}
	return err
}

// aiKeyInput is a typed key on its way to the core. The key's text goes no
// further in this package.
func aiKeyInput(providerName, key, address string) core.KeyInput {
	return core.KeyInput{Provider: ai.Provider(providerName), Key: keystore.NewSecret(key), Address: address}
}

// aiKeyOperations are the operations whose request carries a key.
var aiKeyOperations = map[string]bool{"checkMyAIKey": true, "saveMyAIKey": true, "checkServerAIKey": true, "saveServerAIKey": true, "turnOnAI": true}

// withoutKeyValues takes, out of the refusal of a request that carries a
// key, the values quoted back from it. huma repeats a value that fails the
// document's checks beside the reason (a key too long, a field it doesn't
// know, as a key sent under another name would be), and no reply carries
// a key, not even to the person who just sent it.
func withoutKeyValues(ctx huma.Context, errs []error) []error {
	if ctx == nil || ctx.Operation() == nil || !aiKeyOperations[ctx.Operation().OperationID] {
		return errs
	}
	out := make([]error, len(errs))
	for i, err := range errs {
		out[i] = err
		if d, ok := errors.AsType[*huma.ErrorDetail](err); ok {
			out[i] = &huma.ErrorDetail{Message: d.Message, Location: d.Location}
		}
	}
	return out
}

func aiModels(models []provider.Model) []AIModel {
	out := make([]AIModel, 0, len(models))
	for _, m := range models {
		out = append(out, AIModel{ID: m.ID, Name: m.Name, Suggested: m.Suggested, Pictures: m.Pictures, Forms: m.Forms, Note: m.Note})
	}
	return out
}

func aiKeyCheck(c core.Check) *AIKeyCheckOutput {
	return &AIKeyCheckOutput{Body: AIKeyCheck{OK: c.OK, Provider: string(c.Provider), ProviderName: c.Provider.Name(),
		Problem: c.Problem, Detail: c.Detail, Models: aiModels(c.Models)}}
}

func aiKey(k *core.KeyInfo) *AIKey {
	if k == nil {
		return nil
	}
	out := &AIKey{Provider: string(k.Provider), ProviderName: k.Provider.Name(), Model: k.Model, ModelName: k.ModelName,
		Pictures: k.Pictures, Forms: k.Forms, Last4: k.Last4, Address: k.Address, AddedAt: k.AddedAt.UTC(), State: "working"}
	if k.LastUsedAt != nil {
		t := k.LastUsedAt.UTC()
		out.LastUsedAt = &t
	}
	if k.RefusedAt != nil {
		t := k.RefusedAt.UTC()
		out.State, out.RefusedAt, out.Refusal = "refused", &t, k.Refusal
	}
	return out
}

func aiUseRow(r core.UseRow) AIUseRow {
	return AIUseRow{Feature: string(r.Feature), Times: r.Times, Tokens: r.Tokens, CostUSD: cents(r.Cost)}
}

func aiUseRows(rows []core.UseRow) []AIUseRow {
	out := make([]AIUseRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, aiUseRow(r))
	}
	return out
}

// cents rounds an estimate to the cent: it is no finer than that.
func cents(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := float64(int64(*v*100+0.5)) / 100
	return &c
}

// What each feature a person has a switch for sends to the provider of the
// key in use, and never does, in the person's own terms.
var aiMySends = map[ai.Feature][2]string{
	ai.Ask:     {"your question, and this server's genres and ratings", "titles or what you watched"},
	ai.Recap:   {"that show's description and cast, its episode summaries up to your place and the subtitles of the last episode you finished", "anything about you"},
	ai.Scene:   {"one frame of the picture, " + sceneSendsText, ""},
	ai.Tonight: {fmt.Sprintf("about %d titles you could watch, the last %d you watched with how long ago, and which of your last picks you didn't start", tonightShortlist, tonightFinished), "your name"},
}

// sceneSendsText is what a question while watching sends besides the
// frame: all of it, since the line is a promise about what leaves the
// server.
const sceneSendsText = "the title and its description, the subtitles up to that moment, the cast with who plays them, earlier episodes' summaries and your question"

// mySends is what a feature sends for the person, on the key in use for
// them: a question while watching takes a frame of the picture only to a
// model that reads pictures, so on one that doesn't, the line has none.
// Without a key in use it is what the feature sends where it can.
func mySends(f ai.Feature, key *ai.StatusKey) [2]string {
	if f == ai.Scene && key != nil && !key.Pictures {
		return [2]string{sceneSendsText, aiMySends[f][1]}
	}
	return aiMySends[f]
}

// myAI reads the person's AI page.
func myAI(ctx context.Context, deps Deps) (*MyAIOutput, error) {
	p, err := aiPerson(ctx)
	if err != nil {
		return nil, err
	}
	if deps.AI.Keys.Core == nil {
		return &MyAIOutput{Body: MyAI{Status: ai.OffStatus(), Switches: []AIMySwitch{}}}, nil
	}
	m, err := deps.AI.Keys.Core.Mine(ctx, p)
	if err != nil {
		return nil, err
	}
	out := MyAI{Status: m.Status, OwnKeysAllowed: m.OwnKeysAllowed, ServerKey: m.ServerKey, OwnKey: aiKey(m.OwnKey), Switches: make([]AIMySwitch, 0, len(m.Switches))}
	for _, sw := range m.Switches {
		words := mySends(sw.Feature, m.Status.Key)
		out.Switches = append(out.Switches, AIMySwitch{Feature: string(sw.Feature), On: sw.On, Sends: words[0], NotSent: words[1]})
	}
	if m.Use != nil {
		out.Use = &AIUse{Month: m.Use.Month, Features: aiUseRows(m.Use.Features), Total: aiUseRow(m.Use.Total)}
	}
	return &MyAIOutput{Body: out}, nil
}

func registerAIKeys(h huma.API, deps Deps) {
	me := func(id, method, path, summary, description string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary, Description: description + " From API level 44.", Tags: []string{aiTag}}
	}
	// mine runs a change to the signed-in person's own key or switches,
	// then answers with their page as it now stands.
	mine := func(ctx context.Context, change func(c *core.Service, userID int64) error) (*MyAIOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		c, err := aiCore(deps)
		if err != nil {
			return nil, err
		}
		if err := aiCoreError(change(c, u.ID)); err != nil {
			return nil, err
		}
		return myAI(ctx, deps)
	}

	huma.Register(h, me("getMyAI", http.MethodGet, "/me/ai", "The signed-in person's AI page",
		"What getAI says, with their own key as they may see it (never the key), their own switch for each feature with what it sends, and this month's use of their own key."),
		func(ctx context.Context, _ *struct{}) (*MyAIOutput, error) {
			return myAI(ctx, deps)
		})

	huma.Register(h, me("updateMyAI", http.MethodPut, "/me/ai", "Turn AI features on or off for yourself",
		"A switch applies at once on every device the person is signed in on, and sends ai.changed to them. Turning Tonight on is setTonight's work too; either does it."),
		func(ctx context.Context, in *UpdateMyAIInput) (*MyAIOutput, error) {
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			c, err := aiCore(deps)
			if err != nil {
				return nil, err
			}
			switches := make(map[ai.Feature]bool, len(in.Body.Switches))
			for f, on := range in.Body.Switches {
				switches[ai.Feature(f)] = on
			}
			// Tonight's switch has a row on Home behind it. Changed
			// here, the row follows as it does from its own route: on
			// places it and starts the day's picks, off takes it and its
			// picks away. A page that sends every switch back as it was
			// changes nothing of it.
			tonight, has := switches[ai.Tonight]
			if has {
				was, err := c.SwitchOn(ctx, u.ID, ai.Tonight)
				if err != nil {
					return nil, err
				}
				has = was != tonight
			}
			if err := aiCoreError(c.SetSwitches(ctx, u.ID, switches)); err != nil {
				return nil, err
			}
			if has {
				if err := turnTonight(ctx, deps, u, tonight); err != nil {
					return nil, err
				}
			}
			return myAI(ctx, deps)
		})

	huma.Register(h, me("checkMyAIKey", http.MethodPost, "/me/ai/key/check", "Check a key without saving it",
		"Asks the provider which models the key can use, which costs nothing, and saves nothing. A key the provider refuses is ok false with the problem, not an error. 403 ai-unavailable while the person may not add a key."),
		func(ctx context.Context, in *CheckMyAIKeyInput) (*AIKeyCheckOutput, error) {
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			c, err := aiCore(deps)
			if err != nil {
				return nil, err
			}
			if err := c.MayAddKey(ctx, u.ID); err != nil {
				return nil, aiCoreError(err)
			}
			check, err := c.CheckKey(ctx, aiKeyInput(in.Body.Provider, in.Body.Key, ""), false)
			if err != nil {
				return nil, aiCoreError(err)
			}
			return aiKeyCheck(check), nil
		})

	huma.Register(h, me("saveMyAIKey", http.MethodPut, "/me/ai/key", "Save your own key, with the model to use",
		"Checks the key once more, then keeps it for this person's questions only, in place of the server's key, and replaces one they had. No reply carries it again. 422 when the provider refuses it or the model isn't one it can use; 403 ai-unavailable while the person may not add a key. Sends ai.changed to the person."),
		func(ctx context.Context, in *SaveMyAIKeyInput) (*MyAIOutput, error) {
			return mine(ctx, func(c *core.Service, userID int64) error {
				return c.SaveOwnKey(ctx, userID, aiKeyInput(in.Body.Provider, in.Body.Key, ""), in.Body.Model)
			})
		})

	huma.Register(h, me("listMyAIKeyModels", http.MethodGet, "/me/ai/key/models", "The models your saved key can use",
		"For Change model: asks the provider with the saved key. 404 without a saved key; 502 when the provider can't be asked."),
		func(ctx context.Context, _ *struct{}) (*AIModelListOutput, error) {
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			c, err := aiCore(deps)
			if err != nil {
				return nil, err
			}
			models, err := c.KeyModels(ctx, &u.ID)
			if err != nil {
				return nil, aiCoreError(err)
			}
			return &AIModelListOutput{Body: AIModelList{Models: aiModels(models)}}, nil
		})

	huma.Register(h, me("setMyAIKeyModel", http.MethodPut, "/me/ai/key/model", "Choose another model for your saved key",
		"Keeps the key. 404 without a saved key; 422 for a model it can't use."),
		func(ctx context.Context, in *SetAIKeyModelInput) (*MyAIOutput, error) {
			return mine(ctx, func(c *core.Service, userID int64) error { return c.SetKeyModel(ctx, &userID, in.Body.Model) })
		})

	huma.Register(h, me("recheckMyAIKey", http.MethodPost, "/me/ai/key/recheck", "Check your saved key again",
		"After the provider refused it: asks the provider again, and the key works again when it answers. The reply's ownKey says how it went. 404 without a saved key."),
		func(ctx context.Context, _ *struct{}) (*MyAIOutput, error) {
			return mine(ctx, func(c *core.Service, userID int64) error { return c.RecheckKey(ctx, &userID) })
		})

	huma.Register(h, me("removeMyAIKey", http.MethodDelete, "/me/ai/key", "Remove your own key",
		"Deleted from the server at once. The person goes back to the server's key if an admin lets them use it; recaps already made, their Tonight picks and the month's totals stay. The key at the provider is not touched. 404 without a saved key. Sends ai.changed to the person."),
		func(ctx context.Context, _ *struct{}) (*MyAIOutput, error) {
			return mine(ctx, func(c *core.Service, userID int64) error { return c.RemoveKey(ctx, &userID) })
		})
}
