package worker

import (
	"net/url"
	"regexp"
	"strings"
)

// LinkScheme is where the approval page sends the browser once an admin
// approved this PC there (approved) or chose Not now (closed), as for the
// Mac app. The installer registers it, so the browser hands it to
// WatchMyMedia, which brings setup forward and finishes the approval,
// instead of Windows offering to find an app for it.
const LinkScheme = "watchmymedia-worker"

// LinkFlag is the flag the registered command passes the address with.
const LinkFlag = "link"

// MaxLink is the longest address taken: the page's are far shorter.
const MaxLink = 1024

// Link is one of the approval page's addresses.
type Link struct {
	Kind string // approved or closed
	// Grant is what the page was given to finish the approval it made for
	// this PC's request; none from an older page, which approved it itself.
	Grant *Grant
}

// Grant is what POST /api/control/redeem takes: the request the page
// approved and the grant it was given for it. The program signs it with
// that request's key, so it finishes nothing on another machine.
type Grant struct {
	Request string `json:"request"`
	Grant   string `json:"grant"`
}

var (
	// A request's id is 16 hexadecimal digits; a grant 32 random bytes in
	// unpadded base64url, 43 characters.
	requestID  = regexp.MustCompile(`^[0-9a-f]{16}$`)
	grantValue = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

// Valid: both have the server's own forms, and nothing else.
func (g Grant) Valid() bool {
	return requestID.MatchString(g.Request) && grantValue.MatchString(g.Grant)
}

// ParseLink reads one of the page's addresses. Anything else, which any
// page can send a browser to, is refused before the app acts on it: only
// approved and closed, with no user, port, path or fragment, and with
// approved, either nothing or exactly a request and its grant, each once
// and in its own form.
func ParseLink(raw string) (Link, bool) {
	if len(raw) > MaxLink {
		return Link{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, LinkScheme) || u.Opaque != "" || u.User != nil ||
		u.Port() != "" || (u.Path != "" && u.Path != "/") || u.Fragment != "" || u.RawFragment != "" {
		return Link{}, false
	}
	l := Link{Kind: strings.ToLower(u.Hostname())}
	if l.Kind != "approved" && l.Kind != "closed" {
		return Link{}, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Link{}, false
	}
	if len(q) == 0 {
		return l, true
	}
	g := Grant{Request: one(q, "request"), Grant: one(q, "grant")}
	if l.Kind != "approved" || len(q) != 2 || !g.Valid() {
		return Link{}, false
	}
	l.Grant = &g
	return l, true
}

// one is the query's only value for key, or "" for none or several.
func one(q url.Values, key string) string {
	if v := q[key]; len(v) == 1 {
		return v[0]
	}
	return ""
}

// LinkOnly reports whether a launch with a link passed nothing else: the
// registered command passes only the address, so anything more came from
// an address made to pass flags of its own.
func LinkOnly(flags []string, args int) bool {
	return len(flags) == 1 && flags[0] == LinkFlag && args == 0
}
