package playlog

import (
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"
)

// What a play's lines keep of what the server logged. Addresses become
// "at home" or "away", query strings (which carry media tokens) are cut,
// paths are cut to file names, and attributes named like a secret or a
// person are left out, so the lines can be shown to admins and sent to a
// model as they are.

// dropped reports whether an attribute is left out of a play's lines.
func dropped(key string) bool {
	k := strings.ToLower(key)
	if i := strings.LastIndexByte(k, '.'); i >= 0 {
		k = k[i+1:]
	}
	switch k {
	case "key", "user", "user_name", "username", "name", "email", "ip", "addr", "remote", "client", "host", "url", "uri", "header", "headers", "args":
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

// cleanText takes addresses, query strings and folder paths out of text.
func cleanText(s string) string {
	s = quoted.ReplaceAllStringFunc(s, func(q string) string {
		inner := q[1 : len(q)-1]
		if looksLikePath(inner) {
			return q[:1] + base(inner) + q[len(q)-1:]
		}
		return q[:1] + cleanWords(inner) + q[len(q)-1:]
	})
	return cleanWords(s)
}

func cleanWords(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = cleanWord(w)
	}
	return strings.Join(words, " ")
}

func cleanWord(w string) string {
	if where, ok := address(strings.TrimRight(w, ",;.")); ok {
		return where + w[len(strings.TrimRight(w, ",;.")):]
	}
	// Punctuation around a word stays around it.
	lead := len(w) - len(strings.TrimLeft(w, "([{<,;"))
	trail := len(w) - len(strings.TrimRight(w, ")]}>,;:."))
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
	if where, ok := address(v); ok {
		return where
	}
	if i := strings.IndexByte(v, '?'); i >= 0 && (strings.Contains(v[:i], "/") || strings.Contains(v[i:], "=")) {
		v = v[:i]
	}
	if strings.Contains(v, "://") {
		v = v[strings.Index(v, "://")+3:]
		if i := strings.IndexByte(v, '/'); i >= 0 {
			v = v[i:]
		} else {
			return "…"
		}
	}
	if looksLikePath(v) {
		return base(v)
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

// address words an address as at home or away.
func address(v string) (string, bool) {
	t := strings.Trim(v, "[]")
	if ap, err := netip.ParseAddrPort(v); err == nil {
		return where(ap.Addr()), true
	}
	if a, err := netip.ParseAddr(t); err == nil {
		return where(a), true
	}
	return "", false
}

func where(a netip.Addr) string {
	a = a.Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() {
		return "at home"
	}
	return "away"
}
