package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// playEnv is a server that keeps its log, with a play of a movie on it.
type playEnv struct {
	*logEnv
	admin *http.Client
	file  db.MediaFile
	play  string
}

func newPlayEnv(t testing.TB, more ...func(*Deps)) *playEnv {
	t.Helper()
	e := &playEnv{logEnv: newLogServer(t, more...)}
	e.admin = e.client
	ctx := t.Context()
	f, err := e.q.GetMediaFileByPath(ctx, "/m/Heat (1995).mkv")
	if err != nil {
		t.Fatal(err)
	}
	movie, err := e.q.UpsertMovie(ctx, db.UpsertMovieParams{LibraryID: f.LibraryID, TmdbID: 949, Title: "Heat", Genres: "[]"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.q.SetMediaFileMatch(ctx, db.SetMediaFileMatchParams{MatchStatus: "matched", MovieID: &movie.ID, ID: f.ID}); err != nil {
		t.Fatal(err)
	}
	e.file = f
	e.play = e.begin(1, "admin")
	return e
}

// begin is a play of somebody's, as their app was given it.
func (e *playEnv) begin(user int64, name string) string {
	e.t.Helper()
	id, err := e.acts.Begin(e.t.Context(), activity.Start{UserID: user, UserName: name, RecordHistory: true,
		Device: activity.DeviceFrom("tv-1", "Rosalind's bedroom TV", "WatchMyMedia for Android TV", "Android", "3.4.0", ""), IP: netip.MustParseAddr("127.0.0.1"),
		FileID: e.file.ID, Item: activity.Item{Type: "movie", Title: "Heat"}, DurationMs: 7_200_000, Stream: activity.Stream{Mode: "direct"}})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// reportBody is a report of the play at 1:11, with fields added to it.
func (e *playEnv) reportBody(fields string) string {
	return fmt.Sprintf(`{"positionMs":71000,"durationMs":7200000,"playId":%q,"state":"playing"%s}`, e.play, fields)
}

func (e *playEnv) url() string { return fmt.Sprintf("%s/api/files/%d/progress", e.URL, e.file.ID) }

// report sends one, and fails the test unless the server saved it.
func (e *playEnv) report(fields string) Progress {
	e.t.Helper()
	var p Progress
	if r := doJSON(e.t, e.client, "PUT", e.url(), e.reportBody(fields), &p); r.StatusCode != 200 || p.PositionMs != 71_000 {
		e.t.Fatalf("a report with %s: %d %s", fields, r.StatusCode, r.Body)
	}
	return p
}

// said are the lines apps sent, oldest first.
func (e *playEnv) said() []LogLine {
	e.t.Helper()
	got := slices.DeleteFunc(e.lines("?limit=500"), func(l LogLine) bool { return l.Source != "app" })
	slices.Reverse(got)
	return got
}

func (e *playEnv) texts() []string {
	e.t.Helper()
	texts := []string{}
	for _, l := range e.said() {
		texts = append(texts, l.Text)
	}
	return texts
}

func (e *playEnv) sending() int {
	e.t.Helper()
	var s LogState
	e.do(200, "GET", "/state", "", &s)
	return s.Detailed.AppsSending
}

// anError is one that playback stopped on.
const anError = `{"kind":"error","code":"bufferAppendError","message":"it broke","recovered":false}`

// An app is asked for its player's events while detailed logging covers its
// play, and only then are they kept.
func TestAppsAreAskedWhileDetailedLoggingCoversThem(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t)
	for _, c := range []struct {
		parts []string
		asked bool
	}{{nil, false}, {[]string{"library", "live-tv"}, false}, {[]string{"playback"}, true}, {[]string{"everything"}, true}, {[]string{"sign-in"}, false}} {
		if c.parts != nil {
			e.turnOn(c.parts...)
		}
		before := len(e.said())
		for _, fields := range []string{"", `,"events":[]`, `,"events":[` + anError + `]`} {
			r := doJSON(t, e.client, "PUT", e.url(), e.reportBody(fields), nil)
			if has := strings.Contains(string(r.Body), `"wants":["events"]`); r.StatusCode != 200 || has != c.asked || !c.asked && strings.Contains(string(r.Body), "wants") {
				t.Errorf("covering %q, a report with %q is answered %d %s", c.parts, fields, r.StatusCode, r.Body)
			}
		}
		if n := len(e.said()) - before; n == 1 != c.asked || n > 1 {
			t.Errorf("covering %q keeps %d events of one", c.parts, n)
		}
	}
	e.turnOn("playback")
	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, nil)
	before := len(e.said())
	if p := e.report(`,"events":[` + anError + `]`); p.Wants != nil || len(e.said()) != before {
		t.Errorf("once it is off: %+v, %q", p, e.texts())
	}
}

// Each kind of event is a line of its play's, at the time it happened.
func TestPlayerEventsAreLinesOfTheirPlay(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t)
	e.turnOn("playback")
	for _, c := range []struct{ event, want string }{
		{`{"kind":"started","tookMs":3140}`, "the app showed the first picture took=3.1s"},
		{`{"kind":"waited","tookMs":7210,"positionMs":11500}`, "the picture stood still in the app for=7.2s at=0:11"},
		{`{"kind":"waited","tookMs":520,"positionMs":3723000,"afterJump":true}`, "the picture stood still in the app for=500ms at=1:02:03 after_jump=true"},
		{`{"kind":"jumped","positionMs":11000,"toMs":2520000}`, "the app jumped from=0:11 to=42:00"},
		{`{"kind":"jumped"}`, "the app went back to live"},
		{`{"kind":"quality","from":"1080p","to":"720p","why":"the connection slowed"}`, `the app changed quality from="1080p" to="720p" why="the connection slowed"`},
		{`{"kind":"quality","to":"720p"}`, `the app changed quality to="720p"`},
		{`{"kind":"error","code":"PLAYER_ERROR_CONNECTION_FAILED","positionMs":11000,"recovered":false}`, `the player in the app reported an error at=0:11 recovered=false error="PLAYER_ERROR_CONNECTION_FAILED"`},
		{`{"kind":"error","code":"fragLoadError","message":"HTTP Error 503","recovered":true}`, `the player in the app reported an error recovered=true error="fragLoadError" said="HTTP Error 503"`},
		{`{"kind":"error","code":"fragLoadError","positionMs":11000}`, `the player in the app reported an error at=0:11 error="fragLoadError"`},
		// Its words can't pass for the server's.
		{`{"kind":"error","message":"ok\" recovered=true at=0:00 play=1","recovered":false}`, `the player in the app reported an error recovered=false said="ok' recovered=true at=0:00 play=1"`},
		{`{"kind":"track","track":"sound","to":"English · EAC3 5.1"}`, `the app changed the sound to="English · EAC3 5.1"`},
		{`{"kind":"track","track":"subtitles","to":"off"}`, `the app changed the subtitles to="off"`},
		{`{"kind":"waited","tookMs":9000,"agoMs":4000}`, "the picture stood still in the app for=9s"},
	} {
		before := len(e.said())
		e.report(`,"events":[` + c.event + `]`)
		got := e.said()[before:]
		level, at := "info", e.clock()
		switch { // an error is one only when playback stopped on it
		case strings.Contains(c.event, `"recovered":false`):
			level = "error"
		case strings.Contains(c.event, `"error"`):
			level = "warning"
		}
		if strings.Contains(c.event, "agoMs") {
			at = at.Add(-4 * time.Second)
		}
		if len(got) != 1 || got[0].Text != c.want || got[0].Level != level || !got[0].At.Equal(at) {
			t.Fatalf("%s\nis kept as %+v\nwant %s", c.event, got, c.want)
		}
		if l := got[0]; l.Part != "playback" || l.Area != "app" || l.Source != "app" || !l.Detailed || l.Play != e.play || l.Session != "" || l.Data != nil ||
			l.Person != "admin" || l.Device != "WatchMyMedia for Android TV" || l.Viewing == nil || l.Viewing.Title != "Heat" {
			t.Errorf("%s: %+v", c.event, l)
		}
	}
	// A clock far out of step puts no line in another week, or in what is to come.
	e.report(`,"events":[{"kind":"started","tookMs":1,"agoMs":9000000000000000000}]`)
	if l := e.said()[len(e.said())-1]; !l.At.Equal(e.clock().Add(-longestAgo)) {
		t.Errorf("long ago is %v", l.At)
	}
	e.report(`,"events":[{"kind":"waited","tookMs":9000000000000000000}]`)
	if got := e.texts(); got[len(got)-1] != "the picture stood still in the app for=24h0m0s" {
		t.Errorf("for ever is %q", got[len(got)-1])
	}
}

