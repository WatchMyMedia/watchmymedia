package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/webpush"
	"watchmymedia/server/internal/webpush/webpushtest"
)

// testPushLookup stands in for DNS: push.example.test is on the internet,
// home.example.test in the home network, rebind.example.test both, and
// missing.example.test doesn't resolve.
func testPushLookup(_ context.Context, host string) ([]netip.Addr, error) {
	public, home := netip.MustParseAddr("93.184.215.14"), netip.MustParseAddr("192.168.1.20")
	switch host {
	case "push.example.test":
		return []netip.Addr{public}, nil
	case "home.example.test":
		return []netip.Addr{home}, nil
	case "rebind.example.test":
		return []netip.Addr{public, home}, nil
	}
	return nil, errors.New("no such host")
}

// pushClock is the sender's clock, which a test moves on.
type pushClock struct{ t time.Time }

func (c *pushClock) now() time.Time { return c.t }

// withPush gives the server a Web Push service that sends to svc, a push
// service on this machine, as it would to one on the internet: the guard
// lets loopback through and nothing else that isn't public.
func withPush(svc *webpushtest.PushService, clock *pushClock, into **WebPush) func(*Deps) {
	return func(d *Deps) {
		if d.Access == nil {
			d.Access = access.New(d.Queries, d.Conn, d.Log)
		}
		d.WebPush = NewWebPush(WebPushOptions{Queries: d.Queries, Settings: d.Settings, Access: d.Access, Log: d.Log,
			Allow:  func(a netip.Addr) bool { return a.IsLoopback() || netguard.Public(a) },
			Lookup: testPushLookup, TLS: svc.Client().Transport.(*http.Transport).TLSClientConfig, Now: clock.now})
		*into = d.WebPush
	}
}

// pushSetup starts a push service and returns it with the server's options
// for it; the service learns the server's key once the server is up
// (trustKey).
func pushSetup(t *testing.T) (*webpushtest.PushService, *pushClock) {
	t.Helper()
	svc := webpushtest.NewPushService()
	t.Cleanup(svc.Close)
	return svc, &pushClock{t: time.Now()}
}

