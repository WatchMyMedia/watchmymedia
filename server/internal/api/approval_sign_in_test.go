package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/passkey/passkeytest"
	"watchmymedia/server/internal/recaptcha"
	"watchmymedia/server/internal/turnstile"
	"watchmymedia/server/internal/workers"
)

// loginFor signs a new browser in as name to approve request id.
func loginFor(t *testing.T, url, name, password, id string) (*http.Client, reply) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	fields := map[string]string{"name": name, "password": password}
	if id != "" {
		fields["forApproval"] = id
	}
	body, _ := json.Marshal(fields)
	return c, doJSON(t, c, http.MethodPost, url+"/api/auth/login", string(body), nil)
}

// sessionCookie is the session cookie r set, if it set one.
func sessionCookie(r reply) *http.Cookie {
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	return nil
}

// untilClosed is that r set a session cookie with no Max-Age or Expires,
// which the browser drops when it closes.
func untilClosed(r reply) bool {
	c := sessionCookie(r)
	return c != nil && c.Value != "" && c.MaxAge == 0 && c.RawExpires == "" && !strings.Contains(strings.ToLower(r.Header.Get("Set-Cookie")), "max-age")
}

// sessionsEnded waits for the sessions of someone to change on bus.
func sessionsEnded(t *testing.T, ch <-chan events.Event) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case e := <-ch:
			if e.Type == sessionsChangedEvent {
				return
			}
		case <-deadline:
			t.Fatal("no sign-in ended")
		}
	}
}

