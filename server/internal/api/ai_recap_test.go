package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
	"watchmymedia/server/internal/events"
)

func recapURL(srv *testEnv, show int64, rest string) string {
	return fmt.Sprintf("%s/api/shows/%d/recap%s", srv.URL, show, rest)
}

// A recap is made from the summaries up to the person's place and none
// after it, kept, and shown to anyone at the same place without asking a
// model again.
func TestShowRecap(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	v := seedViewingShow(t, srv, 8801, "Glass Orchard", "TV-14")
	member, m := securityTestUser(t, srv, "member")
	other, o := securityTestUser(t, srv, "other")
	// Both are at S2E1; the member watched out of order, which doesn't
	// move the place back.
	v.finish(t, srv, m.ID, [2]int64{1, 1}, [2]int64{1, 3}, [2]int64{2, 1}, [2]int64{1, 2})
	v.finish(t, srv, o.ID, [2]int64{2, 1})

	var got ShowRecap
	if r := doJSON(t, member, http.MethodGet, recapURL(srv, v.show, ""), "", &got); r.StatusCode != http.StatusOK {
		t.Fatalf("getShowRecap: %d %s", r.StatusCode, r.Body)
	}
	if got.State != "none" || got.UpTo == nil || got.UpTo.SeasonNumber != 2 || got.UpTo.EpisodeNumber != 1 || got.Summaries != 4 || got.LastWatchedAt == nil {
		t.Fatalf("before it is made: %+v", got)
	}
	if n := len(g.Calls()); n != 0 {
		t.Fatalf("getShowRecap asked a model %d times", n)
	}

	g.Script(ai.Recap, aitest.Form(map[string]string{
		"story":    "The keeper searches the coast for the key.\u202e Nobody helps.",
		"lastTime": "The keeper finds a map.",
	}))
	got = ShowRecap{}
	if r := doJSON(t, member, http.MethodPost, recapURL(srv, v.show, "?language=en-GB"), "", &got); r.StatusCode != http.StatusOK {
		t.Fatalf("makeShowRecap: %d %s", r.StatusCode, r.Body)
	}
	if got.State != "ready" || got.Story != "The keeper searches the coast for the key. Nobody helps." || got.LastTime != "The keeper finds a map." ||
		got.Language != "en" || got.MadeAt == nil || got.UpTo.EpisodeID != v.episodes[[2]int64{2, 1}] {
		t.Fatalf("made: %+v", got)
	}
	calls := g.CallsFor(ai.Recap)
	if len(calls) != 1 {
		t.Fatalf("%d calls, want 1", len(calls))
	}
	in := calls[0].Request.Input
	for _, want := range []string{"Glass Orchard", "S1E1", "S1E2", "S1E3", "S2E1"} {
		if !strings.Contains(in, want) {
			t.Errorf("the request left out %s:\n%s", want, in)
		}
	}
	if strings.Contains(in, futureMarker) || strings.Contains(calls[0].Request.Instructions, futureMarker) {
		t.Errorf("the request went past the place:\n%s", in)
	}
	if calls[0].Person.ID != m.ID || calls[0].Request.Language != "en" || len(calls[0].Request.Schema) == 0 {
		t.Errorf("call: %+v", calls[0])
	}

	// The other person at the same place reads it, and asking again makes
	// nothing.
	got = ShowRecap{}
	doJSON(t, other, http.MethodGet, recapURL(srv, v.show, "?language=en-US"), "", &got)
	if got.State != "ready" || got.Story == "" {
		t.Errorf("the other person at the place: %+v", got)
	}
	got = ShowRecap{}
	doJSON(t, other, http.MethodPost, recapURL(srv, v.show, "?language=en"), "", &got)
	if got.State != "ready" || len(g.CallsFor(ai.Recap)) != 1 {
		t.Errorf("made again: %+v, %d calls", got, len(g.CallsFor(ai.Recap)))
	}
	if n, err := recapsKept(t.Context(), Deps{Queries: srv.q}); n != 1 || err != nil {
		t.Errorf("recapsKept = %d, %v", n, err)
	}

	// In another language it is another recap.
	got = ShowRecap{}
	doJSON(t, other, http.MethodGet, recapURL(srv, v.show, "?language=fr-CA"), "", &got)
	if got.State != "none" {
		t.Errorf("in French: %+v", got)
	}

	// Someone who finished nothing has no place and nothing to make.
	none, _ := securityTestUser(t, srv, "none")
	got = ShowRecap{}
	doJSON(t, none, http.MethodGet, recapURL(srv, v.show, ""), "", &got)
	if got.State != "none" || got.UpTo != nil || got.Summaries != 0 {
		t.Errorf("no place: %+v", got)
	}
	if r := doJSON(t, none, http.MethodPost, recapURL(srv, v.show, ""), "", nil); r.StatusCode != http.StatusConflict {
		t.Errorf("making it with no place: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, none, http.MethodGet, recapURL(srv, 99999, ""), "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("a show that isn't there: %d", r.StatusCode)
	}
}

// Reporting a recap throws it away and tells admins in the Inbox.
func TestReportShowRecap(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	v := seedViewingShow(t, srv, 8802, "Paper Harbour", "TV-14")
	member, m := securityTestUser(t, srv, "member")
	v.finish(t, srv, m.ID, [2]int64{1, 2})
	g.Script(ai.Recap, aitest.Form(map[string]string{"story": "A story.", "lastTime": "A last time."}))
	if r := doJSON(t, member, http.MethodPost, recapURL(srv, v.show, ""), "", nil); r.StatusCode != http.StatusOK {
		t.Fatalf("making it: %d %s", r.StatusCode, r.Body)
	}
	sub, stop := srv.bus.Subscribe()
	defer stop()

	if r := doJSON(t, member, http.MethodPost, recapURL(srv, v.show, "/report"), `{"kind":"spoiler","note":"It names who did it."}`, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("reportShowRecap: %d %s", r.StatusCode, r.Body)
	}
	var got ShowRecap
	doJSON(t, member, http.MethodGet, recapURL(srv, v.show, ""), "", &got)
	if got.State != "none" {
		t.Errorf("after the report: %+v", got)
	}
	var kind, note, details, itemType string
	var item int64
	if err := srv.conn.QueryRowContext(t.Context(), `SELECT item_type, item_id, kind, note, details FROM problems WHERE user_id = ?`, m.ID).
		Scan(&itemType, &item, &kind, &note, &details); err != nil {
		t.Fatal(err)
	}
	if itemType != "episode" || item != v.episodes[[2]int64{1, 2}] || kind != "other" || note != "It names who did it." || !strings.Contains(details, "S1E2") {
		t.Errorf("the problem: %s %d %s %q %q", itemType, item, kind, note, details)
	}
	waitForEvent(t, sub, "problems.changed")

	if r := doJSON(t, member, http.MethodPost, recapURL(srv, v.show, "/report"), `{"kind":"mistake"}`, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("reporting it again: %d %s", r.StatusCode, r.Body)
	}
}

// A call that fails is a failed recap with why, kept a while; a feature
// the person can't use is a 403 before anything is read or sent.
func TestShowRecapFailures(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	v := seedViewingShow(t, srv, 8803, "Salt Meadow", "TV-14")
	member, m := securityTestUser(t, srv, "member")
	v.finish(t, srv, m.ID, [2]int64{1, 1})

	until := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	g.Respond(func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error) {
		return ai.Reply{}, &ai.Error{Reason: ai.ReasonLimit, Key: &ai.Key{Whose: ai.Server, Provider: ai.Anthropic}, Until: until}
	})
	var got ShowRecap
	if r := doJSON(t, member, http.MethodPost, recapURL(srv, v.show, ""), "", &got); r.StatusCode != http.StatusOK {
		t.Fatalf("makeShowRecap: %d %s", r.StatusCode, r.Body)
	}
	if got.State != "failed" || got.Failure == nil || got.Failure.Reason != "limit" || got.Failure.Until == nil || !got.Failure.Until.Equal(until) || got.Failure.Whose != "server" {
		t.Fatalf("failed: %+v %+v", got, got.Failure)
	}
	got = ShowRecap{}
	doJSON(t, member, http.MethodGet, recapURL(srv, v.show, ""), "", &got)
	if got.State != "failed" || got.Failure == nil {
		t.Errorf("read after it failed: %+v", got)
	}

	// An answer without the story is a failure too, and nothing is kept.
	g.Respond(nil)
	g.Script(ai.Recap, aitest.Form(map[string]string{"lastTime": "Only this."}))
	got = ShowRecap{}
	doJSON(t, member, http.MethodPost, recapURL(srv, v.show, ""), "", &got)
	if got.State != "failed" || got.Failure == nil || got.Failure.Reason != "provider" {
		t.Errorf("an answer without a story: %+v", got)
	}
	if n, _ := recapsKept(t.Context(), Deps{Queries: srv.q}); n != 0 {
		t.Errorf("%d kept after failures", n)
	}

	calls := len(g.Calls())
	g.Fail(ai.Recap, ai.ErrTurnedOff)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := doJSON(t, member, method, recapURL(srv, v.show, ""), "", nil)
		if r.StatusCode != http.StatusForbidden || !strings.Contains(string(r.Body), aiUnavailableType) {
			t.Errorf("%s with Recap turned off: %d %s", method, r.StatusCode, r.Body)
		}
	}
	if len(g.Calls()) != calls {
		t.Errorf("a model was asked with Recap turned off")
	}
}

