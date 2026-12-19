package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/recaptcha"
	"watchmymedia/server/internal/turnstile"
)

// Google's published reCAPTCHA v2 test keys, which pass every token, and a
// made-up secret the fake knows, which passes rcGoodToken only.
const (
	rcTestSite    = "6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI"
	rcTestSecret  = "6LeIxAcTAAAAAGG-vFI1TnRWxMZNFuojJ4WifJWe"
	rcKnownSite   = "6LsiteAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	rcKnownSecret = "6LsecretAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	rcGoodToken   = "a-token-from-the-checkbox"
)

// fakeGoogle answers like Google's siteverify. overQuota answers as Google
// does over its free limit without billing: success, with "Over free quota".
type fakeGoogle struct {
	mu        sync.Mutex
	ips       []string
	overQuota bool
	// held, when set, is told of each request, which then waits for
	// release.
	held, release chan struct{}
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	f.ips = append(f.ips, r.PostForm.Get("remoteip"))
	over := f.overQuota
	held, release := f.held, f.release
	f.mu.Unlock()
	if held != nil {
		held <- struct{}{}
		<-release
	}
	out := map[string]any{"success": false, "error-codes": []string{"invalid-input-response"}}
	switch secret := r.PostForm.Get("secret"); {
	case over:
		out = map[string]any{"success": true, "score": 0.9, "error-codes": []string{"Over free quota"}}
	case secret == rcTestSecret, secret == rcKnownSecret && r.PostForm.Get("response") == rcGoodToken:
		out = map[string]any{"success": true, "hostname": "localhost"}
	case secret == rcKnownSecret:
	default:
		out["error-codes"] = []string{"invalid-input-secret"}
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (f *fakeGoogle) setOverQuota(over bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.overQuota = over
}

func (f *fakeGoogle) lastIP() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.ips) == 0 {
		return ""
	}
	return f.ips[len(f.ips)-1]
}

func useRecaptcha(g *challenge.Gate, site, secret string) {
	g.Set(g.Provider(recaptcha.Name), site, secret)
}

func putSettings(t *testing.T, srv *testEnv, body string) (int, Settings, string) {
	t.Helper()
	res := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", body, nil)
	var s Settings
	_ = json.Unmarshal(res.Body, &s)
	return res.StatusCode, s, string(res.Body)
}

