package api

import (
	"bufio"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/serverlog"
)

// The server's own log, for admins and, by its key, for an assistant that
// follows it (internal/serverlog). Lines are cleaned as they are kept. An
// admin's reply says besides whose play a line is about; what the key reads
// never does (logReader).

// logPath is where the log is followed, the one route its key opens.
const logPath = Prefix + "/log"

// logRoute reports whether the log's key opens a route.
func logRoute(method, path string) bool { return method == http.MethodGet && path == logPath }

// LogChangedEvent tells admins that detailed logging, the log's key or what
// was found changed.
const LogChangedEvent = "log.changed"

// LogChanged is LogChangedEvent's payload: read getLogState and getLogFound
// again.
type LogChanged struct {
	Detailed bool `json:"detailed" doc:"Whether detailed logging is on now."`
}

// LogChangedPublisher is what the kept log tells when something changed:
// log.changed on bus.
func LogChangedPublisher(bus *events.Bus, l *serverlog.Log) func() {
	return func() {
		_, on := l.Mode()
		bus.Publish(events.Event{Type: LogChangedEvent, Data: LogChanged{Detailed: on}})
	}
}

// LogPart, LogKind and LogEnding are the log's own words as the API's types
// have them, each with all there are: a page that has something to say of
// every one of them no longer builds when there is another.
type (
	LogPart   string
	LogKind   string
	LogEnding string
)

func (LogPart) Schema(huma.Registry) *huma.Schema   { return oneOfWords(logline.Parts) }
func (LogKind) Schema(huma.Registry) *huma.Schema   { return oneOfWords(serverlog.Kinds) }
func (LogEnding) Schema(huma.Registry) *huma.Schema { return oneOfWords(serverlog.Endings) }

func oneOfWords[T ~string](words []T) *huma.Schema {
	s := &huma.Schema{Type: huma.TypeString}
	for _, w := range words {
		s.Enum = append(s.Enum, string(w))
	}
	return s
}

// LogLine is one line of the server's log.
type LogLine struct {
	ID        int64           `json:"id" doc:"Only goes up: carry on after the last one read."`
	At        time.Time       `json:"at"`
	Level     string          `json:"level" enum:"debug,info,warning,error"`
	Part      LogPart         `json:"part" doc:"The part of the server it is from. everything is what belongs to no other part."`
	Area      string          `json:"area" example:"convert" doc:"What in the part wrote it: play, decide, convert, seek, serve, quality, ffmpeg, app, live-tv, recording, scan, library, sign-in, worker, request, server or marked. A plain string."`
	Source    string          `json:"source" enum:"server,app,mark" doc:"app is a player's own event, and mark a moment an admin marked."`
	Detailed  bool            `json:"detailed,omitempty" required:"false" doc:"Kept only because detailed logging was on."`
	Play      string          `json:"play,omitempty" required:"false" doc:"The play it is about, by its public ID: the same for each of its lines."`
	Session   string          `json:"session,omitempty" required:"false" doc:"The playback or Live TV session it is about."`
	Channel   string          `json:"channel,omitempty" required:"false"`
	Recording string          `json:"recording,omitempty" required:"false"`
	Machine   string          `json:"machine,omitempty" required:"false" doc:"The other machine that converts it is about. Through the log's key, a stand-in for its name."`
	Device    string          `json:"device,omitempty" required:"false" example:"WatchMyMedia for Android TV" doc:"The kind of device its play is on."`
	Text      string          `json:"text" doc:"With addresses as at home or away and paths cut to file names, and no person's name."`
	Data      json.RawMessage `json:"data,omitempty" required:"false" doc:"What the line carries beside its text, as an object."`
	Person    string          `json:"person,omitempty" required:"false" doc:"Whose request or mark it is. Never through the log's key."`
	Viewing   *LogViewing     `json:"viewing,omitempty" required:"false" doc:"Its play as Activity has it, while Activity keeps it. Never through the log's key."`
}

// LogViewing is whose play a line is about, and of what.
type LogViewing struct {
	PlayID        int64  `json:"playId" doc:"The play, as HistoryRow.id."`
	GroupID       int64  `json:"groupId" doc:"The viewing, as HistoryRow.groupId: getHistoryViewing takes it."`
	Person        string `json:"person"`
	DeviceName    string `json:"deviceName,omitempty" required:"false"`
	Type          string `json:"type" enum:"movie,episode,file"`
	Title         string `json:"title"`
	ShowTitle     string `json:"showTitle,omitempty" required:"false"`
	SeasonNumber  *int64 `json:"seasonNumber,omitempty" required:"false"`
	EpisodeNumber *int64 `json:"episodeNumber,omitempty" required:"false"`
}

