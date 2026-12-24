package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/logline"
)

// While detailed logging covers playback or Live TV, the answer to an app's
// report asks it for its player's events, and its reports from then on bring
// them: what the person saw, beside what the server did. Each becomes a line
// of the kept log (internal/serverlog) and nothing else. What Activity counts
// of a play comes from the reports themselves, whether or not events do.

// wantsEvents is what the server wants of an app that is to send its
// player's events.
const wantsEvents = "events"

const (
	// maxPlayerEvents is how many events one report is read for.
	maxPlayerEvents = 20
	// longestAgo bounds how long ago an app may say an event was: it sends
	// them with its next reports. longestTook bounds what took a while.
	longestAgo  = 10 * time.Minute
	longestTook = 24 * time.Hour
)

// The kinds of a player's events.
const (
	playerStarted = "started"
	playerWaited  = "waited"
	playerJumped  = "jumped"
	playerQuality = "quality"
	playerError   = "error"
	playerTrack   = "track"
)

// PlayerEvent is one thing an app's player saw happen to its play. An event
// has the fields its kind names and no others.
type PlayerEvent struct {
	Kind       string `json:"kind" enum:"started,waited,jumped,quality,error,track" doc:"started: the first picture came (tookMs). waited: the picture stood still for half a second or more, told once it carried on, was paused, or playback stopped (tookMs, positionMs, afterJump). jumped: to another place (positionMs, toMs; neither in a channel, where the only jump is back to live). quality: the picture's quality changed (to, from, why). error: the player reported one (code, message, positionMs, recovered). track: another sound or other subtitles (track, to)."`
	AgoMs      int64  `json:"agoMs,omitempty" required:"false" minimum:"0" doc:"How long before this report it happened, by the app's own clock, one that only goes forward: for waited, when the wait ended. 0 when absent."`
	PositionMs *int64 `json:"positionMs,omitempty" required:"false" minimum:"0" doc:"Where in the title or recording: for jumped, where it left; for a wait after a jump, where that went. Absent in a channel."`
	ToMs       *int64 `json:"toMs,omitempty" required:"false" minimum:"0" doc:"jumped: where to."`
	TookMs     int64  `json:"tookMs,omitempty" required:"false" minimum:"0" doc:"started: from asking for the play to its first picture. waited: how long the picture stood still."`
	AfterJump  bool   `json:"afterJump,omitempty" required:"false" doc:"waited: the wait was for where a jump went."`
	From       string `json:"from,omitempty" required:"false" doc:"quality: the quality before, as the app's menu calls it (1080p). Absent when the player can't say."`
	To         string `json:"to,omitempty" required:"false" doc:"quality: the quality now. track: the sound or the subtitles now, as the app's menu calls them, and off for no subtitles."`
	Why        string `json:"why,omitempty" required:"false" doc:"quality: why, when the player or the server said so."`
	Track      string `json:"track,omitempty" required:"false" enum:"sound,subtitles" doc:"track: which was changed."`
	Code       string `json:"code,omitempty" required:"false" doc:"error: the player's own code."`
	Message    string `json:"message,omitempty" required:"false" doc:"error: the player's own words, of which the log keeps 200 characters. Up to 500 of them are worth sending, cut between words."`
	Recovered  *bool  `json:"recovered,omitempty" required:"false" doc:"error: true once the player is known to have carried on, as when the next part loaded or the picture moved; false when playback stopped on it. Absent while the player or the app tries again. An error at one place is told once, not for each try."`
}

// PlayerEvents is a report's events as they came. They are read only while
// they are wanted, each by itself, so nothing about them fails the report
// that brought them (registerReport).
type PlayerEvents []byte

func (e *PlayerEvents) UnmarshalJSON(b []byte) error {
	if string(b) != "null" {
		*e = append(PlayerEvents{}, b...)
	}
	return nil
}

// Schema is what an app is to send.
func (PlayerEvents) Schema(r huma.Registry) *huma.Schema {
	most := maxPlayerEvents
	return &huma.Schema{Type: huma.TypeArray, Items: r.Schema(reflect.TypeFor[PlayerEvent](), true, "PlayerEvent"), MaxItems: &most}
}

// read is the events of the first maxPlayerEvents that are one, in the
// server's words.
func (e PlayerEvents) read(now time.Time) []slog.Record {
	var sent []json.RawMessage
	if json.Unmarshal(e, &sent) != nil {
		return nil
	}
	sent = sent[:min(len(sent), maxPlayerEvents)]
	lines := make([]slog.Record, 0, len(sent))
	for _, raw := range sent {
		var ev PlayerEvent
		if json.Unmarshal(raw, &ev) != nil {
			continue
		}
		if line, ok := ev.line(now); ok {
			lines = append(lines, line)
		}
	}
	return lines
}

