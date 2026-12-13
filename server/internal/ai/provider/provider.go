// Package provider talks to the AI providers for the Gateway: Anthropic
// through its Go SDK, OpenAI and any address in OpenAI's format through
// OpenAI's, Google over the REST API it documents (its Go library brings
// gRPC and Google Cloud sign-in into the binary for two requests).
//
// It does two things with a key: asks which models it can use, which costs
// nothing, and makes one call. A call is the server's instructions and the
// feature's input, in; text, or a form filled to a JSON Schema, out. The
// model is given no tools, no sampling settings and nothing to read but
// what is sent.
//
// A key is revealed only here, on its way into a request. Every error that
// leaves is an *Error whose words have had the key taken out; the client
// libraries' own errors, which hold the request, never leave.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/httpx"
	"watchmymedia/server/internal/integrations/apiclient"
)

// Credential is a key and where it is from.
type Credential struct {
	Provider ai.Provider
	Key      keystore.Secret
	// Address is, for ai.Compatible, the address that speaks OpenAI's
	// format, as ValidAddress returned it.
	Address string
}

// Model is a model a key can use.
type Model struct {
	ID   string
	Name string
	// Suggested marks the one to choose unless the key's owner prefers
	// another.
	Suggested bool
	Pictures  bool
	Forms     bool
	Note      string
	Price     *ai.Price
}

// Call is one question to a model.
type Call struct {
	Model        string
	Instructions string
	// Shared is input that repeats across calls, sent first so a provider
	// that caches can reuse it; Input follows it.
	Shared string
	Input  string
	// Picture is at most one JPEG.
	Picture []byte
	// Schema is the JSON Schema of the form to fill; empty asks for text.
	Schema json.RawMessage
	// MaxTokens caps what the model writes, its thinking included.
	MaxTokens int
	Effort    ai.Effort
	// CacheKey names the repeated input for a provider that routes by one.
	// It is sent hashed.
	CacheKey string
}

// Result is a model's answer.
type Result struct {
	// Text is the answer: plain text, or the filled form as JSON.
	Text  string
	Stop  ai.Stop
	Usage ai.Usage
}

// Kind says how a request to a provider failed.
type Kind string

const (
	// KindRefused: the provider doesn't accept the key.
	KindRefused Kind = "refused"
	// KindNoCredit: the key is known, and the provider won't answer until
	// its account has credit or its spending limit is raised.
	KindNoCredit Kind = "no-credit"
	// KindUnreachable: nothing answered, or not in time.
	KindUnreachable Kind = "unreachable"
	// KindBusy: the provider is limiting requests or overloaded.
	KindBusy Kind = "busy"
	// KindNoQuota: the key is known, and its plan has no use left for this
	// model: none at all, or none until a quota resets. Another model or a
	// change of plan may answer; asking again in a moment won't.
	KindNoQuota Kind = "no-quota"
	// KindDeclined: the provider declined to answer this request.
	KindDeclined Kind = "declined"
	// KindOther: anything else, such as a model the key can't use.
	KindOther Kind = "other"
)

// Error is a failed request. Detail is what the provider said, with the key
// taken out: for the log, and for an admin checking a key.
type Error struct {
	Kind   Kind
	Status int
	Detail string
}

func (e *Error) Error() string {
	s := "provider: " + string(e.Kind)
	if e.Status != 0 {
		s += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	return s
}

// KindOf is the kind of a failed request; KindOther for an error that is
// not this package's.
func KindOf(err error) Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	return KindOther
}

// Client makes the requests. The zero value is not ready: use New.
type Client struct {
	// HTTP makes every request. It refuses redirects to another host, so a
	// key is never sent on to one.
	HTTP *http.Client
	// Retries is how many times a request the provider was too busy for,
	// or that didn't connect, is tried again.
	Retries int
	// Pause is the wait before another try of a request to Google, times
	// the tries so far. The SDKs pace their own.
	Pause time.Duration
	// The providers' own addresses; tests point them at stand-ins.
	AnthropicURL string
	OpenAIURL    string
	GoogleURL    string
}

