package ai

import (
	"strings"
	"testing"
)

func TestCheckSchema(t *testing.T) {
	const pick = `{"type":"object","additionalProperties":false,"required":["number","reason"],"properties":{"number":{"type":"integer"},"reason":{"type":"string","description":"At most 14 words."}}}`
	good := []string{
		`{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string"}}}`,
		`{"type":"object","additionalProperties":false,"required":["picks","kind","sure","score"],"properties":{` +
			`"picks":{"type":"array","description":"At most twelve.","items":` + pick + `},` +
			`"kind":{"type":"string","enum":["movie","show"]},"sure":{"type":"boolean"},"score":{"type":"number","enum":[1,2.5]}}}`,
	}
	for _, schema := range good {
		if err := CheckSchema([]byte(schema)); err != nil {
			t.Errorf("%s: %v", schema, err)
		}
	}

	object := func(inner string) string {
		return `{"type":"object","additionalProperties":false,"required":["a"],"properties":{"a":` + inner + `}}`
	}
	deep := `{"type":"string"}`
	for range 11 {
		deep = `{"type":"array","items":` + deep + `}`
	}
	bad := map[string]string{
		`not json`: "not JSON",
		`[1]`:      "not an object at its root",
		`{"type":"array","items":{"type":"string"}}`: "not an object at its root",
		// What OpenAI refuses.
		`{"type":"object","required":["a"],"properties":{"a":{"type":"string"}}}`:                                   "additionalProperties false",
		`{"type":"object","additionalProperties":true,"required":["a"],"properties":{"a":{"type":"string"}}}`:       "additionalProperties false",
		`{"type":"object","additionalProperties":false,"required":[],"properties":{"a":{"type":"string"}}}`:         `"a" is not in required`,
		`{"type":"object","additionalProperties":false,"properties":{"a":{"type":"string"}}}`:                       `"a" is not in required`,
		`{"type":"object","additionalProperties":false,"required":["a","b"],"properties":{"a":{"type":"string"}}}`:  `required names "b"`,
		object(`{"type":"object","additionalProperties":false,"required":[],"properties":{"b":{"type":"string"}}}`): `a: "b" is not in required`,
		// What Anthropic refuses.
		object(`{"type":"array","maxItems":12,"items":{"type":"string"}}`): `a: "maxItems"`,
		object(`{"type":"integer","minimum":0}`):                           `"minimum"`,
		object(`{"type":"string","maxLength":40}`):                         `"maxLength"`,
		// What only some take, or take in part.
		object(`{"type":["string","null"]}`):                       "its type has to be one of",
		object(`{"anyOf":[{"type":"string"},{"type":"integer"}]}`): `"anyOf"`,
		object(`{"$ref":"#"}`):                                     `"$ref"`,
		object(`{"type":"string","format":"date"}`):                `"format"`,
		object(`{"type":"null"}`):                                  "its type has to be one of",
		// What makes no sense.
		object(`{"type":"array"}`):                                    "a list needs its items",
		object(`{"type":"string","enum":[]}`):                         "an enum needs its values",
		object(`{"type":"string","enum":["a",1]}`):                    "of its type",
		object(`{"type":"integer","enum":["a"]}`):                     "of its type",
		object(`{"type":"boolean","enum":[true]}`):                    `"enum" does not belong on a boolean`,
		object(`{"type":"string","items":{"type":"string"}}`):         `"items" does not belong on a string`,
		object(`{"type":"string","description":7}`):                   "its description is not text",
		object(`{"type":"object","additionalProperties":false}`):      "an object needs its properties",
		object(`{"type":"array","items":{"type":"array","items":7}}`): "a.items: a list needs its items",
		object(deep): "levels deep",
	}
	for schema, want := range bad {
		err := CheckSchema([]byte(schema))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.90s: %v, want an error with %q", schema, err, want)
		}
	}
}