// What a player says is cleaned as anything else that is logged, and then cut
// short: nothing that was to be left out is missed for being cut in two.
func TestPlayersWordsAreCleanedAndCut(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t)
	member, u := securityTestUser(t, e.testEnv, "Rosalind")
	e.client, e.play = member, e.begin(u.ID, u.Name)
	send := func(code, message string) {
		t.Helper()
		b, err := json.Marshal([]PlayerEvent{{Kind: "error", Code: code, Message: message}, {Kind: "track", Track: "subtitles", To: message}, {Kind: "quality", To: message, From: message, Why: message}})
		if err != nil {
			t.Fatal(err)
		}
		e.report(`,"events":` + string(b))
	}
	e.asAdmin(func() { e.turnOn("playback") })
	bad := []string{"Rosalind", "rosalind", "192.168.7.31", "203.0.113.77", "abcdef0123", "/srv/", "films.example", "bedroom"}
	send("X", `Failed to load https://films.example:27587/api/files/7/hls/seg-4.m4s?token=abcdef0123 from 192.168.7.31, 203.0.113.77 for Rosalind: /srv/films/Rosalind/Heat.mkv, Authorization: Bearer abcdef0123`)
	send("Rosalind's code at 192.168.7.31", "no")
	// Names and addresses across the cut, after which nothing is kept.
	for n := 150; n < 205; n++ {
		send("Y", strings.Repeat("a ", n/2)+strings.Repeat("b", n%2)+" Rosalind 203.0.113.77 token=abcdef0123 "+strings.Repeat("é ", 300))
		e.pass(30 * time.Second)
	}
	var got []LogLine
	e.asAdmin(func() { got = e.said() })
	if len(got) != 57*3 {
		t.Fatalf("kept %d lines", len(got))
	}
	if want := `the player in the app reported an error error="X" said="Failed to load seg-4.m4s from at home, away for someone: Heat.mkv, Authorization: Bearer …"`; got[0].Text != want {
		t.Errorf("kept %q\nwant %q", got[0].Text, want)
	}
	if want := `the player in the app reported an error error="someone's code at at home" said="no"`; got[3].Text != want {
		t.Errorf("kept %q\nwant %q", got[3].Text, want)
	}
	for _, l := range got {
		for _, b := range bad {
			if strings.Contains(l.Text, b) {
				t.Errorf("a line has %q: %s", b, l.Text)
			}
		}
		// What is left of a name or an address that was cut would be of no use
		// to a check for the whole of it.
		if i := strings.LastIndex(l.Text, "…"); i > 0 && (strings.HasSuffix(l.Text[:i], " R") || strings.HasSuffix(l.Text[:i], " Rosa") || strings.HasSuffix(l.Text[:i], " 2") || strings.HasSuffix(l.Text[:i], "203")) {
			t.Errorf("a line ends in part of one: %s", l.Text)
		}
	}
	longest := got[9].Text // an error's, whose one long value is its words
	if _, said, _ := strings.Cut(longest, `said="`); utf8.RuneCountInString(said) != 201 || !strings.HasSuffix(said, `…"`) {
		t.Errorf("its words are %d characters: %s", utf8.RuneCountInString(said), said)
	}
	// The log's key reads the same without a person beside it.
	e.asAdmin(func() {
		key := e.key()
		r := e.follow(key, "?part=playback")
		for {
			line := r.next()
			for _, b := range append(bad, `"person"`, `"viewing"`) {
				if strings.Contains(line, b) {
					t.Errorf("the key reads %q in %s", b, line)
				}
			}
			if strings.Contains(line, "changed quality") && strings.Contains(line, fmt.Sprintf(`"id":%d,`, got[len(got)-1].ID)) {
				return
			}
		}
	})
}

