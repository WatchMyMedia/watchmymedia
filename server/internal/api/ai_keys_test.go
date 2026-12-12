package api

import (
	"errors"
	"net/http"
	"strconv"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/ai"
)

// The operations of the keys and the server's AI settings that are
// declared and not built yet. Take one off as it is built.
func TestAIKeysNotBuiltYet(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	member, _ := securityTestUser(t, srv, "member")
	const key = `"provider":"anthropic","key":"not-a-real-key"`

	// A person's own key and switches, as a member.
	checkNotBuilt(t, srv, member, []aiCall{
		{id: "getMyAI"},
		{id: "updateMyAI", body: `{"switches":{"recap":false}}`},
		{id: "checkMyAIKey", body: `{` + key + `}`},
		{id: "saveMyAIKey", body: `{` + key + `,"model":"a-model"}`},
		{id: "listMyAIKeyModels"},
		{id: "setMyAIKeyModel", body: `{"model":"a-model"}`},
		{id: "recheckMyAIKey"},
		{id: "removeMyAIKey"},
	})
	// The server's, as an admin at home.
	checkNotBuilt(t, srv, srv.client, []aiCall{
		{id: "getServerAI"},
		{id: "turnOnAI", body: `{"features":["ask","recap"],"ownKeysAllowed":true}`},
		{id: "turnOffAI"},
		{id: "updateServerAI", body: `{}`},
		{id: "checkServerAIKey", body: `{` + key + `}`},
		{id: "saveServerAIKey", body: `{` + key + `,"model":"a-model"}`},
		{id: "listServerAIKeyModels"},
		{id: "setServerAIKeyModel", body: `{"model":"a-model"}`},
		{id: "recheckServerAIKey"},
		{id: "removeServerAIKey"},
		{id: "getServerAIUse"},
		{id: "getUserAI"},
		{id: "setUserAI", body: `{"access":"own"}`},
	})
}

// What other areas call of this one, until it is built: no key to forget,
// so a password reset and a deleted account go through; and no switch to
// turn.
func TestAIKeyHooksBeforeTheyAreBuilt(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	_, account := securityTestUser(t, srv, "member")
	if err := forgetAIKey(t.Context(), Deps{}, account.ID); err != nil {
		t.Errorf("forgetAIKey = %v, want nothing to forget", err)
	}
	err := setAISwitch(t.Context(), Deps{}, account.ID, ai.Tonight, true)
	if p, ok := errors.AsType[*huma.ErrorModel](err); !ok || p.Type != notBuiltType {
		t.Errorf("setAISwitch = %v, want not built", err)
	}
	if got := doJSON(t, srv.client, http.MethodDelete, srv.URL+"/api/users/"+strconv.FormatInt(account.ID, 10), "", nil); got.StatusCode != http.StatusNoContent {
		t.Errorf("deleting an account -> %d %s", got.StatusCode, got.Body)
	}
}
