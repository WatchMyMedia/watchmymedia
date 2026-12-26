package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/watchstate"
)

// WatchState is a user's progress on a movie or episode.
type WatchState struct {
	PositionMs int64     `json:"positionMs"`
	DurationMs int64     `json:"durationMs"`
	Completed  bool      `json:"completed"`
	FileID     *int64    `json:"fileId,omitempty" doc:"Version the position refers to."`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type ProgressInput struct {
	ID   int64 `path:"id" doc:"Media file ID."`
	Body ProgressInputBody
}

type ProgressInputBody struct {
	RenditionHeight  int   `json:"renditionHeight,omitempty" minimum:"0" maximum:"4320" required:"false"`
	RenditionBitrate int64 `json:"renditionBitrate,omitempty" minimum:"0" required:"false"`
	PositionMs       int64 `json:"positionMs" minimum:"0"`
	DurationMs       int64 `json:"durationMs" minimum:"0" required:"false"`
	// The play this report belongs to, for activity: players send one
	// at every state change, every 10 s while playing and every 30 s
	// while paused, and stopped (or closed, as the page unloads) at the end.
	PlayID     string `json:"playId,omitempty" pattern:"^[0-9a-f]{16}$" doc:"The playId the playback decision returned."`
	State      string `json:"state,omitempty" enum:"playing,paused,buffering,stopped,closed" doc:"Defaults to playing."`
	BufferedMs int64  `json:"bufferedMs,omitempty" minimum:"0" doc:"How far ahead of the position the player has buffered."`
	// What the player measures, for Automatic quality.
	ThroughputBps          int64  `json:"throughputBps,omitempty" minimum:"0" doc:"The player's own estimate of its link to the server, from its downloads, in bits per second; omit when it has none."`
	ThroughputAgeMs        *int64 `json:"throughputAgeMs,omitempty" minimum:"0" required:"false" doc:"API level 24: age in milliseconds of the latest completed media transfer used for throughputBps. Missing or stale samples never justify recovery."`
	SwitchGeneration       uint64 `json:"switchGeneration,omitempty" required:"false" doc:"API level 24: acknowledge this quality generation only after its first frame plays."`
	SwitchFailedGeneration uint64 `json:"switchFailedGeneration,omitempty" required:"false" doc:"API level 24: this quality generation failed to prepare or play; keep the previous stream when available."`
	Stalls                 *int   `json:"stalls,omitempty" minimum:"0" doc:"Rebuffers since this playback decision: buffering after the first frame that no seek, reload or resume caused. Omit when the player does not count them."`
	StallMs                int64  `json:"stallMs,omitempty" minimum:"0" doc:"Time those rebuffers took."`
	StartupMs              int64  `json:"startupMs,omitempty" minimum:"0" doc:"From asking for this decision to its first frame."`
	// While the server asks for them, what the player saw since the last
	// report.
	Events PlayerEvents `json:"events,omitempty" required:"false" doc:"API level 51: the player's events since the last report, oldest first and 20 at most; the rest go with the next. Send it only after an answer whose wants has events, and then with every report, empty when there are none, until an answer comes without. An older server refuses a report that has it."`
}

// Progress is the saved state plus what the player should do next.
type Progress struct {
	WatchState
	// Directive tells the player to stop, with a message from the admin,
	// or at Automatic quality to reload at a lower step.
	Directive *activity.Directive `json:"directive,omitempty"`
	PlayID    string              `json:"playId,omitempty" doc:"Set when the play had ended (it timed out or the server restarted) and a new one carries on; send this one from now on."`
	Wants     []string            `json:"wants,omitempty" required:"false" nullable:"false" example:"[\"events\"]" doc:"API level 51: what the server wants with this player's next reports. events: its events (ProgressInputBody.events), while an admin has detailed logging on. Absent when it wants nothing. Leave out what you don't know."`
}

type ProgressOutput struct{ Body Progress }

type WatchItemInput struct {
	Type string `path:"type" enum:"movie,episode"`
	ID   int64  `path:"id"`
}

type SeasonWatchInput struct {
	ID     int64 `path:"id" doc:"Show ID."`
	Number int64 `path:"number"`
}

// ContinueItem is a row on the home screen's "Continue watching".
type ContinueItem struct {
	Kind          string    `json:"kind" enum:"movie,episode"`
	Title         string    `json:"title"`
	Subtitle      string    `json:"subtitle,omitempty"`
	PosterPath    string    `json:"posterPath,omitempty"`
	BackdropPath  string    `json:"backdropPath,omitempty"`
	StillPath     string    `json:"stillPath,omitempty"`
	FileID        int64     `json:"fileId"`
	MovieID       *int64    `json:"movieId,omitempty"`
	ShowID        *int64    `json:"showId,omitempty"`
	EpisodeID     *int64    `json:"episodeId,omitempty"`
	SeasonNumber  int64     `json:"seasonNumber,omitempty"`
	EpisodeNumber int64     `json:"episodeNumber,omitempty"`
	PositionMs    int64     `json:"positionMs"`
	DurationMs    int64     `json:"durationMs"`
	UpdatedAt     time.Time `json:"updatedAt"`
	// ContentRating and Overview are from API level 34.
	ContentRating string `json:"contentRating,omitempty" required:"false" example:"TV-14" doc:"The movie's or the show's US certification from TMDB; absent when it has none."`
	Overview      string `json:"overview,omitempty" required:"false" doc:"The episode's summary, or the movie's; absent when TMDB has none."`
	// TMDBID is from API level 34.
	TMDBID int64 `json:"tmdbId,omitempty" required:"false" doc:"The movie's TMDB id, or for an episode its show's, so an app signed in to several servers shows one card for a title on more than one."`
	// Next and IsNew are from API level 40, and only for a request that
	// asks with nextUp=true.
	Next  bool `json:"next,omitempty" required:"false" doc:"The next episode of a show the person is watching, to play from the start: positionMs is 0 and durationMs its length. Absent on an item they are partway through. From API level 40, with nextUp=true."`
	IsNew bool `json:"isNew,omitempty" required:"false" doc:"On a next episode: a present file arrived within the last 7 days and the person hasn't watched it, as EpisodeCard.isNew. From API level 40."`
}

// ContinueInput is listContinueWatching's query.
type ContinueInput struct {
	NextUp bool `query:"nextUp" required:"false" doc:"Also offer the next episode of each show the person is watching, one item a show (API level 40). Off, the list is only what they are partway through, as before."`
}

type ContinueList struct {
	Items []ContinueItem `json:"items" nullable:"false"`
}

type ContinueOutput struct{ Body ContinueList }

// WatchChanged is the watch.changed event, which the watch state service
// sends to the user alone after each change commits.
type WatchChanged = watchstate.WatchChanged

func watchFromDB(w db.WatchState) WatchState {
	return WatchState{PositionMs: w.PositionMs, DurationMs: w.DurationMs, Completed: w.Completed == 1, FileID: w.MediaFileID, UpdatedAt: db.ParseTime(w.UpdatedAt)}
}

// itemsForFile resolves the movie or episodes a file belongs to. A trailer
// belongs to neither: it has no watch state of its own.
func itemsForFile(ctx context.Context, deps Deps, f db.MediaFile) (itemType string, ids []int64, err error) {
	if f.ExtraKind != nil {
		return "", nil, nil
	}
	if f.MovieID != nil {
		return "movie", []int64{*f.MovieID}, nil
	}
	eps, err := deps.Queries.ListEpisodeIDsForFile(ctx, f.ID)
	if err != nil {
		return "", nil, err
	}
	return "episode", eps, nil
}

// watchForFile returns the user's state for the file's item, if any.
func watchForFile(ctx context.Context, deps Deps, user auth.User, f db.MediaFile) *WatchState {
	t, ids, err := itemsForFile(ctx, deps, f)
	if err != nil || len(ids) == 0 {
		return nil
	}
	w, err := deps.Queries.GetWatchState(ctx, db.GetWatchStateParams{UserID: user.ID, ItemType: t, ItemID: ids[0]})
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			deps.Log.WarnContext(ctx, "could not read watch state", "file", f.ID, "err", err)
		}
		return nil
	}
	ws := watchFromDB(w)
	return &ws
}

