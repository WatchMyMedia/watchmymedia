package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"watchmymedia/server/internal/logline"
)

// logPanics has chi's Recoverer, inside it, log a handler's panic as an
// error, with the request and the stack. On its own Recoverer prints the
// stack to standard error, which the log keeps with no time or level: a
// search for errors missed a play that had locked up (2026-12-22), and
// nothing said which request it was, since a request's own line is written
// after its handler returns.
func logPanics(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, middleware.WithLogEntry(r, panicLog{log, r}))
		})
	}
}

// panicLog is the log entry Recoverer finds in a request's context.
type panicLog struct {
	log *slog.Logger
	r   *http.Request
}

// Panic logs v, which the request's handler panicked with. The path has no
// query string, as in the request's own line.
func (p panicLog) Panic(v any, stack []byte) {
	p.log.ErrorContext(p.r.Context(), "request panicked", logline.CodeKey, logline.CodeAnswerFailed, "method", methodOf(p.r), "path", routeOf(p.r.Context(), p.r.Method, p.r.URL.Path).value(), "panic", v, "req_id", middleware.GetReqID(p.r.Context()), "stack", logline.Own(string(stack)))
}

// Write is for chi's own request log, which requestLogger stands in for.
func (panicLog) Write(int, int, http.Header, time.Duration, any) {}
