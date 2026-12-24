package api

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/recaptcha"
	"watchmymedia/server/internal/turnstile"
)

// Cloudflare's published Turnstile test keys.
const (
	tsPassSite   = "1x00000000000000000000AA"
	tsPassSecret = "1x0000000000000000000000000000000AA"
	tsFailSecret = "2x0000000000000000000000000000000AA"
)

// fakeSiteverify answers like Cloudflare does for the test secrets and
// remembers the remoteip of each call. down makes it fail like an outage.
type fakeSiteverify struct {
	mu   sync.Mutex
	ips  []string
	down bool
}

func (f *fakeSiteverify) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	f.ips = append(f.ips, r.PostForm.Get("remoteip"))
	down := f.down
	f.mu.Unlock()
	if down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	out := map[string]any{"success": false, "error-codes": []string{"invalid-input-response"}}
	switch r.PostForm.Get("secret") {
	case tsPassSecret:
		if r.PostForm.Get("response") == turnstile.DummyToken {
			out = map[string]any{"success": true, "error-codes": []string{}, "hostname": "localhost"}
		}
	case tsFailSecret:
	default:
		out["error-codes"] = []string{"invalid-input-secret"}
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (f *fakeSiteverify) lastIP() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.ips) == 0 {
		return ""
	}
	return f.ips[len(f.ips)-1]
}

// newTurnstileServer is a test server whose sign-in can be put behind
// sign-in protection, checked against fake siteverify endpoints for both
// checks (fakeGoogle is in challenge_test.go). The gate starts off, so the
// helper's own sign-in works; tests turn a check on with Set.
func newTurnstileServer(t *testing.T, adjust func(*Deps)) (*testEnv, *challenge.Gate, *fakeSiteverify) {
	srv, gate, fake, _ := newChallengeServer(t, adjust)
	return srv, gate, fake
}

func newChallengeServer(t *testing.T, adjust func(*Deps)) (*testEnv, *challenge.Gate, *fakeSiteverify, *fakeGoogle) {
	t.Helper()
	gate, fake, google := newChallenge(t)
	srv := newTestServerWith(t, func(d *Deps) {
		d.Challenge = gate
		d.Auth.SetChallenge(gate)
		if adjust != nil {
			adjust(d)
		}
	})
	return srv, gate, fake, google
}

// newChallenge is the check alone, off, with the fakes it asks.
func newChallenge(t *testing.T) (*challenge.Gate, *fakeSiteverify, *fakeGoogle) {
	t.Helper()
	fake := &fakeSiteverify{}
	cf := httptest.NewServer(fake)
	t.Cleanup(cf.Close)
	ts := turnstile.New()
	ts.URL = cf.URL
	google := &fakeGoogle{}
	gs := httptest.NewServer(google)
	t.Cleanup(gs.Close)
	rc := recaptcha.New(challenge.NewMeter(recaptcha.FreeChecks, "auth.recaptcha.checks", nil))
	rc.URL = gs.URL
	return challenge.NewGate(ts, rc), fake, google
}

// useTurnstile turns Cloudflare Turnstile on with the test site key.
func useTurnstile(g *challenge.Gate, secret string) {
	g.Set(g.Provider(turnstile.Name), tsPassSite, secret)
}