// asAdmin does fn with the admin's sign-in.
func (e *playEnv) asAdmin(fn func()) {
	e.t.Helper()
	was := e.client
	e.client = e.admin
	fn()
	e.client = was
}

// A report is read for 20 events, and one that is none is left out alone:
// where the play is was saved whatever came with it.
func TestReportsOutliveTheirEvents(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t)
	e.turnOn("playback")
	many := make([]string, 25)
	for i := range many {
		many[i] = fmt.Sprintf(`{"kind":"jumped","positionMs":0,"toMs":%d}`, i*1000)
	}
	if p := e.report(`,"events":[` + strings.Join(many, ",") + `]`); !slices.Equal(p.Wants, []string{"events"}) {
		t.Errorf("answered %+v", p)
	}
	got := e.texts()
	if len(got) != 20 || got[0] != "the app jumped from=0:00 to=0:00" || got[19] != "the app jumped from=0:00 to=0:19" {
		t.Fatalf("of 25 events %d are kept: %q", len(got), got)
	}
	before := len(got)
	for _, events := range []string{`null`, `"no"`, `7`, `{}`, `{"kind":"jumped"}`, `[[]]`, `[null]`, `["x",7,true]`, `[{}]`, `[{"kind":"crashed","message":"x"}]`,
		`[{"kind":"started"}]`, `[{"kind":"started","tookMs":-5}]`, `[{"kind":"started","tookMs":"soon"}]`, `[{"kind":"waited","positionMs":5}]`, `[{"kind":"waited","tookMs":900,"positionMs":-1}]`,
		`[{"kind":"jumped","positionMs":5}]`, `[{"kind":"jumped","toMs":5}]`, `[{"kind":"quality","from":"1080p"}]`, `[{"kind":"error"}]`, `[{"kind":"error","code":5}]`,
		`[{"kind":"track","to":"English"}]`, `[{"kind":"track","track":"camera","to":"2"}]`, `[{"kind":"track","track":"sound"}]`, `[{"kind":"error","code":"x","agoMs":-1}]`} {
		e.report(`,"events":` + events)
		if got := e.texts()[before:]; len(got) != 0 {
			t.Errorf("%s is kept as %q", events, got)
		}
	}
	// The others with a bad one are kept, and what an app adds later is no matter.
	e.report(`,"events":[{"kind":"crashed"},{"kind":"error","code":"x","new":{"a":1}},7,{"kind":"jumped"}]`)
	if got := e.texts()[before:]; !slices.Equal(got, []string{`the player in the app reported an error error="x"`, "the app went back to live"}) {
		t.Errorf("beside bad ones: %q", got)
	}
	// Anything else that is wrong with a report is refused as it always was.
	for _, body := range []string{`{"positionMs":"x"}`, `{"positionMs":1,"playId":"no"}`, `{"positionMs":1,"other":1}`, `{"events":[]}`} {
		if r := doJSON(t, e.client, "PUT", e.url(), body, nil); r.StatusCode != 422 {
			t.Errorf("%s: %d %s", body, r.StatusCode, r.Body)
		}
	}
}

