package logline

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	// Someone is what stands in a line for a person's name.
	Someone = "someone"
	// thisServer stands for the server's own, which is often its owner's.
	thisServer = "this server"
	// A machine's name stays in a kept line between these, so that a reader
	// who isn't told it can be given something else in its place wherever it
	// is (Marked). Nothing that is logged can have them (tidy).
	machineFrom, machineTo = "\x02", "\x03"
)

// Names are the names to take out of lines' values: whoever has one, the
// machines that convert for the server and the server itself are called as
// people like, which is often after themselves.
type Names struct {
	// of are the longest first, so that "Jo Ann" isn't found as "Jo", and
	// each is with what stands in for it.
	of []named
	// people are those of people alone.
	people []named
}

type named struct{ name, with string }

// plainWords are what no name is looked for as in the middle of a value: they
// are what stands in for one, or as likely the server's own word.
var plainWords = setOf("at home away someone this server machine http https watchmymedia")

// NamesOf makes Names of people's, machines' and the server's own. One of a
// single letter is left out.
func NamesOf(people, machines, server []string) Names {
	var n Names
	for _, p := range people {
		n.people = append(n.people, forms(p, Someone)...)
	}
	byLength(n.people)
	n.of = slices.Clone(n.people)
	for _, m := range machines {
		if m = oneLine(m); m != "" {
			n.of = append(n.of, forms(m, machineFrom+replace(m, n.people)+machineTo)...)
		}
	}
	for _, s := range server {
		n.of = append(n.of, forms(s, thisServer)...)
	}
	byLength(n.of)
	return n
}

// byLength puts the longest first. Of two that are the same the first given
// stays, so a machine called as somebody is hides them both.
func byLength(names []named) {
	slices.SortStableFunc(names, func(a, b named) int { return len(b.name) - len(a.name) })
}

// forms are the ways a text may have a name: as it was given, with either
// kind of apostrophe, and with its accents put as a Mac's file names have
// them.
func forms(name, with string) []named {
	name = oneLine(name)
	if utf8.RuneCountInString(name) < 2 || plainWords[strings.ToLower(name)] {
		return nil
	}
	var of []named
	for _, f := range []string{name, strings.ReplaceAll(name, "'", "’"), strings.ReplaceAll(name, "’", "'")} {
		for _, f := range []string{f, norm.NFC.String(f), norm.NFD.String(f)} {
			if !slices.ContainsFunc(of, func(o named) bool { return o.name == f }) {
				of = append(of, named{f, with})
			}
		}
	}
	return of
}

// oneLine is s as lines have texts, with one space between its words.
func oneLine(s string) string { return strings.Join(strings.Fields(tidy(s)), " ") }

// Nameless is l's text without names: a value it logged may hold one, as a
// file's name or another server's reply can. The message itself, what its
// values are called and the values that are the server's own words stay, so
// an account called "play" or a machine called "GET" doesn't blank half the
// log, or show in what is missing.
func (l *Line) Nameless(names Names) string {
	from := 0
	if strings.HasPrefix(l.Text, l.Msg) {
		from = len(l.Msg)
	}
	if len(l.attrs) == 0 {
		return clipped(l.Text[:from] + names.Hide(l.Text[from:]))
	}
	var b strings.Builder
	b.Grow(len(l.Text) + 32)
	b.WriteString(l.Msg)
	for _, a := range l.attrs {
		if !serversKey(a.key) {
			a.key = names.Hide(a.key)
		}
		if a.machine {
			a.value = names.Machine(a.value)
		} else if !a.own {
			a.value = names.Hide(a.value)
		}
		a.write(&b)
	}
	return clipped(b.String())
}

// serversKey reports whether a value is called as the server's code calls
// them, in small letters, and not by something it was given.
func serversKey(key string) bool {
	return strings.IndexFunc(key, func(r rune) bool { return r != '_' && r != '.' && (r < 'a' || r > 'z') && (r < '0' || r > '9') }) < 0
}

// Hide is a value without names. A machine's is Marked.
func (n Names) Hide(s string) string { return replace(s, n.of) }

// Machine is the name of a machine, Marked whole, with nobody's name in it.
func (n Names) Machine(name string) string {
	if name == "" || name == leftOut {
		return name
	}
	return machineFrom + replace(name, n.people) + machineTo
}

// HideData is JSON without names in its texts.
func (n Names) HideData(data string) string {
	return texts(data, func(s string) string { return n.Hide(tidy(s)) })
}

// Marked is a line's text with what with says in place of each machine's
// name in it. It is what the text says to whoever may know them when with
// is nil.
func Marked(text string, with func(name string) string) string {
	if !strings.Contains(text, machineFrom) {
		return text
	}
	var b strings.Builder
	for text != "" {
		before, rest, found := strings.Cut(text, machineFrom)
		b.WriteString(before)
		if !found {
			break
		}
		name, after, _ := strings.Cut(rest, machineTo)
		if with != nil {
			name = with(name)
		}
		b.WriteString(name)
		text = after
	}
	return b.String()
}

// MarkedData is Marked for the texts in JSON.
func MarkedData(data string, with func(name string) string) string {
	if !strings.Contains(data, `\u0002`) { // as JSON has machineFrom
		return data
	}
	return texts(data, func(s string) string { return Marked(s, with) })
}

// texts is JSON with each text in it as fn makes it.
func texts(data string, fn func(string) string) string {
	d := json.NewDecoder(strings.NewReader(data))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return ""
	}
	var walk func(v any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case string:
			return fn(v)
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
		case map[string]any:
			for k := range v {
				v[k] = walk(v[k])
			}
		}
		return v
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(walk(v)) != nil {
		return ""
	}
	return strings.TrimSpace(b.String())
}

// clipped is text within a line's length, with no machine's name cut short.
func clipped(text string) string {
	if len(text) <= maxText {
		return text
	}
	return uncut(strings.TrimSuffix(Clip(text, maxText), leftOut)) + leftOut
}

// uncut is the start of a text without the machine's name it was cut in.
func uncut(text string) string {
	if i := strings.LastIndex(text, machineFrom); i > strings.LastIndex(text, machineTo) {
		return text[:i]
	}
	return text
}

// replace puts what stands in for each of names in its place in s, whole
// words only and whatever their case. s is gone through once, so what
// stands in for a name isn't looked in for another.
func replace(s string, names []named) string {
	if s == "" || len(names) == 0 {
		return s
	}
	var b strings.Builder
	from := 0
	before := ' ' // the character before i
	for i := 0; i < len(s); {
		if !isWordRune(before) {
			if n, ok := nameAt(s[i:], names); ok {
				b.WriteString(s[from:i])
				b.WriteString(n.with)
				before, _ = utf8.DecodeLastRuneInString(n.name)
				i += len(n.name)
				from = i
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		before = r
		i += size
	}
	if from == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}

// nameAt is the longest of names s begins with, as a whole word. A name
// whose letters change length with their case is found as it is written.
func nameAt(s string, names []named) (named, bool) {
	for _, n := range names {
		if len(n.name) > len(s) || !strings.EqualFold(s[:len(n.name)], n.name) {
			continue
		}
		if after, _ := utf8.DecodeRuneInString(s[len(n.name):]); len(n.name) == len(s) || !isWordRune(after) {
			return n, true
		}
	}
	return named{}, false
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}