// turnAway turns request id away as an admin, then lifts the hold that
// put on its address, so that the test's next machine may ask.
func turnAway(t *testing.T, url string, admin *http.Client, id string) {
	t.Helper()
	if r := doJSON(t, admin, http.MethodPost, url+"/api/settings/workers/requests/"+id+"/turn-away", "", nil); r.StatusCode/100 != 2 {
		t.Fatalf("turning away: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, admin, http.MethodDelete, url+"/api/settings/workers/holds/"+id, "", nil); r.StatusCode/100 != 2 {
		t.Fatalf("lifting the hold: %d %s", r.StatusCode, r.Body)
	}
}

// endedOf is the 401 page's browser is given once its sign-in has ended.
func endedOf(t *testing.T, page *http.Client, url string) ApprovalEnded {
	t.Helper()
	r := doJSON(t, page, http.MethodGet, url+"/api/settings/workers", "", nil)
	var p ApprovalEnded
	if err := json.Unmarshal(r.Body, &p); r.StatusCode != http.StatusUnauthorized || err != nil {
		t.Errorf("once the sign-in ended: %d %s", r.StatusCode, r.Body)
	}
	return p
}

// outcomeBecomes waits for page's browser to be told that its request
// ended as want says, once its sign-in had ended while the request still
// waited: the record is kept on a goroutine of the request's, which
// publishes nothing.
func outcomeBecomes(t *testing.T, page *http.Client, url string, want ApprovalOutcome) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		p := endedOf(t, page, url)
		if p.Outcome != nil && *p.Outcome == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("told %+v, not %+v", p.Outcome, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// authStatusOf is page's browser's getAuthStatus.
func authStatusOf(t *testing.T, page *http.Client, url string) AuthStatus {
	t.Helper()
	var s AuthStatus
	if r := doJSON(t, page, http.MethodGet, url+"/api/auth/status", "", &s); r.StatusCode != http.StatusOK {
		t.Fatalf("auth status: %d %s", r.StatusCode, r.Body)
	}
	return s
}

// withdraw has the machine withdraw its request, with the request's secret.
func withdraw(t *testing.T, e *workersEnv, id, secret string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, e.join.URL+workers.Prefix+"/ask/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("withdrawing: %d", res.StatusCode)
	}
}

// A browser signed in only to approve a machine's request (forApproval)
// has an admin's authority, a cookie that lasts until it closes and an
// expiry no later than the request's, which the auth status names, and
// is signed out when the request ends: approved on its own page or by
// another admin, turned away, its grant cancelled as the page is left, or
// withdrawn by the machine. Its next request is told how (approval-ended's
// outcome, with the worker approving made, which names the request). An
// unknown or ended request, a member's account and a wrong password sign
// nobody in; a sign-in without it is as it was.
func TestApprovalSignIn(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, "", "", nil)
	sessions := func() int {
		t.Helper()
		rows, err := srv.q.ListSessions(t.Context(), db.FormatTime(time.Now()))
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	requests := srv.URL + "/api/settings/workers/requests/"

	for _, c := range []struct {
		what string
		end  func(t *testing.T, page *http.Client, id, code, secret string)
		// how is how the page is told its request ended.
		how string
	}{
		{"approved on its own page", func(t *testing.T, page *http.Client, id, code, _ string) {
			if r := doJSON(t, page, http.MethodPost, requests+id+"/approve", `{"code":"`+code+`"}`, nil); r.StatusCode != http.StatusOK {
				t.Fatalf("approving: %d %s", r.StatusCode, r.Body)
			}
		}, workers.EndedApproved},
		{"approved by another admin", func(t *testing.T, _ *http.Client, id, code, _ string) {
			if r := doJSON(t, srv.client, http.MethodPost, requests+id+"/approve", `{"code":"`+code+`"}`, nil); r.StatusCode != http.StatusOK {
				t.Fatalf("approving: %d %s", r.StatusCode, r.Body)
			}
		}, workers.EndedApproved},
		{"turned away", func(t *testing.T, _ *http.Client, id, _, _ string) {
			turnAway(t, srv.URL, srv.client, id)
		}, workers.EndedTurnedAway},
		{"its page left, cancelling its grant", func(t *testing.T, page *http.Client, id, _, _ string) {
			if r := doJSON(t, page, http.MethodPost, requests+id+"/grant", `{}`, nil); r.StatusCode != http.StatusOK {
				t.Fatalf("granting: %d %s", r.StatusCode, r.Body)
			}
			if r := doJSON(t, page, http.MethodDelete, requests+id+"/grant", "", nil); r.StatusCode != http.StatusNoContent {
				t.Fatalf("cancelling: %d %s", r.StatusCode, r.Body)
			}
		}, workers.EndedWaiting},
		{"withdrawn by its machine", func(t *testing.T, _ *http.Client, id, _, secret string) {
			withdraw(t, srv, id, secret)
		}, workers.EndedGone},
	} {
		t.Run(c.what, func(t *testing.T) {
			id, code, secret := askToJoin(t, srv, "cellar")
			page, r := loginFor(t, srv.URL, "admin", "password1", id)
			if r.StatusCode != http.StatusOK || !untilClosed(r) {
				t.Fatalf("signing in for %s: %d %s, cookie %q", id, r.StatusCode, r.Body, r.Header.Get("Set-Cookie"))
			}
			if s := authStatusOf(t, page, srv.URL); s.User == nil || s.ForApproval != id {
				t.Errorf("the status of a sign-in for %s: %+v", id, s)
			}
			// An admin's authority, no later than the request runs out.
			var hub WorkersHub
			if r := doJSON(t, page, http.MethodGet, srv.URL+"/api/settings/workers", "", &hub); r.StatusCode != http.StatusOK {
				t.Fatalf("the hub: %d %s", r.StatusCode, r.Body)
			}
			asked := slices.IndexFunc(hub.Requests, func(r WorkerRequest) bool { return r.ID == id })
			if asked < 0 {
				t.Fatalf("%s isn't listed: %+v", id, hub.Requests)
			}
			var mine SessionList
			if r := doJSON(t, page, http.MethodGet, srv.URL+"/api/auth/sessions?all=true", "", &mine); r.StatusCode != http.StatusOK {
				t.Fatalf("sessions: %d %s", r.StatusCode, r.Body)
			}
			at := slices.IndexFunc(mine.Items, func(s auth.Session) bool { return s.Current })
			if at < 0 || mine.Items[at].ExpiresAt.After(hub.Requests[asked].ExpiresAt) {
				t.Errorf("the sign-in expires at %+v, the request at %v", mine.Items, hub.Requests[asked].ExpiresAt)
			}
			ch, cancel := srv.bus.Subscribe()
			defer cancel()
			c.end(t, page, id, code, secret)
			sessionsEnded(t, ch)
			said := endedOf(t, page, srv.URL)
			if s := authStatusOf(t, page, srv.URL); s.User != nil || s.ForApproval != "" {
				t.Errorf("the status once the sign-in ended: %+v", s)
			}
			hub = WorkersHub{}
			if r := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings/workers", "", &hub); r.StatusCode != http.StatusOK {
				t.Errorf("another sign-in ended with it: %d", r.StatusCode)
			}
			want := ApprovalOutcome{State: c.how, Request: id}
			if c.how == workers.EndedApproved {
				made := slices.IndexFunc(hub.Workers, func(w Worker) bool { return w.Request == id })
				if made < 0 || hub.Workers[made].KeyID == 0 {
					t.Fatalf("no worker names request %s: %+v", id, hub.Workers)
				}
				want.Worker, want.KeyID = hub.Workers[made].Name, hub.Workers[made].KeyID
			}
			if said.Type != approvalEndedType || said.Outcome == nil || *said.Outcome != want {
				t.Errorf("told %+v, not %+v", said, want)
			}
			// A request still waiting (its grant cancelled) makes room
			// for the next machine from this address, which the page is
			// told then.
			if slices.ContainsFunc(hub.Requests, func(r WorkerRequest) bool { return r.ID == id }) {
				turnAway(t, srv.URL, srv.client, id)
				outcomeBecomes(t, page, srv.URL, ApprovalOutcome{State: workers.EndedTurnedAway, Request: id})
			}
		})
	}

	// Nobody is signed in for a request that isn't waiting, by a member's
	// account, or with a wrong password. Five machines asked from this
	// address this minute, all it may, so these ask a server of their own.
	srv = newWorkersServer(t, "", "", nil)
	if r := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/users", `{"name":"kid","password":"kidpass1"}`, nil); r.StatusCode != http.StatusCreated {
		t.Fatalf("making a member: %d %s", r.StatusCode, r.Body)
	}
	id, code, _ := askToJoin(t, srv, "attic")
	ended, _, _ := askToJoin(t, srv, "garage")
	turnAway(t, srv.URL, srv.client, ended)
	before := sessions()
	for _, c := range []struct {
		what, name, password, id string
		status                   int
		typ                      string
	}{
		{"an unknown request", "admin", "password1", "0123456789abcdef", http.StatusNotFound, approvalEndedType},
		{"a request turned away", "admin", "password1", ended, http.StatusNotFound, approvalEndedType},
		{"a request's code", "admin", "password1", code, http.StatusUnprocessableEntity, ""},
		{"a member", "kid", "kidpass1", id, http.StatusForbidden, approvalNeedsAdminType},
		{"a wrong password", "admin", "wrong-password", id, http.StatusUnauthorized, ""},
	} {
		_, r := loginFor(t, srv.URL, c.name, c.password, c.id)
		var p struct{ Type string }
		_ = json.Unmarshal(r.Body, &p)
		if r.StatusCode != c.status || (c.typ != "" && p.Type != c.typ) || sessionCookie(r) != nil {
			t.Errorf("%s: %d %s, cookie %q", c.what, r.StatusCode, r.Body, r.Header.Get("Set-Cookie"))
		}
	}
	if after := sessions(); after != before {
		t.Errorf("refused sign-ins left sessions: %d, then %d", before, after)
	}

	// Without it, a sign-in is as it was: a cookie that outlasts the
	// browser, and it outlasts the request.
	plain, r := loginFor(t, srv.URL, "admin", "password1", "")
	if c := sessionCookie(r); r.StatusCode != http.StatusOK || c == nil || c.MaxAge <= 0 {
		t.Fatalf("a plain sign-in: %d, cookie %q", r.StatusCode, r.Header.Get("Set-Cookie"))
	}
	turnAway(t, srv.URL, srv.client, id)
	if r := doJSON(t, plain, http.MethodGet, srv.URL+"/api/settings/workers", "", nil); r.StatusCode != http.StatusOK {
		t.Errorf("a plain sign-in after the request ended: %d", r.StatusCode)
	}
}

