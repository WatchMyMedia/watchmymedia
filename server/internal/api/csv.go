package api

import (
	"encoding/csv"
	"strings"
	"time"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
)

// csvCells keeps untrusted text from becoming a spreadsheet formula. CSV
// quoting alone only escapes the file format; spreadsheet imports still
// interpret formulas, including ones preceded by whitespace or a BOM.
func csvCells(cells []string) []string {
	for i, cell := range cells {
		trimmed := strings.TrimLeftFunc(cell, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' })
		if strings.ContainsAny(cell, "\t\r\n") || (trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0]))) {
			cells[i] = "'" + cell
		}
	}
	return cells
}

// csvResponse is how an operation that answers with a CSV file documents it.
var csvResponse = map[string]*huma.Response{"200": {Description: "CSV", Content: map[string]*huma.MediaType{"text/csv": {}}}}

// csvDownload answers with a CSV file to save, named after what it holds and
// the day: the columns' names, then what rows writes. An error once the file
// is under way can only end it early, so it is logged.
func csvDownload(what string, columns []string, rows func(*csv.Writer) error, deps Deps) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(hctx huma.Context) {
		hctx.SetHeader("Content-Type", "text/csv; charset=utf-8")
		hctx.SetHeader("Content-Disposition", `attachment; filename="watchmymedia-`+what+`-`+time.Now().Format(time.DateOnly)+`.csv"`)
		w := csv.NewWriter(hctx.BodyWriter())
		_ = w.Write(columns)
		if err := rows(w); err != nil {
			deps.Log.Error(what+" export failed", "err", err)
		}
		w.Flush()
	}}
}
