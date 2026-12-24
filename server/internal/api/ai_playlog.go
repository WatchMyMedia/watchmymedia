package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/playlog"
)

// A play's own log lines in Activity, and Explain this play, for admins.
// With ai_matching.go this is the matching-and-play-log area's part of the
// API.
//
// The server keeps the lines it writes while serving a play, and the end
// of its converter's output, for as long as Activity keeps the play: that
// uses no AI and works with it off. Explain this play sends one play's
// record and lines to a model, with addresses, tokens, folder paths and
// the person's name taken out first, and keeps the answer with the play,
// so it is made once.

// PlayLogLine is one line the server wrote while serving a play.
type PlayLogLine struct {
	N      int64     `json:"n" doc:"The line's number in the play's log, from 1; an explanation points at lines by it."`
	At     time.Time `json:"at"`
	Area   string    `json:"area" example:"convert" doc:"What wrote it: play, decide, convert, seek, serve, quality or ffmpeg (the end of the converter's own output). A plain string."`
	Text   string    `json:"text" example:"run 2: first segment after 9.1 s (limit 6 s)" doc:"The line, with addresses as at home or away and paths cut to file names."`
	Marked bool      `json:"marked" doc:"The explanation points at this line."`
}

// PlayWait is one time the player waited for the server.
type PlayWait struct {
	PositionMs  int64  `json:"positionMs" doc:"Where in the title it waited."`
	WaitedMs    int64  `json:"waitedMs"`
	AfterSeekMs *int64 `json:"afterSeekMs,omitempty" required:"false" doc:"The position jumped to just before, when the wait followed a jump."`
}

// PlayExplanation is why a play went as it did, in plain words, made by a
// model from the play's own record and log lines.
type PlayExplanation struct {
	Summary  string        `json:"summary" doc:"What happened, a few sentences, as plain text. Made by AI."`
	Cause    string        `json:"cause" doc:"The likely cause."`
	Try      string        `json:"try" doc:"What to try."`
	NotCause string        `json:"notCause,omitempty" required:"false" doc:"What it was not, when the lines rule something out."`
	Lines    []int64       `json:"lines" nullable:"false" doc:"The numbers of the log lines that show it."`
	LinesIn  int64         `json:"linesIn" doc:"How many log lines it was made from."`
	MadeAt   time.Time     `json:"madeAt"`
	Key      *ai.StatusKey `json:"key,omitempty" required:"false" doc:"The key and model that made it."`
}

// PlayLog is a play's log lines, and its explanation when one was made.
type PlayLog struct {
	PlayID int64         `json:"playId"`
	Lines  []PlayLogLine `json:"lines" nullable:"false" doc:"In time order. Without all: the lines worth reading first, the marked ones among them."`
	Total  int64         `json:"total" doc:"Lines kept for the play; at most a few hundred are kept."`
	Waits  []PlayWait    `json:"waits" nullable:"false" doc:"Each time the player waited for the server, read from the lines."`
	// Explanation is kept with the play.
	Explanation *PlayExplanation `json:"explanation,omitempty" required:"false" doc:"The explanation kept with the play. Absent until explainPlay makes one."`
	Sends       string           `json:"sends" doc:"What Explain this play would send, in English, to follow \"It sends\": a phrase, with no full stop."`
	NotSent     string           `json:"notSent,omitempty" required:"false" example:"addresses, folder paths or the person's name" doc:"What it never sends, in English, to follow \"It never sends\": a phrase, with no full stop. An address goes as at home or away, and a folder path as the file's name."`
}

type PlayLogInput struct {
	ID  int64 `path:"id" doc:"The play, as HistoryRow.id."`
	All bool  `query:"all" required:"false" doc:"Every line kept, for Show all and for saving them as a file."`
}

type PlayLogOutput struct{ Body PlayLog }

// PlayExplained is the answer of explainPlay.
type PlayExplained struct {
	Explanation *PlayExplanation `json:"explanation,omitempty" required:"false" doc:"The explanation, now kept with the play."`
	Failure     *AIFailure       `json:"failure,omitempty" required:"false" doc:"Why none could be made. The log lines are unchanged, and nothing was kept."`
}

type PlayExplainedOutput struct{ Body PlayExplained }