// A passkey signs in for an approval as a password does.
func TestApprovalSignInWithAPasskey(t *testing.T) {
	t.Parallel()
	var pool *workers.Server
	e := newPasskeyServer(t, func(d *Deps) {
		d.Version = "v3.3.0"
		var err error
		pool, err = workers.NewServer(t.Context(), workers.Options{Queries: d.Queries, Settings: d.Settings, Version: d.Version, Log: d.Log,
			Local: func(*http.Request) bool { return true }, Bus: d.Bus})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		d.Workers = pool
	})
	join := httptest.NewServer(pool)
	t.Cleanup(join.Close)
	t.Cleanup(pool.Close)
	machines := &workersEnv{testEnv: e.testEnv, pool: pool, join: join}

	admin := e.browser(t, "admin")
	e.confirm(t, admin)
	a := newAuthenticator()
	e.add(t, admin, a, "")
	member := e.browser(t, "alex")
	e.confirm(t, member)
	b := newAuthenticator()
	e.add(t, member, b, "")

	id, _, _ := askToJoin(t, machines, "cellar")
	page := e.browser(t, "")
	r := e.signInWith(t, page, a, map[string]any{"forApproval": id})
	if r.StatusCode != http.StatusOK || !untilClosed(r) {
		t.Fatalf("signing in for %s: %d %s, cookie %q", id, r.StatusCode, r.Body, r.Header.Get("Set-Cookie"))
	}
	if r := e.call(t, page, http.MethodGet, "/api/settings/workers", nil, pkOrigin); r.StatusCode != http.StatusOK {
		t.Fatalf("the hub: %d %s", r.StatusCode, r.Body)
	}
	ch, cancel := e.bus.Subscribe()
	defer cancel()
	if r := e.call(t, admin, http.MethodPost, "/api/settings/workers/requests/"+id+"/turn-away", nil, pkOrigin); r.StatusCode/100 != 2 {
		t.Fatalf("turning away: %d %s", r.StatusCode, r.Body)
	}
	if r := e.call(t, admin, http.MethodDelete, "/api/settings/workers/holds/"+id, nil, pkOrigin); r.StatusCode/100 != 2 {
		t.Fatalf("lifting the hold: %d %s", r.StatusCode, r.Body)
	}
	sessionsEnded(t, ch)
	if r := e.call(t, page, http.MethodGet, "/api/settings/workers", nil, pkOrigin); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("signed in once the request ended: %d", r.StatusCode)
	}

	other, _, _ := askToJoin(t, machines, "attic")
	for _, c := range []struct {
		what   string
		key    *passkeytest.Authenticator
		id     string
		status int
		typ    string
	}{
		{"a request turned away", a, id, http.StatusNotFound, approvalEndedType},
		{"a member's passkey", b, other, http.StatusForbidden, approvalNeedsAdminType},
	} {
		r := e.signInWith(t, e.browser(t, ""), c.key, map[string]any{"forApproval": c.id})
		var p struct{ Type string }
		_ = json.Unmarshal(r.Body, &p)
		if r.StatusCode != c.status || p.Type != c.typ || sessionCookie(r) != nil {
			t.Errorf("%s: %d %s, cookie %q", c.what, r.StatusCode, r.Body, r.Header.Get("Set-Cookie"))
		}
	}
	if r := e.signIn(t, e.browser(t, ""), a); r.StatusCode != http.StatusOK || sessionCookie(r) == nil || sessionCookie(r).MaxAge <= 0 {
		t.Errorf("a plain passkey sign-in: %d, cookie %q", r.StatusCode, r.Header.Get("Set-Cookie"))
	}
}