func post(t *testing.T, c *http.Client, url, body string, header map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestTurnstileSignIn(t *testing.T) {
	t.Parallel()
	srv, gate, fake := newTurnstileServer(t, func(d *Deps) {
		trusted, _ := netguard.Parse([]string{"127.0.0.1", "::1"})
		admin, _ := netguard.Parse([]string{"local"})
		d.Net = netguard.New(trusted, admin)
	})
	anon := &http.Client{}
	lan := map[string]string{"X-Forwarded-For": "192.168.1.5"}

	// Off: nothing changes.
	var st AuthStatus
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/auth/status", "", &st)
	if st.TurnstileSiteKey != "" {
		t.Errorf("site key while off: %q", st.TurnstileSiteKey)
	}
	if csp := doJSON(t, srv.client, http.MethodGet, srv.URL+"/", "", nil).Header.Get("Content-Security-Policy"); strings.Contains(csp, "cloudflare") {
		t.Errorf("CSP allows Cloudflare while off: %q", csp)
	}
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("login while off -> %d", res.StatusCode)
	}

	useTurnstile(gate, tsPassSecret)
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/auth/status", "", &st)
	if st.TurnstileSiteKey != tsPassSite || st.Challenge == nil || *st.Challenge != (ChallengeStatus{Provider: "turnstile", SiteKey: tsPassSite}) {
		t.Errorf("status site key = %q, challenge %+v", st.TurnstileSiteKey, st.Challenge)
	}
	var info ServerInfo
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/server", "", &info)
	if !info.Turnstile || info.Challenge != "turnstile" {
		t.Errorf("server info does not tell apps about Turnstile: %+v", info)
	}
	csp := doJSON(t, srv.client, http.MethodGet, srv.URL+"/", "", nil).Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self' 'wasm-unsafe-eval' https://challenges.cloudflare.com;") || !strings.Contains(csp, "frame-src https://challenges.cloudflare.com") {
		t.Errorf("CSP while on: %q", csp)
	}

	// No token, or a bad one: refused before the password is tried.
	if res, body := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, lan); res.StatusCode != http.StatusForbidden || !strings.Contains(body, "not a bot") {
		t.Errorf("no token -> %d %s", res.StatusCode, body)
	}
	// Native apps get the same answer: they sign in by pairing instead.
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1","client":{"deviceId":"p1","name":"Phone"}}`, lan); res.StatusCode != http.StatusForbidden {
		t.Errorf("device sign-in without token -> %d", res.StatusCode)
	}
	good := `{"name":"admin","password":"password1","turnstileToken":"` + turnstile.DummyToken + `"}`
	res, _ := post(t, anon, srv.URL+"/api/auth/login", good, map[string]string{"X-Forwarded-For": "198.51.100.7"})
	if res.StatusCode != http.StatusOK || res.Header.Get("Set-Cookie") == "" {
		t.Errorf("with token -> %d", res.StatusCode)
	}
	// Cloudflare is told the real client's address, not the proxy's.
	if ip := fake.lastIP(); ip != "198.51.100.7" {
		t.Errorf("remoteip = %q", ip)
	}
	// A right token does not make a wrong password right.
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", strings.Replace(good, "password1", "wrong123", 1), lan); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong password with token -> %d", res.StatusCode)
	}

	// The newer field takes the same token.
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", strings.Replace(good, "turnstileToken", "challengeToken", 1), lan); res.StatusCode != http.StatusOK {
		t.Errorf("with challengeToken -> %d", res.StatusCode)
	}

	useTurnstile(gate, tsFailSecret)
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", good, lan); res.StatusCode != http.StatusForbidden {
		t.Errorf("always-fail secret -> %d", res.StatusCode)
	}
	// Cloudflare unreachable: sign-in fails closed with a 503, in its words.
	useTurnstile(gate, tsPassSecret)
	fake.mu.Lock()
	fake.down = true
	fake.mu.Unlock()
	if res, body := post(t, anon, srv.URL+"/api/auth/login", good, lan); res.StatusCode != http.StatusServiceUnavailable || strings.Contains(body, "502") || !strings.Contains(body, "could not reach Cloudflare") {
		t.Errorf("Cloudflare down -> %d %s", res.StatusCode, body)
	}
	fake.mu.Lock()
	fake.down = false
	fake.mu.Unlock()

	// Pairing a TV needs no password, so it works with Turnstile on: the
	// person approving is already signed in.
	var start PairingStart
	if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair", `{"client":{"deviceId":"tv-9","name":"Den TV"}}`, &start); res.StatusCode != http.StatusOK {
		t.Fatalf("start pairing -> %d", res.StatusCode)
	}
	if res, _ := post(t, srv.client, srv.URL+"/api/auth/pair/"+start.Code+"/approve", "", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("approve -> %d", res.StatusCode)
	}
	var claim PairingClaim
	if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair/claim", `{"secret":"`+start.Secret+`"}`, &claim); res.StatusCode != http.StatusOK || claim.Status != "approved" || claim.Token == "" {
		t.Errorf("claim -> %d %+v", res.StatusCode, claim)
	}
}

func TestTurnstileDisabledByConfig(t *testing.T) {
	t.Parallel()
	srv, gate, _ := newTurnstileServer(t, func(d *Deps) { d.Challenge.Disabled = true })
	useTurnstile(gate, tsPassSecret)
	if res, _ := post(t, &http.Client{}, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, nil); res.StatusCode != http.StatusOK {
		t.Errorf("login while disabled -> %d", res.StatusCode)
	}
	var s Settings
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings", "", &s)
	if s.Turnstile.Enabled || !s.Turnstile.Disabled || s.Turnstile.SiteKey != tsPassSite {
		t.Errorf("settings = %+v", s.Turnstile)
	}
	if c := s.Challenge; c == nil || c.Enabled || !c.Disabled || c.Provider != "turnstile" || c.SiteKey != tsPassSite {
		t.Errorf("challenge settings = %+v", c)
	}
}

func TestTurnstileSetup(t *testing.T) {
	t.Parallel()
	srv, gate, _ := newTurnstileServer(t, nil)
	if err := srv.q.DeleteUser(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	useTurnstile(gate, tsPassSecret)
	anon := &http.Client{}
	if res, _ := post(t, anon, srv.URL+"/api/setup", `{"name":"owner","password":"password1"}`, nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("setup without token -> %d", res.StatusCode)
	}
	if res, _ := post(t, anon, srv.URL+"/api/setup", `{"name":"owner","password":"short12","turnstileToken":"`+turnstile.DummyToken+`"}`, nil); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("setup with a 7-character password -> %d", res.StatusCode)
	}
	if res, _ := post(t, anon, srv.URL+"/api/setup", `{"name":"owner","password":"password1","challengeToken":"`+turnstile.DummyToken+`"}`, nil); res.StatusCode != http.StatusCreated {
		t.Errorf("setup with token -> %d", res.StatusCode)
	}
}

