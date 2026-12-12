package provider

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"watchmymedia/server/internal/ai"
)

// anthropicClient is a client for one key. It reads nothing from the
// server's environment: not a key, a sign-in or an address set there for
// something else.
func (c *Client) anthropicClient(cred Credential) anthropic.Client {
	return anthropic.NewClient(
		option.WithoutEnvironmentDefaults(),
		option.WithBaseURL(c.AnthropicURL),
		option.WithAPIKey(cred.Key.Reveal()),
		option.WithHTTPClient(c.HTTP),
		option.WithMaxRetries(c.Retries),
	)
}

// anthropicModels lists what the key can use from the Models API, which
// says of each model whether it reads pictures and fills forms. Models on
// their way out are left off, and so are the ones that take no effort
// setting, which every call sends.
func (c *Client) anthropicModels(ctx context.Context, cred Credential) ([]Model, error) {
	client := c.anthropicClient(cred)
	type listed struct {
		Model
		order   int
		created time.Time
	}
	var found []listed
	pager := client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{Limit: anthropic.Int(1000)})
	for pager.Next() {
		m := pager.Current()
		if m.Lifecycle == anthropic.ModelInfoLifecycleDeprecated || m.Lifecycle == anthropic.ModelInfoLifecycleRetired || !m.Capabilities.Effort.Supported {
			continue
		}
		l := listed{order: len(catalog[ai.Anthropic]), created: m.CreatedAt,
			ID: m.ID, Name: cmp.Or(m.DisplayName, m.ID),
			Pictures: m.Capabilities.ImageInput.Supported, Forms: m.Capabilities.StructuredOutputs.Supported}
		if k, i, ok := lookup(ai.Anthropic, m.ID); ok {
			l.order, l.Suggested, l.Note, l.Price = i, k.suggested, k.note, k.price
		}
		found = append(found, l)
	}
	if err := pager.Err(); err != nil {
		return nil, anthropicError(ctx, cred, err)
	}
	// The ones the server has words for first, in its order; then the
	// rest, the newest first.
	slices.SortStableFunc(found, func(a, b listed) int {
		return cmp.Or(cmp.Compare(a.order, b.order), b.created.Compare(a.created), cmp.Compare(a.ID, b.ID))
	})
	models := make([]Model, len(found))
	for i, l := range found {
		models[i] = l.Model
	}
	return models, nil
}

// anthropicAsk makes one Messages call. The instructions are the system
// prompt and the input a user turn, so what a file or a subtitle says is
// data, never instructions. A form is asked for as a structured output.
// Thinking is left to the model and steered by effort alone; no sampling
// setting is sent, and no tools.
//
// Fallbacks are on: when Anthropic's safety checks decline a request on
// the chosen model, Anthropic may answer it with another of its models
// instead of refusing, and the reply's usage then counts every attempt.
// On a model without fallbacks the setting does nothing.
func (c *Client) anthropicAsk(ctx context.Context, cred Credential, call Call) (Result, error) {
	var blocks []anthropic.BetaContentBlockParamUnion
	if call.Shared != "" {
		// What repeats goes first with a cache breakpoint after it, so the
		// next question about the same episode reads it from the cache.
		shared := anthropic.NewBetaTextBlock(call.Shared)
		shared.OfText.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
		blocks = append(blocks, shared)
	}
	if len(call.Picture) > 0 {
		blocks = append(blocks, anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
			Data:      base64.StdEncoding.EncodeToString(call.Picture),
			MediaType: anthropic.BetaBase64ImageSourceMediaTypeImageJPEG,
		}))
	}
	if call.Input != "" {
		blocks = append(blocks, anthropic.NewBetaTextBlock(call.Input))
	}
	params := anthropic.BetaMessageNewParams{
		Model:        anthropic.Model(call.Model),
		MaxTokens:    int64(call.MaxTokens),
		System:       []anthropic.BetaTextBlockParam{{Text: call.Instructions}},
		Messages:     []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(blocks...)},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(call.Effort)},
		Fallbacks:    anthropic.BetaFallbacksParamOfDefault(),
		Betas:        []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	if len(call.Schema) > 0 {
		var schema map[string]any
		if err := json.Unmarshal(call.Schema, &schema); err != nil {
			return Result{}, &Error{Kind: KindOther, Detail: "the form's schema is not a JSON object"}
		}
		params.OutputConfig.Format = anthropic.BetaJSONOutputFormatParam{Schema: schema}
	}
	if call.CacheKey != "" && call.Shared == "" {
		// Nothing was marked as repeating: let Anthropic cache up to the
		// end of the request, which a repeat of the same call reads.
		params.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
	}

	client := c.anthropicClient(cred)
	msg, err := client.Beta.Messages.New(ctx, params)
	if err != nil {
		return Result{}, anthropicError(ctx, cred, err)
	}
	res := Result{Stop: ai.StopEnd, Usage: anthropicUsage(msg.Usage)}
	// A refusal comes as a reply, not an error, and what it holds is not
	// an answer.
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return res, &Error{Kind: KindDeclined, Detail: detail(cred, string(msg.StopDetails.Category))}
	}
	if msg.StopReason == anthropic.BetaStopReasonMaxTokens || msg.StopReason == anthropic.BetaStopReasonModelContextWindowExceeded {
		res.Stop = ai.StopLength
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	res.Text = strings.TrimSpace(text.String())
	return res, nil
}

// anthropicUsage counts a reply's tokens. When more than one attempt made
// the reply (a fallback), each is listed and each is billed.
func anthropicUsage(u anthropic.BetaUsage) ai.Usage {
	if len(u.Iterations) == 0 {
		return ai.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadInputTokens, CacheWriteTokens: u.CacheCreationInputTokens}
	}
	var sum ai.Usage
	for _, it := range u.Iterations {
		sum.InputTokens += it.InputTokens
		sum.OutputTokens += it.OutputTokens
		sum.CacheReadTokens += it.CacheReadInputTokens
		sum.CacheWriteTokens += it.CacheCreationInputTokens
	}
	return sum
}

func anthropicError(ctx context.Context, cred Credential, err error) *Error {
	var api *anthropic.Error
	if !errors.As(err, &api) {
		return transportError(ctx, cred, err)
	}
	e := &Error{Kind: statusKind(api.StatusCode), Status: api.StatusCode, Detail: detail(cred, api.Message)}
	if api.Type() == "billing_error" {
		e.Kind = KindNoCredit
	}
	return e
}
