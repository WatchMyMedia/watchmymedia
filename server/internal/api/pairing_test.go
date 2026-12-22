package api

import (
	"net/http"
	"testing"
)

// Starting a pairing works from any origin, so a page on another site
// could use up its visitors' ten starts, and their TV got no code (the
// review of 2026-11-29). Such starts count apart; the apps' and the
// packaged TV apps' count as the address's own, as before, whether a TV
// gives the app's page the origin file://, none, or no Origin header at
// all, as the LG app's page does at an https or loopback address.
func TestPairingStartsFromOtherSitesCountApart(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	start := func(header ...string) int {
		return doJSON(t, &http.Client{}, http.MethodPost, srv.URL+"/api/auth/pair", `{"client":{"deviceId":"d","name":"n","product":"p","platform":"web","version":"1"}}`, nil, header...).StatusCode
	}
	page := []string{"Origin", "https://elsewhere.example", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors"}
	for i := range 12 {
		if code := start(page...); i < 10 && code != http.StatusOK || i >= 10 && code != http.StatusTooManyRequests {
			t.Fatalf("start %d from another site's page -> %d", i+1, code)
		}
	}
	// A page with no origin counts with them, with a browser's User-Agent
	// or over plain http, where a browser says no Sec-Fetch-Site: a frame
	// on any site is one.
	for _, frame := range [][]string{
		{"Origin", opaqueOrigin, "Sec-Fetch-Site", "cross-site", "User-Agent", browserUA},
		{"Origin", opaqueOrigin, "User-Agent", browserUA},
	} {
		if code := start(frame...); code != http.StatusTooManyRequests {
			t.Errorf("a start from a frame with no origin past the pages' ten (%v) -> %d", frame, code)
		}
	}
	// So does a site's page whose Origin something took away: its fetch
	// with mode no-cors says no content type, which huma reads as JSON.
	body := `{"client":{"deviceId":"d","name":"n","product":"p","platform":"web","version":"1"}}`
	if code := postRaw(t, srv.URL+"/api/auth/pair", body, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "User-Agent": browserUA}); code != http.StatusTooManyRequests {
		t.Errorf("a start from a page with Origin taken away past the pages' ten -> %d", code)
	}
	// The address's own: an app, a packaged TV app's page at file://, one
	// with no origin that says which app it is, and one that sends JSON with
	// no Origin header, which no site's page can.
	for i := range 10 {
		header := []string(nil)
		switch i % 4 {
		case 1:
			header = []string{"Origin", packagedAppOrigin, "Sec-Fetch-Site", "cross-site"}
		case 2:
			header = []string{"Origin", opaqueOrigin, "User-Agent", vegaTV}
		case 3:
			header = []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors", "User-Agent", webOSTV}
		}
		if code := start(header...); code != http.StatusOK {
			t.Fatalf("the address's own start %d -> %d", i+1, code)
		}
	}
	if code := start(); code != http.StatusTooManyRequests {
		t.Errorf("the address's own start past its ten -> %d", code)
	}
}

// A phone signing in through a page it opened in its own browser left that
// browser signed in as the person for 30 days, offered to the next person
// on a shared tablet; signing it out on approving would cancel the app's
// own sign-in. With endSession it signs out once the app is signed in.
func TestPairingApprovalCanEndTheBrowser(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	pair := func() PairingStart {
		var start PairingStart
		if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair", `{"client":{"deviceId":"tablet-1","name":"Kitchen tablet","product":"WatchMyMedia","platform":"android","version":"2.3.0"}}`, &start); res.StatusCode != http.StatusOK {
			t.Fatalf("start -> %d", res.StatusCode)
		}
		return start
	}
	claim := func(start PairingStart) PairingClaim {
		var c PairingClaim
		if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair/claim", `{"secret":"`+start.Secret+`"}`, &c); res.StatusCode != http.StatusOK || c.Status != "approved" {
			t.Fatalf("claim -> %d %+v", res.StatusCode, c)
		}
		return c
	}
	browserSignedIn := func() bool {
		return doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/auth/me", "", nil).StatusCode == http.StatusOK
	}

	// Without it, as today: the browser stays signed in.
	start := pair()
	if res := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/auth/pair/"+start.Code+"/approve", `{}`, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("approve -> %d", res.StatusCode)
	}
	claim(start)
	if !browserSignedIn() {
		t.Fatal("the browser signed out without asking")
	}

	// A device's token can't ask for it.
	tablet := claim(func() PairingStart {
		s := pair()
		doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/auth/pair/"+s.Code+"/approve", "", nil)
		return s
	}())
	start = pair()
	if res := doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/pair/"+start.Code+"/approve", `{"endSession":true}`, nil, "Authorization", "Bearer "+tablet.Token); res.StatusCode != http.StatusForbidden {
		t.Errorf("a device's token asking to end -> %d", res.StatusCode)
	}

	// With it: the app is signed in, then the browser isn't.
	if res := doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/auth/pair/"+start.Code+"/approve", `{"endSession":true}`, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("approve with endSession -> %d", res.StatusCode)
	}
	if !browserSignedIn() {
		t.Fatal("the browser signed out before the app was signed in")
	}
	app := claim(start)
	if res := doJSON(t, nil, http.MethodGet, srv.URL+"/api/auth/me", "", nil, "Authorization", "Bearer "+app.Token); res.StatusCode != http.StatusOK {
		t.Errorf("the app -> %d", res.StatusCode)
	}
	if browserSignedIn() {
		t.Error("the browser is still signed in")
	}
}
