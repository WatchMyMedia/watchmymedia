package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/restorekey/restorekeytest"
)

// rkOptions asks for restore key options: an enrolment's with a device's
// token, a sign-in's with none.
func rkOptions(t *testing.T, base, token string) (RestoreKeyOptions, reply) {
	t.Helper()
	var opts RestoreKeyOptions
	if token == "" {
		return opts, doJSON(t, nil, http.MethodPost, base+restoreKeySignInOptionsPath, "", &opts)
	}
	return opts, doJSON(t, nil, http.MethodPost, base+"/api/auth/restore-keys/options", "", &opts, "Authorization", "Bearer "+token)
}

func rkJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// enrolKey enrols k with the device sign-in token, as the app does: options,
// then the key's reply with its public key.
func enrolKey(t *testing.T, base, token string, k *restorekeytest.Key) reply {
	t.Helper()
	opts, r := rkOptions(t, base, token)
	if r.StatusCode != http.StatusOK {
		return r
	}
	pub, alg := k.PublicKey(t)
	body := rkJSON(t, map[string]any{"ceremony": opts.Ceremony, "publicKey": pub, "publicKeyAlgorithm": alg, "credential": k.Answer(t, opts.PublicKey)})
	return doJSON(t, nil, http.MethodPost, base+"/api/auth/restore-keys", body, nil, "Authorization", "Bearer "+token)
}

// newPhone is the new phone's client, as the app sends it.
const newPhone = `{"deviceId":"new-phone","name":"New phone","product":"WatchMyMedia for Android","platform":"android","version":"1.0.0","model":"Pixel 10"}`

// restoreBody is a sign-in with k for options just given.
func restoreBody(t *testing.T, opts RestoreKeyOptions, k *restorekeytest.Key) string {
	t.Helper()
	return `{"ceremony":` + rkJSON(t, opts.Ceremony) + `,"credential":` + rkJSON(t, k.Answer(t, opts.PublicKey)) + `,"client":` + newPhone + `}`
}

// restoreWith signs a new phone in with k.
func restoreWith(t *testing.T, base string, k *restorekeytest.Key) (SignIn, reply) {
	t.Helper()
	opts, r := rkOptions(t, base, "")
	if r.StatusCode != http.StatusOK {
		return SignIn{}, r
	}
	var in SignIn
	return in, doJSON(t, nil, http.MethodPost, base+restoreKeySignInPath, restoreBody(t, opts, k), &in)
}

func rkProblem(r reply) string {
	var p struct{ Type string }
	_ = json.Unmarshal(r.Body, &p)
	return strings.TrimPrefix(p.Type, problemBase)
}

func sessionsOf(t *testing.T, base, token string) map[string]auth.Session {
	t.Helper()
	var list SessionList
	if r := doJSON(t, nil, http.MethodGet, base+"/api/auth/sessions", "", &list, "Authorization", "Bearer "+token); r.StatusCode != http.StatusOK {
		t.Fatalf("sessions -> %d", r.StatusCode)
	}
	out := map[string]auth.Session{}
	for _, s := range list.Items {
		out[s.ID] = s
	}
	return out
}

func signedIn(t *testing.T, base, token string) bool {
	t.Helper()
	return doJSON(t, nil, http.MethodGet, base+"/api/auth/me", "", nil, "Authorization", "Bearer "+token).StatusCode == http.StatusOK
}