// A request that ends while its sign-in is made, after it was found
// waiting and before the sign-in is tied to it (here, withdrawn as the
// sign-in's bot check runs), ends the sign-in at once: 409
// approval-ended, and the cookie signs nobody in.
func TestApprovalEndsDuringItsSignIn(t *testing.T) {
	t.Parallel()
	var (
		mu       sync.Mutex
		withdraw func() int
		withdrew int
	)
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		if withdraw != nil {
			withdrew, withdraw = withdraw(), nil
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "error-codes": []string{}, "hostname": "localhost"})
	}))
	t.Cleanup(verify.Close)
	ts := turnstile.New()
	ts.URL = verify.URL
	gate := challenge.NewGate(ts, recaptcha.New(challenge.NewMeter(recaptcha.FreeChecks, "auth.recaptcha.checks", nil)))
	srv := newWorkersServer(t, "", "", func(d *Deps) {
		d.Challenge = gate
		d.Auth.SetChallenge(gate)
	})
	id, _, secret := askToJoin(t, srv, "cellar")
	mu.Lock()
	withdraw = func() int {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodDelete, srv.join.URL+workers.Prefix+"/ask/"+id, nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	mu.Unlock()
	useTurnstile(gate, tsPassSecret)

	jar, _ := cookiejar.New(nil)
	page := &http.Client{Jar: jar}
	r := doJSON(t, page, http.MethodPost, srv.URL+"/api/auth/login",
		`{"name":"admin","password":"password1","forApproval":"`+id+`","turnstileToken":"`+turnstile.DummyToken+`"}`, nil)
	mu.Lock()
	gone := withdrew
	mu.Unlock()
	if gone != http.StatusNoContent {
		t.Fatalf("the request wasn't withdrawn during the sign-in: %d", gone)
	}
	var p struct{ Type string }
	_ = json.Unmarshal(r.Body, &p)
	if r.StatusCode != http.StatusConflict || p.Type != approvalEndedType {
		t.Errorf("signing in as the request ended: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, page, http.MethodGet, srv.URL+"/api/settings/workers", "", nil); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("signed in for a request that ended: %d", r.StatusCode)
	}
}

// How an approval's request ended is told to the browser that held the
// sign-in made for it alone: one signed out while its request waits is
// told it waits, then how it ended; an ordinary sign-in that ended and a
// cookie that signs nobody in get the plain 401. A worker names the
// request it was approved from to admins alone, and one that joined with
// a key names none.
func TestApprovalEndedToItsBrowserAlone(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, fictionalWorkersKey, "", nil)
	joinWorker(t, srv, "den")
	member, _ := securityTestUser(t, srv.testEnv, "member")
	signedIn := func(r reply) string {
		t.Helper()
		var u struct{ SessionID string }
		if err := json.Unmarshal(r.Body, &u); r.StatusCode != http.StatusOK || err != nil || u.SessionID == "" {
			t.Fatalf("signing in: %d %s", r.StatusCode, r.Body)
		}
		return u.SessionID
	}
	revoke := func(session string) {
		t.Helper()
		if r := doJSON(t, srv.client, http.MethodDelete, srv.URL+"/api/auth/sessions/"+session, "", nil); r.StatusCode != http.StatusNoContent {
			t.Fatalf("signing %s out: %d %s", session, r.StatusCode, r.Body)
		}
	}
	plain := func(what string, c *http.Client) {
		t.Helper()
		r := doJSON(t, c, http.MethodGet, srv.URL+"/api/settings/workers", "", nil)
		var p map[string]any
		_ = json.Unmarshal(r.Body, &p)
		if _, typed := p["type"]; r.StatusCode != http.StatusUnauthorized || typed || p["outcome"] != nil {
			t.Errorf("%s: %d %s", what, r.StatusCode, r.Body)
		}
	}

	id, _, secret := askToJoin(t, srv, "cellar")
	page, r := loginFor(t, srv.URL, "admin", "password1", id)
	approving := signedIn(r)
	ordinary, r := loginFor(t, srv.URL, "admin", "password1", "")
	browsing := signedIn(r)
	if s := authStatusOf(t, ordinary, srv.URL); s.User == nil || s.ForApproval != "" {
		t.Errorf("the status of an ordinary sign-in: %+v", s)
	}
	revoke(approving)
	if said := endedOf(t, page, srv.URL); said.Type != approvalEndedType || said.Outcome == nil || *said.Outcome != (ApprovalOutcome{State: workers.EndedWaiting, Request: id}) {
		t.Errorf("signed out while its request waits: %+v", said)
	}
	revoke(browsing)
	plain("an ordinary sign-in that ended", ordinary)
	jar, _ := cookiejar.New(nil)
	made := &http.Client{Jar: jar}
	u, _ := url.Parse(srv.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: auth.CookieName, Value: strings.Repeat("7", 64)}})
	plain("a made-up cookie", made)
	withdraw(t, srv, id, secret)
	outcomeBecomes(t, page, srv.URL, ApprovalOutcome{State: workers.EndedGone, Request: id})

	// Approved, the worker names its request to admins; one joined with
	// a key names none, and members see neither.
	attic, code, _ := askToJoin(t, srv, "attic")
	if r := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/settings/workers/requests/"+attic+"/approve", `{"code":"`+code+`"}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("approving: %d %s", r.StatusCode, r.Body)
	}
	var hub WorkersHub
	if r := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings/workers", "", &hub); r.StatusCode != http.StatusOK {
		t.Fatalf("the hub: %d %s", r.StatusCode, r.Body)
	}
	requests := map[string]string{}
	for _, w := range hub.Workers {
		requests[w.Name] = w.Request
	}
	if len(requests) != 2 || requests["attic"] != attic || requests["den"] != "" {
		t.Errorf("the workers' requests: %v", requests)
	}
	for _, path := range []string{"/settings/workers", "/settings/workers/attic", "/settings/workers/requests", "/activity", "/auth/status", "/me"} {
		if r := doJSON(t, member, http.MethodGet, srv.URL+"/api"+path, "", nil); strings.Contains(string(r.Body), attic) {
			t.Errorf("a member read the request in %s: %s", path, r.Body)
		}
	}
}

