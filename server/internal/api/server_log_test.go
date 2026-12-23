package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/logline/linetest"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/playlog"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/serverlog"
)

// logEnv is a test server that keeps its log, wired as the real one is,
// with a clock the test moves.
type logEnv struct {
	*testEnv
	t    *testing.T
	kept *serverlog.Log
	log  *slog.Logger
	file *syncBuffer // the log itself
	now  atomic.Int64
	// onClock is done once, by whoever asks for the time next.
	onClock atomic.Pointer[func()]
	auth    *auth.Service
	acts    *activity.Tracker
}

// quiet has the server's own routes log nothing, so that what they tell the
// readers is what the readers hear, and not a line that happened to follow.
func quiet(d *Deps) { d.Log = slog.New(slog.DiscardHandler) }

func newLogServer(t *testing.T, more ...func(*Deps)) *logEnv {
	t.Helper()
	e := &logEnv{t: t, kept: serverlog.New(), file: &syncBuffer{}}
	e.now.Store(time.Now().UTC().Truncate(time.Second).UnixNano())
	plays := playlog.NewKeeper()
	e.log = slog.New(logline.Wrap(slog.NewTextHandler(e.file, nil), plays, e.kept))
	e.testEnv = newTestServerWith(t, func(d *Deps) {
		remoteAdminDeps(d)
		d.Log, d.ServerLog, e.auth = e.log, e.kept, d.Auth
		ctx, cancel := context.WithCancel(context.Background())
		e.acts = activity.New(d.Conn, d.Bus, e.log, activity.Options{Now: e.clock})
		d.Activity = e.acts
		done := plays.Start(ctx, playlog.Options{Conn: d.Conn, Queries: d.Queries, Bus: d.Bus, Now: e.clock, Also: e.kept.Take,
			Log: logline.In(e.log, logline.Scope{Part: logline.Playback})})
		if err := e.kept.Start(ctx, serverlog.Options{Conn: d.Conn, Queries: d.Queries, Settings: d.Settings, Now: e.clock, Log: e.log,
			Changed: LogChangedPublisher(d.Bus, e.kept), With: d.Auth.SaveLogKeyUse}); err != nil {
			t.Fatal(err)
		}
		for _, change := range more {
			change(d)
		}
		t.Cleanup(func() { cancel(); <-done; <-e.kept.Done() })
	})
	return e
}

func (e *logEnv) clock() time.Time {
	if do := e.onClock.Swap(nil); do != nil {
		(*do)()
	}
	return time.Unix(0, e.now.Load()).UTC()
}

func (e *logEnv) pass(d time.Duration) { e.now.Add(int64(d)) }

// do makes an admin's request, from home unless header says otherwise.
func (e *logEnv) do(want int, method, path, body string, out any, header ...string) reply {
	e.t.Helper()
	r := doJSON(e.t, e.client, method, e.URL+"/api/log"+path, body, out, header...)
	if r.StatusCode != want {
		e.t.Fatalf("%s /log%s %s: %d %s, want %d", method, path, body, r.StatusCode, r.Body, want)
	}
	return r
}

func (e *logEnv) turnOn(parts ...string) LogState {
	e.t.Helper()
	var s LogState
	body, _ := json.Marshal(map[string]any{"action": "turnOn", "parts": parts})
	e.do(200, "PUT", "/detailed", string(body), &s)
	return s
}

func (e *logEnv) key() string {
	e.t.Helper()
	var made NewLogKey
	e.do(201, "POST", "/key", `{"name":"Fictional assistant"}`, &made)
	return made.Key
}

func (e *logEnv) lines(query string) []LogLine {
	e.t.Helper()
	if err := e.kept.Flush(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	var p LogLines
	e.do(200, "GET", "/lines"+query, "", &p)
	return p.Lines
}

// logReply is a reply that follows the log, read a line at a time.
type logReply struct {
	t    *testing.T
	res  *http.Response
	scan *bufio.Scanner
}

// follow asks to follow the log, with the key or, for "", as the admin.
func (e *logEnv) follow(key, query string, header ...string) *logReply {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(e.t.Context(), 30*time.Second)
	e.t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, "GET", e.URL+"/api/log"+query, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	c := e.client
	if key != "" {
		c = &http.Client{Transport: &http.Transport{}}
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = res.Body.Close() })
	return &logReply{t: e.t, res: res, scan: bufio.NewScanner(res.Body)}
}

// next is the next line of the reply as it was written.
func (r *logReply) next() string {
	r.t.Helper()
	for r.scan.Scan() {
		if text := r.scan.Text(); text != "" {
			return text
		}
	}
	r.t.Fatalf("the reply ended without a word: %v", r.scan.Err())
	return ""
}

// until reads lines until one says text.
func (r *logReply) until(text string) LogLine {
	r.t.Helper()
	for {
		var l LogLine
		raw := r.next()
		if err := json.Unmarshal([]byte(raw), &l); err != nil || l.ID == 0 {
			r.t.Fatalf("before %q came %s", text, raw)
		}
		if strings.HasPrefix(l.Text, text) {
			return l
		}
	}
}

// end reads on to the reply's last line, which has to come at once: a
// reader nobody tells finds out by itself, but not until its next beat.
func (r *logReply) end() LogEnd {
	r.t.Helper()
	asked := time.Now()
	for {
		var e LogEnd
		if raw := r.next(); json.Unmarshal([]byte(raw), &e) == nil && e.Ended != "" {
			if took := time.Since(asked); took > serverlog.BeatEvery/2 {
				r.t.Errorf("the reader was told %q only after %v", e.Ended, took)
			}
			if r.scan.Scan() {
				r.t.Fatalf("after its last line came %q", r.scan.Text())
			}
			return e
		}
	}
}