// New is a client for the providers' own addresses.
func New() *Client {
	return &Client{
		HTTP:         &http.Client{CheckRedirect: apiclient.SameHost},
		Retries:      1,
		Pause:        500 * time.Millisecond,
		AnthropicURL: "https://api.anthropic.com/",
		OpenAIURL:    "https://api.openai.com/v1/",
		GoogleURL:    "https://generativelanguage.googleapis.com/v1beta/",
	}
}

// Models asks the provider which models the key can use, the suggested one
// first. It costs nothing, and is how a key is checked.
func (c *Client) Models(ctx context.Context, cred Credential) ([]Model, error) {
	switch cred.Provider {
	case ai.Anthropic:
		return c.anthropicModels(ctx, cred)
	case ai.OpenAI, ai.Compatible:
		return c.openAIModels(ctx, cred)
	case ai.Google:
		return c.googleModels(ctx, cred)
	}
	return nil, &Error{Kind: KindOther, Detail: "unknown provider"}
}

// Ask makes one call. A provider that declined returns what the call used
// with an *Error of KindDeclined.
func (c *Client) Ask(ctx context.Context, cred Credential, call Call) (Result, error) {
	if call.Input == "" && call.Shared == "" {
		return Result{}, &Error{Kind: KindOther, Detail: "nothing to ask"}
	}
	switch cred.Provider {
	case ai.Anthropic:
		return c.anthropicAsk(ctx, cred, call)
	case ai.OpenAI, ai.Compatible:
		return c.openAIAsk(ctx, cred, call)
	case ai.Google:
		return c.googleAsk(ctx, cred, call)
	}
	return Result{}, &Error{Kind: KindOther, Detail: "unknown provider"}
}

// Find is the model with id among models.
func Find(models []Model, id string) (Model, bool) {
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// ValidAddress checks an address that speaks OpenAI's format and returns
// it as it is kept: http or https, a host, a path such as /v1, and nothing
// else. It may be on the server's own network, which is why only an admin
// sets one.
func ValidAddress(address string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https"):
		return "", errors.New("enter the address with http:// or https://, such as http://10.0.0.20:11434/v1")
	case u.User != nil:
		return "", errors.New("leave the user name and password out of the address")
	case u.RawQuery != "" || u.Fragment != "":
		return "", errors.New("leave everything after ? or # out of the address")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

// detail is a provider's or a library's words made safe to keep: the key
// taken out, URLs' queries redacted, and cut to a line.
func detail(cred Credential, text string) string {
	text = strings.Join(strings.Fields(cred.Key.Scrub(text)), " ")
	const limit = 300
	if len(text) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + "..."
	}
	return text
}

// transportError is a request that got no reply from the provider.
func transportError(ctx context.Context, cred Credential, err error) *Error {
	var netErr net.Error
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		// Whoever asked went away: an app that stopped waiting, or a
		// page that was closed. The provider may have been about to answer.
		return &Error{Kind: KindUnreachable, Detail: "the app stopped waiting before the answer came"}
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || (errors.As(err, &netErr) && netErr.Timeout()):
		return &Error{Kind: KindUnreachable, Detail: "no answer in time"}
	case errors.As(err, new(*url.Error)) || errors.As(err, &netErr):
		return &Error{Kind: KindUnreachable, Detail: detail(cred, httpx.Redact(err).Error())}
	}
	return &Error{Kind: KindOther, Detail: detail(cred, httpx.Redact(err).Error())}
}

// statusKind sorts a refusal by its HTTP status, for what the providers
// have in common.
func statusKind(status int) Kind {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return KindRefused
	case status == http.StatusPaymentRequired:
		return KindNoCredit
	case status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500:
		return KindBusy
	}
	return KindOther
}

// wait pauses before another try, or returns false when ctx ends first.
func (c *Client) wait(ctx context.Context, try int) bool {
	t := time.NewTimer(time.Duration(try+1) * c.Pause)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// formAsWritten is a form's schema to send as its own bytes, so its parts
// reach the provider in the order they were written. A model fills a form
// in that order: a form that asks for what was seen before the verdict
// gets an answer that was thought through, and one read into a map first
// goes out with its parts sorted by name, the verdict wherever its name
// happens to fall.
func formAsWritten(schema json.RawMessage) (json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(schema, &object); err != nil || object == nil {
		return nil, &Error{Kind: KindOther, Detail: "the form's schema is not a JSON object"}
	}
	return schema, nil
}