func TestTurnstileSettings(t *testing.T) {
	t.Parallel()
	srv, v, _ := newTurnstileServer(t, nil)
	put := func(body string) (*http.Response, Settings) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, srv.URL+"/api/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := srv.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var s Settings
		_ = json.NewDecoder(res.Body).Decode(&s)
		return res, s
	}
	// A secret Cloudflare does not know is refused, so a typo cannot lock
	// everyone out.
	if res, _ := put(`{"turnstile":{"siteKey":"` + tsPassSite + `","secretKey":"0xnot-a-real-secret-0000"}}`); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("unknown secret -> %d", res.StatusCode)
	}
	if res, _ := put(`{"turnstile":{"siteKey":"` + tsPassSite + `"}}`); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("no secret -> %d", res.StatusCode)
	}
	if res, _ := put(`{"turnstile":{"siteKey":"<script>","secretKey":"` + tsPassSecret + `"}}`); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("malformed site key -> %d", res.StatusCode)
	}
	if v.Required() {
		t.Fatal("turned on by a refused update")
	}
	res, s := put(`{"turnstile":{"siteKey":"` + tsPassSite + `","secretKey":"` + tsPassSecret + `"}}`)
	if res.StatusCode != http.StatusOK || !s.Turnstile.Enabled || s.Turnstile.SiteKey != tsPassSite || s.Turnstile.SecretKeyHint != "…00AA" {
		t.Fatalf("turn on -> %d %+v", res.StatusCode, s.Turnstile)
	}
	if !v.Required() {
		t.Error("verifier not updated")
	}
	if site, _ := srv.q.GetSetting(t.Context(), "auth.turnstile.site_key"); site != tsPassSite {
		t.Errorf("stored site key = %q", site)
	}
	// The secret never comes back.
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), tsPassSecret) {
		t.Error("settings expose the secret key")
	}
	// Admins can try the widget from Settings.
	var check TestResult
	if res := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/settings/turnstile/check", `{"token":"`+turnstile.DummyToken+`"}`, &check).StatusCode; res != http.StatusOK || !check.OK {
		t.Errorf("check -> %d %+v", res, check)
	}
	if res := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/settings/turnstile/check", `{"token":"bad"}`, &check).StatusCode; res != http.StatusOK || check.OK {
		t.Errorf("check bad token -> %d %+v", res, check)
	}
	// Changing only the site key keeps the saved secret.
	if res, s := put(`{"turnstile":{"siteKey":"3x00000000000000000000FF"}}`); res.StatusCode != http.StatusOK || s.Turnstile.SecretKeyHint != "…00AA" {
		t.Errorf("site key only -> %d %+v", res.StatusCode, s.Turnstile)
	}
	if res, s := put(`{"turnstile":{"siteKey":""}}`); res.StatusCode != http.StatusOK || s.Turnstile.Enabled || s.Turnstile.SiteKey != "" {
		t.Errorf("turn off -> %d %+v", res.StatusCode, s.Turnstile)
	}
	if v.Required() {
		t.Error("still on after turning off")
	}
}

