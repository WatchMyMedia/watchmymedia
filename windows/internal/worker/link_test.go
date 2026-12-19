package worker

import "testing"

func TestOnlyTheApprovalPagesAddressesBringSetupForward(t *testing.T) {
	for raw, want := range map[string]string{
		"watchmymedia-worker://approved":                          "approved",
		"watchmymedia-worker://closed":                            "closed",
		"watchmymedia-worker://approved/":                         "approved",
		"WatchMyMedia-Worker://Approved":                          "approved",
		"watchmymedia-worker://approved?request=ab12&grant=Zx-_9": "approved",
	} {
		if got, ok := ParseLink(raw); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", raw, got, ok, want)
		}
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
		"watchmymedia-worker://approved?grant=a&grant=b",
		"watchmymedia-worker://approved?grant=a%20-service%20worker-remove",
		`watchmymedia-worker://approved?grant=a"`,
		"watchmymedia-worker://approved?grant=" + string(make([]byte, 1100)),
	} {
		if got, ok := ParseLink(raw); ok {
			t.Errorf("%q was taken as %q", raw, got)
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
