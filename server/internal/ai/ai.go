// Package ai is the one place the server's features ask an AI model
// through. A feature says whom a call is for, which feature it is and what
// to ask; the Gateway decides whose key pays for it, refuses what the
// switches, the person's access and the limits don't allow, makes the call
// and counts it. No feature talks to a provider, and no key leaves the
// Gateway: not in a reply, an error or a log line.
//
// Whose key a call uses, for the person it is for:
//
//  1. AI features off for the server, the feature off, or off for this
//     person: no call (ErrOff, ErrFeatureOff, ErrNoAccess, ErrTurnedOff).
//  2. The person has a key of their own: that key, always, and only for
//     calls that person causes. If the provider refuses it, the call fails
//     (ErrKeyRefused); the server's key is never used in its place.
//  3. The server has a key and an admin lets this person use it: the
//     server's key, within its monthly limit and the person's share of it
//     (ErrLimit).
//  4. Otherwise ErrNoKey.
//
// The two admin features, Match and Explain, follow the same order for the
// admin who acts.
//
// This file is shared by every feature: change it only by adding to it.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Feature is one of the AI features. Each has its own switch, says what it
// sends, and is counted apart.
type Feature string

const (
	// Match is Fix matches: proposals for unmatched and wrongly matched
	// files, on a library's Unmatched page. Admins only.
	Match Feature = "match"
	// Explain is Why a play stuttered: a play in Activity explained from
	// its own log lines. Admins only.
	Explain Feature = "explain"
	// Ask is Ask the library: a question in words read as a filter.
	Ask Feature = "ask"
	// Recap is a show's story so far, up to the person's place.
	Recap Feature = "recap"
	// Tonight is Tonight's picks, with a reason each, and titles worth
	// requesting. Each person turns it on for themselves.
	Tonight Feature = "tonight"
	// Scene is questions about what is on screen while watching.
	Scene Feature = "scene"
)

// Features lists every feature, in the order Settings shows them.
var Features = []Feature{Match, Explain, Ask, Recap, Scene, Tonight}

// Valid reports whether f is one of Features.
func (f Feature) Valid() bool { return slices.Contains(Features, f) }

// AdminOnly reports whether only admins have the feature.
func (f Feature) AdminOnly() bool { return f == Match || f == Explain }

// Person is whom a call is for: the signed-in person who pressed something,
// or the person whose Tonight is being made in the background. Their limits
// are the feature's to apply before it builds the request.
type Person struct {
	ID int64
	// Admin is true for an admin acting as one on this request (the API's
	// effectiveAdmin), which the admin features need.
	Admin bool
}

// Effort is how hard the model works on a request, where the provider lets
// it be chosen.
type Effort string

const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
)

// Request is one call to a model.
type Request struct {
	// Instructions are the server's own words: what to do, and what not
	// to. Never anything from a file, a subtitle, TMDB or a person.
	Instructions string
	// Input is what the model works on: a question, file names, subtitles,
	// summaries, log lines. It is untrusted, and is sent as data apart
	// from the instructions.
	Input string
	// Picture is at most one picture, a JPEG, for a model that reads them
	// (Key.Pictures). A request with one to a model that doesn't fails
	// with ErrUnsupported.
	Picture []byte
	// Schema, when set, is the JSON Schema the answer fills; the filled
	// form is Reply.Form, and Reply.Text is empty. A model that can't fill
	// one fails with ErrUnsupported.
	Schema json.RawMessage
	// MaxTokens caps the answer; zero leaves it to the Gateway.
	MaxTokens int
	// Effort is how hard the model works; empty leaves it to the Gateway.
	Effort Effort
	// Language is the language to answer in (BCP 47, such as en-GB); empty
	// is the server's.
	Language string
	// CacheKey names input that repeats across calls, such as one
	// episode's subtitles asked about again within minutes, so a provider
	// that caches can reuse what was sent. Empty caches nothing.
	CacheKey string
	// Shared is the input that repeats, apart from what changes: one
	// episode's subtitles and cast in Shared, the question in Input. It is
	// sent before Input, as data as Input is, and is what a provider's
	// cache keeps between calls with the same CacheKey; the same text in
	// Input would be read anew with every question. Empty, the call is
	// Input alone.
	Shared string
	// Run names the run a call belongs to (one Find matches run), so use
	// counts runs, and an admin's runs don't count against their share.
	Run string
}