func TestTurnstileKeysFromConfig(t *testing.T) {
	t.Parallel()
	srv, _, _ := newTurnstileServer(t, func(d *Deps) { d.Challenge.Fixed = true })
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, srv.URL+"/api/settings", strings.NewReader(`{"turnstile":{"siteKey":""}}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := srv.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Errorf("change config keys -> %d", res.StatusCode)
	}
}

// vegaTV is the User-Agent of the TV app's shell in a WebView that gives
// its page no origin; browserUA is a browser's, as a frame on a site sends;
// webOSTV is the LG app's page's in LG's webOS TV Simulator, which sends no
// Origin header at all.
const (
	vegaTV    = "Mozilla/5.0 (Linux; Kepler 2.0; wv) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 WatchMyMediaTV/3.4.0"
	browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36"
	webOSTV   = "Mozilla/5.0 (Web0S; Linux/SmartTV) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/132.0.6834.207 Safari/537.36 WebAppManager"
)

// as returns header with the User-Agent agent.
func as(agent string, header map[string]string) map[string]string {
	out := map[string]string{"User-Agent": agent}
	maps.Copy(out, header)
	return out
}

// refused stands for the cross-origin check's 403 in the tables below,
// told apart from a route's own 403 by its detail.
const refused = -1

// sendWith makes one request for a table: c nil sends no cookie, and the
// reply's status is refused when the cross-origin check stopped it.
func sendWith(t *testing.T, c *http.Client, method, url, body string, header map[string]string) (int, reply) {
	t.Helper()
	var kv []string
	for k, v := range header {
		kv = append(kv, k, v)
	}
	res := doJSON(t, c, method, url, body, nil, kv...)
	if res.StatusCode == http.StatusForbidden && strings.Contains(string(res.Body), "cross-origin request refused") {
		return refused, res
	}
	return res.StatusCode, res
}

// postRaw posts body to url with header alone, where doJSON says the body
// is JSON: a page's fetch with mode no-cors, or its form, says another
// content type or none. It returns the reply's status, refused when the
// cross-origin check stopped it.
func postRaw(t *testing.T, url, body string, header map[string]string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == http.StatusForbidden && strings.Contains(string(b), "cross-origin request refused") {
		return refused
	}
	return res.StatusCode
}

// deviceToken signs name in as a device, as an approved pairing would.
func deviceToken(t *testing.T, srv *testEnv, accounts *auth.Service, name string) string {
	t.Helper()
	u, err := srv.q.GetUserByName(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	g, err := accounts.CreateSession(t.Context(), u.ID, auth.Client{Kind: auth.KindDevice, Name: "Living room TV"})
	if err != nil {
		t.Fatal(err)
	}
	return g.Token
}

// Writes from another origin are refused when the browser's cookie could
// sign them in, and pass with a bearer token, which a page on another site
// can't attach for someone and which signs the request in alone.
func TestCrossOriginRefused(t *testing.T) {
	t.Parallel()
	var accounts *auth.Service
	srv := newTestServerWith(t, func(d *Deps) { accounts = d.Auth })
	if _, err := srv.q.CreateUser(t.Context(), db.CreateUserParams{Name: "member", PasswordHash: adminHash()}); err != nil {
		t.Fatal(err)
	}
	admin, member := deviceToken(t, srv, accounts, "admin"), deviceToken(t, srv, accounts, "member")
	crossSite := func(origin, authorization string) map[string]string {
		h := map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": origin}
		if authorization != "" {
			h["Authorization"] = authorization
		}
		return h
	}
	for _, c := range []struct {
		name   string
		cookie bool // the admin's browser cookie
		header map[string]string
		want   int
	}{
		{"another site", true, map[string]string{"Sec-Fetch-Site": "cross-site"}, refused},
		{"a sibling subdomain", true, map[string]string{"Sec-Fetch-Site": "same-site"}, refused},
		{"old browser, foreign origin", true, map[string]string{"Origin": "https://evil.example"}, refused},
		{"old browser, null origin", true, map[string]string{"Origin": "null"}, refused},
		{"a file:// page", true, crossSite("file://", ""), refused},
		{"another site, with a proxy's Basic sign-in", true, crossSite("https://evil.example", "Basic YWxpY2U6c2VjcmV0"), refused},
		{"another site, with an empty bearer", true, crossSite("https://evil.example", "Bearer "), refused},
		{"this site", true, map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusCreated},
		{"native app or script", true, nil, http.StatusCreated},
		{"a packaged TV app's bearer", false, crossSite("file://", "Bearer "+admin), http.StatusCreated},
		{"a bearer from a null origin", false, crossSite("null", "Bearer "+admin), http.StatusCreated},
		// A browser says Sec-Fetch-Site only to https and localhost: a TV
		// reaching a server at a plain http address sends Origin alone.
		{"the TV app's bearer from a page with no origin, over plain http", false, as(vegaTV, map[string]string{"Origin": "null", "Authorization": "Bearer " + admin}), http.StatusCreated},
		{"a page with no origin, over plain http, with the cookie", true, map[string]string{"Origin": "null"}, refused},
		{"the LG app's page, which sends no Origin, with the cookie", true, as(webOSTV, map[string]string{"Sec-Fetch-Site": "cross-site"}), refused},
		{"a bearer from another site", false, crossSite("https://evil.example", "Bearer "+admin), http.StatusCreated},
		{"a bad bearer beside the cookie", true, crossSite("file://", "Bearer nope"), http.StatusUnauthorized},
		{"a bad bearer beside the cookie, this site", true, map[string]string{"Authorization": "Bearer nope"}, http.StatusUnauthorized},
		{"a member's bearer beside the admin's cookie", true, crossSite("file://", "Bearer "+member), http.StatusForbidden},
	} {
		client := (*http.Client)(nil)
		if c.cookie {
			client = srv.client
		}
		// Creating a backup is an admin's POST with no body: a plain HTML
		// form on another site could send it.
		if got, res := sendWith(t, client, http.MethodPost, srv.URL+"/api/backups", "", c.header); got != c.want {
			t.Errorf("%s -> %d %s", c.name, res.StatusCode, res.Body)
		}
	}
	// A route that needs no sign-in takes any bearer, so a bearer exempts
	// nothing there: a page elsewhere can't try a password by adding one.
	// Apps and scripts, which say no origin, sign in as before.
	for _, c := range []struct {
		name   string
		header map[string]string
		want   int
	}{
		{"another site", crossSite("https://evil.example", ""), refused},
		{"another site, with a bearer", crossSite("https://evil.example", "Bearer nope"), refused},
		{"a page with no origin", crossSite("null", ""), refused},
		{"a page with no origin, with a bearer", crossSite("null", "Bearer nope"), refused},
		{"a page with no origin, with someone's token", crossSite("null", "Bearer "+member), refused},
		{"the TV app's page with no origin", as(vegaTV, crossSite("null", "")), refused},
		{"the TV app's page with no origin, with its token", as(vegaTV, crossSite("null", "Bearer "+member)), refused},
		{"the TV app's page with no origin, over plain http", as(vegaTV, map[string]string{"Origin": "null", "Authorization": "Bearer " + member}), refused},
		{"a file URL with a host", crossSite("file://evil.example", ""), refused},
		{"an empty origin", crossSite("", ""), refused},
		{"another site, with the LG app's User-Agent", as(webOSTV, crossSite("https://evil.example", "")), refused},
		// A packaged TV app's page signs in with nothing the browser holds,
		// and sends what no site's page can: file:// for its origin, or no
		// Origin at all, as the LG app's page does in LG's simulator to an
		// https or loopback address. To a plain http address it sends
		// neither header, as an app does.
		{"a packaged TV app's page", crossSite("file://", ""), http.StatusOK},
		{"a packaged TV app's page, over plain http", map[string]string{"Origin": "file://"}, http.StatusOK},
		{"a packaged TV app's page, with a bearer, which counts for nothing here", crossSite("file://", "Bearer nope"), http.StatusOK},
		{"the LG app's page, which sends no Origin", as(webOSTV, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"}), http.StatusOK},
		{"the LG app's page, over plain http", as(webOSTV, nil), http.StatusOK},
		{"this site", map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		{"native app or script", nil, http.StatusOK},
		{"native app with a token that ended", map[string]string{"Authorization": "Bearer nope"}, http.StatusOK},
	} {
		if got, res := sendWith(t, nil, http.MethodPost, srv.URL+"/api/auth/login", `{"name":"member","password":"password1"}`, c.header); got != c.want {
			t.Errorf("a password sign-in from %s -> %d %s", c.name, res.StatusCode, res.Body)
		}
	}
	// What lets those pages through is JSON, which no site's page can send
	// to another origin without a preflight this server doesn't answer for
	// it. Where something takes Origin away (a proxy, an extension, a
	// browser's setting), a site's page still sends Sec-Fetch-Site, and its
	// fetch with mode no-cors sends no content type, which huma reads as
	// JSON, or its form sends a form's: both are refused, as is any of them
	// with file:// for the origin. An app or a script that says neither
	// header is let through as before, whatever its body says it is.
	const password = `{"name":"member","password":"password1"}`
	for _, c := range []struct {
		name   string
		header map[string]string
		want   int
	}{
		{"a page with Origin taken away, by fetch with mode no-cors", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}, refused},
		{"a page with Origin taken away, sending text", map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "text/plain;charset=UTF-8"}, refused},
		{"a page with Origin taken away, by a form", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Content-Type": "application/x-www-form-urlencoded"}, refused},
		{"a page with Origin taken away, by a multipart form", map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "multipart/form-data; boundary=x"}, refused},
		{"a sibling subdomain's page with Origin taken away, naming JSON in a parameter", map[string]string{"Sec-Fetch-Site": "same-site", "Content-Type": "text/plain; x=application/json"}, refused},
		{"a packaged TV app's page sending text", map[string]string{"Origin": "file://", "Sec-Fetch-Site": "cross-site", "Content-Type": "text/plain"}, refused},
		{"a packaged TV app's page sending nothing it names", map[string]string{"Origin": "file://"}, refused},
		{"the LG app's page, JSON with its charset", as(webOSTV, map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/json; charset=utf-8"}), http.StatusOK},
		{"the LG app's page, JSON in capitals", as(webOSTV, map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "Application/JSON"}), http.StatusOK},
		{"a script that names no content type", nil, http.StatusOK},
	} {
		if got := postRaw(t, srv.URL+"/api/auth/login", password, c.header); got != c.want {
			t.Errorf("a password sign-in from %s -> %d", c.name, got)
		}
	}
	// Two content types are not one.
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/auth/login", strings.NewReader(password))
	req.Header["Content-Type"] = []string{"application/json", "text/plain"}
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusForbidden {
		t.Errorf("a password sign-in with no Origin and two content types -> %v %v", res, err)
	} else {
		_ = res.Body.Close()
	}
	// What a packaged TV app's page is told: the token it asked for, with
	// CORS for its origin and never with credentials.
	for name, header := range map[string][]string{
		"a packaged TV app's page":                 {"Origin", "file://", "Sec-Fetch-Site", "cross-site"},
		"the LG app's page, which sends no Origin": {"Sec-Fetch-Site", "cross-site", "User-Agent", webOSTV},
	} {
		var in SignIn
		res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/login", `{"name":"member","password":"password1","client":{"deviceId":"tv-9","name":"Den TV","platform":"webos"}}`, &in, header...)
		want := "" // CORS only for an origin it named
		if header[0] == "Origin" {
			want = header[1]
		}
		allows := res.Header.Get("Access-Control-Allow-Origin")
		if res.StatusCode != http.StatusOK || in.Token == "" || allows != want || res.Header.Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("a password sign-in from %s -> %d, allows %q %s", name, res.StatusCode, allows, res.Body)
		}
	}
	// So it is on every route that needs no sign-in and takes a write, and
	// what lets a packaged TV app's page try a password lets it write
	// nowhere else.
	for _, path := range []string{"/api/setup", passkeySignInOptionsPath, passkeySignInPath, restoreKeySignInOptionsPath, restoreKeySignInPath, "/api/integrations/radarr/webhook"} {
		for name, header := range map[string]map[string]string{
			"another site with a bearer":               crossSite("https://evil.example", "Bearer nope"),
			"a page with no origin with a bearer":      crossSite("null", "Bearer nope"),
			"the TV app's page with its token":         as(vegaTV, crossSite("null", "Bearer "+member)),
			"a packaged TV app's page":                 crossSite("file://", ""),
			"the LG app's page, which sends no Origin": as(webOSTV, map[string]string{"Sec-Fetch-Site": "cross-site"}),
		} {
			if got, res := sendWith(t, nil, http.MethodPost, srv.URL+path, `{}`, header); got != refused {
				t.Errorf("a write to %s from %s -> %d %s", path, name, res.StatusCode, res.Body)
			}
		}
	}
	// Reads are not affected, and the bearer, not the cookie, says who asks.
	for _, c := range []struct{ authorization, want string }{
		{"", "admin"},
		{"Bearer " + member, "member"},
		{"Bearer nope", ""},
	} {
		var me auth.User
		res := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/auth/me", "", &me, "Sec-Fetch-Site", "cross-site", "Authorization", c.authorization)
		if c.want == "" && res.StatusCode != http.StatusUnauthorized || c.want != "" && (res.StatusCode != http.StatusOK || me.Name != c.want) {
			t.Errorf("cross-site GET with %q beside the admin's cookie -> %d %s", c.authorization, res.StatusCode, res.Body)
		}
	}
}

// A packaged TV app pairs from its file:// page: starting and claiming carry
// no credentials and work from any origin, and the token they hand out
// works there too, while approving the code stays a signed-in person's
// request from this site.
func TestPairingCrossOrigin(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	tv := map[string]string{"Origin": "file://", "Sec-Fetch-Site": "cross-site"}
	var start PairingStart
	res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair", `{"client":{"deviceId":"tv-1","name":"Living room TV","platform":"tizen"}}`, &start,
		"Origin", "file://", "Sec-Fetch-Site", "cross-site")
	if res.StatusCode != http.StatusOK || start.Secret == "" || res.Header.Get("Access-Control-Allow-Origin") != "file://" || res.Header.Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("start from file:// -> %d %v %s", res.StatusCode, res.Header, res.Body)
	}
	claim := `{"secret":"` + start.Secret + `"}`
	approve := srv.URL + "/api/auth/pair/" + start.Code + "/approve"
	for _, c := range []struct {
		name      string
		client    *http.Client
		url, body string
		header    map[string]string
		want      int
	}{
		{"start from a null origin", nil, srv.URL + "/api/auth/pair", `{"client":{"deviceId":"tv-2","name":"Bedroom TV"}}`,
			map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}, http.StatusOK},
		{"claim before approval", nil, srv.URL + "/api/auth/pair/claim", claim, tv, http.StatusOK},
		{"a route below claim", nil, srv.URL + "/api/auth/pair/claim/x", claim, tv, refused},
		{"approve from another site", srv.client, approve, "", map[string]string{"Sec-Fetch-Site": "cross-site"}, refused},
		{"approve from a file:// page with the cookie", srv.client, approve, "", tv, refused},
		{"approve on this site", srv.client, approve, "", map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusOK},
	} {
		if got, res := sendWith(t, c.client, http.MethodPost, c.url, c.body, c.header); got != c.want {
			t.Errorf("%s -> %d %s", c.name, res.StatusCode, res.Body)
		}
	}
	var approved PairingClaim
	if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair/claim", claim, &approved, "Origin", "file://", "Sec-Fetch-Site", "cross-site"); res.StatusCode != http.StatusOK || approved.Token == "" {
		t.Fatalf("claim after approval from file:// -> %d %s", res.StatusCode, res.Body)
	}
	if got, res := sendWith(t, nil, http.MethodPost, srv.URL+"/api/backups", "", map[string]string{"Origin": "file://", "Sec-Fetch-Site": "cross-site", "Authorization": "Bearer " + approved.Token}); got != http.StatusCreated {
		t.Errorf("the paired TV's write from file:// -> %d %s", res.StatusCode, res.Body)
	}

	// A frame on a site has no origin either. It may start a pairing, as
	// any site may, but isn't told the code: it could hand its visitor the
	// link that approves it. Nor is it told which server this is.
	frame := []string{"Origin", "null", "Sec-Fetch-Site", "cross-site", "User-Agent", browserUA}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/server", ""},
		{http.MethodPost, "/api/auth/pair", `{"client":{"deviceId":"x","name":"Living room TV"}}`},
		{http.MethodPost, "/api/auth/pair/claim", claim},
	} {
		if res := doJSON(t, nil, c.method, srv.URL+c.path, c.body, nil, frame...); res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s %s from a frame with no origin -> %d, allows %q", c.method, c.path, res.StatusCode, res.Header.Get("Access-Control-Allow-Origin"))
		}
	}

	// The TV app in a WebView that gives its page no origin says which app
	// it is. It pairs the same way as from file://, and is told so in CORS,
	// never with credentials.
	page := []string{"Origin", "null", "Sec-Fetch-Site", "cross-site", "User-Agent", vegaTV}
	answered := func(res reply) bool {
		return res.Header.Get("Access-Control-Allow-Origin") == "null" && res.Header.Get("Access-Control-Allow-Credentials") == ""
	}
	var info ServerInfo
	if res := doJSON(t, nil, http.MethodGet, srv.URL+"/api/server", "", &info, page...); res.StatusCode != http.StatusOK || info.ID == "" || !answered(res) {
		t.Fatalf("which server this is, from a page with no origin -> %d %v %s", res.StatusCode, res.Header, res.Body)
	}
	start = PairingStart{}
	if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair", `{"client":{"deviceId":"tv-3","name":"Den TV"}}`, &start, page...); res.StatusCode != http.StatusOK || start.Secret == "" || !answered(res) {
		t.Fatalf("start from a page with no origin -> %d %v %s", res.StatusCode, res.Header, res.Body)
	}
	if got, res := sendWith(t, srv.client, http.MethodPost, srv.URL+"/api/auth/pair/"+start.Code+"/approve", "", map[string]string{"Sec-Fetch-Site": "same-origin"}); got != http.StatusOK {
		t.Fatalf("approve on this site -> %d %s", res.StatusCode, res.Body)
	}
	approved = PairingClaim{}
	if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair/claim", `{"secret":"`+start.Secret+`"}`, &approved, page...); res.StatusCode != http.StatusOK || approved.Token == "" || !answered(res) {
		t.Fatalf("claim after approval from a page with no origin -> %d %v %s", res.StatusCode, res.Header, res.Body)
	}
	token := as(vegaTV, map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site", "Authorization": "Bearer " + approved.Token})
	if got, res := sendWith(t, nil, http.MethodPost, srv.URL+"/api/backups", "", token); got != http.StatusCreated || !answered(res) {
		t.Errorf("the paired TV's write from a page with no origin -> %d %v %s", res.StatusCode, res.Header, res.Body)
	}
	// Its page still can't act for the browser it runs in: the admin's
	// cookie approves nothing from there.
	for name, header := range map[string]map[string]string{
		"a frame with no origin":           {"Origin": "null", "Sec-Fetch-Site": "cross-site"},
		"the TV app's page with no origin": as(vegaTV, map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}),
	} {
		if got, res := sendWith(t, srv.client, http.MethodPost, approve, "", header); got != refused {
			t.Errorf("approve from %s with the cookie -> %d %s", name, res.StatusCode, res.Body)
		}
	}
}

// Pages on other origins get CORS as apiCORS says: Cast receivers and media
// only while casting is on, the packaged TV apps' file:// pages either way,
// the TV app in a WebView that gives its page no origin the same but for
// the routes that need no sign-in, where it gets only a TV's first
// questions; never a frame with no origin, which is any site's, never
// another site, and never with credentials.
func TestCrossOriginCORS(t *testing.T) {
	t.Parallel()
	preflight := func(origin, method, headers string) map[string]string {
		return map[string]string{"Origin": origin, "Access-Control-Request-Method": method, "Access-Control-Request-Headers": headers}
	}
	for _, cast := range []bool{false, true} {
		srv := newTestServerWith(t, func(d *Deps) {
			castServerDeps(d)
			d.Cast.Enabled = cast
		})
		for _, c := range []struct {
			name, method, path string
			header             map[string]string
			off, on            string // Access-Control-Allow-Origin with casting off and on
		}{
			{"the TV app's preflight to pair", http.MethodOptions, "/api/auth/pair", preflight("file://", "POST", "content-type"), "file://", "file://"},
			{"the TV app's preflight to a password sign-in", http.MethodOptions, "/api/auth/login", preflight("file://", "POST", "content-type"), "file://", "file://"},
			{"the TV app's preflight with its token", http.MethodOptions, "/api/libraries", preflight("file://", "PATCH", "authorization"), "file://", "file://"},
			{"the TV app's read", http.MethodGet, "/api/server", map[string]string{"Origin": "file://"}, "file://", "file://"},
			{"the TV app with no origin, its preflight to pair", http.MethodOptions, "/api/auth/pair", as(vegaTV, preflight("null", "POST", "content-type")), "null", "null"},
			{"its preflight to claim", http.MethodOptions, "/api/auth/pair/claim", as(vegaTV, preflight("null", "POST", "content-type")), "null", "null"},
			{"its preflight with its token", http.MethodOptions, "/api/libraries", as(vegaTV, preflight("null", "PATCH", "authorization")), "null", "null"},
			{"its read of which server this is", http.MethodGet, "/api/server", as(vegaTV, map[string]string{"Origin": "null"}), "null", "null"},
			{"its media preflight", http.MethodOptions, "/api/playback/abc/master.m3u8", as(vegaTV, preflight("null", "GET", "range")), "null", "null"},
			{"its subtitle read", http.MethodGet, "/api/files/1/subtitles/1.vtt", as(vegaTV, map[string]string{"Origin": "null"}), "null", "null"},
			// The other routes that need no sign-in stay closed to it, so
			// that its User-Agent is not all that keeps a site's frame out.
			{"its preflight to a password sign-in", http.MethodOptions, "/api/auth/login", as(vegaTV, preflight("null", "POST", "authorization,content-type")), "", ""},
			{"its preflight to first-run setup", http.MethodOptions, "/api/setup", as(vegaTV, preflight("null", "POST", "authorization,content-type")), "", ""},
			{"its preflight to a passkey's sign-in", http.MethodOptions, passkeySignInPath, as(vegaTV, preflight("null", "POST", "content-type")), "", ""},
			{"its preflight to a passkey's options", http.MethodOptions, passkeySignInOptionsPath, as(vegaTV, preflight("null", "POST", "content-type")), "", ""},
			{"its preflight to a restore key's sign-in", http.MethodOptions, restoreKeySignInPath, as(vegaTV, preflight("null", "POST", "content-type")), "", ""},
			{"its preflight to a restore key's options", http.MethodOptions, restoreKeySignInOptionsPath, as(vegaTV, preflight("null", "POST", "content-type")), "", ""},
			{"its read of who is signed in", http.MethodGet, "/api/auth/status", as(vegaTV, map[string]string{"Origin": "null"}), "", ""},
			{"its read of the server's health", http.MethodGet, "/api/health", as(vegaTV, map[string]string{"Origin": "null"}), "", ""},
			{"its read of the API's description", http.MethodGet, OpenAPIPath + ".json", as(vegaTV, map[string]string{"Origin": "null"}), "", ""},
			// A frame on any site has no origin either, and a browser's
			// User-Agent: it gets what another site gets.
			{"a frame with no origin, its preflight to pair", http.MethodOptions, "/api/auth/pair", as(browserUA, preflight("null", "POST", "content-type")), "", ""},
			{"its preflight to claim", http.MethodOptions, "/api/auth/pair/claim", as(browserUA, preflight("null", "POST", "content-type")), "", ""},
			{"its preflight with a token", http.MethodOptions, "/api/libraries", as(browserUA, preflight("null", "PATCH", "authorization")), "", ""},
			{"its preflight to name itself the TV app", http.MethodOptions, "/api/server", as(browserUA, preflight("null", "GET", "user-agent")), "", ""},
			{"its read of which server this is", http.MethodGet, "/api/server", as(browserUA, map[string]string{"Origin": "null"}), "", ""},
			{"its read with no User-Agent", http.MethodGet, "/api/server", map[string]string{"Origin": "null", "User-Agent": ""}, "", ""},
			{"its media preflight, as anyone's", http.MethodOptions, "/api/playback/abc/master.m3u8", as(browserUA, preflight("null", "GET", "range")), "", "*"},
			{"a longer origin that starts the same", http.MethodGet, "/api/server", as(vegaTV, map[string]string{"Origin": "null.example"}), "", ""},
			// The menu bar app's status needs no sign-in and says who is
			// playing what: it is nobody's media, casting on or off.
			{"the TV app's read of the menu bar's status", http.MethodGet, "/api/playback/local", as(vegaTV, map[string]string{"Origin": "null"}), "", ""},
			{"another site's read of the menu bar's status", http.MethodGet, "/api/playback/local", map[string]string{"Origin": "https://evil.example"}, "", ""},
			{"a file:// page's read of the menu bar's status", http.MethodGet, "/api/playback/local", map[string]string{"Origin": "file://"}, "file://", "file://"},
			{"another site's preflight", http.MethodOptions, "/api/libraries", preflight("https://evil.example", "GET", "authorization"), "", ""},
			{"a file URL with a host", http.MethodOptions, "/api/libraries", preflight("file://evil.example", "GET", "authorization"), "", ""},
			{"the receiver's preflight", http.MethodOptions, "/api/files/1/playback", preflight("https://cast.example", "POST", "authorization,content-type"), "", "https://cast.example"},
			{"the receiver's read", http.MethodGet, "/api/server", map[string]string{"Origin": "https://cast.example"}, "", "https://cast.example"},
			{"the TV app's media preflight", http.MethodOptions, "/api/playback/abc/master.m3u8", preflight("file://", "GET", "range"), "file://", "file://"},
			{"the TV app's subtitle read", http.MethodGet, "/api/files/1/subtitles/1.vtt", map[string]string{"Origin": "file://"}, "file://", "file://"},
			{"another site's media preflight", http.MethodOptions, "/api/playback/abc/master.m3u8", preflight("https://evil.example", "GET", "range"), "", "*"},
		} {
			want := c.off
			if cast {
				want = c.on
			}
			_, res := sendWith(t, nil, c.method, srv.URL+c.path, "", c.header)
			h := res.Header
			if got := h.Get("Access-Control-Allow-Origin"); got != want || h.Get("Access-Control-Allow-Credentials") != "" {
				t.Errorf("cast %t: %s -> %d, allows %q (want %q), credentials %q", cast, c.name, res.StatusCode, got, want, h.Get("Access-Control-Allow-Credentials"))
				continue
			}
			// The TV app gets the API's methods, and media only as anyone does.
			methods, headers := "GET, POST, PUT, PATCH, DELETE", "Authorization, Content-Type"
			if mediaPath(c.path) {
				methods, headers = "GET, HEAD", "Range"
			}
			if (want == "file://" || want == "null") && c.method == http.MethodOptions && (res.StatusCode != http.StatusNoContent ||
				h.Get("Access-Control-Allow-Methods") != methods || h.Get("Access-Control-Allow-Headers") != headers) {
				t.Errorf("cast %t: %s -> %d %v", cast, c.name, res.StatusCode, h)
			}
			if !slices.Contains(h.Values("Vary"), "Origin") || c.header["Origin"] == "null" && !slices.Contains(h.Values("Vary"), "User-Agent") {
				t.Errorf("cast %t: %s -> Vary %v", cast, c.name, h.Values("Vary"))
			}
		}
		// The receiver's writes pass the cross-origin check only while
		// casting is on, as before; without a token they then need a sign-in.
		want := refused
		if cast {
			want = http.StatusUnauthorized
		}
		if got, res := sendWith(t, nil, http.MethodPost, srv.URL+"/api/files/1/playback", `{"profile":{}}`, map[string]string{"Origin": "https://cast.example", "Sec-Fetch-Site": "cross-site"}); got != want {
			t.Errorf("cast %t: the receiver's write -> %d %s", cast, res.StatusCode, res.Body)
		}
	}
}

func TestInternalErrorsHidden(t *testing.T) {
	t.Parallel()
	var deps Deps
	srv := newTestServerWith(t, func(d *Deps) { deps = *d })
	_ = deps.Conn.Close()
	res, err := http.Get(srv.URL + "/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusInternalServerError || strings.Contains(string(b), "sql") || strings.Contains(string(b), "closed") {
		t.Errorf("-> %d %s", res.StatusCode, b)
	}
}

// Behind a reverse proxy on this machine that is not in trusted proxies,
// every visitor arrives from 127.0.0.1. One visitor's failures must not
// lock out the others: the limits count the client the proxy names.
func TestSignInThrottledBehindUntrustedProxy(t *testing.T) {
	t.Parallel()
	srv := newTestServerWith(t, func(d *Deps) {
		admin, _ := netguard.Parse([]string{"local"})
		d.Net = netguard.New(nil, admin)
	})
	anon := &http.Client{}
	stranger := map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Proto": "https"}
	owner := map[string]string{"X-Forwarded-For": "198.51.100.7", "X-Forwarded-Proto": "https"}
	for range 6 {
		post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"guess123"}`, stranger)
	}
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, stranger); res.StatusCode != http.StatusTooManyRequests {
		t.Errorf("stranger after 6 guesses -> %d", res.StatusCode)
	}
	if res, body := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, owner); res.StatusCode != http.StatusOK {
		t.Errorf("owner behind the same proxy -> %d %s", res.StatusCode, body)
	}
	// TV pairing likewise: the stranger's starts use up only its own.
	for i := range 11 {
		res, _ := post(t, anon, srv.URL+"/api/auth/pair", `{"client":{"deviceId":"tv-1","name":"Test TV"}}`, stranger)
		if want := http.StatusOK; i == 10 {
			if res.StatusCode != http.StatusTooManyRequests {
				t.Errorf("stranger's 11th pairing -> %d", res.StatusCode)
			}
		} else if res.StatusCode != want {
			t.Fatalf("stranger's pairing %d -> %d", i+1, res.StatusCode)
		}
	}
	if res, body := post(t, anon, srv.URL+"/api/auth/pair", `{"client":{"deviceId":"tv-2","name":"Test TV"}}`, owner); res.StatusCode != http.StatusOK {
		t.Errorf("owner's pairing behind the same proxy -> %d %s", res.StatusCode, body)
	}
}

func TestSignInThrottledPerAddress(t *testing.T) {
	t.Parallel()
	srv := newTestServerWith(t, func(d *Deps) {
		trusted, _ := netguard.Parse([]string{"127.0.0.1", "::1"})
		d.Net = netguard.New(trusted, nil)
	})
	anon := &http.Client{}
	stranger := map[string]string{"X-Forwarded-For": "203.0.113.9"}
	for range 6 {
		post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"guess123"}`, stranger)
	}
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, stranger); res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
		t.Errorf("stranger after 6 guesses -> %d", res.StatusCode)
	}
	// The owner, at home, still signs in; over HTTPS the cookie is Secure.
	res, _ := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, map[string]string{"X-Forwarded-For": "198.51.100.7", "X-Forwarded-Proto": "https"})
	if res.StatusCode != http.StatusOK {
		t.Errorf("owner -> %d", res.StatusCode)
	}
	if c := res.Header.Get("Set-Cookie"); !strings.Contains(c, "Secure") || !strings.Contains(c, "HttpOnly") {
		t.Errorf("cookie over HTTPS = %q", c)
	}
}
