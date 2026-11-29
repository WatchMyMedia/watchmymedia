package netguard

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUntrustedPrivateProxyCannotGrantAdmin(t *testing.T) {
	for _, remote := range []string{"127.0.0.1:40000", "172.31.250.2:40000", "[fd00::2]:40000", "192.168.1.2:40000"} {
		t.Run(remote, func(t *testing.T) {
			g := Default()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/auth/status", nil)
			req.RemoteAddr = remote
			req.Header.Set("X-Forwarded-For", "203.0.113.9")
			var got Info
			g.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got, _ = From(r.Context())
			})).ServeHTTP(httptest.NewRecorder(), req)
			wantAdmin := false
			if got.Admin != wantAdmin {
				t.Fatalf("unexpected classification: %+v", got)
			}
			t.Logf("untrusted forwarding peer=%s, adminAllowed=%v, unknownProxy=%v", remote, got.Admin, got.Proxied)
		})
	}
}

// A reverse proxy on a trusted network that nobody listed in trusted
// proxies still says whether the visit was HTTPS. Its clients are unknown,
// so never trusted, but an admin among them is an admin away from home.
func TestUntrustedProxyOnTrustedNetworkOpensRemoteAdmin(t *testing.T) {
	local, deny, _ := ParseRules([]string{Local, "!192.168.65.0/24"})
	for _, c := range []struct {
		name, remote, proto string
		on, admin           bool
	}{
		{"this machine, https", "127.0.0.1:40000", "https", true, true},
		{"this machine, https, ipv6", "[::1]:40000", "https", true, true},
		{"LAN proxy, https", "192.168.1.2:40000", "https", true, true},
		{"this machine, http", "127.0.0.1:40000", "http", true, false},
		{"this machine, no proto", "127.0.0.1:40000", "", true, false},
		{"this machine, https, remote admin off", "127.0.0.1:40000", "https", false, false},
		{"excluded range, https", "192.168.65.1:40000", "https", true, false},
		{"internet peer, https", "203.0.113.50:40000", "https", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := New(nil, local, deny...)
			g.SetRemoteAdmin(c.on)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/users", nil)
			req.RemoteAddr = c.remote
			req.Header.Set("X-Forwarded-For", "203.0.113.9")
			if c.proto != "" {
				req.Header.Set("X-Forwarded-Proto", c.proto)
			}
			g.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got, _ := From(r.Context())
				if got.Trusted || !got.Proxied || got.Loopback() {
					t.Errorf("the proxy's client must stay unknown: %+v", got)
				}
				if got.Admin != c.admin || g.Allowed(r.Context()) != c.admin {
					t.Errorf("admin = %v (Allowed %v), want %v: %+v", got.Admin, g.Allowed(r.Context()), c.admin, got)
				}
			})).ServeHTTP(httptest.NewRecorder(), req)
		})
	}
}

// Behind an untrusted proxy, Forwarded is the client the proxy's headers
// name: the entry the proxy added, not ones its client sent.
func TestUntrustedProxyForwardedClient(t *testing.T) {
	for _, c := range []struct {
		name    string
		remote  string
		headers map[string]string
		want    string
	}{
		{"x-forwarded-for", "127.0.0.1:40000", map[string]string{"X-Forwarded-For": "203.0.113.9"}, "203.0.113.9"},
		{"appended to a client's own", "127.0.0.1:40000", map[string]string{"X-Forwarded-For": "198.51.100.7, 203.0.113.9"}, "203.0.113.9"},
		{"with a port", "127.0.0.1:40000", map[string]string{"X-Forwarded-For": "[2001:db8::9]:5000"}, "2001:db8::9"},
		{"x-real-ip", "[::1]:40000", map[string]string{"X-Real-Ip": "203.0.113.9"}, "203.0.113.9"},
		{"forwarded", "127.0.0.1:40000", map[string]string{"Forwarded": `for=198.51.100.7, for="[2001:db8::9]:5000";proto=https`}, "2001:db8::9"},
		{"ends in garbage", "127.0.0.1:40000", map[string]string{"X-Forwarded-For": "203.0.113.9, unknown"}, ""},
		{"forwarded without for", "127.0.0.1:40000", map[string]string{"Forwarded": "proto=https"}, ""},
		{"no headers", "127.0.0.1:40000", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/auth/login", nil)
			req.RemoteAddr = c.remote
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			var got Info
			Default().Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got, _ = From(r.Context())
			})).ServeHTTP(httptest.NewRecorder(), req)
			if c.want == "" {
				if got.Forwarded.IsValid() {
					t.Errorf("Forwarded = %s, want none", got.Forwarded)
				}
				return
			}
			if got.Forwarded.String() != c.want || !got.Proxied {
				t.Errorf("got %+v, want Forwarded %s", got, c.want)
			}
		})
	}
	// A trusted proxy's client is known, so there is nothing unverified.
	trusted, _ := Parse([]string{"127.0.0.1"})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:40000"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	New(trusted, nil).Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if got, _ := From(r.Context()); got.Forwarded.IsValid() || got.Proxied || got.IP.String() != "203.0.113.9" {
			t.Errorf("trusted proxy: %+v", got)
		}
	})).ServeHTTP(httptest.NewRecorder(), req)
}