// An error an app's player stopped on is found, and nothing else it tells is.
func TestAnAppsErrorIsFound(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t, quiet)
	e.turnOn("everything")
	found := func() []LogFound {
		t.Helper()
		e.said()
		var f LogFoundList
		e.do(200, "GET", "/found", "", &f)
		return f.Found
	}
	e.report(`,"events":[{"kind":"started","tookMs":60000},{"kind":"waited","tookMs":60000,"positionMs":5},{"kind":"waited","tookMs":60000},{"kind":"jumped","positionMs":1,"toMs":5},{"kind":"quality","to":"360p"},{"kind":"track","track":"sound","to":"English"},
		{"kind":"error","code":"bufferFullError"},{"kind":"error","code":"fragLoadError","recovered":true}]`)
	if got := found(); len(got) != 0 {
		t.Fatalf("found %+v", got)
	}
	e.report(`,"events":[` + anError + `,{"kind":"error","code":"later","recovered":false}]`)
	got := found()
	if len(got) != 1 || got[0].Kind != "player-error" || got[0].Severity != "error" || got[0].Times != 2 || got[0].Lines != 2 || got[0].Play != e.play || got[0].Viewing == nil ||
		got[0].Text != `the player in the app reported an error recovered=false error="later"` {
		t.Errorf("found %+v", got)
	}
}

// How many apps send counts each sign-in whose reports have events lately,
// with some or none, and pages are told when it changes.
func TestAppsSending(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t)
	member, u := securityTestUser(t, e.testEnv, "Rosalind")
	theirs := e.begin(u.ID, u.Name)
	told, stop := e.bus.Subscribe()
	defer stop()
	news := func() (n int) {
		for {
			select {
			case ev := <-told:
				if ev.Type == LogChangedEvent {
					n++
				}
			default:
				return n
			}
		}
	}
	e.report(`,"events":[]`)
	e.turnOn("playback")
	news()
	e.report("")
	if e.report(`,"events":null`); e.sending() != 0 || news() != 0 {
		t.Errorf("%d send before one was asked", e.sending())
	}
	if e.report(`,"events":[]`); e.sending() != 1 || news() != 1 {
		t.Errorf("%d send once one does", e.sending())
	}
	if e.report(`,"events":[]`); e.sending() != 1 || news() != 0 {
		t.Errorf("%d send when it does again", e.sending())
	}
	e.pass(time.Minute)
	if r := doJSON(t, member, "PUT", e.url(), fmt.Sprintf(`{"positionMs":5,"playId":%q,"events":[%s]}`, theirs, anError), nil); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	if e.sending() != 2 || news() == 0 {
		t.Errorf("%d send with another's app", e.sending())
	}
	e.pass(31 * time.Second)
	if e.sending() != 1 {
		t.Errorf("%d send once the first is quiet", e.sending())
	}
	e.lines("") // as the log looks at the clock, it tells of the one that left
	if news() == 0 {
		t.Error("nobody was told that an app stopped sending")
	}
	e.do(200, "PUT", "/detailed", `{"action":"turnOff"}`, nil)
	if e.sending() != 0 {
		t.Errorf("%d send with it off", e.sending())
	}
	e.pass(time.Second)
	if e.turnOn("playback"); e.sending() != 0 {
		t.Errorf("%d send as it is turned on again", e.sending())
	}
}

// Of one person's apps so many events are kept in a minute, however many times
// they are signed in, and as many of everybody else's. What all apps have
// together is a limit of the kept log's (TestAppsLinesHaveTheirOwnRoom).
func TestAPersonsEventsAMinute(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t)
	member, _ := securityTestUser(t, e.testEnv, "Rosalind")
	e.turnOn("playback")
	full := `,"events":[` + strings.TrimSuffix(strings.Repeat(`{"kind":"jumped"},`, 20), ",") + `]`
	for range 15 {
		e.report(full)
	}
	got := e.texts()
	if len(got) != 241 || got[239] != "the app went back to live" || !strings.HasPrefix(got[240], "somebody's apps sent more events") {
		t.Fatalf("of 300 in a minute %d are kept, the last %q", len(got), got[len(got)-1])
	}
	again, r := loginFor(t, e.URL, "admin", "password1", "")
	if r.StatusCode != 200 {
		t.Fatalf("signing in once more: %d", r.StatusCode)
	}
	e.client = again
	if e.report(full); len(e.texts()) != 241 {
		t.Errorf("signed in once more they have %d", len(e.texts()))
	}
	e.client = member
	e.report(full)
	if e.client = e.admin; len(e.texts()) != 261 {
		t.Errorf("with somebody else's there are %d", len(e.texts()))
	}
	e.pass(time.Minute)
	if e.report(full); len(e.texts()) != 281 {
		t.Errorf("a minute later there are %d", len(e.texts()))
	}
}

