package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"testing"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/passkey/passkeytest"
)

const (
	pkOrigin = "https://media.example.com"
	pkSite   = "media.example.com"
)

// pkEnv is a test server reached at https://media.example.com, as a
// browser there would reach it, with the accounts admin (signed in) and
// alex.
type pkEnv struct {
	*testEnv
	auth *auth.Service
	log  *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newPasskeyServer(t *testing.T, adjust func(*Deps)) *pkEnv {
	t.Helper()
	env := &pkEnv{log: &syncBuffer{}}
	env.testEnv = newTestServerWith(t, func(d *Deps) {
		env.auth = d.Auth
		d.Log = slog.New(slog.NewTextHandler(env.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
		if adjust != nil {
			adjust(d)
		}
	})
	if _, err := env.q.CreateUser(t.Context(), db.CreateUserParams{Name: "alex", PasswordHash: adminHash()}); err != nil {
		t.Fatal(err)
	}
	return env
}

// browser is a new browser signed in as name, or signed out for "".
func (e *pkEnv) browser(t *testing.T, name string) *http.Client {
	t.Helper()
	// Server.Client is one client for all callers; each browser needs its
	// own cookies.
	c := &http.Client{Transport: e.Client().Transport}
	c.Jar, _ = cookiejar.New(nil)
	if name == "" {
		return c
	}
	u, err := e.q.GetUserByName(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.auth.CreateSession(t.Context(), u.ID, auth.Client{Kind: auth.KindBrowser, Name: "Safari on Mac"})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.URL, nil)
	c.Jar.SetCookies(req.URL, []*http.Cookie{{Name: auth.CookieName, Value: g.Token, Path: "/"}}) //nolint:gosec // plain HTTP test server
	return c
}

// call sends a request as a page at origin would: the same site, its
// Origin, and its Host. origin "" sends none, as an app does.
func (e *pkEnv) call(t *testing.T, c *http.Client, method, path string, body any, origin string, header ...string) reply {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Host = strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	} else {
		req.Host = pkSite
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/605.1.15")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	// The client looks cookies up by Host, which is the page's address
	// here, not the test server's: keep them under the server's.
	base := req.URL.ResolveReference(&url.URL{Path: "/"})
	for _, ck := range c.Jar.Cookies(base) {
		req.AddCookie(ck)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	c.Jar.SetCookies(base, res.Cookies())
	b, _ := io.ReadAll(res.Body)
	return reply{StatusCode: res.StatusCode, Header: res.Header, Body: b}
}

func (e *pkEnv) want(t *testing.T, r reply, status int) map[string]any {
	t.Helper()
	if r.StatusCode != status {
		t.Fatalf("status %d, want %d: %s", r.StatusCode, status, r.Body)
	}
	var out map[string]any
	if len(r.Body) > 0 {
		_ = json.Unmarshal(r.Body, &out)
	}
	return out
}

func (e *pkEnv) confirm(t *testing.T, c *http.Client) {
	t.Helper()
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, pkOrigin), http.StatusNoContent)
}

// add adds a passkey to the account c is signed in to, from a.
func (e *pkEnv) add(t *testing.T, c *http.Client, a *passkeytest.Authenticator, name string) map[string]any {
	t.Helper()
	opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkeys/options", nil, a.Origin), http.StatusOK)
	cred, err := a.Create(opts["publicKey"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"ceremony": opts["ceremony"], "credential": cred}
	if name != "" {
		body["name"] = name
	}
	return e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkeys", body, a.Origin), http.StatusCreated)
}

// signIn signs a new browser in with a passkey from a, returning the reply.
func (e *pkEnv) signIn(t *testing.T, c *http.Client, a *passkeytest.Authenticator) reply {
	t.Helper()
	return e.signInWith(t, c, a, nil)
}

// signInWith signs in as signIn does, with fields added to the body.
func (e *pkEnv) signInWith(t *testing.T, c *http.Client, a *passkeytest.Authenticator, fields map[string]any) reply {
	t.Helper()
	opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, a.Origin), http.StatusOK)
	cred, err := a.Get(opts["publicKey"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"ceremony": opts["ceremony"], "credential": cred}
	maps.Copy(body, fields)
	return e.call(t, c, http.MethodPost, "/api/auth/passkey/login", body, a.Origin)
}

func newAuthenticator() *passkeytest.Authenticator {
	return &passkeytest.Authenticator{Origin: pkOrigin, RPID: pkSite}
}

func TestPasskeyAddAndSignIn(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin := e.browser(t, "admin")
	a := newAuthenticator()

	// Adding needs who you are confirmed on this sign-in, at home too, and
	// answers with the problem type that opens the web's dialog.
	r := e.call(t, admin, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin)
	if body := e.want(t, r, http.StatusForbidden); body["type"] != confirmPasswordType {
		t.Fatalf("type %v, want %s", body["type"], confirmPasswordType)
	}
	// Before any passkey, the site has none.
	if got := e.want(t, e.call(t, e.browser(t, ""), http.MethodGet, "/api/server", nil, ""), http.StatusOK); got["passkeys"] == true {
		t.Fatal("the server says it has passkeys before any was added")
	}

	e.confirm(t, admin)
	p := e.add(t, admin, a, "")
	if p["name"] != "Safari on macOS" || p["site"] != pkSite || p["here"] != true || p["synced"] != false || p["credentialId"] == "" {
		t.Fatalf("passkey %v", p)
	}

	// The probe apps read, and the web's status, now say so, at this
	// address only, and only where a browser could use one: over HTTPS
	// (here through a proxy on this machine), not plain HTTP, where the
	// Host is whatever the caller names.
	https := []string{"X-Forwarded-For", "192.168.1.5", "X-Forwarded-Proto", "https"}
	if got := e.want(t, e.call(t, e.browser(t, ""), http.MethodGet, "/api/server", nil, "", https...), http.StatusOK); got["passkeys"] != true {
		t.Fatalf("server %v", got)
	}
	if got := e.want(t, e.call(t, e.browser(t, ""), http.MethodGet, "/api/server", nil, ""), http.StatusOK); got["passkeys"] == true {
		t.Fatalf("over plain HTTP the server says it has passkeys: %v", got)
	}
	if got := e.want(t, e.call(t, e.browser(t, ""), http.MethodGet, "/api/auth/status", nil, pkOrigin, https...), http.StatusOK); got["passkeys"] != true {
		t.Fatalf("status %v", got)
	}
	if got := e.want(t, e.call(t, e.browser(t, ""), http.MethodGet, "/api/auth/status", nil, "https://other.example.com"), http.StatusOK); got["passkeys"] == true {
		t.Fatalf("another address says it has passkeys: %v", got)
	}

	// The options are the same for everyone: no account, no passkeys named.
	stranger := e.browser(t, "")
	opts := e.want(t, e.call(t, stranger, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
	pk := opts["publicKey"].(map[string]any)
	if allowed, _ := pk["allowCredentials"].([]any); len(allowed) != 0 {
		t.Fatalf("sign-in options name passkeys: %v", pk)
	}
	if pk["rpId"] != pkSite {
		t.Fatalf("rpId %v", pk["rpId"])
	}

	// A new browser signs in with it, as a password sign-in does: a cookie,
	// a browser's session, no token in the body.
	browser := e.browser(t, "")
	in := e.want(t, e.signIn(t, browser, a), http.StatusOK)
	if in["name"] != "admin" || in["token"] != nil {
		t.Fatalf("sign-in %v", in)
	}
	me := e.want(t, e.call(t, browser, http.MethodGet, "/api/auth/me", nil, pkOrigin), http.StatusOK)
	if me["name"] != "admin" {
		t.Fatalf("me %v", me)
	}
	list := e.want(t, e.call(t, admin, http.MethodGet, "/api/auth/passkeys", nil, pkOrigin), http.StatusOK)
	items := list["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["lastUsedAt"] == nil || list["max"] != float64(auth.MaxPasskeys) {
		t.Fatalf("list %v", list)
	}
	status := e.want(t, e.call(t, admin, http.MethodGet, "/api/auth/status", nil, pkOrigin), http.StatusOK)
	if status["passkeysHere"] != float64(1) || status["confirmedWith"] != "password" || status["passkeysOn"] != true {
		t.Fatalf("status %v", status)
	}

	// The log says who and where, never the passkey's key or ID.
	logs := e.log.String()
	if !strings.Contains(logs, "passkey added") || !strings.Contains(logs, "passkey sign-in") {
		t.Fatalf("log lacks passkey lines:\n%s", logs)
	}
	id := items[0].(map[string]any)["id"].(string)
	row, err := e.q.GetUserPasskey(t.Context(), db.GetUserPasskeyParams{PublicID: id, UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range [][]byte{row.CredentialID, row.PublicKey} {
		if strings.Contains(logs, base64.RawURLEncoding.EncodeToString(secret)) || strings.Contains(logs, fmt.Sprintf("%x", secret)) {
			t.Fatal("the log holds a passkey's ID or key")
		}
	}
}

func TestPasskeyRepliesWorkOnce(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin := e.browser(t, "admin")
	a := newAuthenticator()
	e.confirm(t, admin)
	e.add(t, admin, a, "")

	c := e.browser(t, "")
	opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
	cred, err := a.Get(opts["publicKey"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"ceremony": opts["ceremony"], "credential": cred}
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/login", body, pkOrigin), http.StatusOK)
	e.want(t, e.call(t, e.browser(t, ""), http.MethodPost, "/api/auth/passkey/login", body, pkOrigin), http.StatusConflict)

	// Options for signing in don't add a passkey, and one sign-in's
	// options for adding don't finish another's.
	opts = e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
	made, err := a.Create(map[string]any{"rp": map[string]any{"id": pkSite}, "user": map[string]any{"id": "AAAA"}, "challenge": opts["publicKey"].(map[string]any)["challenge"]})
	if err != nil {
		t.Fatal(err)
	}
	e.want(t, e.call(t, admin, http.MethodPost, "/api/auth/passkeys", map[string]any{"ceremony": opts["ceremony"], "credential": made}, pkOrigin), http.StatusConflict)

	other := e.browser(t, "admin")
	e.confirm(t, other)
	opts = e.want(t, e.call(t, admin, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusOK)
	b := newAuthenticator()
	made, err = b.Create(opts["publicKey"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	e.want(t, e.call(t, other, http.MethodPost, "/api/auth/passkeys", map[string]any{"ceremony": opts["ceremony"], "credential": made}, pkOrigin), http.StatusConflict)
}

func TestPasskeyBelongsToItsSite(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin := e.browser(t, "admin")
	a := newAuthenticator()
	e.confirm(t, admin)
	e.add(t, admin, a, "")

	// The same passkey offered at another address of the same server.
	c := e.browser(t, "")
	opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, "https://old.example.net"), http.StatusOK)
	a.Origin, a.RPID = "https://old.example.net", "old.example.net"
	cred, err := a.GetWith(pkSite, opts["publicKey"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/login", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, "https://old.example.net"), http.StatusUnauthorized)

	// Addresses where browsers allow no passkey, and a request with no
	// Origin, as an app or a script sends.
	// A name of one label, which the WebAuthn library refuses as a site,
	// is the same answer, not a 500.
	for _, o := range []string{"http://media.example.com", "https://192.168.1.20:27587", "http://192.168.1.20:27587", "https://[fd00::1]", "https://nas", "https://nas:8443"} {
		e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, o), http.StatusUnprocessableEntity)
	}
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, ""), http.StatusUnprocessableEntity)
	// http://localhost is allowed, as browsers allow it.
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, "http://localhost:27587"), http.StatusOK)
}

func TestPasskeySignsInOnlyItsOwner(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin, alex := e.browser(t, "admin"), e.browser(t, "alex")
	a, b := newAuthenticator(), newAuthenticator()
	e.confirm(t, admin)
	e.add(t, admin, a, "")
	e.want(t, e.call(t, alex, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, pkOrigin), http.StatusNoContent)
	e.add(t, alex, b, "")

	// Alex's passkey with the admin's handle put in its place.
	adminHandle, err := e.q.GetPasskeyHandle(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	c := e.browser(t, "")
	opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
	cred, err := b.Get(opts["publicKey"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	cred["response"].(map[string]any)["userHandle"] = base64.RawURLEncoding.EncodeToString(adminHandle)
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/login", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin), http.StatusUnauthorized)

	// A bad signature gets the same answer as an unknown passkey.
	opts = e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
	cred, _ = b.Get(opts["publicKey"].(map[string]any))
	cred["response"].(map[string]any)["signature"] = base64.RawURLEncoding.EncodeToString([]byte("not a signature"))
	bad := e.call(t, c, http.MethodPost, "/api/auth/passkey/login", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin)
	unknown := newAuthenticator()
	if _, err := unknown.Create(map[string]any{"rp": map[string]any{"id": pkSite}, "user": map[string]any{"id": "AAAA"}, "challenge": "AAAA"}); err != nil {
		t.Fatal(err)
	}
	opts = e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
	cred, _ = unknown.Get(opts["publicKey"].(map[string]any))
	stranger := e.call(t, c, http.MethodPost, "/api/auth/passkey/login", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin)
	// The same words; the type says only whether the browser may forget
	// the passkey.
	badBody, strangerBody := e.want(t, bad, http.StatusUnauthorized), e.want(t, stranger, http.StatusUnauthorized)
	if badBody["detail"] != strangerBody["detail"] || badBody["type"] != passkeyRefusedType || strangerBody["type"] != passkeyUnknownType {
		t.Fatalf("bad signature %s, unknown passkey %s", bad.Body, stranger.Body)
	}
}

// A device's token neither adds, renames nor removes a passkey: renaming
// was let through (the review of 2026-11-29).
func TestPasskeyOnlyFromABrowser(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin := e.browser(t, "admin")
	e.confirm(t, admin)
	id := e.add(t, admin, newAuthenticator(), "Phone")["id"].(string)
	token := deviceToken(t, e.testEnv, e.auth, "admin")
	tv := e.browser(t, "")
	auth := []string{"Authorization", "Bearer " + token}
	e.want(t, e.call(t, tv, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, pkOrigin, auth...), http.StatusNoContent)
	e.want(t, e.call(t, tv, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin, auth...), http.StatusForbidden)
	e.want(t, e.call(t, tv, http.MethodPatch, "/api/auth/passkeys/"+id, map[string]any{"name": "renamed by a TV"}, "", auth...), http.StatusForbidden)
	e.want(t, e.call(t, tv, http.MethodDelete, "/api/auth/passkeys/"+id, nil, "", auth...), http.StatusForbidden)
	if list := e.want(t, e.call(t, admin, http.MethodGet, "/api/auth/passkeys", nil, pkOrigin), http.StatusOK); list["items"].([]any)[0].(map[string]any)["name"] != "Phone" {
		t.Errorf("list %v", list)
	}
}

func TestPasskeyConfirmAndChangePassword(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin := e.browser(t, "admin")
	a := newAuthenticator()
	e.confirm(t, admin)
	e.add(t, admin, a, "")

	// A fresh sign-in, by passkey, that forgot its password.
	c := e.browser(t, "")
	e.want(t, e.signIn(t, c, a), http.StatusOK)
	e.want(t, e.call(t, c, http.MethodPut, "/api/auth/password", map[string]any{"new": "a-new-password"}, pkOrigin), http.StatusUnauthorized)

	// A passkey that asks for no fingerprint, face or PIN doesn't confirm.
	confirmWith := func(a *passkeytest.Authenticator) reply {
		opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/confirm/passkey/options", nil, pkOrigin), http.StatusOK)
		if pk := opts["publicKey"].(map[string]any); pk["userVerification"] != "required" || len(pk["allowCredentials"].([]any)) != 1 {
			t.Fatalf("confirm options %v", pk)
		}
		cred, err := a.Get(opts["publicKey"].(map[string]any))
		if err != nil {
			t.Fatal(err)
		}
		return e.call(t, c, http.MethodPost, "/api/auth/confirm/passkey", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin)
	}
	a.Unverified = true
	e.want(t, confirmWith(a), http.StatusUnprocessableEntity)
	a.Unverified = false
	e.want(t, confirmWith(a), http.StatusNoContent)
	if got := e.want(t, e.call(t, c, http.MethodGet, "/api/auth/status", nil, pkOrigin), http.StatusOK); got["confirmedWith"] != "passkey" {
		t.Fatalf("status %v", got)
	}

	// Now the current password isn't needed, and the passkeys stay.
	e.want(t, e.call(t, c, http.MethodPut, "/api/auth/password", map[string]any{"new": "a-new-password"}, pkOrigin), http.StatusNoContent)
	e.want(t, e.call(t, e.browser(t, ""), http.MethodPost, "/api/auth/login", map[string]any{"name": "admin", "password": "a-new-password"}, pkOrigin), http.StatusOK)
	e.want(t, e.signIn(t, e.browser(t, ""), a), http.StatusOK)

	// A password confirmation doesn't stand in for the current password.
	other := e.browser(t, "admin")
	e.want(t, e.call(t, other, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "a-new-password"}, pkOrigin), http.StatusNoContent)
	e.want(t, e.call(t, other, http.MethodPut, "/api/auth/password", map[string]any{"new": "another-password"}, pkOrigin), http.StatusUnauthorized)
}

func TestPasskeyAdminReset(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin, alex := e.browser(t, "admin"), e.browser(t, "alex")
	a := newAuthenticator()
	e.want(t, e.call(t, alex, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, pkOrigin), http.StatusNoContent)
	e.add(t, alex, a, "Alex's phone")
	alexRow, _ := e.q.GetUserByName(t.Context(), "alex")

	users := e.want(t, e.call(t, admin, http.MethodGet, "/api/users", nil, pkOrigin), http.StatusOK)
	for _, u := range users["items"].([]any) {
		u := u.(map[string]any)
		if want := map[string]float64{"alex": 1}[u["name"].(string)]; (u["passkeys"] == nil && want != 0) || (u["passkeys"] != nil && u["passkeys"] != want) {
			t.Fatalf("user %v", u)
		}
	}

	// A reset without removePasskeys keeps them; with it, they stop.
	path := fmt.Sprintf("/api/users/%d/password", alexRow.ID)
	e.want(t, e.call(t, admin, http.MethodPut, path, map[string]any{"password": "reset-password-1"}, pkOrigin), http.StatusNoContent)
	e.want(t, e.signIn(t, e.browser(t, ""), a), http.StatusOK)
	e.want(t, e.call(t, admin, http.MethodPut, path, map[string]any{"password": "reset-password-2", "removePasskeys": true}, pkOrigin), http.StatusNoContent)
	e.want(t, e.signIn(t, e.browser(t, ""), a), http.StatusUnauthorized)
	if got := e.want(t, e.call(t, e.browser(t, ""), http.MethodGet, "/api/server", nil, ""), http.StatusOK); got["passkeys"] == true {
		t.Fatal("the server still says it has passkeys after the last was removed")
	}

	// Remove someone's passkeys: admins only, never their own this way.
	alex = e.browser(t, "alex")
	e.want(t, e.call(t, alex, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "reset-password-2"}, pkOrigin), http.StatusNoContent)
	e.add(t, alex, a, "")
	e.want(t, e.call(t, alex, http.MethodDelete, fmt.Sprintf("/api/users/%d/passkeys", alexRow.ID), nil, pkOrigin), http.StatusForbidden)
	e.want(t, e.call(t, admin, http.MethodDelete, "/api/users/1/passkeys", nil, pkOrigin), http.StatusConflict)
	e.want(t, e.call(t, admin, http.MethodDelete, fmt.Sprintf("/api/users/%d/passkeys", alexRow.ID), nil, pkOrigin), http.StatusNoContent)
	e.want(t, e.signIn(t, e.browser(t, ""), a), http.StatusUnauthorized)
}

func TestPasskeyRenameRemoveAndLimit(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin, alex := e.browser(t, "admin"), e.browser(t, "alex")
	e.confirm(t, admin)
	a := newAuthenticator()
	id := e.add(t, admin, a, "")["id"].(string)

	renamed := e.want(t, e.call(t, admin, http.MethodPatch, "/api/auth/passkeys/"+id, map[string]any{"name": "Robin's MacBook"}, pkOrigin), http.StatusOK)
	if renamed["name"] != "Robin's MacBook" {
		t.Fatalf("renamed %v", renamed)
	}
	// Someone else's passkey is not found, whoever asks.
	e.want(t, e.call(t, alex, http.MethodPatch, "/api/auth/passkeys/"+id, map[string]any{"name": "Mine"}, pkOrigin), http.StatusNotFound)
	e.want(t, e.call(t, alex, http.MethodDelete, "/api/auth/passkeys/"+id, nil, pkOrigin), http.StatusNotFound)

	e.want(t, e.call(t, admin, http.MethodDelete, "/api/auth/passkeys/"+id, nil, pkOrigin), http.StatusNoContent)
	e.want(t, e.signIn(t, e.browser(t, ""), a), http.StatusUnauthorized)
	// Removing a passkey ends every confirmation of the account's, which
	// that passkey may have made.
	e.want(t, e.call(t, admin, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusForbidden)
	e.confirm(t, admin)

	// An authenticator that already holds one for this account here is
	// told so by the options, as browsers are.
	b := newAuthenticator()
	e.add(t, admin, b, "")
	opts := e.want(t, e.call(t, admin, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusOK)
	if _, err := b.Create(opts["publicKey"].(map[string]any)); !errors.Is(err, passkeytest.ErrExcluded) {
		t.Fatalf("create with a passkey already here: %v", err)
	}

	for range auth.MaxPasskeys - 1 {
		e.add(t, admin, newAuthenticator(), "")
	}
	e.want(t, e.call(t, admin, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusConflict)
}

func TestPasskeysOff(t *testing.T) {
	e := newPasskeyServer(t, func(d *Deps) { d.Auth.SetPasskeysOff(true) })
	c := e.browser(t, "")
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusNotFound)
	if got := e.want(t, e.call(t, c, http.MethodGet, "/api/server", nil, ""), http.StatusOK); got["passkeys"] == true {
		t.Fatal("passkeys while off")
	}
	if got := e.want(t, e.call(t, c, http.MethodGet, "/api/auth/status", nil, pkOrigin), http.StatusOK); got["passkeysOn"] == true {
		t.Fatal("status says passkeys are on while off")
	}
}

func TestPasskeyStartsThrottled(t *testing.T) {
	e := newPasskeyServer(t, nil)
	c := e.browser(t, "")
	for i := range 60 {
		if r := e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin); r.StatusCode != http.StatusOK {
			t.Fatalf("start %d: %d %s", i, r.StatusCode, r.Body)
		}
	}
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusTooManyRequests)
}

// A passkey belongs to its host name, so the browser offers it on every
// port there; it answers only for the address it was made at. One made at
// https://media.example.com signed in, confirmed and changed the password
// from a page at :8443 (the review of 2026-11-29).
func TestPasskeyAnswersOnlyForItsOrigin(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin := e.browser(t, "admin")
	a := newAuthenticator()
	e.confirm(t, admin)
	e.add(t, admin, a, "")

	const other = "https://media.example.com:8443"
	a.Origin = other // the browser is on the other port; the host name is the same
	c := e.browser(t, "")
	e.want(t, e.signIn(t, c, a), http.StatusUnauthorized)

	// Signed in with the password there, the passkey doesn't stand in for
	// it: there is none to confirm with at that address.
	signedIn := e.browser(t, "admin")
	e.want(t, e.call(t, signedIn, http.MethodPost, "/api/auth/confirm/passkey/options", nil, other), http.StatusNotFound)
	e.want(t, e.call(t, signedIn, http.MethodPut, "/api/auth/password", map[string]any{"new": "a-new-password-1"}, other), http.StatusUnauthorized)

	// Options for its own address, answered from the other port, don't
	// confirm either.
	opts := e.want(t, e.call(t, signedIn, http.MethodPost, "/api/auth/confirm/passkey/options", nil, pkOrigin), http.StatusOK)
	cred, err := a.Get(opts["publicKey"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	e.want(t, e.call(t, signedIn, http.MethodPost, "/api/auth/confirm/passkey", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, other), http.StatusConflict)

	// At its own address it still works.
	a.Origin = pkOrigin
	e.want(t, e.signIn(t, e.browser(t, ""), a), http.StatusOK)
}

// http://localhost names whichever machine the browser is on, so passkeys
// there work only from the server's own machine.
func TestPasskeyLocalhostFromAnotherMachine(t *testing.T) {
	e := newPasskeyServer(t, func(d *Deps) {
		trusted, _ := netguard.Parse([]string{"127.0.0.1", "::1"})
		admin, _ := netguard.Parse([]string{"local"})
		d.Net = netguard.New(trusted, admin)
	})
	c := e.browser(t, "")
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, "http://localhost:27587"), http.StatusOK)
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, "http://localhost:27587", "X-Forwarded-For", "192.168.1.5"), http.StatusUnprocessableEntity)

	// The sign-in page there is told of passkeys at localhost only on this
	// machine.
	admin := e.browser(t, "admin")
	local := &passkeytest.Authenticator{Origin: "http://localhost:27587", RPID: "localhost"}
	e.want(t, e.call(t, admin, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, local.Origin), http.StatusNoContent)
	e.add(t, admin, local, "")
	if got := e.want(t, e.call(t, c, http.MethodGet, "/api/auth/status", nil, local.Origin), http.StatusOK); got["passkeys"] != true {
		t.Errorf("on this machine: %v", got)
	}
	if got := e.want(t, e.call(t, c, http.MethodGet, "/api/auth/status", nil, local.Origin, "X-Forwarded-For", "192.168.1.5"), http.StatusOK); got["passkeys"] == true {
		t.Errorf("from another machine: %v", got)
	}
}

// A confirmation made with a passkey ended with neither the passkey's
// removal by its owner nor an admin's: whoever held it could still add a
// passkey and set a new password without the current one (the review of
// 2026-11-29).
func TestPasskeyConfirmationEndsWithThePasskey(t *testing.T) {
	for _, by := range []string{"its owner", "an admin"} {
		t.Run(by, func(t *testing.T) {
			e := newPasskeyServer(t, nil)
			admin, alex := e.browser(t, "admin"), e.browser(t, "alex")
			a := newAuthenticator()
			e.want(t, e.call(t, alex, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, pkOrigin), http.StatusNoContent)
			id := e.add(t, alex, a, "rogue")["id"].(string)
			alexRow, _ := e.q.GetUserByName(t.Context(), "alex")

			// Whoever holds the passkey signs in and confirms with it.
			thief := e.browser(t, "")
			e.want(t, e.signIn(t, thief, a), http.StatusOK)
			opts := e.want(t, e.call(t, thief, http.MethodPost, "/api/auth/confirm/passkey/options", nil, pkOrigin), http.StatusOK)
			cred, _ := a.Get(opts["publicKey"].(map[string]any))
			e.want(t, e.call(t, thief, http.MethodPost, "/api/auth/confirm/passkey", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin), http.StatusNoContent)
			// And starts adding another, to finish later.
			addOpts := e.want(t, e.call(t, thief, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusOK)

			if by == "its owner" {
				e.want(t, e.call(t, alex, http.MethodDelete, "/api/auth/passkeys/"+id, nil, pkOrigin), http.StatusNoContent)
			} else {
				e.want(t, e.call(t, admin, http.MethodDelete, fmt.Sprintf("/api/users/%d/passkeys", alexRow.ID), nil, pkOrigin), http.StatusNoContent)
			}

			if st := e.want(t, e.call(t, thief, http.MethodGet, "/api/auth/status", nil, pkOrigin), http.StatusOK); st["confirmedWith"] != nil {
				t.Errorf("still confirmed with %v", st["confirmedWith"])
			}
			e.want(t, e.call(t, thief, http.MethodPut, "/api/auth/password", map[string]any{"new": "thief-password"}, pkOrigin), http.StatusUnauthorized)
			b := newAuthenticator()
			made, err := b.Create(addOpts["publicKey"].(map[string]any))
			if err != nil {
				t.Fatal(err)
			}
			e.want(t, e.call(t, thief, http.MethodPost, "/api/auth/passkeys", map[string]any{"ceremony": addOpts["ceremony"], "credential": made}, pkOrigin), http.StatusConflict)
			e.want(t, e.call(t, thief, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusForbidden)
		})
	}
}

// A name is cut by characters when a passkey is added, as renaming counts
// them: cut by bytes, 40 characters of Chinese kept 21 (the review of
// 2026-11-29).
func TestPasskeyNameCutByCharacters(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin := e.browser(t, "admin")
	e.confirm(t, admin)
	name := strings.Repeat("鍵", 40) // 40 characters, 120 bytes
	got := e.add(t, admin, newAuthenticator(), name)
	if got["name"] != name {
		t.Errorf("added as %q", got["name"])
	}
	renamed := e.want(t, e.call(t, admin, http.MethodPatch, "/api/auth/passkeys/"+got["id"].(string), map[string]any{"name": strings.Repeat("名", 64)}, pkOrigin), http.StatusOK)
	if n := len([]rune(renamed["name"].(string))); n != 64 {
		t.Errorf("renamed to %d characters", n)
	}
}

// The documentation promised that removing passkeys and using one in place
// of the password are in the log; a reset that removed them, at home, and
// a password set after a passkey confirmation weren't (the review of
// 2026-11-29).
func TestPasskeyResetAndPasswordChangeAreLogged(t *testing.T) {
	e := newPasskeyServer(t, nil)
	admin, alex := e.browser(t, "admin"), e.browser(t, "alex")
	a := newAuthenticator()
	e.want(t, e.call(t, alex, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, pkOrigin), http.StatusNoContent)
	e.add(t, alex, a, "")
	e.add(t, alex, newAuthenticator(), "")

	// A passkey in place of the current password.
	c := e.browser(t, "")
	e.want(t, e.signIn(t, c, a), http.StatusOK)
	opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/confirm/passkey/options", nil, pkOrigin), http.StatusOK)
	cred, _ := a.Get(opts["publicKey"].(map[string]any))
	e.want(t, e.call(t, c, http.MethodPost, "/api/auth/confirm/passkey", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin), http.StatusNoContent)
	e.want(t, e.call(t, c, http.MethodPut, "/api/auth/password", map[string]any{"new": "a-new-password"}, pkOrigin), http.StatusNoContent)
	if logs := e.log.String(); !strings.Contains(logs, "password changed with a passkey in place of the current one") || !strings.Contains(logs, "user=alex") {
		t.Errorf("no line for the password set by passkey:\n%s", logs)
	}

	// An admin's reset that removes them, from the home network.
	alexRow, _ := e.q.GetUserByName(t.Context(), "alex")
	e.want(t, e.call(t, admin, http.MethodPut, fmt.Sprintf("/api/users/%d/password", alexRow.ID), map[string]any{"password": "reset-password-1", "removePasskeys": true}, pkOrigin), http.StatusNoContent)
	if logs := e.log.String(); !strings.Contains(logs, "passkeys removed by an admin's password reset") || !strings.Contains(logs, "target=alex") || !strings.Contains(logs, "removed=2") {
		t.Errorf("no line for the reset's removal:\n%s", logs)
	}
}
