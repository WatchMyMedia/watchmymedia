package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"watchmymedia/server/internal/ai/core"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/images"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/integrations/apiclient"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/guide"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/logline/linetest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/plexsync"
	"watchmymedia/server/internal/serverlog"
)

// What became of a request is on its line in the log: that another service
// failed it, that there was no room for it, or that the server did fail. An
// answer the server gives on purpose is none of them, and the one who asked
// reads the same as before.
func TestAnswersSayWhatBecameOfThem(t *testing.T) {
	t.Parallel()
	const service, none, failed, noRoom = logline.CodeServiceFailed, "", logline.CodeAnswerFailed, logline.CodeRefused
	unreachable := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	log := slog.New(slog.DiscardHandler)
	for name, c := range map[string]struct {
		err    error
		status int
		code   string
		why    string
	}{
		"Sonarr said no":               {integrationError(&apiclient.Error{App: "Sonarr", Status: 500}), 502, service, "Sonarr"},
		"Seerr said no":                {integrationError(&apiclient.Error{App: "Seerr", Status: 500}), 502, service, "Seerr"},
		"an app can't be reached":      {integrationError(unreachable), 502, service, "Radarr, Sonarr or Seerr"},
		"TMDB can't be reached":        {tmdbError(unreachable), 502, service, "TMDB"},
		"Plex can't be reached":        {plexError(&plexsync.Error{Code: "unreachable"}), 502, service, "Plex"},
		"an AI provider can't be":      {aiCoreError(&core.Unasked{Message: "no answer"}), 502, service, "the AI provider"},
		"the sign-in check is down":    {signInError(t.Context(), Deps{Log: log}, challenge.ErrUnavailable), 503, service, "the sign-in check"},
		"the sign-in check's quota":    {signInError(t.Context(), Deps{Log: log}, challenge.ErrOverQuota), 503, service, "the sign-in check"},
		"the tuner is off":             {liveError(hdhomerun.ErrOffline), 503, service, "the tuner"},
		"a 502 that says no more":      {huma.Error502BadGateway("no"), 502, service, ""},
		"too many plays":               {startError(playback.ErrTooManySessions), 503, noRoom, "too many plays"},
		"no room for a play":           {startError(playback.ErrStorageBudget), 503, noRoom, "no room for its files"},
		"too many channels":            {liveError(playback.ErrTooManySessions), 503, noRoom, "too many plays"},
		"no room for a channel":        {liveError(playback.ErrStorageBudget), 503, noRoom, "no room for its files"},
		"another size isn't ready yet": {startError(playback.ErrLadderNotReady), 503, none, ""},
		"no TMDB key":                  {tmdbReady(Deps{}), 503, none, ""},
		"not on this server":           {noActivity(), 503, none, ""},
		"not found":                    {huma.Error404NotFound("no"), 404, none, ""},
		"access can't be checked":      {liveError(livetv.ErrAccessCheck), 503, failed, ""},
		"a play that can't start":      {startError(errors.New("exit status 1")), 500, failed, ""},
		"a database error":             {errors.New("disk I/O error"), 500, failed, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log, logged := linetest.New()
			r := chi.NewMux()
			r.Use(noteRequest(true), requestLogger(log, routeTable{}))
			cfg := huma.DefaultConfig("test", "1")
			cfg.CreateHooks, cfg.Transformers = nil, []huma.Transformer{noteAnswer}
			huma.Register(humachi.New(r, cfg), huma.Operation{OperationID: "x", Method: "GET", Path: "/x"}, func(context.Context, *struct{}) (*struct{}, error) { return nil, c.err })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
			lines := logged.Of("http")
			if len(lines) != 1 {
				t.Fatalf("logged %q", logged.Texts())
			}
			line := lines[0]
			if w.Code != c.status || line.Code != c.code || line.Attr(serverlog.WhyKey) != c.why || line.Detailed {
				t.Fatalf("%d, logged %+v", w.Code, line)
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["status"] != float64(c.status) || body["title"] == "" || w.Header().Get("Content-Type") != "application/problem+json" {
				t.Errorf("answered %s %v", w.Body, w.Header())
			}
			for k := range body {
				if k != "status" && k != "title" && k != "detail" && k != "type" && k != "errors" {
					t.Errorf("the answer has %q: %s", k, w.Body)
				}
			}
		})
	}
}

