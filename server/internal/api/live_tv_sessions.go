package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/logline"
)

type LiveTVStartInput struct {
	Body struct {
		ChannelID            string              `json:"channelId" minLength:"1" maxLength:"64"`
		RequestID            string              `json:"requestId" minLength:"1" maxLength:"64" doc:"Retry with the same ID to retrieve the same session for two minutes after it ends; use a new ID for a deliberate retry or channel change."`
		Quality              string              `json:"quality,omitempty" enum:"auto,1080,720,480,360" doc:"Fixed output cap; defaults to 1080p. API-level-26 clients may opt into auto with a live profile and autoRecovery."`
		ClientName           string              `json:"clientName,omitempty" maxLength:"128"`
		Profile              *livetv.LiveProfile `json:"profile,omitempty" required:"false" doc:"Optional negotiated live HLS capabilities from API level 25; older clients omit it and retain H.264/AAC conversion."`
		Adaptive             bool                `json:"adaptive,omitempty" required:"false" doc:"API level 27: accept experimental adaptive live HLS with Automatic; server opt-in required."`
		AutoRecovery         bool                `json:"autoRecovery,omitempty" required:"false" doc:"API level 26: explicitly opt into live Automatic recovery; requires quality auto, a profile and shared sources."`
		InitialThroughputBps int64               `json:"initialThroughputBps,omitempty" required:"false" minimum:"0" doc:"A fresh measured link estimate for the first live output; zero starts at the usual 1080p cap."`
		Replaces             string              `json:"replaces,omitempty" required:"false" maxLength:"64" doc:"API level 42: the ID of this sign-in's session being left, to change channel in one request instead of stopping it first. When a tuner and a conversion are free the old session plays on until the player reads the new one (the reply's replacing names it); otherwise it ends before the new one starts. Someone else's session, or one that has ended, is ignored. Older servers ignore the field: below API level 42, stop the old session before starting."`
	}
}
type LiveTVSessionOutput struct{ Body livetv.SessionView }
type LiveTVSessionStatusInput struct {
	ID     string `path:"id" maxLength:"64"`
	WaitMs int64  `query:"waitMs" minimum:"0" required:"false" doc:"API level 28: while the session is starting, wait up to this many milliseconds (at most 10000; more counts as 10000) for it to play, fail or stop, and reply then. Absent or 0 replies at once, as older servers do, which ignore it."`
}
type LiveTVHeartbeatInput struct {
	ID   string `path:"id"`
	Body struct {
		RenditionHeight        int    `json:"renditionHeight,omitempty" minimum:"0" maximum:"4320" required:"false"`
		RenditionBitrate       int64  `json:"renditionBitrate,omitempty" minimum:"0" required:"false"`
		AdaptiveFailed         bool   `json:"adaptiveFailed,omitempty" required:"false"`
		Paused                 bool   `json:"paused"`
		Interacted             bool   `json:"interacted,omitempty" doc:"True only after viewer input, not playback progress; releases unattended viewing after four hours and one minute."`
		State                  string `json:"state,omitempty" enum:"playing,paused,buffering" required:"false" doc:"API level 26: current live player state for Automatic."`
		BufferedMs             int64  `json:"bufferedMs,omitempty" minimum:"0" required:"false"`
		ThroughputBps          int64  `json:"throughputBps,omitempty" minimum:"0" required:"false"`
		ThroughputAgeMs        *int64 `json:"throughputAgeMs,omitempty" minimum:"0" required:"false"`
		Stalls                 *int   `json:"stalls,omitempty" minimum:"0" required:"false"`
		SwitchGeneration       uint64 `json:"switchGeneration,omitempty" required:"false" doc:"Acknowledge a prepared live output after its first frame."`
		SwitchFailedGeneration uint64 `json:"switchFailedGeneration,omitempty" required:"false" doc:"Reject a prepared live output that failed to play."`

		Events PlayerEvents `json:"events,omitempty" required:"false" doc:"API level 51: the player's events since the last heartbeat, as ProgressInputBody.events, at any quality. Send it only after an answer to a heartbeat whose wants has events."`
	}
}
type LiveTVActivityOutput struct {
	Body struct {
		Items      []livetv.SessionView `json:"items" nullable:"false"`
		Recordings []dvr.Recording      `json:"recordings,omitempty" required:"false" nullable:"false"`
		Tuners     *livetv.Tuners       `json:"tuners,omitempty" required:"false" doc:"For admins: how many of the server's tuners are in use. Absent without a tuner."`
	}
}

