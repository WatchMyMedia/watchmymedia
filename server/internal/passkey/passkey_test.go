package passkey

import "testing"

func TestSiteFromOrigin(t *testing.T) {
	for origin, want := range map[string]Site{
		"https://media.example.com":      {ID: "media.example.com", Origin: "https://media.example.com"},
		"https://Media.Example.com:8443": {ID: "media.example.com", Origin: "https://media.example.com:8443"},
		"https://machine.tailnet.ts.net": {ID: "machine.tailnet.ts.net", Origin: "https://machine.tailnet.ts.net"},
		"http://localhost:27587":         {ID: "localhost", Origin: "http://localhost:27587"},
		"http://dev.localhost":           {ID: "dev.localhost", Origin: "http://dev.localhost"},
		"http://media.example.com":       {},
		"https://192.168.1.20:27587":     {},
		"http://192.168.1.20:27587":      {},
		"https://[fd00::1]:27587":        {},
		"https://media.example.com/path": {},
		"https://user@media.example.com": {},
		"https://media.example.com?x=1":  {},
		"null":                           {},
		"":                               {},
		"file://":                        {},
		"android:apk-key-hash:abcdef":    {},
		"https://media.example.com.":     {ID: "media.example.com", Origin: "https://media.example.com."},
		"https://xn--mnchen-3ya.example": {ID: "xn--mnchen-3ya.example", Origin: "https://xn--mnchen-3ya.example"},
		// Names the WebAuthn library refuses as a site: one label, a number
		// last, a hyphen at an edge, not ASCII.
		"https://nas":                {},
		"https://nas:8443":           {},
		"https://host.123":           {},
		"https://-media.example.com": {},
		"https://münchen.example":    {},
	} {
		got, err := SiteFromOrigin(origin)
		if (err != nil) != (want == Site{}) || got != want {
			t.Errorf("SiteFromOrigin(%q) = %+v, %v; want %+v", origin, got, err, want)
		}
	}
}

func TestHostName(t *testing.T) {
	for host, want := range map[string]string{
		"media.example.com":      "media.example.com",
		"Media.Example.com:8443": "media.example.com",
		"localhost:27587":        "localhost",
		"192.168.1.20:27587":     "",
		"[fd00::1]:27587":        "",
		"[fd00::1]":              "",
		"":                       "",
		"evil.example.com/x":     "",
	} {
		if got := HostName(host); got != want {
			t.Errorf("HostName(%q) = %q, want %q", host, got, want)
		}
	}
}