// line is what the log says of e, false for one that makes no sense. What a
// player said is in values, cleaned as any other's, in quotes and after the
// server's, and never in the line's own words. It has no code
// (logline.Code…), so no rule but the one for players' errors reads it, and
// nothing counts a wait or a jump a second time.
func (e PlayerEvent) line(now time.Time) (slog.Record, bool) {
	level, msg := slog.LevelInfo, ""
	var with []slog.Attr
	at := func(key string, ms *int64) {
		if ms != nil {
			with = append(with, slog.Any(key, logline.Own(logline.Position(*ms))))
		}
	}
	said := func(key, s string) {
		if s != "" {
			with = append(with, slog.Any(key, logline.Brief(s)))
		}
	}
	took := milliseconds(e.TookMs, longestTook).Round(100 * time.Millisecond)
	ok := e.AgoMs >= 0 && (e.PositionMs == nil || *e.PositionMs >= 0) && (e.ToMs == nil || *e.ToMs >= 0)
	switch e.Kind {
	case playerStarted:
		msg, ok = "the app showed the first picture", ok && e.TookMs > 0
		with = append(with, slog.Duration("took", took))
	case playerWaited:
		msg, ok = "the picture stood still in the app", ok && e.TookMs > 0
		with = append(with, slog.Duration("for", took))
		at("at", e.PositionMs)
		if e.AfterJump {
			with = append(with, slog.Bool("after_jump", true))
		}
	case playerJumped:
		msg, ok = "the app jumped", ok && (e.PositionMs == nil) == (e.ToMs == nil)
		if e.ToMs == nil {
			msg = "the app went back to live"
		}
		at("from", e.PositionMs)
		at("to", e.ToMs)
	case playerQuality:
		msg, ok = "the app changed quality", ok && e.To != ""
		said("from", e.From)
		said("to", e.To)
		said("why", e.Why)
	case playerError:
		level, msg, ok = slog.LevelWarn, "the player in the app reported an error", ok && (e.Code != "" || e.Message != "")
		at("at", e.PositionMs)
		if e.Recovered != nil {
			if !*e.Recovered {
				level = slog.LevelError // which is what is found
			}
			with = append(with, slog.Bool("recovered", *e.Recovered))
		}
		said("error", e.Code)
		said("said", e.Message)
	case playerTrack:
		msg = "the app changed the sound"
		if e.Track == "subtitles" {
			msg = "the app changed the subtitles"
		}
		ok = ok && e.To != "" && (e.Track == "sound" || e.Track == "subtitles")
		said("to", e.To)
	default:
		ok = false
	}
	if !ok {
		return slog.Record{}, false
	}
	line := slog.NewRecord(now.Add(-milliseconds(e.AgoMs, longestAgo)), level, msg, 0)
	line.AddAttrs(with...)
	return line, true
}

// milliseconds is n of them, most at most.
func milliseconds(n int64, most time.Duration) time.Duration {
	return time.Duration(min(n, most.Milliseconds())) * time.Millisecond
}

// reported is what a report of a player's is about, for its events' lines. play
// is "" for one that isn't known to be the reporting person's own: an app can
// name any.
type reported struct {
	part                              logline.Part
	play, session, channel, recording string
}

// takeEvents keeps the events that came with a report, and says what the
// server wants with those that follow. While detailed logging doesn't cover
// the report's part it wants nothing and reads nothing.
func takeEvents(ctx context.Context, deps Deps, u auth.User, of reported, sent PlayerEvents) (wants []string) {
	l := deps.ServerLog
	if l == nil || !l.Covers(of.part) {
		return nil
	}
	if sent != nil {
		var about []slog.Attr
		for _, a := range []struct{ key, value string }{{"play", of.play}, {"session", of.session}, {"channel", of.channel}, {"recording", of.recording}} {
			if a.value != "" {
				about = append(about, slog.String(a.key, a.value))
			}
		}
		l.FromApp(ctx, u.SignInID, u.ID, of.part, about, sent.read(l.Now()))
	}
	return []string{wantsEvents}
}

// registerReport registers a route that takes a player's reports. What the
// API says of a report's events is what an app is to send; the server takes
// whatever comes as them, as one it can't read must not lose the report.
func registerReport[I, O any](h huma.API, op huma.Operation, handler func(context.Context, *I) (*O, error)) {
	in, schemas := reflect.TypeFor[I](), h.OpenAPI().Components.Schemas
	body, _ := in.FieldByName("Body")
	says := huma.SchemaFromField(schemas, body, in.Name()+"Body")
	takes := *schemas.SchemaFromRef(says.Ref)
	takes.Properties = maps.Clone(takes.Properties)
	takes.Properties["events"] = &huma.Schema{}
	json := &huma.MediaType{Schema: &takes}
	op.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": json}}
	huma.Register(h, op, handler)
	json.Schema = says
}
