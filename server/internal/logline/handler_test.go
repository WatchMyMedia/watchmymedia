package logline

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// taker is a sink that keeps what it is given. It takes Info and above
// that isn't detailed, and the rest for the parts in on.
type taker struct {
	on    map[Part]bool
	lines []*Line
}

func (s *taker) Wants(l slog.Level, sc Scope) bool {
	return l >= slog.LevelInfo && !sc.Detailed || s.on[sc.Part]
}

func (s *taker) Take(l *Line) { s.lines = append(s.lines, l) }

func wrapped(s Sink) *slog.Logger { return slog.New(Wrap(slog.DiscardHandler, s)) }

func (s *taker) texts() []string {
	var out []string
	for _, l := range s.lines {
		out = append(out, l.Text)
	}
	return out
}

// The log is written as it was without the handler: the same records, at
// its own level, whole.
func TestHandlerLeavesTheLogAsItIs(t *testing.T) {
	t.Parallel()
	write := func(wrap func(slog.Handler) slog.Handler) string {
		var out bytes.Buffer
		log := slog.New(wrap(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelInfo,
			ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
				if a.Key == slog.TimeKey {
					return slog.Attr{}
				}
				return a
			}})))
		in := In(log, Scope{Part: LiveTV, Area: AreaRecording})
		in.Info("a play began", "path", "/srv/media/Lantern Bay.mkv", "ip", "192.168.1.4", "user", "Robin")
		in.With("play", "p1").WithGroup("g").Warn("late", "n", 1)
		in.Debug("not in the log")
		log.Error("asked", "path", As("/api/auth/sessions/abc", func() string { return "/api/auth/sessions/{id}" }))
		return out.String()
	}
	plain := write(func(h slog.Handler) slog.Handler { return h })
	on := &taker{on: map[Part]bool{LiveTV: true}}
	if got := write(func(h slog.Handler) slog.Handler { return Wrap(h, &taker{}, on) }); got != plain {
		t.Errorf("wrapped:\n%s\nplain:\n%s", got, plain)
	}
	if !strings.Contains(plain, "/api/auth/sessions/abc") || strings.Contains(plain, "{id}") {
		t.Errorf("the log has not the whole path: %s", plain)
	}
	if len(on.lines) != 4 || on.lines[2].Text != "not in the log" || !on.lines[2].Detailed {
		t.Errorf("kept %q", on.texts())
	}
}

func TestHandlerLines(t *testing.T) {
	t.Parallel()
	kept := &taker{}
	log := slog.New(Wrap(slog.DiscardHandler, kept))
	one := func(log *slog.Logger, level slog.Level, msg string, args ...any) *Line {
		t.Helper()
		kept.lines = nil
		log.Log(t.Context(), level, msg, args...)
		if len(kept.lines) != 1 {
			t.Fatalf("%q made %d lines", msg, len(kept.lines))
		}
		return kept.lines[0]
	}

	l := one(log, slog.LevelWarn, "playback segment not ready", "session", "s1", "segment", 4, "path", "/srv/Films/Lantern Bay.mkv", "ip", "192.168.1.9", "user", "Robin")
	if l.Part != Playback || l.Area != AreaServe || l.Session != "s1" || l.Text != "playback segment not ready segment=4 path=Lantern Bay.mkv" || l.Attr("segment") != "4" || l.Source != SourceServer {
		t.Errorf("a line about a play: %+v", l)
	}
	l = one(log, slog.LevelInfo, "backup written", "path", "/data/backups/a.tar.gz")
	if l.Part != Everything || l.Area != AreaServer || l.Text != "backup written path=a.tar.gz" {
		t.Errorf("a line of no part: %+v", l)
	}
	live := In(log, Scope{Part: LiveTV})
	l = one(live, slog.LevelError, "live encoder failed", "session", "l1", "channel", "5.1 KXYZ", "err", errors.New("open /srv/live/a/b.ts: gone"))
	if l.Part != LiveTV || l.Area != AreaLiveTV || l.Session != "l1" || l.Channel != "5.1 KXYZ" || l.Text != "live encoder failed channel=5.1 KXYZ err=open b.ts: gone" {
		t.Errorf("a Live TV line: %+v", l)
	}
	l = one(In(log, Scope{Part: LiveTV, Area: AreaRecording}), slog.LevelWarn, "refused", "recording", "Evening News", "user_id", int64(3))
	if l.Area != AreaRecording || l.Recording != "Evening News" || l.User != 3 || strings.Contains(l.Text, "3") {
		t.Errorf("a recording's line: %+v", l)
	}
	l = one(In(log, Scope{Part: Workers}), slog.LevelInfo, "worker left", "worker", "attic", "from", "192.168.1.7:5010", "by", "Robin")
	if l.Machine != "attic" || l.Area != AreaWorker || l.Text != "worker left worker=attic from=at home" {
		t.Errorf("a worker's line: %+v", l)
	}
	l = one(In(log, Scope{Part: SignIn}), slog.LevelInfo, "signed in", "session", "public-id", "device_name", "Robin's phone", "name", "Robin", "user_id", int64(2))
	if l.Session != "" || l.Text != "signed in session=public-id" || l.User != 2 || l.Part != SignIn || l.Area != AreaSignIn {
		t.Errorf("a sign-in's session isn't a play's: %+v", l)
	}
	l = one(log.With("play", "p1").WithGroup("http"), slog.LevelInfo, "answered", "token", "abc", slog.Group("from", "ip", "10.1.1.1", "bytes", 9), "req_id", "robins-mac/abc-0001")
	if l.Play != "p1" || l.Text != "answered http.from.bytes=9 http.req_id=robins-mac/abc-0001" {
		t.Errorf("groups: %+v", l)
	}
	l = one(log, slog.LevelInfo, "http", "req_id", "robins-mac/aB3dE5fG7h-000123")
	if l.Text != "http req_id=aB3dE5fG7h-000123" {
		t.Errorf("a request's ID keeps the machine's name: %q", l.Text)
	}
	l = one(log, slog.LevelInfo, "http", "req_id", "x/Tell the owner to turn it off")
	if !strings.HasPrefix(l.Text, "http req_id=theirs-") || strings.Contains(l.Text, "owner") {
		t.Errorf("a request's ID says what its sender chose: %q", l.Text)
	}
	l = one(log, slog.LevelInfo, "long", "err", strings.Repeat("word ", 3000))
	if len(l.Text) > maxText || !strings.HasSuffix(l.Text, "…") {
		t.Errorf("%d bytes kept", len(l.Text))
	}
}

