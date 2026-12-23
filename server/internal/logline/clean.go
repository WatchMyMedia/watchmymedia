package logline

import (
	"net/netip"
	"path"
	"regexp"
	"slices"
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
// Logging a value of a new kind: add a real one to TestCleanWhatIsLogged.

// dropped reports whether an attribute is left out of a line.
func dropped(key string) bool {
	k := strings.ToLower(key)
	if i := strings.LastIndexByte(k, '.'); i >= 0 {
		k = k[i+1:]
	}
	switch k {
	case "key", "user", "user_name", "username", "name", "email", "person", "owner", "account", "by", "device", "device_name", "passkey", "target",
		"ip", "addr", "address", "addresses", "remote", "client", "host", "hostname", "origin", "url", "uri", "header", "headers":
		return true
	}
	return strings.Contains(k, "auth") || secretName(k)
}

// places are the attributes that are a computer's address or its name and
// nothing else, however it is called.
var places = setOf("server site push_service back_to joined_from")

// secretName reports whether k is what a secret is called, as an attribute,
// a header or a field.
func secretName(k string) bool {
	k = strings.ReplaceAll(strings.ToLower(k), "-", "_")
	for _, w := range []string{"token", "secret", "password", "passwd", "cookie", "authorization", "_key", "apikey"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

var (
	quoted = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	// field is a JSON object's, whole or inside a quoted text.
	field = regexp.MustCompile(`\\*"([\w.-]+)\\*"\s*:\s*(\\*"[^"\\]*\\*"|[^\s,}\]]+)`)
	// issuedTo is a certificate's name where an error quotes it: often its
	// computer's or its owner's.
	issuedTo = regexp.MustCompile(`“[^”]*”( certificate)|(certificate )"[^"]*"`)
)

// Clean takes addresses, computers' names, e-mail addresses, query strings,
// tokens and folder paths out of text.
func Clean(s string) string { return clean(s, inText) }

// clean is Clean for text whose first word is said to be something.
func clean(s string, is saying) string {
	if plainWord(s) && is != aHost {
		return s
	}
	if strings.Contains(s, `":`) {
		s = field.ReplaceAllStringFunc(s, func(f string) string {
			if name := field.FindStringSubmatch(f)[1]; dropped(name) {
				return `"` + name + `":"…"`
			}
			return f
		})
	}
	if strings.Contains(s, "x509") {
		s = issuedTo.ReplaceAllString(s, "$2“…”$1")
	}
	if strings.ContainsAny(s, `'"`) {
		s = quoted.ReplaceAllStringFunc(s, func(q string) string {
			inner := q[1 : len(q)-1]
			if looksLikePath(inner) {
				return q[:1] + pathName(withoutQuery(inner)) + q[len(q)-1:]
			}
			return q[:1] + cleanWords(inner, aValue) + q[len(q)-1:]
		})
	}
	return cleanWords(s, is)
}

// saying is what the words before one say of it.
type saying int

const (
	inText saying = iota
	// aValue is a value on its own: quoted, or after "=".
	aValue
	// aPlace follows a word such as "at" or "to", or is in brackets.
	aPlace
	// aHost is where only a computer's name goes, as in a failed lookup.
	aHost
)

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
	for i, w := range words {
		switch {
		case secret && scheme && schemes[strings.ToLower(w)]:
			scheme = false
			out = append(out, w)
			continue
		case secret:
			// More of it follows a comma or a semicolon.
			secret, scheme = strings.ContainsAny(w[len(w)-1:], ",;"), false
			if len(out) == 0 || out[len(out)-1] != "…" {
				out = append(out, "…")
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
		case i == 0:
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
	before := words[i-1]
	switch before {
	case "lookup":
		// Go's own words for a name that wasn't found: "dial tcp: lookup
		// nas on 192.168.1.1:53: no such host". Its server may be left out,
		// and "a lookup failed:" is something else.
		if i+1 < len(words) && words[i+1] == "on" || strings.HasSuffix(words[i], ":") && words[i] != "failed:" && (i == 1 || strings.HasSuffix(words[i-2], ":")) {
			return aHost
		}
	case "match":
		if certificate && i > 1 && words[i-2] == "to" {
			return aHost
		}
	case "at", "to", "from", "on", "via", "host", "server", "tcp", "tcp4", "tcp6", "udp":
		return aPlace
	}
	return inText
}

// schemes are how an Authorization header says what kind of secret follows.
var schemes = map[string]bool{"basic": true, "bearer": true, "digest": true, "negotiate": true, "token": true, "mediabrowser": true, "emby": true}

// secretNext reports whether what follows w is a secret, as after
// "X-Plex-Token:" or "Bearer", and whether its kind may come before it.
func secretNext(w string, rest []string) (secret, scheme bool) {
	if len(rest) == 0 {
		return false, false
	}
	if len(w) >= 6 && strings.EqualFold(w[len(w)-6:], "bearer") {
		return true, false
	}
	name, colon := strings.CutSuffix(strings.TrimLeft(w, leading), ":")
	if !colon || !secretName(name) {
		return false, false
	}
	// A header has a dash or a capital. Otherwise it may be a sentence, as
	// in "could not read the token: unexpected end".
	header := strings.Contains(name, "-") || name[0] >= 'A' && name[0] <= 'Z'
	return header || strings.Trim(strings.TrimRight(rest[0], ending), "abcdefghijklmnopqrstuvwxyz") != "", true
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
	if len(s) >= secretLen {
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

func cleanWord(w string, is saying) string {
	if is != aHost && plainWord(w) {
		return w
	}
	if strings.Contains(w, "]:") { // an address whose brackets are no punctuation
		w = withoutAddresses(w)
	}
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
	if lead > 0 && is < aPlace {
		is = aPlace
	}
	if k, v, ok := strings.Cut(core, "="); ok && !strings.Contains(k, "/") {
		if dropped(k) {
			return pre + k + "=…" + post
		}
		return pre + k + "=" + cleanValue(v, aValue) + post
	}
	if k, v, ok := strings.Cut(core, ":"); ok && v != "" && plainWord(k) && secretName(k) {
		return pre + k + ":…" + post
	}
	return pre + cleanValue(core, is) + post
}

// cleanValue is one word or value cleaned.
func cleanValue(v string, is saying) string {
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
	if at := pathIn(v); at > 0 {
		return cleanWord(v[:at], is) + cleanName(pathName(v[at:]))
	} else if at == 0 {
		return cleanName(pathName(v))
	}
	if i := strings.IndexAny(v, ",;"); i > 0 && i < len(v)-1 {
		return cleanWord(v[:i], is) + v[i:i+1] + cleanWord(v[i+1:], is)
	}
	if looksSecret(v) {
		return "…"
	}
	if somebody(v) {
		return Someone
	}
	if where, ok := computer(v, is); ok {
		return where
	}
	return withoutAddresses(v)
}

// cleanName is a file's name cleaned: of what it may be, it is no
// computer's.
func cleanName(name string) string {
	if looksSecret(name) {
		return "…"
	}
	return withoutAddresses(name)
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
	return len(v) > 2 && v[1] == ':' && (v[2] == '\\' || v[2] == '/')
}

// pathIn is where in v a path begins: at its start, or after punctuation,
// as in "nas:/volume1/films". It is -1 for none.
func pathIn(v string) int {
	if looksLikePath(v) {
		return 0
	}
	for i := 1; i < len(v)-1; i++ {
		if strings.HasSuffix(v[:i], "::") {
			continue // a network's length, as in "2001:db8::/64"
		}
		if (v[i] == '/' || v[i] == '\\' && v[i+1] == '\\') && strings.IndexByte(`:=,;|>"`, v[i-1]) >= 0 {
			return i
		}
	}
	return -1
}

// pathName is what is kept of a path: its last name, or for a share's
// computer alone, as in \\nas, where it is.
func pathName(p string) string {
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		if host := strings.TrimLeft(p, `/\`); host != "" && !strings.ContainsAny(host, `/\`) {
			return whereNamed(host)
		}
	}
	return base(p)
}

// base is the last name of a path of any system's, whichever this one is.
func base(p string) string { return path.Base(strings.ReplaceAll(p, `\`, "/")) }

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
			case isLetter(c):
				letters++
			case isDigit(c):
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

// somebody reports whether v is an e-mail address, or an account's name at
// a computer.
func somebody(v string) bool {
	who, at, ok := cutLast(v, '@')
	if !ok || who == "" || at == "" || strings.Contains(who, "/") {
		return false
	}
	if i := strings.IndexAny(at, ":/"); i > 0 {
		at = at[:i]
	}
	if _, err := netip.ParseAddr(at); err == nil {
		return true
	}
	return isHostName(at) && isLetter(at[0]) && (len(at) < 2 || at[0] != 'v' || !isDigit(at[1])) // a module's version
}

func cutLast(s string, sep byte) (before, after string, ok bool) {
	if i := strings.LastIndexByte(s, sep); i >= 0 {
		return s[:i], s[i+1:], true
	}
	return s, "", false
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
	if a, err := netip.ParseAddr(unbracketed(v)); err == nil && plainWord(a.Zone()) { // a zone may be anything
		return whereIs(a), true
	}
	name, _ := cutPort(strings.ToLower(v))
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

func unbracketed(v string) string {
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		return v[1 : len(v)-1]
	}
	return v
}

func whereIs(a netip.Addr) string {
	a = a.Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
		return "at home"
	}
	return "away"
}

// cutPort is a name and its port, "" for none.
func cutPort(v string) (name, port string) {
	if name, port, ok := cutLast(v, ':'); ok && port != "" && strings.Trim(port, "0123456789") == "" {
		return name, port
	}
	return v, ""
}

// computer words the name of a computer, which its owner chose and which
// may be their own. One on the internet has dots and one at home has none.
// How little it takes to look like a name goes by what is said before it:
// "the.last.of.us" may well be a folder.
func computer(v string, is saying) (where string, ok bool) {
	name, port := cutPort(v)
	path := ""
	if port != "" || is == aPlace {
		name, path, _ = strings.Cut(name, "/")
	}
	if !isHostName(name) {
		return "", false
	}
	last := name[strings.LastIndexByte(name, '.')+1:]
	dotted := len(last) < len(name)
	ends := len(last) > 1 && strings.IndexFunc(last, func(r rune) bool { return r > 'z' || !isLetter(byte(r)) }) < 0 && !fileEnds[strings.ToLower(last)] //nolint:gosec // within a byte once compared
	switch {
	case is == aHost:
	case dotted && ends && (port != "" || is == aPlace):
	case dotted && ends && name == strings.ToLower(name) && (len(last) == 2 || netEnds[last]):
	case !dotted && is != inText && len(port) >= 3 && len(port) <= 5 && len(name) > 1 && isLetter(name[0]):
	default:
		return "", false
	}
	if where = whereNamed(name); path != "" {
		where += "/" + base(path)
	}
	return where, true
}

func isHostName(v string) bool {
	letters := false
	for i := range len(v) {
		c := v[i]
		letters = letters || isLetter(c)
		if !isLetter(c) && !isDigit(c) && c != '.' && c != '-' && c != '_' && c != '*' {
			return false
		}
	}
	return letters && v[0] != '.' && v[0] != '-'
}

func whereNamed(host string) string {
	if where, ok := Address(host); ok {
		return where
	}
	if name, _ := cutPort(host); strings.Contains(name, ".") {
		return "away"
	}
	return "at home"
}

// netEnds are what names on the internet end in, besides every two letters
// (a country's), and fileEnds what files and settings do.
var (
	netEnds = setOf(`com net org edu gov int info biz pro xyz app dev cloud online site web link live media stream video tv
		home house family zone network digital systems tech space world life email host direct plus club design studio
		arpa example test invalid localhost`)
	fileEnds = setOf(`go js mjs ts tsx jsx css html htm json xml yaml yml toml ini conf cfg log txt md srt vtt ass ssa sub idx sup
		mkv avi mov webm mpg mpeg vob iso wmv flv mka aac flac wav opus ogg jpg jpeg png webp gif bmp svg ico nfo db wal shm sqlite
		zip gz tar tgz xz rar exe dll so dylib dmg pkg msi sh bat ps py rb rs pl cc cpp hh java kt swift plist part tmp bak
		pem crt cer pid sock lock id ms`)
)

func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for w := range strings.FieldsSeq(words) {
		set[w] = true
	}
	return set
}

// withoutAddresses words each IP address in v, wherever in it one is and
// whatever is around it: its port or prefix goes with it.
func withoutAddresses(v string) string {
	if !strings.ContainsAny(v, ".:") {
		return v
	}
	var b strings.Builder
	from := 0
	for i := 0; i < len(v); {
		n, where := addressAt(v, i)
		if n == 0 {
			i++
			continue
		}
		b.WriteString(v[from:i])
		b.WriteString(where)
		i += n
		from = i
	}
	if from == 0 {
		return v
	}
	b.WriteString(v[from:])
	return b.String()
}

// addressAt is how long the address that begins at i in v is, with its port
// or prefix, and where it is; 0 for none.
func addressAt(v string, i int) (n int, where string) {
	if i > 0 && (isLetter(v[i-1]) || isDigit(v[i-1]) || v[i-1] == '.' || v[i-1] == ':') {
		return 0, ""
	}
	bracket := v[i] == '['
	start := i
	if bracket {
		start++
	}
	end, colons, dots := start, 0, 0
	for ; end < len(v); end++ {
		switch c := v[end]; {
		case c == ':':
			colons++
		case c == '.':
			dots++
		case isDigit(c), c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			goto ran
		}
	}
ran:
	if colons < 2 && dots < 3 {
		return 0, ""
	}
	text := strings.TrimRight(v[start:end], ".")
	if colons < 2 { // four numbers, and a port perhaps
		text, _, _ = strings.Cut(text, ":")
	}
	a, err := netip.ParseAddr(text)
	if err != nil {
		// The colon of a sentence, as in "[2001:db8::7]: refused".
		text = strings.TrimSuffix(text, ":")
		if a, err = netip.ParseAddr(text); err != nil {
			return 0, ""
		}
	}
	end = start + len(text)
	if end < len(v) && v[end] == '%' { // the network it is on
		for end++; end < len(v) && (isLetter(v[end]) || isDigit(v[end])); end++ {
		}
	}
	if bracket {
		if end >= len(v) || v[end] != ']' {
			return 0, ""
		}
		end++
	}
	if end < len(v) && isLetter(v[end]) {
		return 0, ""
	}
	if end < len(v) && (v[end] == ':' || v[end] == '/') {
		tail := end + 1
		for tail < len(v) && isDigit(v[tail]) {
			tail++
		}
		if tail > end+1 && (tail == len(v) || !isLetter(v[tail])) {
			end = tail
		}
	}
	return end - i, whereIs(a)
}

// Someone is what stands in a line for a person's name.
const Someone = "someone"

// Names are the names Replace looks for, the longest first, so that "Jo
// Ann" isn't found as "Jo".
type Names []string

// NamesOf makes Names of names. One of a single letter is left out.
func NamesOf(names []string) Names {
	of := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return utf8.RuneCountInString(n) < 2 })
	slices.SortFunc(of, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(of)
}

// Nameless is l's text without names, the people's the server knows: a
// value it logged may hold one, as a file's name or another server's reply
// can. The message itself and what its values are called are the server's
// own words and stay, so an account called "play" or "admin" doesn't blank
// half the log, or show in what is missing.
func (l *Line) Nameless(names Names) string {
	from := 0
	if strings.HasPrefix(l.Text, l.Msg) {
		from = len(l.Msg)
	}
	rest := Unnamed(l.Text[from:], names)
	if len(l.attrs) == 0 || rest == l.Text[from:] {
		return l.Text[:from] + rest
	}
	var b strings.Builder
	b.Grow(len(l.Text) + 32)
	b.WriteString(l.Msg)
	for _, a := range l.attrs {
		if !serversKey(a.key) {
			a.key = Unnamed(a.key, names)
		}
		attr{a.key, Unnamed(a.value, names)}.write(&b)
	}
	return Clip(b.String(), maxText)
}

// serversKey reports whether a value is called as the server's code calls
// them, in small letters, and not by something it was given.
func serversKey(key string) bool {
	return strings.IndexFunc(key, func(r rune) bool { return r != '_' && r != '.' && (r < 'a' || r > 'z') && (r < '0' || r > '9') }) < 0
}

// Unnamed is s with someone in place of each of names.
func Unnamed(s string, names Names) string {
	return Replace(s, names, func(string) string { return Someone })
}

// Replace puts what with says in place of each of names in s, whole words
// only and whatever their case. s is gone through once, so what stands in
// for a name isn't looked in for another.
func Replace(s string, names Names, with func(name string) string) string {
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
				b.WriteString(with(n))
				before, _ = utf8.DecodeLastRuneInString(s[i : i+len(n)])
				i += len(n)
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
func nameAt(s string, names Names) (string, bool) {
	for _, n := range names {
		if len(n) > len(s) || !strings.EqualFold(s[:len(n)], n) {
			continue
		}
		if after, _ := utf8.DecodeRuneInString(s[len(n):]); len(n) == len(s) || !isWordRune(after) {
			return n, true
		}
	}
	return "", false
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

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
