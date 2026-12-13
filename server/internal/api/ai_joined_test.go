package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
	"watchmymedia/server/internal/ai/provider/providertest"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/matching"
	"watchmymedia/server/internal/playlog"
)

// Tests of the AI features where their areas meet, on the real Gateway
// with the stand-in providers behind it (newAIServer). What one area does
// alone is tested beside it, on the stand-in Gateway.

// tonightSwitchOf is the person's own Tonight switch, as their AI page has
// it.
func tonightSwitchOf(t *testing.T, e *aiEnv, c *http.Client) bool {
	t.Helper()
	var mine MyAI
	e.do(t, c, "getMyAI", "", &mine)
	for _, s := range mine.Switches {
		if s.Feature == string(ai.Tonight) {
			return s.On
		}
	}
	t.Fatalf("no Tonight switch in %+v", mine.Switches)
	return false
}

// Tonight has one switch, whichever route turns it: the row's own, which
// its offer and Edit rows use, or the person's AI page. Either way the row
// follows: on places it and makes the day's picks, off takes it and its
// picks away, and the offer is made only until it is answered.
func TestTonightSwitch(t *testing.T) {
	t.Parallel()
	e := newAIServer(t, nil)
	seedAskMovies(t, e.testEnv)
	e.stand.Answer = func(providertest.Call) providertest.Reply {
		return providertest.Reply{Text: `{"picks":[{"number":1,"reason":"A comedy for a short evening."}]}`}
	}
	member, account := securityTestUser(t, e.testEnv, "member")
	sub, stop := e.bus.Subscribe()
	defer stop()
	// picked waits for a day's picks: tonight.changed once for the row,
	// and once more when the picks are in.
	picked := func() {
		t.Helper()
		waitForTonight(t, sub, account.ID)
		waitForTonight(t, sub, account.ID)
	}
	state := func() Tonight {
		t.Helper()
		var got Tonight
		if r := e.do(t, member, "getTonight", "", &got); r.StatusCode != http.StatusOK {
			t.Fatalf("getTonight -> %d %s", r.StatusCode, r.Body)
		}
		return got
	}
	lists := func() (n int) {
		t.Helper()
		if err := e.conn.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM media_lists WHERE source_kind = 'tonight') + (SELECT COUNT(*) FROM ai_tonight_picks)`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// With AI off there is no Tonight to turn.
	if r := e.do(t, member, "setTonight", `{"on":true}`, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("setTonight with AI off -> %d %s", r.StatusCode, r.Body)
	}
	body := fmt.Sprintf(`{"features":["recap","tonight"],"key":{"provider":"anthropic","key":%q,"model":"claude-opus-5-5"},"ownKeysAllowed":true,"people":[{"userId":%d,"access":"server"}]}`,
		providertest.AnthropicKey, account.ID)
	if r := e.do(t, e.client, "turnOnAI", body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("turnOnAI -> %d %s", r.StatusCode, r.Body)
	}

	// Off until the person turns it on, and offered once on Home. Another
	// switch saved from their AI page, with Tonight's sent back as it
	// was, answers nothing.
	if row := tonightRow(homeRowsOf(t, e.testEnv, member)); tonightSwitchOf(t, e, member) || state().State != "offer" || row == nil || row.Style != RowStyleOffer {
		t.Fatalf("to begin with: switch %v, %+v, row %+v", tonightSwitchOf(t, e, member), state(), row)
	} else if row.Tonight.SendsTitles != tonightShortlist || row.Tonight.SendsFinished != tonightFinished || state().SendsTitles != tonightShortlist || state().SendsFinished != tonightFinished {
		// The offer words what turning it on sends from these.
		t.Errorf("the offer says it sends %d titles and %d finished, getTonight %d and %d", row.Tonight.SendsTitles, row.Tonight.SendsFinished, state().SendsTitles, state().SendsFinished)
	}
	if r := e.do(t, member, "updateMyAI", `{"switches":{"recap":true,"tonight":false}}`, nil); r.StatusCode != http.StatusOK || state().State != "offer" {
		t.Errorf("saving the switches as they were -> %d, Tonight %s, want the offer still", r.StatusCode, state().State)
	}
	if len(e.stand.Calls()) != 0 {
		t.Errorf("%d calls before Tonight was turned on", len(e.stand.Calls()))
	}

	// On from the row: the switch, the row and the day's picks, made on
	// the server's key through the real Gateway.
	var got Tonight
	if r := e.do(t, member, "setTonight", `{"on":true}`, &got); r.StatusCode != http.StatusOK || got.State != "on" || got.ListID == 0 {
		t.Fatalf("setTonight on -> %d %+v", r.StatusCode, got)
	}
	picked()
	if got := state(); !tonightSwitchOf(t, e, member) || got.State != "on" || len(got.Picks) != 1 || got.Picks[0].Reason != "A comedy for a short evening." ||
		got.SendsTitles != tonightShortlist || got.SendsFinished != tonightFinished {
		t.Errorf("after turning on: switch %v, %+v", tonightSwitchOf(t, e, member), got)
	}
	if row := tonightRow(homeRowsOf(t, e.testEnv, member)); row == nil || row.Tonight.State != "on" || row.Tonight.SendsTitles != tonightShortlist || row.Tonight.SendsFinished != tonightFinished {
		t.Errorf("the row on Home after turning on: %+v", row)
	}
	calls := e.stand.Calls()
	if len(calls) != 1 || calls[0].Key != providertest.AnthropicKey {
		t.Fatalf("%d calls for the day's picks", len(calls))
	}

	// Off from the person's AI page: the row and its picks go with the
	// switch, and it isn't offered again.
	if r := e.do(t, member, "updateMyAI", `{"switches":{"tonight":false}}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("updateMyAI off -> %d %s", r.StatusCode, r.Body)
	}
	waitForTonight(t, sub, account.ID)
	if tonightSwitchOf(t, e, member) || state().State != "off" || lists() != 0 || tonightRow(homeRowsOf(t, e.testEnv, member)) != nil {
		t.Errorf("after turning off from the AI page: switch %v, %s, %d lists and picks", tonightSwitchOf(t, e, member), state().State, lists())
	}

	// On from the AI page, and off from the row.
	if r := e.do(t, member, "updateMyAI", `{"switches":{"tonight":true}}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("updateMyAI on -> %d %s", r.StatusCode, r.Body)
	}
	picked()
	if got := state(); got.State != "on" || len(got.Picks) != 1 || tonightRow(homeRowsOf(t, e.testEnv, member)) == nil {
		t.Errorf("after turning on from the AI page: %+v", got)
	}
	if r := e.do(t, member, "setTonight", `{"on":false}`, &got); r.StatusCode != http.StatusOK || got.State != "off" {
		t.Errorf("setTonight off -> %d %+v", r.StatusCode, got)
	}
	waitForTonight(t, sub, account.ID)
	if tonightSwitchOf(t, e, member) || lists() != 0 {
		t.Errorf("after turning off from the row: switch %v, %d lists and picks", tonightSwitchOf(t, e, member), lists())
	}

	// An admin turns Tonight off for the server: there is nothing to
	// turn, and the refusal says so.
	if r := e.do(t, e.client, "updateServerAI", `{"features":{"tonight":false}}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("updateServerAI -> %d %s", r.StatusCode, r.Body)
	}
	r := e.do(t, member, "setTonight", `{"on":true}`, nil)
	if typ, _ := problemOf(r); r.StatusCode != http.StatusForbidden || typ != aiUnavailableType {
		t.Errorf("setTonight with the feature off -> %d %s", r.StatusCode, r.Body)
	}
	drain(sub)
}

