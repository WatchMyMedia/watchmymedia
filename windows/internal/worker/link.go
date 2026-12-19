package worker

import (
	"net/url"
	"regexp"
	"strings"
)

// LinkScheme is where the approval page sends the browser once an admin
// approved this PC there (approved) or chose Not now (closed), as for the
// Mac app. The installer registers it, so the browser hands it to
// WatchMyMedia, which brings setup forward to show what came of it,
// instead of Windows offering to find an app for it.
const LinkScheme = "watchmymedia-worker"

// LinkFlag is the flag the registered command passes the address with.
const LinkFlag = "link"

var linkValue = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ParseLink returns which of the page's addresses raw is. Anything else,
// which any page can send a browser to, is refused before the app acts on
// it. The page may add the request it answered and a grant; they are
// checked for shape only, and nothing reads them yet.
func ParseLink(raw string) (string, bool) {
	if len(raw) > 1024 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, LinkScheme) || u.Opaque != "" || u.User != nil ||
		u.Port() != "" || (u.Path != "" && u.Path != "/") || u.Fragment != "" {
		return "", false
	}
	kind := strings.ToLower(u.Hostname())
	if kind != "approved" && kind != "closed" {
		return "", false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", false
	}
	for k, v := range q {
		if (k != "request" && k != "grant") || len(v) != 1 || !linkValue.MatchString(v[0]) {
			return "", false
		}
	}
	return kind, true
}

// LinkOnly reports whether a launch with a link passed nothing else: the
// registered command passes only the address, so anything more came from
// an address made to pass flags of its own.
func LinkOnly(flags []string, args int) bool {
	return len(flags) == 1 && flags[0] == LinkFlag && args == 0
}
