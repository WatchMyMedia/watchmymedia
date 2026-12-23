package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/serverlog"
)

// routeParts is the part of the server each route belongs to, by its
// pattern. New fills it before the router serves anything.
type routeParts map[string]logline.Part

// add puts the routes that have no part yet in p.
func (rp routeParts) add(r chi.Routes, p logline.Part) {
	_ = chi.Walk(r, func(_, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if _, ok := rp[route]; !ok {
			rp[route] = p
		}
		return nil
	})
}

// of is the part of the route a request was for.
func (rp routeParts) of(pattern string) logline.Part {
	if p, ok := rp[pattern]; ok {
		return p
	}
	return logline.Everything
}

// noteRequest has what the server learns of a request kept with it, for all
// that is logged about it (logline.Request): it is outside whatever logs.
// With nobody to sign in, everybody is known.
func noteRequest(known bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, _ := logline.ForRequest(r.Context())
			if known {
				logline.Known(ctx)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// noteKnown is inside the sign-in check, and notes that a request passed it.
// One for a route that needs no sign-in may come here without.
func noteKnown(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, user := auth.UserFrom(r.Context())
		if _, key := auth.LogKeyFrom(r.Context()); user || key {
			logline.Known(r.Context())
		}
		next.ServeHTTP(w, r)
	})
}

// requestLog are one part's request loggers. The log shows no difference;
// the kept log (internal/serverlog) keeps a usual request always, or a few
// of many that ended alike, and a detailed one, an ordinary request's, only
// while detailed logging covers its part.
type requestLog struct{ usual, detailed *slog.Logger }

// requestLogger logs every request at Info, except the media a player
// fetches many times a minute (HLS segments and playlists, file streams,
// artwork), which are logged at Debug unless they fail.
func requestLogger(log *slog.Logger, parts routeParts) func(http.Handler) http.Handler {
	logs := map[logline.Part]requestLog{}
	for _, p := range logline.Parts {
		logs[p] = requestLog{logline.In(log, logline.Scope{Part: p, Area: logline.AreaRequest, Few: true}),
			logline.In(log, logline.Scope{Part: p, Area: logline.AreaRequest, Detailed: true})}
	}
	alone := logline.Alone(log)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			took, path := time.Since(start), r.URL.Path
			status := answered(r, ww.Status())
			failed := status >= http.StatusBadRequest && status != statusClientClosedRequest
			slow := took >= serverlog.SlowAnswer && !takesItsTime(r)
			level := slog.LevelInfo
			if !failed && mediaRoute(path) {
				level = slog.LevelDebug
			}
			at := routeOf(r.Context(), r.Method, path)
			part := logs[parts.of(at.pattern)]
			log := part.detailed
			switch {
			case failed, slow:
				log = part.usual
			case r.Method == http.MethodGet && (path == logPath || strings.HasPrefix(path, logPath+"/")):
				// Reading the kept log adds nothing to it.
				log = alone
			}
			if !log.Enabled(r.Context(), level) {
				return
			}
			attrs := []slog.Attr{
				slog.String("method", r.Method),
				{Key: "path", Value: at.value()},
				slog.String("ip", clientIP(r)),
				slog.Int("status", status),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Duration("dur", took.Round(time.Microsecond)),
				slog.String("req_id", middleware.GetReqID(r.Context())),
			}
			if s := playSession(path); s != "" {
				attrs = append(attrs, slog.String("session", s))
			}
			if code, why := answerCode(logline.RequestOf(r.Context()), status, slow); code != "" {
				attrs = append(attrs, slog.String(logline.CodeKey, code))
				if why != "" {
					attrs = append(attrs, slog.String(serverlog.WhyKey, why))
				}
			}
			log.LogAttrs(r.Context(), level, "http", attrs...)
		})
	}
}

// statusClientClosedRequest is nginx's 499: the client went away before the
// answer, so nobody reads it. The request log shows it in place of a 500.
const statusClientClosedRequest = 499

// answered is the status a request ended with: that of its answer, unless
// the client went away first and nobody read it. A player drops what it
// asked for each time somebody seeks, and what the server then can't finish
// is no failure, whichever route it was and whatever it wrote.
func answered(r *http.Request, status int) int {
	switch {
	case status != 0 && status < http.StatusBadRequest:
		return status
	case r.Context().Err() != nil:
		return statusClientClosedRequest
	case status == 0: // a handler that wrote nothing
		return http.StatusOK
	}
	return status
}