func trustKey(t *testing.T, svc *webpushtest.PushService, p *WebPush) {
	t.Helper()
	keys, err := p.Keys(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	svc.PublicKey = keys.Public()
}

func subscribeBody(endpoint string, b *webpushtest.Browser, label string) string {
	body, _ := json.Marshal(NewWebPushSubscription{Endpoint: endpoint, Keys: WebPushSubscriptionKeys{P256DH: b.P256DH(), Auth: b.Auth()}, Label: label})
	return string(body)
}

func subscribe(t *testing.T, c *http.Client, base, endpoint string, b *webpushtest.Browser, label string, headers ...string) (WebPushSubscription, reply) {
	t.Helper()
	var out WebPushSubscription
	r := doJSON(t, c, http.MethodPost, base+"/api/web-push/subscriptions", subscribeBody(endpoint, b, label), &out, headers...)
	return out, r
}

func pushSubscriptions(t *testing.T, c *http.Client, base string, headers ...string) []WebPushSubscription {
	t.Helper()
	var out WebPushSubscriptionList
	if r := doJSON(t, c, http.MethodGet, base+"/api/web-push/subscriptions", "", &out, headers...); r.StatusCode != http.StatusOK {
		t.Fatalf("list = %d %s", r.StatusCode, r.Body)
	}
	return out.Subscriptions
}

// decrypted reads a push as the browser does.
func decrypted(t *testing.T, b *webpushtest.Browser, p webpushtest.Push) WebPushMessage {
	t.Helper()
	plain, err := b.Decrypt(p.Body)
	if err != nil {
		t.Fatalf("decrypt %s: %v", p.Path, err)
	}
	var m WebPushMessage
	dec := json.NewDecoder(strings.NewReader(string(plain)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("payload %s: %v", plain, err)
	}
	return m
}

// The key is made once, kept in settings and given to everyone signed in;
// a subscription is checked (an https address that leads to the internet,
// keys that are keys) and named, belongs to its person and their sign-in,
// replaces itself, and is capped per person.
func TestWebPushSubscriptions(t *testing.T) {
	t.Parallel()
	svc, clock := pushSetup(t)
	var push *WebPush
	srv := newTestServerWith(t, withPush(svc, clock, &push))
	member, account := securityTestUser(t, srv, "member")
	browser := webpushtest.NewBrowser()

	var key WebPushKey
	if r := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/web-push/key", "", &key); r.StatusCode != http.StatusOK {
		t.Fatalf("key = %d %s", r.StatusCode, r.Body)
	}
	var again WebPushKey
	doJSON(t, member, http.MethodGet, srv.URL+"/api/web-push/key", "", &again)
	stored, err := settings.New(srv.q).Get(t.Context(), settings.KeyWebPushKey, "")
	if err != nil || stored == "" {
		t.Fatalf("stored key %q, %v", stored, err)
	}
	if keys, err := webpush.ParseKeys(stored); err != nil || keys.Public() != key.PublicKey || again != key || len(key.PublicKey) != 87 {
		t.Errorf("key %q, the member's %q, stored %v", key.PublicKey, again.PublicKey, err)
	}
	if r := doJSON(t, &http.Client{}, http.MethodGet, srv.URL+"/api/web-push/key", "", nil); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("the key signed out = %d", r.StatusCode)
	}

	// Refused: where the address leads, and what it is. This server's
	// guard lets loopback through, for the push service the other tests
	// send to: this machine is checked on a server with the guard it
	// ships with.
	plain := newTestServer(t)
	for _, c := range []struct {
		what, endpoint string
		on             *testEnv
		status         int
		typ            string
	}{
		{"plain http", "http://push.example.test/send/a", srv, http.StatusUnprocessableEntity, pushEndpointType},
		{"credentials", "https://user:pw@push.example.test/send/a", srv, http.StatusUnprocessableEntity, pushEndpointType},
		{"this machine", "https://127.0.0.1:9/send/a", plain, http.StatusUnprocessableEntity, pushEndpointType},
		{"this machine over IPv6", "https://[::1]/send/a", plain, http.StatusUnprocessableEntity, pushEndpointType},
		{"an IPv4 address in IPv6", "https://[::ffff:192.168.1.4]/send/a", srv, http.StatusUnprocessableEntity, pushEndpointType},
		{"the home network", "https://10.0.0.8/send/a", srv, http.StatusUnprocessableEntity, pushEndpointType},
		{"a name in the home network", "https://home.example.test/send/a", srv, http.StatusUnprocessableEntity, pushEndpointType},
		{"a name that is also in the home network", "https://rebind.example.test/send/a", srv, http.StatusUnprocessableEntity, pushEndpointType},
		{"a name that doesn't resolve", "https://missing.example.test/send/a", srv, http.StatusServiceUnavailable, ""},
		{"too long", "https://push.example.test/" + strings.Repeat("a", webpush.MaxEndpoint), srv, http.StatusUnprocessableEntity, ""},
	} {
		_, r := subscribe(t, c.on.client, c.on.URL, c.endpoint, browser, "")
		var p struct{ Type string }
		_ = json.Unmarshal(r.Body, &p)
		if r.StatusCode != c.status || (c.typ != "" && p.Type != c.typ) {
			t.Errorf("%s: %d %s", c.what, r.StatusCode, r.Body)
		}
		if strings.Contains(string(r.Body), "/send/a") {
			t.Errorf("%s: the refusal quotes the address: %s", c.what, r.Body)
		}
	}
	if n, err := srv.q.CountPushSubscriptions(t.Context(), 1); err != nil || n != 0 {
		t.Fatalf("refused subscriptions kept: %d, %v", n, err)
	}
	for _, keys := range [][2]string{{"not-a-key", browser.Auth()}, {browser.P256DH(), "c2hvcnQ"}, {strings.Repeat("A", 87), browser.Auth()}} {
		body := fmt.Sprintf(`{"endpoint":"https://push.example.test/send/a","keys":{"p256dh":%q,"auth":%q}}`, keys[0], keys[1])
		if r := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/web-push/subscriptions", body, nil); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("keys %q: %d %s", keys, r.StatusCode, r.Body)
		}
	}
	// What the browser's toJSON() gives, expirationTime null included.
	body := fmt.Sprintf(`{"endpoint":"https://push.example.test/send/js","expirationTime":null,"keys":{"p256dh":%q,"auth":%q}}`, browser.P256DH(), browser.Auth())
	var fromJS WebPushSubscription
	if r := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/web-push/subscriptions", body, &fromJS, "User-Agent",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"); r.StatusCode != http.StatusCreated {
		t.Fatalf("toJSON() = %d %s", r.StatusCode, r.Body)
	}
	if fromJS.Label == "" || fromJS.PushService != "push.example.test" || !fromJS.Current || fromJS.CreatedAt.IsZero() || fromJS.LastUsedAt != nil || fromJS.ID == "" {
		t.Errorf("added = %+v", fromJS)
	}

	// Named as asked, spaces folded and cut; added again, it replaces itself.
	first, r := subscribe(t, srv.client, srv.URL, "https://push.example.test/send/a", browser, "  Kitchen\n laptop  ")
	if r.StatusCode != http.StatusCreated || first.Label != "Kitchen laptop" {
		t.Fatalf("add = %d %s", r.StatusCode, r.Body)
	}
	long, _ := subscribe(t, srv.client, srv.URL, "https://push.example.test/send/a", browser, strings.Repeat("é", maxPushLabel))
	if long.ID == first.ID || long.Label != strings.Repeat("é", maxPushLabel) {
		t.Errorf("again = %+v", long)
	}
	if r := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/web-push/subscriptions", subscribeBody("https://push.example.test/send/a", browser, strings.Repeat("é", maxPushLabel+1)), nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a label too long = %d", r.StatusCode)
	}
	if got := pushSubscriptions(t, srv.client, srv.URL); len(got) != 2 || got[0].ID != long.ID || got[1].ID != fromJS.ID {
		t.Fatalf("listed = %+v", got)
	}

	// The member's own: theirs alone, and they can't remove the admin's.
	mine, r := subscribe(t, member, srv.URL, "https://push.example.test/send/member", browser, "Phone")
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("the member's = %d %s", r.StatusCode, r.Body)
	}
	if got := pushSubscriptions(t, member, srv.URL); len(got) != 1 || got[0].ID != mine.ID || !got[0].Current {
		t.Errorf("the member's list = %+v", got)
	}
	if r := doJSON(t, member, http.MethodDelete, srv.URL+"/api/web-push/subscriptions/"+long.ID, "", nil); r.StatusCode != http.StatusNoContent {
		t.Errorf("the member removing the admin's = %d", r.StatusCode)
	}
	if got := pushSubscriptions(t, srv.client, srv.URL); len(got) != 2 {
		t.Errorf("the member removed the admin's: %+v", got)
	}
	// Seeing the server as the member lists none, and turns none on.
	as := []string{viewAsHeader, strconv.FormatInt(account.ID, 10)}
	if got := pushSubscriptions(t, srv.client, srv.URL, as...); len(got) != 0 {
		t.Errorf("seen as the member = %+v", got)
	}
	if _, r := subscribe(t, srv.client, srv.URL, "https://push.example.test/send/as", browser, "", as...); r.StatusCode != http.StatusForbidden {
		t.Errorf("subscribing seen as the member = %d %s", r.StatusCode, r.Body)
	}

	// The cap, which the member's browsers don't count toward; a browser
	// already on it subscribes again.
	for i := 2; i < maxPushSubscriptions; i++ {
		if _, r := subscribe(t, srv.client, srv.URL, fmt.Sprintf("https://push.example.test/send/%d", i), browser, ""); r.StatusCode != http.StatusCreated {
			t.Fatalf("subscription %d = %d %s", i+1, r.StatusCode, r.Body)
		}
	}
	_, r = subscribe(t, srv.client, srv.URL, "https://push.example.test/send/over", browser, "")
	var refusal struct{ Type string }
	_ = json.Unmarshal(r.Body, &refusal)
	if r.StatusCode != http.StatusConflict || refusal.Type != pushLimitType {
		t.Errorf("past the cap = %d %s", r.StatusCode, r.Body)
	}
	if _, r := subscribe(t, srv.client, srv.URL, "https://push.example.test/send/a", browser, "Again"); r.StatusCode != http.StatusCreated {
		t.Errorf("again at the cap = %d %s", r.StatusCode, r.Body)
	}
	// The member subscribing with an address the admin's browser had takes
	// it over; refused at the cap, they'd have left it.
	if _, r := subscribe(t, member, srv.URL, "https://push.example.test/send/2", browser, ""); r.StatusCode != http.StatusCreated {
		t.Errorf("taking over = %d", r.StatusCode)
	}
	if got := pushSubscriptions(t, srv.client, srv.URL); len(got) != maxPushSubscriptions-1 {
		t.Errorf("after the member took one over: %d", len(got))
	}

	// Removed, and removed again.
	for range 2 {
		if r := doJSON(t, srv.client, http.MethodDelete, srv.URL+"/api/web-push/subscriptions/"+fromJS.ID, "", nil); r.StatusCode != http.StatusNoContent {
			t.Errorf("remove = %d %s", r.StatusCode, r.Body)
		}
	}
	if got := pushSubscriptions(t, srv.client, srv.URL); len(got) != maxPushSubscriptions-2 {
		t.Errorf("after removing: %d", len(got))
	}

	// Signing out ends the browser's notifications.
	if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/auth/logout", "", nil); r.StatusCode >= 300 {
		t.Fatalf("sign out = %d %s", r.StatusCode, r.Body)
	}
	if n, err := srv.q.CountPushSubscriptions(t.Context(), account.ID); err != nil || n != 0 {
		t.Errorf("the member's after signing out: %d, %v", n, err)
	}
}

