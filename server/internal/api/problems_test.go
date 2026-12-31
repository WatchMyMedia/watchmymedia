package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai/provider/providertest"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/restorekey/restorekeytest"
	"watchmymedia/server/internal/webpush/webpushtest"
	"watchmymedia/server/internal/workers"
)

// Each refusal of a passkey or the sign-in check carries its problem type,
// with the status and words it had: the web told refusals apart by
// matching English sentences, and had the password manager forget a
// passkey on any 401 (the review of 2026-11-29).
func TestRefusalsCarryTheirProblemType(t *testing.T) {
	seen := map[string]bool{}
	check := func(t *testing.T, what string, r reply, status int, typ string) {
		t.Helper()
		var p struct {
			Type, Detail string
			Status       int
		}
		_ = json.Unmarshal(r.Body, &p)
		if r.StatusCode != status || p.Type != typ || p.Status != status || p.Detail == "" {
			t.Errorf("%s -> %d %s, want %d %s", what, r.StatusCode, r.Body, status, typ)
		}
		seen[typ] = true
	}

	t.Run("passkeys", func(t *testing.T) {
		e := newPasskeyServer(t, nil)
		admin := e.browser(t, "admin")
		c := e.browser(t, "")
		a := newAuthenticator()

		check(t, "adding before confirming", e.call(t, admin, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusForbidden, confirmPasswordType)
		e.confirm(t, admin)
		e.add(t, admin, a, "")

		// An unknown passkey, and a known one whose reply doesn't sign in.
		stranger := newAuthenticator()
		if _, err := stranger.Create(map[string]any{"rp": map[string]any{"id": pkSite}, "user": map[string]any{"id": "AAAA"}, "challenge": "AAAA"}); err != nil {
			t.Fatal(err)
		}
		check(t, "an unknown passkey", e.signIn(t, c, stranger), http.StatusUnauthorized, passkeyUnknownType)
		opts := e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
		cred, _ := a.Get(opts["publicKey"].(map[string]any))
		cred["response"].(map[string]any)["signature"] = base64.RawURLEncoding.EncodeToString([]byte("not a signature"))
		check(t, "a bad signature", e.call(t, c, http.MethodPost, "/api/auth/passkey/login", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin), http.StatusUnauthorized, passkeyRefusedType)
		a.Origin = "https://media.example.com:8443"
		check(t, "a passkey from another port", e.signIn(t, c, a), http.StatusUnauthorized, passkeyRefusedType)
		a.Origin = pkOrigin

		// Options answered twice.
		opts = e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusOK)
		cred, _ = a.Get(opts["publicKey"].(map[string]any))
		body := map[string]any{"ceremony": opts["ceremony"], "credential": cred}
		e.want(t, e.call(t, c, http.MethodPost, "/api/auth/passkey/login", body, pkOrigin), http.StatusOK)
		check(t, "options answered twice", e.call(t, e.browser(t, ""), http.MethodPost, "/api/auth/passkey/login", body, pkOrigin), http.StatusConflict, passkeyCeremonyGoneType)

		check(t, "an address by number", e.call(t, c, http.MethodPost, "/api/auth/passkey/options", nil, "https://192.168.1.20:27587"), http.StatusUnprocessableEntity, passkeyAddressType)

		// A passkey that asks for no fingerprint, face or PIN, confirming.
		signedIn := e.browser(t, "admin")
		opts = e.want(t, e.call(t, signedIn, http.MethodPost, "/api/auth/confirm/passkey/options", nil, pkOrigin), http.StatusOK)
		a.Unverified = true
		cred, _ = a.Get(opts["publicKey"].(map[string]any))
		a.Unverified = false
		check(t, "an unverified confirmation", e.call(t, signedIn, http.MethodPost, "/api/auth/confirm/passkey", map[string]any{"ceremony": opts["ceremony"], "credential": cred}, pkOrigin), http.StatusUnprocessableEntity, passkeyNotVerifiedType)

		// A device's token.
		tv := []string{"Authorization", "Bearer " + deviceToken(t, e.testEnv, e.auth, "admin")}
		check(t, "a device's token", e.call(t, e.browser(t, ""), http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin, tv...), http.StatusForbidden, passkeyBrowserOnlyType)

		// One already on an account here.
		alex := e.browser(t, "alex")
		e.want(t, e.call(t, alex, http.MethodPost, "/api/auth/confirm", map[string]any{"password": "password1"}, pkOrigin), http.StatusNoContent)
		opts = e.want(t, e.call(t, alex, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusOK)
		made, err := newAuthenticator().Create(opts["publicKey"].(map[string]any))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(made["rawId"].(string))
		if err := e.q.CreatePasskey(t.Context(), db.CreatePasskeyParams{PublicID: "fedcba9876543210", UserID: 1, CredentialID: raw, PublicKey: []byte{1}, RpID: pkSite, Origin: pkOrigin, Name: "Taken"}); err != nil {
			t.Fatal(err)
		}
		check(t, "a passkey already here", e.call(t, alex, http.MethodPost, "/api/auth/passkeys", map[string]any{"ceremony": opts["ceremony"], "credential": made}, pkOrigin), http.StatusConflict, passkeyTakenType)

		// As many as an account holds.
		for range auth.MaxPasskeys - 2 { // a, and the one taken
			e.add(t, admin, newAuthenticator(), "")
		}
		check(t, "one too many", e.call(t, admin, http.MethodPost, "/api/auth/passkeys/options", nil, pkOrigin), http.StatusConflict, passkeyLimitType)
	})

	t.Run("passkeys off", func(t *testing.T) {
		e := newPasskeyServer(t, func(d *Deps) { d.Auth.SetPasskeysOff(true) })
		check(t, "options while off", e.call(t, e.browser(t, ""), http.MethodPost, "/api/auth/passkey/options", nil, pkOrigin), http.StatusNotFound, passkeysOffType)
	})

	t.Run("sign-in check", func(t *testing.T) {
		srv, gate, cloudflare, google := newChallengeServer(t, nil)
		anon := &http.Client{}
		login := func(token string) reply {
			res, body := post(t, anon, srv.URL+"/api/auth/login", `{"name":"admin","password":"password1","challengeToken":"`+token+`"}`, nil)
			return reply{StatusCode: res.StatusCode, Body: []byte(body)}
		}
		useRecaptcha(gate, rcKnownSite, rcKnownSecret)
		check(t, "a rejected token", login("a-token-google-rejects"), http.StatusForbidden, signInCheckFailedType)
		check(t, "junk", login("junk"), http.StatusForbidden, signInCheckFailedType)
		google.setOverQuota(true)
		check(t, "Google over its free checks", login(rcGoodToken), http.StatusServiceUnavailable, signInCheckOverQuotaType)
		useTurnstile(gate, tsPassSecret)
		cloudflare.mu.Lock()
		cloudflare.down = true
		cloudflare.mu.Unlock()
		check(t, "Cloudflare down", login("XXXX.DUMMY.TOKEN.XXXX"), http.StatusServiceUnavailable, signInCheckUnavailableType)
	})

	t.Run("cross-origin", func(t *testing.T) {
		srv := newTestServer(t)
		check(t, "a password sign-in from another site's page", doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/login", `{"name":"admin","password":"x"}`, nil,
			"Origin", "https://elsewhere.example", "Sec-Fetch-Site", "cross-site"), http.StatusForbidden, crossOriginRefusedType)
	})

	t.Run("limits", func(t *testing.T) {
		srv := newTestServer(t)
		_, member := securityTestUser(t, srv, "member")
		path := srv.URL + "/api/users/" + strconv.FormatInt(member.ID, 10) + "/limits"
		doJSON(t, srv.client, http.MethodPut, path, `{"allFolders":true,"titles":[],"ratingBand":"teens"}`, nil)
		check(t, "saving limits opened before another admin's save", doJSON(t, srv.client, http.MethodPut, path, `{"allFolders":true,"titles":[],"version":0}`, nil), http.StatusConflict, limitsChangedType)
	})

	t.Run("AI", func(t *testing.T) {
		e := newAIServer(t, nil)
		member, _ := securityTestUser(t, e.testEnv, "member")
		check(t, "checking a key while AI is off", e.do(t, member, "checkMyAIKey", `{"provider":"openai","key":"`+providertest.OpenAIKey+`"}`, nil), http.StatusForbidden, aiUnavailableType)
		// The features themselves, of a server with AI off. Find matches
		// and Explain this play are refused the same way, beside their own
		// tests, which have the services they need.
		features := map[string]string{
			"askLibrary":    `{"question":"something funny"}`,
			"makeShowRecap": ``,
			"askAboutScene": `{"positionMs":1000,"question":"who"}`,
			"getTonight":    ``,
			"setTonight":    `{"on":true}`,
		}
		for id, body := range features {
			check(t, id+" while AI is off", e.do(t, member, id, body, nil), http.StatusForbidden, aiUnavailableType)
		}
		e.do(t, e.client, "turnOnAI", `{"features":["explain"],"ownKeysAllowed":false}`, nil)
		check(t, "saving a key while own keys are off", e.do(t, member, "saveMyAIKey", `{"provider":"openai","key":"`+providertest.OpenAIKey+`","model":"gpt-6.2-sol"}`, nil), http.StatusForbidden, aiUnavailableType)
		check(t, "a switch for a feature that is off", e.do(t, member, "updateMyAI", `{"switches":{"ask":true}}`, nil), http.StatusForbidden, aiUnavailableType)
		// On for the server, and each of these turned off.
		for id, body := range features {
			check(t, id+" with the feature off", e.do(t, member, id, body, nil), http.StatusForbidden, aiUnavailableType)
		}
	})

	t.Run("web push", func(t *testing.T) {
		srv := newTestServer(t)
		b := webpushtest.NewBrowser()
		_, r := subscribe(t, srv.client, srv.URL, "https://10.0.0.8/send/a", b, "")
		check(t, "a push service in the home network", r, http.StatusUnprocessableEntity, pushEndpointType)
		_, r = subscribe(t, srv.client, srv.URL, "http://93.184.215.14/send/a", b, "")
		check(t, "a push service over plain http", r, http.StatusUnprocessableEntity, pushEndpointType)
		for i := range maxPushSubscriptions {
			if _, r := subscribe(t, srv.client, srv.URL, fmt.Sprintf("https://93.184.215.14/send/%d", i), b, ""); r.StatusCode != http.StatusCreated {
				t.Fatalf("subscription %d = %d %s", i, r.StatusCode, r.Body)
			}
		}
		_, r = subscribe(t, srv.client, srv.URL, "https://93.184.215.14/send/over", b, "")
		check(t, "one browser past the cap", r, http.StatusConflict, pushLimitType)
	})

	t.Run("restore keys", func(t *testing.T) {
		e := newTestServer(t)
		phone := deviceLogin(t, e.URL, "admin", "password1", "old-phone", "Old phone")
		k := restorekeytest.New(t)
		check(t, "a browser enrolling", doJSON(t, e.client, http.MethodPost, e.URL+"/api/auth/restore-keys/options", "", nil), http.StatusForbidden, restoreKeyDeviceOnlyType)
		browserKey := restorekeytest.New(t)
		browserKey.Origin = "https://media.example.com"
		check(t, "a web page's key", enrolKey(t, e.URL, phone.Token, browserKey), http.StatusUnprocessableEntity, restoreKeyInvalidType)
		if r := enrolKey(t, e.URL, phone.Token, k); r.StatusCode != http.StatusNoContent {
			t.Fatalf("enrol -> %d %s", r.StatusCode, r.Body)
		}
		createUser(t, e, "robin", "password2")
		robin := deviceLogin(t, e.URL, "robin", "password2", "robins-phone", "Robin's phone")
		check(t, "another account's key", enrolKey(t, e.URL, robin.Token, k), http.StatusConflict, restoreKeyTakenType)
		_, r := restoreWith(t, e.URL, restorekeytest.New(t))
		check(t, "an unknown key", r, http.StatusUnauthorized, restoreKeyUnknownType)
		k.Origin = restorekeytest.Origin("another app's certificate")
		_, r = restoreWith(t, e.URL, k)
		check(t, "another app's reply", r, http.StatusUnauthorized, restoreKeyRefusedType)
		k.Origin = restorekeytest.AppOrigin
		opts, _ := rkOptions(t, e.URL, "")
		body := restoreBody(t, opts, k)
		doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInPath, body, nil)
		check(t, "options answered twice", doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInPath, body, nil), http.StatusConflict, restoreKeyCeremonyGoneType)
		doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", `{"restoreKeys":false}`, nil)
		check(t, "turned off", doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInOptionsPath, "", nil), http.StatusNotFound, restoreKeysOffType)
	})

	t.Run("workers", func(t *testing.T) {
		e := newWorkersServer(t, fictionalWorkersKey, workers.ServerFirst, nil)
		check(t, "an address away from home", doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/worker-keys", `{"name":"Den","how":"docker","gpu":"intel","server":"http://203.0.113.9:27587"}`, nil),
			http.StatusUnprocessableEntity, workerAddressType)
		check(t, "the configuration's key", doJSON(t, e.client, http.MethodDelete, e.URL+"/api/settings/worker-keys/0", "", nil), http.StatusConflict, workerKeyConfiguredType)
		check(t, "the configuration's placement", doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings/worker-placement", `{"placement":"workers_first"}`, nil), http.StatusConflict, placementConfiguredType)
		joinWorker(t, e, "attic")
		check(t, "a worker that is joined", doJSON(t, e.client, http.MethodDelete, workerURL(e.testEnv, "attic"), "", nil), http.StatusConflict, workerJoinedType)
		id, code, _ := askToJoin(t, e, "cellar")
		wrong := "2222"
		if code == wrong {
			wrong = "3333"
		}
		check(t, "another code than the machine shows", doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/workers/requests/"+id+"/approve", `{"code":"`+wrong+`"}`, nil),
			http.StatusUnprocessableEntity, wrongCodeType)
		check(t, "signing in to approve no request", doJSON(t, nil, http.MethodPost, e.URL+"/api/auth/login", `{"name":"admin","password":"password1","forApproval":"0123456789abcdef"}`, nil),
			http.StatusNotFound, approvalEndedType)
		if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/users", `{"name":"kid","password":"kidpass1"}`, nil); r.StatusCode != http.StatusCreated {
			t.Fatalf("making a member: %d %s", r.StatusCode, r.Body)
		}
		check(t, "a member signing in to approve", doJSON(t, nil, http.MethodPost, e.URL+"/api/auth/login", `{"name":"kid","password":"kidpass1","forApproval":"`+id+`"}`, nil),
			http.StatusForbidden, approvalNeedsAdminType)
	})

	t.Run("several at once", func(t *testing.T) {
		e := newTestServerWith(t, func(d *Deps) {
			d.deletes = &bulkDeletes{run: &BulkDeleteRun{ID: "fixture", State: "running"}}
		})
		ids := make([]string, maxSelection+1)
		for i := range ids {
			ids[i] = strconv.Itoa(i + 1)
		}
		many := `{"action":"watched","movies":[` + strings.Join(ids, ",") + `]}`
		check(t, "marking too many at once", doJSON(t, e.client, http.MethodPost, e.URL+"/api/watch/bulk", many, nil),
			http.StatusUnprocessableEntity, selectionTooLargeType)
		check(t, "an Undo that has run out", doJSON(t, e.client, http.MethodPost, e.URL+"/api/watch/bulk/undo", `{"undo":"no-such-undo"}`, nil),
			http.StatusGone, undoExpiredType)
		check(t, "a second delete of several", doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk", `{"movies":[1]}`, nil),
			http.StatusConflict, deleteRunningType)
		idle := newTestServer(t)
		check(t, "a delete of several with no preview", doJSON(t, idle.client, http.MethodPost, idle.URL+"/api/delete/bulk", `{"movies":[1]}`, nil),
			http.StatusPreconditionRequired, deleteUncheckedType)
		// Its one movie is in no app, so its preview lets nothing go.
		var checked struct{ Check string }
		doJSON(t, idle.client, http.MethodPost, idle.URL+"/api/delete/bulk/preview", `{"movies":[1]}`, &checked)
		check(t, "a delete of several that would delete nothing", doJSON(t, idle.client, http.MethodPost, idle.URL+"/api/delete/bulk", `{"movies":[1],"check":"`+checked.Check+`"}`, nil),
			http.StatusUnprocessableEntity, deleteNothingType)
	})

	t.Run("subtitle timing", func(t *testing.T) {
		srv := newTestServer(t)
		file := timingFile(t, srv)
		path := fmt.Sprintf("%s/api/files/%d/subtitles/x0/sync", srv.URL, file.ID)
		check(t, "checking a subtitle while its timing isn't fixed", doJSON(t, srv.client, http.MethodPost, path, "", nil), http.StatusConflict, fixTimingOffType)
		check(t, "choosing a timing while it isn't fixed", doJSON(t, srv.client, http.MethodPut, path, `{"use":"original"}`, nil), http.StatusConflict, fixTimingOffType)
	})

	for _, typ := range []string{fixTimingOffType, selectionTooLargeType, undoExpiredType, deleteRunningType, deleteUncheckedType, deleteNothingType, workerAddressType, workerJoinedType, wrongCodeType, approvalEndedType, approvalNeedsAdminType, workerKeyConfiguredType, placementConfiguredType, restoreKeysOffType, restoreKeyDeviceOnlyType, restoreKeyCeremonyGoneType, restoreKeyTakenType, restoreKeyInvalidType, restoreKeyUnknownType, restoreKeyRefusedType,
		aiUnavailableType, confirmPasswordType, passkeyUnknownType, passkeyRefusedType, passkeyCeremonyGoneType, passkeysOffType, passkeyLimitType,
		passkeyTakenType, passkeyNotVerifiedType, passkeyAddressType, passkeyBrowserOnlyType, signInCheckFailedType, signInCheckUnavailableType, signInCheckOverQuotaType, limitsChangedType,
		pushEndpointType, pushLimitType, crossOriginRefusedType} {
		if !seen[typ] {
			t.Errorf("no refusal checked for %s", typ)
		}
	}
}