func TestLogRoutes(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	var s LogState
	e.do(200, "GET", "/state", "", &s)
	if s.Detailed.On || s.Key != nil || s.LastRun != nil || !slices.Equal(s.Detailed.Parts, []string{"playback", "live-tv"}) || s.Detailed.AppsSending != 0 ||
		s.Kept != (LogKept{14, 20_000, 7, 100_000}) {
		t.Fatalf("at first: %+v", s)
	}
	for _, c := range []struct{ method, path, body string }{{"PUT", "/detailed", `{"action":"addHour"}`}, {"POST", "/key", `{"name":"x"}`}, {"POST", "/marks", `{}`}} {
		if r := e.do(409, c.method, c.path, c.body, nil); !strings.Contains(string(r.Body), detailedLoggingOffType) {
			t.Errorf("%s while it is off: %s", c.path, r.Body)
		}
	}
	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, &s)
	e.do(204, "DELETE", "/key", "", nil)
	e.do(422, "PUT", "/detailed", `{"action":"turnOn","parts":["kitchen"]}`, nil)
	e.do(422, "PUT", "/detailed", `{"action":"forever"}`, nil)
	e.do(404, "GET", "/lines?found=77", "", nil)

	s = e.turnOn("library")
	if !s.Detailed.On || !slices.Equal(s.Detailed.Parts, []string{"library"}) || !s.Detailed.Until.Equal(e.clock().Add(time.Hour)) || !s.Detailed.Since.Equal(e.clock()) {
		t.Fatalf("turned on: %+v", s.Detailed)
	}
	e.do(200, "PUT", "/detailed", `{"action":"addHour"}`, &s)
	if !s.Detailed.Until.Equal(e.clock().Add(2 * time.Hour)) {
		t.Errorf("an hour more: %+v", s.Detailed)
	}
	if s = e.turnOn(); !slices.Equal(s.Detailed.Parts, []string{"playback", "live-tv"}) {
		t.Errorf("turned on with no parts chosen: %+v", s.Detailed)
	}

	play := logline.In(e.log, logline.Scope{Part: logline.Playback})
	play.Warn("playback segment not ready", logline.CodeKey, logline.CodePartFailed, "play", "p1", "segment", 3)
	play.Debug("a step")
	var mark LogLine
	e.do(201, "POST", "/marks", `{"note":"the picture <froze>"}`, &mark)
	if mark.Source != "mark" || mark.Area != "marked" || mark.Text != "the picture <froze>" || mark.Person != "admin" || !mark.At.Equal(e.clock()) {
		t.Errorf("marked: %+v", mark)
	}
	e.do(422, "POST", "/marks", `{"note":"`+strings.Repeat("x", 201)+`"}`, nil)

	got := e.lines("?part=playback")
	if len(got) != 3 || got[0].ID != mark.ID || got[1].Text != "a step" || got[1].Level != "debug" || !got[1].Detailed ||
		got[2].Text != "playback segment not ready segment=3" || got[2].Level != "warning" || got[2].Play != "p1" || got[2].Area != "serve" {
		t.Errorf("playback's lines: %+v", got)
	}
	if got = e.lines("?level=warning"); len(got) != 1 {
		t.Errorf("warnings: %+v", got)
	}
	var page LogLines
	e.do(200, "GET", "/lines?limit=1", "", &page)
	first := page.Lines[0].ID
	if !page.More {
		t.Error("a page of one has no more")
	}
	e.do(200, "GET", fmt.Sprintf("/lines?limit=1&before=%d", first), "", &page)
	if page.Lines[0].ID >= first {
		t.Errorf("before %d is %d", first, page.Lines[0].ID)
	}

	var found LogFoundList
	e.do(200, "GET", "/found", "", &found)
	if !found.On || len(found.Found) != 2 || found.Found[0].Kind != "part-failed" || found.Found[0].Severity != "error" || found.Found[0].Play != "p1" || found.Found[0].Title == "" ||
		found.Found[1].Kind != "mark" || found.Found[1].Text != "the picture <froze>" {
		t.Fatalf("found: %+v", found)
	}
	if got = e.lines(fmt.Sprintf("?found=%d", found.Found[0].ID)); len(got) != 1 || got[0].Play != "p1" {
		t.Errorf("a found thing's lines: %+v", got)
	}

	r := e.do(200, "GET", "/download", "", nil)
	if text := string(r.Body); !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") || !strings.HasPrefix(r.Header.Get("Content-Disposition"), `attachment; filename="watchmymedia-log-`) ||
		!strings.Contains(text, "WARNING [playback/serve] playback segment not ready segment=3 play=p1\n") || !strings.Contains(text, "MARKED: the picture <froze>\n") {
		t.Errorf("the download: %v\n%s", r.Header, text)
	}

	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, &s)
	if s.Detailed.On || s.LastRun == nil || s.LastRun.Found != 2 || !s.LastRun.EndedAt.Equal(e.clock()) {
		t.Errorf("turned off: %+v, last %+v", s.Detailed, s.LastRun)
	}
	e.do(200, "GET", "/found", "", &found)
	if found.On || len(found.Found) != 2 {
		t.Errorf("what the last time found: %+v", found)
	}

	// Who did it is in the log, and in the kept lines by ID alone.
	for _, said := range []string{`msg="detailed logging turned on" user=admin user_id=1 ip=127.0.0.1`, `msg="detailed logging goes on longer" user=admin`, `msg="detailed logging turned off" user=admin`} {
		if !strings.Contains(e.file.String(), said) {
			t.Errorf("the log doesn't say %s", said)
		}
	}
	who := 0
	for _, l := range e.lines("") {
		if strings.HasPrefix(l.Text, "detailed logging ") {
			who++
			if strings.Contains(l.Text, "admin") || strings.Contains(l.Text, "127.0.0.1") || l.Person != "admin" {
				t.Errorf("who did it: %+v", l)
			}
		}
	}
	if who != 4 {
		t.Errorf("%d lines say who did what", who)
	}
}

func TestFollowLog(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	e.turnOn("everything")
	key := e.key()
	e.log.Info("before")
	r := e.follow(key, "")
	if ct := r.res.Header.Get("Content-Type"); r.res.StatusCode != 200 || !strings.HasPrefix(ct, "application/x-ndjson") || r.res.Header.Get("X-Accel-Buffering") != "no" || r.res.Header.Get("Content-Encoding") != "" {
		t.Fatalf("%d %v", r.res.StatusCode, r.res.Header)
	}
	was := r.until("before")
	doJSON(t, e.client, "GET", e.URL+"/api/libraries", "", nil)
	if l := r.until("http method=GET path=/api/libraries status=200"); l.Part != "library" || l.Area != "request" || !l.Detailed || l.ID <= was.ID {
		t.Errorf("a request's line: %+v", l)
	}
	// One part, carrying on after a line, as an admin does with a sign-in.
	live := logline.In(e.log, logline.Scope{Part: logline.LiveTV})
	live.Info("tuned", "channel", "KXYZ")
	part := e.follow("", fmt.Sprintf("?part=live-tv&after=%d", was.ID))
	if l := part.until("tuned"); l.Channel != "KXYZ" {
		t.Errorf("a Live TV line: %+v", l)
	}
	if third := e.follow("", ""); third.res.StatusCode != http.StatusTooManyRequests {
		t.Errorf("a third reader: %d", third.res.StatusCode)
	}
	// With the key, one takes the place the key had: whoever held it may be
	// a laptop that was closed.
	was = r.until("http method=GET path=/api/log status=429")
	last := r
	if r = e.follow(key, fmt.Sprintf("?after=%d", was.ID)); r.res.StatusCode != http.StatusOK {
		t.Fatalf("the key's reader again: %d", r.res.StatusCode)
	}
	if end := last.end(); end.Ended != "replaced" || end.Text == "" || end.Last < was.ID {
		t.Errorf("the reader whose place it took: %+v", end)
	}
	var s LogState
	e.do(200, "GET", "/state", "", &s)
	if s.Key == nil || s.Key.Name != "Fictional assistant" || s.Key.MadeBy != "admin" || s.Key.LastUsedAt == nil || !strings.HasSuffix(key, s.Key.Hint) || len(s.Key.Hint) != 4 {
		t.Errorf("the key's state: %+v", s.Key)
	}

	// Turned off, both hear of it: the key's reader stops, and the admin's
	// goes on, as the log does.
	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, nil)
	end := r.end()
	if end.Ended != "detailed-logging-ended" || end.Text == "" || end.Last < was.ID {
		t.Errorf("the last line: %+v", end)
	}
	if again := e.follow(key, ""); again.res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the key works after the mode ended: %d", again.res.StatusCode)
	}
	live.Info("tuned again")
	part.until("tuned again")
	// Signed out, the admin's reader stops too.
	if r := doJSON(t, e.client, "POST", e.URL+"/api/auth/logout", "", nil); r.StatusCode >= 300 {
		t.Fatalf("sign out: %d %s", r.StatusCode, r.Body)
	}
	if end = part.end(); end.Ended != "signed-out" {
		t.Errorf("after signing out: %+v", end)
	}
}

// Detailed logging takes the key with it as it ends. A reader that is
// checked just then is told that, and not that somebody ended the key.
func TestKeyCheckedAsDetailedLoggingEnds(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	e.turnOn()
	e.key()
	k, ok, err := e.auth.LogKey(t.Context())
	if err != nil || !ok {
		t.Fatalf("no key: %v", err)
	}
	deps := Deps{ServerLog: e.kept, Auth: e.auth, Net: netguard.Default()}
	// It ends while the check asks whether it is still on.
	turnOff := func() {
		if _, err := e.kept.TurnOff(context.Background()); err != nil {
			t.Error(err)
		}
	}
	home := netguard.NewContext(t.Context(), netguard.Info{Trusted: true})
	if why := keyMayFollow(home, deps, k); why != "" {
		t.Fatalf("told %q while it is on", why)
	}
	e.onClock.Store(&turnOff)
	if why := keyMayFollow(home, deps, k); why != "" && why != serverlog.ModeEnded {
		t.Errorf("told %q as it ended", why)
	}
	if why := keyMayFollow(home, deps, k); why != serverlog.ModeEnded {
		t.Errorf("then told %q", why)
	}
}

// Everything but following the log is refused to the log's key: the whole
// router, what it serves without a sign-in included.
func TestLogKeyOpensOnlyTheLog(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	e.turnOn()
	key := e.key()
	n := 0
	try := func(method, path string) {
		n++
		r := doJSON(t, &http.Client{Transport: http.DefaultTransport}, method, e.URL+path, "", nil, "Authorization", "Bearer "+key)
		if r.StatusCode != http.StatusUnauthorized || method != http.MethodHead && !strings.Contains(string(r.Body), "reads the server's log and nothing else") {
			t.Errorf("%s %s: %d %s", method, path, r.StatusCode, r.Body)
		}
	}
	routes, ok := e.Config.Handler.(chi.Routes)
	if !ok {
		t.Fatal("no routes to walk")
	}
	if err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method == http.MethodGet && route == logPath || method == http.MethodOptions || method == http.MethodConnect || method == http.MethodTrace {
			return nil
		}
		try(method, strings.ReplaceAll(pathParam.ReplaceAllString(route, "1"), "*", "x"))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n < 300 {
		t.Errorf("only %d routes", n)
	}
	for _, path := range []string{"/", "/settings/server", "/api", "/api/log/", "/api/log/state", "/api/nothing", "/api/auth/status", "/api/server", "/api/health"} {
		try("GET", path)
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "HEAD"} {
		try(method, "/api/log")
	}
	// Nor does it work any other way than as a bearer token.
	for path, header := range map[string][]string{"/api/log?access_token=" + key: nil, "/api/log": {"Cookie", auth.CookieName + "=" + key}, "/api/files/1/stream?access_token=" + key: nil} {
		if r := doJSON(t, &http.Client{}, "GET", e.URL+path, "", nil, header...); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with the key elsewhere: %d", path, r.StatusCode)
		}
	}
	t.Logf("%d routes refuse the key", n)

	// It was shown once: nothing kept, logged or answered has it.
	if err := e.kept.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	var everything string
	if err := e.conn.QueryRowContext(t.Context(), `SELECT (SELECT group_concat(token_hash || hint || name) FROM log_key) || (SELECT group_concat(text) FROM log_lines)`).Scan(&everything); err != nil {
		t.Fatal(err)
	}
	everything += e.file.String() + string(e.do(200, "GET", "/state", "", nil).Body)
	if secret := strings.TrimPrefix(key, "wmm_log_"); len(secret) < 40 || strings.Contains(everything, secret) || strings.Contains(everything, secret[:20]) {
		t.Error("the key is kept somewhere")
	}
}

func TestLogKeyEnds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		end  func(e *logEnv, maker *http.Client)
		says string
	}{
		"ended by hand":    {func(e *logEnv, _ *http.Client) { e.do(204, "DELETE", "/key", "", nil) }, "key-ended"},
		"another was made": {func(e *logEnv, _ *http.Client) { e.key() }, "key-ended"},
		"its time was up":  {func(e *logEnv, _ *http.Client) { e.pass(time.Hour); _ = e.kept.Flush(t.Context()) }, "detailed-logging-ended"},
		// No route does this yet, so nothing tells the readers: they are
		// told with the next line.
		"its maker is no longer an admin": {func(e *logEnv, _ *http.Client) {
			if _, err := e.conn.ExecContext(e.t.Context(), "UPDATE users SET is_admin = 0 WHERE id = 2"); err != nil {
				e.t.Error(err)
			}
			e.log.Info("the next line")
		}, "key-ended"},
		"its maker's password was reset": {func(e *logEnv, _ *http.Client) {
			if r := doJSON(t, e.client, "PUT", e.URL+"/api/users/2/password", `{"password":"another-synthetic-password"}`, nil); r.StatusCode >= 300 {
				t.Errorf("resetting: %d %s", r.StatusCode, r.Body)
			}
		}, "key-ended"},
		"its maker changed their password": {func(e *logEnv, maker *http.Client) {
			if r := doJSON(t, maker, "PUT", e.URL+"/api/auth/password", `{"current":"synthetic-password","new":"another-synthetic-password"}`, nil); r.StatusCode >= 300 {
				t.Errorf("changing it: %d %s", r.StatusCode, r.Body)
			}
		}, "key-ended"},
		"its maker is signed out everywhere": {func(e *logEnv, maker *http.Client) {
			var s struct{ Items []struct{ ID string } }
			doJSON(t, maker, "GET", e.URL+"/api/auth/sessions", "", &s)
			for _, s := range s.Items {
				doJSON(t, e.client, "DELETE", e.URL+"/api/auth/sessions/"+s.ID, "", nil)
			}
		}, "key-ended"},
		"its maker's account is gone": {func(e *logEnv, _ *http.Client) {
			if r := doJSON(t, e.client, "DELETE", e.URL+"/api/users/2", "", nil); r.StatusCode >= 300 {
				t.Errorf("deleting: %d %s", r.StatusCode, r.Body)
			}
		}, "key-ended"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newLogServer(t, quiet)
			maker, u := securityTestUser(t, e.testEnv, "Fictional maker")
			if u.ID != 2 {
				t.Fatal(u)
			}
			if _, err := e.conn.ExecContext(t.Context(), "UPDATE users SET is_admin = 1 WHERE id = 2"); err != nil {
				t.Fatal(err)
			}
			e.turnOn()
			var made NewLogKey
			if r := doJSON(t, maker, "POST", e.URL+"/api/log/key", `{"name":"Fictional assistant"}`, &made); r.StatusCode != 201 || r.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("%d %s", r.StatusCode, r.Body)
			}
			e.log.Info("before")
			r := e.follow(made.Key, "")
			r.until("before")
			c.end(e, maker)
			if end := r.end(); end.Ended != c.says {
				t.Errorf("ended %+v, want %s", end, c.says)
			}
			if again := e.follow(made.Key, ""); again.res.StatusCode != http.StatusUnauthorized {
				t.Errorf("it still opens the log: %d", again.res.StatusCode)
			}
			// Made an admin again, its maker gets no old key back.
			if _, err := e.conn.ExecContext(t.Context(), "UPDATE users SET is_admin = 1 WHERE id = 2"); err != nil {
				t.Fatal(err)
			}
			if again := e.follow(made.Key, ""); again.res.StatusCode != http.StatusUnauthorized {
				t.Errorf("it opens the log again: %d", again.res.StatusCode)
			}
		})
	}
}

// Signing out of one browser leaves the key while its maker is signed in on
// another: the assistant that reads with it is on neither.
func TestLogKeyOutlastsOneSignOut(t *testing.T) {
	t.Parallel()
	e := newLogServer(t, quiet)
	e.turnOn()
	key := e.key()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Client{Jar: jar}
	if r := doJSON(t, other, "POST", e.URL+"/api/auth/login", `{"name":"admin","password":"password1"}`, nil); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	out := func(c *http.Client) {
		t.Helper()
		if r := doJSON(t, c, "POST", e.URL+"/api/auth/logout", "", nil); r.StatusCode >= 300 {
			t.Fatalf("sign out: %d %s", r.StatusCode, r.Body)
		}
	}
	e.log.Info("before")
	r := e.follow(key, "")
	r.until("before")
	out(other)
	e.log.Info("after")
	r.until("after")
	out(e.client)
	if end := r.end(); end.Ended != "key-ended" {
		t.Errorf("after the last sign-out: %+v", end)
	}
}

// A key is good for the time of detailed logging it was made in and no
// longer, whatever is left of it: none is made as that ends, and one that
// was left behind opens nothing.
func TestLogKeyOfAnEndedRun(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	e.turnOn()
	key := e.key()
	// The hour is up, and nothing has come round to ending it yet.
	e.pass(time.Hour)
	if r := e.follow(key, ""); r.res.StatusCode != http.StatusUnauthorized {
		t.Errorf("past its end: %d", r.res.StatusCode)
	}
	e.turnOn()
	e.pass(time.Hour)
	if r := e.do(409, "POST", "/key", `{"name":"x"}`, nil); !strings.Contains(string(r.Body), detailedLoggingOffType) {
		t.Errorf("made past its end: %s", r.Body)
	}
	left := func() int {
		t.Helper()
		var n int
		if err := e.conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM log_key").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := left(); n != 0 {
		t.Errorf("%d keys are left", n)
	}
	// One of an ended run, while another is on.
	was := e.turnOn()
	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, nil)
	admin, err := e.q.GetUser(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	var run int64
	if err := e.conn.QueryRowContext(t.Context(), "SELECT MAX(id) FROM log_runs").Scan(&run); err != nil {
		t.Fatal(was, err)
	}
	old, _, err := e.auth.IssueLogKey(t.Context(), auth.User{ID: admin.ID, Name: admin.Name, IsAdmin: true}, "left behind", run)
	if err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		if on {
			e.turnOn()
		}
		if r := e.follow(old, ""); r.res.StatusCode != http.StatusUnauthorized {
			t.Errorf("a key of an ended run, another on %v: %d", on, r.res.StatusCode)
		}
	}
}

// What the key's reader is told in place of a machine's name is the same on
// each of its lines, wherever in the line it is, whatever the machine is
// called and has been called, and different the next time.
func TestLogKeyReadsNoMachine(t *testing.T) {
	t.Parallel()
	e := newLogServer(t, quiet)
	workers := logline.In(e.log, logline.Scope{Part: logline.Workers})
	read := func() (lines []LogLine, text string) {
		t.Helper()
		e.turnOn("workers")
		from := e.lines("?limit=1")
		workers.Info("worker joined", "worker", "Attic")
		workers.Info("worker joined", "worker", "Attic-Mac")
		workers.Info("worker renamed", "worker", "Attic-Mac", "new_worker", "Loft Mac")
		workers.Info("worker renamed", "worker", "Loft Mac", "new_worker", "Cellar")
		workers.Info("a job goes from Attic-Mac to Loft Mac", "channel", "Attic News", "recording", "Tonight in the Cellar")
		e.kept.Take(&logline.Line{At: e.clock(), Part: logline.Workers, Source: logline.SourceServer, Text: "done", Data: `{"on":["Attic-Mac",{"was":"Loft Mac"}],"times":3}`})
		after := int64(0)
		if len(from) > 0 {
			after = from[0].ID
		}
		r := e.follow(e.key(), fmt.Sprintf("?after=%d", after))
		for len(lines) < 6 {
			var l LogLine
			raw := r.next()
			if err := json.Unmarshal([]byte(raw), &l); err != nil {
				t.Fatal(err)
			}
			lines, text = append(lines, l), text+raw+"\n"
		}
		e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, nil)
		return lines, text
	}
	lines, text := read()
	for _, name := range []string{"Attic", "Mac", "Loft", "Cellar"} {
		if strings.Contains(text, name) {
			t.Errorf("the key reads %q:\n%s", name, text)
		}
	}
	attic, mac, loft, cellar := lines[0].Machine, lines[1].Machine, lines[2].Machine, lines[3].Machine
	if !regexp.MustCompile(`^machine-[0-9a-f]{8}$`).MatchString(mac) || len(unique([]string{attic, mac, loft, cellar})) != 4 {
		t.Fatalf("four machines are %q %q %q %q", attic, mac, loft, cellar)
	}
	if want := "worker renamed worker=" + mac + " new_worker=" + loft; lines[2].Text != want {
		t.Errorf("read %q, want %q", lines[2].Text, want)
	}
	if l := lines[4]; l.Text != "a job goes from "+mac+" to "+loft+" channel="+attic+" News recording=Tonight in the "+cellar || l.Channel != attic+" News" || l.Recording != "Tonight in the "+cellar {
		t.Errorf("read %+v", l)
	}
	if want := `{"on":["` + mac + `",{"was":"` + loft + `"}],"times":3}`; string(lines[5].Data) != want {
		t.Errorf("read %s, want %s", lines[5].Data, want)
	}
	if again, _ := read(); again[1].Machine == mac {
		t.Error("the next time it is told the same")
	}
}

// An app says itself what it is, which may be anything.
func TestDeviceKind(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]string{
		{"WatchMyMedia for Android TV", "Android 14", "WatchMyMedia for Android TV"},
		{"Safari", "macOS", "Safari on macOS"},
		{"", "macOS", "macOS"},
		{"Player at 192.168.1.5:8080", "", "Player at at home"},
		{"Player token=abcdefgh", "https://films.example:8080", "Player token=… on …"},
	} {
		if got := deviceKind(c[0], c[1]); got != c[2] {
			t.Errorf("%q on %q is %q, want %q", c[0], c[1], got, c[2])
		}
	}
	if got := deviceKind(strings.Repeat("long ", 100), ""); len(got) > maxDeviceKind+4 {
		t.Errorf("%d bytes", len(got))
	}
}

// A key that is only waiting for lines has nothing written, so a small
// server's disk can sleep while an assistant follows its log.
func TestWaitingReaderWritesNothing(t *testing.T) {
	t.Parallel()
	e := newLogServer(t, quiet)
	e.turnOn()
	key := e.key()
	e.log.Info("before")
	r := e.follow(key, "")
	r.until("before")
	if _, err := e.conn.ExecContext(t.Context(), "UPDATE log_key SET last_used_at = '2026-12-01T20:00:00.000Z'"); err != nil {
		t.Fatal(err)
	}
	if err := e.kept.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	// data_version changes with what any other connection writes.
	own, err := e.conn.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = own.Close() }()
	version := func() (v int64) {
		t.Helper()
		if err := own.QueryRowContext(t.Context(), "PRAGMA data_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	k, _, err := e.auth.LogKey(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	was := version()
	for range 50 {
		e.pass(time.Minute)
		e.kept.CheckReaders()
		if stands, err := e.auth.LogKeyStands(t.Context(), k); !stands || err != nil { // as each check does
			t.Fatal(stands, err)
		}
		if err := e.kept.Flush(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if now := version(); now != was {
		t.Errorf("the database was written while nothing happened: %d to %d", was, now)
	}
	if k, _, err := e.auth.LogKey(t.Context()); err != nil || time.Since(k.LastUsedAt) > time.Minute {
		t.Errorf("last used %v, %v", k.LastUsedAt, err)
	}
	e.log.Info("after")
	r.until("after")
	if version() == was {
		t.Error("a line wrote nothing")
	}
}

// Lines that can't be read are said to be that: a server that is stopping
// is asked again in a moment, and this one is looked into.
func TestFollowThatCannotBeRead(t *testing.T) {
	t.Parallel()
	e := newLogServer(t, quiet)
	e.turnOn()
	key := e.key()
	e.log.Info("before")
	r := e.follow(key, "")
	was := r.until("before")
	if _, err := e.conn.ExecContext(t.Context(), "ALTER TABLE log_machines RENAME TO elsewhere"); err != nil {
		t.Fatal(err)
	}
	e.log.Info("after")
	if end := r.end(); end.Ended != "failed" || end.Last != was.ID {
		t.Errorf("ended %+v after %d", end, was.ID)
	}
}

// Away from home the key asks for the password to be made, and works over
// HTTPS alone, as admin settings do.
func TestLogKeyAwayFromHome(t *testing.T) {
	t.Parallel()
	e := newLogServer(t, quiet)
	e.turnOn()
	if r := e.do(403, "POST", "/key", `{"name":"x"}`, nil, remoteHTTPS...); !strings.Contains(string(r.Body), confirmPasswordType) {
		t.Errorf("made away from home: %s", r.Body)
	}
	if r := doJSON(t, e.client, "POST", e.URL+"/api/auth/confirm", `{"password":"password1"}`, nil, remoteHTTPS...); r.StatusCode != 204 {
		t.Fatalf("confirm: %s", r.Body)
	}
	var made NewLogKey
	e.do(201, "POST", "/key", `{"name":"x"}`, &made, remoteHTTPS...)
	away := e.follow(made.Key, "", remoteHTTPS...)
	if away.res.StatusCode != 200 {
		t.Errorf("over HTTPS: %d", away.res.StatusCode)
	}
	if r := e.follow(made.Key, "", remoteHTTPS[:2]...); r.res.StatusCode != 403 {
		b, _ := io.ReadAll(r.res.Body)
		t.Errorf("over plain HTTP away from home: %d %s", r.res.StatusCode, b)
	}
	if r := e.follow(made.Key, ""); r.res.StatusCode != 200 {
		t.Errorf("over plain HTTP at home: %d", r.res.StatusCode)
	}
	// With admin settings away from home turned off, the reader that is away
	// stops, and the key goes on at home.
	if r := doJSON(t, e.client, "PUT", e.URL+"/api/settings", `{"remoteAdmin":false}`, nil); r.StatusCode != 200 {
		t.Fatalf("turning it off: %d %s", r.StatusCode, r.Body)
	}
	if end := away.end(); end.Ended != "signed-out" {
		t.Errorf("a reader that is away: %+v", end)
	}
	var s LogState
	if e.do(200, "GET", "/state", "", &s); s.Key == nil {
		t.Error("the key went with it")
	}
}

// A member reads none of it, nor hears that it changed; the admin does.
func TestLogChangesReachAdminsAlone(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	member, _ := securityTestUser(t, e.testEnv, "Fictional member")
	if r := doJSON(t, member, "GET", e.URL+"/api/log", "", nil); r.StatusCode != 403 {
		t.Errorf("a member follows the log: %d", r.StatusCode)
	}
	hear := func(c *http.Client) func(event string) string {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(ctx, "GET", e.URL+"/api/events", nil)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		lines := bufio.NewScanner(res.Body)
		return func(until string) string {
			event := ""
			for lines.Scan() {
				if name, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
					event = name
				} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
					if event == LogChangedEvent && until != event {
						t.Errorf("heard %s %s before %s", event, data, until)
					}
					if event == until {
						return data
					}
				}
			}
			t.Fatalf("no %s: %v", until, lines.Err())
			return ""
		}
	}
	admin, other := hear(e.client), hear(member)
	admin("ping")
	other("ping")
	e.turnOn()
	if data := admin(LogChangedEvent); data != `{"detailed":true}` {
		t.Errorf("turned on: %s", data)
	}
	e.key()
	admin(LogChangedEvent)
	e.do(204, "DELETE", "/key", "", nil)
	admin(LogChangedEvent)
	logline.In(e.log, logline.Scope{Part: logline.Playback}).Warn("reset a stalled media connection", logline.CodeKey, logline.CodeStalled, "session", "s")
	_ = e.kept.Flush(t.Context())
	if data := admin(LogChangedEvent); data != `{"detailed":true}` {
		t.Errorf("something was found: %s", data)
	}
	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, nil)
	if data := admin(LogChangedEvent); data != `{"detailed":false}` {
		t.Errorf("turned off: %s", data)
	}
	e.bus.Publish(events.Event{Type: "scan.finished", Data: scanner.ScanFinished{LibraryID: 1}})
	other("scan.finished") // and nothing of the log's before it
}

// An admin reads whose play a line is about; the key's reader, and the
// file an admin sends somebody, name nobody and no address.
func TestLogKeyReadsNobody(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	_, u := securityTestUser(t, e.testEnv, "Rosalind")
	e.turnOn("everything")
	key := e.key()
	id, err := e.acts.Begin(t.Context(), activity.Start{UserID: u.ID, UserName: u.Name, RecordHistory: true,
		Device: activity.DeviceFrom("tv-1", "Rosalind's bedroom TV", "WatchMyMedia for Android TV", "Android", "3.4.0", ""), IP: netip.MustParseAddr("203.0.113.77"),
		FileID: 1, Item: activity.Item{Type: "file", Title: "Heat"}, DurationMs: 600_000, Stream: activity.Stream{Mode: "direct"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.RecordWorkerJoin(t.Context(), db.RecordWorkerJoinParams{Name: "Attic-Mac", Now: db.FormatTime(e.clock()), Capabilities: "{}"}); err != nil {
		t.Fatal(err)
	}
	e.log.Warn("playback segment not ready", "play", id, "ip", "203.0.113.77", "client", "192.168.7.31:4000", "path", "/srv/films/Rosalind/Heat.mkv", "user", "Rosalind")
	e.log.Info("worker left", "worker", "Rosalind-Mac", "from", "192.168.7.31")
	e.log.Info("the job went to Attic-Mac", "user_id", u.ID, "err", "GET https://box.invalid/x?access_token=abcdef said Rosalind is at 192.168.7.31")
	// What every start says of the network, and what a connection that broke
	// says of both its ends.
	e.log.Info("network", "trusted_proxies", []string{"203.0.113.77"}, "admin_networks", []string{"192.168.7.31/32", "2001:db8:7::/48"})
	e.log.Warn("integration unreachable", "integration", "Sonarr", "err", errors.New(`Get "queue": read tcp 192.168.7.31:52345->203.0.113.77:8989: read: connection reset by peer`))
	e.log.Warn("integration unreachable", "integration", "Radarr", "err", errors.New(`Get "queue": dial tcp: lookup radarr.rosalind-films.example on 192.168.7.31:53: no such host`))
	e.log.Info("share signed in", "share", `\\ROSALIND-NAS`)
	if r := doJSON(t, e.client, "POST", e.URL+"/api/log/marks", `{"note":"Rosalind says it stopped"}`, nil); r.StatusCode != 201 {
		t.Fatal(r.StatusCode)
	}

	var admin *LogLine
	for _, l := range e.lines("") {
		if l.Play == id && strings.HasPrefix(l.Text, "playback segment") {
			admin = &l
		}
	}
	if admin == nil || admin.Viewing == nil || admin.Viewing.Person != "Rosalind" || admin.Viewing.DeviceName != "Rosalind's bedroom TV" || admin.Viewing.Title != "Heat" || admin.Viewing.GroupID == 0 ||
		admin.Device != "WatchMyMedia for Android TV" || admin.Text != "playback segment not ready path=Heat.mkv" {
		t.Fatalf("an admin reads %+v", admin)
	}

	r := e.follow(key, "")
	var text strings.Builder
	for !strings.Contains(text.String(), "says it stopped") {
		text.WriteString(r.next() + "\n")
	}
	read := text.String()
	if !strings.Contains(read, `"device":"WatchMyMedia for Android TV"`) || !strings.Contains(read, "someone says it stopped") || !strings.Contains(read, `"machine":"machine-`) || strings.Contains(read, "Attic-Mac") {
		t.Errorf("the key reads\n%s", read)
	}
	for what, text := range map[string]string{"the key's reader": read, "the download": string(e.do(200, "GET", "/download", "", nil).Body)} {
		for _, bad := range []string{"Rosalind", "rosalind", "ROSALIND", `"admin"`, "=admin", "bedroom", "203.0.113.77", "192.168.7.31", "2001:db8", "127.0.0.1", "/srv/", "abcdef", `"person"`, `"viewing"`, "Fictional assistant"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s has %q:\n%s", what, bad, text)
			}
		}
	}
}

