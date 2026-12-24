package api

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/serverlog"
)

// routeTable is what the request log knows of the routes, by their patterns.
// New fills it before the router serves anything.
type routeTable map[string]*route

// route is one pattern's: the part of the server it belongs to, how long an
// answer to each method may take, and whether a GET of it only looks: one
// that goes well adds nothing to the kept log.
type route struct {
	part  logline.Part
	takes map[string]takes
	looks bool
}

// askedOften marks an operation, in the API's description too, that a page
// of the web app asks again on a timer for as long as it is open, wherever
// in the app that is. The kept log has no line of one that goes well: a page
// left open would otherwise fill the log it may be showing with its own
// questions. The web's tests hold what its pages ask to these marks.
const askedOften = "x-asked-often"

// oftenAsked is op marked askedOften.
func oftenAsked(op huma.Operation) huma.Operation {
	op.Extensions = map[string]any{askedOften: true}
	return op
}

// takes says of an operation when its answer may well take long.
type takes int

const (
	soon    takes = iota
	asAsked       // once something has happened, when asked to wait for it (waitMs)
	long          // always: it sends a whole file, stays open or asks an AI
)

// asksAI marks an operation that answers with what an AI makes of it.
const asksAI = "wmm.asksAI"

// waitMs is the parameter by which a client asks to be answered only once
// something has happened.
const waitMs = "waitMs"

// add puts the routes that have no part yet in p.
func (rt routeTable) add(r chi.Routes, h huma.API, p logline.Part) {
	_ = chi.Walk(r, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		at := rt[pattern]
		if at == nil {
			at = &route{part: p, takes: map[string]takes{}}
			rt[pattern] = at
		}
		if op := apiOperation(h, method, pattern); op != nil {
			at.takes[method] = operationTakes(op)
			if method == http.MethodGet {
				at.looks = op.Extensions[askedOften] == true || pattern == logPath || strings.HasPrefix(pattern, logPath+"/")
			}
		}
		return nil
	})
}

// apiOperation is the API's operation of a method and a route, nil for a route
// with a handler of its own.
func apiOperation(h huma.API, method, pattern string) *huma.Operation {
	item := h.OpenAPI().Paths[pattern]
	if item == nil {
		return nil
	}
	for _, op := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Head, item.Patch, item.Options} {
		if op != nil && op.Method == method {
			return op
		}
	}
	return nil
}

// operationTakes reads it off the operation: one whose answer is no JSON
// streams it or sends a file. An empty answer has a status that says so.
func operationTakes(op *huma.Operation) takes {
	if op.Metadata[asksAI] == true {
		return long
	}
	for status, res := range op.Responses {
		if strings.HasPrefix(status, "2") && (status == "200" || len(res.Content) > 0) && res.Content["application/json"] == nil {
			return long
		}
	}
	if slices.ContainsFunc(op.Parameters, func(p *huma.Param) bool { return p.Name == waitMs }) {
		return asAsked
	}
	return soon
}

// part is the part of the route a request was for.
func (rt routeTable) part(pattern string) logline.Part {
	if at := rt[pattern]; at != nil {
		return at.part
	}
	return logline.Everything
}

// onlyLooks reports whether a request adds nothing to the kept log when it
// goes well: it reads that log, or is one an open page asks often.
func (rt routeTable) onlyLooks(method, pattern string) bool {
	at := rt[pattern]
	return at != nil && at.looks && method == http.MethodGet
}

// takesItsTime reports whether the answer to a request may well take long.
// What is read from a route with a handler of its own is a file: only the
// API's operations are known to be anything else.
func (rt routeTable) takesItsTime(pattern string, r *http.Request) bool {
	at := rt[pattern]
	if at == nil {
		return true
	}
	switch how, known := at.takes[r.Method]; {
	case !known:
		return r.Method == http.MethodGet || r.Method == http.MethodHead
	case how == asAsked:
		return r.URL.Query().Has(waitMs)
	default:
		return how == long
	}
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
// of many that ended alike, a detailed one, an ordinary request's, only
// while detailed logging covers its part, and one alone never.
type requestLog struct{ usual, detailed, alone *slog.Logger }

// of is the logger of a request by whether it only looks and how it went.
func (l requestLog) of(looks, failed, slow bool) *slog.Logger {
	switch {
	case failed, slow:
		return l.usual
	case looks:
		return l.alone
	}
	return l.detailed
}

// requestLogger logs every request at Info, except the media a player
// fetches many times a minute (HLS segments and playlists, file streams,
// artwork), which are logged at Debug unless they fail.
func requestLogger(log *slog.Logger, routes routeTable) func(http.Handler) http.Handler {
	logs, alone := map[logline.Part]requestLog{}, logline.Alone(log)
	for _, p := range logline.Parts {
		logs[p] = requestLog{logline.In(log, logline.Scope{Part: p, Area: logline.AreaRequest, Few: true}),
			logline.In(log, logline.Scope{Part: p, Area: logline.AreaRequest, Detailed: true}), alone}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			took, path := time.Since(start), r.URL.Path
			status := answered(r, ww.Status())
			failed := status >= http.StatusBadRequest && status != statusClientClosedRequest
			at := routeOf(r.Context(), r.Method, path)
			slow := took >= serverlog.SlowAnswer && !routes.takesItsTime(at.pattern, r)
			level := slog.LevelInfo
			if !failed && mediaRoute(path) {
				level = slog.LevelDebug
			}
			log := logs[routes.part(at.pattern)].of(routes.onlyLooks(r.Method, at.pattern), failed, slow)
			if !log.Enabled(r.Context(), level) {
				return
			}
			attrs := []slog.Attr{
				{Key: "method", Value: methodOf(r)},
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
					attrs = append(attrs, slog.Attr{Key: serverlog.WhyKey, Value: logline.Own(why)})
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
	return len(s) >= 16 && len(s) <= 64 && strings.Trim(s, "0123456789abcdef-") == ""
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

// noRoute is what a kept line has in place of a path the server has nothing
// at: whoever asked made it up, and it can be a sentence for whoever reads
// the log.
const noRoute = "(no such route)"

var (
	// anID is a number the server gave something.
	anID = regexp.MustCompile(`^\d{1,19}$`)
	// mediaName is how the server calls the files of a play or a channel: its
	// playlists, and their segments by number.
	mediaName = regexp.MustCompile(`^(?:(?:master|index|live|video|audio|init|iframes|low|high|sub|segment|seg)\d{0,12}|[a-z]\d{1,12}|\d{1,12})` +
		`(?:-(?:(?:init|segment|seg)\d{0,12}|[a-z]\d{1,12}|\d{1,12})){0,3}\.(?:m3u8|m4s|mp4|ts|vtt)$`)
)

// kept is what a kept line has of the path: its route, with the numbers and
// the names of a play's own files filled in. The other things a path holds,
// such as a code or a sign-in's ID, are nobody's to read later.
func (p requestPath) kept() string {
	if p.pattern == "" {
		return noRoute
	}
	kept := p.pattern
	for i, name := range p.params.Keys {
		if v := p.params.Values[i]; anID.MatchString(v) || name == "name" && mediaName.MatchString(v) {
			kept = strings.Replace(kept, "{"+name+"}", v, 1)
		}
	}
	return kept
}

// methodOf is a request's method, which can be any word: one that is none
// of the usual isn't kept.
func methodOf(r *http.Request) slog.Value {
	return logline.As(r.Method, func() string {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
			return r.Method
		}
		return "(another)"
	})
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