func TestRestoreKeyEnrolAndSignIn(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	phone := deviceLogin(t, e.URL, "admin", "password1", "old-phone", "Old phone")
	k := restorekeytest.New(t)

	var info ServerInfo
	doJSON(t, nil, http.MethodGet, e.URL+"/api/server", "", &info)
	var status AuthStatus
	doJSON(t, nil, http.MethodGet, e.URL+"/api/auth/status", "", &status)
	if !info.RestoreKeys || !status.RestoreKeys {
		t.Fatalf("restore keys offered: server %v, status %v", info.RestoreKeys, status.RestoreKeys)
	}

	// The options name this server by its ID, and nothing else.
	opts, _ := rkOptions(t, e.URL, phone.Token)
	if opts.PublicKey["rpId"] != info.ID || opts.PublicKey["userVerification"] != "discouraged" || opts.Ceremony == "" {
		t.Fatalf("enrolment options = %+v, server %s", opts, info.ID)
	}
	if r := enrolKey(t, e.URL, phone.Token, k); r.StatusCode != http.StatusNoContent {
		t.Fatalf("enrol -> %d %s", r.StatusCode, r.Body)
	}
	if r := enrolKey(t, e.URL, phone.Token, k); r.StatusCode != http.StatusNoContent {
		t.Fatalf("enrolling again -> %d %s", r.StatusCode, r.Body)
	}
	if s := sessionsOf(t, e.URL, phone.Token)[phone.SessionID]; !s.RestoreKey {
		t.Errorf("the old phone's sign-in shows no restore key: %+v", s)
	}

	// The new phone signs in with it, as a device of its own.
	in, r := restoreWith(t, e.URL, k)
	if r.StatusCode != http.StatusOK || len(in.Token) != 64 || in.ExpiresAt == nil || in.Name != "admin" || in.SessionID == phone.SessionID {
		t.Fatalf("restore sign-in -> %d %s", r.StatusCode, r.Body)
	}
	if c := r.Header.Get("Set-Cookie"); c != "" {
		t.Errorf("a restore sign-in set a cookie: %q", c)
	}
	if !signedIn(t, e.URL, in.Token) || !signedIn(t, e.URL, phone.Token) {
		t.Fatal("a phone isn't signed in")
	}
	got := sessionsOf(t, e.URL, in.Token)[in.SessionID]
	if got.Kind != "device" || got.Name != "New phone" || got.Model != "Pixel 10" || got.Platform != "android" || !got.RestoreKey {
		t.Errorf("the new phone's sign-in = %+v", got)
	}
	// And again, from a third phone the backup reached.
	if _, r := restoreWith(t, e.URL, k); r.StatusCode != http.StatusOK {
		t.Errorf("a second restore -> %d %s", r.StatusCode, r.Body)
	}

	// It is no passkey: not listed or counted as one.
	var passkeys PasskeyList
	doJSON(t, e.client, http.MethodGet, e.URL+"/api/auth/passkeys", "", &passkeys)
	var users UserList
	doJSON(t, e.client, http.MethodGet, e.URL+"/api/users", "", &users)
	if len(passkeys.Items) != 0 || len(users.Items) != 1 || users.Items[0].Passkeys != 0 {
		t.Errorf("listed as a passkey: %+v, %+v", passkeys, users)
	}
}

