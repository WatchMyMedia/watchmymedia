package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/core"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/ai/provider/providertest"
	"watchmymedia/server/internal/events"
)

// aiEnv is a test server with the real Gateway behind it: the key store in
// the test's data folder, and the stand-in providers in place of the real
// ones. Every reply a test reads through it is kept, to look for keys in.
type aiEnv struct {
	*testEnv
	stand *providertest.Server
	core  *core.Service

	replies []string
}

func newAIServer(t *testing.T, adjust func(*Deps)) *aiEnv {
	t.Helper()
	e := &aiEnv{stand: providertest.New(t)}
	e.testEnv = newTestServerWith(t, func(d *Deps) {
		keys, err := keystore.Open(d.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		e.core = core.New(core.Options{DB: d.Conn, Queries: d.Queries, Keys: keys, Provider: e.stand.Client(), Changed: PublishAIChanged(d.Bus)})
		d.AI.Gateway, d.AI.Keys.Core = e.core, e.core
		if adjust != nil {
			adjust(d)
		}
	})
	return e
}

// do asks an operation by its ID, as c, and keeps the reply.
func (e *aiEnv) do(t *testing.T, c *http.Client, id, body string, out any, header ...string) reply {
	t.Helper()
	method, path := operation(t, e.api, id)
	return e.at(t, c, method, path, body, out, header...)
}

func (e *aiEnv) at(t *testing.T, c *http.Client, method, path, body string, out any, header ...string) reply {
	t.Helper()
	if out != nil {
		// A reply read into a value used before would keep that one's
		// fields wherever this reply leaves them out.
		reflect.ValueOf(out).Elem().SetZero()
	}
	got := doJSON(t, c, method, e.URL+path, body, out, header...)
	e.replies = append(e.replies, string(got.Body))
	return got
}

// keyFiles are the files in the key store.
func (e *aiEnv) keyFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(e.dataDir, keystore.Dir))
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func problemOf(r reply) (typ, detail string) {
	var p struct{ Type, Detail string }
	_ = json.Unmarshal(r.Body, &p)
	return p.Type, p.Detail
}

const (
	serverKeyBody = `"provider":"anthropic","key":"` + providertest.AnthropicKey + `"`
	ownKeyBody    = `"provider":"openai","key":"` + providertest.OpenAIKey + `"`
)