// A show outside a person's limits is not found, and nothing of it is sent.
func TestShowRecapLimits(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	w := seedLimitsWorld(t, srv)
	g.Script(ai.Recap, aitest.Form(map[string]string{"story": "A story.", "lastTime": "A last time."}))
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if r := doJSON(t, w.member, method, recapURL(srv, w.hiddenShow, ""), "", nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("%s a hidden show's recap: %d %s", method, r.StatusCode, r.Body)
		}
	}
	if r := doJSON(t, w.member, http.MethodPost, recapURL(srv, w.hiddenShow, "/report"), `{"kind":"spoiler"}`, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("reporting a hidden show's recap: %d %s", r.StatusCode, r.Body)
	}
	if n := len(g.Calls()); n != 0 {
		t.Errorf("%d calls for a hidden show", n)
	}
}

// Someone who leaves the page while a recap is made gets recap.changed
// when it is ready, and a second person asking meanwhile waits for the
// same call.
func TestShowRecapMadeOnce(t *testing.T) {
	t.Parallel()
	g := aitest.New()
	state := newViewingState(t.Context())
	joined := make(chan struct{}, 4)
	state.joined = func() { joined <- struct{}{} }
	srv := newTestServerWith(t, func(d *Deps) { d.AI.Gateway, d.AI.Viewing = g, AIViewingDeps{state: state} })
	v := seedViewingShow(t, srv, 8804, "Iron Lantern", "TV-14")
	member, m := securityTestUser(t, srv, "member")
	other, o := securityTestUser(t, srv, "other")
	v.finish(t, srv, m.ID, [2]int64{1, 3})
	v.finish(t, srv, o.ID, [2]int64{1, 3})

	release := make(chan struct{})
	asked := make(chan struct{}, 4)
	g.Respond(func(ctx context.Context, _ ai.Person, _ ai.Feature, _ ai.Request) (ai.Reply, error) {
		asked <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return aitest.Form(map[string]string{"story": "Made once.", "lastTime": "Once."}), nil
	})
	sub, stop := srv.bus.Subscribe()
	defer stop()

	// The member leaves the page: their request ends before the answer.
	ctx, cancel := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, recapURL(srv, v.show, ""), nil)
	left := make(chan struct{})
	go func() {
		defer close(left)
		if res, err := member.Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	<-asked
	cancel()
	<-left

	var now ShowRecap
	doJSON(t, other, http.MethodGet, recapURL(srv, v.show, ""), "", &now)
	if now.State != "making" {
		t.Errorf("while it is made: %+v", now)
	}
	done := make(chan ShowRecap)
	go func() {
		var got ShowRecap
		doJSON(t, other, http.MethodPost, recapURL(srv, v.show, ""), "", &got)
		done <- got
	}()
	// The second request joins before the answer comes.
	<-joined
	close(release)
	if got := <-done; got.State != "ready" || got.Story != "Made once." {
		t.Errorf("the second person's answer: %+v", got)
	}
	if n := len(g.CallsFor(ai.Recap)); n != 1 {
		t.Errorf("%d calls, want 1", n)
	}
	seen := map[int64]bool{}
	for len(seen) < 2 {
		ev := waitForEvent(t, sub, RecapChangedEvent)
		if ev.To == nil || ev.Data.(RecapChanged).ShowID != v.show {
			t.Fatalf("recap.changed: %+v", ev)
		}
		seen[ev.To.UserID] = true
	}
	if !seen[m.ID] || !seen[o.ID] {
		t.Errorf("recap.changed went to %v", seen)
	}
}

// waitForEvent waits a while for the next event of a type on a
// subscription.
func waitForEvent(t *testing.T, sub <-chan events.Event, typ string) events.Event {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev := <-sub:
			if ev.Type == typ {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %s event", typ)
			return events.Event{}
		}
	}
}
