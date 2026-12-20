package worker

import (
	"strings"
	"testing"
)

const (
	testRequest = "0123456789abcdef"
	testGrant   = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdE"
)

func TestOnlyTheApprovalPagesAddressesAreTaken(t *testing.T) {
	grant := "watchmymedia-worker://approved?request=" + testRequest + "&grant=" + testGrant
	for raw, want := range map[string]Link{
		"watchmymedia-worker://approved":  {Kind: "approved"},
		"watchmymedia-worker://closed":    {Kind: "closed"},
		"watchmymedia-worker://approved/": {Kind: "approved"},
		"WatchMyMedia-Worker://Approved":  {Kind: "approved"},
		grant:                             {Kind: "approved", Grant: &Grant{Request: testRequest, Grant: testGrant}},
		"watchmymedia-worker://approved/?grant=" + testGrant + "&request=" + testRequest: {Kind: "approved", Grant: &Grant{Request: testRequest, Grant: testGrant}},
	} {
		got, ok := ParseLink(raw)
		if !ok || got.Kind != want.Kind || (got.Grant == nil) != (want.Grant == nil) || got.Grant != nil && *got.Grant != *want.Grant {
			t.Errorf("%q: %+v %v, want %+v", raw, got, ok, want)
		}
	}
	if len(testGrant) != 43 {
		t.Fatalf("the test's grant is %d characters", len(testGrant))
	}
	for _, raw := range []string{
		"",
		"https://approved",
		"watchmymedia-worker:approved",
		"watchmymedia-worker://elsewhere",
		"watchmymedia-worker://approved/../x",
		"watchmymedia-worker://user@approved",
		"watchmymedia-worker://approved:1",
		"watchmymedia-worker://approved#x",
		"watchmymedia-worker://approved?next=https://example.com",
		// A grant needs its request, in their own forms, each once.
		"watchmymedia-worker://approved?grant=" + testGrant,
		"watchmymedia-worker://approved?request=" + testRequest,
		"watchmymedia-worker://closed?request=" + testRequest + "&grant=" + testGrant,
		grant + "&grant=" + testGrant,
		grant + "&next=x",
		strings.Replace(grant, testRequest, strings.ToUpper(testRequest), 1),
		strings.Replace(grant, testRequest, testRequest+"0", 1),
		strings.Replace(grant, testGrant, testGrant[:42], 1),
		strings.Replace(grant, testGrant, testGrant+"A", 1),
		strings.Replace(grant, testGrant, testGrant[:42]+"=", 1),
		strings.Replace(grant, testGrant, testGrant[:42]+"%2B", 1),
		// Hostile characters, as a page could put on the command line.
		grant + "%20-service%20worker-remove",
		grant + `"`,
		strings.Replace(grant, testGrant, testGrant[:40]+`"&x`, 1),
		"watchmymedia-worker://approved?request=" + testRequest + "%00&grant=" + testGrant,
		"watchmymedia-worker://approved\n",
		"watchmymedia-worker://appröved",
		"watchmymedia-worker://approved?grant=" + strings.Repeat("A", MaxLink),
		"watchmymedia-worker://approved/" + strings.Repeat("/", MaxLink),
	} {
		if got, ok := ParseLink(raw); ok {
			t.Errorf("%q was taken as %+v", raw, got)
		}
	}
}

func TestALinkLaunchTakesNothingElse(t *testing.T) {
	if !LinkOnly([]string{LinkFlag}, 0) {
		t.Error("the registered command was refused")
	}
	for _, c := range []struct {
		flags []string
		args  int
	}{{[]string{LinkFlag, "service"}, 0}, {[]string{"service", LinkFlag}, 0}, {[]string{LinkFlag}, 1}, {nil, 0}} {
		if LinkOnly(c.flags, c.args) {
			t.Errorf("%v with %d arguments was taken", c.flags, c.args)
		}
	}
}

// A link longer than MaxLink is refused for its length alone: padded with
// the empty pairs a query may have, the same link is taken up to it.
func TestALinkLongerThanMaxLinkIsRefused(t *testing.T) {
	g := "watchmymedia-worker://approved?request=" + testRequest + "&grant=" + testGrant
	most := g + strings.Repeat("&", MaxLink-len(g))
	if l, ok := ParseLink(most); !ok || l.Grant == nil || l.Grant.Request != testRequest {
		t.Fatalf("a link of %d characters wasn't taken: %+v", len(most), l)
	}
	if l, ok := ParseLink(most + "&"); ok {
		t.Errorf("took a link of %d characters: %+v", len(most)+1, l)
	}
}
