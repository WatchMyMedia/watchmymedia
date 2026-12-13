package provider

import (
	"slices"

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

// catalog lists, per provider, the models the server has words or a price
// for, in the order they are offered.
//
// Anthropic's list is every model the key can use, as its Models API
// reports them with what each can do; the catalog adds the notes and
// prices. OpenAI's and Google's model lists say nothing of what a model
// can do, and include models that aren't for text at all, so for them the
// catalog is also the list of models offered: the ones here that the key
// can use. A provider's new model is offered after it is added here.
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