// Each request's line names its part, and a play's its session. The usual
// ones are kept only while detailed logging covers their part.
func TestRequestLines(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	get := func(path string) { t.Helper(); doJSON(t, e.client, "GET", e.URL+path, "", nil) }
	e.lines("")
	get("/api/libraries")
	get("/api/libraries/1/files")
	if got := e.lines(""); len(got) != 0 {
		t.Errorf("ordinary requests are kept with detailed logging off: %+v", got)
	}
	const session = "0c1d2e3f405162738495a6b7c8d9e0f1"
	get("/api/nothing/here/at-all")
	get("/api/playback/" + session + "/index.m3u8")
	got := e.lines("")
	if len(got) != 2 || got[1].Text != "" && !strings.HasPrefix(got[1].Text, "http method=GET path=/api/… status=404") || got[1].Part != "everything" {
		t.Errorf("failed requests: %+v", got)
	}
	if l := got[0]; l.Session != session || l.Part != "playback" || l.Area != "serve" || !strings.HasPrefix(l.Text, "http method=GET path=/api/playback/{id}/index.m3u8 status=404") && !strings.HasPrefix(l.Text, "http method=GET path=/api/playback/") {
		t.Errorf("a play's failed request: %+v", l)
	}
	// One refused before it reached its route still says which that was.
	if r := doJSON(t, &http.Client{}, "GET", e.URL+"/api/shows/12/posters", "", nil); r.StatusCode != http.StatusUnauthorized {
		t.Fatal(r.StatusCode)
	}
	if l := e.lines("?limit=1")[0]; l.Part != "library" || !strings.HasPrefix(l.Text, "http method=GET path=/api/shows/12/posters status=401") {
		t.Errorf("a request without a sign-in: %+v", l)
	}
	e.turnOn("everything")
	for path, want := range map[string]struct{ part, path string }{
		"/api/libraries/1/files":  {"library", "/api/libraries/1/files"},
		"/api/home":               {"library", "/api/home"},
		"/api/activity":           {"playback", "/api/activity"},
		"/api/live-tv/activity":   {"live-tv", "/api/live-tv/activity"},
		"/api/auth/sessions":      {"sign-in", "/api/auth/sessions"},
		"/api/settings/workers":   {"workers", "/api/settings/workers"},
		"/api/settings":           {"everything", "/api/settings"},
		"/api/files/1/stream":     {"playback", "/api/files/1/stream"},
		"/api/invites/abcd-1234":  {"everything", "/api/…"},
		"/settings/server/people": {"everything", "/settings/…"},
	} {
		before := e.lines("?limit=1")[0].ID
		get(path)
		var l *LogLine
		for _, line := range e.lines("") {
			if line.ID > before && strings.HasPrefix(line.Text, "http ") {
				l = &line
			}
		}
		if l == nil || l.Part != want.part || !strings.Contains(l.Text, " path="+want.path+" ") {
			t.Errorf("%s: %+v, want %+v", path, l, want)
		}
	}
	// Reading the log adds nothing to it.
	n := e.lines("?limit=1")[0].ID
	e.do(200, "GET", "/state", "", nil)
	e.do(200, "GET", "/found", "", nil)
	if now := e.lines("?limit=1")[0].ID; now != n {
		t.Errorf("reading the log added %d lines", now-n)
	}
	if !strings.Contains(e.file.String(), "path=/api/log/state") {
		t.Error("the log itself lost the request")
	}
}

