package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/settings"
)

// The address for people away from home is kept as the origin it means,
// changed and forgotten by admins, and seen by nobody else.
func TestOutsideAddress(t *testing.T) {
	t.Parallel()
	var logs auditBuffer
	e := newTestServerWith(t, func(d *Deps) { d.Log = slog.New(slog.NewJSONHandler(&logs, nil)) })
	read := func() (string, bool) {
		t.Helper()
		var raw map[string]json.RawMessage
		if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api/settings", "", &raw); r.StatusCode != http.StatusOK {
			t.Fatalf("settings -> %d", r.StatusCode)
		}
		var address string
		v, there := raw["outsideAddress"]
		if there {
			if err := json.Unmarshal(v, &address); err != nil {
				t.Fatal(err)
			}
		}
		return address, there
	}
	put := func(body string) reply {
		t.Helper()
		return doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", body, nil)
	}
	if got, there := read(); there {
		t.Fatalf("a new server has the address %q", got)
	}
	if r := put(`{"outsideAddress":" https://TV.example.net./login?next=1#top "}`); r.StatusCode != http.StatusOK || !bytes.Contains(r.Body, []byte(`"outsideAddress":"https://tv.example.net"`)) {
		t.Fatalf("saving -> %d %s", r.StatusCode, r.Body)
	}
	if v, _ := e.q.GetSetting(t.Context(), settings.KeyOutsideAddress); v != "https://tv.example.net" {
		t.Errorf("stored %q", v)
	}
	// One that names no server is refused, with nothing else in the request saved.
	if r := put(`{"outsideAddress":"https:/tv.example.net","serverName":"Lantern House"}`); r.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(r.Body), "look like a server address") {
		t.Errorf("a slip -> %d %s", r.StatusCode, r.Body)
	}
	if v, _ := e.q.GetSetting(t.Context(), settings.KeyServerName); v != "" {
		t.Errorf("the refused request renamed the server to %q", v)
	}
	// Another setting leaves it alone, and saving the same one again is no change.
	if r := put(`{"backupKeep":5}`); r.StatusCode != http.StatusOK {
		t.Fatalf("another setting -> %d", r.StatusCode)
	}
	if r := put(`{"outsideAddress":"tv.example.net"}`); r.StatusCode != http.StatusOK {
		t.Fatalf("the same address -> %d", r.StatusCode)
	}
	if got, _ := read(); got != "https://tv.example.net" {
		t.Errorf("kept %q", got)
	}
	if n := strings.Count(logs.String(), "address for people away from home saved"); n != 1 {
		t.Errorf("logged %d saves, want 1", n)
	}

	// Members neither read nor change it, and nothing public names it.
	createUser(t, e, "robin", "password2")
	robin := deviceLogin(t, e.URL, "robin", "password2", "robins-phone", "Robin's phone")
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		body := ""
		if method == http.MethodPut {
			body = `{"outsideAddress":"https://elsewhere.example"}`
		}
		if r := doJSON(t, nil, method, e.URL+"/api/settings", body, nil, "Authorization", "Bearer "+robin.Token); r.StatusCode != http.StatusForbidden {
			t.Errorf("a member's %s -> %d", method, r.StatusCode)
		}
	}
	for _, path := range []string{"/api/server", "/api/auth/status", "/api/health"} {
		if r := doJSON(t, nil, http.MethodGet, e.URL+path, "", nil); bytes.Contains(r.Body, []byte("tv.example.net")) {
			t.Errorf("%s tells a visitor the address: %s", path, r.Body)
		}
	}

	if r := put(`{"outsideAddress":""}`); r.StatusCode != http.StatusOK {
		t.Fatalf("forgetting -> %d", r.StatusCode)
	}
	if got, there := read(); there {
		t.Errorf("still kept: %q", got)
	}
}

// Away from home another address asks for the password, since people type
// theirs at the links made with it. The one already kept is no change.
func TestOutsideAddressAsksForThePasswordAway(t *testing.T) {
	t.Parallel()
	e := newTestServerWith(t, remoteAdminDeps)
	if err := e.q.SetSetting(t.Context(), db.SetSettingParams{Key: settings.KeyOutsideAddress, Value: "https://tv.example.net"}); err != nil {
		t.Fatal(err)
	}
	put := func(address string) reply {
		t.Helper()
		return doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", `{"outsideAddress":"`+address+`"}`, nil, remoteHTTPS...)
	}
	if r := put("tv.example.net/login"); r.StatusCode != http.StatusOK {
		t.Errorf("the address already kept -> %d %s", r.StatusCode, r.Body)
	}
	for _, address := range []string{"https://elsewhere.example", ""} {
		if r := put(address); r.StatusCode != http.StatusForbidden || !bytes.Contains(r.Body, []byte(confirmPasswordType)) {
			t.Errorf("%q without the password -> %d %s", address, r.StatusCode, r.Body)
		}
	}
	// A slip is told before the password is asked for.
	if r := put("https:/elsewhere.example"); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a slip -> %d %s", r.StatusCode, r.Body)
	}
	if v, _ := e.q.GetSetting(t.Context(), settings.KeyOutsideAddress); v != "https://tv.example.net" {
		t.Errorf("kept %q", v)
	}
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/auth/confirm", `{"password":"password1"}`, nil, remoteHTTPS...); r.StatusCode != http.StatusNoContent {
		t.Fatalf("confirm -> %d", r.StatusCode)
	}
	if r := put("elsewhere.example"); r.StatusCode != http.StatusOK || !bytes.Contains(r.Body, []byte(`"outsideAddress":"https://elsewhere.example"`)) {
		t.Errorf("with the password -> %d %s", r.StatusCode, r.Body)
	}
}
