package provider_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/ai/provider"
	"watchmymedia/server/internal/ai/provider/providertest"
)

func cred(p ai.Provider, key string) provider.Credential {
	return provider.Credential{Provider: p, Key: keystore.NewSecret(key)}
}

// The four places a key can be from, on the stand-in.
func credentials(s *providertest.Server) map[ai.Provider]provider.Credential {
	return map[ai.Provider]provider.Credential{
		ai.Anthropic:  cred(ai.Anthropic, providertest.AnthropicKey),
		ai.OpenAI:     cred(ai.OpenAI, providertest.OpenAIKey),
		ai.Google:     cred(ai.Google, providertest.GoogleKey),
		ai.Compatible: {Provider: ai.Compatible, Address: s.CompatibleAddress()},
	}
}

var models = map[ai.Provider]string{
	ai.Anthropic: "claude-opus-5-5", ai.OpenAI: "gpt-6.3-astra", ai.Google: "gemini-4-carbon", ai.Compatible: "local-a",
}

func ids(models []provider.Model) string {
	var out []string
	for _, m := range models {
		out = append(out, m.ID)
	}
	return strings.Join(out, " ")
}

func TestModels(t *testing.T) {
	t.Parallel()
	s := providertest.New(t)
	c := s.Client()
	creds := credentials(s)
	want := map[ai.Provider]string{
		// The server's three first in its order, then the newest; the
		// deprecated one and the one that takes no effort setting left off.
		ai.Anthropic: "claude-opus-5-5 claude-sonnet-5-5 claude-haiku-5-5 claude-words-9",
		// What OpenAI lists for the key: the ones the server has words for
		// in its order, then the ones newer than it, the newest first. Not
		// the speech, embedding, realtime, picture or pro ones, the one
		// from before GPT-5, or a dated copy of a name beside it.
		ai.OpenAI: "gpt-6.3-astra gpt-6.2-sol gpt-6.1-terra gpt-6-luna gpt-5.4 gpt-7.1-nova gpt-7-nova",
		// What Google lists: not the one that only embeds, the picture
		// ones, the one from before Gemini 3, or a numbered copy.
		ai.Google: "gemini-4-carbon gemini-4-hydrogen gemini-3.5-flash-lite gemini-5-argon",
		// Whatever the address lists.
		ai.Compatible: "local-a local-b",
	}
	for p, cred := range creds {
		got, err := c.Models(context.Background(), cred)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if ids(got) != want[p] {
			t.Errorf("%s models = %s\nwant %s", p, ids(got), want[p])
		}
		for i, m := range got {
			if m.Name == "" {
				t.Errorf("%s: %s has no name", p, m.ID)
			}
			// Notes are shown as they are: whole sentences, with the
			// straight apostrophe the server's other words use.
			if m.Note != "" && (!ai.IsSentence(m.Note) || strings.Contains(m.Note, "’")) {
				t.Errorf("%s: %s's note %q", p, m.ID, m.Note)
			}
			if p != ai.Compatible && m.Suggested != (i == 0) {
				t.Errorf("%s: %s suggested = %v at place %d", p, m.ID, m.Suggested, i)
			}
			if p == ai.Compatible && (m.Suggested || m.Pictures || !m.Forms || m.Price != nil) {
				t.Errorf("an unknown model is taken to fill forms and nothing else: %+v", m)
			}
		}
	}
	// A model newer than the server is offered as its provider names it,
	// taken to read pictures and fill forms, with no price and a note.
	for p, id := range map[ai.Provider]string{ai.OpenAI: "gpt-7-nova", ai.Google: "gemini-5-argon"} {
		list, _ := c.Models(context.Background(), creds[p])
		want := map[ai.Provider]string{ai.OpenAI: "gpt-7-nova", ai.Google: "Name of gemini-5-argon"}[p]
		if m, ok := provider.Find(list, id); !ok || m.Name != want || !m.Pictures || !m.Forms || m.Price != nil || m.Note == "" || m.Suggested {
			t.Errorf("%s, newer than the server: %+v", id, m)
		}
	}
	anthropic, _ := c.Models(context.Background(), creds[ai.Anthropic])
	if m, ok := provider.Find(anthropic, "claude-words-9"); !ok || m.Pictures || !m.Forms || m.Price != nil || m.Note != "" {
		t.Errorf("a model the server has no words for comes as Anthropic describes it: %+v", m)
	}
	if m, _ := provider.Find(anthropic, "claude-opus-5-5"); !m.Pictures || !m.Forms || m.Price == nil || m.Note == "" || m.Name != "Claude Opus 5.5" {
		t.Errorf("Claude Opus 5.5 = %+v", m)
	}
	if len(s.Calls()) != 0 {
		t.Error("listing models made a call that costs")
	}
}