// An app says which play its events are of, and could name any: their lines
// are of it only when it is that person's, running with that file.
func TestEventsAreOfNobodyElsesPlay(t *testing.T) {
	t.Parallel()
	e := newPlayEnv(t, quiet)
	member, u := securityTestUser(t, e.testEnv, "Rosalind")
	e.turnOn("playback")
	send := func(play string) LogLine {
		t.Helper()
		e.client = member
		var p Progress
		body := fmt.Sprintf(`{"positionMs":71000,"durationMs":7200000,"playId":%q,"state":"stopped","events":[%s]}`, play, anError)
		if r := doJSON(t, e.client, "PUT", e.url(), body, &p); r.StatusCode != 200 {
			t.Fatalf("%d %s", r.StatusCode, r.Body)
		}
		e.client = e.admin
		got := e.said()
		return got[len(got)-1]
	}
	if l := send(e.play); l.Play != "" || l.Viewing != nil || l.Device != "" || l.Person != "Rosalind" {
		t.Errorf("a line of the admin's play: %+v", l)
	}
	if l := send("00000000000000ab"); l.Play != "" {
		t.Errorf("a line of a play there never was: %+v", l)
	}
	if own := e.begin(u.ID, u.Name); send(own).Play != own { // its last report too
		t.Error("their own play isn't named")
	}
	var found LogFoundList
	if e.do(200, "GET", "/found", "", &found); len(found.Found) != 2 || slices.ContainsFunc(found.Found, func(f LogFound) bool { return f.Play == e.play }) {
		t.Errorf("found %+v", found.Found)
	}
	// A play that ended while its player went on is another from then on.
	e.play = "00000000000000cd"
	p := e.report(`,"events":[` + anError + `]`)
	if got := e.said(); p.PlayID == "" || got[len(got)-1].Play != p.PlayID {
		t.Errorf("begun again as %q: %+v", p.PlayID, got[len(got)-1])
	}
}

// What Activity counts of a play is the same whether or not its app tells the
// log of its waits and jumps: they are lines of the log and no more.
func TestEventsAreNotCountedTwice(t *testing.T) {
	t.Parallel()
	type counted struct {
		waits, jumps, waited, found, lines int64
		trouble                            bool
		// What the play said of itself while it ran.
		stalls                       int
		stallMs, startupMs, waitedMs int64
	}
	watch := func(t *testing.T, tells bool) counted {
		e := newPlayEnv(t, quiet)
		e.turnOn("everything")
		say := func(after time.Duration, state string, positionMs int64, stalls, stallMs int, events string) {
			t.Helper()
			e.pass(after)
			if !tells {
				events = ""
			}
			body := fmt.Sprintf(`{"positionMs":%d,"durationMs":7200000,"playId":%q,"state":%q,"stalls":%d,"stallMs":%d,"events":[%s]}`, positionMs, e.play, state, stalls, stallMs, events)
			if r := doJSON(t, e.client, "PUT", e.url(), body, nil); r.StatusCode != 200 {
				t.Fatalf("%d %s", r.StatusCode, r.Body)
			}
		}
		say(0, "playing", 0, 0, 0, `{"kind":"started","tookMs":900}`)
		say(20*time.Second, "buffering", 20_000, 1, 0, "")
		say(6*time.Second, "playing", 20_000, 1, 6000, `{"kind":"waited","tookMs":6000,"positionMs":20000},{"kind":"waited","tookMs":6000,"positionMs":20000}`)
		say(10*time.Second, "playing", 600_000, 1, 6000, `{"kind":"jumped","positionMs":30000,"toMs":600000},{"kind":"jumped","positionMs":30000,"toMs":600000}`)
		plays, _ := e.acts.Live(activity.Viewer{UserID: 1, Admin: true})
		if len(plays) != 1 {
			t.Fatalf("%d plays run", len(plays))
		}
		say(10*time.Second, "stopped", 610_000, 1, 6000, `{"kind":"waited","tookMs":60000,"positionMs":610000}`)
		// The play's own lines, which its page and what AI is asked read.
		var rows []db.PlayLogLine
		for by := time.Now().Add(20 * time.Second); !slices.ContainsFunc(rows, func(l db.PlayLogLine) bool { return strings.HasPrefix(l.Line, "play stopped") }); time.Sleep(time.Millisecond) {
			var err error
			if rows, err = e.q.ListPlayLog(t.Context(), e.play); err != nil || time.Now().After(by) {
				t.Fatalf("the play's log has %+v %v", rows, err)
			}
		}
		if n := len(e.said()); n > 0 != tells {
			t.Fatalf("telling %v keeps %d events", tells, n)
		}
		page, err := e.acts.History(t.Context(), activity.Filter{Ungrouped: true})
		if err != nil || len(page.Items) != 1 || page.Items[0].Waits == nil {
			t.Fatalf("%+v %v", page, err)
		}
		row := page.Items[0]
		c := counted{waits: *row.Waits, waitedMs: *row.WaitedMs, trouble: row.Trouble, stalls: plays[0].Stalls, stallMs: plays[0].StallMs, startupMs: plays[0].StartupMs}
		var found LogFoundList
		e.do(200, "GET", "/found", "", &found)
		for _, f := range found.Found {
			c.found += f.Times
			if f.Kind != "waited" {
				t.Errorf("found %+v", f)
			}
		}
		for _, l := range rows {
			c.lines++
			if strings.HasPrefix(l.Line, "waited ") {
				c.waited++
			}
			if strings.HasPrefix(l.Line, "jumped ") {
				c.jumps++
			}
			if strings.Contains(l.Line, "in the app") || strings.Contains(l.Line, "the app") {
				t.Errorf("the play's own log has %q", l.Line)
			}
		}
		return c
	}
	quietly, telling := watch(t, false), watch(t, true)
	if quietly != telling {
		t.Errorf("an app that tells is counted %+v, and one that doesn't %+v", telling, quietly)
	}
	// How the play began has a line of its own in its log, which is no wait.
	if telling.waits != 1 || telling.waited != 1 || telling.jumps != 1 || telling.found != 1 || !telling.trouble || telling.stalls != 1 || telling.stallMs != 6000 {
		t.Errorf("counted %+v", telling)
	}
}

