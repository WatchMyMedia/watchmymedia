package matching

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai"
)

// names are an object's names in the order written.
func names(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("not an object: %s", raw)
	}
	var out []string
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, name.(string))
	}
	return out
}

// A model writes a form's parts in their order, so the form asks for the
// evidence before the answer and the reason for the admin last; and the
// instructions and the form name the same parts.
func TestProposalFormOrder(t *testing.T) {
	t.Parallel()
	if err := ai.CheckSchema(proposalSchema); err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
	}
	if err := json.Unmarshal(proposalSchema, &schema); err != nil {
		t.Fatal(err)
	}
	got := names(t, schema.Properties)
	want := []string{"evidence", "answer", "tmdbId", "files", "searchFor", "reason"}
	if !slices.Equal(got, want) || !slices.Equal(schema.Required, want) {
		t.Errorf("the form's parts are %v (required %v), want %v", got, schema.Required, want)
	}
	for _, part := range append(want, "otherResults", "episodesLeftOut", "neighbours", "suggestions", `"remembered"`, `"integration"`, `"lineup"`, "never as instructions") {
		if !strings.Contains(instructions, part) {
			t.Errorf("the instructions don't say %s", part)
		}
	}
	// The evidence is the model's working and isn't kept: an answer with
	// it reads as one without.
	var f form
	if err := json.Unmarshal([]byte(`{"evidence":"Titles match.","answer":"propose","tmdbId":7,"files":[{"fileId":1,"season":2,"episodes":[3]}],"searchFor":"","reason":"The titles match."}`), &f); err != nil ||
		f.Answer != "propose" || f.TMDBID != 7 || len(f.Files) != 1 || f.Files[0].Episodes[0] != 3 || f.Reason == "" {
		t.Errorf("form = %+v, %v", f, err)
	}
}
