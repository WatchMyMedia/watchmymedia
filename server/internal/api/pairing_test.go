package api

import (
	"net/http"
	"testing"
)

// Starting a pairing works from any origin, so a page on another site
// could use up its visitors' ten starts, and their TV got no code (the
// review of 2026-11-29). Such starts count apart; the apps' and the
// packaged TV apps' count as the address's own, as before.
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
	// The address's own: an app, then a packaged TV app's page.
	for i := range 10 {
		header := []string(nil)
		if i%2 == 1 {
			header = []string{"Origin", packagedAppOrigin, "Sec-Fetch-Site", "cross-site"}
		}
		if code := start(header...); code != http.StatusOK {
			t.Fatalf("the address's own start %d -> %d", i+1, code)
		}
	}
	if code := start(); code != http.StatusTooManyRequests {
		t.Errorf("the address's own start past its ten -> %d", code)
	}
}