// Every 502 is another service's failure and says which: a new one that
// doesn't is found here.
func TestEvery502NamesItsService(t *testing.T) {
	t.Parallel()
	n, named := 0, 0
	linetest.Source(t, func(path string, at *token.FileSet, f *ast.File) {
		if !strings.HasPrefix(path, "internal/api/") {
			return
		}
		is502 := func(n ast.Node) bool {
			s, ok := n.(*ast.SelectorExpr)
			return ok && s.Sel.Name == "Error502BadGateway"
		}
		inService := map[ast.Node]bool{}
		ast.Inspect(f, func(node ast.Node) bool {
			c, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if f, ok := c.Fun.(*ast.Ident); ok && f.Name == "otherService" {
				named++
				for _, a := range c.Args {
					if a, ok := a.(*ast.CallExpr); ok {
						inService[a.Fun] = true
					}
				}
			}
			if is502(c.Fun) {
				if n++; !inService[c.Fun] {
					t.Errorf("%s: a 502 that doesn't say whose failure it is (otherService)", at.Position(c.Pos()))
				}
			}
			return true
		})
	})
	if n < 15 || named < n {
		t.Errorf("found %d, %d of them named", n, named)
	}
}

// An answer nobody waited for is no failure: a player drops what it asked
// for each time somebody seeks.
func TestRequestsTheirClientLeft(t *testing.T) {
	t.Parallel()
	const session = "0c1d2e3f405162738495a6b7c8d9e0f1"
	e := newLogServer(t)
	arrived, left := make(chan struct{}), make(chan struct{})
	mux := e.Config.Handler.(*chi.Mux)
	// As the server's own routes answer when what they wait for is given
	// up: one says so, one says the file isn't there, and one says nothing.
	for name, fail := range map[string]func(w http.ResponseWriter, r *http.Request){
		"unavailable": func(w http.ResponseWriter, r *http.Request) {
			logline.BecauseOf(r.Context(), logline.CodeAnswerFailed, "")
			http.Error(w, "playback failed: "+r.Context().Err().Error(), http.StatusServiceUnavailable)
		},
		"gateway": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusBadGateway) },
		"missing": http.NotFound,
		"nothing": func(http.ResponseWriter, *http.Request) {},
	} {
		mux.Get("/api/playback/{session}/left/"+name, func(w http.ResponseWriter, r *http.Request) {
			arrived <- struct{}{}
			<-r.Context().Done()
			fail(w, r)
			left <- struct{}{}
		})
	}
	leave := func() {
		t.Helper()
		for _, name := range []string{"unavailable", "gateway", "missing", "nothing"} {
			ctx, cancel := context.WithCancel(t.Context())
			req, err := http.NewRequestWithContext(ctx, "GET", e.URL+"/api/playback/"+session+"/left/"+name, nil)
			if err != nil {
				t.Fatal(err)
			}
			go func() { <-arrived; cancel() }()
			if res, err := e.client.Do(req); err == nil {
				_ = res.Body.Close()
				t.Errorf("%s: answered %d", name, res.StatusCode)
			}
			<-left
		}
	}
	e.turnOn("everything") // these routes were added after the server's own, and are of no part
	leave()
	for by := time.Now().Add(20 * time.Second); len(e.lines("?part=playback")) < 4 && time.Now().Before(by); {
		time.Sleep(10 * time.Millisecond) // a line comes after its answer
	}
	got := e.lines("?part=playback")
	if len(got) != 4 {
		t.Fatalf("%d lines: %+v", len(got), got)
	}
	for _, l := range got {
		if !strings.Contains(l.Text, " status=499 ") || !l.Detailed || l.Session != session {
			t.Errorf("kept %+v", l)
		}
	}
	var found LogFoundList
	if e.do(200, "GET", "/found", "", &found); len(found.Found) != 0 {
		t.Errorf("found %+v", found.Found)
	}
	// The usual log has none of them.
	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, nil)
	leave()
	time.Sleep(20 * time.Millisecond)
	if got := e.lines("?part=playback"); len(got) != 4 {
		t.Errorf("the usual log has some: %+v", got)
	}
}

