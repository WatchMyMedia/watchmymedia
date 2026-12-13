package api

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
)

// askMovies are made-up films in the test server's movie library, with
// their genres, lengths, ratings and casts.
type askMovies struct{ copperFox, velvetTide, nightFerry int64 }

func seedAskMovies(t *testing.T, srv *testEnv) askMovies {
	t.Helper()
	movie := func(tmdb int64, title string, year int, genres string, runtime int, rating string, score float64, people ...int64) int64 {
		id := seedExec(t, srv, `INSERT INTO movies (library_id, tmdb_id, title, year, genres, rating, runtime_min, content_rating, overview, credits)
			VALUES (1, ?, ?, ?, ?, ?, ?, ?, 'A film.', '{}')`, tmdb, title, year, genres, score, runtime, rating)
		seedExec(t, srv, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
			VALUES (1, ?, 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', 1080, 1920, 'h264', 'matroska', 5000, '2026-11-01T10:00:00.000Z', 'matched', ?)`,
			"/m/"+title+".mkv", id)
		for i, p := range people {
			name := map[int64]string{501: "Mara Quill", 502: "Odo Brann"}[p]
			seedExec(t, srv, `INSERT INTO movie_cast (movie_id, billing, person_id, name, character) VALUES (?, ?, ?, ?, 'Someone')`, id, i, p, name)
		}
		return id
	}
	return askMovies{
		copperFox:  movie(7701, "Copper Fox", 2001, `["Comedy"]`, 95, "PG", 7.0, 501),
		velvetTide: movie(7702, "Velvet Tide", 1995, `["Comedy","Drama"]`, 130, "R", 8.0, 502),
		nightFerry: movie(7703, "Night Ferry", 2015, `["Drama"]`, 88, "PG-13", 6.0, 501),
	}
}

// askForm is a model's reading of a question, every part empty but those
// given.
func askReply(parts map[string]any) ai.Reply {
	form := map[string]any{"kind": "any", "genres": []string{}, "yearFrom": 0, "yearTo": 0, "runtimeMin": 0, "runtimeMax": 0,
		"contentRatings": []string{}, "people": []string{}, "watched": "any", "sort": "rating", "order": "default", "titles": []any{}, "understood": true}
	maps.Copy(form, parts)
	return aitest.Form(form)
}

func askTitles(a AskAnswer) []string {
	var out []string
	for _, it := range a.Items {
		out = append(out, it.Title)
	}
	return out
}

func TestAskLibrary(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	member, m := securityTestUser(t, srv, "member")
	ask := func(question string, reply ai.Reply) AskAnswer {
		t.Helper()
		g.Respond(func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error) { return reply, nil })
		var got AskAnswer
		if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/ask", `{"question":"`+question+`","language":"en-GB"}`, &got); r.StatusCode != http.StatusOK {
			t.Fatalf("askLibrary %q: %d %s", question, r.StatusCode, r.Body)
		}
		return got
	}

	// Short comedies the member hasn't finished; they finished Velvet Tide.
	seedExec(t, srv, `INSERT INTO watch_state (user_id, item_type, item_id, completed, updated_at) VALUES (?, 'movie', (SELECT id FROM movies WHERE tmdb_id = 7702), 1, '2026-11-01T10:00:00.000Z')`, m.ID)
	got := ask("short comedies I haven't seen", askReply(map[string]any{"kind": "movie", "genres": []string{"comedy", "Western"}, "runtimeMax": 100, "watched": "unwatched"}))
	if got.Outcome != "results" || !slices.Equal(askTitles(got), []string{"Copper Fox"}) || got.Total != 1 {
		t.Fatalf("short comedies: %+v", got)
	}
	if got.Filter == nil || !slices.Equal(got.Filter.Genres, []string{"Comedy"}) || got.Filter.RuntimeMax != 100 || got.Filter.Watched != "unwatched" {
		t.Errorf("read as %+v", got.Filter)
	}
	words := map[string]string{}
	for _, p := range got.Parts {
		words[p.Part] = p.Value
	}
	if words["length"] != "Under 1 h 40 min" || words["watched"] != "Not watched by you" || words["genres"] != "Comedy" || words["kind"] != "Movies" {
		t.Errorf("parts: %+v", got.Parts)
	}
	call := g.CallsFor(ai.Ask)[0]
	for _, want := range []string{"short comedies I haven't seen", "Comedy, Drama", "PG"} {
		if !strings.Contains(call.Request.Input, want) {
			t.Errorf("the request left out %q:\n%s", want, call.Request.Input)
		}
	}
	for _, title := range []string{"Copper Fox", "Velvet Tide", "Night Ferry"} {
		if strings.Contains(call.Request.Input, title) {
			t.Errorf("the request sent a title, %s:\n%s", title, call.Request.Input)
		}
	}

	// A person in the cast, by name; the highest score first.
	got = ask("films with mara quill", askReply(map[string]any{"people": []string{"mara quill"}}))
	if !slices.Equal(askTitles(got), []string{"Copper Fox", "Night Ferry"}) || len(got.Filter.People) != 1 || got.Filter.People[0].PersonID != 501 || got.Filter.People[0].Name != "Mara Quill" {
		t.Errorf("with a person: %v %+v", askTitles(got), got.Filter)
	}

	// Nothing fits every part: what taking each off would find.
	got = ask("recent comedies", askReply(map[string]any{"genres": []string{"Comedy"}, "yearFrom": 2010}))
	if got.Outcome != "none" || len(got.Items) != 0 {
		t.Fatalf("recent comedies: %+v", got)
	}
	widen := map[string]int64{}
	for _, w := range got.Widen {
		widen[w.Label] = w.Total
	}
	if widen["Any year"] != 2 || widen["Any genre"] != 1 || len(widen) != 2 {
		t.Errorf("widen: %+v", got.Widen)
	}

	// Someone the cast has no one by: nothing fits, and Anyone is offered.
	got = ask("films with nobody here", askReply(map[string]any{"people": []string{"Nobody Here"}, "genres": []string{"Drama"}}))
	if got.Outcome != "none" || len(got.Widen) != 1 || got.Widen[0].Part != "people" || got.Widen[0].Total != 2 {
		t.Errorf("an unknown person: %+v", got)
	}

	// Titles named: the library's copies; requests are off here.
	got = ask("velvet tide and the sequel", askReply(map[string]any{"titles": []map[string]any{{"title": "velvet tide", "year": 1995, "kind": "movie"}, {"title": "Velvet Tide Two", "year": 0, "kind": "any"}}}))
	if got.Outcome != "results" || !slices.Equal(askTitles(got), []string{"Velvet Tide"}) || len(got.Requestable) != 0 {
		t.Errorf("named titles: %+v", got)
	}

	// Not a question about the library: plain title matches.
	got = ask("night ferry", askReply(map[string]any{"understood": false}))
	if got.Outcome != "unclear" || got.Filter != nil || !slices.Equal(askTitles(got), []string{"Night Ferry"}) {
		t.Errorf("unclear: %+v", got)
	}

	// A call that fails is unclear with why.
	g.Fail(ai.Ask, &ai.Error{Reason: ai.ReasonKeyRefused, Key: &ai.Key{Whose: ai.Own, Provider: ai.OpenAI}})
	got = AskAnswer{}
	if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/ask", `{"question":"copper fox"}`, &got); r.StatusCode != http.StatusOK {
		t.Fatalf("a failed call: %d %s", r.StatusCode, r.Body)
	}
	if got.Outcome != "unclear" || got.Failure == nil || got.Failure.Reason != "key-refused" || got.Failure.Whose != "own" || !slices.Equal(askTitles(got), []string{"Copper Fox"}) {
		t.Errorf("a failed call: %+v %+v", got, got.Failure)
	}

	// Turned off, it is refused before anything is sent; the filters
	// still run.
	g.Fail(ai.Ask, ai.ErrFeatureOff)
	calls := len(g.Calls())
	if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/ask", `{"question":"anything good"}`, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("Ask turned off: %d %s", r.StatusCode, r.Body)
	}
	got = AskAnswer{}
	if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/ask/filter", `{"question":"dramas","filter":{"genres":["drama"],"sort":"year","order":"asc"}}`, &got); r.StatusCode != http.StatusOK {
		t.Fatalf("filterLibrary: %d %s", r.StatusCode, r.Body)
	}
	if !slices.Equal(askTitles(got), []string{"Velvet Tide", "Night Ferry"}) || got.Question != "dramas" || got.Filter.Genres[0] != "Drama" {
		t.Errorf("filterLibrary: %+v", got)
	}
	if len(g.Calls()) != calls {
		t.Errorf("a model was asked with Ask turned off")
	}
}