type PlayIDInput struct {
	ID int64 `path:"id" doc:"The play, as HistoryRow.id."`
}

func registerPlayLog(h huma.API, deps Deps) {
	k := deps.AI.Matching.PlayLog
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getPlayLog",
		Method:      http.MethodGet,
		Path:        Prefix + "/history/plays/{id}/log",
		Summary:     "A play's own log lines (admin)",
		Description: "The lines the server wrote while serving the play and the end of its converter's output, kept as long as Activity keeps the play, with the explanation when one was made. Uses no AI. 404 for no such play. A play from before the server kept lines has none. From API level 44.",
		Tags:        []string{"activity"},
	}), func(ctx context.Context, in *PlayLogInput) (*PlayLogOutput, error) {
		if k == nil {
			if _, err := deps.Queries.GetPlayForLog(ctx, in.ID); err != nil {
				return nil, playErr(err)
			}
			return &PlayLogOutput{Body: PlayLog{PlayID: in.ID, Lines: []PlayLogLine{}, Waits: []PlayWait{}, Sends: ""}}, nil
		}
		l, err := k.Lines(ctx, in.ID, in.All)
		if err != nil {
			return nil, playErr(err)
		}
		out := PlayLog{PlayID: l.PlayID, Lines: make([]PlayLogLine, 0, len(l.Lines)), Total: l.Total, Waits: make([]PlayWait, 0, len(l.Waits)), Sends: l.Sends, NotSent: l.NotSent}
		for _, line := range l.Lines {
			out.Lines = append(out.Lines, PlayLogLine{N: line.N, At: line.At, Area: line.Area, Text: line.Text, Marked: line.Marked})
		}
		for _, w := range l.Waits {
			out.Waits = append(out.Waits, PlayWait(w))
		}
		if l.Explanation != nil {
			out.Explanation = playExplanation(l.Explanation)
		}
		return &PlayLogOutput{Body: out}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "explainPlay",
		Method:      http.MethodPost,
		Path:        Prefix + "/history/plays/{id}/explain",
		Summary:     "Explain a play from its log lines (admin)",
		Description: "Sends the play's record, the file's format, the kind of device and the play's log lines to a model, on the acting admin's own key if they have one, else the server's; addresses become at home or away, tokens and query strings are dropped, paths are cut to file names and the person's name is left out. The answer is kept with the play, so it is made once: asking again returns the one kept. A call that fails is a failure in the reply, not an error. 403 ai-unavailable while the acting admin has no Why a play stuttered; 404 for no such play; 409 for a play with no log lines. From API level 44.",
		Tags:        []string{"activity"},
		Metadata:    map[string]any{asksAI: true},
	}), func(ctx context.Context, in *PlayIDInput) (*PlayExplainedOutput, error) {
		p, err := aiPerson(ctx)
		if err != nil {
			return nil, err
		}
		if k == nil {
			if _, err := deps.Queries.GetPlayForLog(ctx, in.ID); err != nil {
				return nil, playErr(err)
			}
			return nil, huma.Error409Conflict(playlog.NoLinesWords)
		}
		e, err := k.Explain(ctx, in.ID, p)
		if err != nil {
			if errors.Is(err, playlog.ErrNoLines) {
				return nil, huma.Error409Conflict(playlog.NoLinesWords)
			}
			if errors.Is(err, playlog.ErrNotFound) {
				return nil, playErr(err)
			}
			f, err := aiOutcome(err)
			if err != nil {
				return nil, err
			}
			return &PlayExplainedOutput{Body: PlayExplained{Failure: f}}, nil
		}
		return &PlayExplainedOutput{Body: PlayExplained{Explanation: playExplanation(e)}}, nil
	})
}

// playErr words a play that couldn't be read: 404 for none.
func playErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, playlog.ErrNotFound) {
		return huma.Error404NotFound("play not found")
	}
	return err
}

func playExplanation(e *playlog.Explanation) *PlayExplanation {
	lines := e.Lines
	if lines == nil {
		lines = []int64{}
	}
	return &PlayExplanation{Summary: e.Summary, Cause: e.Cause, Try: e.Try, NotCause: e.NotCause, Lines: lines, LinesIn: e.LinesIn, MadeAt: e.MadeAt, Key: e.Key}
}