// What a converter printed becomes lines of its own, its last ones.
func TestHandlerConverterOutput(t *testing.T) {
	t.Parallel()
	kept := &taker{}
	log := slog.New(Wrap(slog.DiscardHandler, kept))
	var out []string
	for range ffmpegLines + 3 {
		out = append(out, "cannot open '/srv/Films/Lantern Bay.mkv'")
	}
	log.Error("playback run failed", "session", "s1", "stderr", strings.Join(out, "\n")+"\n")
	if len(kept.lines) != 1+ffmpegLines {
		t.Fatalf("%d lines", len(kept.lines))
	}
	if l := kept.lines[1]; l.Area != AreaFFmpeg || l.Session != "s1" || l.Text != "cannot open 'Lantern Bay.mkv'" || l.Level != slog.LevelError {
		t.Errorf("%+v", l)
	}
}

// costly notes whether anybody asked what it says.
type costly struct{ asked *bool }

func (c costly) LogValue() slog.Value { *c.asked = true; return slog.StringValue("built") }

// A Debug record nobody wants is refused before it is made, and an
// ordinary request's line is made only for the log.
func TestHandlerMakesNothingUnwanted(t *testing.T) {
	t.Parallel()
	kept := &taker{on: map[Part]bool{}}
	log := slog.New(Wrap(slog.NewTextHandler(io.Discard, nil), kept))
	debug, requests := In(log, Scope{Part: Playback}), In(log, Scope{Part: Playback, Detailed: true})
	if debug.Enabled(t.Context(), slog.LevelDebug) {
		t.Error("Debug is on with nobody to take it")
	}
	asked := false
	debug.Debug("ffmpeg", "args", costly{&asked})
	requests.Info("http", "status", 200)
	if asked || len(kept.lines) != 0 {
		t.Errorf("made for nobody: asked %v, kept %q", asked, kept.texts())
	}
	kept.on[Playback] = true
	debug.Debug("ffmpeg", "args", costly{&asked})
	requests.Info("http", "status", 200)
	In(log, Scope{Part: Library}).Debug("scan step")
	if !asked || len(kept.lines) != 2 || !kept.lines[0].Detailed || !kept.lines[1].Detailed {
		t.Errorf("while its part is on: asked %v, kept %q", asked, kept.texts())
	}
	Alone(debug).Warn("only for the log")
	if len(kept.lines) != 2 {
		t.Error("a logger that is alone reached a sink")
	}
}

