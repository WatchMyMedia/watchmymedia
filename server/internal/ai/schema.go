package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// schemaDepth is how deep a form's objects and lists may sit in one
// another: OpenAI takes ten levels.
const schemaDepth = 10

// CheckSchema says whether a form's schema is one every provider fills,
// and what is wrong with it when not. The providers each take a part of
// JSON Schema, and refuse a request whose schema is outside theirs
// (their structured outputs pages, read 2026-12-12), so a form keeps to
// what all of them take:
//
//   - an object at the root; types object, array, string, integer, number
//     and boolean, each written as one name;
//   - every object with additionalProperties false and every property in
//     required, as OpenAI asks. A part the model may leave out is a
//     string it leaves empty, a number it leaves 0 or a list it leaves
//     empty, said in the part's description;
//   - enum on strings and numbers, items on lists, and a description
//     anywhere;
//   - nothing else. Anthropic refuses limits on a number, a string's
//     length or a list's (maxItems, minimum, maxLength), so a limit is
//     said in the description and checked by the feature when the answer
//     comes back, as everything a model writes is.
//
// The Gateway checks each request's schema with it before any call, and
// so does the stand-in Gateway features are tested with.
func CheckSchema(schema json.RawMessage) error {
	var root any
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return fmt.Errorf("ai: the form's schema is not JSON: %w", err)
	}
	node, ok := root.(map[string]any)
	if !ok || node["type"] != "object" {
		return fmt.Errorf("ai: the form's schema is not an object at its root")
	}
	return checkSchemaNode(node, nil)
}

func checkSchemaNode(node map[string]any, path []string) error {
	fail := func(format string, args ...any) error {
		at := "the root"
		if len(path) > 0 {
			at = strings.Join(path, ".")
		}
		return fmt.Errorf("ai: the form's schema at %s: %s", at, fmt.Sprintf(format, args...))
	}
	if len(path) > schemaDepth {
		return fail("is more than %d levels deep", schemaDepth)
	}
	for key := range node {
		if !slices.Contains([]string{"type", "description", "enum", "properties", "required", "additionalProperties", "items"}, key) {
			return fail("%q is not something every provider takes", key)
		}
	}
	if d, ok := node["description"]; ok {
		if _, text := d.(string); !text {
			return fail("its description is not text")
		}
	}
	kind, _ := node["type"].(string)
	only := func(keys ...string) error {
		for _, key := range []string{"enum", "properties", "required", "additionalProperties", "items"} {
			if _, has := node[key]; has && !slices.Contains(keys, key) {
				return fail("%q does not belong on a %s", key, kind)
			}
		}
		return nil
	}
	switch kind {
	case "object":
		if err := only("properties", "required", "additionalProperties"); err != nil {
			return err
		}
		props, _ := node["properties"].(map[string]any)
		if len(props) == 0 {
			return fail("an object needs its properties")
		}
		if extra, isBool := node["additionalProperties"].(bool); !isBool || extra {
			return fail("an object needs additionalProperties false")
		}
		required, _ := node["required"].([]any)
		named := map[string]bool{}
		for _, r := range required {
			name, _ := r.(string)
			if _, has := props[name]; !has {
				return fail("required names %q, which is not a property", name)
			}
			named[name] = true
		}
		for name, p := range props {
			if !named[name] {
				return fail("%q is not in required: every property has to be", name)
			}
			child, isNode := p.(map[string]any)
			if !isNode {
				return fail("%q is not a schema", name)
			}
			if err := checkSchemaNode(child, append(slices.Clone(path), name)); err != nil {
				return err
			}
		}
	case "array":
		if err := only("items"); err != nil {
			return err
		}
		items, isNode := node["items"].(map[string]any)
		if !isNode {
			return fail("a list needs its items")
		}
		return checkSchemaNode(items, append(slices.Clone(path), "items"))
	case "string", "integer", "number":
		if err := only("enum"); err != nil {
			return err
		}
		values, has := node["enum"]
		if !has {
			return nil
		}
		list, _ := values.([]any)
		if len(list) == 0 {
			return fail("an enum needs its values")
		}
		for _, v := range list {
			_, text := v.(string)
			_, number := v.(json.Number)
			if text != (kind == "string") || number == (kind == "string") {
				return fail("an enum's values have to be of its type")
			}
		}
	case "boolean":
		return only()
	default:
		return fail("its type has to be one of object, array, string, integer, number and boolean")
	}
	return nil
}