// LogEnd is the last line of a reply that follows the log.
type LogEnd struct {
	Ended LogEnding `json:"ended"`
	Text  string    `json:"text"`
	Last  int64     `json:"last" doc:"The last line it came to: ask again with after set to it to carry on, where that helps."`
}

var logEndings = map[serverlog.Ending]string{
	serverlog.ModeEnded: "Detailed logging ended, and this key with it.",
	serverlog.KeyEnded:  "This key was ended.",
	serverlog.SignedOut: "This sign-in ended, or the log may no longer be read from here.",
	serverlog.Replaced:  "Another reader with this key took this one's place.",
	serverlog.TooSlow:   "This reader fell too far behind. Ask again with after set to last.",
	serverlog.Stopping:  "The server is stopping. Ask again in a moment with after set to last.",
	serverlog.Failed:    "The log, or whether it may still be read, could not be looked up. Ask again with after set to last.",
}

type FollowLogInput struct {
	After int64   `query:"after" required:"false" minimum:"0" doc:"The last line read, to carry on after it. Without it the reply starts with the newest 200."`
	Part  LogPart `query:"part" required:"false" doc:"One part's lines, with every marked moment."`
}

type LogLinesInput struct {
	After  int64   `query:"after" required:"false" minimum:"0" doc:"Only lines newer than this one: the newest there already is, to ask for what has come since. Still the newest of them first, so when there are more than limit the ones left out are the oldest: ask for them with before as well."`
	Before int64   `query:"before" required:"false" minimum:"0" doc:"Only lines older than this one: the last of the page before. With after, the lines between the two."`
	Usual  bool    `query:"usual" required:"false" doc:"Only what is kept with detailed logging off too: no line with detailed."`
	Part   LogPart `query:"part" required:"false" doc:"One part's lines, with every marked moment."`
	Level  string  `query:"level" required:"false" enum:"debug,info,warning,error" doc:"The least level."`
	Found  int64   `query:"found" required:"false" minimum:"0" doc:"Only the lines of one found thing, by its id."`
	Limit  int     `query:"limit" required:"false" minimum:"1" maximum:"500" default:"200"`
}

// LogLines is a page of the log.
type LogLines struct {
	Lines []LogLine `json:"lines" nullable:"false" doc:"Newest first."`
	More  bool      `json:"more" doc:"There are older ones that were asked for: the next page is the same request with before as the last line's id."`
}

type LogLinesOutput struct{ Body LogLines }

// LogState is what the log is doing.
type LogState struct {
	Detailed LogDetailed `json:"detailed"`
	Key      *LogKeyInfo `json:"key,omitempty" required:"false" doc:"The key that reads the log. Absent when there is none."`
	LastRun  *LogRun     `json:"lastRun,omitempty" required:"false" doc:"The last time detailed logging was on and ended."`
	Kept     LogKept     `json:"kept"`
}

// LogDetailed is detailed logging now.
type LogDetailed struct {
	On          bool       `json:"on"`
	Parts       []LogPart  `json:"parts" nullable:"false" doc:"What it covers while on, or would when turned on with no parts chosen."`
	Since       *time.Time `json:"since,omitempty" required:"false"`
	Until       *time.Time `json:"until,omitempty" required:"false"`
	Lines       int64      `json:"lines" doc:"Lines kept since it was turned on."`
	Found       int        `json:"found" doc:"Things found since."`
	AppsSending int        `json:"appsSending" doc:"Apps sending their players' events now."`
}

// LogKeyInfo is what is known of the log's key; never the key.
type LogKeyInfo struct {
	Name       string     `json:"name"`
	Hint       string     `json:"hint" doc:"The key's last characters."`
	MadeBy     string     `json:"madeBy"`
	MadeAt     time.Time  `json:"madeAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" required:"false" doc:"Right to a minute. Absent until it is used."`
}

// LogRun is a time detailed logging was on.
type LogRun struct {
	Parts     []LogPart `json:"parts" nullable:"false"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	Found     int       `json:"found"`
}

// LogKept is how long lines are kept, and how many at most.
type LogKept struct {
	UsualDays     int `json:"usualDays"`
	UsualLines    int `json:"usualLines"`
	DetailedDays  int `json:"detailedDays"`
	DetailedLines int `json:"detailedLines"`
}

type LogStateOutput struct{ Body LogState }

type SetDetailedLogInput struct {
	Body struct {
		Action string    `json:"action" enum:"turnOn,addHour,turnOff" doc:"turnOn is for an hour; while it is on, it changes what is covered and leaves an hour at least. addHour goes to a day ahead at most."`
		Parts  []LogPart `json:"parts,omitempty" required:"false" maxItems:"6" doc:"What turnOn covers: playback and live-tv when none are given."`
	}
}

type MakeLogKeyInput struct {
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"80" example:"Robin's MacBook" doc:"Where it will be used."`
	}
}