// drain empties what a subscription holds, so a test that ends doesn't
// leave the bus waiting on it.
func drain(sub <-chan events.Event) {
	for {
		select {
		case <-sub:
		default:
			return
		}
	}
}

// Every failure reaches an app with its detail as whole sentences, a
// capital first and a full stop last, whichever place made it: the
// Gateway's own (here from the address, whose name, "this server's own
// model", starts in lower case), an answer a feature can't use, Find matches'
// estimate and runs, one kept with a run, and Tonight's when nothing it
// picked is in the library.
func TestAIFailureDetailsAreSentences(t *testing.T) {
	t.Parallel()
	own := &ai.Key{Whose: ai.Server, Provider: ai.Compatible}
	lower := &ai.Error{Reason: ai.ReasonProvider, Key: own, Detail: "this server's own model didn't answer in time"}
	const want = "This server's own model didn't answer in time."

	if f, err := aiOutcome(lower); err != nil || f.Detail != want || f.ProviderName != "this server's own model" {
		t.Errorf("aiOutcome = %+v, %v", f, err)
	}
	if f := answerUnusable(ai.Reply{Key: *own}); !ai.IsSentence(f.Detail) {
		t.Errorf("an unusable answer = %q", f.Detail)
	}
	if f, err := matching.FailureOf(lower); err != nil || f == nil || f.Detail != want {
		t.Errorf("matching's failure = %+v, %v", f, err)
	}
	kept := matchRun(matching.Run{Failure: &matching.Failure{Reason: "provider", Detail: "the server couldn't keep a proposal"}})
	if kept.Failure == nil || kept.Failure.Detail != "The server couldn't keep a proposal." {
		t.Errorf("a run's kept failure = %+v", kept.Failure)
	}

	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	member, m := securityTestUser(t, srv, "member")
	g.Script(ai.Tonight, aitest.Form(map[string]any{"picks": []map[string]any{{"number": 999, "reason": "Not on the list."}}}))
	sub, stop := srv.bus.Subscribe()
	defer stop()
	homeRowsOf(t, srv, member)
	waitForTonight(t, sub, m.ID)
	var got Tonight
	doJSON(t, member, http.MethodGet, srv.URL+"/api/me/tonight", "", &got)
	if got.Failure == nil || got.Failure.Detail != "The answer picked nothing from the library." {
		t.Errorf("Tonight with nothing picked: %+v %+v", got, got.Failure)
	}
}