// pushFollowEnv is followEnv whose server sends to a push service here.
type pushFollowEnv struct {
	followEnv
	push    *WebPush
	svc     *webpushtest.PushService
	clock   *pushClock
	browser *webpushtest.Browser
}

func newPushFollowEnv(t *testing.T) pushFollowEnv {
	t.Helper()
	svc, clock := pushSetup(t)
	var push *WebPush
	e := pushFollowEnv{followEnv: followEnv{newListsEnv(t, withPush(svc, clock, &push))}, svc: svc, clock: clock, browser: webpushtest.NewBrowser()}
	e.push = push
	trustKey(t, svc, push)
	return e
}

func (e pushFollowEnv) subscribe(name string) WebPushSubscription {
	e.t.Helper()
	s, r := subscribe(e.t, e.client, e.URL, e.svc.Endpoint(name), e.browser, name)
	if r.StatusCode != http.StatusCreated {
		e.t.Fatalf("subscribe %s = %d %s", name, r.StatusCode, r.Body)
	}
	return s
}

// check runs one of the sender's checks and returns the pushes it made.
func (e pushFollowEnv) check() []webpushtest.Push {
	e.t.Helper()
	before := len(e.svc.Pushes())
	e.push.check(e.t.Context())
	if errs := e.svc.Errors(); len(errs) > 0 {
		e.t.Fatalf("the push service refused: %v", errs)
	}
	return e.svc.Pushes()[before:]
}