// NewLogKey is the log's key as it is made.
type NewLogKey struct {
	Key  string     `json:"key" doc:"Shown this once: the server keeps only its hash."`
	Info LogKeyInfo `json:"info"`
}

type NewLogKeyOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         NewLogKey
}

type MarkLogInput struct {
	Body struct {
		Note string `json:"note,omitempty" required:"false" maxLength:"200"`
	}
}

type LogLineOutput struct{ Body LogLine }

// LogFound is one thing the server found wrong, or a moment somebody
// marked, while detailed logging was on.
type LogFound struct {
	ID        int64       `json:"id" doc:"listLogLines takes it, as found."`
	Kind      LogKind     `json:"kind" example:"part-failed"`
	Severity  string      `json:"severity" enum:"error,warning,mark"`
	Title     string      `json:"title" example:"A part of the video could not be made"`
	Text      string      `json:"text" doc:"Its newest line, in short. A marked moment's note, which may be empty."`
	FirstAt   time.Time   `json:"firstAt"`
	LastAt    time.Time   `json:"lastAt"`
	Times     int64       `json:"times"`
	Lines     int64       `json:"lines" doc:"How many lines it has."`
	Play      string      `json:"play,omitempty" required:"false"`
	Session   string      `json:"session,omitempty" required:"false"`
	Channel   string      `json:"channel,omitempty" required:"false"`
	Recording string      `json:"recording,omitempty" required:"false"`
	Machine   string      `json:"machine,omitempty" required:"false"`
	Viewing   *LogViewing `json:"viewing,omitempty" required:"false"`
}

// LogFoundList is what one time of detailed logging found.
type LogFoundList struct {
	On    bool       `json:"on" doc:"These are being found now; otherwise they are the last time's."`
	Found []LogFound `json:"found" nullable:"false" doc:"Errors, then warnings, then marks; the newest first within each."`
}

type LogFoundOutput struct{ Body LogFoundList }

// LogFoundCopy is what one time of detailed logging found, with the lines of
// it, as the log's key would read them.
type LogFoundCopy struct {
	On     bool            `json:"on" doc:"These are being found now; otherwise they are the last time's."`
	Things []LogFoundLines `json:"things" nullable:"false" doc:"The worst first, as getLogFound has them: 20 at most."`
	More   bool            `json:"more" doc:"There are more things than these."`
}

// LogFoundLines is one found thing and its lines.
type LogFoundLines struct {
	Found LogFound  `json:"found"`
	Lines []LogLine `json:"lines" nullable:"false" doc:"Newest first."`
	More  bool      `json:"more" doc:"It has older lines that were left out."`
}

type LogFoundCopyOutput struct{ Body LogFoundCopy }

// A copy of what was found has copiedThings things at most, and copiedLines
// lines among them, copiedOfOne of one thing at most: it is there to be
// pasted.
const (
	copiedThings = 20
	copiedLines  = 1000
	copiedOfOne  = 500
)

