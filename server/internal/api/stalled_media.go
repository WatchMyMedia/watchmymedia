package api

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/stallreset"
)

// stalledMediaAfter is how long the bytes of a playlist or segment may sit
// unacknowledged before its connection is reset. Players read these to the
// end as fast as they arrive, and on a working network, a slow one
// included, some of them move every second; players give up on a silent
// read only after 30 to 45 s, which drains their buffer and makes
// Automatic quality step down.
const stalledMediaAfter = 10 * time.Second

// stallWatched reports whether r asks for a file playback's or a Live TV
// session's playlists and segments. Direct streams are not watched: a
// player with a full buffer stops reading one on purpose. Downloads for
// offline viewing aren't either: the system may pause one in the
// background, and nobody is waiting on it.
func stallWatched(r *http.Request) bool {
	return r.Method == http.MethodGet && (strings.HasPrefix(r.URL.Path, Prefix+"/playback/") || liveMediaPath(r.URL.Path))
}

// resetStalledMedia resets the connection of a watched response whose bytes
// stop reaching the player for after, so the player asks again at once on a
// new connection (internal/stallreset). The response then waits, after its
// handler, until the player has acknowledged all of it, which on a local
// network takes milliseconds.
func resetStalledMedia(log *slog.Logger, after time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !stallWatched(r) {
				next.ServeHTTP(w, r)
				return
			}
			watch := stallreset.Start(r.Context(), after, func(s stallreset.Stall) {
				part := logline.Playback
				if liveMediaPath(r.URL.Path) {
					part = logline.LiveTV
				}
				attrs := append([]any{logline.CodeKey, logline.CodeStalled, "session", playSession(r.URL.Path), "path", r.URL.Path, "client", clientIP(r), "queued_bytes", s.Queued, "idle_s", s.Idle.Seconds()}, s.Detail...)
				logline.In(log, logline.Scope{Part: part}).WarnContext(r.Context(), "reset a stalled media connection", attrs...)
			})
			if watch == nil {
				next.ServeHTTP(w, r)
				return
			}
			defer watch.Finish()
			next.ServeHTTP(w, r)
			// Hand the kernel what is still buffered, so the watch
			// sees the whole response out.
			_ = http.NewResponseController(w).Flush()
		})
	}
}
