package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"

	"watchmymedia/server/internal/ai"
)

// openAIOptions are a client's settings for one key: OpenAI's own address,
// or for ai.Compatible the address an admin set, which may take no key.
// The services are made from these alone, not from openai.NewClient, which
// would add a key, an address and headers from the server's environment.
func (c *Client) openAIOptions(cred Credential) []option.RequestOption {
	base := c.OpenAIURL
	if cred.Provider == ai.Compatible {
		base = cred.Address
	}
	opts := []option.RequestOption{
		option.WithBaseURL(base),
		option.WithHTTPClient(c.HTTP),
		option.WithMaxRetries(c.Retries),
	}
	if !cred.Key.Empty() {
		opts = append(opts, option.WithAPIKey(cred.Key.Reveal()))
	}
	return opts
}

// openAIModels lists what the key can use, as OpenAI lists it for the key:
// every GPT model that answers the way the server asks, the ones the
// server has words for first and then any newer, so a model OpenAI adds is
// offered without a new server. OpenAI's list is ids alone, speech and
// picture models among them, which openAIAnswers leaves out. An address in
// OpenAI's format offers whatever it lists: the server can't tell what
// those can do, so each is taken to fill forms and not to read pictures.
func (c *Client) openAIModels(ctx context.Context, cred Credential) ([]Model, error) {
	service := openai.NewModelService(c.openAIOptions(cred)...)
	made := map[string]int64{}
	var ids []string
	pager := service.ListAutoPaging(ctx)
	for pager.Next() {
		if m := pager.Current(); m.ID != "" {
			ids = append(ids, m.ID)
			made[m.ID] = m.Created
		}
	}
	if err := pager.Err(); err != nil {
		return nil, openAIError(ctx, cred, err)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if cred.Provider == ai.Compatible {
		var models []Model
		for _, id := range ids {
			models = append(models, Model{ID: id, Name: id, Forms: true,
				Note: "Not checked: the server can't tell what this model can do."})
		}
		return models, nil
	}
	var found []listed
	for _, id := range ids {
		// A dated copy is the same model as the name it is listed beside.
		if base := datedCopy.ReplaceAllString(id, ""); base != id && slices.Contains(ids, base) {
			continue
		}
		if _, _, known := lookup(ai.OpenAI, id); known || openAIAnswers(id) {
			found = append(found, described(ai.OpenAI, id, "", made[id]))
		}
	}
	return inOrder(found), nil
}

// openAIAsk makes one Chat Completions call: the instructions as the
// developer's message (the system's, for an address in OpenAI's format,
// which may know no other), the input as the user's, a form as a strict
// JSON Schema response format. No tools and no sampling settings.
func (c *Client) openAIAsk(ctx context.Context, cred Credential, call Call) (Result, error) {
	compatible := cred.Provider == ai.Compatible
	params := openai.ChatCompletionNewParams{Model: call.Model}
	if compatible {
		// One plain string, which every server in this format reads.
		input := call.Input
		if call.Shared != "" && input != "" {
			input = call.Shared + "\n\n" + input
		} else if call.Shared != "" {
			input = call.Shared
		}
		params.Messages = []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(call.Instructions), openai.UserMessage(input)}
		params.MaxTokens = openai.Int(int64(call.MaxTokens))
	} else {
		var parts []openai.ChatCompletionContentPartUnionParam
		if call.Shared != "" {
			// OpenAI caches a prompt's start by itself; what repeats goes
			// first so it is the start.
			parts = append(parts, openai.TextContentPart(call.Shared))
		}
		if len(call.Picture) > 0 {
			parts = append(parts, openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{
				URL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(call.Picture),
			}))
		}
		if call.Input != "" {
			parts = append(parts, openai.TextContentPart(call.Input))
		}
		params.Messages = []openai.ChatCompletionMessageParamUnion{openai.DeveloperMessage(call.Instructions), openai.UserMessage(parts)}
		params.MaxCompletionTokens = openai.Int(int64(call.MaxTokens))
		params.ReasoningEffort = shared.ReasoningEffort(call.Effort)
		if call.CacheKey != "" {
			// Hashed: the name is the server's own, and nothing of it has
			// to leave.
			sum := sha256.Sum256([]byte(call.CacheKey))
			params.PromptCacheKey = openai.String(hex.EncodeToString(sum[:16]))
		}
	}
	if len(call.Schema) > 0 {
		schema, err := formAsWritten(call.Schema)
		if err != nil {
			return Result{}, err
		}
		params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
				Name: "answer", Strict: openai.Bool(true), Schema: schema,
			}},
		}
	}

	service := openai.NewChatService(c.openAIOptions(cred)...)
	resp, err := service.Completions.New(ctx, params)
	if err != nil {
		return Result{}, openAIError(ctx, cred, err)
	}
	u := resp.Usage
	cached, written := u.PromptTokensDetails.CachedTokens, u.PromptTokensDetails.CacheWriteTokens
	res := Result{Stop: ai.StopEnd, Usage: ai.Usage{
		// prompt_tokens counts the cached and the newly cached too.
		InputTokens: max(u.PromptTokens-cached-written, 0), OutputTokens: u.CompletionTokens,
		CacheReadTokens: cached, CacheWriteTokens: written,
	}}
	if len(resp.Choices) == 0 {
		return res, &Error{Kind: KindOther, Detail: "the reply held no answer"}
	}
	choice := resp.Choices[0]
	if choice.Message.Refusal != "" || choice.FinishReason == "content_filter" {
		return res, &Error{Kind: KindDeclined}
	}
	if choice.FinishReason == "length" {
		res.Stop = ai.StopLength
	}
	res.Text = strings.TrimSpace(choice.Message.Content)
	return res, nil
}

// noCreditCodes are OpenAI's codes for a key that is known and won't
// answer until its account is paid up or a spending limit is raised. They
// come with 429, as its rate limits do.
var noCreditCodes = []string{
	"insufficient_quota", "credit_balance_exhausted", "organization_spend_limit_exceeded",
	"project_spend_limit_exceeded", "api_key_spend_limit_exceeded", "organization_usage_limit_exceeded",
}

func openAIError(ctx context.Context, cred Credential, err error) *Error {
	var api *openai.Error
	if !errors.As(err, &api) {
		return transportError(ctx, cred, err)
	}
	e := &Error{Kind: statusKind(api.StatusCode), Status: api.StatusCode, Detail: detail(cred, api.Message)}
	if api.StatusCode == http.StatusTooManyRequests && (slices.Contains(noCreditCodes, api.Code) || slices.Contains(noCreditCodes, api.Type)) {
		e.Kind = KindNoCredit
	}
	if cred.Provider == ai.Compatible && api.StatusCode == http.StatusNotFound {
		// Something answered, and it isn't a server in this format at
		// this path.
		e.Kind, e.Detail = KindUnreachable, "nothing in OpenAI's format answered at that address; check its path, which often ends in /v1"
	}
	return e
}
