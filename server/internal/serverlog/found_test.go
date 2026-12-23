package serverlog

import (
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/logline"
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
	request := func(status int, dur string, args ...any) line {
		return func(e *env) {
			l := e.request(logline.Library)
			if status >= 400 || dur == "2.4s" {
				l = e.in(logline.Library)
			}
			l.Info("http", append([]any{"method", "GET", "path", logline.As("/api/shows/12/seasons", func() string { return "/api/shows/12/seasons" }), "status", status, "dur", dur, "req_id", "box/r-1"}, args...)...)
		}
	}
	waited := func(ms string) line {
		return func(e *env) {
			e.Take(&logline.Line{At: e.clock(), Level: slog.LevelWarn, Part: logline.Playback, Area: logline.AreaPlay, Source: logline.SourceServer,
				Play: "p1", Text: "waited", Data: `{"positionMs":0,"waitedMs":` + ms + `}`})
		}
	}
	started := func(e *env) {
		e.Take(&logline.Line{At: e.clock(), Part: logline.Playback, Source: logline.SourceServer, Play: "p1", Text: "play started at 0:00"})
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
		"a run that failed":           {lines: []line{log(logline.Playback, fault, "playback run failed", "session", "session-1", "err", "exit status 1")}, kind: PartFailed, text: "playback run failed err=exit status 1", times: 1},
		"a segment that never came":   {lines: []line{times(3, log(logline.Playback, warn, "playback segment not ready", "session", "session-1", "segment", 4))}, kind: PartFailed, text: "playback segment not ready segment=4", times: 3},
		"a channel whose encoder":     {lines: []line{log(logline.LiveTV, fault, "live encoder failed", "session", "l1", "channel", "KXYZ"), log(logline.LiveTV, warn, "live session failed", "session", "l1", "channel", "KXYZ", "reason", "encoder_failed")}, kind: PartFailed, text: "live encoder failed channel=KXYZ", times: 1},
		"a channel that stalled":      {lines: []line{log(logline.LiveTV, warn, "live session failed", "session", "l1", "channel", "KXYZ", "reason", "stream_stalled")}, kind: PartFailed, text: "live session failed channel=KXYZ reason=stream_stalled", times: 1},
		"a channel nobody may watch":  {lines: []line{log(logline.LiveTV, warn, "live session failed", "session", "l1", "channel", "KXYZ", "reason", "access_revoked")}},
		"a part answered 500":         {lines: []line{log(logline.Library, fault, "request failed", "req_id", "box/r-1", "err", "disk"), request(500, "3ms", "session", "session-1")}, kind: PartFailed, text: "http method=GET path=/api/shows/12/seasons status=500 dur=3ms req_id=r-1", times: 1, ids: 2},
		"a part that isn't there":     {lines: []line{request(404, "3ms", "session", "session-1")}},
		"an answer of 500":            {lines: []line{log(logline.Library, fault, "request failed", "req_id", "box/r-1", "err", "disk"), request(500, "3ms")}, kind: ServerError, text: "http method=GET path=/api/shows/12/seasons status=500 dur=3ms req_id=r-1", times: 1, ids: 2},
		"an answer of 404":            {lines: []line{request(404, "3ms")}},
		"a panic":                     {lines: []line{log(logline.Everything, fault, "request panicked", "path", "/api/shows/1", "panic", "nil map")}, kind: ServerError, text: "request panicked path=1 panic=nil map", times: 1},
		"a long wait":                 {lines: []line{started, pass(time.Minute), waited("5200")}, kind: Waited, text: "waited", times: 1},
		"a long wait, not from start": {lines: []line{waited("5200")}, kind: Waited, text: "waited", times: 1},
		"a short wait":                {lines: []line{started, pass(time.Minute), waited("4900")}},
		"the wait a play starts with": {lines: []line{started, pass(8 * time.Second), waited("8000")}},
		"a long one":                  {lines: []line{started, pass(11 * time.Second), waited("11000")}, kind: SlowStart, text: "took 11.0 s to start", times: 1},
		"a slow start":                {lines: []line{log(logline.Playback, warn, "slow playback start", "session", "session-1", "total_ms", 12_340)}, kind: SlowStart, text: "took 12.3 s to start", times: 1},
		"a start not so slow":         {lines: []line{log(logline.Playback, warn, "slow playback start", "session", "session-1", "total_ms", 9_000)}},
		"no tuner":                    {lines: []line{log(logline.LiveTV, warn, EveryTunerBusy, "channel", "KXYZ")}, kind: Refused, text: EveryTunerBusy + " channel=KXYZ", times: 1},
		"no tuner for a recording":    {lines: []line{log(logline.LiveTV, warn, EveryTunerBusy, "recording", "Evening News")}, kind: Refused, text: EveryTunerBusy + " recording=Evening News", times: 1},
		"slow answers":                {lines: []line{times(6, request(200, "2.4s"))}, kind: SlowAnswers, text: "GET /api/shows/…/seasons took 2s or more", times: 6},
		"slow answers far apart":      {lines: []line{times(4, request(200, "2.4s")), pass(slowWithin + time.Second), request(200, "2.4s")}},
		"slow, a few times":           {lines: []line{times(4, request(200, "2.4s"))}},
		"quick answers":               {lines: []line{times(20, request(200, "400ms"))}},
		"a stalled connection":        {lines: []line{log(logline.Playback, warn, "reset a stalled media connection", "session", "session-1")}, kind: Stalled, text: "reset a stalled media connection", times: 1},
		"a worker that left":          {lines: []line{log(logline.Workers, info, "worker left", "worker", "attic", "reason", "it stopped answering")}, kind: WorkerLeft, text: "worker left worker=attic reason=it stopped answering", times: 1},
		"a worker sent away":          {lines: []line{log(logline.Workers, info, "worker left", "worker", "attic", "reason", "an admin removed it")}},
		"a job that moved":            {lines: []line{log(logline.Playback, warn, "playback run's machine is gone; the play goes on elsewhere", "session", "session-1", "machine", "attic")}, kind: WorkerLeft, text: "playback run's machine is gone; the play goes on elsewhere machine=attic", times: 1},
		"lines lost":                  {lines: []line{log(logline.Everything, warn, LinesLost, "lines", 4)}, kind: LostLines, text: LinesLost + " lines=4", times: 1},
		"an ordinary warning":         {lines: []line{log(logline.Library, warn, "scan: could not read a file", "session", "session-1")}},
		// No app sends its player's errors yet; a line of one is found when
		// one does.
		"an app's player": {lines: []line{func(e *env) {
			e.Take(&logline.Line{At: e.clock(), Level: slog.LevelError, Part: logline.Playback, Area: logline.AreaApp, Source: logline.SourceApp, Play: "p1", Text: "MEDIA_ERR_DECODE"})
		}}, kind: PlayerError, text: "MEDIA_ERR_DECODE", times: 1},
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
	step := func(msg string, args ...any) { play.Warn(msg, args...); e.pass(time.Second) }
	step("playback segment not ready", "session", "session-1")
	if _, err := e.Mark(t.Context(), "first", e.admin); err != nil {
		t.Fatal(err)
	}
	step("reset a stalled media connection", "session", "session-1")
	step("playback segment not ready", "session", "session-2")
	if _, err := e.Mark(t.Context(), "second", e.admin); err != nil {
		t.Fatal(err)
	}
	step("slow playback start", "session", "session-2", "total_ms", 11_000)
	step("playback segment not ready", "session", "session-1")
	var got []string
	for _, f := range e.found() {
		got = append(got, string(f.Kind)+" "+f.Play+f.Text[:min(len(f.Text), 6)])
	}
	want := []string{"part-failed play-1playba", "part-failed play-2playba", "slow-start play-2took 1", "stalled play-1reset ", "mark second", "mark first"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

// A thing seen all the time keeps its first lines and its newest.
func TestFoundKeepsSomeLines(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on()
	for range linesKept + 100 {
		e.in(logline.Playback).Warn("playback segment not ready", "session", "session-1")
	}
	f := e.found()[0]
	if f.Times != linesKept+100 || len(f.Lines) != linesKept || f.Lines[0] != 1 || f.Lines[linesFirst-1] != linesFirst || f.Lines[linesFirst] != 101+linesFirst || f.Lines[linesKept-1] != linesKept+100 {
		t.Errorf("%d times, %d lines from %d to %d", f.Times, len(f.Lines), f.Lines[0], f.Lines[len(f.Lines)-1])
	}
	// However many things there are, a run finds so many.
	for i := range foundKept + 10 {
		e.in(logline.LiveTV).Warn(EveryTunerBusy, "channel", strings.Repeat("x", i+1))
	}
	if n := len(e.found()); n != foundKept {
		t.Errorf("%d things found", n)
	}
}

// The rules read what the server says: a message changed where it is
// logged has to change here too.
func TestRulesReadWhatIsLogged(t *testing.T) {
	t.Parallel()
	says := map[string]bool{"request panicked": true} // logged once panics are
	for _, r := range rules {
		for _, m := range r.says {
			says[m] = says[m] || m == EveryTunerBusy || m == LinesLost // said by their name
		}
	}
	for _, m := range []string{"request failed", "the server is stopping", "it joined again", "an admin removed it", "its key was revoked", "play started at "} {
		says[m] = false
	}
	root := os.DirFS("../..")
	if err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(path, "internal/serverlog/") {
			return err
		}
		b, err := fs.ReadFile(root, path)
		if err != nil {
			return err
		}
		for m, found := range says {
			if !found && strings.Contains(string(b), `"`+m) {
				says[m] = true
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for m, found := range says {
		if !found {
			t.Errorf("nothing logs %q", m)
		}
	}
}