// What the AI features say they send, and never send, are phrases a page
// puts in its own sentences, with the straight apostrophe the server's
// other words use.
func TestAISendsWords(t *testing.T) {
	t.Parallel()
	var words []string
	for _, w := range aiSends {
		words = append(words, w[0], w[1])
	}
	for _, w := range aiMySends {
		words = append(words, w[0], w[1])
	}
	words = append(words, matching.Sends, matching.NotSent, playlog.NotSent)
	for _, w := range words {
		if strings.ContainsAny(w, ".’") {
			t.Errorf("%q is not a phrase in the server's words", w)
		}
	}
}

// A model at another address can only be the server's key, so it is named
// as the server's own to everyone: the admin who set it, on the check and
// the key card, and the people who use it and don't run it, on their AI
// page and in their status.
func TestServerModelName(t *testing.T) {
	t.Parallel()
	e := newAIServer(t, nil)
	member, account := securityTestUser(t, e.testEnv, "member")
	const name = "this server's own model"
	address := e.stand.CompatibleAddress()

	var check AIKeyCheck
	e.do(t, e.client, "checkServerAIKey", `{"provider":"compatible","address":"`+address+`"}`, &check)
	if !check.OK || check.ProviderName != name {
		t.Errorf("the address's check = %+v", check)
	}
	var page ServerAI
	if r := e.do(t, e.client, "turnOnAI", onAtAddress(address, account.ID), &page); r.StatusCode != http.StatusOK {
		t.Fatalf("turnOnAI -> %d %s", r.StatusCode, r.Body)
	}
	if page.Key == nil || page.Key.ProviderName != name {
		t.Errorf("the server's key card = %+v", page.Key)
	}
	var my MyAI
	e.do(t, member, "getMyAI", "", &my)
	var status ai.Status
	e.do(t, member, "getAI", "", &status)
	if my.State != ai.StateServer || my.Key == nil || my.Key.ProviderName != name || status.Key == nil || status.Key.ProviderName != name {
		t.Errorf("a member on the server's key: page %+v, getAI %+v", my.Key, status.Key)
	}
}

// onAtAddress turns AI on with the model at address as the server's key,
// for the person userID.
func onAtAddress(address string, userID int64) string {
	return fmt.Sprintf(`{"features":["ask","scene"],"key":{"provider":"compatible","address":%q,"model":"local-a"},"ownKeysAllowed":true,"people":[{"userId":%d,"access":"server"}]}`, address, userID)
}

// A question while watching sends a frame only to a model that reads
// pictures, so a person's AI page says what goes on the key in use for
// them: no frame on a model that reads none, and the frame on one that
// does. Either way the line lists everything else that is sent, earlier
// episodes' summaries included.
func TestSceneSendsFollowTheKey(t *testing.T) {
	t.Parallel()
	e := newAIServer(t, nil)
	member, account := securityTestUser(t, e.testEnv, "member")
	if r := e.do(t, e.client, "turnOnAI", onAtAddress(e.stand.CompatibleAddress(), account.ID), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("turnOnAI -> %d %s", r.StatusCode, r.Body)
	}
	mine := func() (MyAI, map[string]string) {
		t.Helper()
		var my MyAI
		if r := e.do(t, member, "getMyAI", "", &my); r.StatusCode != http.StatusOK {
			t.Fatalf("getMyAI -> %d %s", r.StatusCode, r.Body)
		}
		sends := map[string]string{}
		for _, s := range my.Switches {
			sends[s.Feature] = s.Sends
		}
		return my, sends
	}

	my, sends := mine()
	if want := "the title and its description, the subtitles up to that moment, the cast with who plays them, earlier episodes' summaries and your question"; my.Key == nil || my.Key.Pictures || sends["scene"] != want || sends["ask"] != aiMySends[ai.Ask][0] {
		t.Errorf("on a model that reads no pictures (%+v): scene sends %q, ask %q", my.Key, sends["scene"], sends["ask"])
	}

	// Their own key's model reads pictures: the frame is in the line.
	if r := e.do(t, member, "saveMyAIKey", `{`+ownKeyBody+`,"model":"gpt-6.2-sol"}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saveMyAIKey -> %d %s", r.StatusCode, r.Body)
	}
	my, sends = mine()
	if want := "one frame of the picture, the title and its description, the subtitles up to that moment, the cast with who plays them, earlier episodes' summaries and your question"; my.State != ai.StateOwn || my.Key == nil || !my.Key.Pictures || sends["scene"] != want {
		t.Errorf("on their own key (%+v): scene sends %q", my.Key, sends["scene"])
	}
}
