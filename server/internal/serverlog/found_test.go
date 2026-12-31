package serverlog

import (
	"go/ast"
	"go/token"
	"log/slog"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/logline/linetest"
)

func (e *env) found() []Found {
	e.t.Helper()
	e.flush()
	things, _, err := e.Found(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	return things
}

// Each rule on lines it should find, and on ones like them it should not.
func TestRules(t *testing.T) {
	t.Parallel()
	type line func(e *env)
	log := func(p logline.Part, level slog.Level, msg string, args ...any) line {
		return func(e *env) { e.in(p).Log(e.t.Context(), level, msg, args...) }
	}
	coded := func(p logline.Part, level slog.Level, code, msg string, args ...any) line {
		return log(p, level, msg, append([]any{logline.CodeKey, code}, args...)...)
	}
	request := func(status int, dur, code string, args ...any) line {
		return func(e *env) {
			l := e.request(logline.Library)
			if code != "" {
				l, args = e.in(logline.Library), append([]any{logline.CodeKey, code}, args...)
			}
			l.Info("http", append([]any{"method", "GET", "path", logline.As("/api/shows/12/seasons", func() string { return "/api/shows/12/seasons" }), "status", status, "dur", dur, "req_id", "box/AbCdEfGhIj-000001"}, args...)...)
		}
	}
	failed, slow := logline.CodeAnswerFailed, logline.CodeAnswerSlow
	waited := func(code, data string) line {
		return func(e *env) {
			e.Take(&logline.Line{At: e.clock(), Level: slog.LevelWarn, Part: logline.Playback, Area: logline.AreaPlay, Source: logline.SourceServer,
				Play: "play-1", Code: code, Text: "waited", Data: data})
		}
	}
	wait, trouble, first := waited(logline.CodeWaited, `{}`), waited(logline.CodeTrouble, `{}`), logline.CodeFirstPicture
	told := func(level slog.Level, msg string, args ...any) line {
		return func(e *env) {
			r := slog.NewRecord(e.clock(), level, msg, 0)
			r.Add(args...)
			e.FromApp(e.t.Context(), "sign-in-1", e.admin, logline.Playback, []slog.Attr{slog.String("play", "play-1")}, []slog.Record{r})
		}
	}
	pass := func(d time.Duration) line { return func(e *env) { e.pass(d) } }
	times := func(n int, l line) line {
		return func(e *env) {
			for range n {
				l(e)
			}
		}
	}
	warn, info, fault := slog.LevelWarn, slog.LevelInfo, slog.LevelError
	for name, c := range map[string]struct {
		lines []line
		// want is the kind and the text of what is found; "" for nothing.
		kind  Kind
		text  string
		times int64
		// ids are how many lines it has, times when 0.
		ids int
	}{
		"a run that failed":         {lines: []line{coded(logline.Playback, fault, logline.CodePartFailed, "playback run failed", "session", "session-1", "err", "exit status 1")}, kind: PartFailed, text: "playback run failed err=exit status 1", times: 1},
		"a segment that never came": {lines: []line{times(3, coded(logline.Playback, warn, logline.CodePartFailed, "playback segment not ready", "session", "session-1", "segment", 4))}, kind: PartFailed, text: "playback segment not ready segment=4", times: 3},
		"a channel whose encoder":   {lines: []line{coded(logline.LiveTV, fault, logline.CodePartFailed, "live encoder failed", "session", "l1", "channel", "KXYZ"), log(logline.LiveTV, warn, "live session failed", "session", "l1", "channel", "KXYZ", "reason", "encoder_failed")}, kind: PartFailed, text: "live encoder failed channel=KXYZ", times: 1},
		// The words are nobody's but the reader's.
		"the same said otherwise":   {lines: []line{coded(logline.Playback, fault, logline.CodePartFailed, "a run went wrong", "session", "session-1")}, kind: PartFailed, text: "a run went wrong", times: 1},
		"the same words of another": {lines: []line{log(logline.Library, warn, "request failed", "request", 3), log(logline.Library, warn, "playback run failed", "session", "session-1")}},
		"a part answered 500":       {lines: []line{coded(logline.Library, fault, logline.CodeAnswerWhy, "request failed", "req_id", "box/AbCdEfGhIj-000001", "err", "disk"), request(500, "3ms", failed, "session", "session-1")}, kind: PartFailed, text: "http method=GET path=/api/shows/12/seasons status=500 dur=3ms req_id=AbCdEfGhIj-000001", times: 1, ids: 2},
		"a part that isn't there":   {lines: []line{request(404, "3ms", "", "session", "session-1")}},
		"a part nobody waits for":   {lines: []line{times(3, request(499, "3ms", "", "session", "session-1"))}},
		"an answer of 500":          {lines: []line{coded(logline.Library, fault, logline.CodeAnswerWhy, "request failed", "req_id", "box/AbCdEfGhIj-000001", "err", "disk"), request(500, "3ms", failed)}, kind: ServerError, text: "http method=GET path=/api/shows/12/seasons status=500 dur=3ms req_id=AbCdEfGhIj-000001", times: 1, ids: 2},
		"an answer of 404":          {lines: []line{request(404, "3ms", "")}},
		"try again in a moment":     {lines: []line{times(3, request(503, "3ms", "", "retry_after", "2"))}},
		"a panic":                   {lines: []line{coded(logline.Everything, fault, failed, "request panicked", "path", "/api/shows/1", "panic", "nil map")}, kind: ServerError, text: "request panicked path=1 panic=nil map", times: 1},
		"another service":           {lines: []line{times(2, request(502, "3ms", logline.CodeServiceFailed, WhyKey, "Sonarr"))}, kind: OtherService, text: "Sonarr didn't answer (GET /api/shows/…/seasons)", times: 2},
		// Which waits count, and when they are trouble, is Activity's to say.
		"a wait that is trouble":      {lines: []line{trouble}, kind: Waited, text: "waited", times: 1},
		"waits that became trouble":   {lines: []line{wait, pass(time.Minute), wait, waited("", `{}`), pass(time.Minute), trouble, trouble}, kind: Waited, text: "waited", times: 4},
		"waits that are none":         {lines: []line{wait, wait, waited("", `{"waitedMs":60000}`)}},
		"the wait a play starts with": {lines: []line{waited(first, `{"waitedMs":8000}`)}},
		"a long one":                  {lines: []line{waited(first, `{"waitedMs":11000}`)}, kind: SlowStart, text: "took 11.0 s to start", times: 1},
		"a long one by the player":    {lines: []line{waited(first, `{"waitedMs":8000,"startupMs":12000}`)}, kind: SlowStart, text: "took 12.0 s to start", times: 1},
		"a slow start":                {lines: []line{coded(logline.Playback, warn, logline.CodeSlowStart, "slow playback start", "session", "session-1", "total_ms", 12_340)}, kind: SlowStart, text: "took 12.3 s to start", times: 1},
		"a slow start told of twice": {lines: []line{coded(logline.Playback, warn, logline.CodeSlowStart, "slow playback start", "session", "session-1", "total_ms", 12_340),
			waited(first, `{"waitedMs":13000}`)}, kind: SlowStart, text: "took 13.0 s to start", times: 1, ids: 2},
		"two slow starts":          {lines: []line{times(2, coded(logline.Playback, warn, logline.CodeSlowStart, "slow playback start", "session", "session-1", "total_ms", 12_340))}, kind: SlowStart, text: "took 12.3 s to start", times: 2},
		"a start not so slow":      {lines: []line{coded(logline.Playback, warn, logline.CodeSlowStart, "slow playback start", "session", "session-1", "total_ms", 9_000)}},
		"no tuner":                 {lines: []line{coded(logline.LiveTV, warn, logline.CodeRefused, "every tuner is in use", "channel", "KXYZ")}, kind: Refused, text: "every tuner is in use channel=KXYZ", times: 1},
		"no tuner for a recording": {lines: []line{coded(logline.LiveTV, warn, logline.CodeRefused, "every tuner is in use", "recording", "Evening News")}, kind: Refused, text: "every tuner is in use recording=Evening News", times: 1},
		"no room for a play":       {lines: []line{request(503, "3ms", logline.CodeRefused, WhyKey, "too many plays")}, kind: Refused, text: "too many plays", times: 1},
		"slow answers":             {lines: []line{times(6, request(200, "2.4s", slow))}, kind: SlowAnswers, text: "GET /api/shows/…/seasons took 2s or more", times: 6},
		"slow answers far apart":   {lines: []line{times(4, request(200, "2.4s", slow)), pass(slowWithin + time.Second), request(200, "2.4s", slow)}},
		"slow, a few times":        {lines: []line{times(4, request(200, "2.4s", slow))}},
		"quick answers":            {lines: []line{times(20, request(200, "400ms", ""))}},
		"a stalled connection":     {lines: []line{coded(logline.Playback, warn, logline.CodeStalled, "reset a stalled media connection", "session", "session-1")}, kind: Stalled, text: "reset a stalled media connection", times: 1},
		"a worker that left":       {lines: []line{coded(logline.Workers, info, logline.CodeWorkerLeft, "worker left", "worker", "attic", "reason", "it stopped answering")}, kind: WorkerLeft, text: "worker left worker=attic reason=it stopped answering", times: 1},
		"a worker sent away":       {lines: []line{log(logline.Workers, info, "worker left", "worker", "attic", "reason", "an admin removed it")}},
		"a job that moved":         {lines: []line{coded(logline.Playback, warn, logline.CodeWorkerLeft, "playback run's machine is gone", "session", "session-1", "machine", "attic")}, kind: WorkerLeft, text: "playback run's machine is gone machine=attic", times: 1},
		"lines lost":               {lines: []line{coded(logline.Everything, warn, logline.CodeLinesLost, LinesLost, "lines", 4)}, kind: LostLines, text: LinesLost + " lines=4", times: 1},
		"an ordinary warning":      {lines: []line{log(logline.Library, warn, "scan: could not read a file", "session", "session-1")}},
		"an app's player": {lines: []line{told(fault, "the player in the app reported an error", "error", "MEDIA_ERR_DECODE")}, kind: PlayerError,
			text: "the player in the app reported an error error=MEDIA_ERR_DECODE", times: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := start(t, nil)
			for _, l := range c.lines { // while it is off nothing is looked for
				l(e)
			}
			e.flush()
			e.on(logline.Everything)
			e.pass(time.Hour / 2)
			told := e.changes.Load()
			for _, l := range c.lines {
				l(e)
			}
			things := e.found()
			if c.kind == "" {
				if len(things) != 0 || e.changes.Load() != told {
					t.Fatalf("found %+v", things)
				}
				return
			}
			if len(things) != 1 || e.changes.Load() == told {
				t.Fatalf("found %+v", things)
			}
			f := things[0]
			ids := c.ids
			if ids == 0 {
				ids = int(c.times)
			}
			if hidden := logline.Marked(f.Text, func(string) string { return "?" }); f.Machine != "" && strings.Contains(hidden, f.Machine) {
				t.Errorf("a machine's name isn't marked in %q", hidden)
			}
			f.Text = logline.Marked(f.Text, nil)
			if f.Kind != c.kind || f.Text != c.text || f.Times != c.times || len(f.Lines) != ids || f.Title == "" || f.Severity == "" || f.First.After(f.Last) {
				t.Errorf("found %+v", f)
			}
			if got := e.all(Filter{Found: f.ID}); len(got) != ids {
				t.Errorf("its lines are %q", texts(got))
			}
		})
	}
}