// A wait the player reported reaches the kept log through the play's own
// lines, and is found.
func TestWaitIsFound(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	e.turnOn()
	id, err := e.acts.Begin(t.Context(), activity.Start{UserID: 1, UserName: "admin", RecordHistory: true, Device: activity.DeviceFrom("tv", "", "", "", "", "x"),
		IP: netip.MustParseAddr("127.0.0.1"), FileID: 1, Item: activity.Item{Type: "file", Title: "Heat"}, DurationMs: 3_600_000, Stream: activity.Stream{Mode: "direct"}})
	if err != nil {
		t.Fatal(err)
	}
	pos := int64(0)
	beat := func(state string, after time.Duration) {
		t.Helper()
		e.pass(after)
		if state == activity.StatePlaying {
			pos += after.Milliseconds()
		}
		if _, err := e.acts.Heartbeat(t.Context(), id, 1, 1, activity.Report{State: state, PositionMs: pos}); err != nil {
			t.Fatal(err)
		}
	}
	beat(activity.StatePlaying, 0)
	for range 3 {
		beat(activity.StatePlaying, 5*time.Second)
	}
	// The play's log hears of a beat a moment after it was sent, and may
	// then read the clock too late: the wait is made again until it is seen
	// at its length.
	long := func() bool {
		return slices.ContainsFunc(e.lines("?part=playback"), func(l LogLine) bool { return strings.HasPrefix(l.Text, "waited 7.0 s") })
	}
	for try := 0; !long(); try++ {
		if try == 100 {
			t.Fatalf("no wait of 7 seconds in %+v", e.lines("?part=playback"))
		}
		beat(activity.StatePlaying, 5*time.Second)
		beat(activity.StateBuffering, 0)
		time.Sleep(20 * time.Millisecond)
		beat(activity.StatePlaying, 7*time.Second)
		time.Sleep(20 * time.Millisecond)
	}
	var found LogFoundList
	e.do(200, "GET", "/found", "", &found)
	// One that ran into the play's start is found as a slow start besides.
	if !slices.ContainsFunc(found.Found, func(f LogFound) bool {
		return f.Kind == "waited" && f.Play == id && f.Viewing != nil && strings.HasPrefix(f.Text, "waited ")
	}) {
		t.Errorf("found %+v", found)
	}
}