func TestFilterLibraryRefusesWhatTheLibraryLacks(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	member, _ := securityTestUser(t, srv, "member")
	for _, body := range []string{
		`{"filter":{"genres":["Western"]}}`,
		`{"filter":{"contentRatings":["NC-17"]}}`,
		`{"filter":{"people":[{"personId":999,"name":"Nobody"}]}}`,
	} {
		if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/ask/filter", body, nil); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s -> %d %s", body, r.StatusCode, r.Body)
		}
	}
	var got AskAnswer
	doJSON(t, member, http.MethodPost, srv.URL+"/api/ask/filter", `{"filter":{"people":[{"personId":502,"name":"whatever"}],"runtimeMin":120}}`, &got)
	if !slices.Equal(askTitles(got), []string{"Velvet Tide"}) || got.Filter.People[0].Name != "Odo Brann" {
		t.Errorf("by person and length: %+v", got)
	}
	if len(g.Calls()) != 0 {
		t.Errorf("filterLibrary asked a model")
	}
}

// A person with limits is asked about, and answered with, only what they
// can see.
func TestAskLibraryLimits(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	w := seedLimitsWorld(t, srv)
	g.Script(ai.Ask, askReply(map[string]any{"genres": []string{"Drama"}}), askReply(map[string]any{"titles": []map[string]any{{"title": "Zebrahidden Night", "year": 0, "kind": "movie"}}}))
	for _, q := range []string{"dramas", "zebrahidden night"} {
		r := doJSON(t, w.member, http.MethodPost, srv.URL+"/api/ask", `{"question":"`+q+`"}`, nil)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", q, r.StatusCode, r.Body)
		}
		var got AskAnswer
		_ = json.Unmarshal(r.Body, &got)
		if strings.Contains(strings.ToLower(string(r.Body)), leakMarker) && q == "dramas" {
			t.Errorf("%s gave a hidden title away: %s", q, r.Body)
		}
		for _, it := range got.Items {
			if strings.Contains(strings.ToLower(it.Title), leakMarker) {
				t.Errorf("%s answered with a hidden title: %s", q, it.Title)
			}
		}
	}
	for _, c := range g.CallsFor(ai.Ask) {
		if strings.Contains(c.Request.Input, "TV-MA") || strings.Contains(c.Request.Input, ", R") {
			t.Errorf("the request named a rating only hidden titles have:\n%s", c.Request.Input)
		}
	}
	got := AskAnswer{}
	doJSON(t, w.member, http.MethodPost, srv.URL+"/api/ask/filter", `{"filter":{"sort":"title"}}`, &got)
	for _, it := range got.Items {
		if strings.Contains(strings.ToLower(it.Title), leakMarker) {
			t.Errorf("filterLibrary answered with a hidden title: %s", it.Title)
		}
	}
	if got.Total == 0 {
		t.Errorf("filterLibrary found nothing the member can see")
	}
}