// New episodes of followed shows go to each of the person's browsers, once,
// encrypted to each and worded as the web's notices: one show's own, or
// several shows' together; what arrived before the browser subscribed
// isn't sent.
func TestWebPushSendsNewEpisodes(t *testing.T) {
	t.Parallel()
	e := newPushFollowEnv(t)
	tide, tideEps := e.show(e.tv, 7001, "Tidewater", 4)
	point, pointEps := e.show(e.tv, 7002, "Lantern Point", 1)
	_, quietEps := e.show(e.tv, 7003, "Not Followed", 1)
	e.follow(e.admin, tide)
	e.follow(e.admin, point)
	e.arrive(tideEps[0], time.Hour, false) // before subscribing

	e.subscribe("laptop")
	if got := e.check(); len(got) != 0 {
		t.Fatalf("sent what arrived before subscribing: %d", len(got))
	}
	e.arrive(tideEps[1], time.Hour, false)
	e.arrive(quietEps[0], time.Hour, false) // a show not followed
	got := e.check()
	if len(got) != 1 {
		t.Fatalf("%d pushes", len(got))
	}
	p := got[0]
	want := WebPushMessage{Type: "new-episodes", Title: "New episode · Tidewater", Body: "S1 E2 · Chapter 2",
		Path: fmt.Sprintf("/shows/%d/seasons/1/episodes/%d", tide, tideEps[1]), Tag: fmt.Sprintf("new-episodes:%d", tide)}
	if m := decrypted(t, e.browser, p); m != want {
		t.Errorf("push = %+v, want %+v", m, want)
	}
	if p.Path != "/push/laptop" || p.Header.Get("TTL") != "86400" || p.Header.Get("Urgency") != "low" || p.Header.Get("Content-Encoding") != "aes128gcm" {
		t.Errorf("push to %s with %v", p.Path, p.Header)
	}
	if u, _ := url.Parse(e.svc.URL); p.Claims.Aud != "https://"+u.Host || p.Claims.Sub != webpush.Subject {
		t.Errorf("claims = %+v", p.Claims)
	}
	if subs := pushSubscriptions(t, e.client, e.URL); len(subs) != 1 || subs[0].LastUsedAt == nil {
		t.Errorf("last used = %+v", subs)
	}
	if got := e.check(); len(got) != 0 {
		t.Errorf("sent again: %d", len(got))
	}

	// A second browser, and several of one show's episodes and another
	// show's: one push to each browser, the newest arrival's show first.
	phone := webpushtest.NewBrowser()
	if _, r := subscribe(t, e.client, e.URL, e.svc.Endpoint("phone"), phone, "Phone"); r.StatusCode != http.StatusCreated {
		t.Fatal(r.StatusCode)
	}
	e.arrive(tideEps[2], 90*time.Minute, false)
	e.arrive(tideEps[3], 80*time.Minute, false)
	e.arrive(pointEps[0], 70*time.Minute, false)
	got = e.check()
	if len(got) != 2 {
		t.Fatalf("%d pushes to two browsers", len(got))
	}
	byPath := map[string]webpushtest.Push{got[0].Path: got[0], got[1].Path: got[1]}
	// The phone subscribed after the laptop was last sent to, so it starts
	// from where it subscribed: the same three episodes.
	want = WebPushMessage{Type: "new-episodes", Title: "3 new episodes", Body: "Lantern Point and Tidewater", Path: "/", Tag: "new-episodes"}
	if m := decrypted(t, e.browser, byPath["/push/laptop"]); m != want {
		t.Errorf("laptop = %+v, want %+v", m, want)
	}
	if m := decrypted(t, phone, byPath["/push/phone"]); m != want {
		t.Errorf("phone = %+v, want %+v", m, want)
	}
	// Encrypted to each browser: the laptop can't read the phone's.
	if _, err := e.browser.Decrypt(byPath["/push/phone"].Body); err == nil {
		t.Error("the laptop read the phone's push")
	}
}

