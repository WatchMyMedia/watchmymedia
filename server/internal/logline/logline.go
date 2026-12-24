// Package logline turns the server's log records into lines it can keep
// and show: cleaned of addresses, folders, secrets and people, and saying
// which part of the server wrote them and what they are about.
//
// The server's logger is wrapped by Handler, once: every record goes on to
// the log as before, at the log's own level, and a cleaned copy goes to
// each Sink that wants it. A play's lines (internal/playlog) and the kept
// log (internal/serverlog) are the two sinks, so both keep the same words.
// The handler never waits and never reads the database: the playback
// manager logs while holding its own lock.
package logline

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// Part is a part of the server, as detailed logging covers it and the
// kept log is filtered by it.
type Part string

// The parts. A logger names its part where it is handed out (In); a line
// from one that doesn't belongs to Everything, which covers every part.
const (
	Playback   Part = "playback"
	LiveTV     Part = "live-tv"
	Library    Part = "library"
	SignIn     Part = "sign-in"
	Workers    Part = "workers"
	Everything Part = "everything"
)

// Parts is every part, in the order they are offered.
var Parts = []Part{Playback, LiveTV, Library, SignIn, Workers, Everything}

// Known reports whether p is one of Parts.
func (p Part) Known() bool { return slices.Contains(Parts, p) }

// The areas of a line: what in a part wrote it. A line about a play says
// what was being done for it (AreaOf); any other says where it is from.
const (
	AreaPlay      = "play"
	AreaDecide    = "decide"
	AreaConvert   = "convert"
	AreaSeek      = "seek"
	AreaServe     = "serve"
	AreaQuality   = "quality"
	AreaFFmpeg    = "ffmpeg"
	AreaApp       = "app"
	AreaLiveTV    = "live-tv"
	AreaRecording = "recording"
	AreaScan      = "scan"
	AreaLibrary   = "library"
	AreaSignIn    = "sign-in"
	AreaWorker    = "worker"
	AreaRequest   = "request"
	AreaServer    = "server"
	AreaMarked    = "marked"
)

// partArea is the area of a part's lines when its logger names none.
var partArea = map[Part]string{LiveTV: AreaLiveTV, Library: AreaLibrary, SignIn: AreaSignIn, Workers: AreaWorker}

// Where a line came from.
const (
	SourceServer = "server"
	SourceApp    = "app"
	SourceMark   = "mark"
)

// Line is one cleaned line. It is shared by every sink: nobody changes one
// once it is made.
type Line struct {
	At     time.Time
	Level  slog.Level
	Part   Part
	Area   string
	Source string
	// Detailed is set on a line only detailed logging keeps: one below
	// Info, or an ordinary request's.
	Detailed bool
	// Outside is set on a line anybody who reaches the server can cause,
	// without signing in: however many they are, they must not push the
	// others out.
	Outside bool
	// Few is set on a line of which a few in a minute say it all, the rest
	// being counted: a stranger's, and a request that failed.
	Few bool
	// Code says what the line is, for rules that read it; "" for most.
	Code string

	// What the line is about, "" or 0 for none: a play's public ID, a
	// playback or Live TV session, a channel, a recording, another machine
	// (a transcoding worker), and the account it concerns, by its ID and
	// never its name.
	Play, Session, Channel, Recording, Machine string
	User                                       int64
	// Machines are every machine it is about, as when one is renamed.
	Machines []string

	// Msg is the record's own message and Text the whole line as it is
	// kept, which begins with it. What follows the message came from
	// values, and may name a person (Nameless).
	Msg, Text string
	// Data is what a line carries beside its text, as JSON; "" for none.
	Data string

	attrs []attr
}

// attr is one value as it is kept. No name is looked for in one that is the
// server's own words, one that is a machine's is that machine's whole, and
// one that is brief is cut short and put in quotes where it is written.
type attr struct {
	key, value          string
	own, machine, brief bool
}

// Attr is the line's value named key as it is kept, "" for none.
func (l *Line) Attr(key string) string {
	for _, a := range l.attrs {
		if a.key == key {
			return a.value
		}
	}
	return ""
}

// Saying is a line of the server's own words alone, made without a logger.
func (l Line) Saying(text string) *Line {
	l.Msg, l.Text = text, text
	return &l
}

// Position is a time in a title or a recording as lines have it: "1:02:03",
// or "2:03".
func Position(ms int64) string {
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// AreaOf says what a line about a play was doing for it, from its message.
func AreaOf(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case m == "http":
		return AreaServe // a request for a part of it
	case strings.Contains(m, "seek"):
		return AreaSeek
	case strings.Contains(m, "ladder"), strings.Contains(m, "quality"), strings.Contains(m, "rung"):
		return AreaQuality
	case strings.Contains(m, "segment"), strings.Contains(m, "playlist"), strings.Contains(m, "stalled"), strings.Contains(m, "connection"):
		return AreaServe
	case strings.Contains(m, "session started"), strings.Contains(m, "decision"), strings.Contains(m, "playback start"):
		return AreaDecide
	case strings.Contains(m, "run"), strings.Contains(m, "ffmpeg"), strings.Contains(m, "transcod"), strings.Contains(m, "encoder"), strings.Contains(m, "init"):
		return AreaConvert
	}
	return AreaPlay
}