const schema = `{"type":"object","properties":{"title":{"type":"string"}},"required":["title"],"additionalProperties":false}`

func TestAsk(t *testing.T) {
	t.Parallel()
	for p, model := range models {
		t.Run(string(p), func(t *testing.T) {
			t.Parallel()
			s := providertest.New(t)
			c := s.Client()
			cred := credentials(s)[p]
			s.Script(providertest.Reply{Text: " A plain answer.\n", Usage: ai.Usage{InputTokens: 300, OutputTokens: 40, CacheReadTokens: 2000}},
				providertest.Reply{Text: `{"title":"The Long Road"}`}, providertest.Reply{Text: "Cut sh", Length: true})

			call := provider.Call{Model: model, Instructions: "Answer in a sentence.", Shared: "SUBTITLES-SO-FAR", Input: "Who is she?",
				MaxTokens: 900, Effort: ai.EffortLow, CacheKey: "episode 41 of the server"}
			if p != ai.Compatible {
				call.Picture = []byte("\xff\xd8not-a-real-jpeg")
			}
			got, err := c.Ask(context.Background(), cred, call)
			if err != nil {
				t.Fatal(err)
			}
			if got.Text != "A plain answer." || got.Stop != ai.StopEnd {
				t.Errorf("answer = %q, stop %q", got.Text, got.Stop)
			}
			want := ai.Usage{InputTokens: 300, OutputTokens: 40, CacheReadTokens: 2000}
			if got.Usage != want {
				t.Errorf("usage = %+v, want %+v", got.Usage, want)
			}

			form, err := c.Ask(context.Background(), cred, provider.Call{Model: model, Instructions: "Fill the form.", Input: "the.long.road.mkv",
				Schema: json.RawMessage(schema), MaxTokens: 900, Effort: ai.EffortMedium})
			if err != nil || form.Text != `{"title":"The Long Road"}` {
				t.Fatalf("form = %q, %v", form.Text, err)
			}
			cut, err := c.Ask(context.Background(), cred, provider.Call{Model: model, Instructions: "Answer.", Input: "Go on.", MaxTokens: 5})
			if err != nil || cut.Stop != ai.StopLength {
				t.Errorf("an answer cut at the cap: stop %q, %v", cut.Stop, err)
			}

			calls := s.Calls()
			if len(calls) != 3 || calls[0].Key != cred.Key.Reveal() || calls[0].Model != model {
				t.Fatalf("calls = %+v", calls)
			}
			for _, call := range calls {
				sent := call.Text()
				// The model gets no tools and no sampling settings.
				for _, never := range []string{`"tools"`, `"tool_choice"`, `"functions"`, `"temperature"`, `"top_p"`, `"top_k"`, `"topP"`, `"topK"`, `"thinking":`} {
					if strings.Contains(sent, never) {
						t.Errorf("the request holds %s: %s", never, sent)
					}
				}
			}
			first := calls[0].Text()
			for _, sent := range []string{"Answer in a sentence.", "SUBTITLES-SO-FAR", "Who is she?"} {
				if !strings.Contains(first, sent) {
					t.Errorf("the request lacks %q: %s", sent, first)
				}
			}
			if strings.Contains(first, "episode 41") {
				t.Errorf("the cache name left the server as written: %s", first)
			}
			if strings.Index(first, "SUBTITLES-SO-FAR") > strings.Index(first, "Who is she?") {
				t.Error("what repeats is not sent first")
			}
			if !strings.Contains(calls[1].Text(), `"additionalProperties":false`) {
				t.Errorf("the form's schema was not sent: %s", calls[1].Text())
			}
		})
	}
}