func TestRecaptchaSignIn(t *testing.T) {
	t.Parallel()
	srv, gate, _, google := newChallengeServer(t, func(d *Deps) {
		trusted, _ := netguard.Parse([]string{"127.0.0.1", "::1"})
		admin, _ := netguard.Parse([]string{"local"})
		d.Net = netguard.New(trusted, admin)
	})
	anon := &http.Client{}
	lan := map[string]string{"X-Forwarded-For": "192.168.1.5"}
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)

	// The browser is told which check to draw; apps still see turnstile.
	var st AuthStatus
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/auth/status", "", &st)
	if st.Challenge == nil || *st.Challenge != (ChallengeStatus{Provider: "recaptcha", SiteKey: rcKnownSite}) {
		t.Errorf("status challenge = %+v", st.Challenge)
	}
	if st.TurnstileSiteKey != "" {
		t.Errorf("Google's key offered as Cloudflare's: %q", st.TurnstileSiteKey)
	}
	var info ServerInfo
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/server", "", &info)
	if !info.Turnstile || info.Challenge != "recaptcha" {
		t.Errorf("server info = %+v", info)
	}

	if res, body := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, lan); res.StatusCode != http.StatusForbidden || !strings.Contains(body, "not a bot") {
		t.Errorf("no token -> %d %s", res.StatusCode, body)
	}
	good := `{"name":"admin","password":"password1","challengeToken":"` + rcGoodToken + `"}`
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", good, map[string]string{"X-Forwarded-For": "198.51.100.7"}); res.StatusCode != http.StatusOK {
		t.Errorf("with challengeToken -> %d", res.StatusCode)
	}
	if ip := google.lastIP(); ip != "198.51.100.7" {
		t.Errorf("remoteip = %q", ip)
	}
	// Released web pages send turnstileToken for whichever check is on.
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1","turnstileToken":"`+rcGoodToken+`"}`, lan); res.StatusCode != http.StatusOK {
		t.Errorf("with turnstileToken -> %d", res.StatusCode)
	}
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1","challengeToken":"made-up"}`, lan); res.StatusCode != http.StatusForbidden {
		t.Errorf("bad token -> %d", res.StatusCode)
	}
	// reCAPTCHA's tokens run longer than Turnstile's 2,048 characters.
	long := `{"name":"admin","password":"password1","challengeToken":"` + strings.Repeat("x", 3000) + `"}`
	if res, body := post(t, anon, srv.URL+"/api/auth/login", long, lan); res.StatusCode != http.StatusForbidden {
		t.Errorf("a 3,000-character token -> %d %s", res.StatusCode, body)
	}

	// Over Google's free limit every token "passes": sign-in fails closed,
	// in Google's words, and Settings says why until a check passes.
	google.setOverQuota(true)
	if res, body := post(t, anon, srv.URL+"/api/auth/login", good, lan); res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, "Google's free checks for this month are used up") {
		t.Errorf("over quota -> %d %s", res.StatusCode, body)
	}
	var s Settings
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings", "", &s)
	if c := s.Challenge; c == nil || !c.OverQuota || c.FreeChecks != 10000 || c.ChecksThisMonth == 0 {
		t.Errorf("settings while over quota = %+v", c)
	}
	var check TestResult
	doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/settings/challenge/check", `{"token":"`+rcGoodToken+`"}`, &check)
	if check.OK || !strings.HasPrefix(check.Message, "Google's free checks for this month are used up") {
		t.Errorf("Try it over quota = %+v", check)
	}
	google.setOverQuota(false)
	if res, _ := post(t, anon, srv.URL+"/api/auth/login", good, lan); res.StatusCode != http.StatusOK {
		t.Errorf("after billing -> %d", res.StatusCode)
	}
	s = Settings{}
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings", "", &s)
	if c := s.Challenge; c.OverQuota || c.ChecksThisMonth < 5 {
		t.Errorf("settings after a pass = %+v", c)
	}
	// Settings for clients that know only Turnstile: nothing of Google's.
	if s.Turnstile.Enabled || s.Turnstile.SiteKey != "" || s.Turnstile.SecretKeyHint != "" {
		t.Errorf("turnstile settings while reCAPTCHA is on = %+v", s.Turnstile)
	}
	// Try it, through the new route and the old one.
	for _, path := range []string{"/api/settings/challenge/check", "/api/settings/turnstile/check"} {
		if res := doJSON(t, srv.client, http.MethodPost, srv.URL+path, `{"token":"`+rcGoodToken+`"}`, &check); res.StatusCode != http.StatusOK || !check.OK || !strings.HasPrefix(check.Message, "Google accepted") {
			t.Errorf("%s -> %d %+v", path, res.StatusCode, check)
		}
	}
}

