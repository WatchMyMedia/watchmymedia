package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type ctxKey struct{}

type sessionKey struct{}

// SessionTokenFrom returns the session token the request authenticated
// with, if it used one (not a media token).
func SessionTokenFrom(ctx context.Context) (string, bool) {
	t, ok := ctx.Value(sessionKey{}).(string)
	return t, ok
}

// SessionKeyFrom is the stored key of the session the request
// authenticated with (sessions.token_hash, never the token itself), for
// rows that end with the session, as a browser's Web Push subscription
// does.
func SessionKeyFrom(ctx context.Context) (string, bool) {
	t, ok := SessionTokenFrom(ctx)
	if !ok {
		return "", false
	}
	return hashToken(t), true
}

// MediaTokenFromContext returns the media token the request authenticated
// with, if it used one, so playlists can pass it on to their segments.
func MediaTokenFromContext(ctx context.Context) (string, bool) {
	t, ok := ctx.Value(mediaKey{}).(string)
	return t, ok
}

type mediaKey struct{}

type castKey struct{}

// CastTokenFromContext returns the cast token the request authenticated
// with, if it used one, so the cast token route can renew it.
func CastTokenFromContext(ctx context.Context) (string, bool) {
	t, ok := ctx.Value(castKey{}).(string)
	return t, ok
}

// UserFrom returns the authenticated user placed on the context by Middleware.
func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// WithUser is for tests and internal callers.
func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// Middleware authenticates every request except those exempt returns true
// for. A request's token is its Authorization: Bearer header's or, without
// that header, its cookie's (TokenFrom): a bad bearer token is refused,
// never made good by a cookie. GET and HEAD requests to media paths
// (mediaPath true) may instead carry a media token in the access_token
// query parameter; session tokens are never read from URLs.
// A cast token works on the routes castRoute allows (nil allows none), as a
// bearer token or, on media paths, in access_token. An offline token works
// only on the routes of its own download record: offlineRoute names the
// record a path belongs to (nil names none). mediaPath must not match
// offline routes, so media and cast tokens never open them. A log key works
// only as a bearer token on the routes logRoute allows (nil allows none),
// with no account (LogKeyFrom), and is refused everywhere else, the routes
// that need no sign-in included. refused, when
// set, is what an API request whose session token signs nobody in is told
// in place of the plain 401: the problem to send, or nil for the plain one.
func (s *Service) Middleware(exempt, mediaPath func(path string) bool, castRoute func(method, path string) bool, offlineRoute func(path string) (string, bool),
	logRoute func(method, path string) bool, refused func(ctx context.Context, token string) any) func(http.Handler) http.Handler {
	castOK := func(r *http.Request) bool { return castRoute != nil && castRoute(r.Method, r.URL.Path) }
	// offline authenticates an offline token on its own record's routes.
	offline := func(ctx context.Context, r *http.Request, token string) (User, context.Context, error) {
		if offlineRoute == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			return User{}, ctx, ErrUnauthenticated
		}
		record, ok := offlineRoute(r.URL.Path)
		if !ok {
			return User{}, ctx, ErrUnauthenticated
		}
		user, id, err := s.AuthenticateOffline(ctx, token)
		if err != nil {
			return User{}, ctx, err
		}
		if id != record {
			return User{}, ctx, ErrBadOfflineToken
		}
		return user, context.WithValue(ctx, offlineKey{}, Offline{Record: id, Token: token}), nil
	}
	refuse := func(w http.ResponseWriter, status int, p any) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(p)
	}
	unauthorized := func(w http.ResponseWriter, p any) { refuse(w, http.StatusUnauthorized, p) }
	plain := func(detail string) map[string]any {
		return map[string]any{"title": "Unauthorized", "status": http.StatusUnauthorized, "detail": detail}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if token, bearer := BearerToken(r); bearer && IsLogKey(token) {
				if logRoute == nil || !logRoute(r.Method, r.URL.Path) {
					unauthorized(w, plain("this key reads the server's log and nothing else"))
					return
				}
				key, err := s.AuthenticateLogKey(r.Context(), token)
				if errors.Is(err, ErrUnauthenticated) {
					unauthorized(w, plain("this key has ended; an admin makes a new one while detailed logging is on"))
					return
				}
				if err != nil { // the key may be good: don't say it isn't
					refuse(w, http.StatusServiceUnavailable, map[string]any{"title": "Service Unavailable", "status": http.StatusServiceUnavailable, "detail": "the key could not be checked; try again in a moment"})
					return
				}
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), logKeyKey{}, key)))
				return
			}
			// Attach the user whenever the token is good, even on public
			// routes, so /auth/status can report who is signed in.
			ctx := r.Context()
			var user User
			var err error
			// session is the session token the request came with, if any.
			var session string
			if token := TokenFrom(r); token != "" && IsOfflineToken(token) {
				user, ctx, err = offline(ctx, r, token)
			} else if token != "" && IsCastToken(token) {
				err = ErrUnauthenticated
				if castOK(r) {
					user, err = s.AuthenticateCast(ctx, token)
					ctx = context.WithValue(ctx, castKey{}, token)
					if mediaPath(r.URL.Path) {
						ctx = context.WithValue(ctx, mediaKey{}, token)
					}
				}
			} else if token != "" {
				var slid bool
				session = token
				user, slid, err = s.authenticate(ctx, token)
				ctx = context.WithValue(ctx, sessionKey{}, token)
				// The cookie's Max-Age dates from when it was last sent: send
				// it again when the session's expiry slides, or a browser in
				// daily use is signed out when the first cookie runs out.
				// A bearer request never touches the cookie.
				if _, bearer := BearerToken(r); slid && !bearer {
					s.SetCookie(ctx, w, token)
				}
			} else if mt := MediaTokenFrom(r); mt != "" && IsOfflineToken(mt) {
				user, ctx, err = offline(ctx, r, mt)
			} else if mt != "" && mediaPath(r.URL.Path) {
				// Playlists pass whichever token fetched them on to their segments.
				if IsCastToken(mt) {
					err = ErrUnauthenticated
					if castOK(r) {
						user, err = s.AuthenticateCast(ctx, mt)
						ctx = context.WithValue(ctx, castKey{}, mt)
					}
				} else if r.Method == http.MethodGet || r.Method == http.MethodHead {
					user, err = s.AuthenticateMedia(ctx, mt)
				} else {
					// A media token fetches media; it never starts,
					// changes or stops a play.
					err = ErrUnauthenticated
				}
				ctx = context.WithValue(ctx, mediaKey{}, mt)
			} else {
				err = ErrUnauthenticated
			}
			if err != nil {
				if exempt(r.URL.Path) {
					next.ServeHTTP(w, r)
					return
				}
				if strings.HasPrefix(r.URL.Path, "/api/") {
					var p any = plain("sign in required")
					if refused != nil && session != "" && errors.Is(err, ErrUnauthenticated) {
						if said := refused(ctx, session); said != nil {
							p = said
						}
					}
					unauthorized(w, p)
					return
				}
				next.ServeHTTP(w, r) // the SPA shell handles its own sign-in screen
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(ctx, user)))
		})
	}
}
