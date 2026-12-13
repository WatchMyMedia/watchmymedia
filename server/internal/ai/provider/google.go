package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/httpx"
)

// Google's Gemini API over REST, as its API reference gives it: the key in
// the x-goog-api-key header, never in the address; models.list for what a
// key can use; models.generateContent for a call.

type googlePart struct {
	Text       string      `json:"text,omitempty"`
	InlineData *googleBlob `json:"inlineData,omitempty"`
	// Thought marks a part of the model's thinking, which is not an answer.
	Thought bool `json:"thought,omitempty"`
}

type googleBlob struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type googleContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []googlePart `json:"parts"`
}

type googleRequest struct {
	SystemInstruction *googleContent  `json:"systemInstruction,omitempty"`
	Contents          []googleContent `json:"contents"`
	GenerationConfig  googleConfig    `json:"generationConfig"`
}

type googleConfig struct {
	MaxOutputTokens    int             `json:"maxOutputTokens,omitempty"`
	ResponseMimeType   string          `json:"responseMimeType,omitempty"`
	ResponseJSONSchema json.RawMessage `json:"responseJsonSchema,omitempty"`
	ThinkingConfig     *googleThinking `json:"thinkingConfig,omitempty"`
}

type googleThinking struct {
	ThinkingLevel string `json:"thinkingLevel"`
}

