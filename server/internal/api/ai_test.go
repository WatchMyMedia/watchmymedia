package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
)

// aiCall is one request to an AI operation, by its operation ID: query
// and body are what it needs to pass validation.
type aiCall struct{ id, query, body string }

// operation finds an operation's method and path in the API's own document,
// with 1 for every path parameter.
func operation(t *testing.T, h huma.API, id string) (method, path string) {
	t.Helper()
	for p, item := range h.OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Patch} {
			if op != nil && op.OperationID == id {
				return op.Method, pathParam.ReplaceAllString(p, "1")
			}
		}
	}
	t.Fatalf("no operation %s", id)
	return "", ""
}

// checkNotBuilt asks each operation as c and expects the answer of one
// that is declared and not built: 501 with the not-built problem type. An
// area's test lists the operations it has yet to build and takes each off
// the list as it builds it.
func checkNotBuilt(t *testing.T, srv *testEnv, c *http.Client, calls []aiCall) {
	t.Helper()
	for _, call := range calls {
		method, path := operation(t, srv.api, call.id)
		got := doJSON(t, c, method, srv.URL+path+call.query, call.body, nil)
		var p struct {
			Type, Detail string
			Status       int
		}
		_ = json.Unmarshal(got.Body, &p)
		if got.StatusCode != http.StatusNotImplemented || p.Type != notBuiltType || p.Status != http.StatusNotImplemented || p.Detail == "" {
			t.Errorf("%s (%s %s) -> %d %s, want 501 %s", call.id, method, path, got.StatusCode, got.Body, notBuiltType)
		}
	}
}

// aiOperations are the AI features' operations in the API's document: by
// tag, and the two of a play's log, which are Activity's.
func aiOperations(t *testing.T, h huma.API) map[string][2]string {
	t.Helper()
	out := map[string][2]string{}
	for p, item := range h.OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Patch} {
			if op == nil {
				continue
			}
			if slices.Contains(op.Tags, aiTag) || slices.Contains(op.Tags, matchingTag) || op.OperationID == "getPlayLog" || op.OperationID == "explainPlay" {
				out[op.OperationID] = [2]string{op.Method, pathParam.ReplaceAllString(p, "1")}
			}
		}
	}
	return out
}

// With no Gateway given, which is a server whose admin never turned AI
// on, the server says AI is off and the replies released apps read are as
// they were.
func TestAIIsOffByDefault(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	var status ai.Status
	if got := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/ai", "", &status); got.StatusCode != http.StatusOK {
		t.Fatalf("getAI -> %d %s", got.StatusCode, got.Body)
	}
	if status.State != ai.StateOff || status.Key != nil || len(status.Features) != len(ai.Features) {
		t.Fatalf("getAI = %+v, want off with every feature listed", status)
	}
	for _, f := range status.Features {
		if f.Available || f.Reason != string(ai.ReasonOff) {
			t.Errorf("feature %s = %+v, want unavailable because AI is off", f.Feature, f)
		}
	}

	for _, path := range []string{"/api/auth/me", "/api/auth/status"} {
		got := doJSON(t, srv.client, http.MethodGet, srv.URL+path, "", nil)
		if got.StatusCode != http.StatusOK || strings.Contains(string(got.Body), `"ai"`) {
			t.Errorf("%s -> %d %s, want no ai while AI is off", path, got.StatusCode, got.Body)
		}
	}

	// The library grid without the new filters is not touched by them.
	if got := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/libraries/1/items?filter=unwatched&genre=Drama", "", nil); got.StatusCode != http.StatusOK {
		t.Errorf("listLibraryItems -> %d %s", got.StatusCode, got.Body)
	}
}

// While AI is on, getMe and the auth status carry what getAI says, for the
// person who asks.
func TestUserCarriesAIWhileOn(t *testing.T) {
	t.Parallel()
	gateway := aitest.New()
	srv := newTestServerWith(t, func(d *Deps) { d.AI.Gateway = gateway })
	member, account := securityTestUser(t, srv, "member")

	var me struct {
		ID int64      `json:"id"`
		AI *ai.Status `json:"ai"`
	}
	doJSON(t, member, http.MethodGet, srv.URL+"/api/auth/me", "", &me)
	if me.ID != account.ID || me.AI == nil || me.AI.State != ai.StateServer || me.AI.Key == nil {
		t.Fatalf("getMe = %+v, want the member's AI status on the server's key", me)
	}
	for _, f := range me.AI.Features {
		if admins := ai.Feature(f.Feature).AdminOnly(); f.Available == admins {
			t.Errorf("a member's %s = %+v, want available only when it isn't for admins", f.Feature, f)
		}
	}
	var auth struct {
		User struct {
			AI *ai.Status `json:"ai"`
		} `json:"user"`
	}
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/auth/status", "", &auth)
	if auth.User.AI == nil || !auth.User.AI.Features[0].Available {
		t.Errorf("an admin's auth status = %+v, want Fix matches available", auth.User.AI)
	}
	var status ai.Status
	doJSON(t, member, http.MethodGet, srv.URL+"/api/ai", "", &status)
	if status.State != me.AI.State || len(status.Features) != len(me.AI.Features) {
		t.Errorf("getAI = %+v, getMe's = %+v", status, me.AI)
	}

	// A status that can't be read leaves the field out, and signs in.
	gateway.SetStatus(func(ai.Person) (ai.Status, error) { return ai.Status{}, errors.New("database is locked") })
	if got := doJSON(t, member, http.MethodGet, srv.URL+"/api/auth/me", "", nil); got.StatusCode != http.StatusOK || strings.Contains(string(got.Body), `"ai"`) {
		t.Errorf("getMe with an unreadable status -> %d %s", got.StatusCode, got.Body)
	}
}