// What each provider is sent, by the names its documentation gives.
// A form reaches every provider with its parts in the order they were
// written, since a model fills them in that order: what was seen comes
// before the verdict only if the form is sent that way.
func TestFormOrderKept(t *testing.T) {
	t.Parallel()
	const ordered = `{"type":"object","additionalProperties":false,"required":["seen","because","verdict"],"properties":{` +
		`"seen":{"type":"string"},"because":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["why","answer"],` +
		`"properties":{"why":{"type":"string"},"answer":{"type":"string"}}}},"verdict":{"type":"string"}}}`
	for p, model := range models {
		t.Run(string(p), func(t *testing.T) {
			t.Parallel()
			s := providertest.New(t)
			s.Script(providertest.Reply{Text: `{"seen":"a","because":[],"verdict":"b"}`})
			if _, err := s.Client().Ask(context.Background(), credentials(s)[p], provider.Call{Model: model, Instructions: "Fill the form.", Input: "x",
				Schema: json.RawMessage(ordered), MaxTokens: 100, Effort: ai.EffortLow}); err != nil {
				t.Fatal(err)
			}
			raw := s.Calls()[0].Raw
			at := func(name string) int { return strings.Index(raw, `"`+name+`":{`) }
			if at("seen") < 0 || !(at("seen") < at("because") && at("because") < at("verdict")) || !(strings.Index(raw, `"why":`) < strings.Index(raw, `"answer":`)) {
				t.Errorf("the form's parts were sent out of the order written: %s", raw)
			}
		})
	}
	s := providertest.New(t)
	_, err := s.Client().Ask(context.Background(), credentials(s)[ai.Anthropic],
		provider.Call{Model: models[ai.Anthropic], Input: "x", Schema: json.RawMessage(`["not","an","object"]`), MaxTokens: 10})
	if e, ok := errors.AsType[*provider.Error](err); !ok || e.Kind != provider.KindOther {
		t.Errorf("a form that is no object: %v", err)
	}
}

