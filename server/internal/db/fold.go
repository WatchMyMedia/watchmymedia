package db

import (
	"database/sql/driver"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"modernc.org/sqlite"
)

// Fold is how searches compare names and titles, the typed and the stored
// alike: without regard to case in any alphabet or to a Latin letter's
// accent, a Greek word's last sigma as any other, a Turkish i with its dot or
// without, and ß as ss. SQLite's own lower() and LIKE only know the English
// alphabet's capitals, so queries fold with the function of the same name,
// which must not be used in an index, a view or a trigger: other programs
// that open the database don't have it.
//
// It folds as the trigram indexes' tokenizer does (remove_diacritics 1), so
// that a search answers the same with an index and without. That one knows
// nothing of ß and ı: FoldedApart finds the titles with those.
func Fold(s string) string {
	ascii := true
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		switch {
		case r == 'ß' || r == 'ẞ':
			b.WriteString("ss")
		case unicode.Is(accents, r):
		default:
			if d := norm.NFD.PropertiesString(s[i:]).Decomposition(); len(d) > 0 && d[0] < utf8.RuneSelf {
				r = rune(d[0])
			}
			// By way of the capital, as ς and σ share theirs, and ı and i.
			b.WriteRune(unicode.ToLower(unicode.ToUpper(r)))
		}
	}
	return b.String()
}

// accents are the marks the tokenizer drops, those of Latin letters.
var accents = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x300, Hi: 0x304, Stride: 1}, {Lo: 0x306, Hi: 0x30c, Stride: 1}, {Lo: 0x30f, Hi: 0x311, Stride: 2}, {Lo: 0x31b, Hi: 0x31b, Stride: 1},
	{Lo: 0x323, Hi: 0x328, Stride: 1}, {Lo: 0x32d, Hi: 0x32e, Stride: 1}, {Lo: 0x330, Hi: 0x331, Stride: 1},
}}

// FoldedApart is the condition that a title in history_items has a letter
// Fold and the trigram index fold differently. history_items_letters_idx
// holds those titles, and has the same words.
const FoldedApart = "title || show_title GLOB '*[ßẞıİ]*'"

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, ok := args[0].(string)
		if !ok {
			return nil, errors.New("fold takes text")
		}
		return Fold(s), nil
	})
}
