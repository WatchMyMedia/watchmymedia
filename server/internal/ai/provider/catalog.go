package provider

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"watchmymedia/server/internal/ai"
)

// known is what the server knows of a model beyond what its provider's
// model list says: a line about it, and its listed price, from which use
// is estimated in dollars. Prices are the providers' standard rates in US
// dollars per million tokens, read from their pricing pages on 2026-12-11;
// a provider's bill is the real figure.
type known struct {
	id   string
	name string
	note string
	// suggested is the provider's most capable general model.
	suggested bool
	// pictures and forms are used where the provider's model list doesn't
	// say what a model can do (OpenAI, Google).
	pictures, forms bool
	price           *ai.Price
}

func price(in, out, cacheRead, cacheWrite float64) *ai.Price {
	return &ai.Price{InputPerMillion: in, OutputPerMillion: out, CacheReadPerMillion: cacheRead, CacheWritePerMillion: cacheWrite}
}

// catalog is what the server can say of the models it knows: a name, a
// note, a price, and which one to suggest, in the order they are offered.
// It is never the list of what a key may choose from. That comes from the
// provider, for the key, every time: a model the provider adds is offered
// the day it is, after the ones here, without a word or a price until a
// later server knows it.
//
// Anthropic's list says what each model can do. OpenAI's and Google's are
// little more than ids, with speech, picture and embedding models among
// them, so those are sorted by name: openAIAnswers and googleAnswers.
var catalog = map[ai.Provider][]known{
	ai.Anthropic: {
		{id: "claude-opus-5-5", name: "Claude Opus 5.5", suggested: true,
			note: "The most capable. Best at telling who is who in a scene.", price: price(4, 20, 0.20, 5)},
		{id: "claude-sonnet-5-5", name: "Claude Sonnet 5.5",
			note: "Quicker, and about half the price a question.", price: price(2, 10, 0.10, 2.50)},
		// Priced for prompts up to 100,000 tokens, which every feature's are.
		{id: "claude-haiku-5-5", name: "Claude Haiku 5.5",
			note:  "The quickest and cheapest. Fine for search in plain words; weaker on story questions.",
			price: price(0.10, 0.50, 0.01, 0.125)},
		{id: "claude-fable-5-2", name: "Claude Fable 5.2", price: price(8, 40, 0.20, 10)},
		{id: "claude-opus-5", name: "Claude Opus 5", price: price(5, 25, 0.50, 6.25)},
		{id: "claude-sonnet-5", name: "Claude Sonnet 5", price: price(2, 10, 0.20, 2.50)},
	},
	ai.OpenAI: {
		{id: "gpt-6.3-astra", name: "GPT-6.3 Astra", suggested: true, pictures: true, forms: true,
			note: "The most capable.", price: price(8, 40, 0.40, 10)},
		{id: "gpt-6.2-sol", name: "GPT-6.2 Sol", pictures: true, forms: true,
			note: "About a quarter of the price a question.", price: price(2, 10, 0.10, 2.50)},
		{id: "gpt-6.1-terra", name: "GPT-6.1 Terra", pictures: true, forms: true,
			note: "About an eighth of the price a question.", price: price(1, 5, 0.05, 1.25)},
		{id: "gpt-6-luna", name: "GPT-6 Luna", pictures: true, forms: true,
			note: "The cheapest. Fine for search in plain words; weaker on story questions.", price: price(0.10, 0.50, 0.01, 0.125)},
		// Earlier ones a key may still have, or have instead. Where OpenAI
		// lists no price for writing to its cache, a write costs as input.
		{id: "gpt-6.2-astra", name: "GPT-6.2 Astra", pictures: true, forms: true, price: price(8, 40, 0.40, 10)},
		{id: "gpt-6-astra", name: "GPT-6 Astra", pictures: true, forms: true, price: price(10, 50, 1, 12.50)},
		{id: "gpt-6.1-sol", name: "GPT-6.1 Sol", pictures: true, forms: true, price: price(2, 10, 0.10, 2.50)},
		{id: "gpt-6-sol", name: "GPT-6 Sol", pictures: true, forms: true, price: price(2, 10, 0.20, 2.50)},
		{id: "gpt-5.6-sol", name: "GPT-5.6 Sol", pictures: true, forms: true, price: price(5, 30, 0.50, 6.25)},
		{id: "gpt-5.6-terra", name: "GPT-5.6 Terra", pictures: true, forms: true, price: price(2, 12, 0.20, 2.50)},
		{id: "gpt-5.6-luna", name: "GPT-5.6 Luna", pictures: true, forms: true, price: price(0.20, 1.20, 0.02, 0.25)},
		{id: "gpt-5.5", name: "GPT-5.5", pictures: true, forms: true, price: price(5, 30, 0.50, 5)},
		{id: "gpt-5.4", name: "GPT-5.4", pictures: true, forms: true, price: price(2.50, 15, 0.25, 2.50)},
		{id: "gpt-5.4-mini", name: "GPT-5.4 mini", pictures: true, forms: true, price: price(0.75, 4.50, 0.075, 0.75)},
		{id: "gpt-5.2", name: "GPT-5.2", pictures: true, forms: true, price: price(1.75, 14, 0.175, 1.75)},
	},
	ai.Google: {
		{id: "gemini-4-carbon", name: "Gemini 4 Carbon", suggested: true, pictures: true, forms: true,
			note: "The most capable.", price: price(4, 20, 0.20, 4)},
		{id: "gemini-4-neon", name: "Gemini 4 Neon", pictures: true, forms: true,
			note: "About three quarters of the price a question.", price: price(3, 15, 0.15, 3)},
		{id: "gemini-4-hydrogen", name: "Gemini 4 Hydrogen", pictures: true, forms: true,
			note: "Under half the price a question.", price: price(1.50, 7.50, 0.075, 1.50)},
		// No price: Google lists one that changes on 2027-01-01.
		{id: "gemini-3.8-flash", name: "Gemini 3.8 Flash", pictures: true, forms: true},
		{id: "gemini-3.5-flash-lite", name: "Gemini 3.5 Flash-Lite", pictures: true, forms: true,
			note: "The cheapest. Fine for search in plain words; weaker on story questions.", price: price(0.30, 2.50, 0.03, 0.30)},
	},
}