func liveOwner(u auth.User) livetv.Owner {
	return livetv.Owner{UserID: u.ID, SignInID: u.SignInID, Name: u.Name, Admin: u.IsAdmin}
}

// LiveSignIn reads a sign-in for Live TV sessions, which check it again
// while they play (livetv.SessionOptions.Validate). A sign-in that has ended
// or expired is livetv.ErrSignedOut and stops its sessions; any other error
// is a read that failed, which leaves them playing.
func LiveSignIn(authSvc *auth.Service) func(context.Context, string) (livetv.Owner, error) {
	return func(ctx context.Context, id string) (livetv.Owner, error) {
		u, err := authSvc.ValidateSignIn(ctx, id)
		if errors.Is(err, auth.ErrUnauthenticated) {
			return livetv.Owner{}, livetv.ErrSignedOut
		}
		if err != nil {
			return livetv.Owner{}, err
		}
		return liveOwner(u), nil
	}
}

// appleAppKey marks a request from the iPhone, iPad or Apple TV app
// (withAppleApp).
type appleAppKey struct{}

// withAppleApp notes on the operation's context whether the iPhone, iPad
// or Apple TV app asks, by the user agent every release of them sends on
// its API calls ("WatchMyMedia/1.9 (ios; iOS 27.2)", "(tvos; …)"). A Live
// TV start carries no profile name to tell them by, and a cast's carries
// its sender's sign-in, so the sign-in's platform can't say either; the
// Cast receiver sends its own user agent.
func withAppleApp(op huma.Operation) huma.Operation {
	op.Middlewares = append(op.Middlewares, func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithValue(ctx, appleAppKey{}, appleUserAgent(ctx.Header("User-Agent"))))
	})
	return op
}

func appleUserAgent(ua string) bool {
	return strings.HasPrefix(ua, "WatchMyMedia/") && (strings.Contains(ua, " (ios;") || strings.Contains(ua, " (tvos;"))
}

// liveForClient gives the Apple apps the master around each live playlist
// (livetv.MasterName), which names the audio's language and the captions
// the video carries, so that their player offers the broadcast's captions
// or the subtitles it makes from the speech; every other client gets the
// session as it is. An adaptive output's playlist is a master already,
// which the apps get with the same added.
func liveForClient(ctx context.Context, v livetv.SessionView) livetv.SessionView {
	if apple, _ := ctx.Value(appleAppKey{}).(bool); !apple {
		return v
	}
	v.URL = liveMasterURL(v.URL)
	if v.Directive != nil {
		d := *v.Directive
		d.URL = liveMasterURL(d.URL)
		v.Directive = &d
	}
	return v
}

func liveMasterURL(u string) string {
	if base, ok := strings.CutSuffix(u, "/hls/live.m3u8"); ok {
		return base + "/hls/" + livetv.MasterName
	}
	return u
}

