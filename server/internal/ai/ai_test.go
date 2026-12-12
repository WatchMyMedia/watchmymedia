package ai_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
)

func TestErrorsMatchByReason(t *testing.T) {
	err := fmt.Errorf("recap: %w", &ai.Error{Reason: ai.ReasonLimit, Detail: "the server's key reached its limit"})
	if !errors.Is(err, ai.ErrLimit) || errors.Is(err, ai.ErrProvider) {
		t.Errorf("errors.Is by reason failed for %v", err)
	}
	if r, ok := ai.ReasonOf(err); !ok || r != ai.ReasonLimit {
		t.Errorf("ReasonOf = %q %v", r, ok)
	}
	if _, ok := ai.ReasonOf(errors.New("other")); ok {
		t.Error("ReasonOf found a reason in a plain error")
	}
	cause := errors.New("connection reset")
	if e := (&ai.Error{Reason: ai.ReasonProvider, Err: cause}); !errors.Is(e, cause) {
		t.Error("the cause is not unwrapped")
	}
}

// Every reason is either a feature that can't be used, which apps leave
// out, or a call that failed, which they show in place.
func TestReasonsAreUnavailableOrFailed(t *testing.T) {
	failed := map[ai.Reason]bool{ai.ReasonKeyRefused: true, ai.ReasonLimit: true, ai.ReasonProvider: true, ai.ReasonDeclined: true}
	for _, e := range []*ai.Error{ai.ErrOff, ai.ErrFeatureOff, ai.ErrNoAccess, ai.ErrAdminOnly, ai.ErrTurnedOff, ai.ErrNoKey, ai.ErrOwnKeysOff,
		ai.ErrKeyRefused, ai.ErrUnsupported, ai.ErrLimit, ai.ErrProvider, ai.ErrDeclined} {
		if e.Reason.Unavailable() == failed[e.Reason] {
			t.Errorf("%s: unavailable %v, failed %v", e.Reason, e.Reason.Unavailable(), failed[e.Reason])
		}
	}
}

func TestOffRefusesEverything(t *testing.T) {
	ctx := context.Background()
	var g ai.Gateway = ai.Off{}
	for _, f := range ai.Features {
		if _, err := g.Ask(ctx, ai.Person{ID: 1, Admin: true}, f, ai.Request{Input: "x"}); !errors.Is(err, ai.ErrOff) {
			t.Errorf("Ask %s = %v, want off", f, err)
		}
		if _, err := g.Ready(ctx, ai.Person{ID: 1, Admin: true}, f); !errors.Is(err, ai.ErrOff) {
			t.Errorf("Ready %s = %v, want off", f, err)
		}
	}
	s, err := g.Status(ctx, ai.Person{ID: 1})
	if err != nil || s.State != ai.StateOff || len(s.Features) != len(ai.Features) {
		t.Fatalf("Status = %+v, %v", s, err)
	}
	for _, f := range s.Features {
		if f.Available || f.Reason != string(ai.ReasonOff) {
			t.Errorf("%+v while off", f)
		}
	}
}

func TestFeaturesAndProviders(t *testing.T) {
	for _, f := range ai.Features {
		if !f.Valid() {
			t.Errorf("%s not valid", f)
		}
	}
	if ai.Feature("song").Valid() {
		t.Error("an unknown feature is valid")
	}
	if !ai.Match.AdminOnly() || !ai.Explain.AdminOnly() || ai.Ask.AdminOnly() {
		t.Error("admin-only features are wrong")
	}
	if ai.Anthropic.Name() != "Anthropic" || ai.Compatible.Name() == "" {
		t.Error("provider names")
	}
	p := ai.Price{InputPerMillion: 5, OutputPerMillion: 25}
	if got := p.Cost(ai.Usage{InputTokens: 1_000_000, OutputTokens: 100_000}); got != 7.5 {
		t.Errorf("cost = %v, want 7.5", got)
	}
}

func TestStandIn(t *testing.T) {
	ctx := context.Background()
	g := aitest.New()
	g.Script(ai.Recap, aitest.Text("first"), aitest.Text("second"))
	alex := ai.Person{ID: 2}
	for _, want := range []string{"first", "second", "second"} {
		r, err := g.Ask(ctx, alex, ai.Recap, ai.Request{Input: "summaries"})
		if err != nil || r.Text != want || r.Key.Provider != ai.Anthropic {
			t.Fatalf("Ask = %+v, %v; want %q", r, err, want)
		}
	}
	if n := len(g.CallsFor(ai.Recap)); n != 3 {
		t.Errorf("%d recap calls recorded", n)
	}
	g.Fail(ai.Scene, &ai.Error{Reason: ai.ReasonLimit})
	if _, err := g.Ask(ctx, alex, ai.Scene, ai.Request{}); !errors.Is(err, ai.ErrLimit) {
		t.Errorf("scripted failure: %v", err)
	}
	g.Fail(ai.Ask, ai.ErrFeatureOff)
	s, _ := g.Status(ctx, alex)
	for _, f := range s.Features {
		switch ai.Feature(f.Feature) {
		case ai.Match, ai.Explain:
			if f.Available || f.Reason != string(ai.ReasonAdminOnly) {
				t.Errorf("%+v for a member", f)
			}
		case ai.Ask:
			if f.Available || f.Reason != string(ai.ReasonFeatureOff) {
				t.Errorf("%+v with ask off", f)
			}
		case ai.Scene:
			// A limit leaves the entry point.
			if !f.Available {
				t.Errorf("%+v at the limit", f)
			}
		}
	}
	g.SetKey(ai.Key{Whose: ai.Own, Provider: ai.OpenAI, Model: "m"})
	if _, err := g.Ask(ctx, alex, ai.Recap, ai.Request{Picture: []byte{0xff, 0xd8}}); !errors.Is(err, ai.ErrUnsupported) {
		t.Errorf("a picture to a model without pictures: %v", err)
	}
}

func TestSentence(t *testing.T) {
	for in, want := range map[string]string{
		"":   "",
		"  ": "",
		"this server's own model didn't answer in time.": "This server's own model didn't answer in time.",
		"the answer picked nothing from the library":     "The answer picked nothing from the library.",
		"Anthropic is busy. Try again in a moment.":      "Anthropic is busy. Try again in a moment.",
		"élan is a word": "Élan is a word.",
		"Is it there?":   "Is it there?",
	} {
		if got := ai.Sentence(in); got != want {
			t.Errorf("Sentence(%q) = %q, want %q", in, got, want)
		}
		if want != "" && !ai.IsSentence(want) {
			t.Errorf("IsSentence(%q) = false", want)
		}
	}
	if ai.IsSentence("") || ai.IsSentence("lowercase.") || ai.IsSentence("No full stop") {
		t.Error("IsSentence holds for words that aren't a sentence")
	}
}

// A model at another address is only ever the server's key, so pages name
// it as the server's own, for the people who use it as well as the admin
// who set it.
func TestProviderNames(t *testing.T) {
	t.Parallel()
	for p, want := range map[ai.Provider]string{ai.Anthropic: "Anthropic", ai.OpenAI: "OpenAI", ai.Google: "Google", ai.Compatible: "this server's own model"} {
		if got := p.Name(); got != want {
			t.Errorf("%s is named %q, want %q", p, got, want)
		}
	}
	if got := ai.Sentence(ai.Compatible.Name() + " didn't answer in time"); got != "This server's own model didn't answer in time." {
		t.Errorf("a sentence that starts with it = %q", got)
	}
}
