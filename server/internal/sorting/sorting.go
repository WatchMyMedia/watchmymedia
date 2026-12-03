// Package sorting is how titles sort by name: as they are written, or
// without a leading "The", "A" or "An" ("The Matrix" under M), which is the
// default and which an admin can turn off for the whole server.
package sorting

import (
	"strings"
	"sync/atomic"
)

// articles are the words left out at the start of a title, followed by the
// space that ends them, so "Theodore" and "A.I." keep their first letter.
var articles = []string{"the ", "a ", "an "}

// Articles is the server's Leave out The, A and An switch. It is on unless
// an admin turns it off; a nil Articles is on.
type Articles struct{ kept atomic.Bool }

// NewArticles is the switch as stored: skip is whether articles are left
// out.
func NewArticles(skip bool) *Articles {
	a := &Articles{}
	a.Set(skip)
	return a
}

// Skip says whether titles sort without a leading article.
func (a *Articles) Skip() bool { return a == nil || !a.kept.Load() }

// Set turns leaving out articles on or off.
func (a *Articles) Set(skip bool) { a.kept.Store(!skip) }

// Title is what a title sorts as, in its own case: without a leading "The",
// "A" or "An" when skip is set, as it is written otherwise.
func Title(title string, skip bool) string {
	if !skip {
		return title
	}
	for _, a := range articles {
		if len(title) >= len(a) && strings.EqualFold(title[:len(a)], a) {
			return title[len(a):]
		}
	}
	return title
}

// Key is a sort title as titles are compared: in lower case, by code point.
// Apps that merge several servers' pages compare sort titles the same way.
func Key(sortTitle string) string { return strings.ToLower(sortTitle) }

// Letter is the A–Z bar's letter for a sort title: its first letter, or #
// for a digit, a symbol or a letter outside A to Z, which sort before a and
// after z.
func Letter(sortTitle string) string {
	k := Key(sortTitle)
	if k != "" && k[0] >= 'a' && k[0] <= 'z' {
		return string(k[0] - 'a' + 'A')
	}
	return "#"
}