func registerServerLog(h huma.API, deps Deps) {
	l := deps.ServerLog
	huma.Register(h, logReaderOp(h, deps, huma.Operation{
		OperationID: "followLog",
		Method:      http.MethodGet,
		Path:        logPath,
		Summary:     "Follow the server's log (admin, or the log's key)",
		Description: "The newest 200 lines, or every one after `after`, then each line as it is kept: one JSON object a line, each a LogLine, with an empty line every 15 seconds while nothing is logged. The last line, a LogEnd, says why the reply ended. Two readers at most: a third is answered 429, unless it comes with the log's key and so did one of the two, whose place it takes. The log's key opens this route and no other.",
		Tags:        []string{"log"},
		Responses:   map[string]*huma.Response{"200": {Description: "Lines of JSON", Content: map[string]*huma.MediaType{"application/x-ndjson": {Schema: followed(h)}}}},
	}), func(ctx context.Context, in *FollowLogInput) (*huma.StreamResponse, error) {
		if l == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		_, byKey := auth.LogKeyFrom(ctx)
		reader, err := l.Join(byKey)
		if err != nil {
			return nil, logErr(err)
		}
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			defer reader.Leave()
			follow(ctx, hctx, deps, reader, in)
		}}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "listLogLines",
		Method:      http.MethodGet,
		Path:        logPath + "/lines",
		Summary:     "Lines of the server's log (admin)",
		Tags:        []string{"log"},
	}), func(ctx context.Context, in *LogLinesInput) (*LogLinesOutput, error) {
		if l == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		// One more than the page has says whether there is another.
		lines, err := l.Lines(ctx, serverlog.Filter{After: in.After, Before: in.Before, Usual: in.Usual, Part: logline.Part(in.Part), Level: logLevel(in.Level), Found: in.Found, Limit: in.Limit + 1})
		if err != nil {
			return nil, logErr(err)
		}
		more := len(lines) > in.Limit
		out, err := adminReader(deps).lines(ctx, lines[:min(len(lines), in.Limit)])
		if err != nil {
			return nil, err
		}
		return &LogLinesOutput{Body: LogLines{Lines: out, More: more}}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getLogState",
		Method:      http.MethodGet,
		Path:        logPath + "/state",
		Summary:     "Detailed logging, the log's key and what is kept (admin)",
		Tags:        []string{"log"},
	}), func(ctx context.Context, _ *struct{}) (*LogStateOutput, error) { return logState(ctx, deps) })

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "setDetailedLog",
		Method:      http.MethodPut,
		Path:        logPath + "/detailed",
		Summary:     "Turn detailed logging on or off, or add an hour (admin)",
		Description: "Detailed logging keeps debug lines and every request's line for the parts it covers, and finds what went wrong in them. It ends by itself. addHour while it is off is 409, with the problem type detailed-logging-off.",
		Tags:        []string{"log"},
	}), func(ctx context.Context, in *SetDetailedLogInput) (*LogStateOutput, error) {
		if l == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		u, _ := auth.UserFrom(ctx)
		switch in.Body.Action {
		case "turnOff":
			was, err := l.TurnOff(ctx)
			if err != nil {
				return nil, logErr(err)
			}
			if was {
				logBy(ctx, deps.Log, slog.LevelInfo, "detailed logging turned off", u)
			}
		case "addHour":
			m, err := l.AddHour(ctx)
			if err != nil {
				return nil, logErr(err)
			}
			logBy(ctx, deps.Log, slog.LevelInfo, "detailed logging goes on longer", u, "until", m.Until)
		default:
			parts := make([]logline.Part, len(in.Body.Parts))
			for i, p := range in.Body.Parts {
				parts[i] = logline.Part(p)
			}
			m, err := l.TurnOn(ctx, parts, u.ID)
			if err != nil {
				return nil, logErr(err)
			}
			logBy(ctx, deps.Log, slog.LevelInfo, "detailed logging turned on", u, "parts", m.Parts, "until", m.Until)
		}
		return logState(ctx, deps)
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "makeLogKey",
		Method:        http.MethodPost,
		Path:          logPath + "/key",
		DefaultStatus: http.StatusCreated,
		Summary:       "Make the key that follows the log (admin)",
		Description:   "The key opens followLog and nothing else. It ends with detailed logging, when an admin ends it, and when the admin who made it stops being one, gets a new password or is signed out everywhere. There is one at a time: a new one takes the last one's place. Away from home it asks for the password (problem type confirm-password). While detailed logging is off: 409, with the problem type detailed-logging-off.",
		Tags:          []string{"log"},
	}), func(ctx context.Context, in *MakeLogKeyInput) (*NewLogKeyOutput, error) {
		if err := requireConfirmed(ctx, deps, "makeLogKey", nil); err != nil {
			return nil, err
		}
		if l == nil || deps.Auth == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		u, _ := auth.UserFrom(ctx)
		var token string
		var k auth.LogKey
		err := l.During(ctx, func(m serverlog.Mode) (err error) {
			token, k, err = deps.Auth.IssueLogKey(ctx, u, in.Body.Name, m.Run)
			return err
		})
		if ie, ok := errors.AsType[*auth.InvalidError](err); ok {
			return nil, huma.Error422UnprocessableEntity(ie.Reason)
		}
		if err != nil {
			return nil, logErr(err)
		}
		l.KeyChanged()
		logBy(ctx, deps.Log, slog.LevelInfo, "a key to follow the log was made", u, "name", k.Name)
		return &NewLogKeyOutput{CacheControl: "no-store", Body: NewLogKey{Key: token, Info: *logKeyInfo(k)}}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "endLogKey",
		Method:        http.MethodDelete,
		Path:          logPath + "/key",
		DefaultStatus: http.StatusNoContent,
		Summary:       "End the key that follows the log (admin)",
		Description:   "Whoever follows the log with it is told so and stops reading. Nothing happens when there is none.",
		Tags:          []string{"log"},
	}), func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		if l == nil || deps.Auth == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		name, was, err := deps.Auth.EndLogKey(ctx)
		if err != nil {
			return nil, err
		}
		if was {
			l.KeyChanged()
			u, _ := auth.UserFrom(ctx)
			logBy(ctx, deps.Log, slog.LevelInfo, "the key to follow the log was ended", u, "name", name)
		}
		return nil, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "markLog",
		Method:        http.MethodPost,
		Path:          logPath + "/marks",
		DefaultStatus: http.StatusCreated,
		Summary:       "Mark this moment in the log (admin)",
		Description:   "Adds a line that says so, with the note if there is one, and keeps the lines of the two minutes either side however many there are. While detailed logging is off: 409, with the problem type detailed-logging-off.",
		Tags:          []string{"log"},
	}), func(ctx context.Context, in *MarkLogInput) (*LogLineOutput, error) {
		if l == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		u, _ := auth.UserFrom(ctx)
		line, err := l.Mark(ctx, in.Body.Note, u.ID)
		if err != nil {
			return nil, logErr(err)
		}
		out, err := adminReader(deps).lines(ctx, []serverlog.Line{line})
		if err != nil {
			return nil, err
		}
		return &LogLineOutput{Body: out[0]}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getLogFound",
		Method:      http.MethodGet,
		Path:        logPath + "/found",
		Summary:     "What detailed logging found (admin)",
		Description: "What the server's rules found in the log while detailed logging is on, or the last time it was. No AI reads the log.",
		Tags:        []string{"log"},
	}), func(ctx context.Context, _ *struct{}) (*LogFoundOutput, error) {
		if l == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		things, on, err := l.Found(ctx)
		if err != nil {
			return nil, err
		}
		found, err := adminReader(deps).found(ctx, things)
		if err != nil {
			return nil, err
		}
		return &LogFoundOutput{Body: LogFoundList{On: on, Found: found}}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "copyLogFound",
		Method:      http.MethodGet,
		Path:        logPath + "/found/copy",
		Summary:     "What detailed logging found, with its lines, to give to somebody else (admin)",
		Description: "The worst 20 things and the newest lines of each, as the log's key would read them: no person, a device by its kind and a machine by a stand-in for its name.",
		Tags:        []string{"log"},
	}), func(ctx context.Context, _ *struct{}) (*LogFoundCopyOutput, error) {
		if l == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		reader, err := keyReader(ctx, deps)
		if err != nil {
			return nil, err
		}
		things, on, err := l.Found(ctx)
		if err != nil {
			return nil, err
		}
		out := LogFoundCopy{On: on, Things: []LogFoundLines{}, More: len(things) > copiedThings}
		things = things[:min(len(things), copiedThings)]
		found, err := reader.found(ctx, things)
		if err != nil {
			return nil, err
		}
		for i, t := range things {
			// One more than there is room for says whether any are left out.
			room := min(copiedLines/len(things), copiedOfOne)
			lines, err := l.LinesOf(ctx, t, room+1)
			if err != nil {
				return nil, err
			}
			read, err := reader.lines(ctx, lines[:min(len(lines), room)])
			if err != nil {
				return nil, err
			}
			out.Things = append(out.Things, LogFoundLines{Found: found[i], Lines: read, More: len(lines) > room})
		}
		return &LogFoundCopyOutput{Body: out}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "downloadLog",
		Method:      http.MethodGet,
		Path:        logPath + "/download",
		Summary:     "The log's last hour as a text file (admin)",
		Description: "The lines as the log's key would read them: nobody is named in it.",
		Tags:        []string{"log"},
		Responses:   map[string]*huma.Response{"200": {Description: "Text", Content: map[string]*huma.MediaType{"text/plain": {}}}},
	}), func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
		if l == nil {
			return nil, logErr(serverlog.ErrStopped)
		}
		reader, err := keyReader(ctx, deps)
		if err != nil {
			return nil, err
		}
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			now := time.Now()
			hctx.SetHeader("Content-Type", "text/plain; charset=utf-8")
			hctx.SetHeader("Content-Disposition", `attachment; filename="watchmymedia-log-`+now.Format("2006-01-02-1504")+`.txt"`)
			w := bufio.NewWriter(hctx.BodyWriter())
			err := l.Since(ctx, now.Add(-time.Hour), func(lines []serverlog.Line) error {
				out, err := reader.lines(ctx, lines)
				if err != nil {
					return err
				}
				for _, line := range out {
					writeLogText(w, line)
				}
				return w.Flush()
			})
			if err != nil && ctx.Err() == nil {
				deps.Log.Error("the log's download failed", "err", err)
			}
		}}, nil
	})
}

