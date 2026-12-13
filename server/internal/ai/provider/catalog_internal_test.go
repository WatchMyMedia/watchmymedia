package provider

import (
	"testing"

	"watchmymedia/server/internal/ai"
)

// Which ids on OpenAI's and Google's lists are models that answer the way
// the server asks.
func TestAnswers(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]bool{
		"gpt-6.3-astra": true, "gpt-5.4-mini": true, "gpt-7-nova": true, "gpt-10-x": true, "gpt-5.6-luna-2026-09-01": true,
		"gpt-4o": false, "gpt-4.1-mini": false, "gpt-3.5-turbo": false, "gpt-image-2": false, "gpt-realtime": false,
		"gpt-6-luna-tts": false, "gpt-6-luna-transcribe": false, "gpt-5-search-api": false, "gpt-5.3-codex": false,
		"gpt-5.5-pro": false, "gpt-6-chat-latest": false, "gpt-6-audio": false, "o3": false, "chat-latest": false,
		"text-embedding-3-large": false, "whisper-1": false, "ft:gpt-6-luna:acme": false, "": false,
	} {
		if got := openAIAnswers(id); got != want {
			t.Errorf("openAIAnswers(%q) = %v", id, got)
		}
	}
	for id, want := range map[string]bool{
		"gemini-4-carbon": true, "gemini-3.8-flash": true, "gemini-3-pro-preview": true, "gemini-5-argon": true,
		"gemini-2.5-flash": false, "gemini-flash-latest": false, "gemini-4-carbon-image": false, "gemini-4-neon-tts": false,
		"gemini-3.1-flash-live": false, "gemini-embedding-2": false, "gemini-4-native-audio": false,
		"gemini-3.1-pro-preview-customtools": false, "gemma-4": false, "": false,
	} {
		if got := googleAnswers(id); got != want {
			t.Errorf("googleAnswers(%q) = %v", id, got)
		}
	}
}

// The order offered, and which one is suggested when the server's own
// suggestion isn't on the key's list.
func TestInOrder(t *testing.T) {
	t.Parallel()
	ids := func(models []Model) (out string, suggested string) {
		for _, m := range models {
			out += m.ID + " "
			if m.Suggested {
				suggested += m.ID + " "
			}
		}
		return out, suggested
	}
	// A key without the newest: the best it has of the ones the server
	// knows is suggested, ahead of any the server doesn't know.
	found := []listed{described(ai.OpenAI, "gpt-7-nova", "", 50), described(ai.OpenAI, "gpt-5.4", "", 10),
		described(ai.OpenAI, "gpt-5.6-sol", "", 20), described(ai.OpenAI, "gpt-7.1-nova", "", 60)}
	if got, suggested := ids(inOrder(found)); got != "gpt-5.6-sol gpt-5.4 gpt-7.1-nova gpt-7-nova " || suggested != "gpt-5.6-sol " {
		t.Errorf("order %q, suggested %q", got, suggested)
	}
	// Only models newer than the server: the newest is suggested.
	found = []listed{described(ai.Google, "gemini-5-argon", "Gemini 5 Argon", 0), described(ai.Google, "gemini-5.5-argon", "", 0)}
	if got, suggested := ids(inOrder(found)); got != "gemini-5.5-argon gemini-5-argon " || suggested != "gemini-5.5-argon " {
		t.Errorf("order %q, suggested %q", got, suggested)
	}
	// The server's own suggestion, when the key has it.
	found = []listed{described(ai.OpenAI, "gpt-6-luna", "", 1), described(ai.OpenAI, "gpt-6.3-astra", "", 2)}
	if got, suggested := ids(inOrder(found)); got != "gpt-6.3-astra gpt-6-luna " || suggested != "gpt-6.3-astra " {
		t.Errorf("order %q, suggested %q", got, suggested)
	}
	if len(inOrder(nil)) != 0 {
		t.Error("nothing listed offers nothing")
	}
	if !ai.IsSentence(notKnown) {
		t.Errorf("the note %q is shown as it is", notKnown)
	}
	// Every model the catalog has is one its sorter would let through, so
	// the catalog never hides what a key lists.
	for _, k := range catalog[ai.OpenAI] {
		if !openAIAnswers(k.id) {
			t.Errorf("openAIAnswers leaves out %s", k.id)
		}
	}
	for _, k := range catalog[ai.Google] {
		if !googleAnswers(k.id) {
			t.Errorf("googleAnswers leaves out %s", k.id)
		}
	}
}