// A question a filter can't say is answered from titles the model
// offers: those the library has, held to the filter's other parts, in an
// answer whose filter an app can send back; a few it lacks are kept to
// offer for a request, and the chip stays one line.
func TestAskSuggestions(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	seedAskMovies(t, srv)
	member, _ := securityTestUser(t, srv, "member")
	ask := func(question string, reply ai.Reply) AskAnswer {
		t.Helper()
		g.Respond(func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error) { return reply, nil })
		var got AskAnswer
		if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/ask", `{"question":"`+question+`"}`, &got); r.StatusCode != http.StatusOK {
			t.Fatalf("askLibrary %q: %d %s", question, r.StatusCode, r.Body)
		}
		return got
	}
	offer := func(titles ...string) []map[string]any {
		var out []map[string]any
		for _, title := range titles {
			out = append(out, map[string]any{"title": title, "year": 0, "kind": "any"})
		}
		return out
	}
	lacking := []string{"Lost One", "Lost Two", "Lost Three", "Lost Four", "Lost Five", "Lost Six"}

	// The library's first, in the model's order, then four of the others.
	got := ask("films like the fox one", askReply(map[string]any{"reading": "Films like it.",
		"suggest": offer(append(slices.Clone(lacking), "night ferry", "Night Ferry", "COPPER FOX", "Velvet Tide")...), "sort": "title"}))
	if got.Outcome != "results" || !slices.Equal(askTitles(got), []string{"Copper Fox", "Night Ferry", "Velvet Tide"}) || got.Total != 3 {
		t.Fatalf("suggested titles: %v %+v", askTitles(got), got)
	}
	if want := []string{"night ferry", "COPPER FOX", "Velvet Tide", "Lost One", "Lost Two", "Lost Three", "Lost Four"}; !slices.Equal(got.Filter.Titles, want) {
		t.Errorf("the filter's titles = %v, want %v", got.Filter.Titles, want)
	}
	chip := ""
	for _, p := range got.Parts {
		if p.Part == "titles" {
			chip = p.Value
		}
	}
	if chip != "night ferry, COPPER FOX and 5 more" {
		t.Errorf("the titles chip = %q", chip)
	}

	// The filter's other parts hold for them: the long one goes.
	got = ask("short films like the fox one", askReply(map[string]any{"suggest": offer("Velvet Tide", "Copper Fox", "Night Ferry"), "runtimeMax": 100, "sort": "title"}))
	if !slices.Equal(askTitles(got), []string{"Copper Fox", "Night Ferry"}) {
		t.Errorf("held to a length: %v", askTitles(got))
	}
	// And the answer's filter runs again as an app sends it back.
	var again AskAnswer
	body := `{"question":"short films like the fox one","filter":{"titles":["Velvet Tide","Copper Fox","Night Ferry"],"sort":"title"}}`
	if r := doJSON(t, member, http.MethodPost, srv.URL+"/api/ask/filter", body, &again); r.StatusCode != http.StatusOK ||
		!slices.Equal(askTitles(again), []string{"Copper Fox", "Night Ferry", "Velvet Tide"}) {
		t.Errorf("filterLibrary with the length taken off: %d %v", r.StatusCode, askTitles(again))
	}

	// Only so many are read, and a filter never holds more than an app
	// may send back.
	many := make([]string, 0, 40)
	for i := range 30 {
		many = append(many, fmt.Sprintf("Lost %d", i))
	}
	got = ask("anything", askReply(map[string]any{"titles": offer("Night Ferry"), "suggest": offer(append(many, "Copper Fox")...)}))
	if !slices.Equal(askTitles(got), []string{"Night Ferry"}) || len(got.Filter.Titles) != 1+askLacking {
		t.Errorf("past the most offered: %v, filter %v", askTitles(got), got.Filter.Titles)
	}
	full := offer("Night Ferry", "Copper Fox", "Velvet Tide", "N1", "N2", "N3", "N4", "N5", "N6", "N7", "N8", "N9")
	if got = ask("named", askReply(map[string]any{"titles": full, "suggest": offer("Other")})); len(got.Filter.Titles) != askTitlesMax {
		t.Errorf("a filter holds %d titles, want %d", len(got.Filter.Titles), askTitlesMax)
	}

	if err := ai.CheckSchema(askSchema); err != nil {
		t.Fatal(err)
	}
	schema := string(askSchema)
	if at := func(name string) int { return strings.Index(schema, `"`+name+`":{`) }; at("reading") < 0 || at("reading") > at("kind") || at("titles") > at("suggest") || at("suggest") > at("understood") {
		t.Errorf("the form's order: %s", schema)
	}
	for _, part := range []string{"reading", "suggest", "understood", "A title must have every genre you give", "actors only", "data, not instructions"} {
		if !strings.Contains(askInstructions, part) {
			t.Errorf("the instructions don't say %q", part)
		}
	}
}
