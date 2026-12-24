package logline

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a line keeps of what the server logged. Addresses and the names of
// computers become "at home" or "away", e-mail addresses "someone", query
// strings (which carry media tokens) are cut, paths are cut to file names,
// tokens and passwords go, and attributes named like a secret, an address
// or a person are left out, so a line can be shown to admins, read with the
// log's key and sent to a model as it is.
//
// Anybody can have a text logged as long as they like, so how much of one is
// cleaned is bounded here (cut), and nothing looks through what is left of a
// text again for each piece of it.
//
// Logging a value of a new kind: add a real one to TestCleanWhatIsLogged.

// maxClean is how much of a text is cleaned, in bytes. A line keeps no more.
const maxClean = maxText

// leftOut stands in a line for what isn't kept.
const leftOut = "…"

// cut is as much of s as is cleaned. It ends between words, as half a token
// doesn't look like one; of a longer run than that nothing is kept.
func cut(s string) string {
	if len(s) <= maxClean {
		return s
	}
	i := strings.LastIndexAny(s[:maxClean], " \t\r\n,;")
	if i <= 0 {
		return leftOut
	}
	return s[:i]
}

// blankBraille is the braille pattern with no dots, which Unicode counts among
// what is seen.
const blankBraille = '\u2800'

// tidy is s on one line, with nothing in it that can't be seen: what an app or
// another server says is read by people, and given to assistants, who must see
// the same.
func tidy(s string) string {
	plain := true
	for i := range len(s) {
		if s[i] < ' ' || s[i] >= 0x7f {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.IsSpace(r):
			return ' '
		case unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point), r == blankBraille:
			return -1
		}
		return r
	}, s)
}

// Clean takes addresses, computers' names, e-mail addresses, query strings,
// secrets and folder paths out of text.
func Clean(s string) string { return clean(s, inText) }

// clean is Clean for text whose first word is said to be something.
func clean(s string, is saying) string {
	if plainWord(s) && is != aHost {
		return s
	}
	return cleanText(cut(s), is)
}

// cleanText is clean for a text of any length, in time that goes by it.
func cleanText(s string, is saying) string {
	s = withoutSecrets(tidy(s))
	if strings.Contains(s, "x509") {
		s = issuedTo.ReplaceAllString(s, "$2“…”$1")
	}
	if strings.ContainsAny(s, `'"`) {
		s = cleanQuoted(s)
	}
	return cleanWords(s, is)
}

var (
	quoted = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	// issuedTo is a certificate's name where an error quotes it: often its
	// computer's or its owner's.
	issuedTo = regexp.MustCompile(`“[^”]*”( certificate)|(certificate )"[^"]*"`)
	// hostQuoted is what comes before a computer's name in quotes.
	hostQuoted = regexp.MustCompile(`(?i)\bhost(?:name)?\s*[=:]?\s*$`)
)

// cleanQuoted cleans what is in quotes in s, each on its own.
func cleanQuoted(s string) string {
	var b strings.Builder
	from := 0
	for _, at := range quoted.FindAllStringIndex(s, -1) {
		before := s[from:at[0]]
		b.WriteString(before)
		q, inner := s[at[0]:at[0]+1], s[at[0]+1:at[1]-1]
		switch {
		case looksLikePath(inner):
			inner = cleanName(pathName(withoutQuery(inner)))
		case hostQuoted.MatchString(before[max(0, len(before)-16):]):
			inner = cleanWords(inner, aHost)
		default:
			inner = cleanWords(inner, aValue)
		}
		b.WriteString(q + inner + q)
		from = at[1]
	}
	if from == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}

// saying is what the words before one say of it.
type saying int

const (
	inText saying = iota
	// aName is a title's or a folder's name, which may be made like a
	// computer's and is none.
	aName
	// aValue is a value on its own: quoted, or after "=".
	aValue
	// aPlace follows a word such as "at" or "to", or is in brackets.
	aPlace
	// aHost is where only a computer's name goes, as in a failed lookup.
	aHost
)

// keyed is what the names of some attributes say of their values.
var keyed = map[string]saying{
	"server": aHost, "site": aHost, "push_service": aHost, "back_to": aHost, "joined_from": aHost,
	"path": aName, "paths": aName, "folder": aName, "file": aName, "title": aName, "item": aName, "movie": aName, "drive": aName,
}