func TestRecaptchaSetup(t *testing.T) {
	t.Parallel()
	srv, gate, _, _ := newChallengeServer(t, nil)
	if err := srv.q.DeleteUser(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	anon := &http.Client{}
	if res, _ := post(t, anon, srv.URL+"/api/setup", `{"name":"owner","password":"password1","challengeToken":"made-up"}`, nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("setup with a bad token -> %d", res.StatusCode)
	}
	if res, _ := post(t, anon, srv.URL+"/api/setup", `{"name":"owner","password":"password1","turnstileToken":"`+rcGoodToken+`"}`, nil); res.StatusCode != http.StatusCreated {
		t.Errorf("setup with turnstileToken -> %d", res.StatusCode)
	}
}

// Switching checks writes the new pair and forgets the old in one write,
// once the new secret is accepted; until then the old check stays on.
func TestSwitchChallenge(t *testing.T) {
	t.Parallel()
	srv, gate, _, _ := newChallengeServer(t, nil)
	stored := func(key string) string {
		v, _ := srv.q.GetSetting(t.Context(), key)
		return v
	}
	tsOn := `{"challenge":{"provider":"turnstile","siteKey":"` + tsPassSite + `","secretKey":"` + tsPassSecret + `"}}`
	if code, s, body := putSettings(t, srv, tsOn); code != http.StatusOK || !s.Challenge.Enabled || s.Challenge.Provider != "turnstile" || !s.Turnstile.Enabled {
		t.Fatalf("Turnstile on -> %d %s", code, body)
	}

	// Refusals leave Turnstile on and its keys saved.
	for _, c := range []struct {
		name, body string
		code       int
		says       string
	}{
		{"an unknown secret", `{"challenge":{"provider":"recaptcha","siteKey":"` + rcKnownSite + `","secretKey":"6LnotarealsecretAAAAAAAAAAAAAAAAAAAAAAAA"}}`, 422, "refused by Google"},
		{"no secret, while another check is on", `{"challenge":{"provider":"recaptcha","siteKey":"` + rcKnownSite + `"}}`, 422, "enter the secret key too"},
		{"Turnstile's keys for reCAPTCHA", `{"challenge":{"provider":"recaptcha","siteKey":"` + tsPassSite + `","secretKey":"` + tsPassSecret + `"}}`, 422, "those look like Turnstile keys"},
		{"reCAPTCHA's keys for Turnstile", `{"challenge":{"provider":"turnstile","siteKey":"` + rcKnownSite + `","secretKey":"` + rcKnownSecret + `"}}`, 422, "those look like reCAPTCHA keys"},
		{"keys that aren't keys", `{"challenge":{"provider":"recaptcha","siteKey":"6Lshort","secretKey":"6Lshort"}}`, 422, "does not look like a reCAPTCHA key"},
		{"no check named", `{"challenge":{"siteKey":"` + rcKnownSite + `","secretKey":"` + rcKnownSecret + `"}}`, 422, "choose a check"},
		{"both fields", `{"turnstile":{"siteKey":""},"challenge":{"siteKey":""}}`, 422, "not both"},
	} {
		if code, _, body := putSettings(t, srv, c.body); code != c.code || !strings.Contains(body, c.says) {
			t.Errorf("%s -> %d %s", c.name, code, body)
		}
	}
	if p, _ := gate.On(); p == nil || p.Name() != "turnstile" || stored("auth.turnstile.site_key") != tsPassSite || stored("auth.recaptcha.site_key") != "" {
		t.Fatalf("a refused switch changed the check: %v", p)
	}

	// Turnstile to reCAPTCHA.
	rcOn := `{"challenge":{"provider":"recaptcha","siteKey":"` + rcKnownSite + `","secretKey":"` + rcKnownSecret + `"}}`
	code, s, body := putSettings(t, srv, rcOn)
	if code != http.StatusOK || s.Challenge.Provider != "recaptcha" || !s.Challenge.Enabled || s.Challenge.SecretKeyHint != "…AAAA" || s.Challenge.FreeChecks != 10000 {
		t.Fatalf("switch to reCAPTCHA -> %d %s", code, body)
	}
	if stored("auth.recaptcha.site_key") != rcKnownSite || stored("auth.recaptcha.secret_key") != rcKnownSecret || stored("auth.turnstile.site_key") != "" || stored("auth.turnstile.secret_key") != "" {
		t.Error("Turnstile's keys kept after switching")
	}
	if s.Turnstile.Enabled || s.Turnstile.SiteKey != "" {
		t.Errorf("turnstile settings = %+v", s.Turnstile)
	}
	if strings.Contains(body, rcKnownSecret) {
		t.Error("settings expose the secret key")
	}
	// Change keys keeps the saved secret when only the site key changes.
	if code, s, body := putSettings(t, srv, `{"challenge":{"provider":"recaptcha","siteKey":"`+rcTestSite+`"}}`); code != http.StatusOK || s.Challenge.SiteKey != rcTestSite || s.Challenge.SecretKeyHint != "…AAAA" {
		t.Errorf("site key only -> %d %s", code, body)
	}

	// And back, through the field released clients send.
	if code, s, body := putSettings(t, srv, `{"turnstile":{"siteKey":"`+tsPassSite+`","secretKey":"`+tsPassSecret+`"}}`); code != http.StatusOK || s.Challenge.Provider != "turnstile" || !s.Turnstile.Enabled {
		t.Fatalf("switch back -> %d %s", code, body)
	}
	if stored("auth.recaptcha.site_key") != "" || stored("auth.recaptcha.secret_key") != "" || stored("auth.turnstile.site_key") != tsPassSite {
		t.Error("reCAPTCHA's keys kept after switching back")
	}

	// Off, whichever check is on.
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	if code, s, body := putSettings(t, srv, `{"challenge":{"siteKey":""}}`); code != http.StatusOK || s.Challenge.Enabled || s.Challenge.Provider != "" || gate.Required() {
		t.Errorf("turn off -> %d %s", code, body)
	}
}

func TestChallengeKeysFromConfig(t *testing.T) {
	t.Parallel()
	srv, gate, _, _ := newChallengeServer(t, func(d *Deps) { d.Challenge.Fixed = true })
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	for _, body := range []string{`{"challenge":{"siteKey":""}}`, `{"turnstile":{"siteKey":""}}`, `{"challenge":{"provider":"turnstile","siteKey":"` + tsPassSite + `","secretKey":"` + tsPassSecret + `"}}`} {
		if code, _, res := putSettings(t, srv, body); code != http.StatusConflict || !strings.Contains(res, "(auth.recaptcha)") {
			t.Errorf("%s -> %d %s", body, code, res)
		}
	}
	var s Settings
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings", "", &s)
	if c := s.Challenge; !c.FromConfig || !c.Enabled || c.Provider != "recaptcha" || !s.Turnstile.FromConfig {
		t.Errorf("settings = %+v %+v", c, s.Turnstile)
	}
}

// The web app's policy lets in only the check that is on.
func TestChallengeContentSecurityPolicy(t *testing.T) {
	t.Parallel()
	srv, gate, _, _ := newChallengeServer(t, nil)
	csp := func() string {
		return doJSON(t, srv.client, http.MethodGet, srv.URL+"/", "", nil).Header.Get("Content-Security-Policy")
	}
	for _, c := range []struct {
		name    string
		set     func()
		has     []string
		hasNot  []string
		connect string
	}{
		{"off", func() { gate.Set(nil, "", "") }, nil, []string{"cloudflare", "google.com", "gstatic.com/recaptcha"}, "connect-src 'self';"},
		{"Turnstile", func() { useTurnstile(gate, tsPassSecret) },
			[]string{"script-src 'self' 'wasm-unsafe-eval' https://challenges.cloudflare.com;", "frame-src https://challenges.cloudflare.com "},
			[]string{"google.com"}, "connect-src 'self';"},
		{"reCAPTCHA", func() { useRecaptcha(gate, rcKnownSite, rcKnownSecret) },
			[]string{"script-src 'self' 'wasm-unsafe-eval' https://www.google.com/recaptcha/ https://www.gstatic.com/recaptcha/;", "frame-src https://www.google.com/recaptcha/ https://recaptcha.google.com/recaptcha/ "},
			[]string{"cloudflare"}, "connect-src 'self' https://www.google.com/recaptcha/;"},
	} {
		c.set()
		got := csp()
		for _, want := range append(c.has, c.connect) {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in %q", c.name, want, got)
			}
		}
		for _, not := range c.hasNot {
			if strings.Contains(got, not) {
				t.Errorf("%s: %q in %q", c.name, not, got)
			}
		}
	}
}

