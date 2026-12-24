package playlog

import (
	"log/slog"
	"strings"

	"watchmymedia/server/internal/logline"
)

// The areas of a play's lines, as the server's lines name them.
const (
	AreaPlay    = logline.AreaPlay
	AreaDecide  = logline.AreaDecide
	AreaConvert = logline.AreaConvert
	AreaSeek    = logline.AreaSeek
	AreaServe   = logline.AreaServe
	AreaQuality = logline.AreaQuality
	AreaFFmpeg  = logline.AreaFFmpeg
)

// Wants makes the keeper a sink of the server's lines (logline.Sink): each
// at Info or above that a play may be kept with.
func (k *Keeper) Wants(l slog.Level, s logline.Scope) bool {
	return l >= slog.LevelInfo && !s.Detailed && k.attached.Load()
}

// Take queues the line when it is about a play.
func (k *Keeper) Take(l *logline.Line) {
	if l.Session == "" && l.Play == "" {
		return
	}
	k.put(entry{at: l.At, level: l.Level, area: l.Area, line: l.Text, session: l.Session, play: l.Play})
}

// queue keeps a line the keeper wrote itself, from what Activity was told,
// and passes it on to the kept log, which only sees what was logged.
func (k *Keeper) queue(e entry) {
	k.put(e)
	if k.o.Also != nil {
		// What an app said of its play is in brackets.
		ours, _, _ := strings.Cut(e.line, " (")
		k.o.Also(&logline.Line{At: e.at, Level: e.level, Part: logline.Playback, Area: e.area, Source: logline.SourceServer,
			Play: e.play, Session: e.session, Msg: ours, Text: e.line, Data: e.data, Code: e.code})
	}
}