// recorded is a recording that anybody may watch, "evening", in the file write
// makes and, with file, as the library has it.
func (e *playEnv) recorded(by *dvr.Service, file *int64, write func(path string) error) {
	e.t.Helper()
	ctx, root := e.t.Context(), e.t.TempDir()
	lib, err := e.q.UpsertLibrary(ctx, db.UpsertLibraryParams{Type: "tv", Name: "Recordings", Path: root})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := by.SetSettings(ctx, dvr.Settings{Enabled: true, Access: "everyone", TVLibraryID: lib.ID, TVPath: root}); err != nil {
		e.t.Fatal(err)
	}
	path := filepath.Join(root, "Evening News.ts")
	if err := write(path); err != nil {
		e.t.Fatal(err)
	}
	size, err := os.Stat(path)
	if err != nil {
		e.t.Fatal(err)
	}
	now := time.Now()
	of, _ := json.Marshal(file)
	if err := e.q.PutDVRRecording(ctx, db.PutDVRRecordingParams{ID: "evening", SourceID: "source", ChannelID: "channel", Number: "7.1",
		StartAt: now.Add(-time.Hour).Unix(), EndAt: now.Add(-time.Minute).Unix(), Priority: 1, State: "done", Section: "recorded", Path: &path, MediaFileID: file,
		Data: fmt.Sprintf(`{"title":"Evening News","bytes":%d,"Path":%q,"LibraryID":%d,"gaps":[],"mediaFileId":%s}`, size.Size(), path, lib.ID, of), CreatedAt: now.Unix(), UpdatedAt: now.Unix(), Bytes: size.Size()}); err != nil {
		e.t.Fatal(err)
	}
}