// Things of one kind are told apart by what they are about, and listed
// errors first, then warnings, then marks, the newest first in each.
func TestFoundOrder(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on()
	play := e.in(logline.Playback)
	step := func(code, session string, args ...any) {
		play.Warn(code, append([]any{logline.CodeKey, code, "session", session}, args...)...)
		e.pass(time.Second)
	}
	step(logline.CodePartFailed, "session-1")
	if _, err := e.Mark(t.Context(), "first", e.admin); err != nil {
		t.Fatal(err)
	}
	step(logline.CodeStalled, "session-1")
	step(logline.CodePartFailed, "session-2")
	if _, err := e.Mark(t.Context(), "second", e.admin); err != nil {
		t.Fatal(err)
	}
	step(logline.CodeSlowStart, "session-2", "total_ms", 11_000)
	step(logline.CodePartFailed, "session-1")
	var got []string
	for _, f := range e.found() {
		got = append(got, string(f.Kind)+" "+f.Play+f.Text[:min(len(f.Text), 6)])
	}
	want := []string{"part-failed play-1part-f", "part-failed play-2part-f", "slow-start play-2took 1", "stalled play-1stalle", "mark second", "mark first"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	// Things found in the same instant are newest first too, by their lines:
	// they are saved together, in no order.
	channels := []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	for _, channel := range channels {
		e.in(logline.LiveTV).Warn("not opened", logline.CodeKey, logline.CodeRefused, "channel", channel)
	}
	var refused []string
	for _, f := range e.found() {
		if f.Kind == Refused {
			refused = append(refused, f.Channel)
		}
	}
	slices.Reverse(channels)
	if !slices.Equal(refused, channels) {
		t.Errorf("refused in one instant: %q, want %q", refused, channels)
	}
}

// A thing seen all the time keeps its first lines and its newest.
func TestFoundKeepsSomeLines(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on()
	for range linesKept + 100 {
		e.in(logline.Playback).Warn("playback segment not ready", logline.CodeKey, logline.CodePartFailed, "session", "session-1")
	}
	f := e.found()[0]
	if f.Times != linesKept+100 || len(f.Lines) != linesKept || f.Lines[0] != 1 || f.Lines[linesFirst-1] != linesFirst || f.Lines[linesFirst] != 101+linesFirst || f.Lines[linesKept-1] != linesKept+100 {
		t.Errorf("%d times, %d lines from %d to %d", f.Times, len(f.Lines), f.Lines[0], f.Lines[len(f.Lines)-1])
	}
	// However many things there are, a run finds so many.
	for i := range foundKept + 10 {
		e.in(logline.LiveTV).Warn("every tuner is in use", logline.CodeKey, logline.CodeRefused, "channel", strings.Repeat("x", i+1))
	}
	if n := len(e.found()); n != foundKept {
		t.Errorf("%d things found", n)
	}
	// There is still room for a moment somebody marks.
	if _, err := e.Mark(t.Context(), "here", e.admin); err != nil {
		t.Fatal(err)
	}
	if things := e.found(); len(things) != foundKept+1 || things[foundKept].Kind != Marked {
		t.Errorf("%d things found with a mark, the last %+v", len(things), things[len(things)-1])
	}
}

// Every code a rule reads is logged, each where it always was, and every code
// logged is one a rule reads. A line's words may change at any time; one that
// loses its code would be found no more, and fails here.
func TestRulesReadWhatIsLogged(t *testing.T) {
	t.Parallel()
	read := map[string]bool{ // what remember reads
		logline.CodeAnswerWhy: true, logline.CodeWaited: true,
	}
	for _, r := range rules {
		if r.code != "" {
			read[r.code] = true
		}
	}
	codes := map[string]string{}     // by their constants' names
	logged := map[string][]string{}  // the functions that log each, once for each time
	without := map[string][]string{} // those that log an error with none, and where
	linetest.Source(t, func(path string, at *token.FileSet, f *ast.File) {
		if path == "internal/serverlog/found.go" {
			return
		}
		for _, d := range f.Decls {
			if d, ok := d.(*ast.GenDecl); ok && path == "internal/logline/codes.go" {
				for _, s := range d.Specs {
					if v := s.(*ast.ValueSpec); v.Names[0].Name != "CodeKey" {
						codes[v.Names[0].Name], _ = strconv.Unquote(v.Values[0].(*ast.BasicLit).Value)
					}
				}
			}
			in, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			hasCode := func(n ast.Node) (has bool) {
				ast.Inspect(n, func(n ast.Node) bool {
					if s, ok := n.(*ast.SelectorExpr); ok && strings.HasPrefix(s.Sel.Name, "Code") && s.Sel.Name != "CodeKey" {
						if x, ok := s.X.(*ast.Ident); ok && x.Name == "logline" {
							has = true
						}
					}
					return true
				})
				return has
			}
			ast.Inspect(in, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok && isError(c) && !hasCode(c) {
					where := strings.TrimPrefix(path, "internal/") + " " + in.Name.Name
					without[where] = append(without[where], at.Position(c.Pos()).String())
				}
				if s, ok := n.(*ast.SelectorExpr); ok && hasCode(s) {
					logged[s.Sel.Name] = append(logged[s.Sel.Name], strings.TrimPrefix(path, "internal/")+" "+in.Name.Name)
				}
				return true
			})
		}
	})
	for name, code := range codes {
		if !read[code] {
			t.Errorf("no rule reads logline.%s", name)
		}
	}
	for name, where := range map[string][]string{
		"CodePartFailed": {
			"playback/vod.go launchLocked", "playback/vod.go refreshRun", "playback/vod.go refreshLocked", "playback/vod.go warnNotReady", "playback/package_sound.go indexSoundLocked",
			"playback/event.go wait", "playback/event.go wait", "playback/event.go resumeRun",
			"livetv/sessions.go fail", "livetv/sessions.go run", "livetv/sessions.go run",
		},
		"CodeAnswerFailed": {
			"api/request_log.go answerCode", "api/noted_errors.go serverFailed", "api/panics.go Panic", "api/playback.go serveVOD", "api/playback.go writeSubtitle",
			"api/trickplay.go serveIFrames", "api/ai_scene.go registerScene",
		},
		"CodeAnswerWhy":     {"api/api.go init"},
		"CodeAnswerSlow":    {"api/request_log.go answerCode"},
		"CodeServiceFailed": {"api/request_log.go answerCode", "api/noted_errors.go otherService", "images/images.go Handler", "livetv/guide/art/cache.go Handler"},
		"CodeRefused": {
			"api/noted_errors.go noRoom", "api/live_tv_sessions.go registerLiveTVSessions", "livetv/sessions.go fail", "livetv/dvr/recorder.go copy", "livetv/dvr/service.go plan",
		},
		"CodeFirstPicture": {"playlog/keeper.go activity"},
		"CodeWaited":       {"playlog/keeper.go activity"},
		"CodeTrouble":      {"playlog/keeper.go activity"},
		"CodeSlowStart":    {"playback/starttiming.go Log"},
		"CodeStalled":      {"api/stalled_media.go resetStalledMedia"},
		"CodeWorkerLeft":   {"workers/server.go dropLocked", "playback/machine.go moveLocked", "playback/vod.go launchLocked"},
		"CodeLinesLost":    {"serverlog/serverlog.go flush", "playlog/keeper.go write"},
	} {
		slices.Sort(where)
		slices.Sort(logged[name])
		if !slices.Equal(logged[name], where) {
			t.Errorf("logline.%s is logged in\n%q\nand was in\n%q\nIf a line is new or has moved, say so here; if one lost its code, give it back.", name, logged[name], where)
		}
		delete(codes, name)
	}
	for name := range codes {
		t.Errorf("logline.%s is logged in %q: say so here", name, logged[name])
	}

	// Of the packages whose errors the rules read, these are the ones they
	// don't: the request, the play or the channel says so itself, or none
	// went wrong.
	reads := map[string]bool{}
	for _, wheres := range logged {
		for _, where := range wheres {
			file, _, _ := strings.Cut(where, " ")
			reads[path.Dir(file)] = true
		}
	}
	for _, dir := range []string{"api", "playback", "livetv", "livetv/dvr", "livetv/guide/art", "images", "workers", "playlog", "serverlog"} {
		if !reads[dir] {
			t.Errorf("no rule reads what internal/%s logs", dir)
		}
	}
	for where, times := range map[string]int{
		"api/limits.go viewerMiddleware": 1, "api/playback.go startFilePlayback": 1, "api/csv.go csvDownload": 1,
		"api/server_log.go registerServerLog": 1, "api/settings.go registerSettings": 1,
		"workers/hello.go sayHello": 1, "workers/hello.go bind": 1, "workers/identity.go makeOwnKey": 1, "workers/server.go join": 1, "workers/server.go runLog": 1,
		"workers/requests.go saveHolds": 1, "workers/requests.go ask": 2, "workers/requests.go redeem": 1,
		"serverlog/serverlog.go keep": 1, "serverlog/mode.go finish": 1,
	} {
		if len(without[where]) != times {
			t.Errorf("%s logs %d errors with no code, not %d: %v", where, len(without[where]), times, without[where])
		}
		delete(without, where)
	}
	for where, at := range without {
		if file, _, _ := strings.Cut(where, " "); reads[path.Dir(file)] {
			t.Errorf("%s logs an error with no code (logline.CodeKey) that no rule finds: %v", where, at)
		}
	}
}

// isError reports whether a call logs an error, in any of the ways there are.
func isError(c *ast.CallExpr) bool {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch s.Sel.Name {
	case "Error":
		x, ok := s.X.(*ast.Ident)
		return len(c.Args) > 0 && (!ok || x.Name != "http")
	case "ErrorContext":
		return true
	case "Log", "LogAttrs":
		for _, a := range c.Args {
			at := false
			ast.Inspect(a, func(n ast.Node) bool {
				s, ok := n.(*ast.SelectorExpr)
				at = at || ok && s.Sel.Name == "LevelError"
				return true
			})
			if at {
				return true
			}
		}
	}
	return false
}