// What a push says, for one show and for several: the web's own wording.
func TestWebPushMessage(t *testing.T) {
	t.Parallel()
	show := func(id int64, title string, count int, eps ...[3]any) NewEpisodeGroup {
		g := NewEpisodeGroup{Show: NewEpisodeShow{ID: id, Title: title}, Count: count}
		for i, ep := range eps {
			e := NewEpisode{ID: int64(100 + i), Season: int64(ep[0].(int)), Number: int64(ep[1].(int)), Title: ep[2].(string)}
			g.Episodes = append(g.Episodes, e)
		}
		if len(g.Episodes) > 0 {
			g.Open = NewEpisodeOpen{EpisodeID: g.Episodes[0].ID, Season: g.Episodes[0].Season, Number: g.Episodes[0].Number}
		}
		return g
	}
	long := strings.Repeat("Long ", 30)
	for _, c := range []struct {
		groups      []NewEpisodeGroup
		title, body string
		path, tag   string
	}{
		{[]NewEpisodeGroup{show(7, "Tidewater", 1, [3]any{2, 3, "Who Is There?"})}, "New episode · Tidewater", "S2 E3 · Who Is There?", "/shows/7/seasons/2/episodes/100", "new-episodes:7"},
		{[]NewEpisodeGroup{show(7, "Tidewater", 1, [3]any{2, 3, ""})}, "New episode · Tidewater", "S2 E3", "/shows/7/seasons/2/episodes/100", "new-episodes:7"},
		{[]NewEpisodeGroup{show(7, "Tidewater", 3, [3]any{3, 7, "a"}, [3]any{3, 8, "b"}, [3]any{3, 9, "c"})}, "3 new episodes · Tidewater", "S3 E7 to E9", "/shows/7/seasons/3/episodes/100", "new-episodes:7"},
		{[]NewEpisodeGroup{show(7, "Tidewater", 2, [3]any{2, 10, "a"}, [3]any{3, 2, "b"})}, "2 new episodes · Tidewater", "S2 E10 to S3 E2", "/shows/7/seasons/2/episodes/100", "new-episodes:7"},
		{[]NewEpisodeGroup{show(7, "Tidewater", 9, [3]any{1, 1, "a"}, [3]any{1, 2, "b"})}, "9 new episodes · Tidewater", "From S1 E1", "/shows/7/seasons/1/episodes/100", "new-episodes:7"},
		{[]NewEpisodeGroup{show(7, long, 1, [3]any{1, 1, long})}, "New episode · " + strings.TrimSpace(long[:pushTitleMax-1]) + "…", "S1 E1 · " + strings.TrimSpace(long[:pushTitleMax-1]) + "…", "/shows/7/seasons/1/episodes/100", "new-episodes:7"},
		{[]NewEpisodeGroup{show(7, "Tidewater", 2), show(8, "Lantern Point", 1)}, "3 new episodes", "Tidewater and Lantern Point", "/", "new-episodes"},
		{[]NewEpisodeGroup{show(7, "A", 1), show(8, "B", 1), show(9, "C", 1)}, "3 new episodes", "A, B and 1 more show", "/", "new-episodes"},
		{[]NewEpisodeGroup{show(7, "A", 1), show(8, "B", 1), show(9, "C", 1), show(10, "D", 4)}, "7 new episodes", "A, B and 2 more shows", "/", "new-episodes"},
	} {
		m := pushMessage(c.groups)
		if m.Type != "new-episodes" || m.Title != c.title || m.Body != c.body || m.Path != c.path || m.Tag != c.tag {
			t.Errorf("%s: %+v", c.title, m)
		}
	}
}

