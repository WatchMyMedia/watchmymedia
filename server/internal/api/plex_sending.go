package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/plexsync"
)

// Sending watched marks made here to Plex. The switches, the outcomes and
// checking earlier marks are an admin's, on an admin network, like the rest
// of Plex setup; each person reads their own and can turn it off.

type PlexSendingOutput struct{ Body plexsync.PlexSending }

type PlexSendingUpdateInput struct {
	ID   int64 `path:"id"`
	Body plexsync.PlexSendingUpdate
}

type PlexSendRetryInput struct {
	ID   int64 `path:"id"`
	Body plexsync.PlexSendRetry
}

type PlexSendQueuedOutput struct{ Body plexsync.PlexSendQueued }

type PlexSendCheckStartInput struct {
	ID   int64 `path:"id"`
	Body plexsync.PlexSendCheckStart
}

type PlexSendCheckInput struct {
	ID      int64  `path:"id"`
	CheckID string `path:"checkId" maxLength:"64"`
}

type PlexSendCheckOutput struct {
	Status int
	Body   plexsync.PlexSendCheck
}

type MyPlexSendingOutput struct{ Body plexsync.MyPlexSending }

type MyPlexSendingInput struct{ Body plexsync.MyPlexSendingUpdate }

func registerPlexSending(h huma.API, deps Deps) {
	const base = Prefix + "/integrations/plex/connections/{id}"
	op := func(id, method, path, summary, description string) huma.Operation {
		return adminOp(h, huma.Operation{OperationID: id, Method: method, Path: base + path, Summary: summary, Description: description, Tags: []string{"plex"}})
	}
	huma.Register(h, op("getPlexSending", http.MethodGet, "/sending", "Read sending watched marks to Plex",
		"For each linked person: the admin's switch, their own, what waits, and what happened to their marks in the last 7 days and in all."),
		func(ctx context.Context, in *PlexConnectionInput) (*PlexSendingOutput, error) {
			s, _, e := plexAdmin(ctx, deps)
			if e != nil {
				return nil, e
			}
			v, e := s.Sending(ctx, in.ID)
			return &PlexSendingOutput{Body: v}, plexError(e)
		})
	huma.Register(h, op("updatePlexSending", http.MethodPut, "/sending", "Turn sending watched marks to Plex on or off",
		"Per linked person, against the links' generation (409 when stale). Turning it on needs a connected server and a person Plex lets in now (422 plex_user_not_ready otherwise); turning it off drops their waiting marks. Nothing already on Plex is taken back."),
		func(ctx context.Context, in *PlexSendingUpdateInput) (*PlexSendingOutput, error) {
			s, w, e := plexAdmin(ctx, deps)
			if e != nil {
				return nil, e
			}
			v, e := s.SetSending(ctx, in.ID, w, in.Body)
			return &PlexSendingOutput{Body: v}, plexError(e)
		})
	huma.Register(h, op("retryPlexSending", http.MethodPost, "/sending/retry", "Send again the marks that couldn't be sent",
		"They wait again, for another 7 days. A mark Plex took after all is not sent twice."),
		func(ctx context.Context, in *PlexSendRetryInput) (*PlexSendQueuedOutput, error) {
			s, _, e := plexAdmin(ctx, deps)
			if e != nil {
				return nil, e
			}
			v, e := s.RetrySending(ctx, in.ID, in.Body)
			return &PlexSendQueuedOutput{Body: v}, plexError(e)
		})
	start := op("startPlexSendCheck", http.MethodPost, "/send-checks", "Check what would be sent of earlier marks",
		"Runs in the background; poll getPlexSendCheck. Sends nothing. One at a time per connection. Only marks people made here are offered, and only where Plex shows the item unwatched.")
	start.DefaultStatus = http.StatusAccepted
	huma.Register(h, start, func(ctx context.Context, in *PlexSendCheckStartInput) (*PlexSendCheckOutput, error) {
		s, w, e := plexAdmin(ctx, deps)
		if e != nil {
			return nil, e
		}
		v, e := s.StartSendCheck(ctx, in.ID, w, in.Body)
		return &PlexSendCheckOutput{Status: http.StatusAccepted, Body: v}, plexError(e)
	})
	huma.Register(h, op("getPlexSendCheck", http.MethodGet, "/send-checks/{checkId}", "Read a check of earlier marks",
		"Kept for 15 minutes after it finishes, and stale once the links or switches change."),
		func(ctx context.Context, in *PlexSendCheckInput) (*PlexSendCheckOutput, error) {
			s, _, e := plexAdmin(ctx, deps)
			if e != nil {
				return nil, e
			}
			v, e := s.GetSendCheck(ctx, in.ID, in.CheckID)
			return &PlexSendCheckOutput{Status: http.StatusOK, Body: v}, plexError(e)
		})
	huma.Register(h, op("sendPlexSendCheck", http.MethodPost, "/send-checks/{checkId}/send", "Send what a check found",
		"Queues the check's Will send marks, once, from the admin session that made it. Each is checked again when it is sent."),
		func(ctx context.Context, in *PlexSendCheckInput) (*PlexSendQueuedOutput, error) {
			s, w, e := plexAdmin(ctx, deps)
			if e != nil {
				return nil, e
			}
			v, e := s.SendChecked(ctx, in.ID, w, in.CheckID)
			return &PlexSendQueuedOutput{Body: v}, plexError(e)
		})

	huma.Register(h, huma.Operation{OperationID: "getMyPlexSending", Method: http.MethodGet, Path: Prefix + "/me/plex-sending",
		Summary: "Read your own sending of watched marks to Plex", Tags: []string{"plex"},
		Description: "available is false unless an admin turned sending on for you on a linked Plex server."},
		func(ctx context.Context, _ *struct{}) (*MyPlexSendingOutput, error) {
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			if deps.Plex == nil {
				return &MyPlexSendingOutput{Body: plexsync.MyPlexSending{On: true, Recent: []plexsync.PlexSendExample{}}}, nil
			}
			v, e := deps.Plex.MySending(ctx, u.ID)
			return &MyPlexSendingOutput{Body: v}, plexError(e)
		})
	huma.Register(h, huma.Operation{OperationID: "updateMyPlexSending", Method: http.MethodPut, Path: Prefix + "/me/plex-sending",
		Summary: "Turn your own sending of watched marks to Plex on or off", Tags: []string{"plex"},
		Description: "Off wins over the admin's switch, drops your waiting marks and is kept if you are unlinked and linked again. Nothing already on Plex is taken back."},
		func(ctx context.Context, in *MyPlexSendingInput) (*MyPlexSendingOutput, error) {
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			if deps.Plex == nil {
				return nil, huma.Error404NotFound("Plex connections are off")
			}
			v, e := deps.Plex.SetMySending(ctx, u.ID, in.Body)
			return &MyPlexSendingOutput{Body: v}, plexError(e)
		})
}