// logReaderOp is adminOp for the route the log's key opens too: the same
// admins, or a request with the key from where an admin could make it,
// while its run of detailed logging is on.
func logReaderOp(api huma.API, deps Deps, op huma.Operation) huma.Operation {
	return guardedOp(api, op, func(ctx context.Context) error {
		k, ok := auth.LogKeyFrom(ctx)
		if !ok {
			return adminOnThisRequest(ctx)
		}
		if err := adminNetwork(ctx); err != nil {
			return err
		}
		if deps.ServerLog == nil {
			return nil
		}
		why, err := keyMayFollow(ctx, deps, k)
		if err == nil && why != "" {
			return huma.Error401Unauthorized(auth.LogKeyEnded)
		}
		return err
	})
}

// logErr is a refusal for what the kept log returned.
func logErr(err error) error {
	switch {
	case errors.Is(err, serverlog.ErrOff):
		return problem(http.StatusConflict, detailedLoggingOffType, "turn on detailed logging first")
	case errors.Is(err, serverlog.ErrReaders):
		return huma.Error429TooManyRequests(err.Error() + "; end one of them first")
	case errors.Is(err, serverlog.ErrStopped):
		return huma.Error503ServiceUnavailable(err.Error())
	case errors.Is(err, sql.ErrNoRows):
		return huma.Error404NotFound("that is no longer in the log")
	}
	return err
}

