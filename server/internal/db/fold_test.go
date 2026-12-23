package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"unicode"
)

// tokenizerLacks are the letters SQLite's tables leave alone where Unicode
// folds them: capitals added since (Cherokee, Georgian and rare Latin and
// Cyrillic ones) and a few old letterforms. No title is expected to have one.
var tokenizerLacks = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x1e0, Hi: 0x1e1, Stride: 1}, {Lo: 0x37f, Hi: 0x37f, Stride: 1}, {Lo: 0x528, Hi: 0x52f, Stride: 1}, {Lo: 0x13a0, Hi: 0x13f5, Stride: 1},
	{Lo: 0x1c80, Hi: 0x1cbf, Stride: 1}, {Lo: 0x1e9b, Hi: 0x1e9b, Stride: 1}, {Lo: 0x2c2f, Hi: 0x2c2f, Stride: 1}, {Lo: 0xa698, Hi: 0xa69b, Stride: 1},
	{Lo: 0xa796, Hi: 0xa7f5, Stride: 1},
}}

// A search looks some words up in a trigram index and compares others itself
// (Fold). Letter by letter, the index's tokenizer does as Fold does, but for
// those the index of titles FoldedApart is there for.
func TestFoldIsTheTrigramIndexsOwn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	conn, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE letters (id INTEGER PRIMARY KEY, title TEXT, show_title TEXT DEFAULT '')`)
	exec(`CREATE VIRTUAL TABLE tokens USING fts5(title, content = 'letters', content_rowid = 'id', tokenize = 'trigram remove_diacritics 1')`)
	exec(`CREATE VIRTUAL TABLE terms USING fts5vocab(tokens, 'instance')`)
	for r := rune('A'); r < 0x10000; r++ {
		if unicode.IsLetter(r) || unicode.IsMark(r) {
			exec(`INSERT INTO letters (id, title) VALUES (?, ?)`, r, "x"+string(r)+"y")
		}
	}
	exec(`INSERT INTO tokens (tokens) VALUES ('rebuild')`)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	terms := map[rune]string{}
	read := func(q string, scan func(*sql.Rows) error) {
		t.Helper()
		rows, err := conn.QueryContext(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			if err := scan(rows); err != nil {
				t.Fatal(err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	read(`SELECT doc, term FROM terms`, func(rows *sql.Rows) error {
		var r rune
		var term string
		err := rows.Scan(&r, &term)
		terms[r] = term
		return err
	})
	apart, letters := "", 0
	read(`SELECT id, `+FoldedApart+` FROM letters`, func(rows *sql.Rows) error {
		var r rune
		var listed bool
		if err := rows.Scan(&r, &listed); err != nil {
			return err
		}
		letters++
		want, ok := terms[r]
		if !ok {
			want = "xy" // a mark it drops leaves two letters, which are no trigram
		}
		if listed {
			apart += string(r)
		} else if got := Fold("x" + string(r) + "y"); got != want && !unicode.Is(tokenizerLacks, r) {
			t.Errorf("%c (%U) folds to %q, in the index to %q", r, r, got, want)
		}
		return nil
	})
	if letters < 50_000 || apart != "ßİıẞ" {
		t.Errorf("of %d letters, folded apart: %q", letters, apart)
	}
}