// Turned off in config, the saved check's origins are left out too.
func TestChallengeDisabledContentSecurityPolicy(t *testing.T) {
	t.Parallel()
	srv, gate, _, _ := newChallengeServer(t, func(d *Deps) { d.Challenge.Disabled = true })
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	if got := doJSON(t, srv.client, http.MethodGet, srv.URL+"/", "", nil).Header.Get("Content-Security-Policy"); strings.Contains(got, "google.com") {
		t.Errorf("disabled: %q", got)
	}
	var st AuthStatus
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/auth/status", "", &st)
	if st.Challenge != nil {
		t.Errorf("disabled, the sign-in page is told to show %+v", st.Challenge)
	}
}

// The policy for each check beside the others the page may need.
func TestContentSecurityPolicyChecks(t *testing.T) {
	t.Parallel()
	google := recaptcha.New(nil).Sources()
	cloudflare := turnstile.New().Sources()
	if got := contentSecurityPolicy(google, true, true); !strings.Contains(got, "script-src 'self' 'wasm-unsafe-eval' https://www.google.com/recaptcha/ https://www.gstatic.com/recaptcha/ www.gstatic.com;") ||
		!strings.Contains(got, "frame-src https://www.google.com/recaptcha/ https://recaptcha.google.com/recaptcha/ https://www.youtube-nocookie.com watchmymedia-worker:;") {
		t.Errorf("reCAPTCHA with casting and YouTube: %q", got)
	}
	if got := contentSecurityPolicy(cloudflare, false, false); strings.Count(got, "frame-src") != 1 || !strings.Contains(got, "connect-src 'self';") {
		t.Errorf("Turnstile: %q", got)
	}
}