// answerCode is what a request's line says became of it, for the rules that
// look for what went wrong, and why. What the answer said of itself comes
// first (noted). Of the others a 502 is another service's failure, and a 503
// is one the server gives on purpose: it is busy, or something isn't set up.
func answerCode(q *logline.Request, status int, slow bool) (code, why string) {
	switch {
	case status == statusClientClosedRequest:
	case q != nil && q.Code != "":
		return q.Code, q.Why
	case status == http.StatusBadGateway:
		return logline.CodeServiceFailed, ""
	case status == http.StatusServiceUnavailable:
	case status >= http.StatusInternalServerError:
		return logline.CodeAnswerFailed, ""
	}
	if slow {
		return logline.CodeAnswerSlow, ""
	}
	return "", ""
}

// takesItsTime reports whether a request may well take long: it stays open,
// sends a whole file, asks to be answered once something has happened, or
// is a question an AI thinks about.
func takesItsTime(r *http.Request) bool {
	p := r.URL.Path
	return unbuffered(p) || r.URL.Query().Has("waitMs") || p == Prefix+"/ask" || strings.HasPrefix(p, Prefix+"/ask/") ||
		strings.HasSuffix(p, "/recap") || strings.HasSuffix(p, "/questions")
}

// playSession is the playback or Live TV session a request for its media or
// its state is about, "" for any other.
func playSession(path string) string {
	rest, ok := strings.CutPrefix(path, Prefix+"/playback/")
	if !ok {
		if rest, ok = strings.CutPrefix(path, Prefix+"/live-tv/sessions/"); !ok {
			return ""
		}
	}
	session, _, _ := strings.Cut(rest, "/")
	if !isSessionID(session) {
		return "" // a route of its own, as /playback/plans is
	}
	return session
}

// isSessionID reports whether s is made as sessions' IDs are, in hex.
func isSessionID(s string) bool {
	return len(s) >= 16 && strings.Trim(s, "0123456789abcdef-") == ""
}

// requestPath is a request's path, and the route it was for.
type requestPath struct {
	path, pattern string
	params        chi.RouteParams
}

// routeOf is the route a request was for: the one that served it, or, when
// it was refused before any did, the one that would have.
func routeOf(ctx context.Context, method, path string) requestPath {
	at := requestPath{path: path}
	rc := chi.RouteContext(ctx)
	if rc == nil {
		return at
	}
	if at.pattern = rc.RoutePattern(); at.pattern == "" && rc.Routes != nil {
		would := chi.NewRouteContext()
		at.pattern, rc = rc.Routes.Find(would, method, path), would
	}
	at.params = rc.URLParams
	return at
}

// value is the path for the log, which shows it whole.
func (p requestPath) value() slog.Value { return logline.As(p.path, p.kept) }

// kept is what a kept line has of the path: its route, with the numbers and
// the names of a play's own files filled in. The other things a path holds,
// such as a code or a sign-in's ID, are nobody's to read later.
func (p requestPath) kept() string {
	kept := p.pattern
	if kept == "" || strings.HasSuffix(kept, "*") {
		return routeStart(p.path)
	}
	media := playSession(p.path) != ""
	for i, name := range p.params.Keys {
		v := p.params.Values[i]
		if number := v != "" && strings.Trim(v, "0123456789") == ""; number || media && name == "name" {
			kept = strings.Replace(kept, "{"+name+"}", logline.Clean(v), 1)
		}
	}
	return kept
}

// routeStart is the first folder of a path that is no route of the API's:
// one of the web app's files or pages, or nothing here at all.
func routeStart(path string) string {
	first, rest, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	first = "/" + logline.Clean(first)
	if rest != "" {
		first += "/…"
	}
	return first
}

// logBy writes a line about what u did, with who and from where. Somebody
// signing in is known from here on.
func logBy(ctx context.Context, log *slog.Logger, level slog.Level, msg string, u auth.User, args ...any) {
	logline.Known(ctx)
	ip, network := clientForLog(ctx)
	log.Log(ctx, level, msg, append([]any{"user", u.Name, "user_id", u.ID, "ip", ip, "network", network}, args...)...)
}

// clientForLog is the client's address and network class, or none for a
// client behind a proxy the server doesn't trust (netguard.ClientIP).
func clientForLog(ctx context.Context) (ip, network string) {
	i, _ := netguard.From(ctx)
	return netguard.ClientIP(ctx), netguard.Classify(i.Client())
}