// The whole of the keys and the server's AI settings, as the pages use
// them: off to begin with, turned on in one request, a member's own key,
// what an admin sees of it, and off again. No reply carries a key.
func TestAIKeysAndSettings(t *testing.T) {
	t.Parallel()
	e := newAIServer(t, nil)
	member, account := securityTestUser(t, e.testEnv, "member")
	userPath := "/api/users/" + strconv.FormatInt(account.ID, 10)
	seen, stop := e.bus.Subscribe()
	defer stop()
	// changed is who ai.changed went to since it was last asked: 0 for
	// everyone.
	changed := func() []int64 {
		var to []int64
		for {
			select {
			case ev := <-seen:
				if ev.Type != AIChangedEvent {
					continue
				}
				if ev.To == nil {
					to = append(to, 0)
				} else if ev.To.Private {
					to = append(to, ev.To.UserID)
				} else {
					t.Errorf("ai.changed for one person also went to admins: %+v", ev.To)
				}
			default:
				return to
			}
		}
	}

	// Off: the admin's page shows what turning on would start, and nobody
	// can add or check a key.
	var page ServerAI
	if got := e.do(t, e.client, "getServerAI", "", &page); got.StatusCode != http.StatusOK {
		t.Fatalf("getServerAI -> %d %s", got.StatusCode, got.Body)
	}
	if page.On || page.Key != nil || len(page.Features) != len(ai.Features) || len(page.People) != 2 || page.Limit.MonthlyTokens != 5_000_000 || page.Limit.SharePercent != 20 || page.UnmatchedFiles != 1 || !page.OwnKeysAllowed {
		t.Errorf("the page of a server with AI off = %+v", page)
	}
	for i, f := range page.Features {
		if f.Feature != string(ai.Features[i]) || !f.On || f.Admins != ai.Features[i].AdminOnly() || f.Sends == "" || f.NotSent == "" {
			t.Errorf("feature %d = %+v", i, f)
		}
	}
	for _, p := range page.People {
		if want := map[bool]string{true: "server", false: "own"}[p.IsAdmin]; p.Access != want || p.OwnKey || p.Share != nil {
			t.Errorf("before turning on, %s = %+v, want access %s", p.Name, p, want)
		}
	}
	var mine MyAI
	e.do(t, member, "getMyAI", "", &mine)
	if mine.State != ai.StateOff || mine.OwnKeysAllowed || mine.ServerKey || mine.OwnKey != nil || len(mine.Switches) != 0 || mine.Use != nil {
		t.Errorf("a member's page with AI off = %+v", mine)
	}
	for id, body := range map[string]string{"checkMyAIKey": `{` + ownKeyBody + `}`, "saveMyAIKey": `{` + ownKeyBody + `,"model":"gpt-6.2-sol"}`, "updateMyAI": `{"switches":{"recap":false}}`} {
		if got := e.do(t, member, id, body, nil); got.StatusCode != http.StatusForbidden || !strings.HasSuffix(first(problemOf(got)), "ai-unavailable") {
			t.Errorf("%s with AI off -> %d %s, want 403 ai-unavailable", id, got.StatusCode, got.Body)
		}
	}
	for id, body := range map[string]string{"updateServerAI": `{"ownKeysAllowed":false}`, "saveServerAIKey": `{` + serverKeyBody + `,"model":"claude-opus-5-5"}`} {
		if got := e.do(t, e.client, id, body, nil); got.StatusCode != http.StatusConflict {
			t.Errorf("%s with AI off -> %d %s, want 409", id, got.StatusCode, got.Body)
		}
	}
	if e.stand.Listings() != 0 {
		t.Errorf("a server with AI off asked a provider %d times", e.stand.Listings())
	}

	// Checking a key for the server costs nothing and keeps nothing.
	var check AIKeyCheck
	e.do(t, e.client, "checkServerAIKey", `{`+serverKeyBody+`}`, &check)
	if !check.OK || check.ProviderName != "Anthropic" || len(check.Models) < 3 || check.Models[0].ID != "claude-opus-5-5" || !check.Models[0].Suggested || check.Models[0].Note == "" || !check.Models[0].Pictures {
		t.Errorf("a good key's check = %+v", check)
	}
	e.do(t, e.client, "checkServerAIKey", `{"provider":"anthropic","key":"stand-in-unknown-key-9999-zzzz"}`, &check)
	if check.OK || check.Problem != "refused" || check.Detail == "" || len(check.Models) != 0 {
		t.Errorf("an unknown key's check = %+v", check)
	}
	e.do(t, e.client, "checkServerAIKey", `{"provider":"compatible","address":"`+e.stand.CompatibleAddress()+`"}`, &check)
	if !check.OK || check.Provider != "compatible" || len(check.Models) != 2 || check.Models[0].Pictures {
		t.Errorf("an address's check = %+v", check)
	}
	// A request the document refuses is refused in words that don't
	// repeat what it carried: a key too long, one too short, one under
	// another name, one that is no text.
	long := strings.Repeat("stand-in-long-key-", 40)
	for id, bodies := range map[string][]string{
		"checkServerAIKey": {`{"provider":"anthropic","key":"` + long + `"}`, `{"provider":"anthropic","key":"short"}`, `{"provider":"anthropic"}`,
			`{"provider":"anthropic","apiKey":"stand-in-long-key-under-another-name"}`},
		"checkMyAIKey":    {`{"provider":"openai","key":"` + long + `"}`, `{"provider":"openai","key":["stand-in-long-key-in-a-list"]}`},
		"saveMyAIKey":     {`{"provider":"openai","key":"` + long + `","model":"gpt-6.2-sol"}`, `{"provider":"openai","secret":"stand-in-long-key-under-another-name","model":"gpt-6.2-sol"}`},
		"saveServerAIKey": {`{"provider":"anthropic","key":"` + long + `","model":"claude-opus-5-5"}`},
		"turnOnAI":        {`{"features":["recap"],"ownKeysAllowed":true,"key":{"provider":"anthropic","key":"` + long + `","model":"claude-opus-5-5"}}`},
	} {
		for _, body := range bodies {
			got := e.do(t, e.client, id, body, nil)
			if got.StatusCode != http.StatusUnprocessableEntity || strings.Contains(string(got.Body), "stand-in-long-key") || strings.Contains(string(got.Body), `"value"`) {
				t.Errorf("%s with %.70s -> %d %s, want 422 without what was sent", id, body, got.StatusCode, got.Body)
			}
		}
	}
	// Other operations' refusals still quote the value that was wrong.
	if got := e.do(t, e.client, "updateServerAI", `{"limit":{"monthlyTokens":-5,"sharePercent":20}}`, nil); got.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(got.Body), `"value":-5`) {
		t.Errorf("a limit below nothing -> %d %s, want 422 with the value", got.StatusCode, got.Body)
	}
	if e.keyFiles(t) != 0 {
		t.Errorf("checks left %d key files", e.keyFiles(t))
	}

	// Turning on: refused whole with a key the provider refuses.
	on := func(key string) string {
		return fmt.Sprintf(`{"features":["match","explain","ask","recap","scene","tonight"],"key":{"provider":"anthropic","key":%q,"model":"claude-opus-5-5"},"ownKeysAllowed":true,"people":[{"userId":%d,"access":"server"}]}`, key, account.ID)
	}
	if got := e.do(t, e.client, "turnOnAI", on("stand-in-unknown-key-9999-zzzz"), nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("turning on with an unknown key -> %d %s, want 422", got.StatusCode, got.Body)
	}
	e.do(t, e.client, "getServerAI", "", &page)
	if page.On || len(changed()) != 0 {
		t.Errorf("a refused turning on changed something: %+v", page)
	}
	if got := e.do(t, e.client, "turnOnAI", on(providertest.AnthropicKey), &page); got.StatusCode != http.StatusOK {
		t.Fatalf("turnOnAI -> %d %s", got.StatusCode, got.Body)
	}
	if !page.On || page.TurnedOnAt == nil || page.Key == nil || page.Key.Last4 != "aaaa" || page.Key.State != "working" || page.Key.ModelName != "Claude Opus 5.5" || page.Limit.MonthlyCostUSD == nil || *page.Limit.MonthlyCostUSD != 30 {
		t.Errorf("turned on = %+v (key %+v, limit %+v)", page, page.Key, page.Limit)
	}
	if got := changed(); len(got) != 1 || got[0] != 0 {
		t.Errorf("turning on sent ai.changed to %v, want everyone", got)
	}
	if e.keyFiles(t) != 1 {
		t.Errorf("after turning on: %d key files", e.keyFiles(t))
	}

	// The member, given the server's key, has the features; getMe says so.
	var me struct {
		AI *ai.Status `json:"ai"`
	}
	e.at(t, member, http.MethodGet, "/api/auth/me", "", &me)
	if me.AI == nil || me.AI.State != ai.StateServer || me.AI.Key == nil || me.AI.Key.Whose != "server" || me.AI.Admin != "admin" {
		t.Errorf("getMe once AI is on = %+v", me.AI)
	}
	e.do(t, member, "getMyAI", "", &mine)
	if !mine.OwnKeysAllowed || !mine.ServerKey || len(mine.Switches) != 4 || mine.Switches[3].Feature != "tonight" || mine.Switches[3].On || !mine.Switches[0].On || mine.Switches[0].Sends == "" {
		t.Errorf("a member's page = %+v", mine)
	}
	// Their own switches.
	if got := e.do(t, member, "updateMyAI", `{"switches":{"tonight":true,"recap":false}}`, &mine); got.StatusCode != http.StatusOK || !mine.Switches[3].On || mine.Switches[1].On {
		t.Errorf("updateMyAI -> %d %+v", got.StatusCode, mine.Switches)
	}
	if got := changed(); len(got) != 1 || got[0] != account.ID {
		t.Errorf("a person's switch sent ai.changed to %v, want them alone", got)
	}
	if got := e.do(t, member, "updateMyAI", `{"switches":{"match":true}}`, nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a switch for an admin feature -> %d %s, want 422", got.StatusCode, got.Body)
	}
	// What Tonight's own route calls.
	if err := setAISwitch(t.Context(), Deps{AI: AIDeps{Keys: AIKeysDeps{Core: e.core}}}, account.ID, ai.Tonight, false); err != nil {
		t.Errorf("setAISwitch = %v", err)
	}
	e.do(t, member, "getMyAI", "", &mine)
	if mine.Switches[3].On || len(changed()) != 1 {
		t.Errorf("after setAISwitch, Tonight on = %v", mine.Switches[3].On)
	}

	// The member's own key.
	e.do(t, member, "checkMyAIKey", `{`+ownKeyBody+`}`, &check)
	if !check.OK || check.Models[0].ID != "gpt-6.3-astra" {
		t.Errorf("a member's check = %+v", check)
	}
	if got := e.do(t, member, "checkMyAIKey", `{"provider":"compatible","key":"`+providertest.OpenAIKey+`"}`, nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an address as a person's own -> %d %s, want 422", got.StatusCode, got.Body)
	}
	for id, want := range map[string]int{"listMyAIKeyModels": http.StatusNotFound, "recheckMyAIKey": http.StatusNotFound, "removeMyAIKey": http.StatusNotFound} {
		if got := e.do(t, member, id, "", nil); got.StatusCode != want {
			t.Errorf("%s with no saved key -> %d %s, want %d", id, got.StatusCode, got.Body, want)
		}
	}
	if got := e.do(t, member, "saveMyAIKey", `{`+ownKeyBody+`,"model":"gpt-1"}`, nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("saving with a model the key can't use -> %d %s, want 422", got.StatusCode, got.Body)
	}
	if got := e.do(t, member, "saveMyAIKey", `{`+ownKeyBody+`,"model":"gpt-6.2-sol"}`, &mine); got.StatusCode != http.StatusOK {
		t.Fatalf("saveMyAIKey -> %d %s", got.StatusCode, got.Body)
	}
	if mine.State != ai.StateOwn || mine.OwnKey == nil || mine.OwnKey.Last4 != "bbbb" || mine.OwnKey.ProviderName != "OpenAI" || mine.OwnKey.Model != "gpt-6.2-sol" || mine.OwnKey.State != "working" || mine.OwnKey.LastUsedAt != nil || mine.Use == nil || mine.Use.Total.Times != 0 {
		t.Errorf("after saving a key = %+v (key %+v)", mine, mine.OwnKey)
	}
	if got := changed(); len(got) != 1 || got[0] != account.ID {
		t.Errorf("saving a key sent ai.changed to %v, want its owner alone", got)
	}
	var models AIModelList
	if got := e.do(t, member, "listMyAIKeyModels", "", &models); got.StatusCode != http.StatusOK || len(models.Models) != 4 {
		t.Errorf("listMyAIKeyModels -> %d %+v", got.StatusCode, models)
	}
	if got := e.do(t, member, "setMyAIKeyModel", `{"model":"claude-opus-5-5"}`, nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("another provider's model -> %d %s, want 422", got.StatusCode, got.Body)
	}
	if got := e.do(t, member, "setMyAIKeyModel", `{"model":"gpt-6-luna"}`, &mine); got.StatusCode != http.StatusOK || mine.OwnKey.Model != "gpt-6-luna" || mine.Key.Model != "gpt-6-luna" {
		t.Errorf("setMyAIKeyModel -> %d %+v", got.StatusCode, mine.OwnKey)
	}
	// A call on it, so there is use to see: the member's alone.
	if _, err := e.core.Ask(t.Context(), ai.Person{ID: account.ID}, ai.Scene, ai.Request{Instructions: "Answer.", Input: "Who is that?"}); err != nil {
		t.Fatal(err)
	}
	e.do(t, member, "getMyAI", "", &mine)
	if mine.Use == nil || mine.Use.Total.Times != 1 || mine.Use.Total.Tokens != 120 || mine.Use.Total.CostUSD == nil || len(mine.Use.Features) != 1 || mine.Use.Features[0].Feature != "scene" || mine.OwnKey.LastUsedAt == nil {
		t.Errorf("the member's use = %+v", mine.Use)
	}
	// The provider refuses it: the page says so, and a check clears it.
	e.stand.Refuse(providertest.OpenAIKey)
	if got := e.do(t, member, "listMyAIKeyModels", "", nil); got.StatusCode != http.StatusBadGateway {
		t.Errorf("models of a refused key -> %d %s, want 502", got.StatusCode, got.Body)
	}
	e.do(t, member, "getMyAI", "", &mine)
	if mine.State != ai.StateFailing || mine.OwnKey.State != "refused" || mine.OwnKey.Refusal != "refused" || mine.OwnKey.RefusedAt == nil {
		t.Errorf("a refused key's page = %+v (key %+v)", mine.Status, mine.OwnKey)
	}
	e.stand.Accept(providertest.OpenAIKey)
	if got := e.do(t, member, "recheckMyAIKey", "", &mine); got.StatusCode != http.StatusOK || mine.State != ai.StateOwn || mine.OwnKey.State != "working" || mine.OwnKey.RefusedAt != nil {
		t.Errorf("recheckMyAIKey -> %d %+v", got.StatusCode, mine.OwnKey)
	}
	changed()

	// An admin learns that the member uses a key of their own, and nothing
	// else of it: not where it is from, its model, its end or its use.
	got := e.do(t, e.client, "getServerAI", "", &page)
	for _, word := range []string{"openai", "OpenAI", "gpt-", "bbbb"} {
		if strings.Contains(string(got.Body), word) {
			t.Errorf("the admin's page says %q of a person's own key: %s", word, got.Body)
		}
	}
	if page.Kept.OwnKeys != 1 || len(page.Use.People) != 0 || page.Use.Total.Tokens != 0 {
		t.Errorf("the admin's page = kept %+v, use %+v", page.Kept, page.Use)
	}
	var person AIPerson
	got = e.at(t, e.client, http.MethodGet, userPath+"/ai", "", &person)
	if got.StatusCode != http.StatusOK || !person.OwnKey || person.Access != "server" || person.Share != nil || strings.Contains(string(got.Body), "gpt-") {
		t.Errorf("getUserAI -> %d %s", got.StatusCode, got.Body)
	}
	var use AIServerUse
	if got := e.at(t, e.client, http.MethodGet, "/api/settings/ai/use", "", &use); got.StatusCode != http.StatusOK || len(use.People) != 0 || use.Month == "" {
		t.Errorf("getServerAIUse -> %d %s", got.StatusCode, got.Body)
	}
	if got := e.at(t, e.client, http.MethodGet, "/api/settings/ai/use?month=2026-13", "", nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a month that isn't one -> %d, want 422", got.StatusCode)
	}

	// The admin's own use of the server's key is theirs to see there.
	if _, err := e.core.Ask(t.Context(), ai.Person{ID: 1, Admin: true}, ai.Recap, ai.Request{Instructions: "Answer.", Input: "What happened?"}); err != nil {
		t.Fatal(err)
	}
	e.at(t, e.client, http.MethodGet, "/api/settings/ai/use", "", &use)
	if len(use.People) != 1 || use.People[0].Name != "admin" || use.People[0].Other.Tokens != 120 || use.People[0].Share == nil || use.Total.CostUSD == nil {
		t.Errorf("the server key's use = %+v", use)
	}

	// Access: none stops the member's features and keeps their key.
	if got := e.at(t, e.client, http.MethodPut, userPath+"/ai", `{"access":"none"}`, &person); got.StatusCode != http.StatusOK || person.Access != "none" || !person.OwnKey {
		t.Errorf("setUserAI -> %d %+v", got.StatusCode, person)
	}
	if got := changed(); len(got) != 1 || got[0] != account.ID {
		t.Errorf("a change of access sent ai.changed to %v, want the person alone", got)
	}
	var status ai.Status
	e.at(t, member, http.MethodGet, "/api/ai", "", &status)
	if status.State != ai.StateNoAccess || status.Key != nil {
		t.Errorf("getAI with access none = %+v", status)
	}
	if got := e.do(t, member, "checkMyAIKey", `{`+ownKeyBody+`}`, nil); got.StatusCode != http.StatusForbidden {
		t.Errorf("checking a key with access none -> %d, want 403", got.StatusCode)
	}
	if got := e.at(t, e.client, http.MethodPut, userPath+"/ai", `{"access":"all"}`, nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an access that doesn't exist -> %d, want 422", got.StatusCode)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		if got := e.at(t, e.client, method, "/api/users/9999/ai", `{"access":"own"}`, nil); got.StatusCode != http.StatusNotFound {
			t.Errorf("%s an account that doesn't exist -> %d, want 404", method, got.StatusCode)
		}
	}
	e.at(t, e.client, http.MethodPut, userPath+"/ai", `{"access":"server"}`, nil)

	// The server's switches and limit.
	if got := e.do(t, e.client, "updateServerAI", `{"features":{"scene":false},"ownKeysAllowed":false,"limit":{"monthlyTokens":1000000,"sharePercent":50}}`, &page); got.StatusCode != http.StatusOK {
		t.Fatalf("updateServerAI -> %d %s", got.StatusCode, got.Body)
	}
	if page.OwnKeysAllowed || page.Features[4].On || page.Limit.MonthlyTokens != 1_000_000 || page.Limit.SharePercent != 50 || page.Limit.UsedTokens != 120 {
		t.Errorf("after updateServerAI = %+v", page)
	}
	// Own keys off: the member's key stays stored, and they are on the
	// server's.
	e.do(t, member, "getMyAI", "", &mine)
	if mine.State != ai.StateServer || mine.OwnKey == nil || mine.OwnKeysAllowed || len(mine.Switches) != 3 {
		t.Errorf("with own keys off = %+v", mine)
	}
	if got := e.do(t, e.client, "updateServerAI", `{"features":{"poems":true}}`, nil); got.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a feature that doesn't exist -> %d, want 422", got.StatusCode)
	}
	e.do(t, e.client, "updateServerAI", `{"ownKeysAllowed":true}`, nil)

	// The server's key: its models, another model, a check, replaced.
	if got := e.do(t, e.client, "listServerAIKeyModels", "", &models); got.StatusCode != http.StatusOK || len(models.Models) < 3 {
		t.Errorf("listServerAIKeyModels -> %d %+v", got.StatusCode, models)
	}
	if got := e.do(t, e.client, "setServerAIKeyModel", `{"model":"claude-haiku-5-5"}`, &page); got.StatusCode != http.StatusOK || page.Key.Model != "claude-haiku-5-5" {
		t.Errorf("setServerAIKeyModel -> %d %+v", got.StatusCode, page.Key)
	}
	if got := e.do(t, e.client, "recheckServerAIKey", "", &page); got.StatusCode != http.StatusOK || page.Key.State != "working" {
		t.Errorf("recheckServerAIKey -> %d %+v", got.StatusCode, page.Key)
	}
	if got := e.do(t, e.client, "saveServerAIKey", `{"provider":"compatible","address":"`+e.stand.CompatibleAddress()+`","model":"local-a"}`, &page); got.StatusCode != http.StatusOK || page.Key.Provider != "compatible" || page.Key.Last4 != "" || page.Key.Address == "" || page.Limit.MonthlyCostUSD != nil {
		t.Errorf("saving an address as the server's key -> %d %+v", got.StatusCode, page.Key)
	}
	if e.keyFiles(t) != 1 {
		t.Errorf("an address that takes no key: %d key files, want the member's alone", e.keyFiles(t))
	}
	if got := e.do(t, e.client, "saveServerAIKey", `{`+serverKeyBody+`,"model":"claude-opus-5-5"}`, &page); got.StatusCode != http.StatusOK || page.Key.Last4 != "aaaa" {
		t.Errorf("saveServerAIKey -> %d %+v", got.StatusCode, page.Key)
	}
	changed()

	// An admin sets the member's password: the member's key goes first.
	if got := e.at(t, e.client, http.MethodPut, userPath+"/password", `{"password":"another-synthetic-password"}`, nil); got.StatusCode >= 300 {
		t.Fatalf("resetting a password -> %d %s", got.StatusCode, got.Body)
	}
	if e.keyFiles(t) != 1 {
		t.Errorf("after an admin set the password: %d key files, want the server's alone", e.keyFiles(t))
	}
	if got := changed(); len(got) != 1 || got[0] != account.ID {
		t.Errorf("a key forgotten sent ai.changed to %v", got)
	}
	jar, _ := cookiejar.New(nil)
	member = &http.Client{Jar: jar}
	if got := e.at(t, member, http.MethodPost, "/api/auth/login", `{"name":"member","password":"another-synthetic-password"}`, nil); got.StatusCode != http.StatusOK {
		t.Fatalf("signing in with the new password -> %d %s", got.StatusCode, got.Body)
	}
	e.do(t, member, "getMyAI", "", &mine)
	if mine.OwnKey != nil || mine.State != ai.StateServer || mine.Use != nil {
		t.Errorf("after an admin set the password, the member's page = %+v", mine)
	}

	// A deleted account leaves no key behind.
	if got := e.do(t, member, "saveMyAIKey", `{`+ownKeyBody+`,"model":"gpt-6.2-sol"}`, nil); got.StatusCode != http.StatusOK || e.keyFiles(t) != 2 {
		t.Fatalf("saving a key again -> %d, %d files", got.StatusCode, e.keyFiles(t))
	}
	if got := e.do(t, member, "removeMyAIKey", "", &mine); got.StatusCode != http.StatusOK || mine.OwnKey != nil || e.keyFiles(t) != 1 {
		t.Errorf("removeMyAIKey -> %d %+v, %d files", got.StatusCode, mine.OwnKey, e.keyFiles(t))
	}
	e.do(t, member, "saveMyAIKey", `{`+ownKeyBody+`,"model":"gpt-6.2-sol"}`, nil)
	if got := e.at(t, e.client, http.MethodDelete, userPath, "", nil); got.StatusCode != http.StatusNoContent {
		t.Fatalf("deleting the account -> %d %s", got.StatusCode, got.Body)
	}
	var rows int
	if err := e.conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM ai_keys WHERE whose = 'own'`).Scan(&rows); err != nil || rows != 0 || e.keyFiles(t) != 1 {
		t.Errorf("after deleting the account: %d records, %d files, %v", rows, e.keyFiles(t), err)
	}

	// Off: nothing is deleted, the features leave, and getMe is as it was.
	if got := e.do(t, e.client, "turnOffAI", "", &page); got.StatusCode != http.StatusOK || page.On || page.Key == nil {
		t.Errorf("turnOffAI -> %d %+v", got.StatusCode, page)
	}
	if got := changed(); len(got) == 0 || got[len(got)-1] != 0 {
		t.Errorf("turning off sent ai.changed to %v, want everyone", got)
	}
	if got := e.at(t, e.client, http.MethodGet, "/api/auth/me", "", nil); strings.Contains(string(got.Body), `"ai"`) {
		t.Errorf("getMe with AI off again: %s", got.Body)
	}
	e.at(t, e.client, http.MethodGet, "/api/ai", "", &status)
	if status.State != ai.StateOff {
		t.Errorf("getAI with AI off again = %+v", status)
	}
	// On again with the key the server kept, then the key removed.
	if got := e.do(t, e.client, "turnOnAI", `{"features":["recap"],"ownKeysAllowed":true}`, &page); got.StatusCode != http.StatusOK || !page.On || page.Key == nil || page.Limit.MonthlyTokens != 5_000_000 {
		t.Errorf("turning on again -> %d %+v", got.StatusCode, page)
	}
	if got := e.do(t, e.client, "removeServerAIKey", "", &page); got.StatusCode != http.StatusOK || page.Key != nil || e.keyFiles(t) != 0 {
		t.Errorf("removeServerAIKey -> %d %+v, %d files", got.StatusCode, page.Key, e.keyFiles(t))
	}
	for _, id := range []string{"removeServerAIKey", "listServerAIKeyModels", "recheckServerAIKey"} {
		if got := e.do(t, e.client, id, "", nil); got.StatusCode != http.StatusNotFound {
			t.Errorf("%s with no server key -> %d, want 404", id, got.StatusCode)
		}
	}

	// Through all of it, no reply held a key, whole or most of one.
	for i, body := range e.replies {
		for _, key := range []string{providertest.AnthropicKey, providertest.OpenAIKey, "stand-in-unknown-key", "stand-in-long-key"} {
			if strings.Contains(body, key[:min(len(key), 20)]) {
				t.Errorf("reply %d holds a key: %.300s", i, body)
			}
		}
	}
}

func first(a, _ string) string { return a }

// Turning on, and saving or removing the server's key, ask for the
// password again away from home, before anything is read or checked.
func TestAISettingsAwayNeedPassword(t *testing.T) {
	t.Parallel()
	e := newAIServer(t, remoteAdminDeps)
	for id, body := range map[string]string{
		"turnOnAI":          `{"features":["recap"],"ownKeysAllowed":true,"key":{` + serverKeyBody + `,"model":"claude-opus-5-5"}}`,
		"saveServerAIKey":   `{` + serverKeyBody + `,"model":"claude-opus-5-5"}`,
		"removeServerAIKey": "",
	} {
		if got := e.do(t, e.client, id, body, nil, remoteHTTPS...); !confirmProblem(t, got) {
			t.Errorf("%s away from home -> %d %s, want 403 confirm-password", id, got.StatusCode, got.Body)
		}
	}
	if e.stand.Listings() != 0 || e.keyFiles(t) != 0 {
		t.Errorf("a request that needed the password asked a provider %d times and left %d files", e.stand.Listings(), e.keyFiles(t))
	}
	// At home they go through.
	if got := e.do(t, e.client, "turnOnAI", `{"features":["recap"],"ownKeysAllowed":true}`, nil); got.StatusCode != http.StatusOK {
		t.Errorf("turnOnAI at home -> %d %s", got.StatusCode, got.Body)
	}
}

// A server built without the core, as another area's tests build it, has
// AI off: a person's page says so, there is no key to forget, and nothing
// can be turned on.
func TestAIKeysWithoutACore(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	member, account := securityTestUser(t, srv, "member")
	var mine MyAI
	if got := doJSON(t, member, http.MethodGet, srv.URL+"/api/me/ai", "", &mine); got.StatusCode != http.StatusOK || mine.State != ai.StateOff || mine.Switches == nil {
		t.Errorf("getMyAI -> %d %s", got.StatusCode, got.Body)
	}
	if got := doJSON(t, member, http.MethodDelete, srv.URL+"/api/me/ai/key", "", nil); got.StatusCode != http.StatusForbidden {
		t.Errorf("removeMyAIKey -> %d %s, want 403", got.StatusCode, got.Body)
	}
	if got := doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/settings/ai", "", nil); got.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("getServerAI -> %d %s, want 503", got.StatusCode, got.Body)
	}
	if err := forgetAIKey(t.Context(), Deps{}, account.ID); err != nil {
		t.Errorf("forgetAIKey = %v, want nothing to forget", err)
	}
	if err := setAISwitch(t.Context(), Deps{}, account.ID, ai.Tonight, true); err == nil {
		t.Error("setAISwitch on a server with AI off turned a switch")
	}
	if got := doJSON(t, srv.client, http.MethodDelete, srv.URL+"/api/users/"+strconv.FormatInt(account.ID, 10), "", nil); got.StatusCode != http.StatusNoContent {
		t.Errorf("deleting an account -> %d %s", got.StatusCode, got.Body)
	}
}

// ai.changed for one person reaches their devices and no admin's.
func TestAIChangedAudience(t *testing.T) {
	t.Parallel()
	bus := events.NewBus()
	seen, stop := bus.Subscribe()
	defer stop()
	publish := PublishAIChanged(bus)
	publish(7)
	publish(0)
	one, all := <-seen, <-seen
	if one.Type != AIChangedEvent || !one.For(7, false, false) || one.For(1, true, true) {
		t.Errorf("a person's ai.changed = %+v", one)
	}
	if all.Type != AIChangedEvent || !all.For(7, false, false) || !all.For(1, true, true) {
		t.Errorf("everyone's ai.changed = %+v", all)
	}
	PublishAIChanged(nil)(7)
}