// Every AI operation refuses a request with no sign-in, before anything
// else, and the frame an answer is about does too. The admin ones are
// adminOp's, which TestAdminOperationsRefuseMembers asks as a member.
func TestAIOperationsNeedSignIn(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ops := aiOperations(t, srv.api)
	if len(ops) < 48 {
		t.Fatalf("%d AI operations found, want the 48 declared or more", len(ops))
	}
	for id, op := range ops {
		if got := doJSON(t, nil, op[0], srv.URL+op[1], `{}`, nil); got.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s (%s %s) signed out -> %d %s, want 401", id, op[0], op[1], got.StatusCode, got.Body)
		}
	}
	if got := doJSON(t, nil, http.MethodGet, srv.URL+"/api/files/1/frames/1000.jpg", "", nil); got.StatusCode != http.StatusUnauthorized {
		t.Errorf("a frame signed out -> %d %s, want 401", got.StatusCode, got.Body)
	}

	admin := adminOperations(t, srv.api)
	for _, id := range []string{
		// The server's key, switches, people, limit and use.
		"getServerAI", "turnOnAI", "turnOffAI", "updateServerAI", "checkServerAIKey", "saveServerAIKey", "listServerAIKeyModels", "setServerAIKeyModel",
		"recheckServerAIKey", "removeServerAIKey", "getServerAIUse", "getUserAI", "setUserAI",
		// Matching.
		"listMatchChanges", "undoMatchChange", "undoMatchRun", "listMatchChecks", "runMatchChecks", "acceptFileMatch", "getMatchEvidence", "getTMDBShowEpisodes",
		"estimateFindMatches", "startFindMatches", "getFindMatches", "stopFindMatches", "applyMatchProposal", "applyReadyMatchProposals", "dismissMatchProposal", "discardMatchProposals",
		// A play's log.
		"getPlayLog", "explainPlay",
	} {
		if _, ok := admin[id]; !ok {
			t.Errorf("%s is not an admin operation", id)
		}
		if _, ok := ops[id]; !ok {
			t.Errorf("%s is not among the AI operations", id)
		}
	}
}

// A failed call is shown in place; a feature the person can't use is
// refused, with the type apps read.
func TestAIOutcome(t *testing.T) {
	t.Parallel()
	until := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	key := &ai.Key{Whose: ai.Own, Provider: ai.OpenAI, Model: "m"}

	for _, reason := range []ai.Reason{ai.ReasonLimit, ai.ReasonKeyRefused, ai.ReasonProvider, ai.ReasonDeclined} {
		f, err := aiOutcome(fmt.Errorf("asking: %w", &ai.Error{Reason: reason, Key: key, Until: until, Detail: "words"}))
		if err != nil || f == nil || f.Reason != string(reason) || f.Whose != "own" || f.Provider != "openai" || f.ProviderName != "OpenAI" || f.Until == nil || !f.Until.Equal(until) || f.Detail != "words" {
			t.Errorf("%s -> %+v, %v, want a failure to show", reason, f, err)
		}
	}
	for _, reason := range []ai.Reason{ai.ReasonOff, ai.ReasonFeatureOff, ai.ReasonNoAccess, ai.ReasonAdminOnly, ai.ReasonTurnedOff, ai.ReasonNoKey, ai.ReasonOwnKeysOff, ai.ReasonUnsupported} {
		f, err := aiOutcome(&ai.Error{Reason: reason})
		p, ok := errors.AsType[*huma.ErrorModel](err)
		if f != nil || !ok || p.Status != http.StatusForbidden || p.Type != aiUnavailableType || p.Detail == "" {
			t.Errorf("%s -> %+v, %v, want a 403 of type ai-unavailable", reason, f, err)
		}
	}
	other := errors.New("database is locked")
	if f, err := aiOutcome(other); f != nil || !errors.Is(err, other) {
		t.Errorf("another error -> %+v, %v, want it back", f, err)
	}
	if f, err := aiOutcome(nil); f != nil || err != nil {
		t.Errorf("no error -> %+v, %v", f, err)
	}
}