// resumeRewindMs is how far before the saved position a resume starts, so
// people pick up the thread. Only resuming saved
// progress rewinds: an explicit start, such as a seek or a reload, is
// played as asked, and the saved position itself stays exact.
const resumeRewindMs = 5_000

// resumeMinMs is the apps' own threshold: they resume only past it.
const resumeMinMs = 5_000

// resumePoint is where a play of an item partway through resumes: 5 s
// before its saved position, never before the start. 0 for nothing saved,
// or an item watched to the end.
func resumePoint(w *WatchState) int64 {
	if w == nil || w.Completed {
		return 0
	}
	return max(w.PositionMs-resumeRewindMs, 0)
}

// resumeStart is where a session starts preparing for a play that asked
// for no start: its resume point, past the apps' threshold, else 0.
func resumeStart(w *WatchState) int64 {
	if r := resumePoint(w); r > resumeMinMs {
		return r
	}
	return 0
}

// watchable checks that the movie or episode a mark is for exists, so no
// watch state is written for an ID that names nothing. One outside the
// person's limits doesn't exist for them.
func watchable(ctx context.Context, deps Deps, itemType string, id int64) error {
	if !access.From(ctx).Title(itemType, id) {
		return huma.Error404NotFound(itemType + " not found")
	}
	var err error
	if itemType == "movie" {
		_, err = deps.Queries.GetMovie(ctx, id)
	} else {
		_, err = deps.Queries.GetEpisode(ctx, id)
	}
	return notFound(err, itemType+" not found")
}