// A browser whose subscription the push service says has gone (410) or
// never was (404) is removed; the others stay.
func TestWebPushRemovesGoneSubscriptions(t *testing.T) {
	t.Parallel()
	e := newPushFollowEnv(t)
	tide, eps := e.show(e.tv, 7001, "Tidewater", 1)
	e.follow(e.admin, tide)
	e.svc.Answer = func(path string) (int, http.Header) {
		switch path {
		case "/push/gone":
			return http.StatusGone, nil
		case "/push/missing":
			return http.StatusNotFound, nil
		}
		return http.StatusCreated, nil
	}
	e.subscribe("gone")
	e.subscribe("missing")
	e.subscribe("here")
	e.arrive(eps[0], time.Hour, false)
	if got := e.check(); len(got) != 3 {
		t.Fatalf("%d pushes", len(got))
	}
	subs := pushSubscriptions(t, e.client, e.URL)
	if len(subs) != 1 || subs[0].Label != "here" {
		t.Errorf("left = %+v", subs)
	}
}

// A push service that asks for less (429) or fails (5xx) is left alone for
// as long as it asked, or a minute and then longer, with every browser
// behind it: no storm of tries. Its browsers' arrivals wait, and the next
// push carries them all.
func TestWebPushBacksOff(t *testing.T) {
	t.Parallel()
	e := newPushFollowEnv(t)
	tide, eps := e.show(e.tv, 7001, "Tidewater", 3)
	e.follow(e.admin, tide)
	status, retry := http.StatusTooManyRequests, "120"
	e.svc.Answer = func(string) (int, http.Header) {
		if status == http.StatusCreated {
			return status, nil
		}
		h := http.Header{}
		if retry != "" {
			h.Set("Retry-After", retry)
		}
		return status, h
	}
	e.subscribe("a")
	e.subscribe("b")
	e.arrive(eps[0], time.Hour, false)
	if got := e.check(); len(got) != 1 {
		t.Fatalf("first check: %d tries, want one before leaving the push service alone", len(got))
	}
	if got := e.check(); len(got) != 0 {
		t.Errorf("tried again within its Retry-After: %d", len(got))
	}
	e.clock.t = e.clock.t.Add(119 * time.Second)
	if got := e.check(); len(got) != 0 {
		t.Errorf("tried again a second early: %d", len(got))
	}
	// Failing again, without saying how long: two minutes, then four, as
	// failures follow one another.
	status, retry = http.StatusServiceUnavailable, ""
	e.clock.t = e.clock.t.Add(2 * time.Second)
	if got := e.check(); len(got) != 1 {
		t.Fatalf("after its Retry-After: %d tries", len(got))
	}
	e.clock.t = e.clock.t.Add(61 * time.Second)
	if got := e.check(); len(got) != 0 {
		t.Errorf("tried again a minute after the second failure: %d", len(got))
	}
	e.clock.t = e.clock.t.Add(60 * time.Second)
	if got := e.check(); len(got) != 1 {
		t.Fatalf("two minutes on: %d tries", len(got))
	}
	e.clock.t = e.clock.t.Add(3 * time.Minute)
	if got := e.check(); len(got) != 0 {
		t.Errorf("tried again three minutes after the third failure: %d", len(got))
	}
	// It recovers: both browsers hear of both episodes, in one push each.
	status = http.StatusCreated
	e.arrive(eps[1], time.Hour, false)
	e.clock.t = e.clock.t.Add(61 * time.Second)
	got := e.check()
	if len(got) != 2 {
		t.Fatalf("recovered: %d pushes", len(got))
	}
	for _, p := range got {
		if m := decrypted(t, e.browser, p); m.Title != "2 new episodes · Tidewater" || m.Body != "S1 E1 to E2" {
			t.Errorf("%s: %+v", p.Path, m)
		}
	}
	if got := e.check(); len(got) != 0 {
		t.Errorf("after recovering, sent again: %d", len(got))
	}
}

