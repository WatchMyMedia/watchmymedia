package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/livetv/dvr"
)

type StatsLiveTVInput struct {
	Days int `query:"days" minimum:"0" maximum:"36500" default:"30" doc:"Today and the days before it, so many in all, in the server's time zone; 0 is all time."`
}

type StatsLiveTVOutput struct {
	Body struct {
		activity.LiveTVStats
		Recordings *dvr.Outcomes `json:"recordings,omitempty" required:"false" doc:"The recordings that started in the period. Absent on a server that can't record."`
	}
}

// registerActivityLiveTV adds what was watched live. Its totals name nobody,
// but in a small household which channel was on when may still tell who had
// it on, so they are an admin's.
func registerActivityLiveTV(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "getStatsLiveTV",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/live-tv",
		Summary:     "What was watched live: each day and each channel, and when no tuner was free (admin)",
		Description: "The server keeps one total for each channel and day, with nobody's name and no programs; the history lists nothing watched live. Someone whose history isn't recorded isn't counted. What is being watched now is up to a minute behind.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *StatsLiveTVInput) (*StatsLiveTVOutput, error) {
		if err := activityAdmin(ctx, deps); err != nil {
			return nil, err
		}
		out := &StatsLiveTVOutput{}
		var err error
		if out.Body.LiveTVStats, err = deps.Activity.LiveTV(ctx, in.Days); err != nil || deps.Recordings == nil {
			return out, err
		}
		out.Body.Recordings, err = deps.Recordings.Outcomes(ctx, deps.Activity.Since(in.Days))
		return out, err
	})
}