func logLevel(name string) slog.Level {
	switch name {
	case "info":
		return slog.LevelInfo
	case "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelDebug
}

func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warning"
	case l >= slog.LevelInfo:
		return "info"
	}
	return "debug"
}

func partNames(parts []logline.Part) []LogPart {
	names := make([]LogPart, len(parts))
	for i, p := range parts {
		names[i] = LogPart(p)
	}
	return names
}

// followed is a line of the reply that follows the log.
func followed(h huma.API) *huma.Schema {
	schemas := h.OpenAPI().Components.Schemas
	return &huma.Schema{OneOf: []*huma.Schema{schemas.Schema(reflect.TypeFor[LogLine](), true, ""), schemas.Schema(reflect.TypeFor[LogEnd](), true, "")}}
}

func logState(ctx context.Context, deps Deps) (*LogStateOutput, error) {
	if deps.ServerLog == nil {
		return nil, logErr(serverlog.ErrStopped)
	}
	s, err := deps.ServerLog.State(ctx)
	if err != nil {
		return nil, logErr(err)
	}
	out := LogState{Detailed: LogDetailed{Parts: partNames(serverlog.UsualParts)},
		Kept: LogKept{UsualDays: serverlog.UsualDays, UsualLines: serverlog.UsualLines, DetailedDays: serverlog.DetailedDays, DetailedLines: serverlog.DetailedLines}}
	if m := s.Mode; m != nil {
		out.Detailed = LogDetailed{On: true, Parts: partNames(m.Parts), Since: &m.Since, Until: &m.Until, Lines: s.Lines, Found: s.Found, AppsSending: s.Apps}
	}
	if r := s.Last; r != nil {
		out.LastRun = &LogRun{Parts: partNames(r.Parts), StartedAt: r.Started, EndedAt: r.Ended, Found: r.Found}
	}
	if deps.Auth != nil && s.Mode != nil {
		k, ok, err := deps.Auth.LogKey(ctx)
		if err != nil {
			return nil, err
		}
		if ok && k.Run == s.Mode.Run {
			out.Key = logKeyInfo(k)
		}
	}
	return &LogStateOutput{Body: out}, nil
}

func logKeyInfo(k auth.LogKey) *LogKeyInfo {
	i := &LogKeyInfo{Name: k.Name, Hint: k.Hint, MadeBy: k.By.Name, MadeAt: k.CreatedAt}
	if !k.LastUsedAt.IsZero() {
		i.LastUsedAt = &k.LastUsedAt
	}
	return i
}

// logWriteWithin is how long one write to a reader may take: a connection
// that takes nothing for that long is gone.
const logWriteWithin = 30 * time.Second

// follow writes the log to a reader until something ends it, and says what.
func follow(ctx context.Context, hctx huma.Context, deps Deps, reader *serverlog.Reader, in *FollowLogInput) {
	hctx.SetHeader("Content-Type", "application/x-ndjson; charset=utf-8")
	hctx.SetHeader("Cache-Control", "no-store")
	w := hctx.BodyWriter()
	var control *http.ResponseController
	if rw, ok := w.(http.ResponseWriter); ok {
		control = http.NewResponseController(rw)
		// The connection may be used again after this reply.
		defer func() { _ = control.SetWriteDeadline(time.Time{}) }()
	}
	send := func(write func(*json.Encoder) error) error {
		if control != nil {
			_ = control.SetWriteDeadline(time.Now().Add(logWriteWithin))
		}
		buf := bufio.NewWriter(w)
		enc := json.NewEncoder(buf)
		enc.SetEscapeHTML(false)
		if err := write(enc); err != nil {
			return err
		}
		if err := buf.Flush(); err != nil {
			return err
		}
		if control != nil {
			return control.Flush()
		}
		return nil
	}
	key, byKey := auth.LogKeyFrom(ctx)
	as, asErr := adminReader(deps), error(nil)
	if byKey {
		as, asErr = keyReader(ctx, deps)
	}
	f := serverlog.Follow{After: in.After, Part: logline.Part(in.Part)}
	f.Send = func(lines []serverlog.Line) error {
		if len(lines) == 0 {
			return send(func(*json.Encoder) error { _, err := w.Write([]byte("\n")); return err })
		}
		out, err := as.lines(ctx, lines)
		if err = cmp.Or(asErr, err); err != nil {
			return fmt.Errorf("%w: %w", serverlog.ErrNotRead, err)
		}
		return send(func(enc *json.Encoder) error {
			for _, line := range out {
				if err := enc.Encode(line); err != nil {
					return err
				}
			}
			return nil
		})
	}
	unknown := 0 // how many times in a row it couldn't be told
	f.Allowed = func(ctx context.Context) serverlog.Ending {
		if byKey {
			why, err := keyMayFollow(ctx, deps, key)
			if err == nil {
				unknown = 0
				return why
			}
			if unknown++; unknown >= keyLookups {
				return serverlog.Failed
			}
			return ""
		}
		if !deps.Net.Allowed(ctx) || !stillSignedIn(ctx, deps) {
			return serverlog.SignedOut
		}
		return ""
	}
	// Headers go out at once, so whoever asked sees that it follows.
	if control != nil {
		_ = control.Flush()
	}
	why, last := reader.Follow(ctx, f)
	_ = send(func(enc *json.Encoder) error {
		return enc.Encode(LogEnd{Ended: LogEnding(why), Text: logEndings[why], Last: last})
	})
}

