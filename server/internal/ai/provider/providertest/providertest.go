// Package providertest is a stand-in for the AI providers: one local
// server that answers as Anthropic's, OpenAI's and Google's APIs do, and
// as an address in OpenAI's format does, with replies a test scripts. No
// test calls a real provider, and every key in one is made up.
package providertest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/provider"
	"watchmymedia/server/internal/integrations/apiclient"
)

// Keys no provider issued. Each provider's stand-in knows its own; any
// other key is refused.
const (
	AnthropicKey = "stand-in-anthropic-key-0001-aaaa"
	OpenAIKey    = "stand-in-openai-key-0002-bbbb"
	GoogleKey    = "stand-in-google-key-0003-cccc"
	OtherKey     = "stand-in-anthropic-key-0004-dddd"
)

// Reply is what the stand-in answers one call with.
type Reply struct {
	// Text is the answer, or the filled form as JSON.
	Text string
	// Declined answers as a provider that won't answer this request.
	Declined bool
	// Length answers as an answer cut at the token cap.
	Length bool
	// Status, when set, fails the call with this HTTP status, as the
	// provider words that failure; Code is OpenAI's error code.
	Status int
	Code   string
	// Body, when set with Status, is the failure's body as given: a
	// provider's exact words, in place of the stand-in's.
	Body string
	// Hold keeps the reply until the caller gives up.
	Hold bool
	// Usage is what the call is said to have used; zero is 100 in, 20 out.
	Usage ai.Usage
}

// Call is one request for an answer, as it arrived.
type Call struct {
	Provider ai.Provider
	// Key is the key the request carried.
	Key   string
	Model string
	// Body is the request as sent, and Header what it came with.
	Body   map[string]any
	Header http.Header
	// Raw is the request's own bytes, for the order things were sent in.
	Raw string
}

// Text is everything the request said, to look for what was or wasn't
// sent.
func (c Call) Text() string {
	b, _ := json.Marshal(c.Body)
	return string(b)
}

// Server is the stand-in.
type Server struct {
	*httptest.Server

	mu       sync.Mutex
	keys     map[string]string
	replies  []Reply
	calls    []Call
	listings int
	// Answer, when set, answers a call the script has nothing for.
	Answer func(Call) Reply
}

// New starts a stand-in that knows AnthropicKey, OpenAIKey, GoogleKey and
// OtherKey (an Anthropic one), and stops with the test.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{keys: map[string]string{AnthropicKey: "ok", OpenAIKey: "ok", GoogleKey: "ok", OtherKey: "ok"}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /anthropic/v1/models", s.models(ai.Anthropic))
	mux.HandleFunc("POST /anthropic/v1/messages", s.ask(ai.Anthropic))
	mux.HandleFunc("GET /openai/v1/models", s.models(ai.OpenAI))
	mux.HandleFunc("POST /openai/v1/chat/completions", s.ask(ai.OpenAI))
	mux.HandleFunc("GET /compatible/v1/models", s.models(ai.Compatible))
	mux.HandleFunc("POST /compatible/v1/chat/completions", s.ask(ai.Compatible))
	mux.HandleFunc("GET /google/v1beta/models", s.models(ai.Google))
	mux.HandleFunc("POST /google/v1beta/models/{call}", s.ask(ai.Google))
	// An address that sends its callers elsewhere, as a key must never be.
	mux.HandleFunc("/moved/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://elsewhere.invalid/v1/models", http.StatusTemporaryRedirect)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// Client is a provider client that reaches only the stand-in.
func (s *Server) Client() *provider.Client {
	hc := s.Server.Client()
	hc.CheckRedirect = apiclient.SameHost
	return &provider.Client{
		HTTP:         hc,
		AnthropicURL: s.URL + "/anthropic/",
		OpenAIURL:    s.URL + "/openai/v1/",
		GoogleURL:    s.URL + "/google/v1beta/",
	}
}

// CompatibleAddress is the address of the stand-in's server in OpenAI's
// format, which takes no key.
func (s *Server) CompatibleAddress() string { return s.URL + "/compatible/v1" }

// Refuse makes the provider stop knowing a key, as one deleted there.
func (s *Server) Refuse(key string) { s.setKey(key, "refused") }

// NoCredit leaves a key known and its calls unpaid for.
func (s *Server) NoCredit(key string) { s.setKey(key, "no-credit") }

// Accept makes a key work (again).
func (s *Server) Accept(key string) { s.setKey(key, "ok") }

func (s *Server) setKey(key, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[key] = state
}

// Script queues replies for the next calls, in order.
func (s *Server) Script(replies ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replies = append(s.replies, replies...)
}

// Calls are the requests for an answer so far.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// Listings is how many times a key's models were asked for.
func (s *Server) Listings() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listings
}