// Whoever can reach the server can ask it for anything, as fast as they
// like. A few lines of it are kept, with how many more there were, and what
// else the log had stays.
func TestRefusedRequestsAreCounted(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	e.log.Info("server listening")
	was := len(e.lines(""))
	nobody := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 8}}
	for i := range 600 {
		path := "/api/libraries"
		if i%2 == 1 {
			path = fmt.Sprintf("/api/nothing/%d", i)
		}
		if r := doJSON(t, nobody, "GET", e.URL+path, "", nil); r.StatusCode != http.StatusUnauthorized {
			t.Fatal(r.StatusCode)
		}
	}
	doJSON(t, nobody, "POST", e.URL+"/api/auth/login", `{"name":"admin","password":"wrong"}`, nil)
	// A signed-in person's are counted too, and theirs are the log's own.
	for range 20 {
		doJSON(t, e.client, "GET", e.URL+"/api/shows/999", "", nil)
	}
	e.lines("")
	e.pass(time.Minute)
	lines := e.lines("?limit=500")
	if n := len(lines) - was; n > 20 {
		t.Errorf("%d lines of 620 are kept", n)
	}
	said := map[string]bool{}
	for _, l := range lines {
		said[l.Text] = true
	}
	for _, want := range []string{
		"server listening",
		"and more like the last ones within a minute: http GET /api/libraries 401 times=297",
		"and more like the last ones within a minute: http GET (no such route) 401 times=297",
		"and more like the last ones within a minute: http GET /api/shows/… 404 times=17",
	} {
		if !said[want] {
			t.Errorf("the log doesn't say %q: %v", want, said)
		}
	}
	depths := map[int64]int{}
	rows, err := e.conn.QueryContext(t.Context(), "SELECT depth, COUNT(*) FROM log_lines WHERE text LIKE '%http%' GROUP BY depth")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var depth int64
		var n int
		if err := rows.Scan(&depth, &n); err != nil {
			t.Fatal(err)
		}
		depths[depth] = n
	}
	if err := rows.Err(); err != nil || len(depths) != 2 || depths[0] != 4 || depths[2] != 9 {
		t.Errorf("lines of each depth: %v, %v", depths, err)
	}
}

// A line of a request is a stranger's until the server knows who made it.
func TestWhoARequestIsKnownBy(t *testing.T) {
	t.Parallel()
	log, logged := linetest.New()
	srv := newTestServerWith(t, func(d *Deps) { d.Log = log })
	nobody := &http.Client{}
	for _, c := range []struct {
		client       *http.Client
		method, path string
		body, header string
		outside      bool
	}{
		{srv.client, "GET", "/api/libraries", "", "", false},
		{nobody, "GET", "/api/libraries", "", "", true},
		{nobody, "GET", "/api/server", "", "", true},
		{nobody, "GET", "/api/libraries", "", "Bearer " + auth.CookieName, true},
		{nobody, "POST", "/api/auth/login", `{"name":"admin","password":"wrong"}`, "", true},
		{srv.client, "GET", "/api/auth/status", "", "", false}, // needs no sign-in, and has one
	} {
		from := len(logged.Of("http"))
		var header []string
		if c.header != "" {
			header = []string{"Authorization", c.header}
		}
		doJSON(t, c.client, c.method, srv.URL+c.path, c.body, nil, header...)
		var of []*logline.Line
		for by := time.Now().Add(20 * time.Second); len(of) == 0 && time.Now().Before(by); { // a line comes after its answer
			time.Sleep(time.Millisecond)
			of = logged.Of("http")[from:]
		}
		if len(of) != 1 || of[0].Outside != c.outside {
			t.Errorf("%s %s: logged %+v, want outside to be %v", c.method, c.path, of, c.outside)
		}
	}
}