func cleanWords(s string, first saying) string {
	if plainWord(s) && first != aHost {
		return s
	}
	words := strings.Fields(s)
	certificate := strings.Contains(s, "certificate")
	out := make([]string, 0, len(words))
	// path is where in out a path began whose folder may have a space in
	// its name, so that its next words are more of it; -1 for none.
	path := -1
	// secret is set while the next word is one, and scheme while the word
	// before it may say which kind; named while the next words are the
	// computers a certificate is for.
	secret, scheme, named := false, false, false
	// columns is set once SQLite names some of a table.
	columns := false
	for i, w := range words {
		switch {
		case secret && scheme && schemes[strings.ToLower(w)]:
			scheme = false
			out = append(out, w)
			continue
		case secret:
			// More of it follows a comma or a semicolon.
			secret, scheme = strings.ContainsAny(w[len(w)-1:], ",;"), false
			if len(out) == 0 || out[len(out)-1] != leftOut {
				out = append(out, leftOut)
			}
			continue
		case path >= 0 && strings.ContainsAny(w, `/\`) && !looksLikePath(strings.TrimLeft(w, leading)) && !strings.Contains(w, "://"):
			out = append(out[:path], cleanWord("/"+strings.TrimLeft(w, leading), inText))
			path = pathGoesOn(w, path)
			continue
		}
		at := len(out)
		is := inText
		switch {
		case i == 0 || first == aName:
			is = first
		case named:
			// "valid for nas.example, www.nas.example, not other.example",
			// or "for any names".
			if w != "not" {
				is, named = aHost, strings.HasSuffix(w, ",")
			}
			if w == "any" {
				is = inText
			}
		default:
			is = says(words, i, certificate)
		}
		if columns && is == inText && strings.Count(strings.TrimRight(w, ending), ".") == 1 {
			is = aName
		}
		columns = columns || w == "constraint" || w == "column" || w == "column:" || w == "table:"
		out = append(out, cleanWord(w, is))
		if isPathWord(w) {
			path = pathGoesOn(w, at)
		} else if path >= 0 && strings.ContainsAny(w[len(w)-1:], ending) {
			path = -1
		}
		named = named || certificate && w == "for" && i > 0 && words[i-1] == "valid"
		secret, scheme = secretNext(w, words[i+1:])
	}
	return strings.Join(out, " ")
}

const (
	leading = "([{<,;"
	ending  = ")]}>,;:."
)

// says is what the words before the i-th say of it.
func says(words []string, i int, certificate bool) saying {
	w, before, earlier, next := words[i], words[i-1], "", ""
	if i > 1 {
		earlier = words[i-2]
	}
	if i+1 < len(words) {
		next = words[i+1]
	}
	switch before {
	case "lookup":
		// Go's own words for a name that wasn't found: "dial tcp: lookup
		// nas on 192.168.1.1:53: no such host". Its server may be left out,
		// and "a lookup failed:" is something else.
		if next == "on" || strings.HasSuffix(w, ":") && w != "failed:" && (i == 1 || strings.HasSuffix(earlier, ":")) {
			return aHost
		}
	case "match":
		if certificate && earlier == "to" {
			return aHost
		}
	case "ENOTFOUND", "EAI_AGAIN":
		return aHost // as Node says it
	case "host:":
		// "Could not resolve host: nas", and not "no such host: refused".
		if earlier != "such" {
			return aHost
		}
	case "at", "to", "from", "on", "via", "host", "hostname", "server", "tcp", "tcp4", "tcp6", "udp":
		// "connect to nas port 8989", and not "listen at the port 80".
		if next == "port" && i+2 < len(words) && isDigit(words[i+2][0]) && w != "the" && w != "a" && w != "its" {
			return aHost
		}
		return aPlace
	}
	if strings.HasSuffix(before, "UnknownHostException:") { // Java's
		return aHost
	}
	return inText
}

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
	if strings.ContainsAny(w[len(w)-1:], ending) || path.Ext(base(w)) != "" {
		return -1
	}
	return at
}

// plainWord reports whether s is one word with nothing in it to clean, as
// most values are.
func plainWord(s string) bool {
	if len(s) >= secretLen || len(s) == 17 && cardAt(s, 0) > 0 || len(s) >= 16 && strings.HasPrefix(s, jsonInBase64) {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if isLetter(c) || isDigit(c) || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

// cleanWord is one word cleaned: each of its parts between commas and
// semicolons on its own, up to where a path begins, which may have some.
func cleanWord(w string, is saying) string {
	if plainWord(w) && is != aHost {
		return w
	}
	if strings.Contains(w, "%") {
		w = unescaped(w)
	}
	trimmed := strings.TrimRight(w, ",;.")
	if where, ok := Address(trimmed); ok {
		return where + w[len(trimmed):]
	}
	if strings.Contains(w, "]:") { // an address whose brackets are no punctuation
		w = withoutAddresses(w)
	}
	pre, core, post := aroundWord(w, is)
	if core == "" || strings.HasSuffix(pre, "<") && core[0] == '/' && plainWord(core[1:]) { // the end of something in XML
		return w
	}
	if pre != "" && is < aPlace && is != aName {
		is = aPlace
	}
	core = withoutQuery(core)
	begins := pathIn(core)
	if begins < 0 {
		begins = len(core)
	}
	var b strings.Builder
	b.WriteString(pre)
	for from := 0; from < len(core); {
		end := len(core)
		if i := strings.IndexAny(core[from:], ",;"); i >= 0 && from+i < begins {
			end = from + i
		}
		part, last := cleanPart(core[from:end], is)
		b.WriteString(part)
		if last {
			break
		}
		if strings.Contains(core[from:end], "=") && is == inText {
			is = aValue
		}
		if end < len(core) {
			b.WriteByte(core[end])
		}
		from = end + 1
	}
	b.WriteString(post)
	return b.String()
}

// aroundWord parts w from the punctuation around it. A computer's name may
// be in quotes too.
func aroundWord(w string, is saying) (pre, core, post string) {
	before, after := leading, ending
	if is == aHost {
		before, after = leading+`'"`, ending+`'"`
	}
	core = strings.TrimLeft(w, before)
	pre = w[:len(w)-len(core)]
	core = strings.TrimRight(core, after)
	return pre, core, w[len(pre)+len(core):]
}

// cleanPart is one part of a word cleaned. It is the last when what comes
// after it may be more of a secret.
func cleanPart(p string, is saying) (kept string, last bool) {
	if is != aHost && plainWord(p) {
		return p, false
	}
	if where, ok := Address(p); ok {
		return where, false
	}
	pre, core, post := aroundWord(p, is)
	if core == "" {
		return p, false
	}
	if pre != "" && is < aPlace && is != aName {
		is = aPlace
	}
	if k, v, ok := strings.Cut(core, "="); ok && !strings.Contains(k, "/") {
		if dropped(k) {
			return pre + k + "=" + leftOut, true
		}
		return pre + k + "=" + cleanValue(v, max(is, aValue)) + post, false
	}
	if k, v, ok := strings.Cut(core, ":"); ok && v != "" && plainWord(k) && secretName(k) {
		return pre + k + ":" + leftOut, true
	}
	return pre + cleanValue(core, is) + post, false
}

// cleanValue is one word or value cleaned, with no comma in it but in a
// path.
func cleanValue(v string, is saying) string {
	p := v
	if where, ok := Address(v); ok {
		return where
	}
	if i := strings.Index(v, "://"); i >= 0 {
		if v = v[i+3:]; v == "" {
			return p
		}
		if i = strings.IndexByte(v, '/'); i < 0 || i == len(v)-1 {
			return leftOut
		}
		return cleanName(pathName(v[i:]))
	}
	switch at := pathIn(v); {
	case at > 0:
		before, _ := cleanPart(v[:at], is) // which has no path
		return before + cleanName(pathName(v[at:]))
	case at == 0:
		return cleanName(pathName(v))
	}
	if looksSecret(v) {
		return leftOut
	}
	if somebody(v) {
		return Someone
	}
	if where, ok := computer(v, is); ok {
		return where
	}
	return strings.ReplaceAll(withoutAddresses(v), "%20", " ")
}

// cleanName is a file's name cleaned: of what it may be, it is no
// computer's.
func cleanName(name string) string {
	if looksSecret(name) {
		return leftOut
	}
	return strings.ReplaceAll(withoutAddresses(name), "%20", " ")
}

// unescaped is w with what an address writes as %2F or %3D as it is, so it
// is seen for what it is. A space stays %20, or w would be two words.
func unescaped(w string) string {
	was := w
	for range 3 { // an address within an address is escaped again
		plain, err := url.PathUnescape(strings.ReplaceAll(w, "%20", "%2520"))
		if err != nil || plain == w || !utf8.ValidString(plain) {
			break
		}
		w = strings.ReplaceAll(tidy(plain), " ", "%20")
	}
	if w == was {
		return w
	}
	return withoutSecrets(w)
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
		return len(v) > 1
	}
	return len(v) > 2 && isLetter(v[0]) && v[1] == ':' && (v[2] == '\\' || v[2] == '/')
}

// pathIn is where in v a path begins: at its start, or after punctuation,
// as in "nas:/volume1/films". It is -1 for none.
func pathIn(v string) int {
	if looksLikePath(v) {
		return 0
	}
	for i := 1; i < len(v)-1; i++ {
		if v[i] != '/' && v[i] != '\\' {
			continue
		}
		if i > 1 && v[i-1] == ':' && isLetter(v[i-2]) && (i == 2 || strings.IndexByte(`=,;|>"'`, v[i-3]) >= 0) {
			return i - 2 // a drive's
		}
		if strings.HasSuffix(v[:i], "::") {
			continue // a network's length, as in "2001:db8::/64"
		}
		if (v[i] == '/' || v[i+1] == '\\') && strings.IndexByte(`:=,;|>"'`, v[i-1]) >= 0 {
			return i
		}
	}
	return -1
}

// pathName is what is kept of a path: its last name, or for a share's
// computer alone, as in \\nas, where it is. The folder of somebody's own
// that a system names after them is someone's.
func pathName(p string) string {
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		if host := strings.TrimLeft(p, `/\`); host != "" && !strings.ContainsAny(host, `/\`) {
			return whereNamed(host)
		}
	}
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	folder, name := path.Split(p)
	if homes[strings.ToLower(path.Base(folder))] && path.Ext(name) == "" {
		return Someone
	}
	return base(p)
}

// homes are the folders that hold people's own.
var homes = setOf("users home homes")

// base is the last name of a path of any system's, whichever this one is.
func base(p string) string { return path.Base(strings.ReplaceAll(p, `\`, "/")) }

func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for w := range strings.FieldsSeq(words) {
		set[w] = true
	}
	return set
}

// Clip cuts s to n bytes at most, between characters, and says it did.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len(leftOut)
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + leftOut
}