// keyLookups is how many times in a row the log's key can't be looked up
// before its reader is let go: a database that is busy for a moment is no
// reason to, and one that can't say whether the key was ended is.
const keyLookups = 3

// keyMayFollow says why the log's key k no longer reads it, "" while it
// does, or that this can't be told now. A key reads during its own run of
// detailed logging alone, whether or not its row went with the run. The key
// is looked at first: a run is over before its key is deleted, so a key found
// gone because its run ended is told so, and not that somebody ended it.
func keyMayFollow(ctx context.Context, deps Deps, k auth.LogKey) (serverlog.Ending, error) {
	stands, err := deps.Auth.LogKeyStands(ctx, k)
	if m, on := deps.ServerLog.Mode(); !on || m.Run != k.Run {
		return serverlog.ModeEnded, nil
	}
	if !deps.Net.Allowed(ctx) { // as when admin settings away from home are turned off
		return serverlog.SignedOut, nil
	}
	if err == nil && !stands {
		return serverlog.KeyEnded, nil
	}
	return "", err
}

// logReader turns kept lines into what their reader is given: an admin, or
// with key whoever holds the log's key, who learns of nobody.
type logReader struct {
	deps Deps
	key  bool
	salt string // for what stands in for machines' names
}

func adminReader(deps Deps) logReader { return logReader{deps: deps} }

// keyReader reads as the log's key does. A machine has the same stand-in
// throughout a run of detailed logging, and another in the next, so nobody
// who guesses a name can tell from it whether they are right.
func keyReader(ctx context.Context, deps Deps) (logReader, error) {
	run, err := deps.Queries.LastLogRun(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		run.Salt, err = rand.Text(), nil
	}
	return logReader{deps: deps, key: true, salt: run.Salt}, err
}

func (r logReader) lines(ctx context.Context, lines []serverlog.Line) ([]LogLine, error) {
	var plays []string
	var users []int64
	for i := range lines {
		plays = append(plays, lines[i].Play)
		if !r.key && lines[i].User != 0 {
			users = append(users, lines[i].User)
		}
	}
	viewings, err := logPlays(ctx, r.deps, plays)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	if len(users) > 0 {
		rows, err := r.deps.Queries.ListLogPeople(ctx, unique(users))
		if err != nil {
			return nil, err
		}
		for _, p := range rows {
			names[p.ID] = p.Name
		}
	}
	machine := r.machine()
	out := make([]LogLine, len(lines))
	for i := range lines {
		l := &lines[i]
		o := LogLine{ID: l.ID, At: l.At, Level: levelName(l.Level), Part: LogPart(l.Part), Area: l.Area, Source: l.Source, Detailed: l.Detailed,
			Play: l.Play, Session: l.Session, Channel: logline.Marked(l.Channel, machine), Recording: logline.Marked(l.Recording, machine), Machine: l.Machine,
			Text: logline.Marked(l.Text, machine), Person: names[l.User]}
		if l.Data != "" {
			o.Data = json.RawMessage(logline.MarkedData(l.Data, machine))
		}
		if p, ok := viewings[l.Play]; ok {
			o.Device = deviceKind(p.DeviceProduct, p.DevicePlatform)
			if !r.key {
				o.Viewing = logViewing(p)
			}
		}
		if r.key && o.Machine != "" {
			o.Machine = r.standIn(o.Machine)
		}
		out[i] = o
	}
	return out, nil
}

