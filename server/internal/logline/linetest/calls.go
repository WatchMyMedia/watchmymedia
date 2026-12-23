package linetest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Source parses every file of the server that isn't a test and gives it to
// fn, with its path in the server's folder: for tests that hold what the
// server logs against what reads it.
func Source(t testing.TB, fn func(path string, at *token.FileSet, f *ast.File)) {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(here), "../../..")
	at := token.NewFileSet()
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(at, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err == nil {
			fn(filepath.ToSlash(rel), at, f)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Messages are the server's own words in what it logs, and where.
func Messages(t testing.TB) map[string]string {
	t.Helper()
	said := map[string]string{}
	Source(t, func(path string, at *token.FileSet, f *ast.File) {
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			msg := 0
			switch sel.Sel.Name {
			case "Debug", "Info", "Warn", "Error":
			case "DebugContext", "InfoContext", "WarnContext", "ErrorContext":
				msg = 1
			case "Log", "LogAttrs":
				msg = 2
			default:
				return true
			}
			if len(c.Args) <= msg {
				return true
			}
			ast.Inspect(c.Args[msg], func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						said[s] = path + ":" + strconv.Itoa(at.Position(lit.Pos()).Line)
					}
				}
				return true
			})
			return true
		})
	})
	return said
}