func TestRestoreKeyRefusals(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	phone := deviceLogin(t, e.URL, "admin", "password1", "old-phone", "Old phone")
	k := restorekeytest.New(t)
	if r := enrolKey(t, e.URL, phone.Token, k); r.StatusCode != http.StatusNoContent {
		t.Fatalf("enrol -> %d %s", r.StatusCode, r.Body)
	}

	// Only the app's device sign-in enrols.
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/auth/restore-keys/options", "", nil); r.StatusCode != http.StatusForbidden || rkProblem(r) != "restore-key-device-only" {
		t.Errorf("a browser enrolling -> %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, nil, http.MethodPost, e.URL+"/api/auth/restore-keys/options", "", nil); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("enrolling signed out -> %d", r.StatusCode)
	}

	// A key no one here enrolled.
	if _, r := restoreWith(t, e.URL, restorekeytest.New(t)); r.StatusCode != http.StatusUnauthorized || rkProblem(r) != "restore-key-unknown" {
		t.Errorf("an unknown key -> %d %s", r.StatusCode, r.Body)
	}

	// The same key in another app (a build signed with another
	// certificate): the origin recorded at enrolment is what binds it.
	k.Origin = restorekeytest.Origin("another app's certificate")
	if _, r := restoreWith(t, e.URL, k); r.StatusCode != http.StatusUnauthorized || rkProblem(r) != "restore-key-refused" {
		t.Errorf("another origin -> %d %s", r.StatusCode, r.Body)
	}
	k.Origin = restorekeytest.AppOrigin

	// Signed for another label than this server's.
	opts, _ := rkOptions(t, e.URL, "")
	c, _ := restorekeytest.Challenge(t, opts.PublicKey)
	body := `{"ceremony":` + rkJSON(t, opts.Ceremony) + `,"credential":` + rkJSON(t, k.Sign(t, c, "another-server")) + `,"client":` + newPhone + `}`
	if r := doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInPath, body, nil); r.StatusCode != http.StatusUnauthorized || rkProblem(r) != "restore-key-refused" {
		t.Errorf("another label -> %d %s", r.StatusCode, r.Body)
	}

	// A reply sent again: its options are used up, and with new options
	// its challenge is the old one.
	opts, _ = rkOptions(t, e.URL, "")
	body = restoreBody(t, opts, k)
	if r := doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInPath, body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("restore -> %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInPath, body, nil); r.StatusCode != http.StatusConflict || rkProblem(r) != "restore-key-ceremony-gone" {
		t.Errorf("replayed -> %d %s", r.StatusCode, r.Body)
	}
	fresh, _ := rkOptions(t, e.URL, "")
	var sent map[string]any
	_ = json.Unmarshal([]byte(body), &sent)
	sent["ceremony"] = fresh.Ceremony
	if r := doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInPath, rkJSON(t, sent), nil); r.StatusCode != http.StatusUnauthorized || rkProblem(r) != "restore-key-refused" {
		t.Errorf("replayed with new options -> %d %s", r.StatusCode, r.Body)
	}

	// A key that keeps a counter must move it on.
	counted := restorekeytest.New(t)
	counted.Counter, counted.Step = 5, 1
	second := deviceLogin(t, e.URL, "admin", "password1", "second-phone", "Second phone")
	if r := enrolKey(t, e.URL, second.Token, counted); r.StatusCode != http.StatusNoContent {
		t.Fatalf("enrol a counting key -> %d %s", r.StatusCode, r.Body)
	}
	if _, r := restoreWith(t, e.URL, counted); r.StatusCode != http.StatusOK {
		t.Fatalf("restore with counter 6 -> %d %s", r.StatusCode, r.Body)
	}
	counted.Counter = 6 // a copy of the key, a step behind
	if _, r := restoreWith(t, e.URL, counted); r.StatusCode != http.StatusUnauthorized || rkProblem(r) != "restore-key-refused" {
		t.Errorf("counter went back -> %d %s", r.StatusCode, r.Body)
	}

	// Enrolments that don't check out.
	browserKey := restorekeytest.New(t)
	browserKey.Origin = "https://media.example.com"
	other := restorekeytest.New(t)
	for name, try := range map[string]func() reply{
		"a web page's key": func() reply { return enrolKey(t, e.URL, phone.Token, browserKey) },
		"a reply from another key": func() reply {
			opts, _ := rkOptions(t, e.URL, phone.Token)
			pub, alg := k.PublicKey(t)
			return doJSON(t, nil, http.MethodPost, e.URL+"/api/auth/restore-keys",
				rkJSON(t, map[string]any{"ceremony": opts.Ceremony, "publicKey": pub, "publicKeyAlgorithm": alg, "credential": other.Answer(t, opts.PublicKey)}), nil, "Authorization", "Bearer "+phone.Token)
		},
		"a key that isn't one": func() reply {
			opts, _ := rkOptions(t, e.URL, phone.Token)
			return doJSON(t, nil, http.MethodPost, e.URL+"/api/auth/restore-keys",
				rkJSON(t, map[string]any{"ceremony": opts.Ceremony, "publicKey": base64.RawURLEncoding.EncodeToString([]byte("not a key")), "publicKeyAlgorithm": -7, "credential": k.Answer(t, opts.PublicKey)}), nil, "Authorization", "Bearer "+phone.Token)
		},
	} {
		if r := try(); r.StatusCode != http.StatusUnprocessableEntity || rkProblem(r) != "restore-key-invalid" {
			t.Errorf("%s -> %d %s", name, r.StatusCode, r.Body)
		}
	}

	// Another account here can't take the key over.
	createUser(t, e, "robin", "password2")
	robin := deviceLogin(t, e.URL, "robin", "password2", "robins-phone", "Robin's phone")
	if r := enrolKey(t, e.URL, robin.Token, k); r.StatusCode != http.StatusConflict || rkProblem(r) != "restore-key-taken" {
		t.Errorf("another account -> %d %s", r.StatusCode, r.Body)
	}
}