type googleReply struct {
	Candidates []struct {
		Content      googleContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata struct {
		PromptTokenCount        int64 `json:"promptTokenCount"`
		CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
		CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
		ThoughtsTokenCount      int64 `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
}

type googleModelList struct {
	Models []struct {
		Name                       string   `json:"name"`
		BaseModelID                string   `json:"baseModelId"`
		DisplayName                string   `json:"displayName"`
		SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
	} `json:"models"`
	NextPageToken string `json:"nextPageToken"`
}

// googleFailure is an error reply. Its code has been a number with a
// status beside it and is a word in the newer replies; both are read.
type googleFailure struct {
	Error struct {
		Code    json.RawMessage `json:"code"`
		Message string          `json:"message"`
		Status  string          `json:"status"`
		Details []struct {
			Reason string `json:"reason"`
			// Violations are the quotas a request ran into.
			Violations []struct {
				QuotaID string `json:"quotaId"`
			} `json:"violations"`
		} `json:"details"`
	} `json:"error"`
}

// googleNoLimit is a quota of none in a quota error's message, as in
// "limit: 0, model: gemini-4-carbon".
var googleNoLimit = regexp.MustCompile(`\blimit: 0(?:[^0-9.]|$)`)

// googleNoQuota says whether a 429 is a quota that asking again in a
// moment won't get past, and not a limit on requests a minute. Google
// answers 429 with the same first sentence for all of them: a model the
// key's plan gives none of (the free plan has no Gemini 4 Carbon), a day's
// quota used up, and too many requests this minute. What tells them apart
// is the code in the newer replies, the limit the message names, and the
// quota a detail names.
func googleNoQuota(f googleFailure, code string) bool {
	if code == "quota_exceeded" || googleNoLimit.MatchString(f.Error.Message) {
		return true
	}
	for _, d := range f.Error.Details {
		for _, v := range d.Violations {
			if strings.Contains(v.QuotaID, "PerDay") {
				return true
			}
		}
	}
	return false
}

// googleDo makes one request and reads its reply into out, trying again
// when Google was too busy for it.
func (c *Client) googleDo(ctx context.Context, cred Credential, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return &Error{Kind: KindOther, Detail: "the request could not be written"}
		}
	}
	for try := 0; ; try++ {
		err := c.googleOnce(ctx, cred, method, path, payload, out)
		if err == nil {
			return nil
		}
		if (err.Kind != KindBusy && (err.Kind != KindUnreachable || ctx.Err() != nil)) || try >= c.Retries || !c.wait(ctx, try) {
			return err
		}
	}
}

func (c *Client) googleOnce(ctx context.Context, cred Credential, method, path string, payload []byte, out any) *Error {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.GoogleURL, "/")+"/"+path, bytes.NewReader(payload))
	if err != nil {
		return &Error{Kind: KindOther, Detail: "the request could not be made"}
	}
	req.Header.Set("x-goog-api-key", cred.Key.Reveal())
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return transportError(ctx, cred, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := httpx.ReadLimited(resp.Body, 16<<20)
	if err != nil {
		return transportError(ctx, cred, err)
	}
	if resp.StatusCode/100 != 2 {
		return googleError(cred, resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &Error{Kind: KindOther, Status: resp.StatusCode, Detail: "the reply was not what Google's API sends"}
	}
	return nil
}

func googleError(cred Credential, status int, data []byte) *Error {
	var f googleFailure
	_ = json.Unmarshal(data, &f)
	e := &Error{Kind: statusKind(status), Status: status, Detail: detail(cred, f.Error.Message)}
	code := strings.Trim(string(f.Error.Code), `"`)
	switch {
	case code == "authentication" || code == "permission_denied" || f.Error.Status == "UNAUTHENTICATED" || f.Error.Status == "PERMISSION_DENIED":
		e.Kind = KindRefused
	case code == "payment_required" || code == "failed_precondition" || f.Error.Status == "FAILED_PRECONDITION":
		// Prepaid credit used up, or a project that needs billing turned on.
		e.Kind = KindNoCredit
	case status == http.StatusTooManyRequests && googleNoQuota(f, code):
		e.Kind = KindNoQuota
	}
	for _, d := range f.Error.Details {
		// An unknown key has also been a 400 with this reason.
		if d.Reason == "API_KEY_INVALID" {
			e.Kind = KindRefused
		}
	}
	return e
}

// googleModels lists what the key can use. Google's list says which models
// generate content and not which read pictures or fill forms, and it
// includes image and speech models, so the models offered are the
// catalog's that the list has.
func (c *Client) googleModels(ctx context.Context, cred Credential) ([]Model, error) {
	// Each id that generates content, with the name Google gives it. A
	// model is listed by its own name and may name a base model too.
	names := map[string]string{}
	var ids []string
	add := func(id, name string) {
		if _, seen := names[id]; id != "" && !seen {
			names[id] = name
			ids = append(ids, id)
		}
	}
	for token, pages := "", 0; pages < 20; pages++ {
		q := url.Values{"pageSize": {"1000"}}
		if token != "" {
			q.Set("pageToken", token)
		}
		var page googleModelList
		if err := c.googleDo(ctx, cred, http.MethodGet, "models?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		for _, m := range page.Models {
			if slices.Contains(m.SupportedGenerationMethods, "generateContent") {
				add(strings.TrimPrefix(m.Name, "models/"), m.DisplayName)
				add(m.BaseModelID, m.DisplayName)
			}
		}
		if token = page.NextPageToken; token == "" {
			break
		}
	}
	// Google's list has no dates, so the models the server has no words
	// for go by their ids, the higher first, which puts a later number
	// ahead of an earlier one.
	slices.Sort(ids)
	var found []listed
	for _, id := range ids {
		// A numbered copy is the same model as the name it is listed beside.
		if base := numberedCopy.ReplaceAllString(id, ""); base != id && slices.Contains(ids, base) {
			continue
		}
		if _, _, known := lookup(ai.Google, id); known || googleAnswers(id) {
			found = append(found, described(ai.Google, id, names[id], 0))
		}
	}
	return inOrder(found), nil
}

// googleDeclined are the finish reasons and block reasons that mean Google
// would not answer this request, as its reference lists them.
var googleDeclined = []string{
	"SAFETY", "RECITATION", "LANGUAGE", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII",
	"IMAGE_SAFETY", "IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION",
}

// googleAsk makes one generateContent call: the instructions as the system
// instruction, the input as the user's content, a form as a JSON Schema
// the reply must fill. No tools and no sampling settings.
func (c *Client) googleAsk(ctx context.Context, cred Credential, call Call) (Result, error) {
	var parts []googlePart
	if call.Shared != "" {
		// Google caches a prompt's start by itself; what repeats goes first.
		parts = append(parts, googlePart{Text: call.Shared})
	}
	if len(call.Picture) > 0 {
		parts = append(parts, googlePart{InlineData: &googleBlob{MimeType: "image/jpeg", Data: base64.StdEncoding.EncodeToString(call.Picture)}})
	}
	if call.Input != "" {
		parts = append(parts, googlePart{Text: call.Input})
	}
	body := googleRequest{
		SystemInstruction: &googleContent{Parts: []googlePart{{Text: call.Instructions}}},
		Contents:          []googleContent{{Role: "user", Parts: parts}},
		GenerationConfig:  googleConfig{MaxOutputTokens: call.MaxTokens},
	}
	if _, _, ok := lookup(ai.Google, call.Model); ok && call.Effort != "" {
		// Every model in the catalog takes low, medium and high.
		body.GenerationConfig.ThinkingConfig = &googleThinking{ThinkingLevel: strings.ToUpper(string(call.Effort))}
	}
	if len(call.Schema) > 0 {
		body.GenerationConfig.ResponseMimeType = "application/json"
		body.GenerationConfig.ResponseJSONSchema = call.Schema
	}

	var reply googleReply
	if err := c.googleDo(ctx, cred, http.MethodPost, "models/"+url.PathEscape(call.Model)+":generateContent", body, &reply); err != nil {
		return Result{}, err
	}
	u := reply.UsageMetadata
	res := Result{Stop: ai.StopEnd, Usage: ai.Usage{
		// promptTokenCount counts the cached too; thinking is billed as output.
		InputTokens: max(u.PromptTokenCount-u.CachedContentTokenCount, 0), OutputTokens: u.CandidatesTokenCount + u.ThoughtsTokenCount,
		CacheReadTokens: u.CachedContentTokenCount,
	}}
	if len(reply.Candidates) == 0 {
		if reply.PromptFeedback.BlockReason != "" {
			return res, &Error{Kind: KindDeclined, Detail: detail(cred, reply.PromptFeedback.BlockReason)}
		}
		return res, &Error{Kind: KindOther, Detail: "the reply held no answer"}
	}
	candidate := reply.Candidates[0]
	switch {
	case slices.Contains(googleDeclined, candidate.FinishReason):
		return res, &Error{Kind: KindDeclined, Detail: detail(cred, candidate.FinishReason)}
	case candidate.FinishReason == "MAX_TOKENS":
		res.Stop = ai.StopLength
	case candidate.FinishReason != "STOP" && candidate.FinishReason != "":
		return res, &Error{Kind: KindOther, Detail: detail(cred, "the answer ended as "+candidate.FinishReason)}
	}
	var text strings.Builder
	for _, p := range candidate.Content.Parts {
		if !p.Thought {
			text.WriteString(p.Text)
		}
	}
	res.Text = strings.TrimSpace(text.String())
	return res, nil
}
