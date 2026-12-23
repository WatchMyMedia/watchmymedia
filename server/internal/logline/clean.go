package logline

import (
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a line keeps of what the server logged. Addresses become "at home"
// or "away", query strings (which carry media tokens) are cut, paths are
// cut to file names, tokens go, and attributes named like a secret, an
// address or a person are left out, so a line can be shown to admins, read
// with the log's key and sent to a model as it is.

// dropped reports whether an attribute is left out of a line.
func dropped(key string) bool {
	k := strings.ToLower(key)
	if i := strings.LastIndexByte(k, '.'); i >= 0 {
		k = k[i+1:]
	}
	switch k {
	case "key", "user", "user_name", "username", "name", "email", "person", "owner", "account", "by", "device", "device_name", "target",
		"ip", "addr", "address", "addresses", "remote", "client", "host", "hostname", "origin", "url", "uri", "header", "headers":
		return true
	}
	for _, w := range []string{"token", "secret", "password", "cookie", "auth", "_key", "apikey"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

var quoted = regexp.MustCompile(`'[^']*'|"[^"]*"`)

// Clean takes addresses, query strings, tokens and folder paths out of
// text.
func Clean(s string) string {
	if strings.ContainsAny(s, `'"`) {
		s = quoted.ReplaceAllStringFunc(s, func(q string) string {
			inner := q[1 : len(q)-1]
			if looksLikePath(inner) {
				return q[:1] + base(withoutQuery(inner)) + q[len(q)-1:]
			}
			return q[:1] + cleanWords(inner) + q[len(q)-1:]
		})
	}
	return cleanWords(s)
}

func cleanWords(s string) string {
	if plainWord(s) {
		return s
	}
	words := strings.Fields(s)
	out := words[:0]
	// path is where in out a path began whose folder may have a space in
	// its name, so that its next words are more of it; -1 for none.
	path, bearer := -1, false
	for _, w := range words {
		switch {
		case bearer:
			bearer = false
			out = append(out, "…")
			continue
		case path >= 0 && strings.ContainsAny(w, `/\`) && !looksLikePath(strings.TrimLeft(w, leading)) && !strings.Contains(w, "://"):
			out = append(out[:path], cleanWord("/"+strings.TrimLeft(w, leading)))
			path = pathGoesOn(w, path)
			continue
		}
		at := len(out)
		c := cleanWord(w)
		out = append(out, c)
		if isPathWord(w) {
			path = pathGoesOn(w, at)
		} else if path >= 0 && strings.ContainsAny(w[len(w)-1:], ending) {
			path = -1
		}
		bearer = len(w) >= 6 && strings.EqualFold(w[len(w)-6:], "bearer")
	}
	return strings.Join(out, " ")
}

const (
	leading = "([{<,;"
	ending  = ")]}>,;:."
)

// isPathWord reports whether w is a path, or an attribute that is one.
func isPathWord(w string) bool {
	w = strings.TrimLeft(w, leading)
	if _, v, ok := strings.Cut(w, "="); ok && looksLikePath(v) {
		return true
	}
	return looksLikePath(w)
}

// pathGoesOn is at when the path that ends in w may go on after it: it
// names no file yet, and nothing closes it. Otherwise it is -1.
func pathGoesOn(w string, at int) int {
	if strings.ContainsAny(w[len(w)-1:], ending) || filepath.Ext(base(w)) != "" {
		return -1
	}
	return at
}

// plainWord reports whether s is one word with nothing in it to clean, as
// most values are.
func plainWord(s string) bool {
	if len(s) >= secretLen {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-' || c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

func cleanWord(w string) string {
	trimmed := strings.TrimRight(w, ",;.")
	if where, ok := Address(trimmed); ok {
		return where + w[len(trimmed):]
	}
	// Punctuation around a word stays around it.
	lead := len(w) - len(strings.TrimLeft(w, leading))
	trail := len(w) - len(strings.TrimRight(w, ending))
	if lead+trail >= len(w) {
		return w
	}
	core := w[lead : len(w)-trail]
	pre, post := w[:lead], w[len(w)-trail:]
	if k, v, ok := strings.Cut(core, "="); ok && !strings.Contains(k, "/") {
		if dropped(k) {
			return pre + k + "=…" + post
		}
		return pre + k + "=" + cleanValue(v) + post
	}
	return pre + cleanValue(core) + post
}

// cleanValue is one word or value cleaned.
func cleanValue(v string) string {
	if where, ok := Address(v); ok {
		return where
	}
	v = withoutQuery(v)
	if i := strings.Index(v, "://"); i >= 0 {
		v = v[i+3:]
		if i := strings.IndexByte(v, '/'); i >= 0 {
			v = v[i:]
		} else {
			return "…"
		}
	}
	if looksLikePath(v) {
		v = base(v)
	}
	if looksSecret(v) {
		return "…"
	}
	return v
}

// withoutQuery is an address or a path without its query, or what was cut
// of one.
func withoutQuery(v string) string {
	if i := strings.IndexByte(v, '?'); i >= 0 && (strings.Contains(v[:i], "/") || strings.Contains(v[i:], "=")) {
		v = v[:i]
	}
	if i := strings.IndexByte(v, '&'); i >= 0 && strings.Contains(v[i:], "=") {
		v = v[:i]
	}
	return v
}

func looksLikePath(v string) bool {
	if strings.HasPrefix(v, "/") || strings.HasPrefix(v, `\\`) {
		return strings.Count(v, "/")+strings.Count(v, `\`) >= 1 && len(v) > 1
	}
	return len(v) > 2 && v[1] == ':' && (v[2] == '\\' || v[2] == '/')
}

func base(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	return filepath.Base(filepath.FromSlash(p))
}

// secretLen is how long a word of letters and digits is before it is taken
// for a token. The server's own IDs, which lines do keep, have 32 at most;
// a sign-in's token has 43.
const secretLen = 40

// looksSecret reports whether v, or a part of it between dots as in a
// signed token, is made like a token: long, letters and digits mixed, and
// with fewer dashes than a file's name has.
func looksSecret(v string) bool {
	if len(v) < secretLen {
		return false
	}
	for part := range strings.SplitSeq(v, ".") {
		if len(part) < secretLen {
			continue
		}
		var letters, digits, dashes int
		for i := range len(part) {
			switch c := part[i]; {
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
				letters++
			case c >= '0' && c <= '9':
				digits++
			case c == '-', c == '_', c == '+', c == '/', c == '=':
				dashes++
			default:
				letters = -len(part)
			}
		}
		if letters > 0 && digits > 0 && dashes <= len(part)/12 {
			return true
		}
	}
	return false
}

// Address words an address as at home or away; ok is false for a word that
// isn't one. A name only a home network or a tailnet gives out is one too.
func Address(v string) (where string, ok bool) {
	if !strings.ContainsAny(v, ".:") {
		return "", false
	}
	if ap, err := netip.ParseAddrPort(v); err == nil {
		return whereIs(ap.Addr()), true
	}
	if a, err := netip.ParseAddr(strings.Trim(v, "[]")); err == nil {
		return whereIs(a), true
	}
	name := strings.ToLower(v)
	if i := strings.LastIndexByte(name, ':'); i > 0 && strings.Trim(name[i+1:], "0123456789") == "" {
		name = name[:i]
	}
	if strings.ContainsAny(name, `/\=@`) {
		return "", false
	}
	for _, end := range []string{".local", ".lan", ".home", ".internal", ".home.arpa"} {
		if strings.HasSuffix(name, end) {
			return "at home", true
		}
	}
	if strings.HasSuffix(name, ".ts.net") {
		return "away", true
	}
	return "", false
}

func whereIs(a netip.Addr) string {
	a = a.Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() {
		return "at home"
	}
	return "away"
}

// Someone is what stands in a line for a person's name.
const Someone = "someone"

// Nameless is l's text without names, the people's the server knows: a
// value it logged may hold one, as a file's name or another server's reply
// can. The message itself is the server's own words and stays, so an
// account called "play" doesn't blank half the log.
func (l *Line) Nameless(names []string) string {
	from := 0
	if strings.HasPrefix(l.Text, l.Msg) {
		from = len(l.Msg)
	}
	return l.Text[:from] + Unnamed(l.Text[from:], names)
}

// Unnamed is s with someone in place of each of names.
func Unnamed(s string, names []string) string {
	if s == "" {
		return s
	}
	return Replace(s, names, func(string) string { return Someone })
}

// Replace puts what with says in place of each of names in s, whole words
// only and whatever their case.
func Replace(s string, names []string, with func(name string) string) string {
	for _, n := range names {
		if utf8.RuneCountInString(n) < 2 {
			continue
		}
		for at := 0; at+len(n) <= len(s); {
			i := indexFold(s[at:], n)
			if i < 0 {
				break
			}
			i += at
			end := i + len(n)
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[end:])
			if i > 0 && isWordRune(before) || end < len(s) && isWordRune(after) {
				at = i + 1
				continue
			}
			instead := with(n)
			s = s[:i] + instead + s[end:]
			at = i + len(instead)
		}
	}
	return s
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// indexFold is strings.Index, whatever the letters' case. Names whose
// letters change length with their case are found as they are written.
func indexFold(s, n string) int {
	for i := 0; i+len(n) <= len(s); i++ {
		if strings.EqualFold(s[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

// Clip cuts s to n bytes at most, between characters, and says it did.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