// createUser makes a member as the test's admin.
func createUser(t *testing.T, e *testEnv, name, password string) {
	t.Helper()
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/users", `{"name":"`+name+`","password":"`+password+`"}`, nil); r.StatusCode != http.StatusCreated {
		t.Fatalf("create %s -> %d %s", name, r.StatusCode, r.Body)
	}
}

func TestRestoreKeysSwitch(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	phone := deviceLogin(t, e.URL, "admin", "password1", "old-phone", "Old phone")
	k := restorekeytest.New(t)
	if r := enrolKey(t, e.URL, phone.Token, k); r.StatusCode != http.StatusNoContent {
		t.Fatalf("enrol -> %d %s", r.StatusCode, r.Body)
	}
	var s Settings
	doJSON(t, e.client, http.MethodGet, e.URL+"/api/settings", "", &s)
	if !s.RestoreKeys {
		t.Fatal("restore keys are off by default")
	}
	waiting, _ := rkOptions(t, e.URL, "")

	if r := doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", `{"restoreKeys":false}`, &s); r.StatusCode != http.StatusOK || s.RestoreKeys {
		t.Fatalf("turning off -> %d %+v", r.StatusCode, s.RestoreKeys)
	}
	var info ServerInfo
	doJSON(t, nil, http.MethodGet, e.URL+"/api/server", "", &info)
	var status AuthStatus
	doJSON(t, nil, http.MethodGet, e.URL+"/api/auth/status", "", &status)
	if info.RestoreKeys || status.RestoreKeys {
		t.Errorf("still offered: server %v, status %v", info.RestoreKeys, status.RestoreKeys)
	}
	if v, _ := e.q.GetSetting(t.Context(), "auth.restore_keys"); v != "0" {
		t.Errorf("stored switch = %q", v)
	}
	for name, r := range map[string]reply{
		"sign-in options":      doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInOptionsPath, "", nil),
		"enrolment options":    doJSON(t, nil, http.MethodPost, e.URL+"/api/auth/restore-keys/options", "", nil, "Authorization", "Bearer "+phone.Token),
		"options given before": doJSON(t, nil, http.MethodPost, e.URL+restoreKeySignInPath, restoreBody(t, waiting, k), nil),
	} {
		if r.StatusCode != http.StatusNotFound || rkProblem(r) != "restore-keys-off" {
			t.Errorf("%s while off -> %d %s", name, r.StatusCode, r.Body)
		}
	}

	// The key enrolled stays, and works again once it is back on.
	if r := doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", `{"restoreKeys":true}`, &s); r.StatusCode != http.StatusOK || !s.RestoreKeys {
		t.Fatalf("turning on -> %d", r.StatusCode)
	}
	if _, r := restoreWith(t, e.URL, k); r.StatusCode != http.StatusOK {
		t.Errorf("restore after turning back on -> %d %s", r.StatusCode, r.Body)
	}

	// Members can't turn it.
	createUser(t, e, "robin", "password2")
	robin := deviceLogin(t, e.URL, "robin", "password2", "robins-phone", "Robin's phone")
	if r := doJSON(t, nil, http.MethodPut, e.URL+"/api/settings", `{"restoreKeys":false}`, nil, "Authorization", "Bearer "+robin.Token); r.StatusCode != http.StatusForbidden {
		t.Errorf("a member turning it off -> %d", r.StatusCode)
	}
}