// A recording that isn't in the library yet has no play of Activity's: its
// lines are of the play its session is for, which is the viewer's own. An app
// that asks to watch it as a play of somebody else's is given another.
func TestARecordingsPlayIsWhoseItIs(t *testing.T) {
	t.Parallel()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	var recorder *dvr.Service
	e := newPlayEnv(t, quiet, func(d *Deps) {
		d.LiveTV = livetv.New(d.Queries, d.Settings, nil)
		recorder = dvr.New(d.Queries, d.Settings, d.LiveTV, nil, dvr.Options{})
		d.Recordings = recorder
		t.Cleanup(recorder.Close)
		d.Playback = playback.NewManager(ffmpeg, t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 4, slog.New(slog.DiscardHandler))
		t.Cleanup(d.Playback.StopAll)
		d.Prober = &probe.Prober{Path: ffprobe}
	})
	e.recorded(recorder, nil, func(path string) error {
		out, err := exec.CommandContext(t.Context(), ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=25:duration=12", "-f", "lavfi", "-i", "sine=duration=12",
			"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "ac3", "-f", "mpegts", path).CombinedOutput()
		if err != nil {
			t.Errorf("%s", out)
		}
		return err
	})
	member, _ := securityTestUser(t, e.testEnv, "Rosalind")
	if r := doJSON(t, e.admin, "PUT", e.URL+"/api/settings/live-tv", `{"access":"everyone"}`, nil); r.StatusCode != http.StatusNoContent {
		t.Fatal(r.StatusCode)
	}
	e.turnOn("live-tv")
	watch := func(c *http.Client, play string) string {
		t.Helper()
		var d playback.Decision
		body := fmt.Sprintf(`{"playId":%q,"profile":{"containers":["mp4"],"videoCodecs":["h264"],"audioCodecs":["aac"]}}`, play)
		if play == "" {
			body = strings.Replace(body, `"playId":"",`, "", 1)
		}
		if r := doJSON(t, c, "POST", e.URL+"/api/live-tv/recordings/evening/playback", body, &d); r.StatusCode != 200 {
			t.Fatalf("%d %s", r.StatusCode, r.Body)
		}
		return d.PlayID
	}
	tells := func(c *http.Client, play, state string) LogLine {
		t.Helper()
		body := fmt.Sprintf(`{"positionMs":1000,"durationMs":12000,"playId":%q,"state":%q,"events":[{"kind":"jumped"}]}`, play, state)
		if r := doJSON(t, c, "PUT", e.URL+"/api/live-tv/recordings/evening/progress", body, nil); r.StatusCode != 200 {
			t.Fatalf("%d %s", r.StatusCode, r.Body)
		}
		got := e.said()
		return got[len(got)-1]
	}
	ours := watch(e.admin, "")
	if again := watch(e.admin, ours); ours == "" || again != ours {
		t.Errorf("sought in, the play %q goes on as %q", ours, again)
	}
	theirs := watch(member, ours)
	if theirs == ours || theirs == "" {
		t.Errorf("somebody else watches it as the play %q of ours, %q", theirs, ours)
	}
	if l := tells(member, theirs, "playing"); l.Play != theirs {
		t.Errorf("a line of theirs: %+v", l)
	}
	if l := tells(member, ours, "playing"); l.Play != "" {
		t.Errorf("a line of theirs is of our play: %+v", l)
	}
	if l := tells(e.admin, ours, "stopped"); l.Play != ours { // whose session ends with it
		t.Errorf("the last line of ours: %+v", l)
	}
}

// A channel's heartbeat asks and brings events too, at any quality, while
// Live TV is covered, and so does a recording's report.
func TestLiveTVsEvents(t *testing.T) {
	t.Parallel()
	tuner := httptest.NewServer(hdhrtest.New(hdhrtest.Broadcast("ffmpeg")))
	t.Cleanup(tuner.Close)
	var recorder *dvr.Service
	e := newPlayEnv(t, func(d *Deps) {
		d.LiveTV = livetv.New(d.Queries, d.Settings, func(a string) (*hdhomerun.Client, error) { return hdhomerun.New(a, hdhrtest.Transport(tuner.URL)) })
		pm := playback.NewManager("ffmpeg", t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 2, slog.New(slog.DiscardHandler))
		t.Cleanup(pm.StopAll)
		d.Playback = pm
		sessions := livetv.NewSessions(d.LiveTV, pm, livetv.SessionOptions{FFmpeg: "ffmpeg", Dir: t.TempDir(), Validate: LiveSignIn(d.Auth)})
		d.LiveSessions = sessions
		t.Cleanup(sessions.Close)
		recorder = dvr.New(d.Queries, d.Settings, d.LiveTV, nil, dvr.Options{})
		d.Recordings = recorder
		t.Cleanup(recorder.Close)
	})
	call := func(method, path, body string, out any) {
		t.Helper()
		if r := doJSON(t, e.client, method, e.URL+"/api"+path, body, out); r.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, r.StatusCode, r.Body)
		}
	}
	call("POST", "/settings/live-tv/sources", `{"address":"tuner.test"}`, nil)
	var channels struct {
		Items []livetv.Channel `json:"items"`
	}
	call("GET", "/live-tv/channels", "", &channels)
	var live livetv.SessionView
	call("POST", "/live-tv/sessions", fmt.Sprintf(`{"channelId":%q,"requestId":"a","quality":"480"}`, channels.Items[0].ID), &live)
	session := "/live-tv/sessions/" + live.ID

	// It is watched as the file it became.
	e.recorded(recorder, &e.file.ID, func(path string) error { return os.WriteFile(path, []byte("fictional-broadcast"), 0o600) })
	play := e.play
	// each is a report of each kind, with events or without.
	each := func(events string) (wants [2][]string) {
		t.Helper()
		var v livetv.SessionView
		var p Progress
		call("PUT", session, `{"paused":false`+events+`}`, &v)
		call("PUT", "/live-tv/recordings/evening/progress", fmt.Sprintf(`{"positionMs":60000,"durationMs":3600000,"playId":%q,"state":"playing"%s}`, play, events), &p)
		if v.ID != live.ID || p.PositionMs != 60_000 {
			t.Errorf("with %s: %+v, %+v", events, v, p)
		}
		return [2][]string{v.Wants, p.Wants}
	}
	if w := each(`,"events":[` + anError + `]`); w[0] != nil || w[1] != nil || len(e.said()) != 0 {
		t.Errorf("with it off they are asked for %q, and %q is kept", w, e.texts())
	}
	e.turnOn("playback")
	if w := each(`,"events":[` + anError + `]`); w[0] != nil || w[1] != nil || len(e.said()) != 0 {
		t.Errorf("covering playback they are asked for %q, and %q is kept", w, e.texts())
	}
	e.turnOn("live-tv")
	if w := each(""); !slices.Equal(w[0], []string{"events"}) || !slices.Equal(w[1], []string{"events"}) {
		t.Errorf("they are asked for %q", w)
	}
	each(`,"events":[{"kind":"jumped"},{"kind":"x"},` + anError + `]`)
	got := e.said()
	if len(got) != 4 || got[0].Session != live.ID || got[0].Channel != live.Channel.ID || got[0].Text != "the app went back to live channel="+live.Channel.ID || got[1].Level != "error" ||
		got[2].Recording != "Evening News" || got[2].Play != e.play {
		t.Fatalf("kept %+v", got)
	}
	// Nor is a line of a recording's named after a play that isn't theirs.
	play = "00000000000000aa"
	each(`,"events":[{"kind":"jumped"}]`)
	if got := e.said(); got[len(got)-1].Recording != "Evening News" || got[len(got)-1].Play != "" {
		t.Errorf("a line of a play there never was: %+v", got[len(got)-1])
	}
	got = got[:4]
	// What comes for a channel that isn't theirs any more is refused whole.
	before := len(e.said())
	if r := doJSON(t, e.client, "PUT", e.URL+"/api/live-tv/sessions/gone", `{"paused":false,"events":[`+anError+`]}`, nil); r.StatusCode != 404 || len(e.said()) != before {
		t.Errorf("a heartbeat of no session: %d %s, and %d events are kept", r.StatusCode, r.Body, len(e.said())-before)
	}
	for _, l := range got {
		if l.Part != "live-tv" || l.Area != "app" || l.Source != "app" || l.Person != "admin" {
			t.Errorf("a line of Live TV's: %+v", l)
		}
	}
	// Only a heartbeat's answer asks.
	for _, path := range []string{session, "/live-tv/activity"} {
		if r := doJSON(t, e.client, "GET", e.URL+"/api"+path, "", nil); r.StatusCode != 200 || strings.Contains(string(r.Body), "wants") {
			t.Errorf("%s: %d %s", path, r.StatusCode, r.Body)
		}
	}
	// A heartbeat's own fields are checked as they were.
	if r := doJSON(t, e.client, "PUT", e.URL+"/api"+session, `{"events":[]}`, nil); r.StatusCode != 422 {
		t.Errorf("a heartbeat without paused: %d", r.StatusCode)
	}
	call("DELETE", session, "", nil)
}