func requestKey(p ai.Provider, r *http.Request) string {
	switch p {
	case ai.Anthropic:
		// Anthropic's SDK sends a key as a bearer token; the API also
		// takes it as x-api-key.
		if key := r.Header.Get("X-Api-Key"); key != "" {
			return key
		}
	case ai.Google:
		return r.Header.Get("X-Goog-Api-Key")
	}
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// keyState is ok, refused or no-credit for the key a request carries. The
// address in OpenAI's format takes any key or none.
func (s *Server) keyState(p ai.Provider, key string) string {
	if p == ai.Compatible {
		return "ok"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, known := s.keys[key]
	owner := ai.Anthropic
	switch key {
	case OpenAIKey:
		owner = ai.OpenAI
	case GoogleKey:
		owner = ai.Google
	}
	if !known || owner != p {
		return "refused"
	}
	return state
}

// fail writes a failure as provider p words it. A refusal quotes the key
// back, as providers' errors can, so tests see it is never passed on.
func fail(w http.ResponseWriter, p ai.Provider, status int, code, key string) {
	message := "The request could not be served."
	kind := "api_error"
	switch status {
	case http.StatusUnauthorized:
		message, kind = "No such API key: "+key, "authentication_error"
		if code == "" {
			code = "invalid_api_key"
		}
	case http.StatusPaymentRequired:
		message, kind = "The account has no credit left.", "billing_error"
	case http.StatusTooManyRequests:
		message, kind = "Too many requests.", "rate_limit_error"
	case http.StatusNotFound:
		message, kind = "No such model.", "not_found_error"
	}
	var body any
	switch p {
	case ai.Anthropic:
		body = map[string]any{"type": "error", "request_id": "req_stand_in", "error": map[string]any{"type": kind, "message": message}}
	case ai.Google:
		word := map[int]string{401: "authentication", 402: "payment_required", 404: "model_not_found", 429: "rate_limit_exceeded"}[status]
		if word == "" {
			word = "api_error"
		}
		body = map[string]any{"error": map[string]any{"code": word, "message": message}}
	default:
		body = map[string]any{"error": map[string]any{"message": message, "type": kind, "code": code, "param": nil}}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func write(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) models(p ai.Provider) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := requestKey(p, r)
		s.mu.Lock()
		s.listings++
		s.mu.Unlock()
		if s.keyState(p, key) == "refused" {
			fail(w, p, http.StatusUnauthorized, "", key)
			return
		}
		switch p {
		case ai.Anthropic:
			model := func(id, name, created, lifecycle string, pictures, effort bool) map[string]any {
				on := func(b bool) map[string]any { return map[string]any{"supported": b} }
				return map[string]any{"type": "model", "id": id, "display_name": name, "created_at": created, "lifecycle": lifecycle,
					"capabilities": map[string]any{"image_input": on(pictures), "structured_outputs": on(true), "effort": on(effort)}}
			}
			write(w, map[string]any{"has_more": false, "first_id": "claude-haiku-5-5", "last_id": "claude-old-1", "data": []any{
				// Out of order, with models the server leaves off or
				// knows nothing of.
				model("claude-haiku-5-5", "Claude Haiku 5.5", "2026-10-01T00:00:00Z", "active", true, true),
				model("claude-words-9", "Claude Words 9", "2026-11-20T00:00:00Z", "active", false, true),
				model("claude-opus-5-5", "Claude Opus 5.5", "2026-09-01T00:00:00Z", "active", true, true),
				model("claude-sonnet-5-5", "Claude Sonnet 5.5", "2026-09-15T00:00:00Z", "active", true, true),
				model("claude-plain-1", "Claude Plain 1", "2025-01-01T00:00:00Z", "active", true, false),
				model("claude-old-1", "Claude Old 1", "2024-01-01T00:00:00Z", "deprecated", true, true),
			}})
		case ai.OpenAI:
			// Out of order, as OpenAI's is: models that aren't for text,
			// one too old to ask the server's way, two newer than the
			// server, and a dated copy of one of them.
			var data []any
			for i, id := range []string{"speech-1", "gpt-6-luna", "gpt-6.3-astra", "embedding-1", "gpt-6.2-sol", "gpt-6.1-terra",
				"gpt-4o", "gpt-7-nova-2027-01-05", "gpt-6.3-astra-realtime", "gpt-7-image", "gpt-7-nova", "gpt-7-pro", "gpt-5.4", "gpt-7.1-nova"} {
				data = append(data, map[string]any{"id": id, "object": "model", "created": 100 + i, "owned_by": "stand-in"})
			}
			write(w, map[string]any{"object": "list", "data": data})
		case ai.Compatible:
			write(w, map[string]any{"object": "list", "data": []any{
				map[string]any{"id": "local-b", "object": "model", "created": 1, "owned_by": "stand-in"},
				map[string]any{"id": "local-a", "object": "model", "created": 1, "owned_by": "stand-in"},
			}})
		case ai.Google:
			model := func(id string, methods ...string) map[string]any {
				return map[string]any{"name": "models/" + id, "baseModelId": id, "displayName": "Name of " + id, "supportedGenerationMethods": methods}
			}
			// With one that only embeds, ones that make pictures, one too
			// old to ask the server's way, and one newer than the server
			// with a numbered copy.
			write(w, map[string]any{"models": []any{
				model("gemini-3.5-flash-lite", "generateContent"), model("gemini-picture-1", "generateContent"),
				model("gemini-4-carbon", "generateContent", "countTokens"), model("gemini-4-hydrogen", "generateContent"),
				model("gemini-4-neon", "embedContent"), model("gemini-5-argon-001", "generateContent"),
				model("gemini-5-argon", "generateContent"), model("gemini-5-argon-image", "generateContent"),
				model("gemini-2.5-flash", "generateContent"),
			}})
		}
	}
}

func (s *Server) ask(p ai.Provider) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := requestKey(p, r)
		raw, _ := io.ReadAll(r.Body)
		call := Call{Provider: p, Key: key, Header: r.Header.Clone(), Raw: string(raw)}
		_ = json.Unmarshal(raw, &call.Body)
		call.Model, _ = call.Body["model"].(string)
		if p == ai.Google {
			name, action, _ := strings.Cut(r.PathValue("call"), ":")
			if action != "generateContent" {
				http.NotFound(w, r)
				return
			}
			call.Model = name
		}
		state := s.keyState(p, key)
		s.mu.Lock()
		s.calls = append(s.calls, call)
		var reply Reply
		switch {
		case state != "ok":
		case len(s.replies) > 0:
			reply, s.replies = s.replies[0], s.replies[1:]
		case s.Answer != nil:
			reply = s.Answer(call)
		default:
			reply = Reply{Text: "An answer."}
		}
		s.mu.Unlock()

		switch {
		case state == "refused":
			fail(w, p, http.StatusUnauthorized, "", key)
			return
		case state == "no-credit" && p == ai.OpenAI:
			fail(w, p, http.StatusTooManyRequests, "insufficient_quota", key)
			return
		case state == "no-credit":
			fail(w, p, http.StatusPaymentRequired, "", key)
			return
		case reply.Hold:
			<-r.Context().Done()
			return
		case reply.Status != 0 && reply.Body != "":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(reply.Status)
			_, _ = io.WriteString(w, reply.Body)
			return
		case reply.Status != 0:
			fail(w, p, reply.Status, reply.Code, key)
			return
		}
		u := reply.Usage
		if u == (ai.Usage{}) {
			u = ai.Usage{InputTokens: 100, OutputTokens: 20}
		}
		switch p {
		case ai.Anthropic:
			body := map[string]any{"id": "msg_stand_in", "type": "message", "role": "assistant", "model": call.Model,
				"content": []any{map[string]any{"type": "text", "text": reply.Text}}, "stop_reason": "end_turn", "stop_sequence": nil,
				"usage": map[string]any{"input_tokens": u.InputTokens, "output_tokens": u.OutputTokens,
					"cache_read_input_tokens": u.CacheReadTokens, "cache_creation_input_tokens": u.CacheWriteTokens}}
			if reply.Declined {
				body["content"], body["stop_reason"] = []any{}, "refusal"
				body["stop_details"] = map[string]any{"type": "refusal", "category": "cyber", "explanation": nil}
			}
			if reply.Length {
				body["stop_reason"] = "max_tokens"
			}
			write(w, body)
		case ai.Google:
			candidate := map[string]any{"index": 0, "finishReason": "STOP",
				"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": reply.Text}}}}
			if reply.Declined {
				candidate = map[string]any{"index": 0, "finishReason": "SAFETY"}
			}
			if reply.Length {
				candidate["finishReason"] = "MAX_TOKENS"
			}
			write(w, map[string]any{"candidates": []any{candidate}, "usageMetadata": map[string]any{
				"promptTokenCount": u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens, "cachedContentTokenCount": u.CacheReadTokens,
				"candidatesTokenCount": u.OutputTokens, "totalTokenCount": u.Tokens()}})
		default:
			message := map[string]any{"role": "assistant", "content": reply.Text, "refusal": nil}
			finish := "stop"
			if reply.Declined {
				message["content"], message["refusal"] = nil, "I can't help with that."
			}
			if reply.Length {
				finish = "length"
			}
			write(w, map[string]any{"id": "chatcmpl-stand-in", "object": "chat.completion", "created": 1, "model": call.Model,
				"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finish, "logprobs": nil}},
				"usage": map[string]any{"prompt_tokens": u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens, "completion_tokens": u.OutputTokens,
					"total_tokens": u.Tokens(), "prompt_tokens_details": map[string]any{"cached_tokens": u.CacheReadTokens, "cache_write_tokens": u.CacheWriteTokens}}})
		}
	}
}