func registerWatch(h huma.API, deps Deps) {
	registerReport(h, huma.Operation{
		OperationID: "reportProgress",
		Method:      http.MethodPut,
		Path:        Prefix + "/files/{id}/progress",
		Summary:     "Report the playback position of a file",
		Description: "Stores the position against the movie or episode(s) the file belongs to. Past the start of the final credits, or 92% of the duration without them, the item is marked watched. A trailer's reports are taken and not stored: it has no watch state.",
		Tags:        []string{"watch"},
	}, func(ctx context.Context, in *ProgressInput) (*ProgressOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		f, err := deps.Queries.GetMediaFile(ctx, in.ID)
		if err != nil {
			return nil, notFound(err, "file not found")
		}
		if !progressFileVisible(ctx, deps, f) {
			// A play whose title has just left the person's limits hears
			// why from its heartbeat, as a play an admin stops does,
			// rather than a 404 a player takes for a failed stream.
			if d := hiddenPlayStop(ctx, deps, user.ID, f.ID, in.Body.PlayID); d != nil {
				return &ProgressOutput{Body: Progress{Directive: d}}, nil
			}
			return nil, huma.Error404NotFound("file not found")
		}
		out := &ProgressOutput{}
		// A running play worked out where its item counts as watched when
		// it began. It is read before the heartbeat, which ends a stopped
		// play, and again from a play the heartbeat started in its place.
		// theirs is the play, when this person has it running with this file.
		var playWatchedAt, playDuration int64
		theirs := ""
		if deps.Activity != nil && in.Body.PlayID != "" {
			ask := func(play string) {
				at, duration, ok := deps.Activity.WatchedAt(play, user.ID, f.ID)
				if playWatchedAt, playDuration, theirs = at, duration, ""; ok {
					theirs = play
				}
			}
			ask(in.Body.PlayID)
			if out.Body.Directive, out.Body.PlayID = heartbeat(ctx, deps, user, f, in); out.Body.PlayID != "" {
				ask(out.Body.PlayID)
			}
		}
		// The play's event session keeps its history behind this position.
		if deps.Playback != nil {
			deps.Playback.NoteViewer(in.Body.PlayID, user.ID, in.Body.PositionMs)
		}
		// The events go last, once the report itself is saved: one that
		// failed is sent again with them.
		done := func(w WatchState) (*ProgressOutput, error) {
			out.Body.WatchState = w
			out.Body.Wants = takeEvents(ctx, deps, user, reported{part: logline.Playback, play: theirs}, in.Body.Events)
			return out, nil
		}
		itemType, ids, err := itemsForFile(ctx, deps, f)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			// Activity still counts plays of unmatched files. A trailer's
			// report is taken and dropped: there is no movie or episode to
			// keep it against.
			if in.Body.PlayID != "" || f.ExtraKind != nil {
				return done(WatchState{PositionMs: in.Body.PositionMs, DurationMs: in.Body.DurationMs, UpdatedAt: time.Now()})
			}
			return nil, huma.Error409Conflict("file is not matched to a movie or episode yet")
		}
		duration := in.Body.DurationMs
		if duration == 0 && f.DurationMs != nil {
			duration = *f.DurationMs
		}
		completed := false
		position := in.Body.PositionMs
		if duration > 0 && position >= watchedPoint(ctx, deps, f.ID, duration, playWatchedAt, playDuration) {
			completed, position = true, 0
		}
		state := in.Body.State
		last, err := deps.Watch.Report(ctx, watchstate.Progress{
			UserID: user.ID, ItemType: itemType, ItemIDs: ids, FileID: f.ID, PositionMs: position, DurationMs: duration, Completed: completed,
			Playing: in.Body.PlayID != "" && (state == "" || state == "playing" || state == "buffering"),
		})
		if err != nil {
			return nil, err
		}
		return done(watchFromDB(last))
	})

	huma.Register(h, huma.Operation{
		OperationID:   "markWatched",
		Method:        http.MethodPost,
		Path:          Prefix + "/watch/{type}/{id}/watched",
		Summary:       "Mark a movie or episode watched",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *WatchItemInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if err := watchable(ctx, deps, in.Type, in.ID); err != nil {
			return nil, err
		}
		return nil, deps.Watch.MarkWatched(ctx, user.ID, in.Type, in.ID)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "markUnwatched",
		Method:        http.MethodDelete,
		Path:          Prefix + "/watch/{type}/{id}/watched",
		Summary:       "Clear progress and the watched mark of a movie or episode",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *WatchItemInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		// Clearing a mark on what the person can't see changes nothing, as
		// for an item that doesn't exist: their marks stay as they were.
		if !access.From(ctx).Title(in.Type, in.ID) {
			return nil, nil
		}
		return nil, deps.Watch.MarkUnwatched(ctx, user.ID, in.Type, in.ID)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "markSeasonWatched",
		Method:        http.MethodPost,
		Path:          Prefix + "/shows/{id}/seasons/{number}/watched",
		Summary:       "Mark every episode of a season watched",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SeasonWatchInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if !access.From(ctx).Show(in.ID) {
			return nil, huma.Error404NotFound("season not found")
		}
		season, err := deps.Queries.GetSeasonByNumber(ctx, db.GetSeasonByNumberParams{ShowID: in.ID, Number: in.Number})
		if err != nil {
			return nil, notFound(err, "season not found")
		}
		return nil, deps.Watch.MarkSeason(ctx, user.ID, season.ID, true)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "markSeasonUnwatched",
		Method:        http.MethodDelete,
		Path:          Prefix + "/shows/{id}/seasons/{number}/watched",
		Summary:       "Clear the watched marks of a season",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SeasonWatchInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if !access.From(ctx).Show(in.ID) {
			return nil, huma.Error404NotFound("season not found")
		}
		season, err := deps.Queries.GetSeasonByNumber(ctx, db.GetSeasonByNumberParams{ShowID: in.ID, Number: in.Number})
		if err != nil {
			return nil, notFound(err, "season not found")
		}
		return nil, deps.Watch.MarkSeason(ctx, user.ID, season.ID, false)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "markShowWatched",
		Method:        http.MethodPost,
		Path:          Prefix + "/shows/{id}/watched",
		Summary:       "Mark every episode of a show watched",
		Description:   "Every episode TMDB lists, specials included, as marking each season does; one watch.changed event lists them all.",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ShowIDInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := writableShow(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		return nil, deps.Watch.MarkShow(ctx, user.ID, in.ID, true)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "markShowUnwatched",
		Method:        http.MethodDelete,
		Path:          Prefix + "/shows/{id}/watched",
		Summary:       "Clear the watched marks and progress of a whole show",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ShowIDInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := writableShow(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		return nil, deps.Watch.MarkShow(ctx, user.ID, in.ID, false)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "hideFromContinueWatching",
		Method:        http.MethodPut,
		Path:          Prefix + "/watch/{type}/{id}/hidden",
		Summary:       "Take a movie or episode off Continue watching, keeping its place",
		Description:   "The position and watched mark stay. Playing the item again brings it back. From API level 40, an episode Continue watching offers as a show's next one (nextUp=true) takes its show off the row until the person plays one of the show's episodes. Nothing happens for an item that is neither. From API level 34.",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *WatchItemInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		// What the person can't see isn't on their row to take off, as for
		// an item with no progress.
		if !access.From(ctx).Title(in.Type, in.ID) {
			return nil, nil
		}
		return nil, deps.Watch.Hide(ctx, user.ID, in.Type, in.ID)
	})

	huma.Register(h, huma.Operation{
		OperationID:   "showInContinueWatching",
		Method:        http.MethodDelete,
		Path:          Prefix + "/watch/{type}/{id}/hidden",
		Summary:       "Put a movie or episode taken off Continue watching back on it",
		Description:   "Undoes hideFromContinueWatching, for a show's next episode too (API level 40). From API level 34.",
		Tags:          []string{"watch"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *WatchItemInput) (*struct{}, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if !access.From(ctx).Title(in.Type, in.ID) {
			return nil, nil
		}
		return nil, deps.Watch.Unhide(ctx, user.ID, in.Type, in.ID)
	})

	huma.Register(h, huma.Operation{
		OperationID: "listContinueWatching",
		Method:      http.MethodGet,
		Path:        Prefix + "/watch/continue",
		Summary:     "Items the user is partway through, newest first",
		Description: "With nextUp=true (API level 40), also the next episode of each show the person is watching, one item a show.",
		Tags:        []string{"watch"},
	}, func(ctx context.Context, in *ContinueInput) (*ContinueOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		// The admin's own row isn't the person's they see the server as.
		if !personal(ctx) {
			return &ContinueOutput{Body: ContinueList{Items: []ContinueItem{}}}, nil
		}
		items, err := continueWatching(ctx, deps, user, homeRowLength, in.NextUp)
		if err != nil {
			return nil, err
		}
		return &ContinueOutput{Body: ContinueList{Items: items}}, nil
	})
}

// progressFileVisible reports whether the request's viewer can play a file: within
// their folders and quality, and its movie or episode one they can see.
func progressFileVisible(ctx context.Context, deps Deps, f db.MediaFile) bool {
	v := access.From(ctx)
	if !v.Limited() {
		return true
	}
	var episodeID int64
	if f.MovieID == nil && f.ExtraKind == nil {
		if ids, err := deps.Queries.ListEpisodeIDsForFile(ctx, f.ID); err == nil && len(ids) > 0 {
			episodeID = ids[0]
		}
	}
	return v.File(f.Path, f.Height, deref(f.MovieID), episodeID)
}

// watchedPoint is where an item of duration counts as watched: the play's
// point (watchedAt, worked out for playDuration) when the reported duration
// is within two seconds of the play's, as it is for the same file; else
// from the file's stored segments, which is a query.
func watchedPoint(ctx context.Context, deps Deps, fileID, duration, watchedAt, playDuration int64) int64 {
	if watchedAt > 0 && max(duration-playDuration, playDuration-duration) <= 2000 {
		return watchedAt
	}
	return playback.WatchedAt(storedSegments(ctx, deps, fileID, duration), duration)
}

// heartbeat passes a progress report to activity. A report for a play that
// has ended (it timed out, or the server restarted) starts a new play that
// carries on from it, whose ID is returned for the player to use.
func heartbeat(ctx context.Context, deps Deps, user auth.User, f db.MediaFile, in *ProgressInput) (*activity.Directive, string) {
	state := in.Body.State
	if state == "" {
		state = activity.StatePlaying
	}
	report := activity.Report{PositionMs: in.Body.PositionMs, State: state, BufferedMs: in.Body.BufferedMs,
		RenditionHeight: in.Body.RenditionHeight, RenditionBitrate: in.Body.RenditionBitrate, ThroughputBps: in.Body.ThroughputBps, ThroughputAgeMs: in.Body.ThroughputAgeMs, SwitchGeneration: in.Body.SwitchGeneration, SwitchFailedGeneration: in.Body.SwitchFailedGeneration, Stalls: -1, StallMs: in.Body.StallMs, StartupMs: in.Body.StartupMs}
	if in.Body.Stalls != nil {
		report.Stalls = *in.Body.Stalls
	}
	dir, err := deps.Activity.Heartbeat(ctx, in.Body.PlayID, user.ID, f.ID, report)
	if !errors.Is(err, activity.ErrUnknownPlay) || state == activity.StateStopped || state == activity.StateClosed {
		if err != nil {
			deps.Log.Warn("could not record heartbeat", "play", in.Body.PlayID, "err", err)
		}
		return dir, ""
	}
	start := playStart(ctx, deps, requestFrom(ctx), user, f, nil)
	start.Continues, start.Midway, start.PositionMs = in.Body.PlayID, true, in.Body.PositionMs
	if start.DurationMs > 0 {
		start.WatchedAtMs = playback.WatchedAt(storedSegments(ctx, deps, f.ID, start.DurationMs), start.DurationMs)
	}
	id, err := deps.Activity.Begin(ctx, start)
	if err != nil {
		deps.Log.Warn("could not restart play", "play", in.Body.PlayID, "err", err)
		return nil, ""
	}
	dir, _ = deps.Activity.Heartbeat(ctx, id, user.ID, f.ID, report)
	return dir, id
}

// hiddenPlayStop is the stop a play of a file the person can no longer see
// gets: the message it was stopped with when saving their limits stopped
// it, or, for a play still running (a rebuild after a scan hid it), a stop
// made now. Nil when playID names no play of theirs on that file.
func hiddenPlayStop(ctx context.Context, deps Deps, userID, fileID int64, playID string) *activity.Directive {
	if deps.Activity == nil || playID == "" {
		return nil
	}
	if msg, ok := deps.Activity.Stopped(playID); ok {
		return &activity.Directive{Action: "stop", Message: msg}
	}
	if deps.Activity.Known(playID, userID, fileID) != nil {
		return nil
	}
	if err := deps.Activity.Terminate(ctx, playID, hiddenTitleMessage); err != nil {
		return nil
	}
	return &activity.Directive{Action: "stop", Message: hiddenTitleMessage}
}

// continueWatching lists the user's unfinished movies and episodes whose
// file is still present, newest first, leaving out what is outside their
// limits: its place is kept, and comes back if their limits widen. With
// nextUp, each show has one card: the episode of it they played last, or
// else its next episode (nextEpisodes), placed among the rest by when it
// came due.
func continueWatching(ctx context.Context, deps Deps, user auth.User, limit int, nextUp bool) ([]ContinueItem, error) {
	fetch := limit
	if nextUp {
		// A show's older episodes give way to its latest, so read past the
		// row's length to fill it.
		fetch = limit * continueShowsSlack
	}
	rows, err := deps.Queries.ListContinueWatchingItems(ctx, db.ListContinueWatchingItemsParams{UserID: user.ID, Viewer: viewerParam(ctx), Limit: int64(fetch)})
	if err != nil {
		return nil, err
	}
	items := make([]ContinueItem, 0, len(rows))
	resuming := map[int64]bool{} // shows with a card already
	for _, w := range rows {
		item := ContinueItem{FileID: deref(w.MediaFileID), PositionMs: w.PositionMs, DurationMs: w.DurationMs, UpdatedAt: db.ParseTime(w.UpdatedAt)}
		switch w.ItemType {
		case "movie":
			id := w.ItemID
			item.Kind, item.Title, item.MovieID = "movie", deref(w.MovieTitle), &id
			item.PosterPath, item.BackdropPath = deref(w.MoviePosterPath), deref(w.MovieBackdropPath)
			item.ContentRating, item.Overview = deref(w.MovieContentRating), deref(w.MovieOverview)
			item.TMDBID = deref(w.MovieTmdbID)
			if w.MovieYear != nil {
				item.Subtitle = strconv.FormatInt(*w.MovieYear, 10)
			}
		case "episode":
			if nextUp && w.ShowID != nil {
				if resuming[*w.ShowID] {
					continue
				}
				resuming[*w.ShowID] = true
			}
			epID := w.ItemID
			item.Kind, item.Title, item.ShowID, item.EpisodeID = "episode", deref(w.ShowTitle), w.ShowID, &epID
			item.TMDBID = deref(w.ShowTmdbID)
			item.SeasonNumber, item.EpisodeNumber = deref(w.SeasonNumber), deref(w.EpisodeNumber)
			item.Subtitle = episodeSubtitle(item.SeasonNumber, item.EpisodeNumber, deref(w.EpisodeTitle))
			item.PosterPath, item.BackdropPath, item.StillPath = deref(w.ShowPosterPath), deref(w.ShowBackdropPath), deref(w.EpisodeStillPath)
			item.ContentRating, item.Overview = deref(w.ShowContentRating), deref(w.EpisodeOverview)
		}
		items = append(items, item)
	}
	if nextUp {
		next, err := nextEpisodes(ctx, deps, user.ID, time.Now(), resuming)
		if err != nil {
			return nil, err
		}
		items = append(items, next...)
		sort.SliceStable(items, func(i, j int) bool { return items[i].UpdatedAt.After(items[j].UpdatedAt) })
	}
	return inPlayableVersions(ctx, deps, items, limit)
}

// continueShowsSlack is how many of the person's unfinished items
// Continue watching reads for each card it shows, when a show has one card.
const continueShowsSlack = 3

// nextUpWindow is how long after the person last finished one of a show's
// episodes, or after a new season's first episode arrived, Continue
// watching offers the show's next episode: Plex's default.
const nextUpWindow = 16 * 7 * 24 * time.Hour

// nextEpisodes is Continue watching's card for the next episode of each
// show the person is watching (ListNextEpisodes), other than the shows in
// skip, which have a card already. Each is placed by the later of their
// last finish of one of the show's episodes and the episode's arrival, so
// an episode that comes after they caught up comes to the front.
func nextEpisodes(ctx context.Context, deps Deps, userID int64, now time.Time, skip map[int64]bool) ([]ContinueItem, error) {
	rows, err := deps.Queries.ListNextEpisodes(ctx, db.ListNextEpisodesParams{UserID: userID, Since: db.FormatTime(now.Add(-nextUpWindow)), Viewer: viewerParam(ctx)})
	if err != nil {
		return nil, err
	}
	out := make([]ContinueItem, 0, len(rows))
	for _, r := range rows {
		if skip[r.ShowID] {
			continue
		}
		at := db.ParseTime(r.FinishedAt)
		if arrived := db.ParseTime(r.ArrivedAt); arrived.After(at) {
			at = arrived
		}
		duration := deref(r.FileDurationMs)
		if duration == 0 {
			duration = deref(r.EpisodeRuntimeMin) * 60_000
		}
		showID, epID := r.ShowID, r.EpisodeID
		out = append(out, ContinueItem{
			Kind: "episode", Title: r.ShowTitle, ShowID: &showID, EpisodeID: &epID, TMDBID: r.ShowTmdbID,
			SeasonNumber: r.SeasonNumber, EpisodeNumber: r.EpisodeNumber, Subtitle: episodeSubtitle(r.SeasonNumber, r.EpisodeNumber, r.EpisodeTitle),
			PosterPath: deref(r.ShowPosterPath), BackdropPath: deref(r.ShowBackdropPath), StillPath: deref(r.EpisodeStillPath),
			ContentRating: deref(r.ShowContentRating), Overview: r.EpisodeOverview,
			FileID: r.FileID, DurationMs: duration, UpdatedAt: at,
			Next: true, IsNew: now.Sub(db.ParseTime(r.FileAddedAt)) < newWindow,
		})
	}
	return out, nil
}

// inPlayableVersions is the first limit of items, in order, each in a file
// the person may play. The version last played, or the newest, may be one
// they can no longer play, above their quality or in a folder kept back
// from them: the card plays one they can, at the same place, and an item
// with none is left out.
func inPlayableVersions(ctx context.Context, deps Deps, items []ContinueItem, limit int) ([]ContinueItem, error) {
	v := access.From(ctx)
	out := items[:0]
	for _, item := range items {
		if len(out) == limit {
			break
		}
		if !v.PresentFile(item.FileID) {
			itemType, itemID := "movie", deref(item.MovieID)
			if item.EpisodeID != nil {
				itemType, itemID = "episode", *item.EpisodeID
			}
			id, err := playableVersion(ctx, deps, v, itemType, itemID)
			if err != nil {
				return nil, err
			}
			if id == 0 {
				continue
			}
			item.FileID = id
		}
		out = append(out, item)
	}
	return out, nil
}

// nextEpisodeIDs are the episodes Continue watching offers as their show's
// next, by show.
func nextEpisodeIDs(items []ContinueItem) map[int64]int64 {
	out := map[int64]int64{}
	for _, it := range items {
		if it.Next && it.ShowID != nil && it.EpisodeID != nil {
			out[*it.ShowID] = *it.EpisodeID
		}
	}
	return out
}

// playableVersion is a present file of a movie or episode that v can play,
// 0 for none.
func playableVersion(ctx context.Context, deps Deps, v *access.Viewer, itemType string, itemID int64) (int64, error) {
	var ids []int64
	var err error
	switch itemType {
	case "movie":
		ids, err = deps.Queries.ListPresentMovieFileIDs(ctx, &itemID)
	case "episode":
		ids, err = deps.Queries.ListPresentEpisodeFileIDs(ctx, itemID)
	}
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if v.PresentFile(id) {
			return id, nil
		}
	}
	return 0, nil
}

// seCode names an episode the way every list does: S01E02.
func seCode(season, episode int64) string {
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

// episodeSubtitle is a Continue watching card's line for an episode:
// "S01E02 Title".
func episodeSubtitle(season, episode int64, title string) string {
	return seCode(season, episode) + " " + title
}