// A key ends with any device sign-in that held it, since any of those
// phones may still have it, and with the account.
func TestRestoreKeyEndsWithItsSignIns(t *testing.T) {
	t.Parallel()
	e := newTestServer(t)
	restores := func(k *restorekeytest.Key) string {
		t.Helper()
		_, r := restoreWith(t, e.URL, k)
		if r.StatusCode == http.StatusOK {
			return "signs in"
		}
		return rkProblem(r)
	}
	revoke := func(token, id string) {
		t.Helper()
		if r := doJSON(t, nil, http.MethodDelete, e.URL+"/api/auth/sessions/"+id, "", nil, "Authorization", "Bearer "+token); r.StatusCode != http.StatusNoContent {
			t.Fatalf("revoke -> %d", r.StatusCode)
		}
	}

	t.Run("the old phone revoked", func(t *testing.T) {
		old := deviceLogin(t, e.URL, "admin", "password1", "old-1", "Old phone")
		k := restorekeytest.New(t)
		enrolKey(t, e.URL, old.Token, k)
		moved, _ := restoreWith(t, e.URL, k)
		revoke(moved.Token, old.SessionID)
		if got := restores(k); got != "restore-key-unknown" {
			t.Errorf("after revoking the old phone: %s", got)
		}
		if !signedIn(t, e.URL, moved.Token) {
			t.Error("the new phone was signed out with the key")
		}
	})
	t.Run("the new phone signed out", func(t *testing.T) {
		old := deviceLogin(t, e.URL, "admin", "password1", "old-2", "Old phone")
		k := restorekeytest.New(t)
		enrolKey(t, e.URL, old.Token, k)
		moved, _ := restoreWith(t, e.URL, k)
		doJSON(t, nil, http.MethodPost, e.URL+"/api/auth/logout", "", nil, "Authorization", "Bearer "+moved.Token)
		if got := restores(k); got != "restore-key-unknown" {
			t.Errorf("after the new phone signed out: %s", got)
		}
		if !signedIn(t, e.URL, old.Token) {
			t.Error("the old phone was signed out with the key")
		}
	})
	t.Run("removed from the list of devices", func(t *testing.T) {
		old := deviceLogin(t, e.URL, "admin", "password1", "old-3", "Old phone")
		k := restorekeytest.New(t)
		enrolKey(t, e.URL, old.Token, k)
		r := doJSON(t, e.client, http.MethodDelete, e.URL+"/api/auth/sessions/"+old.SessionID+"/restore-key", "", nil)
		if r.StatusCode != http.StatusNoContent {
			t.Fatalf("remove -> %d", r.StatusCode)
		}
		if got := restores(k); got != "restore-key-unknown" {
			t.Errorf("after removing it: %s", got)
		}
		if s := sessionsOf(t, e.URL, old.Token)[old.SessionID]; !signedIn(t, e.URL, old.Token) || s.RestoreKey {
			t.Errorf("the phone after removing its key: %+v", s)
		}
		if r := doJSON(t, e.client, http.MethodDelete, e.URL+"/api/auth/sessions/0123456789abcdef/restore-key", "", nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("no such sign-in -> %d", r.StatusCode)
		}
	})
	t.Run("a new key in its place", func(t *testing.T) {
		old := deviceLogin(t, e.URL, "admin", "password1", "old-4", "Old phone")
		first, second := restorekeytest.New(t), restorekeytest.New(t)
		enrolKey(t, e.URL, old.Token, first)
		enrolKey(t, e.URL, old.Token, second)
		if a, b := restores(first), restores(second); a != "restore-key-unknown" || b != "signs in" {
			t.Errorf("first %s, second %s", a, b)
		}
	})
	t.Run("someone else's", func(t *testing.T) {
		createUser(t, e, "sam", "password3")
		sam := deviceLogin(t, e.URL, "sam", "password3", "sams-phone", "Sam's phone")
		k := restorekeytest.New(t)
		enrolKey(t, e.URL, sam.Token, k)
		if r := doJSON(t, nil, http.MethodDelete, e.URL+"/api/auth/sessions/"+sam.SessionID+"/restore-key", "", nil, "Authorization", "Bearer "+deviceLogin(t, e.URL, "admin", "password1", "x", "x").Token); r.StatusCode != http.StatusNoContent {
			t.Errorf("an admin removing it -> %d", r.StatusCode)
		}
		createUser(t, e, "lee", "password4")
		lee := deviceLogin(t, e.URL, "lee", "password4", "lees-phone", "Lee's phone")
		enrolKey(t, e.URL, sam.Token, k)
		if r := doJSON(t, nil, http.MethodDelete, e.URL+"/api/auth/sessions/"+sam.SessionID+"/restore-key", "", nil, "Authorization", "Bearer "+lee.Token); r.StatusCode != http.StatusNotFound {
			t.Errorf("a member removing another's -> %d", r.StatusCode)
		}
		if got := restores(k); got != "signs in" {
			t.Errorf("after a member's try: %s", got)
		}
	})
	t.Run("its sign-ins ran out", func(t *testing.T) {
		old := deviceLogin(t, e.URL, "admin", "password1", "old-6", "Old phone")
		k := restorekeytest.New(t)
		enrolKey(t, e.URL, old.Token, k)
		// Out of date, and not yet swept.
		if _, err := e.conn.ExecContext(t.Context(), `UPDATE sessions SET expires_at = '2020-01-01T00:00:00.000Z' WHERE public_id = ?`, old.SessionID); err != nil {
			t.Fatal(err)
		}
		if got := restores(k); got != "restore-key-unknown" {
			t.Errorf("after its sign-in ran out: %s", got)
		}
	})
	t.Run("the account deleted", func(t *testing.T) {
		createUser(t, e, "kim", "password5")
		kim := deviceLogin(t, e.URL, "kim", "password5", "kims-phone", "Kim's phone")
		k := restorekeytest.New(t)
		enrolKey(t, e.URL, kim.Token, k)
		var me struct{ ID int64 }
		doJSON(t, nil, http.MethodGet, e.URL+"/api/auth/me", "", &me, "Authorization", "Bearer "+kim.Token)
		if r := doJSON(t, e.client, http.MethodDelete, e.URL+"/api/users/"+strconv.FormatInt(me.ID, 10), "", nil); r.StatusCode != http.StatusNoContent {
			t.Fatalf("delete -> %d %s", r.StatusCode, r.Body)
		}
		if got := restores(k); got != "restore-key-unknown" {
			t.Errorf("after deleting the account: %s", got)
		}
	})
	var n int
	if err := e.conn.QueryRowContext(t.Context(), `SELECT count(*) FROM restore_key_sessions s LEFT JOIN restore_keys k ON k.id = s.key_id WHERE k.id IS NULL`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows for keys that are gone: %d %v", n, err)
	}
}

