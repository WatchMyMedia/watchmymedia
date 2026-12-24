package logline

import (
	"regexp"
	"strings"
)

// A secret is known by what it is called, however a text has it: a value of
// its own, a field of a JSON object at any depth, quoted again or not, a Go
// map, header or struct as it is printed, a header, or an attribute of a
// line; and one that isn't called anything by what it is made like.

// dropped reports whether an attribute, or a field, is left out of a line.
func dropped(key string) bool {
	k := strings.ToLower(key[strings.LastIndexByte(key, '.')+1:])
	switch k {
	case "key", "user", "user_name", "username", "name", "email", "person", "owner", "account", "by", "device", "device_name", "passkey", "target",
		"ip", "addr", "address", "addresses", "remote", "client", "host", "hostname", "origin", "url", "uri", "header", "headers",
		"service": // what the server is announced as on the local network
		return true
	}
	return strings.Contains(k, "auth") || secretName(key)
}

// secretName reports whether k is what a secret is called, as an attribute,
// a header or a field, however it is put: apiKey, api-key, API_KEY, "api
// key".
func secretName(k string) bool {
	if len(k) < 2 {
		return false
	}
	if len(k) > maxName {
		k = k[len(k)-maxName:]
	}
	if k = snake(k); aboutSecret.MatchString(k) {
		return false
	}
	if secretWords.MatchString(k) {
		return true
	}
	for _, w := range []string{"token", "secret", "password", "passwd", "passphrase", "passcode", "cookie", "authorization", "credential", "apikey", "accesskey", "privatekey"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// aboutSecret is what says something of a secret and is none: where it is
// kept, or which one it is.
var aboutSecret = regexp.MustCompile(`_(file|fd|stdin|id|ids|name)$`)

// secretWords are what a secret is called as a word of its name.
var secretWords = regexp.MustCompile(`_keys?(_|$)|(^|_)(auth|oauth|pwd|pw|pass|pin|otp|jwt|bearer|signature|sig)(_|$)`)

// maxName is the most of a field's name that is read, in bytes.
const maxName = 64

// snake is k in small letters, with one _ between its words.
func snake(k string) string {
	var b strings.Builder
	b.Grow(len(k) + 8)
	for i := range len(k) {
		c := k[i]
		switch {
		case c == '-', c == ' ', c == '.':
			c = '_'
		case c >= 'A' && c <= 'Z':
			if i > 0 && (k[i-1] >= 'a' && k[i-1] <= 'z' || isDigit(k[i-1])) {
				b.WriteByte('_')
			}
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

var (
	// nameField is a field that says what the one called value beside it is, as
	// in {"name":"apiKey","value":"…"}.
	nameField = regexp.MustCompile(`(?i)\\*"(?:name|key|field|header|label|id)\\*"\s*:\s*\\*"([^"\\]*)\\*"`)
	// printedBytes are the bytes of a text as Go prints them, in numbers.
	printedBytes = regexp.MustCompile(`\[(?:\d{1,3} ){7,}\d{0,3}(?:\]|$)`)
)

// withoutSecrets is s without the values that go by a secret's name. s is
// gone through once: what a secret takes up isn't looked at again.
func withoutSecrets(s string) string {
	if strings.Contains(s, "[") {
		s = printedBytes.ReplaceAllStringFunc(s, func(list string) string {
			if isText(list) {
				return "[" + leftOut + "]"
			}
			return list
		})
	}
	if !strings.ContainsAny(s, ":=>") {
		return s
	}
	pairs := false // a value beside a secret's name is one
	if strings.Contains(s, `value`) || strings.Contains(s, `Value`) {
		for _, m := range nameField.FindAllStringSubmatch(s, -1) {
			pairs = pairs || secretName(m[1])
		}
	}
	var b strings.Builder
	from, depth := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '{':
			depth++
			continue
		case ']', '}':
			depth = max(depth-1, 0)
			continue
		case ':', '=', '>':
		default:
			continue
		}
		name, starts, inQuotes := nameBefore(s, from, i)
		if name == "" {
			continue
		}
		end := i + 1
		switch {
		case s[i] == '>': // <token>…</token>
			if starts == 0 || s[starts-1] != '<' || !secretName(name) {
				continue
			}
			if n := strings.IndexByte(s[end:], '<'); n >= 0 {
				end += n
			} else {
				end = len(s)
			}
			b.WriteString(s[from:i+1] + leftOut)
		case inQuotes:
			if !dropped(name) && (!pairs || !strings.EqualFold(name, "value")) {
				continue
			}
			end = valueEnd(s, end, 0)
			b.WriteString(s[from:starts] + `"` + name + `"` + s[i:i+1] + `"` + leftOut + `"`)
		default:
			// A name alone, with its value right after it or a list, a map
			// or a quoted text: "the token: unexpected end" has none.
			at := end
			for at < len(s) && s[at] == ' ' {
				at++
			}
			if at >= len(s) || at > end && strings.IndexByte(`["'{`, s[at]) < 0 || s[i] == '=' && strings.IndexByte(`["'{\`, s[at]) < 0 || strings.HasPrefix(s[at:], "//") {
				continue
			}
			if s[i] == '=' && !dropped(name) || s[i] == ':' && !secretName(name) {
				continue
			}
			end = valueEnd(s, end, depth)
			b.WriteString(s[from:i+1] + leftOut)
		}
		from, i = end, end-1
	}
	if from == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}

// nameBefore is the name that ends at i in s, where it starts, with its
// quotes, and whether it has some. It is looked for no further back than
// from, nor than a name is long.
func nameBefore(s string, from, i int) (name string, starts int, inQuotes bool) {
	from = max(from, i-maxName)
	end := i
	for end > from && s[end-1] == ' ' {
		end--
	}
	if end > from && (s[end-1] == '"' || s[end-1] == '\'') {
		q := s[end-1]
		end--
		opens := strings.LastIndexByte(s[from:end], q)
		if opens < 0 {
			return "", 0, false
		}
		opens += from
		if name = strings.Trim(s[opens+1:end], `\ `); strings.ContainsAny(name, "/?=&:,") {
			return "", 0, false // a text, as an address is
		}
		for opens > from && s[opens-1] == '\\' {
			opens--
		}
		return name, opens, true
	}
	if end != i {
		return "", 0, false
	}
	starts = end
	for starts > from && (isLetter(s[starts-1]) || isDigit(s[starts-1]) || strings.IndexByte("_-.", s[starts-1]) >= 0) {
		starts--
	}
	return s[starts:end], starts, false
}

// valueEnd is where the value that begins at i in s ends: a quoted text, or
// a word, a list or a map with all in it, one right after another, as in
// []string{"a"}. In what Go printed of a map or a struct (depth is how deep in
// one) the words up to the next name are the value's too.
func valueEnd(s string, i, depth int) int {
	for i < len(s) && s[i] == ' ' {
		i++
	}
	slashes := i
	for i < len(s) && s[i] == '\\' {
		i++
	}
	slashes = i - slashes
	if i < len(s) && (s[i] == '"' || s[i] == '\'') {
		return quoteEnd(s, i+1, s[i], slashes)
	}
	if i < len(s) && s[i] == '&' { // a pointer's struct
		i++
	}
	ends := " ,}])&\"'"
	if depth > 0 {
		ends = " }])" // Go quotes nothing in one
	}
	i = pieceEnd(s, i, ends)
	for depth > 0 && i < len(s) && s[i] == ' ' {
		was := i
		for i < len(s) && s[i] == ' ' {
			i++
		}
		next := i
		if i = pieceEnd(s, i, ends); i == next || strings.IndexByte(s[next:i], ':') > 0 {
			return was
		}
	}
	return i
}

// pieceEnd is where a run of words and of lists and maps with all in them
// ends, at one of ends.
func pieceEnd(s string, i int, ends string) int {
	for i < len(s) && strings.IndexByte(ends, s[i]) < 0 {
		if s[i] != '[' && s[i] != '{' {
			if i++; strings.HasPrefix(s[i:], " {}") && strings.HasSuffix(s[:i], "interface") {
				i += len(" {}")
			}
			continue
		}
		for open := 0; i < len(s); i++ {
			if s[i] == '"' {
				if n := quoteEnd(s, i+1, '"', backslashes(s, i)); n < len(s) {
					i = n - 1
				}
			} else if s[i] == '[' || s[i] == '{' {
				open++
			} else if s[i] == ']' || s[i] == '}' {
				if open--; open == 0 {
					i++
					break
				}
			}
		}
	}
	return i
}

// quoteEnd is where the text in quotes that began before i ends, after the
// quote that closes it: one with as many backslashes before it as the one
// that opened it.
func quoteEnd(s string, i int, q byte, slashes int) int {
	for ; i < len(s); i++ {
		if s[i] != q {
			continue
		}
		if n := backslashes(s, i); n == slashes || slashes == 0 && n%2 == 0 || n < slashes {
			return i + 1
		}
	}
	return i
}

// backslashes is how many there are right before i in s, of the few that
// matter.
func backslashes(s string, i int) int {
	n := 0
	for n < 16 && i-n > 0 && s[i-n-1] == '\\' {
		n++
	}
	return n
}

// isText reports whether a list of numbers is a text's bytes.
func isText(list string) bool {
	for n := range strings.FieldsSeq(strings.Trim(list, "[]")) {
		if len(n) == 3 && (n[0] != '1' || n > "126") || len(n) == 2 && n < "32" && n != "10" && n != "13" || len(n) == 1 && n != "9" {
			return false
		}
	}
	return true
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

// secretLen is how long a word of letters and digits is before it is taken
// for a token. The server's own IDs, which lines do keep, have 32 at most;
// a sign-in's token has 43.
const secretLen = 40

// jsonInBase64 is how a JSON object begins in base64.
const jsonInBase64 = "eyJ"

// looksSecret reports whether v, or a part of it between dots as in a
// signed token, is made like a token: long, letters and digits mixed, and
// with fewer dashes than a file's name has. A JSON object in base64, as a
// signed token's parts are, is one too.
func looksSecret(v string) bool {
	if len(v) >= 16 && strings.HasPrefix(v, jsonInBase64) {
		return true
	}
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