// Limits keyed on the client count a proxy's clients together only behind
// a proxy that plausibly relays this server's clients: one on a local
// network, or a trusted one that named no client. A peer on the internet
// that sends forwarding headers is the client itself.
func TestRelay(t *testing.T) {
	trusted, _ := Parse([]string{"10.0.0.2"})
	for _, c := range []struct {
		name, remote, xff string
		relay             string // "" for none
	}{
		{"a direct client", "198.51.100.7:1", "", ""},
		{"a proxy on this machine", "127.0.0.1:1", "203.0.113.9", "127.0.0.1"},
		{"a proxy on the LAN", "192.168.1.2:1", "203.0.113.9", "192.168.1.2"},
		{"Docker's bridge", "172.17.0.1:1", "unknown", "172.17.0.1"},
		{"a peer on the internet", "203.0.113.50:1", "198.51.100.7", ""},
		{"a peer on the internet naming none", "203.0.113.50:1", "garbage", ""},
		{"a trusted proxy naming its client", "10.0.0.2:1", "198.51.100.7", ""},
		{"a trusted proxy naming none", "10.0.0.2:1", "garbage", "10.0.0.2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/auth/login", nil)
			req.RemoteAddr = c.remote
			if c.xff != "" {
				req.Header.Set("X-Forwarded-For", c.xff)
			}
			New(trusted, localPrefixes).Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got, _ := From(r.Context())
				relay := ""
				if a := got.Relay(); a.IsValid() {
					relay = a.String()
				}
				if relay != c.relay {
					t.Errorf("relay %q, want %q (%+v)", relay, c.relay, got)
				}
			})).ServeHTTP(httptest.NewRecorder(), req)
		})
	}
}

// Home is a known client on admin networks that leave some address out:
// admin networks of "any" make everyone trusted, and so nobody home.
func TestHome(t *testing.T) {
	local, deny, _ := ParseRules([]string{Local, "!192.168.65.0/24"})
	anyAddr, _ := Parse([]string{Any})
	for _, c := range []struct {
		name, remote, xff string
		g                 *Guard
		home              bool
	}{
		{"the LAN", "192.168.1.5:1", "", New(nil, local, deny...), true},
		{"the tailnet", "100.100.1.5:1", "", New(nil, local, deny...), true},
		{"the internet", "198.51.100.7:1", "", New(nil, local, deny...), false},
		{"an excluded range", "192.168.65.1:1", "", New(nil, local, deny...), false},
		{"behind a proxy nobody listed", "127.0.0.1:1", "192.168.1.5", New(nil, local, deny...), false},
		{"admin networks of any", "192.168.1.5:1", "", New(nil, anyAddr), false},
		{"admin networks of any, behind a proxy", "127.0.0.1:1", "192.168.1.5", New(nil, anyAddr), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/auth/login", nil)
			req.RemoteAddr = c.remote
			if c.xff != "" {
				req.Header.Set("X-Forwarded-For", c.xff)
			}
			c.g.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				if got, _ := From(r.Context()); got.Home != c.home {
					t.Errorf("home %v, want %v (%+v)", got.Home, c.home, got)
				}
			})).ServeHTTP(httptest.NewRecorder(), req)
		})
	}
}