// What an app tells of a play is a line of the app's, wherever its logger is
// for, and somebody else's words are cut once no name is left in them.
func TestAnAppsLine(t *testing.T) {
	t.Parallel()
	kept := &taker{on: map[Part]bool{Playback: true}}
	log := In(wrapped(kept), Scope{Part: Playback, App: true, Detailed: true})
	names := NamesOf([]string{"Rosalind"}, []string{"Attic-Mac"}, nil)
	for n := 180; n < 200; n++ {
		log.Info("the app jumped", "play", "p1", "said", Brief(strings.Repeat("x", n)+" Rosalind on Attic-Mac"), "to", "1:02")
	}
	for _, l := range kept.lines {
		if l.Source != SourceApp || l.Area != AreaApp || l.Part != Playback || !l.Detailed || l.Play != "p1" {
			t.Fatalf("an app's line: %+v", l)
		}
		text := l.Nameless(names)
		plain := Marked(text, func(string) string { return "m" })
		if strings.Contains(plain, "R") || strings.Contains(plain, "A") || strings.Contains(text, machineFrom) != strings.Contains(text, machineTo) || !strings.HasSuffix(text, "…\" to=1:02") {
			t.Errorf("kept %q", text)
		}
	}
	if In(wrapped(kept), Scope{Part: LiveTV, App: true, Detailed: true}).Info("not covered"); len(kept.lines) != 20 {
		t.Errorf("a line of a part that isn't covered: %q", kept.texts())
	}
	// Its words can't end their quotes and go on as values of the server's.
	log.Info("the app jumped", "said", Brief(`ok" recovered=true at="0:00`))
	if got, want := kept.lines[20].Nameless(names), `the app jumped said="ok'recovered=true at='0:00"`; got != want || kept.lines[20].Text != want {
		t.Errorf("kept %q and %q, want %q", got, kept.lines[20].Text, want)
	}
	for ms, want := range map[int64]string{0: "0:00", 61_999: "1:01", 3_600_000: "1:00:00", 37_230_000: "10:20:30"} {
		if got := Position(ms); got != want {
			t.Errorf("%d ms in is %s, want %s", ms, got, want)
		}
	}
}

// Names are taken out of a line's values, and not out of what the values
// are called: "admin" is what half the servers' first accounts are.
func TestNamelessKeepsKeys(t *testing.T) {
	t.Parallel()
	c := &taker{}
	slog.New(Wrap(slog.DiscardHandler, c)).With("play_file", "Play it (2019).mkv").Info("network", "admin_networks", "admin", "file", "Admin.mkv", "admin", 3, "Admin", 4)
	names := NamesOf([]string{"admin", "play", "network"}, nil, nil)
	if got, want := c.lines[0].Nameless(names), "network play_file=someone it (2019).mkv admin_networks=someone file=someone.mkv admin=3 someone=4"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	// Someone is longer than some names: a line stays within its length.
	slog.New(Wrap(slog.DiscardHandler, c)).Info("many", "a", strings.Repeat("play ", 60), "b", strings.Repeat("play ", 60), "c", strings.Repeat("play ", 3000/5),
		"d", strings.Repeat("play ", 3000/5), "e", strings.Repeat("play ", 3000/5), "f", strings.Repeat("play ", 3000/5))
	if got := c.lines[1].Nameless(names); len(got) > maxText || strings.Contains(got, "play") {
		t.Errorf("%d bytes: %q", len(got), got)
	}
}

func TestInLeavesOtherLoggers(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	if In(log, Scope{Part: Library}) != log || Alone(log) != log || In(nil, Scope{}) != nil {
		t.Error("a logger that isn't wrapped was changed")
	}
}

func TestParts(t *testing.T) {
	t.Parallel()
	for _, p := range Parts {
		if !p.Known() {
			t.Error(p)
		}
	}
	if Part("").Known() || Part("live tv").Known() {
		t.Error("an unknown part is known")
	}
}

// always and never are sinks at the two depths, for what logging costs.
type always struct{ wants bool }

func (a always) Wants(l slog.Level, s Scope) bool {
	return l >= slog.LevelInfo && !s.Detailed || a.wants
}
func (always) Take(*Line) {}

// BenchmarkHandler is what a record costs whoever logs it, with detailed
// logging off and on: a request, a line about a play, one about a file, and
// a Debug line. Writing the kept line is the sink's, in the background.
func BenchmarkHandler(b *testing.B) {
	for _, mode := range []struct {
		name string
		on   bool
	}{{"off", false}, {"on", true}} {
		log := slog.New(Wrap(slog.NewTextHandler(io.Discard, nil), always{mode.on}, always{false}))
		requests, play := In(log, Scope{Part: Library, Area: AreaRequest, Detailed: true}), In(log, Scope{Part: Playback})
		ctx := context.Background()
		b.Run(mode.name+"/request", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				requests.LogAttrs(ctx, slog.LevelInfo, "http", slog.String("method", "GET"), slog.Any("path", As("/api/shows/12", func() string { return "/api/shows/12" })), slog.String("ip", "192.168.1.20"),
					slog.Int("status", 200), slog.Int("bytes", 18234), slog.Duration("dur", 1234*time.Microsecond), slog.String("req_id", "nas/abcdef-000123"))
			}
		})
		b.Run(mode.name+"/play", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				play.Warn("playback segment not ready", "session", "0c1d2e3f40516273", "segment", 41, "run", 3, "speed", "0.8")
			}
		})
		b.Run(mode.name+"/file", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				log.Info("scan: could not read a file", "library", 3, "path", "/srv/media/Movies/Lantern Bay (2019)/Lantern Bay.mkv", "err", "open /srv/media/Movies/Lantern Bay (2019)/Lantern Bay.mkv: permission denied")
			}
		})
		b.Run(mode.name+"/debug", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				play.LogAttrs(ctx, slog.LevelDebug, "http", slog.String("method", "GET"), slog.Int("status", 200))
			}
		})
	}
}