// Try it tells the provider the visitor's address as sign-in does: none for
// an admin behind a proxy the server doesn't trust. It sent the proxy's
// own address as the visitor's (the review of 2026-11-29).
func TestTryItSendsNoProxyAddress(t *testing.T) {
	t.Parallel()
	srv, gate, _, google := newChallengeServer(t, func(d *Deps) {
		admin, _ := netguard.Parse([]string{"local"})
		d.Net = netguard.New(nil, admin)
	})
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	viaProxy := []string{"X-Forwarded-For", "203.0.113.9", "X-Forwarded-Proto", "https"}
	var check TestResult
	if res := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/settings/challenge/check", `{"token":"`+rcGoodToken+`"}`, &check, viaProxy...); res.StatusCode != http.StatusOK || !check.OK {
		t.Fatalf("Try it -> %d %+v", res.StatusCode, check)
	}
	if ip := google.lastIP(); ip != "" {
		t.Errorf("Try it sent remoteip %q, want none", ip)
	}
	// Directly, the visitor's own address is sent.
	if res := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/settings/challenge/check", `{"token":"`+rcGoodToken+`"}`, &check); res.StatusCode != http.StatusOK || !check.OK {
		t.Fatalf("Try it directly -> %d %+v", res.StatusCode, check)
	}
	if ip := google.lastIP(); ip != "127.0.0.1" {
		t.Errorf("Try it directly sent remoteip %q", ip)
	}
}

// A token the provider rejects is logged with its codes, which is how a
// site key for another site shows; nothing was logged before.
func TestRejectedCheckIsLogged(t *testing.T) {
	t.Parallel()
	logs := &syncBuffer{}
	srv, gate, _, _ := newChallengeServer(t, func(d *Deps) {
		d.Log = slog.New(slog.NewTextHandler(logs, nil))
	})
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	if res, _ := post(t, &http.Client{}, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1","challengeToken":"a-token-google-rejects"}`, nil); res.StatusCode != http.StatusForbidden {
		t.Fatalf("rejected token -> %d", res.StatusCode)
	}
	if got := logs.String(); !strings.Contains(got, "level=INFO") || !strings.Contains(got, "sign-in check did not pass") || !strings.Contains(got, "invalid-input-response") || !strings.Contains(got, "ip=127.0.0.1") {
		t.Errorf("log:\n%s", got)
	}
}

func (f *fakeGoogle) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.ips)
}