// A channel refused for want of a tuner says which, so it can be found.
func TestRefusedChannelIsLogged(t *testing.T) {
	t.Parallel()
	tuner := httptest.NewServer(hdhrtest.New(nil))
	t.Cleanup(tuner.Close)
	log, logged := linetest.New()
	var live *livetv.Service
	srv := newTestServerWith(t, func(d *Deps) {
		live = livetv.New(d.Queries, d.Settings, func(a string) (*hdhomerun.Client, error) { return hdhomerun.New(a, hdhrtest.Transport(tuner.URL)) })
		pm := playback.NewManager("ffmpeg", t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 4, slog.New(slog.DiscardHandler))
		d.Log, d.LiveTV, d.Playback = log, live, pm
		d.LiveSessions = livetv.NewSessions(live, pm, livetv.SessionOptions{FFmpeg: "ffmpeg", Dir: t.TempDir(), Validate: LiveSignIn(d.Auth)})
		t.Cleanup(d.LiveSessions.Close)
	})
	source, err := live.Add(t.Context(), "tuner.test", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range source.Device.Tuners {
		if _, err := live.ReserveViewerSource(t.Context(), fmt.Sprint("taken-", i), source.ID); err != nil {
			t.Fatal(err)
		}
	}
	channels, err := live.Channels(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/live-tv/sessions", fmt.Sprintf(`{"channelId":%q,"requestId":"one","quality":"480"}`, channels[0].ID), nil); r.StatusCode != http.StatusConflict && r.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("with every tuner taken: %d %s", r.StatusCode, r.Body)
	}
	if of := logged.Of(livetv.EveryTunerBusy); len(of) != 1 || of[0].Channel != channels[0].Name || of[0].Part != logline.LiveTV || of[0].User != 1 {
		t.Errorf("logged %q", logged.Texts())
	}
}

// A handler's panic, and a failure's reason, are found with the request
// they were for, and name nothing its path held.
func TestFailedRequestsAreFound(t *testing.T) {
	t.Parallel()
	e := newLogServer(t)
	e.turnOn("everything")
	e.Config.Handler.(*chi.Mux).Get("/api/panics/{code}", func(http.ResponseWriter, *http.Request) { panic("divide by zero") })
	if r := doJSON(t, e.client, "GET", e.URL+"/api/panics/fictional-code", "", nil); r.StatusCode != http.StatusInternalServerError {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	for _, l := range e.lines("?level=error") {
		if !strings.HasPrefix(l.Text, "request panicked method=GET path=/api/panics/{code} panic=divide by zero") || strings.Contains(l.Text, "fictional-code") || strings.Contains(l.Text, "/Users/") {
			t.Errorf("kept %+v", l)
		}
	}
	var found LogFoundList
	e.do(200, "GET", "/found", "", &found)
	if len(found.Found) != 1 || found.Found[0].Kind != "server-error" || found.Found[0].Times != 1 {
		t.Errorf("found %+v", found)
	}
}
