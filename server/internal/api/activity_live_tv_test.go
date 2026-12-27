package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
	"watchmymedia/server/internal/playback"
)

// newLiveHistoryEnv is a server with a tuner of two that never gets as far
// as a picture, so whoever starts a channel holds one of them.
func newLiveHistoryEnv(t *testing.T, log *slog.Logger) *historyEnv {
	t.Helper()
	tuner := httptest.NewServer(hdhrtest.New(nil))
	t.Cleanup(tuner.Close)
	e := newHistoryEnv(t, activity.Config{}, func(d *Deps) {
		d.Log = log
		d.LiveTV = livetv.New(d.Queries, d.Settings, func(a string) (*hdhomerun.Client, error) { return hdhomerun.New(a, hdhrtest.Transport(tuner.URL)) })
		d.Playback = playback.NewManager("ffmpeg", t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 4, slog.New(slog.DiscardHandler))
		sessions := livetv.NewSessions(d.LiveTV, d.Playback, livetv.SessionOptions{FFmpeg: "ffmpeg", Dir: t.TempDir(), Validate: LiveSignIn(d.Auth),
			Count: d.Activity.CountLive, MinPlay: d.Activity.MinPlay})
		d.LiveSessions = sessions
		if err := d.LiveTV.SetAccess(t.Context(), "everyone"); err != nil {
			t.Fatal(err)
		}
		d.Recordings = dvr.New(d.Queries, d.Settings, d.LiveTV, sessions, dvr.Options{})
		t.Cleanup(func() { d.Recordings.Close(); sessions.Close(); d.Playback.StopAll() })
	})
	if r := doJSON(t, e.client, http.MethodPost, e.URL+"/api/settings/live-tv/sources", `{"address":"tuner.test"}`, nil); r.StatusCode >= 300 {
		t.Fatalf("source: %d %s", r.StatusCode, r.Body)
	}
	return e
}

type liveStats struct {
	activity.LiveTVStats
	Recordings *dvr.Outcomes `json:"recordings"`
}

func TestLiveTVStatsAreAnAdmins(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{})
	for who, tc := range map[string]struct {
		c      *http.Client
		status int
		header []string
	}{
		"an admin":                     {e.client, http.StatusOK, nil},
		"a member":                     {e.member, http.StatusForbidden, nil},
		"an admin seeing it as one":    {e.client, http.StatusForbidden, []string{viewAsHeader, itoa(e.memberID)}},
		"someone who hasn't signed in": {http.DefaultClient, http.StatusUnauthorized, nil},
	} {
		if r := doJSON(t, tc.c, http.MethodGet, e.URL+"/api/stats/live-tv", "", nil, tc.header...); r.StatusCode != tc.status {
			t.Errorf("%s -> %d %s, want %d", who, r.StatusCode, r.Body, tc.status)
		}
	}
	var got liveStats
	if e.get(e.client, "/stats/live-tv?days=7", &got); len(got.Days) != 7 || got.Channels == nil || got.Viewings != 0 {
		t.Errorf("with nothing watched live: %+v", got)
	}
}

// A channel that finds every tuner in use is counted for whoever chose it,
// unless their history isn't recorded.
func TestLiveTVStatsCountARefusedChannel(t *testing.T) {
	t.Parallel()
	var log syncBuffer
	e := newLiveHistoryEnv(t, slog.New(slog.NewTextHandler(&log, nil)))
	var channels struct {
		Items []livetv.Channel `json:"items"`
	}
	e.get(e.client, "/live-tv/channels", &channels)
	start := func(c *http.Client, request string, channel, status int) {
		t.Helper()
		body := fmt.Sprintf(`{"channelId":%q,"requestId":%q,"quality":"480"}`, channels.Items[channel].ID, request)
		if r := doJSON(t, c, http.MethodPost, e.URL+"/api/live-tv/sessions", body, nil); r.StatusCode != status {
			t.Fatalf("%s -> %d %s, want %d", request, r.StatusCode, r.Body, status)
		}
	}
	start(e.client, "one", 0, http.StatusOK)
	start(e.client, "two", 1, http.StatusOK)
	start(e.client, "three", 0, http.StatusConflict)
	start(e.member, "four", 0, http.StatusConflict)
	if _, err := e.conn.ExecContext(t.Context(), `UPDATE users SET record_history = 0 WHERE id = ?`, e.memberID); err != nil {
		t.Fatal(err)
	}
	start(e.member, "five", 1, http.StatusConflict)
	if err := e.tracker.SaveLive(t.Context()); err != nil {
		t.Fatal(err)
	}

	var got liveStats
	e.get(e.client, "/stats/live-tv", &got)
	if len(got.Channels) != 1 || got.Channels[0].Name != channels.Items[0].Name || got.Channels[0].Number != channels.Items[0].Number ||
		got.Refused != 2 || got.Viewings != 0 || got.PlayedMs != 0 || got.Recordings == nil || got.Recordings.Reasons == nil {
		t.Errorf("after two refusals of %s: %+v", channels.Items[0].Name, got)
	}
	// The log says it each time, and who only where that is recorded.
	var told []bool
	for line := range strings.Lines(log.String()) {
		if strings.Contains(line, livetv.EveryTunerBusy) {
			told = append(told, strings.Contains(line, "user_id="))
		}
	}
	if !slices.Equal(told, []bool{true, true, false}) {
		t.Errorf("the log named someone %v, in:\n%s", told, log.String())
	}
}