// found is what was found as r's reader is given it.
func (r logReader) found(ctx context.Context, things []serverlog.Found) ([]LogFound, error) {
	var viewings map[string]db.ListLogPlaysRow
	if !r.key {
		plays := make([]string, len(things))
		for i := range things {
			plays[i] = things[i].Play
		}
		var err error
		if viewings, err = logPlays(ctx, r.deps, plays); err != nil {
			return nil, err
		}
	}
	machine := r.machine()
	out := make([]LogFound, len(things))
	for i := range things {
		t := &things[i]
		out[i] = LogFound{ID: t.ID, Kind: LogKind(t.Kind), Severity: string(t.Severity), Title: t.Title, Text: logline.Marked(t.Text, machine),
			FirstAt: t.First, LastAt: t.Last, Times: t.Times, Lines: t.Count(), Play: t.Play, Session: t.Session,
			Channel: logline.Marked(t.Channel, machine), Recording: logline.Marked(t.Recording, machine), Machine: t.Machine}
		if p, ok := viewings[t.Play]; ok {
			out[i].Viewing = logViewing(p)
		}
		if r.key && t.Machine != "" {
			out[i].Machine = r.standIn(t.Machine)
		}
	}
	return out, nil
}

// machine is what a machine whose name is marked in a text is called there,
// nil for its name.
func (r logReader) machine() func(name string) string {
	if r.key {
		return r.standIn
	}
	return nil
}

// standIn tells a machine from another without its name.
func (r logReader) standIn(name string) string {
	mac := hmac.New(sha256.New, []byte(r.salt))
	mac.Write([]byte(strings.ToLower(name)))
	return "machine-" + hex.EncodeToString(mac.Sum(nil)[:4])
}

func unique[T cmp.Ordered](of []T) []T { return slices.Compact(slices.Sorted(slices.Values(of))) }

// deviceWords are what apps, browsers and systems are called.
var deviceWords = func() map[string]bool {
	words := map[string]bool{}
	for w := range strings.FieldsSeq(`watchmymedia for on cast receiver web browser app tv
		android google chromecast fire vega ios ipados iphone ipad apple tvos samsung tizen lg webos xbox playstation mac macos windows linux chromeos
		chrome firefox safari edge opera curl`) {
		words[w] = true
	}
	return words
}()

// deviceVersion is a version in what a device says it is.
var deviceVersion = regexp.MustCompile(`^\d{1,5}(\.\d{1,5}){0,3}$`)

// deviceKind is what kind of device a play is on: its app, or its browser
// and system. An app says what it is itself, and could say anything to
// whoever reads the log: only words apps, browsers and systems go by are
// repeated.
func deviceKind(product, platform string) string {
	known := func(s string) bool {
		words := strings.Fields(s)
		return len(words) > 0 && len(words) <= 6 && !slices.ContainsFunc(words, func(w string) bool {
			return !deviceWords[strings.ToLower(w)] && !deviceVersion.MatchString(w)
		})
	}
	if product != "" && !known(product) {
		product = "another app"
	}
	if platform != "" && !known(platform) {
		platform = "another system"
	}
	switch {
	case product == "":
		return platform
	case platform == "" || strings.HasPrefix(product, "WatchMyMedia"):
		return product
	}
	return product + " on " + platform
}

// logPlays are the plays with these public IDs, those Activity keeps.
func logPlays(ctx context.Context, deps Deps, plays []string) (map[string]db.ListLogPlaysRow, error) {
	plays = slices.DeleteFunc(unique(plays), func(p string) bool { return p == "" })
	if len(plays) == 0 {
		return nil, nil
	}
	rows, err := deps.Queries.ListLogPlays(ctx, plays)
	if err != nil {
		return nil, err
	}
	found := make(map[string]db.ListLogPlaysRow, len(rows))
	for _, p := range rows {
		found[p.PublicID] = p
	}
	return found, nil
}

func logViewing(p db.ListLogPlaysRow) *LogViewing {
	return &LogViewing{PlayID: p.ID, GroupID: p.GroupID, Person: p.UserName, DeviceName: p.DeviceName, Type: p.ItemType, Title: p.Title,
		ShowTitle: p.ShowTitle, SeasonNumber: p.SeasonNumber, EpisodeNumber: p.EpisodeNumber}
}

// writeLogText writes a line as the download has it.
func writeLogText(w io.Writer, l LogLine) {
	var about strings.Builder
	for _, a := range []struct{ name, id string }{{"play", l.Play}, {"session", l.Session}, {"on", l.Device}} {
		if a.id != "" {
			about.WriteString(" " + a.name + "=" + a.id)
		}
	}
	text := l.Text
	if l.Source == logline.SourceMark {
		text = strings.TrimSpace("MARKED: " + text)
	}
	_, _ = fmt.Fprintf(w, "%d %s %-7s [%s/%s] %s%s\n", l.ID, l.At.Format("2006-01-02T15:04:05.000Z07:00"), strings.ToUpper(l.Level), l.Part, l.Area, text, about.String())
}