func TestRestoreKeyRateLimits(t *testing.T) {
	t.Parallel()
	t.Run("per key", func(t *testing.T) {
		t.Parallel()
		e := newTestServer(t)
		phone := deviceLogin(t, e.URL, "admin", "password1", "old-phone", "Old phone")
		k, spare := restorekeytest.New(t), restorekeytest.New(t)
		enrolKey(t, e.URL, phone.Token, k)
		enrolKey(t, e.URL, phone.Token, spare)
		// The spare replaced k on this sign-in; enrol k from another.
		other := deviceLogin(t, e.URL, "admin", "password1", "other-phone", "Other phone")
		enrolKey(t, e.URL, other.Token, k)

		k.Origin = restorekeytest.Origin("another app's certificate")
		for i := range 6 { // the key's 5 free failures, then a wait
			if _, r := restoreWith(t, e.URL, k); r.StatusCode != http.StatusUnauthorized {
				t.Fatalf("failure %d -> %d %s", i+1, r.StatusCode, r.Body)
			}
		}
		k.Origin = restorekeytest.AppOrigin
		_, r := restoreWith(t, e.URL, k)
		if r.StatusCode != http.StatusTooManyRequests || r.Header.Get("Retry-After") == "" {
			t.Errorf("the right reply after 6 failures -> %d %s", r.StatusCode, r.Body)
		}
		// The address is not locked out: another key signs in.
		if _, r := restoreWith(t, e.URL, spare); r.StatusCode != http.StatusOK {
			t.Errorf("another key from the same address -> %d %s", r.StatusCode, r.Body)
		}
	})
	t.Run("per address", func(t *testing.T) {
		t.Parallel()
		e := newTestServer(t)
		phone := deviceLogin(t, e.URL, "admin", "password1", "old-phone", "Old phone")
		k := restorekeytest.New(t)
		enrolKey(t, e.URL, phone.Token, k)
		for i := range 21 { // addrPolicy's 20 free, then a wait
			if _, r := restoreWith(t, e.URL, restorekeytest.New(t)); r.StatusCode != http.StatusUnauthorized {
				t.Fatalf("unknown key %d -> %d %s", i+1, r.StatusCode, r.Body)
			}
		}
		_, r := restoreWith(t, e.URL, k)
		if r.StatusCode != http.StatusTooManyRequests || r.Header.Get("Retry-After") == "" {
			t.Errorf("a good key from a locked address -> %d %s", r.StatusCode, r.Body)
		}
	})
}