// An approval sign-in is remembered until its request's ten minutes would
// have run out and workers.EndedKept after, by its own token alone, and
// no more than maxApprovalSignIns at once, the soonest to end going first.
func TestApprovalSignInsAreKeptForTheirTime(t *testing.T) {
	t.Parallel()
	start := time.Now()
	now := start
	a := newApprovalSignIns()
	a.now = func() time.Time { return now }
	until := start.Add(auth.ApprovalFor)
	a.add("token-one", "4be0a3c19d2f7e65", until)
	a.end("token-one", workers.Ended{How: workers.EndedGone})
	if _, ok := a.of("token-two"); ok {
		t.Error("another token's sign-in")
	}
	now = until.Add(workers.EndedKept - time.Second)
	if r, ok := a.of("token-one"); !ok || r.request != "4be0a3c19d2f7e65" || r.ended == nil || r.ended.How != workers.EndedGone {
		t.Errorf("just before its time: %+v %v", r, ok)
	}
	now = until.Add(workers.EndedKept)
	if _, ok := a.of("token-one"); ok {
		t.Error("kept past its time")
	}
	for i := range maxApprovalSignIns + 1 {
		a.add(strconv.Itoa(i), "9c1e5a0b7d3f2468", now.Add(time.Duration(i)*time.Second))
	}
	if _, ok := a.of("0"); ok || len(a.byKey) != maxApprovalSignIns {
		t.Errorf("kept %d, the first among them: %v", len(a.byKey), ok)
	}
	if _, ok := a.of(strconv.Itoa(maxApprovalSignIns)); !ok {
		t.Error("the last made wasn't kept")
	}
}

