package serverlog

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/logline"
)

// tells has a person's app tell of something its player saw a while ago.
func (e *env) tells(app string, person int64, level slog.Level, ago time.Duration, play string) {
	e.FromApp(e.t.Context(), app, person, logline.Playback, []slog.Attr{slog.String("play", play)}, []slog.Record{slog.NewRecord(e.at(-ago), level, "the player in the app reported an error", 0)})
}

// However many people's apps tell, from however many sign-ins, what they say
// pushes out what apps said before it and none of the server's own lines.
func TestAppsLinesHaveTheirOwnRoom(t *testing.T) {
	t.Parallel()
	e := start(t, &limits{usual: 10, detailed: 20, apps: 15, outside: 10, near: 100})
	e.on(logline.Playback)
	for i := range 8 {
		e.in(logline.Playback).Debug("ours", "n", i)
	}
	for i := range 90 {
		e.tells(fmt.Sprint("sign-in-", i), int64(i%9), slog.LevelInfo, 0, "play-1")
	}
	e.flush()
	e.pass(pruneEvery)
	e.flush()
	ours, theirs := 0, 0
	for _, l := range e.all(Filter{}) {
		switch {
		case l.Source == logline.SourceApp:
			theirs++
		case l.Detailed:
			ours++
		}
	}
	if ours != 8 || theirs != 15 {
		t.Errorf("%d of the server's 8 detailed lines are left, and %d of the apps'", ours, theirs)
	}
	if n := len(e.table("log_lines")); int64(n) != sum(e.counts) {
		t.Errorf("%d lines are kept, and %v counted", n, e.counts)
	}
	e.pass(DetailedDays * 24 * time.Hour)
	for _, l := range e.all(Filter{}) {
		if l.Source == logline.SourceApp {
			t.Fatalf("an app's line is kept for longer than detailed logging's: %+v", l)
		}
	}
}

// Many apps are told apart up to a number, which bounds what is remembered of
// them and not whose events are kept.
func TestAppsToldApart(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on(logline.Playback)
	for i := range appsKept + 20 {
		e.tells(fmt.Sprint("sign-in-", i), int64(i), slog.LevelInfo, 0, "play-1")
	}
	if n := e.sending(); n != appsKept || len(e.apps.last) != appsKept {
		t.Errorf("%d apps send, and %d are remembered", n, len(e.apps.last))
	}
	theirs := 0
	for _, l := range e.all(Filter{}) {
		if l.Source == logline.SourceApp {
			theirs++
		}
	}
	if theirs != appsKept+20 {
		t.Errorf("%d of %d events are kept", theirs, appsKept+20)
	}
	// Those that have gone quiet make room.
	e.pass(appQuiet + time.Second)
	if e.tells("another", 1, slog.LevelInfo, 0, "play-1"); e.sending() != 1 || len(e.apps.last) != 1 {
		t.Errorf("%d apps send, and %d are remembered", e.sending(), len(e.apps.last))
	}
}

// Apps that report one error after another take a small share of what is
// found: what the server finds itself, and the moments somebody marks, have
// their room.
func TestAppsErrorsLeaveRoomInWhatIsFound(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on(logline.Playback)
	for i := range foundKept {
		e.tells("sign-in-1", int64(i), slog.LevelError, 0, fmt.Sprint("play-", i))
	}
	count := func() map[Kind]int {
		of := map[Kind]int{}
		for _, f := range e.found() {
			of[f.Kind]++
		}
		return of
	}
	if of := count(); of[PlayerError] != foundOfApps || len(of) != 1 {
		t.Fatalf("found %v", of)
	}
	e.in(logline.Playback).Error("playback run failed", logline.CodeKey, logline.CodePartFailed, "session", "session-a")
	if _, err := e.Mark(t.Context(), "here", e.admin); err != nil {
		t.Fatal(err)
	}
	if of := count(); of[PartFailed] != 1 || of[Marked] != 1 {
		t.Errorf("beside the apps' errors is found %v", of)
	}
}

// An error the player got past, and the line in place of more than is kept, are
// nothing that went wrong.
func TestAppsWarningsAreNotFound(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on(logline.Playback)
	for range appLines + 10 {
		e.tells("sign-in-1", 1, slog.LevelWarn, 0, "play-1")
	}
	if got := e.all(Filter{Level: slog.LevelWarn}); len(got) != appLines+1 || !strings.HasPrefix(got[appLines].Text, AppsFull) {
		t.Errorf("%d warnings are kept, the last %q", len(got), got[len(got)-1].Text)
	}
	if things := e.found(); len(things) != 0 {
		t.Errorf("found %+v", things)
	}
}

// An app tells of what happened a while ago, so its lines aren't in the order
// of their times: a marked moment is the lines of its own minutes, whatever is
// told late.
func TestLateEventsLeaveAMarkAsItWas(t *testing.T) {
	t.Parallel()
	e := start(t, nil)
	e.on(logline.Playback)
	log := e.in(logline.Playback)
	log.Debug("long before")
	e.pass(MarkAround + time.Second)
	log.Debug("first") // 60 s before
	e.pass(time.Second)
	e.tells("sign-in-1", 1, slog.LevelInfo, 5*time.Minute, "play-1") // of long before
	e.pass(time.Minute)
	if _, err := e.Mark(t.Context(), "here", e.admin); err != nil {
		t.Fatal(err)
	}
	e.pass(time.Minute)
	e.tells("sign-in-1", 1, slog.LevelInfo, 90*time.Second, "play-1") // of before the mark
	lines := func() []string {
		t.Helper()
		things := e.found()
		if len(things) != 1 {
			t.Fatalf("found %+v", things)
		}
		return texts(e.all(Filter{Found: things[0].ID}))
	}
	if got := lines(); len(got) != 4 || got[0] != "first" || got[2] != "here" {
		t.Fatalf("around it are %q", got)
	}
	e.pass(MarkAround)
	for i := range 40 {
		log.Debug("later", "n", i)
	}
	e.tells("sign-in-1", 1, slog.LevelInfo, 100*time.Second, "play-1") // of its last minute
	if got := lines(); len(got) != 4 {
		t.Errorf("once something late was told, around it are %d lines, the last %q", len(got), got[len(got)-1])
	}
	// So with what is asked for since a time: none of the server's is missed.
	var since []string
	if err := e.Since(t.Context(), e.at(-time.Second), func(l []Line) error { since = append(since, texts(l)...); return nil }); err != nil || len(since) < 41 || slices.Contains(since, "here") {
		t.Errorf("since a second ago there are %q %v", since, err)
	}
}