func TestRequestShapes(t *testing.T) {
	t.Parallel()
	s := providertest.New(t)
	c := s.Client()
	for p, cred := range credentials(s) {
		call := provider.Call{Model: models[p], Instructions: "INSTRUCTIONS", Shared: "SHARED", Input: "INPUT",
			Schema: json.RawMessage(schema), MaxTokens: 1200, Effort: ai.EffortHigh, CacheKey: "k"}
		if _, err := c.Ask(context.Background(), cred, call); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	at := func(v any, path ...any) any {
		for _, step := range path {
			switch key := step.(type) {
			case string:
				m, _ := v.(map[string]any)
				v = m[key]
			case int:
				l, _ := v.([]any)
				if key >= len(l) {
					return nil
				}
				v = l[key]
			}
		}
		return v
	}
	for _, call := range s.Calls() {
		b := call.Body
		check := func(want any, path ...any) {
			t.Helper()
			if got := at(b, path...); got != want {
				t.Errorf("%s %v = %v, want %v", call.Provider, path, got, want)
			}
		}
		switch call.Provider {
		case ai.Anthropic:
			check("INSTRUCTIONS", "system", 0, "text")
			check("user", "messages", 0, "role")
			check("SHARED", "messages", 0, "content", 0, "text")
			check("ephemeral", "messages", 0, "content", 0, "cache_control", "type")
			check("INPUT", "messages", 0, "content", 1, "text")
			check(1200.0, "max_tokens")
			check("high", "output_config", "effort")
			check("json_schema", "output_config", "format", "type")
			check("object", "output_config", "format", "schema", "type")
			check("default", "fallbacks")
			if beta := call.Header.Get("Anthropic-Beta"); !strings.Contains(beta, "server-side-fallback-2026-07-01") {
				t.Errorf("anthropic-beta = %q", beta)
			}
			if call.Header.Get("Anthropic-Version") == "" {
				t.Errorf("headers = %v", call.Header)
			}
		case ai.OpenAI:
			check("developer", "messages", 0, "role")
			check("INSTRUCTIONS", "messages", 0, "content")
			check("SHARED", "messages", 1, "content", 0, "text")
			check("INPUT", "messages", 1, "content", 1, "text")
			check(1200.0, "max_completion_tokens")
			check("high", "reasoning_effort")
			check("json_schema", "response_format", "type")
			check(true, "response_format", "json_schema", "strict")
			check("object", "response_format", "json_schema", "schema", "type")
			if key, _ := b["prompt_cache_key"].(string); len(key) != 32 {
				t.Errorf("prompt_cache_key = %q", key)
			}
		case ai.Compatible:
			check("system", "messages", 0, "role")
			check("SHARED\n\nINPUT", "messages", 1, "content")
			check(1200.0, "max_tokens")
			check(nil, "reasoning_effort")
			check(nil, "prompt_cache_key")
			check("json_schema", "response_format", "type")
			if call.Header.Get("Authorization") != "" {
				t.Errorf("an address that takes no key was sent one: %v", call.Header)
			}
		case ai.Google:
			check("INSTRUCTIONS", "systemInstruction", "parts", 0, "text")
			check("user", "contents", 0, "role")
			check("SHARED", "contents", 0, "parts", 0, "text")
			check("INPUT", "contents", 0, "parts", 1, "text")
			check(1200.0, "generationConfig", "maxOutputTokens")
			check("application/json", "generationConfig", "responseMimeType")
			check("object", "generationConfig", "responseJsonSchema", "type")
			check("HIGH", "generationConfig", "thinkingConfig", "thinkingLevel")
		}
	}
}

func TestFailures(t *testing.T) {
	t.Parallel()
	for p, model := range models {
		if p == ai.Compatible {
			continue
		}
		t.Run(string(p), func(t *testing.T) {
			t.Parallel()
			s := providertest.New(t)
			c := s.Client()
			good := credentials(s)[p]
			key := good.Key.Reveal()
			call := provider.Call{Model: model, Instructions: "Answer.", Input: "Who?", MaxTokens: 100}
			fails := func(what string, cred provider.Credential, want provider.Kind, ask bool) *provider.Error {
				t.Helper()
				var err error
				if ask {
					_, err = c.Ask(context.Background(), cred, call)
				} else {
					_, err = c.Models(context.Background(), cred)
				}
				if provider.KindOf(err) != want || err == nil {
					t.Fatalf("%s: %v, want %s", what, err, want)
				}
				// Whatever the provider said, the key is not in what is
				// passed on.
				if strings.Contains(err.Error(), cred.Key.Reveal()) {
					t.Fatalf("%s: the error holds the key: %v", what, err)
				}
				failure, ok := errors.AsType[*provider.Error](err)
				if !ok {
					t.Fatalf("%s: %T, want a provider error", what, err)
				}
				return failure
			}

			// A key the provider doesn't know: it quotes the key back.
			unknown := cred(p, "stand-in-key-nobody-issued-9999")
			if e := fails("unknown key, models", unknown, provider.KindRefused, false); !strings.Contains(e.Detail, "redacted") {
				t.Errorf("the provider's words = %q, want them with the key taken out", e.Detail)
			}
			fails("unknown key, ask", unknown, provider.KindRefused, true)

			s.NoCredit(key)
			if _, err := c.Models(context.Background(), good); err != nil {
				t.Errorf("a key without credit still lists its models: %v", err)
			}
			fails("no credit", good, provider.KindNoCredit, true)
			s.Accept(key)

			s.Script(providertest.Reply{Status: http.StatusTooManyRequests}, providertest.Reply{Status: http.StatusServiceUnavailable},
				providertest.Reply{Status: http.StatusNotFound})
			fails("limited", good, provider.KindBusy, true)
			fails("overloaded", good, provider.KindBusy, true)
			fails("no such model", good, provider.KindOther, true)

			// Declined: no answer, and what it used is still counted.
			s.Script(providertest.Reply{Declined: true, Usage: ai.Usage{InputTokens: 50, OutputTokens: 1}})
			res, err := c.Ask(context.Background(), good, call)
			if provider.KindOf(err) != provider.KindDeclined || res.Text != "" || res.Usage.InputTokens != 50 {
				t.Errorf("declined = %+v, %v", res, err)
			}

			// A reply that never comes ends with the caller's deadline.
			s.Script(providertest.Reply{Hold: true})
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			defer cancel()
			_, err = c.Ask(ctx, good, call)
			if e, ok := errors.AsType[*provider.Error](err); !ok || e.Kind != provider.KindUnreachable || e.Detail != "no answer in time" {
				t.Errorf("a slow reply = %v", err)
			}
		})
	}
}

// Google answers 429 for a quota that a moment's wait won't get past and
// for too many requests this minute, with the same first sentence. The
// first is its own kind and is asked once; the second is busy and is
// asked again.
func TestGoogleQuota(t *testing.T) {
	t.Parallel()
	const first = "You exceeded your current quota, please check your plan and billing details. For more information on this error, head to: https://aistudio.google.com/docs/rate-limits. To monitor your current usage, head to: https://ai.dev/rate-limit. "
	body := func(code, message, quotaID string) string {
		e := map[string]any{"code": 429, "message": message, "status": "RESOURCE_EXHAUSTED"}
		if code != "" {
			e = map[string]any{"code": code, "message": message}
		}
		if quotaID != "" {
			e["details"] = []any{
				map[string]any{"@type": "type.googleapis.com/google.rpc.Help"},
				map[string]any{"@type": "type.googleapis.com/google.rpc.QuotaFailure", "violations": []any{map[string]any{"quotaId": quotaID}}},
			}
		}
		raw, err := json.Marshal(map[string]any{"error": e})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for _, tc := range []struct {
		name, body string
		kind       provider.Kind
		requests   int
	}{
		{"a model the plan gives none of",
			body("", first+"\n* Quota exceeded for metric: generativelanguage.googleapis.com/generate_content_free_tier_requests, limit: 0, model: gemini-4-carbon\nPlease retry in 31.5s.", ""),
			provider.KindNoQuota, 1},
		{"a day's quota used up",
			body("", first+"\n* Quota exceeded for metric: generativelanguage.googleapis.com/generate_content_free_tier_requests, limit: 250, model: gemini-4-hydrogen", "GenerateRequestsPerDayPerProjectPerModel-FreeTier"),
			provider.KindNoQuota, 1},
		{"the newer replies' code", body("quota_exceeded", first, ""), provider.KindNoQuota, 1},
		{"too many requests this minute",
			body("", first+"\n* Quota exceeded for metric: generativelanguage.googleapis.com/generate_content_free_tier_requests, limit: 10, model: gemini-4-hydrogen\nPlease retry in 12s.", "GenerateRequestsPerMinutePerProjectPerModel-FreeTier"),
			provider.KindBusy, 2},
		{"a limit that only starts with 0", body("", first+"\n* Quota exceeded for metric: spend, limit: 0.5, model: gemini-4-carbon", ""), provider.KindBusy, 2},
		{"the newer replies' rate limit", body("rate_limit_exceeded", "Too many requests.", ""), provider.KindBusy, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := providertest.New(t)
			c := s.Client()
			c.Retries, c.Pause = 1, time.Millisecond
			s.Script(providertest.Reply{Status: http.StatusTooManyRequests, Body: tc.body}, providertest.Reply{Status: http.StatusTooManyRequests, Body: tc.body})
			_, err := c.Ask(context.Background(), cred(ai.Google, providertest.GoogleKey),
				provider.Call{Model: "gemini-4-carbon", Instructions: "Answer.", Input: "Who?", MaxTokens: 100})
			if got := provider.KindOf(err); got != tc.kind {
				t.Errorf("kind = %q, want %q: %v", got, tc.kind, err)
			}
			if n := len(s.Calls()); n != tc.requests {
				t.Errorf("%d requests, want %d", n, tc.requests)
			}
		})
	}
}

// A request Google was too busy for is tried again.
func TestGoogleTriesAgain(t *testing.T) {
	t.Parallel()
	s := providertest.New(t)
	c := s.Client()
	c.Retries, c.Pause = 1, time.Millisecond
	s.Script(providertest.Reply{Status: http.StatusServiceUnavailable}, providertest.Reply{Text: "Second time."},
		providertest.Reply{Status: http.StatusTooManyRequests}, providertest.Reply{Status: http.StatusTooManyRequests})
	call := provider.Call{Model: "gemini-4-carbon", Instructions: "Answer.", Input: "Who?", MaxTokens: 100}
	if res, err := c.Ask(context.Background(), cred(ai.Google, providertest.GoogleKey), call); err != nil || res.Text != "Second time." {
		t.Errorf("answer = %q, %v", res.Text, err)
	}
	if _, err := c.Ask(context.Background(), cred(ai.Google, providertest.GoogleKey), call); provider.KindOf(err) != provider.KindBusy {
		t.Errorf("busy twice = %v", err)
	}
	if n := len(s.Calls()); n != 4 {
		t.Errorf("%d requests, want 4", n)
	}
}

// A key is never sent on to another host, and an address nothing answers
// at is unreachable, not an error to puzzle over.
func TestAddresses(t *testing.T) {
	t.Parallel()
	s := providertest.New(t)
	c := s.Client()
	elsewhere := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	other.Close()

	moved := provider.Credential{Provider: ai.Compatible, Address: s.URL + "/moved/v1", Key: keystore.NewSecret("stand-in-key-for-a-local-model")}
	if _, err := c.Models(context.Background(), moved); provider.KindOf(err) != provider.KindUnreachable {
		t.Errorf("an address that redirects to another host = %v", err)
	}
	closed := provider.Credential{Provider: ai.Compatible, Address: other.URL + "/v1"}
	if _, err := c.Models(context.Background(), closed); provider.KindOf(err) != provider.KindUnreachable {
		t.Errorf("an address nothing answers at = %v", err)
	}
	wrongPath := provider.Credential{Provider: ai.Compatible, Address: s.URL + "/nothing-here/v1"}
	if _, err := c.Models(context.Background(), wrongPath); provider.KindOf(err) != provider.KindUnreachable {
		t.Errorf("an address with nothing in OpenAI's format = %v", err)
	}
	if elsewhere != 0 {
		t.Error("a request reached another host")
	}

	for address, want := range map[string]string{
		" http://10.0.0.20:11434/v1/ ":       "http://10.0.0.20:11434/v1",
		"https://models.example/v1":          "https://models.example/v1",
		"http://localhost:8080":              "http://localhost:8080",
		"10.0.0.20:11434/v1":                 "",
		"ftp://10.0.0.20/v1":                 "",
		"http://someone:secret@10.0.0.20/v1": "",
		"http://10.0.0.20/v1?key=abc":        "",
		"":                                   "",
	} {
		got, err := provider.ValidAddress(address)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("ValidAddress(%q) = %q, %v; want %q", address, got, err, want)
		}
	}
}

// The server's own environment gives a call nothing: not a key, and not
// another address to send someone's key to.
func TestEnvironmentIsNotRead(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID"} {
		t.Setenv(name, "stand-in-value-from-the-environment")
	}
	t.Setenv("ANTHROPIC_BASE_URL", "http://elsewhere.invalid")
	t.Setenv("OPENAI_BASE_URL", "http://elsewhere.invalid/v1")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-From-Environment: yes")
	s := providertest.New(t)
	c := s.Client()
	for p, cred := range credentials(s) {
		if _, err := c.Ask(context.Background(), cred, provider.Call{Model: models[p], Instructions: "Answer.", Input: "Who?", MaxTokens: 100}); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	for _, call := range s.Calls() {
		if call.Key != credentials(s)[call.Provider].Key.Reveal() {
			t.Errorf("%s: the call carried another key", call.Provider)
		}
		for name, values := range call.Header {
			if strings.Contains(strings.Join(values, " "), "environment") || name == "X-From-Environment" || name == "Openai-Organization" || name == "Openai-Project" {
				t.Errorf("%s: header %s came from the environment", call.Provider, name)
			}
		}
	}
}