// A browser whose sign-in ended as its page left, cancelling its grant,
// is told the request was approved when another admin approves it before
// the cancel has reached the sign-in: the cancel is told, and then the
// approval, in that order.
func TestApprovalToldAfterACancelledGrant(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, "", "", nil)
	requests := srv.URL + "/api/settings/workers/requests/"
	id, code, _ := askToJoin(t, srv, "cellar")
	// Tied before the sign-in, this holds what the sign-in is told of the
	// cancel until the approval is made.
	held, release := make(chan struct{}, 1), make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	defer free()
	if err := srv.pool.ForApproval(id, func(how workers.Ended) {
		if how.How == workers.EndedWaiting {
			held <- struct{}{}
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	page, r := loginFor(t, srv.URL, "admin", "password1", id)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("signing in for %s: %d %s", id, r.StatusCode, r.Body)
	}
	if r := doJSON(t, page, http.MethodPost, requests+id+"/grant", `{}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("granting: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, page, http.MethodDelete, requests+id+"/grant", "", nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("cancelling: %d %s", r.StatusCode, r.Body)
	}
	select {
	case <-held:
	case <-time.After(10 * time.Second):
		t.Fatal("the cancel wasn't told")
	}
	if r := doJSON(t, srv.client, http.MethodPost, requests+id+"/approve", `{"code":"`+code+`"}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("approving: %d %s", r.StatusCode, r.Body)
	}
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	free()
	sessionsEnded(t, ch)
	var hub WorkersHub
	if r := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings/workers", "", &hub); r.StatusCode != http.StatusOK {
		t.Fatalf("the hub: %d %s", r.StatusCode, r.Body)
	}
	made := slices.IndexFunc(hub.Workers, func(w Worker) bool { return w.Request == id })
	if made < 0 {
		t.Fatalf("no worker names request %s: %+v", id, hub.Workers)
	}
	outcomeBecomes(t, page, srv.URL, ApprovalOutcome{State: workers.EndedApproved, Request: id, Worker: hub.Workers[made].Name, KeyID: hub.Workers[made].KeyID})
}