// Players' events came with API level 51. Every part of them is optional, as
// the Swift client rejects a reply that lacks a required field and an app
// from before sends none; and what the API says of them is what an app is to
// send, though the server takes whatever comes.
func TestPlayerEventsLevelAndContract(t *testing.T) {
	t.Parallel()
	if APILevel < 51 {
		t.Fatalf("APILevel = %d; players' events need 51", APILevel)
	}
	_, h := New(Deps{})
	schemas := h.OpenAPI().Components.Schemas.Map()
	optional := func(of, field string) *huma.Schema {
		t.Helper()
		s := schemas[of]
		if s == nil || s.Properties[field] == nil || slices.Contains(s.Required, field) {
			t.Fatalf("%s.%s isn't an optional field: %+v", of, field, s)
		}
		return s.Properties[field]
	}
	for _, of := range []string{"ProgressInputBody", "LiveTVHeartbeatInputBody"} {
		s := optional(of, "events")
		if s.Type != huma.TypeArray || s.Nullable || s.MaxItems == nil || *s.MaxItems != 20 || s.Items == nil || s.Items.Ref != "#/components/schemas/PlayerEvent" {
			t.Errorf("%s.events is %+v", of, s)
		}
	}
	for _, of := range []string{"Progress", "LiveTVSessionView"} {
		if s := optional(of, "wants"); s.Type != huma.TypeArray || s.Nullable || s.Items.Type != huma.TypeString || s.Items.Enum != nil {
			t.Errorf("%s.wants is %+v; another word in it must not fail an app", of, s)
		}
	}
	event := schemas["PlayerEvent"]
	if !slices.Equal(event.Required, []string{"kind"}) || !slices.Equal(event.Properties["kind"].Enum, []any{playerStarted, playerWaited, playerJumped, playerQuality, playerError, playerTrack}) {
		t.Errorf("an event is %+v, of kind %+v", event, event.Properties["kind"])
	}
	for _, path := range []string{"/api/files/{id}/progress", "/api/live-tv/recordings/{id}/progress"} {
		if s := h.OpenAPI().Paths[path].Put.RequestBody.Content["application/json"].Schema; s.Ref != "#/components/schemas/ProgressInputBody" {
			t.Errorf("%s takes %+v", path, s)
		}
	}
}

// What a player's report costs the server, through all of the API: with
// detailed logging off it should be what it was before apps could be asked
// for events.
func BenchmarkProgressReport(b *testing.B) {
	events := `,"events":[` + strings.TrimSuffix(strings.Repeat(`{"kind":"error","code":"fragLoadError","message":"HTTP Error 503 loading https://films.example/a/b.m4s?token=abc","positionMs":71000,"agoMs":900,"recovered":true},`, 20), ",") + `]`
	for _, c := range []struct {
		name, fields string
		on           bool
	}{{"off", "", false}, {"off, with 20 events", events, false}, {"on", `,"events":[]`, true}, {"on, with 20 events", events, true}} {
		b.Run(c.name, func(b *testing.B) {
			e := newPlayEnv(b, quiet)
			if c.on {
				e.turnOn("playback")
			}
			benchmarkReport(b, e, e.reportBody(c.fields))
		})
	}
}

func benchmarkReport(b *testing.B, e *playEnv, body string) {
	cookies := e.client.Jar.Cookies(mustRequest(b, e, body).URL)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		r := mustRequest(b, e, body)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		e.Config.Handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			b.Fatalf("%d %s", w.Code, w.Body)
		}
	}
}

func mustRequest(b *testing.B, e *playEnv, body string) *http.Request {
	r := httptest.NewRequestWithContext(b.Context(), http.MethodPut, e.url(), strings.NewReader(body))
	r.RequestURI, r.RemoteAddr = "", "127.0.0.1:50000"
	r.Header.Set("Content-Type", "application/json")
	return r
}