// Junk sent as a token, from one client naming a new address in each
// request, spent one of Google's free checks every time: 300 of 300 (the
// review of 2026-11-29). What isn't shaped like a token is not sent; what
// is counts against the client, and all of its proxy's clients together,
// so the rest wait. (Past most of the month's checks, a ceiling for the
// whole server applies too: auth's TestRejectedChecksCeiling.)
func TestJunkTokensSpendFewChecks(t *testing.T) {
	t.Parallel()
	send := func(srv *testEnv, token func(i int) string) map[int]int {
		statuses := map[int]int{}
		for i := range 300 {
			h := map[string]string{"X-Forwarded-For": fmt.Sprintf("198.51.%d.%d", i/250, i%250+1)}
			res, _ := post(t, &http.Client{}, srv.URL+"/api/auth/login", fmt.Sprintf(`{"name":"n%d","password":"password1","challengeToken":"%s"}`, i, token(i)), h)
			statuses[res.StatusCode]++
		}
		return statuses
	}

	srv, gate, _, google := newChallengeServer(t, nil)
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	if statuses := send(srv, func(int) string { return "junk" }); google.calls() != 0 {
		t.Errorf("%d junk tokens reached Google (%v)", google.calls(), statuses)
	}

	srv, gate, _, google = newChallengeServer(t, nil)
	useRecaptcha(gate, rcKnownSite, rcKnownSecret)
	statuses := send(srv, func(i int) string { return fmt.Sprintf("a-token-google-rejects-%d", i) })
	// The proxy's clients share five clients' 21 a day.
	if n := google.calls(); n > 5*21 || statuses[http.StatusTooManyRequests] < 300-5*21 {
		t.Errorf("%d shaped junk tokens reached Google: %v", n, statuses)
	}
	// The household, at home, still signs in.
	if res, body := post(t, &http.Client{}, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1","challengeToken":"`+rcGoodToken+`"}`, nil); res.StatusCode != http.StatusOK {
		t.Errorf("at home -> %d %s", res.StatusCode, body)
	}
}

// Changes of sign-in protection are made one at a time: while one waits on
// Google to check its secret, another waits for it. Two at once could
// leave Settings with one check's keys and the other in force (the review
// of 2026-11-29).
func TestChallengeChangesOneAtATime(t *testing.T) {
	t.Parallel()
	srv, gate, cloudflare, google := newChallengeServer(t, nil)
	held, release := make(chan struct{}, 1), make(chan struct{})
	google.mu.Lock()
	google.held, google.release = held, release
	google.mu.Unlock()
	first := make(chan int, 1)
	go func() {
		code, _, _ := putSettings(t, srv, `{"challenge":{"provider":"recaptcha","siteKey":"`+rcKnownSite+`","secretKey":"`+rcKnownSecret+`"}}`)
		first <- code
	}()
	<-held // the first change is asking Google about its secret

	// A second change, meanwhile, waits for it: it doesn't even reach
	// Cloudflare before giving up.
	quick := &http.Client{Transport: srv.client.Transport, Jar: srv.client.Jar, Timeout: 500 * time.Millisecond}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, srv.URL+"/api/settings", strings.NewReader(`{"challenge":{"provider":"turnstile","siteKey":"`+tsPassSite+`","secretKey":"`+tsPassSecret+`"}}`))
	req.Header.Set("Content-Type", "application/json")
	if res, err := quick.Do(req); err == nil {
		_ = res.Body.Close()
		t.Errorf("a second change went ahead beside the first: %d", res.StatusCode)
	}
	cloudflare.mu.Lock()
	asked := len(cloudflare.ips)
	cloudflare.mu.Unlock()
	if asked != 0 {
		t.Errorf("the second change asked Cloudflare %d times", asked)
	}
	close(release)
	if code := <-first; code != http.StatusOK {
		t.Fatalf("the first change -> %d", code)
	}
	if p, _ := gate.On(); p == nil || p.Name() != "recaptcha" {
		t.Errorf("in force: %v", p)
	}
}
