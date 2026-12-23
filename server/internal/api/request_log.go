package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"watchmymedia/server/internal/logline"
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

// requestLog are one part's request loggers. The log shows no difference;
// the kept log (internal/serverlog) keeps a usual request always, and a
// detailed one, an ordinary request's, only while detailed logging covers
// its part.
type requestLog struct{ usual, detailed *slog.Logger }

// requestLogger logs every request at Info, except the media a player
// fetches many times a minute (HLS segments and playlists, file streams,
// artwork), which are logged at Debug unless they fail.
func requestLogger(log *slog.Logger, parts routeParts) func(http.Handler) http.Handler {
	logs := map[logline.Part]requestLog{}
	for _, p := range logline.Parts {
		logs[p] = requestLog{logline.In(log, logline.Scope{Part: p, Area: logline.AreaRequest}),
			logline.In(log, logline.Scope{Part: p, Area: logline.AreaRequest, Detailed: true})}
	}
	alone := logline.Alone(log)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			took, path := time.Since(start), r.URL.Path
			failed := ww.Status() >= http.StatusBadRequest
			level := slog.LevelInfo
			if !failed && mediaRoute(path) {
				level = slog.LevelDebug
			}
			part := logs[parts.of(chi.RouteContext(r.Context()).RoutePattern())]
			log := part.detailed
			switch {
			case failed, took >= serverlog.SlowAnswer && !unbuffered(path):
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
				{Key: "path", Value: pathValue(r.Context(), path)},
				slog.String("ip", clientIP(r)),
				slog.Int("status", ww.Status()),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Duration("dur", took.Round(time.Microsecond)),
				slog.String("req_id", middleware.GetReqID(r.Context())),
			}
			if s := playSession(path); s != "" {
				attrs = append(attrs, slog.String("session", s))
			}
			log.LogAttrs(r.Context(), level, "http", attrs...)
		})
	}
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

// pathValue is a request's path for the log, which shows it whole. A kept
// line shows its route, with the numbers and the names of a play's own
// files filled in: the other things a path holds, such as a code or a
// sign-in's ID, are nobody's to read later.
func pathValue(ctx context.Context, path string) slog.Value {
	rc := chi.RouteContext(ctx)
	if rc == nil {
		return logline.As(path, routeStart(path))
	}
	kept := rc.RoutePattern()
	if kept == "" || strings.HasSuffix(kept, "*") {
		return logline.As(path, routeStart(path))
	}
	media := playSession(path) != ""
	for i, name := range rc.URLParams.Keys {
		v := rc.URLParams.Values[i]
		if number := v != "" && strings.Trim(v, "0123456789") == ""; number || media && name == "name" {
			kept = strings.Replace(kept, "{"+name+"}", logline.Clean(v), 1)
		}
	}
	return logline.As(path, kept)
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