// Reply is a model's answer.
type Reply struct {
	// Text is the answer when the request had no Schema: plain text, shown
	// as text, never as markup or a link.
	Text string
	// Form is the filled form when the request had a Schema. The feature
	// checks it against what it sent before it uses any of it.
	Form json.RawMessage
	// Stop is why the answer ended.
	Stop Stop
	// Usage is what the call used, as counted.
	Usage Usage
	// Key is the key and model that answered.
	Key Key
}

// Stop is why an answer ended.
type Stop string

const (
	// StopEnd is a whole answer.
	StopEnd Stop = "end"
	// StopLength is an answer cut at MaxTokens.
	StopLength Stop = "length"
)

// Usage is the tokens one call used.
type Usage struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
}

// Tokens is every token the call used, the unit limits count in.
func (u Usage) Tokens() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Whose says whose key a call uses.
type Whose string

const (
	// Own is the person's own key.
	Own Whose = "own"
	// Server is the server's key, which an admin entered.
	Server Whose = "server"
)

// Provider is where a key is from.
type Provider string

const (
	Anthropic Provider = "anthropic"
	OpenAI    Provider = "openai"
	Google    Provider = "google"
	// Compatible is another address that speaks the OpenAI format, for a
	// model an admin runs themselves. Only the server's key can be one.
	Compatible Provider = "compatible"
)

// Providers lists the providers a key can be from.
var Providers = []Provider{Anthropic, OpenAI, Google, Compatible}

// Name is the provider's name as pages show it.
func (p Provider) Name() string {
	switch p {
	case Anthropic:
		return "Anthropic"
	case OpenAI:
		return "OpenAI"
	case Google:
		return "Google"
	case Compatible:
		// Only the server's key is ever at another address, so the model
		// there is the server's, also to the people who use it and don't
		// run it.
		return "this server's own model"
	}
	return string(p)
}

// Key is a key and model a call would use or used: never the key itself.
type Key struct {
	Whose    Whose
	Provider Provider
	// Model is the provider's name for the model, ModelName the one pages
	// show.
	Model     string
	ModelName string
	// Pictures and Forms are what the model can do: read a picture, fill a
	// form to a schema.
	Pictures bool
	Forms    bool
	// Price is the provider's listed price for the model, when known.
	Price *Price
}

// Price is a model's listed price in US dollars per million tokens. Costs
// worked out from it are estimates: the provider's bill is the real figure.
type Price struct {
	InputPerMillion      float64
	OutputPerMillion     float64
	CacheReadPerMillion  float64
	CacheWritePerMillion float64
}

// Cost estimates what u cost at p, in US dollars.
func (p Price) Cost(u Usage) float64 {
	return (float64(u.InputTokens)*p.InputPerMillion + float64(u.OutputTokens)*p.OutputPerMillion +
		float64(u.CacheReadTokens)*p.CacheReadPerMillion + float64(u.CacheWriteTokens)*p.CacheWritePerMillion) / 1e6
}

// Gateway is the one place a feature asks a model through. The real one
// keeps the keys, the switches, the access and the limits; Off is the one
// to use while AI is not built in, and aitest has a stand-in for tests.
type Gateway interface {
	// Ask makes one call for p and feature f, on the key p's calls use,
	// and counts it. It fails with an *Error: before any call when the
	// switches, the access, the key or the limit don't allow one, and
	// after it when the provider refuses the key, fails or declines.
	Ask(ctx context.Context, p Person, f Feature, r Request) (Reply, error)
	// Ready says, without calling a provider, which key a call for p and f
	// would use now, or the error Ask would return before calling. A
	// feature calls it to word what a run would send and cost, and to
	// refuse early.
	Ready(ctx context.Context, p Person, f Feature) (Key, error)
	// Status is what p has of the AI features now, for apps' entry points
	// (getAI, and getMe's user.ai).
	Status(ctx context.Context, p Person) (Status, error)
}

// Reason says why a feature can't be used, or why a call failed.
type Reason string