// everyRoute gives a test's server what it has only some of its routes with.
func everyRoute(t *testing.T, d *Deps) {
	t.Helper()
	d.Images = images.New(t.TempDir(), "").Handler()
	d.Integrations = integrations.New(d.Queries, &pathRecorder{}, d.Log)
	d.LiveTV = livetv.New(d.Queries, d.Settings, nil)
	d.Guide = guide.New(d.Queries, d.Settings, d.LiveTV, guide.Options{ArtDir: t.TempDir()})
}

// What takes long because of what it is isn't slow: the routes that send a
// file or a stream, those asked to wait and those that ask an AI, and no
// other. A new one of them, or a route with a handler of its own, is found
// here.
func TestTakesItsTime(t *testing.T) {
	t.Parallel()
	routes, all := routeTable{}, map[string]bool{}
	srv := newTestServerWith(t, func(d *Deps) { everyRoute(t, d) })
	r := srv.Config.Handler.(chi.Routes)
	routes.add(r, srv.api, logline.Everything)
	_ = chi.Walk(r, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		all[method+" "+pattern] = true
		return nil
	})
	want := map[string]string{}
	for how, of := range map[string][]string{
		"long": {
			// A stream, or a long poll.
			"GET /api/events", "GET /api/log",
			// Files.
			"GET /api/log/download", "GET /api/history.csv", "GET /api/stats/titles.csv", "GET /api/backups/download",
			"GET /api/files/{id}/stream", "HEAD /api/files/{id}/stream", "GET /api/files/{id}/subtitles/{track}", "GET /api/playback/{session}/{name}",
			"GET /api/offline/{id}/stream", "HEAD /api/offline/{id}/stream", "GET /api/offline/{id}/hls/{name}", "GET /api/offline/{id}/subtitles/{track}",
			"GET /api/live-tv/sessions/{id}/hls/{name}", "HEAD /api/live-tv/sessions/{id}/hls/{name}",
			"GET /api/files/{id}/trickplay/{version}/{sheet}", "HEAD /api/files/{id}/trickplay/{version}/{sheet}",
			"GET /api/images/{size}/{file}", "GET /api/live-tv/art/{id}", "GET /api/files/{id}/frames/{frame}", "HEAD /api/files/{id}/frames/{frame}",
			// Documents, and what the Mac's menu bar reads.
			"GET /api/docs", "GET /api/openapi.json", "GET /api/openapi.yaml", "GET /api/openapi-3.0.json", "GET /api/openapi-3.0.yaml", "GET /api/schemas/{schema}",
			"GET /api/playback/local",
			// Asks an AI.
			"POST /api/ask", "POST /api/shows/{id}/recap", "POST /api/files/{id}/questions", "POST /api/history/plays/{id}/explain",
		},
		"asked": {"GET /api/live-tv/sessions/{id}"},
	} {
		for _, route := range of {
			want[route] = how
			if !all[route] {
				t.Errorf("there is no %s", route)
			}
		}
	}
	for route := range all {
		method, pattern, _ := strings.Cut(route, " ")
		got := ""
		switch {
		case routes.takesItsTime(pattern, httptest.NewRequest(method, "/x", nil)):
			got = "long"
		case routes.takesItsTime(pattern, httptest.NewRequest(method, "/x?waitMs=10", nil)):
			got = "asked"
		}
		if got != want[route] {
			t.Errorf("%s takes its time: %q, want %q", route, got, want[route])
		}
	}
	// The web app's own files, which are no route of the API's.
	if !routes.takesItsTime("/*", httptest.NewRequest("GET", "/assets/index.js", nil)) {
		t.Error("a file of the web app is slow")
	}
}
