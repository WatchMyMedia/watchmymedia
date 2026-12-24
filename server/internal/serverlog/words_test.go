package serverlog

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"testing"

	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/logline/linetest"
)

// Kinds, Endings and the parts have every constant of theirs: they are what
// the API's types are made from, and what a page is held to.
func TestEveryWordIsListed(t *testing.T) {
	t.Parallel()
	listed := map[string][]string{}
	for _, k := range Kinds {
		listed["Kind"] = append(listed["Kind"], string(k))
		if kinds[k].title == "" || kinds[k].severity == "" {
			t.Errorf("%s has no title or severity", k)
		}
	}
	for _, e := range Endings {
		listed["Ending"] = append(listed["Ending"], string(e))
	}
	for _, p := range logline.Parts {
		listed["Part"] = append(listed["Part"], string(p))
	}
	found := map[string][]string{}
	linetest.Source(t, func(path string, _ *token.FileSet, f *ast.File) {
		if f.Name.Name != "serverlog" && f.Name.Name != "logline" {
			return
		}
		ast.Inspect(f, func(n ast.Node) bool {
			v, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			of, ok := v.Type.(*ast.Ident)
			if !ok || listed[of.Name] == nil {
				return true
			}
			for _, value := range v.Values {
				if lit, ok := value.(*ast.BasicLit); ok {
					word, _ := strconv.Unquote(lit.Value)
					found[of.Name] = append(found[of.Name], word)
				}
			}
			return true
		})
	})
	for of, words := range listed {
		slices.Sort(words)
		slices.Sort(found[of])
		if !slices.Equal(words, found[of]) {
			t.Errorf("%s: listed %q, and there are %q", of, words, found[of])
		}
	}
}