// A push carries only what its person may see, by the same limits as the
// feed in the apps: the member's hidden show is never named, though they
// follow it, while the admin hears of it.
func TestWebPushLimits(t *testing.T) {
	t.Parallel()
	svc, clock := pushSetup(t)
	var push *WebPush
	srv := newTestServerWith(t, withPush(svc, clock, &push))
	w := seedLimitsWorld(t, srv)
	trustKey(t, svc, push)
	memberBrowser, adminBrowser := webpushtest.NewBrowser(), webpushtest.NewBrowser()
	if _, r := subscribe(t, w.member, srv.URL, svc.Endpoint("member"), memberBrowser, ""); r.StatusCode != http.StatusCreated {
		t.Fatalf("the member's = %d %s", r.StatusCode, r.Body)
	}
	if _, r := subscribe(t, srv.client, srv.URL, svc.Endpoint("admin"), adminBrowser, ""); r.StatusCode != http.StatusCreated {
		t.Fatalf("the admin's = %d %s", r.StatusCode, r.Body)
	}
	// From the start of the arrivals, which seedLimitsRows made before.
	if _, err := srv.conn.ExecContext(t.Context(), `UPDATE push_subscriptions SET after_arrival = 0`); err != nil {
		t.Fatal(err)
	}
	push.check(t.Context())
	pushes := svc.Pushes()
	if len(pushes) != 2 || len(svc.Errors()) > 0 {
		t.Fatalf("%d pushes, refused %v", len(pushes), svc.Errors())
	}
	for _, p := range pushes {
		switch p.Path {
		case "/push/member":
			plain, err := memberBrowser.Decrypt(p.Body)
			if err != nil {
				t.Fatal(err)
			}
			noMarker(t, "the member's push", plain)
			if m := decrypted(t, memberBrowser, p); m.Title != "New episode · Harbour Lights" || m.Body != "S1 E1 · Pilot" ||
				m.Path != fmt.Sprintf("/shows/%d/seasons/1/episodes/%d", w.visibleShow, w.visibleEpisode) {
				t.Errorf("the member's push = %+v", m)
			}
		case "/push/admin":
			if m := decrypted(t, adminBrowser, p); m.Title != "New episode · Zebrahidden Harbour" {
				t.Errorf("the admin's push = %+v", m)
			}
		default:
			t.Errorf("a push to %s", p.Path)
		}
	}
}

