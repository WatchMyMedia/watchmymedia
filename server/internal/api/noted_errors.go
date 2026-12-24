package api

import (
	"errors"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/logline"
)

// noted is an answer that says, for its request's line in the log, what
// became of the request (logline.CodeKey). Its status alone doesn't: a
// server asked for one play too many hasn't failed, and nor has one whose
// questions another service didn't answer. Whoever asked sees no difference.
type noted struct {
	*huma.ErrorModel
	code, why string
}

func (n *noted) Unwrap() error { return n.ErrorModel }

func note(err huma.StatusError, code, why string) error {
	m, ok := errors.AsType[*huma.ErrorModel](err)
	if !ok {
		return err
	}
	return &noted{m, code, why}
}

// otherService is err for a request another service failed: which, by what
// it is and never by its address.
func otherService(service string, err huma.StatusError) error {
	return note(err, logline.CodeServiceFailed, service)
}

// noRoom is err for a play or a channel there is no room for, and why.
func noRoom(why string, err huma.StatusError) error { return note(err, logline.CodeRefused, why) }

// serverFailed is err for a 503 that isn't "not now" or "not set up" but the
// server failing (answerCode).
func serverFailed(err huma.StatusError) error { return note(err, logline.CodeAnswerFailed, "") }

// noteAnswer has a request's line say what its answer does (noted). Every
// answer passes here on its way out.
func noteAnswer(ctx huma.Context, _ string, v any) (any, error) {
	n, ok := v.(*noted)
	if !ok {
		return v, nil
	}
	logline.BecauseOf(ctx.Context(), n.code, n.why)
	return n.ErrorModel, nil
}
