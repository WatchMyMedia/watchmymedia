package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The viewers' operations that are declared and not built yet, asked as a
// member. Take one off as it is built.
func TestAIViewingNotBuiltYet(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	member, _ := securityTestUser(t, srv, "member")
	checkNotBuilt(t, srv, member, []aiCall{
		{id: "getShowRecap"},
		{id: "makeShowRecap"},
		{id: "reportShowRecap", body: `{"kind":"spoiler"}`},
		{id: "askLibrary", body: `{"question":"short comedies I haven't seen"}`},
		{id: "filterLibrary", body: `{"filter":{"kind":"movie","runtimeMax":100}}`},
		{id: "getTonight"},
		{id: "setTonight", body: `{"on":true}`},
		{id: "askAboutScene", body: `{"positionMs":754000,"question":"who"}`},
	})

	// The frame an answer is about is a plain route, and says the same.
	got := doJSON(t, member, http.MethodGet, srv.URL+"/api/files/1/frames/754000.jpg", "", nil)
	var p struct{ Type string }
	_ = json.Unmarshal(got.Body, &p)
	if got.StatusCode != http.StatusNotImplemented || p.Type != notBuiltType {
		t.Errorf("a frame -> %d %s, want 501 %s", got.StatusCode, got.Body, notBuiltType)
	}

	// The library grid's new filters, each alone; without them it answers
	// as it did.
	for _, query := range []string{"runtimeMax=100", "runtimeMin=60", "people=1,2", "genres=Comedy,Drama", "yearFrom=1990", "yearTo=1999", "filter=watched", "filters=hdr,watched"} {
		got := doJSON(t, member, http.MethodGet, srv.URL+"/api/libraries/1/items?"+query, "", nil)
		_ = json.Unmarshal(got.Body, &p)
		if got.StatusCode != http.StatusNotImplemented || p.Type != notBuiltType {
			t.Errorf("listLibraryItems?%s -> %d %s, want 501 %s", query, got.StatusCode, got.Body, notBuiltType)
		}
	}
	if got := doJSON(t, member, http.MethodGet, srv.URL+"/api/libraries/1/items?filters=hdr,unwatched&genre=Drama&decade=1990", "", nil); got.StatusCode != http.StatusOK {
		t.Errorf("listLibraryItems without them -> %d %s", got.StatusCode, got.Body)
	}

	if n, err := recapsKept(t.Context(), Deps{}); n != 0 || err != nil {
		t.Errorf("recapsKept = %d, %v, want none kept yet", n, err)
	}
}