// A subscription whose address now leads into the home network (its name
// resolving somewhere else since) is refused as the push connects, sends
// nothing there and is removed.
func TestWebPushGuardAtSend(t *testing.T) {
	t.Parallel()
	e := newPushFollowEnv(t)
	tide, eps := e.show(e.tv, 7001, "Tidewater", 1)
	e.follow(e.admin, tide)
	e.subscribe("a")
	e.arrive(eps[0], time.Hour, false)
	// The push service is on loopback, which the guard the server ships
	// with refuses.
	e.push.allow = netguard.Public
	e.push.client = nil
	if got := e.check(); len(got) != 0 {
		t.Fatalf("sent through the guard: %d", len(got))
	}
	if subs := pushSubscriptions(t, e.client, e.URL); len(subs) != 0 {
		t.Errorf("left = %+v", subs)
	}
}

// The new reply field is optional, and the routes are where the apps will
// look.
func TestWebPushContract(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	var doc struct {
		Paths      map[string]map[string]struct{ OperationID string }
		Components struct {
			Schemas map[string]struct {
				Required   []string
				Properties map[string]any
			}
		}
	}
	if r := doJSON(t, srv.client, http.MethodGet, srv.URL+OpenAPIPath+".json", "", &doc); r.StatusCode != http.StatusOK {
		t.Fatalf("document = %d", r.StatusCode)
	}
	for path, ops := range map[string]map[string]string{
		"/api/web-push/key":                {"get": "getWebPushKey"},
		"/api/web-push/subscriptions":      {"get": "listWebPushSubscriptions", "post": "addWebPushSubscription"},
		"/api/web-push/subscriptions/{id}": {"delete": "removeWebPushSubscription"},
	} {
		for method, id := range ops {
			if doc.Paths[path][method].OperationID != id {
				t.Errorf("%s %s = %q, want %s", method, path, doc.Paths[path][method].OperationID, id)
			}
		}
	}
	sub := doc.Components.Schemas["WebPushSubscription"]
	if !slices.Contains(sub.Required, "id") || slices.Contains(sub.Required, "lastUsedAt") {
		t.Errorf("WebPushSubscription requires %v", sub.Required)
	}
	if n := doc.Components.Schemas["NewWebPushSubscription"]; slices.Contains(n.Required, "label") || slices.Contains(n.Required, "expirationTime") {
		t.Errorf("NewWebPushSubscription requires %v", n.Required)
	}
}