const (
	// ReasonOff: AI features are off for this server.
	ReasonOff Reason = "off"
	// ReasonFeatureOff: an admin turned this feature off.
	ReasonFeatureOff Reason = "feature-off"
	// ReasonNoAccess: an admin gave this person no AI features.
	ReasonNoAccess Reason = "no-access"
	// ReasonAdminOnly: the feature is for admins.
	ReasonAdminOnly Reason = "admin-only"
	// ReasonTurnedOff: the person turned the feature off for themselves;
	// Tonight starts that way until they turn it on.
	ReasonTurnedOff Reason = "turned-off"
	// ReasonNoKey: no key this person may use: none of their own, and no
	// server key they are allowed.
	ReasonNoKey Reason = "no-key"
	// ReasonOwnKeysOff: the person may use only their own key, and an
	// admin turned people's own keys off.
	ReasonOwnKeysOff Reason = "own-keys-off"
	// ReasonKeyRefused: the provider refused the key in use (deleted
	// there, or out of credit). A person's own key is not replaced by the
	// server's.
	ReasonKeyRefused Reason = "key-refused"
	// ReasonUnsupported: the model in use can't do what the request needs:
	// read a picture or fill a form.
	ReasonUnsupported Reason = "unsupported"
	// ReasonLimit: the server's key reached its monthly limit, or the
	// person their share of it, until the month turns.
	ReasonLimit Reason = "limit"
	// ReasonProvider: the provider failed or didn't answer in time.
	ReasonProvider Reason = "provider"
	// ReasonDeclined: the provider declined to answer this request.
	ReasonDeclined Reason = "declined"
)

// Error is why the Gateway made no call or the call failed. Its words never
// hold a key: a provider's error is stripped of it before it is wrapped.
type Error struct {
	Reason Reason
	// Key is the key the call used or would have used, when there was one.
	Key *Key
	// Until is, for ReasonLimit, when the features work again: the start
	// of next month.
	Until time.Time
	// Detail is words for people, a whole sentence (Sentence), such as
	// "Anthropic didn't answer in time.".
	Detail string
	// Err is the cause, for the log.
	Err error
}

func (e *Error) Error() string {
	s := "ai: " + string(e.Reason)
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// Sentence is words for people as one shape: a capital first and a full
// stop last. A failure's detail often starts with a provider's name, and
// "this server's own model" is one, so whoever makes a detail passes it through
// here, and so does whatever hands one to an app.
func Sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[size:]
	if !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "!") && !strings.HasSuffix(s, "?") {
		s += "."
	}
	return s
}

// IsSentence says whether s is in the shape Sentence gives.
func IsSentence(s string) bool { return s != "" && Sentence(s) == s }

// Is matches another *Error of the same reason, so errors.Is(err, ErrLimit)
// holds for any limit reached.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Reason == e.Reason
}

// The errors Ask and Ready return, one a reason; match them with errors.Is.
var (
	ErrOff         = &Error{Reason: ReasonOff}
	ErrFeatureOff  = &Error{Reason: ReasonFeatureOff}
	ErrNoAccess    = &Error{Reason: ReasonNoAccess}
	ErrAdminOnly   = &Error{Reason: ReasonAdminOnly}
	ErrTurnedOff   = &Error{Reason: ReasonTurnedOff}
	ErrNoKey       = &Error{Reason: ReasonNoKey}
	ErrOwnKeysOff  = &Error{Reason: ReasonOwnKeysOff}
	ErrKeyRefused  = &Error{Reason: ReasonKeyRefused}
	ErrUnsupported = &Error{Reason: ReasonUnsupported}
	ErrLimit       = &Error{Reason: ReasonLimit}
	ErrProvider    = &Error{Reason: ReasonProvider}
	ErrDeclined    = &Error{Reason: ReasonDeclined}
)

// ReasonOf is err's reason, when it is an *Error.
func ReasonOf(err error) (Reason, bool) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Reason, true
	}
	return "", false
}

// Unavailable reports whether r means the feature can't be used at all for
// the person until something changes in Settings: the entry point should
// not be there. The other reasons are a call that failed, which an app
// shows in place (the limit, a refused key, the provider failing or
// declining).
func (r Reason) Unavailable() bool {
	switch r {
	case ReasonOff, ReasonFeatureOff, ReasonNoAccess, ReasonAdminOnly, ReasonTurnedOff, ReasonNoKey, ReasonOwnKeysOff, ReasonUnsupported:
		return true
	}
	return false
}

// State is a person's AI state as their Settings › AI page heads it.
type State string

const (
	// StateOwn: the person's own key is in use and works.
	StateOwn State = "own"
	// StateFailing: the person's own key is in use and the provider
	// refused it; the features are off for them until it works.
	StateFailing State = "failing"
	// StateServer: the server's key is in use for them.
	StateServer State = "server"
	// StateNone: AI is on, but they have no key they may use; they can add
	// their own.
	StateNone State = "none"
	// StateOff: AI features are off for this server.
	StateOff State = "off"
	// StateNoAccess: an admin turned AI features off for this person.
	StateNoAccess State = "noaccess"
)

