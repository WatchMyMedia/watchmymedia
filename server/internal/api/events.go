package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/livetv/guide"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/plexsync"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/trickplay"
	"watchmymedia/server/internal/workers"
)

// keepAliveEvery is how often the event stream sends a comment line, which
// keeps proxies from closing an idle stream and which clients ignore. Only
// the connect ping is an event: the phone and TV apps up to 0.4.1 refetch
// what they show on every ping after their first.
const keepAliveEvery = 15 * time.Second

// sessionsChangedEvent is a bus event that never reaches clients: some of
// a user's sessions were signed out, so the user's open event streams check
// their own session at once rather than at the next keep-alive.
const sessionsChangedEvent = "auth.sessions"

type sessionsChanged struct{}

// adminEvents reach admins only, whoever they are published to: scan and
// match progress name the file being read, and a file's path names its
// title, which a person with limits may not be able to see.
var adminEvents = map[string]bool{"scan.progress": true, "match.progress": true, MatchRunChangedEvent: true, workers.ChangedEvent: true, LogChangedEvent: true,
	DeleteProgressEvent: true, DeleteFinishedEvent: true}

func publishSessionsChanged(deps Deps, userID int64) {
	if deps.ServerLog != nil {
		// The log's key ends with its maker's sign-ins.
		deps.ServerLog.KeyChanged()
	}
	if deps.Bus != nil {
		deps.Bus.Publish(events.Event{Type: sessionsChangedEvent, Data: sessionsChanged{}, To: &events.Audience{UserID: userID, Private: true}})
	}
}

// stillSignedIn reports whether a request that stays open is still its
// person's: signed in, and as much of an admin as when it began.
func stillSignedIn(ctx context.Context, deps Deps) bool {
	if deps.Auth == nil {
		return false
	}
	user, _ := auth.UserFrom(ctx)
	token, _ := auth.SessionTokenFrom(ctx)
	u, err := deps.Auth.ValidateSession(ctx, token)
	if err != nil && !errors.Is(err, auth.ErrUnauthenticated) {
		return true // the database was busy: the next check tells
	}
	return err == nil && u.ID == user.ID && u.IsAdmin == user.IsAdmin
}

// registerEvents exposes the event bus as a server-sent events stream. Each
// event's name is the key below and its data is the matching JSON payload.
func registerEvents(h huma.API, deps Deps) {
	sse.Register(h, huma.Operation{
		OperationID: "events",
		Method:      http.MethodGet,
		Path:        Prefix + "/events",
		Summary:     "Live server events (SSE)",
		Description: "Streams scan and metadata-matching progress, library changes, playback activity, new review scores, changes to the user's watch state/imported history and, to admins, Plex import state and seek thumbnails made as server-sent events. A ping is sent once on connect, when subscribed; after that a comment line every 15 seconds keeps the connection open.",
		Tags:        []string{"system"},
	}, map[string]any{
		"scan.started":    scanner.ScanStarted{},
		"scan.progress":   scanner.ScanProgress{},
		"scan.finished":   scanner.ScanFinished{},
		"scan.failed":     scanner.ScanFailed{},
		"library.changed": scanner.LibraryChanged{},
		"match.started":   metadata.MatchStarted{},
		"match.progress":  metadata.MatchProgress{},
		"match.finished":  metadata.MatchFinished{},
		"ping":            scanner.Ping{},
		// Activity events go to admins, on any network, and the person
		// watching (everyone with the household setting); clients fetch
		// /api/activity for detail.
		"activity.started": activity.Started{},
		"activity.updated": activity.Updated{},
		"activity.stopped": activity.Stopped{},
		// The signed-in user's own progress or watched marks changed.
		"watch.changed":        WatchChanged{},
		"plex.changed":         plexsync.PlexChanged{},
		"plex.history.changed": plexsync.PlexHistoryChanged{},
		// Sending watched marks to Plex changed: to admins, and to the
		// person whose sending it is.
		"plex.sending.changed": plexsync.PlexSendingChanged{},
		// A request changed: to the person who asked and to admins. A
		// problem was reported or resolved: to admins.
		"requests.changed": integrations.RequestsChanged{},
		"problems.changed": integrations.ProblemsChanged{},
		// A file's seek thumbnails are made: to admins, for Settings.
		"trickplay.ready": trickplay.Ready{},
		// To a person's own devices: their favourite channels or Live TV
		// reminders changed (API level 15).
		guide.FavouritesChangedEvent: guide.FavouritesChanged{},
		guide.RemindersChangedEvent:  guide.RemindersChanged{},
		dvr.ChangedEvent:             dvr.Changed{},
		// The person's order of a screen's rows changed, to their own
		// devices, or the household's default, to everyone; a list was
		// made, changed or deleted, or a fetch changed its entries, to the
		// list's audience (API level 22).
		RowsChangedEvent:  RowsChanged{},
		ListsChangedEvent: ListsChanged{},
		// To a person's own devices: they followed or stopped following a
		// show (API level 29).
		FollowsChangedEvent: FollowsChanged{},
		// A fetch stored new review scores: pages and cards' leads may
		// differ (API level 43).
		RatingsChangedEvent: RatingsChanged{},
		// AI features (API level 44). What a person has of them changed:
		// to everyone, or to one person's own devices. A Find matches run
		// moved on: to admins. A show's recap is ready or failed: to the
		// people waiting for it. A person's Tonight row has new picks or
		// was turned on or off: to their own devices.
		AIChangedEvent:       AIChanged{},
		MatchRunChangedEvent: MatchRunChanged{},
		RecapChangedEvent:    RecapChanged{},
		TonightChangedEvent:  TonightChanged{},
		// To admins, on any network: a machine asked to join as a worker,
		// or its request was answered or lapsed, or a worker joined or
		// left; read getWorkers again (API level 48).
		workers.ChangedEvent: workers.Changed{},
		// To admins: detailed logging was turned on or off, the log's key
		// was made or ended, or something was found in the log.
		LogChangedEvent: LogChanged{},
		// To admins, on any network: a delete of several moved on, or
		// ended; read getBulkDelete for the detail (API level 52).
		DeleteProgressEvent: DeleteProgress{},
		DeleteFinishedEvent: DeleteFinished{},
	}, func(ctx context.Context, _ *struct{}, send sse.Sender) {
		if deps.Bus == nil {
			return
		}
		user, _ := auth.UserFrom(ctx)
		// Only the user's events reach the stream, so other users' can't
		// fill it; when it falls behind it is closed, and the client
		// reconnects and fetches again what it shows.
		accept := func(e events.Event) bool {
			return e.For(user.ID, user.IsAdmin, deps.Net.Allowed(ctx)) && (user.IsAdmin || !adminEvents[e.Type])
		}
		ch, cancel := deps.Bus.Stream(accept)
		defer cancel()
		// A ping right away tells the client (and any proxy) the stream is
		// live and that every event from here on will arrive.
		if err := send.Data(scanner.Ping{Time: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			return
		}
		ticker := time.NewTicker(keepAliveEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !stillSignedIn(ctx, deps) {
					return
				}
				if err := send.Comment("keep-alive"); err != nil {
					return
				}
			case e, ok := <-ch:
				if !ok {
					return
				}
				// The session is checked at every keep-alive, and at once
				// when the user's sessions are signed out, not per event.
				if e.Type == sessionsChangedEvent {
					if !stillSignedIn(ctx, deps) {
						return
					}
					continue
				}
				if !accept(e) {
					continue
				}
				if err := send.Data(e.Data); err != nil {
					return
				}
			}
		}
	})
}