func registerLiveTVSessions(h huma.API, r chi.Router, deps Deps) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary, Tags: []string{"live-tv"}}
	}
	viewer := func(ctx context.Context) (livetv.Owner, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return livetv.Owner{}, err
		}
		if deps.LiveSessions == nil {
			return livetv.Owner{}, huma.Error503ServiceUnavailable("Live TV playback is unavailable")
		}
		return liveOwner(u), nil
	}
	huma.Register(h, withAppleApp(op("startLiveTV", "POST", "/live-tv/sessions", "Start a channel at the live edge")), func(ctx context.Context, in *LiveTVStartInput) (*LiveTVSessionOutput, error) {
		owner, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		// The person's sound settings apply to Live TV as to any play.
		prefs, err := loadPreferences(ctx, deps, owner.UserID)
		if err != nil {
			return nil, err
		}
		owner.Effects = prefs.Audio.Effects()
		// Whether anything of it is counted is as the person's history is when
		// they start, as for a play. One that can't be read starts nothing.
		account, err := deps.Queries.GetUser(ctx, owner.UserID)
		if err != nil {
			return nil, err
		}
		owner.Unrecorded = account.RecordHistory != 1
		if in.Body.AutoRecovery && in.Body.Quality != "auto" {
			return nil, liveError(livetv.ErrQuality)
		}
		startOne := func() (livetv.SessionView, error) {
			if in.Body.Quality == "auto" && in.Body.AutoRecovery {
				start := deps.LiveSessions.StartAutomatic
				if deps.AdaptiveHLS && in.Body.Adaptive {
					start = deps.LiveSessions.StartAdaptive
				}
				return start(ctx, owner, in.Body.ChannelID, in.Body.RequestID, in.Body.ClientName, in.Body.Profile, in.Body.InitialThroughputBps, remoteUpload(ctx))
			}
			return deps.LiveSessions.StartWithProfile(ctx, owner, in.Body.ChannelID, in.Body.Quality, in.Body.RequestID, in.Body.ClientName, in.Body.Profile)
		}
		v, err := deps.LiveSessions.StartReplacing(ctx, owner, in.Body.Replaces, in.Body.RequestID, startOne)
		if errors.Is(err, hdhomerun.Busy) {
			// Read even for a player that gave up waiting, which was refused too.
			channel, err := deps.Queries.GetLiveChannel(context.WithoutCancel(ctx), in.Body.ChannelID)
			if err == nil {
				deps.LiveSessions.Refused(owner, livetv.Channel{ID: channel.ID, Number: channel.Number, Name: channel.Name})
			}
			told := []any{logline.CodeKey, logline.CodeRefused, "channel", channel.Name}
			if !owner.Unrecorded {
				told = append(told, "user_id", owner.UserID)
			}
			deps.Log.WarnContext(ctx, livetv.EveryTunerBusy, told...)
		}
		u, _ := currentUser(ctx)
		takeoverCanCancel(ctx, deps.Recordings, u, &v)
		return &LiveTVSessionOutput{Body: liveForClient(ctx, v)}, liveError(err)
	})
	huma.Register(h, withAppleApp(op("getLiveTVSession", "GET", "/live-tv/sessions/{id}", "Read the state of this sign-in's live session")), func(ctx context.Context, in *LiveTVSessionStatusInput) (*LiveTVSessionOutput, error) {
		owner, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		v, err := deps.LiveSessions.StatusWait(ctx, owner, in.ID, time.Duration(min(in.WaitMs, livetv.MaxStatusWait.Milliseconds()))*time.Millisecond)
		u, _ := currentUser(ctx)
		takeoverCanCancel(ctx, deps.Recordings, u, &v)
		return &LiveTVSessionOutput{Body: liveForClient(ctx, v)}, liveError(err)
	})
	registerReport(h, withAppleApp(op("heartbeatLiveTV", "PUT", "/live-tv/sessions/{id}", "Keep a live session while playing or briefly paused")), func(ctx context.Context, in *LiveTVHeartbeatInput) (*LiveTVSessionOutput, error) {
		owner, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		paced := false
		if deps.Upload != nil && remoteUpload(ctx) {
			snapshot := deps.Upload.Snapshot()
			paced = snapshot.Enforcing && snapshot.ConfiguredBps > 0
		}
		v, err := deps.LiveSessions.HeartbeatAutomatic(ctx, owner, in.ID, in.Body.Paused, in.Body.Interacted,
			livetv.LiveMeasurement{AdaptiveFailed: in.Body.AdaptiveFailed, RenditionHeight: in.Body.RenditionHeight, RenditionBitrate: in.Body.RenditionBitrate, State: in.Body.State, BufferedMs: in.Body.BufferedMs,
				ThroughputBps: in.Body.ThroughputBps, ThroughputAgeMs: in.Body.ThroughputAgeMs,
				Stalls: in.Body.Stalls, SwitchGeneration: in.Body.SwitchGeneration,
				SwitchFailedGeneration: in.Body.SwitchFailedGeneration, ServerPaced: paced, Remote: remoteUpload(ctx)})
		u, _ := currentUser(ctx)
		takeoverCanCancel(ctx, deps.Recordings, u, &v)
		if err == nil {
			v.Wants = takeEvents(ctx, deps, u, reported{part: logline.LiveTV, session: v.ID, channel: v.Channel.ID}, in.Body.Events)
		}
		return &LiveTVSessionOutput{Body: liveForClient(ctx, v)}, liveError(err)
	})
	huma.Register(h, op("stopLiveTV", "DELETE", "/live-tv/sessions/{id}", "Release this sign-in's tuner and encoder before returning"), func(ctx context.Context, in *LiveTVIDInput) (*struct{}, error) {
		owner, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		err = deps.LiveSessions.Stop(owner, in.ID)
		if errors.Is(err, livetv.ErrOwner) {
			return nil, nil
		}
		return nil, liveError(err)
	})
	huma.Register(h, oftenAsked(op("getLiveTVActivity", "GET", "/live-tv/activity", "Live TV sessions, separate from file history")), func(ctx context.Context, _ *struct{}) (*LiveTVActivityOutput, error) {
		owner, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		// Admins read everyone's from any network, as with other activity;
		// stopping someone's needs an admin network (stopLiveTVAsAdmin).
		u, _ := currentUser(ctx)
		owner.Admin = liveAdmin(ctx, deps, u)
		out := LiveTVActivityOutput{}
		out.Body.Items = []livetv.SessionView{}
		// With Live TV off for them, by the household's switch or their
		// own, there is none of it for a member to see.
		if !owner.Admin && (deps.LiveTV == nil || !deps.LiveTV.Allowed(ctx, false)) {
			return &out, nil
		}
		// A member's own sessions are theirs alone: an admin seeing the
		// server as someone else doesn't see them.
		if personal(ctx) || owner.Admin {
			out.Body.Items = deps.LiveSessions.Activity(owner, owner.Admin)
		}
		if deps.Recordings != nil && deps.Recordings.Allowed(ctx, owner) {
			a := recordingActor(ctx, u)
			out.Body.Recordings = slices.DeleteFunc(deps.Recordings.Activity(), func(r dvr.Recording) bool { return !recordingSeen(ctx, deps, r, "") })
			for i := range out.Body.Recordings {
				r := &out.Body.Recordings[i]
				r.CanCancel = ownsRecording(a, r.UserID)
			}
		}
		if owner.Admin && deps.LiveTV != nil {
			if out.Body.Tuners, err = deps.LiveTV.Tuners(ctx); err != nil {
				return nil, err
			}
		}
		return &out, nil
	})
	huma.Register(h, adminOp(h, op("stopLiveTVAsAdmin", "DELETE", "/live-tv/activity/{id}", "Stop a specific Live TV viewer")), func(ctx context.Context, in *LiveTVIDInput) (*struct{}, error) {
		if _, err := viewer(ctx); err != nil {
			return nil, err
		}
		if deps.Recordings != nil {
			if _, err := deps.Recordings.Get(ctx, in.ID, livetv.Owner{Admin: true}); err == nil {
				return nil, recordingError(deps.Recordings.Cancel(ctx, in.ID, livetv.Owner{Admin: true}))
			}
		}
		err := deps.LiveSessions.AdminStop(in.ID)
		if errors.Is(err, livetv.ErrOwner) {
			return nil, nil
		}
		return nil, liveError(err)
	})
	serve := func(w http.ResponseWriter, r *http.Request) {
		owner, err := viewer(r.Context())
		if err != nil {
			http.Error(w, "sign in required", http.StatusUnauthorized)
			return
		}
		name := chi.URLParam(r, "name")
		file, err := deps.LiveSessions.Media(r.Context(), owner, chi.URLParam(r, "id"), name)
		if err != nil {
			status := http.StatusNotFound
			switch {
			case errors.Is(err, livetv.ErrDisabled):
				status = http.StatusForbidden
			case errors.Is(err, livetv.ErrAccessCheck):
				// Nothing was decided and the session plays on: players
				// try again after a 503, and give up after a 404.
				status = http.StatusServiceUnavailable
			}
			http.Error(w, "live media unavailable", status)
			return
		}
		defer func() { _ = file.Close() }()
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasSuffix(name, ".m3u8") {
			b, err := io.ReadAll(io.LimitReader(file, 64<<10))
			if err != nil {
				http.Error(w, "playlist unavailable", 500)
				return
			}
			if token, ok := auth.MediaTokenFromContext(r.Context()); ok {
				b = tokenizePlaylist(b, token)
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write(b) //nolint:gosec // G705: server-generated HLS, explicit non-HTML type and nosniff; only URL-escaped media tokens are added.
			return
		}
		switch {
		case strings.HasSuffix(name, ".mp4"):
			w.Header().Set("Content-Type", "video/mp4")
		case strings.HasSuffix(name, ".m4s"):
			w.Header().Set("Content-Type", "video/iso.segment")
		default:
			w.Header().Set("Content-Type", "video/mp2t")
		}
		http.ServeContent(w, r, name, time.Time{}, file)
	}
	r.Get(Prefix+"/live-tv/sessions/{id}/hls/{name}", serve)
	r.Head(Prefix+"/live-tv/sessions/{id}/hls/{name}", serve)
}

// Live media-token permissions do not cover session creation, control,
// settings or Activity. Cast tokens also start and control their sender's
// sessions (castLiveRoute).
func liveMediaPath(p string) bool {
	parts := strings.Split(strings.TrimPrefix(p, Prefix+"/live-tv/sessions/"), "/")
	return strings.HasPrefix(p, Prefix+"/live-tv/sessions/") && len(parts) == 3 && parts[0] != "" && parts[1] == "hls" && parts[2] != ""
}