func lookup(p ai.Provider, id string) (known, int, bool) {
	i := slices.IndexFunc(catalog[p], func(k known) bool { return k.id == id })
	if i < 0 {
		return known{}, 0, false
	}
	return catalog[p][i], i, true
}

// notKnown is the note on a model the provider lists and the server has no
// words for.
const notKnown = "Newer than this server, which hasn't tried it and knows no price for it."

// listed is a model on a provider's list, with where it goes in the order
// offered.
type listed struct {
	Model
	// order is its place in the catalog, or the catalog's length for a
	// model that isn't there.
	order int
	// newer sorts the models the catalog doesn't have, the higher first:
	// when the provider made it, where its list says.
	newer int64
}

// inOrder is a provider's list as it is offered: the models the server has
// words for first, in its order; then the rest, the newest first; and the
// first of them suggested when the one the server would suggest isn't
// among them.
func inOrder(found []listed) []Model {
	slices.SortStableFunc(found, func(a, b listed) int {
		return cmp.Or(cmp.Compare(a.order, b.order), cmp.Compare(b.newer, a.newer), cmp.Compare(b.ID, a.ID))
	})
	models := make([]Model, len(found))
	suggested := false
	for i, l := range found {
		models[i] = l.Model
		suggested = suggested || l.Suggested
	}
	if !suggested && len(models) > 0 {
		models[0].Suggested = true
	}
	return models
}

// described is a model by id as the server offers it: with the catalog's
// words when it has them, and otherwise by the name the provider gave, as
// one that reads pictures and fills forms, which every model the two
// sorters let through does.
func described(p ai.Provider, id, name string, newer int64) listed {
	if k, i, ok := lookup(p, id); ok {
		return listed{order: i, Model: Model{ID: k.id, Name: k.name, Suggested: k.suggested,
			Pictures: k.pictures, Forms: k.forms, Note: k.note, Price: k.price}}
	}
	return listed{order: len(catalog[p]), newer: newer,
		Model: Model{ID: id, Name: cmp.Or(name, id), Pictures: true, Forms: true, Note: notKnown}}
}

var (
	// A dated copy of a model, as OpenAI lists beside the name that
	// follows it: gpt-5.4-2026-03-05.
	datedCopy = regexp.MustCompile(`-\d{4}-\d{2}-\d{2}$`)
	// A numbered copy, as Google lists beside the name that follows it:
	// gemini-4-carbon-001.
	numberedCopy = regexp.MustCompile(`-\d{3}$`)
)

// generation is the number a model's id leads with after its family's
// name: 6 for gpt-6.3-astra, 4 for gemini-4-carbon. 0 when there is none.
func generation(rest string) int {
	n := 0
	for _, r := range rest {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// openAIAnswers reports whether an id on OpenAI's list is a model that
// answers the way the server asks: a GPT model from GPT-5 on, which takes
// an effort setting, a picture and a form. Left out by their names are the
// ones for speech, pictures, search and code, the chat copies that take no
// effort setting, and the pro ones, which Chat Completions doesn't serve.
func openAIAnswers(id string) bool {
	rest, ok := strings.CutPrefix(id, "gpt-")
	if !ok || generation(rest) < 5 {
		return false
	}
	for _, not := range []string{"audio", "realtime", "image", "tts", "transcribe", "search", "codex", "chat", "instruct", "embedding", "moderation", "computer", "research", "-pro"} {
		if strings.Contains(rest, not) {
			return false
		}
	}
	return true
}

// googleAnswers reports whether an id on Google's list is a model that
// answers the way the server asks: a Gemini model from Gemini 3 on, which
// takes a thinking level, a picture and a form. Google's list says which
// models generate content, and not which of those make pictures or speech
// instead of text, so those are left out by their names.
func googleAnswers(id string) bool {
	rest, ok := strings.CutPrefix(id, "gemini-")
	if !ok || generation(rest) < 3 {
		return false
	}
	for _, not := range []string{"embedding", "image", "tts", "audio", "live", "robotics", "computer", "research", "customtools"} {
		if strings.Contains(rest, not) {
			return false
		}
	}
	return true
}

// NameOf is a model's name as its provider writes it, or its id for a
// model the server has no name for.
func NameOf(p ai.Provider, model string) string {
	if k, _, ok := lookup(p, model); ok {
		return k.name
	}
	return model
}

// PriceOf is a model's listed price, or nil when the server knows none: a
// model newer than this server, or one an admin runs.
func PriceOf(p ai.Provider, model string) *ai.Price {
	k, _, _ := lookup(p, model)
	return k.price
}
