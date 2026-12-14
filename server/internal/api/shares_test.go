package api

import (
	"net/http"
	"strings"
	"testing"
)

// A server that isn't a Windows service keeps no network sign-ins: the
// list says so, a sign-in is refused before any password is tried, and the
// folder check carries none of a service's fields.
func TestShareSignInsOnlyForAWindowsService(t *testing.T) {
	t.Parallel()
	env := newTestServer(t)
	var list ShareSignIns
	if r := doJSON(t, env.client, http.MethodGet, env.URL+"/api/settings/share-sign-ins", "", &list); r.StatusCode != http.StatusOK {
		t.Fatalf("list: %d %s", r.StatusCode, r.Body)
	}
	if list.Service || list.Account != "" || list.SignIns == nil || len(list.SignIns) != 0 {
		t.Fatalf("list: %+v", list)
	}
	r := doJSON(t, env.client, http.MethodPut, env.URL+"/api/settings/share-sign-ins", `{"path":"\\\\media-nas\\Movies","user":"wmm-reader","password":"right horse"}`, nil)
	if r.StatusCode != http.StatusConflict || strings.Contains(string(r.Body), "right horse") {
		t.Fatalf("sign in: %d %s", r.StatusCode, r.Body)
	}
	// A password too long is refused without being quoted back.
	long := strings.Repeat("p", 300)
	r = doJSON(t, env.client, http.MethodPut, env.URL+"/api/settings/share-sign-ins", `{"path":"\\\\media-nas\\Movies","user":"wmm-reader","password":"`+long+`"}`, nil)
	if r.StatusCode != http.StatusUnprocessableEntity || strings.Contains(string(r.Body), long) {
		t.Fatalf("long password: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, env.client, http.MethodDelete, env.URL+"/api/settings/share-sign-ins/media-nas", "", nil); r.StatusCode != http.StatusNotFound {
		t.Fatalf("remove: %d %s", r.StatusCode, r.Body)
	}
	var check PathCheck
	if r := doJSON(t, env.client, http.MethodPost, env.URL+"/api/settings/check-path", `{"path":`+quote(t.TempDir())+`}`, &check); r.StatusCode != http.StatusOK {
		t.Fatalf("check: %d %s", r.StatusCode, r.Body)
	}
	if !check.Readable || check.Account != "" || check.MappedDrive || check.Share != nil {
		t.Fatalf("check: %+v", check)
	}
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