// Status is what one person has of the AI features: the reply of getAI,
// and getMe's user.ai while AI is on for the server.
type Status struct {
	State State `json:"state" doc:"own (their own key, working), failing (their own key, refused by the provider: the features are off for them until it works), server (the server's key), none (AI is on and they have no key they may use: offer Add your key), off (AI features are off on this server), noaccess (an admin turned them off for this person). A plain string: treat one you don't know as off."`
	// Key is the key in use for the person, never the key itself.
	Key *StatusKey `json:"key,omitempty" required:"false" doc:"The key in use for the person, in states own, failing and server. Absent otherwise."`
	// Features says, for each feature, whether its entry point shows.
	Features []FeatureStatus `json:"features" nullable:"false" doc:"Every feature, whether the person has it and why not. Leave out the entry point of a feature that isn't available, and of one you don't know."`
	// Share is the person's share of the server's key, while they use it.
	Share *Share `json:"share,omitempty" required:"false" doc:"While the person uses the server's key: how much of their monthly share is used. Absent on their own key, which has no share."`
	// Admin names an admin, for words such as "Ask Robin".
	Admin string `json:"admin,omitempty" required:"false" doc:"The name of the admin who manages AI on this server, for words such as \"Robin hasn't shared the server's key with you\". Absent when there is none to name."`
}

// StatusKey is a key in use as people may see it: never the key, and for
// the server's key nothing but its provider and model.
type StatusKey struct {
	Whose        string `json:"whose" enum:"own,server" doc:"own: the person's own key; server: the server's key."`
	Provider     string `json:"provider" doc:"anthropic, openai, google or compatible (another address an admin set). A plain string."`
	ProviderName string `json:"providerName" example:"Anthropic" doc:"The provider as pages show it."`
	Model        string `json:"model" example:"claude-opus-5-5" doc:"The provider's name for the model."`
	ModelName    string `json:"modelName" example:"Claude Opus 5.5" doc:"The model as pages show it."`
	Pictures     bool   `json:"pictures" doc:"The model reads pictures. Without, questions while watching are answered from the subtitles alone, and say so."`
}

// FeatureStatus is one feature for one person.
type FeatureStatus struct {
	Feature   string `json:"feature" doc:"match (Fix matches, admins), explain (Why a play stuttered, admins), ask (Ask the library), recap (Recap), scene (questions while watching) or tonight (Tonight). A plain string: skip one you don't know."`
	Available bool   `json:"available" doc:"The person has it: show its entry point."`
	// Reason is why not, when not.
	Reason string `json:"reason,omitempty" required:"false" doc:"Why it isn't available: off (AI is off for the server), feature-off (an admin turned this feature off), no-access (an admin gave this person no AI features), admin-only, turned-off (the person turned it off; Tonight starts so, and Home offers to turn it on), no-key, own-keys-off (their own key only, and own keys are turned off), key-refused, unsupported (the model in use can't do it). A plain string."`
	// Until is set while the limit is reached: the entry point stays, and
	// asking says the features are paused until then.
	Until *time.Time `json:"until,omitempty" required:"false" doc:"Set while the server's key or the person's share of it is used up: available stays true, and a question answers with failure limit until this time."`
}

// Share is a person's share of the server's key this month.
type Share struct {
	UsedPercent int       `json:"usedPercent" minimum:"0" doc:"How much of their monthly share is used, 0 to 100. At 100 the features pause for them until until."`
	Until       time.Time `json:"until" doc:"When the month turns and the share starts again."`
}

// Off is a Gateway with AI turned off: no call is made, and every feature
// is unavailable for everyone. It stands in until the real Gateway is
// wired, and wherever a server is built without one.
type Off struct{}

func (Off) Ask(context.Context, Person, Feature, Request) (Reply, error) { return Reply{}, ErrOff }

func (Off) Ready(context.Context, Person, Feature) (Key, error) { return Key{}, ErrOff }

func (Off) Status(context.Context, Person) (Status, error) { return OffStatus(), nil }

// OffStatus is the status of a person while AI is off for the server.
func OffStatus() Status {
	s := Status{State: StateOff, Features: make([]FeatureStatus, 0, len(Features))}
	for _, f := range Features {
		s.Features = append(s.Features, FeatureStatus{Feature: string(f), Reason: string(ReasonOff)})
	}
	return s
}
