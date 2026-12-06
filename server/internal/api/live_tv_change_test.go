package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
	"watchmymedia/server/internal/playback"
)

// startLiveTV's replaces changes channel in one request (API level 42): with
// a tuner and a conversion free, the reply names the session being left,
// which plays on meanwhile. A start without it is the start older clients
// make, and ends nothing.
func TestLiveTVChangeInOneRequest(t *testing.T) {
	t.Parallel()
	tuner := httptest.NewServer(hdhrtest.New(hdhrtest.Broadcast("ffmpeg")))
	t.Cleanup(tuner.Close)
	var pm *playback.Manager
	srv := newTestServerWith(t, func(d *Deps) {
		d.LiveTV = livetv.New(d.Queries, d.Settings, func(a string) (*hdhomerun.Client, error) { return hdhomerun.New(a, hdhrtest.Transport(tuner.URL)) })
		pm = playback.NewManager("ffmpeg", t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 2, slog.New(slog.DiscardHandler))
		d.Playback = pm
		sessions := livetv.NewSessions(d.LiveTV, pm, livetv.SessionOptions{FFmpeg: "ffmpeg", Dir: t.TempDir(), Validate: func(ctx context.Context, id string) (livetv.Owner, error) {
			u, err := d.Auth.ValidateSignIn(ctx, id)
			return liveOwner(u), err
		}})
		d.LiveSessions = sessions
		t.Cleanup(sessions.Close)
	})
	t.Cleanup(pm.StopAll)
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/live-tv/sources", `{"address":"tuner.test"}`, nil); r.StatusCode >= 300 {
		t.Fatalf("source: %d %s", r.StatusCode, r.Body)
	}
	var channels struct {
		Items []livetv.Channel `json:"items"`
	}
	doJSON(t, srv.client, "GET", srv.URL+"/api/live-tv/channels", "", &channels)
	start := func(body string) livetv.SessionView {
		t.Helper()
		var v livetv.SessionView
		if r := doJSON(t, srv.client, "POST", srv.URL+"/api/live-tv/sessions", body, &v); r.StatusCode != 200 {
			t.Fatalf("start %s: %d %s", body, r.StatusCode, r.Body)
		}
		return v
	}
	status := func(id string, wait bool) livetv.SessionView {
		t.Helper()
		query := ""
		if wait {
			query = "?waitMs=10000"
		}
		var v livetv.SessionView
		if r := doJSON(t, srv.client, "GET", srv.URL+"/api/live-tv/sessions/"+id+query, "", &v); r.StatusCode != 200 {
			t.Fatalf("status: %d %s", r.StatusCode, r.Body)
		}
		return v
	}
	playing := func(id string) {
		t.Helper()
		// A busy runner may take longer than one wait to tune.
		for range 3 {
			if status(id, true).State == "playing" {
				return
			}
		}
		t.Fatalf("%s never played", id)
	}
	a := start(fmt.Sprintf(`{"channelId":%q,"requestId":"a","quality":"480"}`, channels.Items[0].ID))
	if a.Replacing != "" {
		t.Fatalf("a start without replaces names %q", a.Replacing)
	}
	playing(a.ID)
	b := start(fmt.Sprintf(`{"channelId":%q,"requestId":"b","quality":"480","replaces":%q}`, channels.Items[1].ID, a.ID))
	if b.Replacing != a.ID {
		t.Fatalf("change reply names %q, want %q", b.Replacing, a.ID)
	}
	if v := status(a.ID, false); v.State != "playing" {
		t.Fatalf("old channel during the change: %s", v.State)
	}
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/live-tv/sessions", `{"channelId":"x","requestId":"c","replaces":"`+strings.Repeat("x", 65)+`"}`, nil); r.StatusCode != 422 {
		t.Errorf("a replaces over 64 characters -> %d, want 422", r.StatusCode)
	}
	for _, id := range []string{b.ID, a.ID} {
		if r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/live-tv/sessions/"+id, "", nil); r.StatusCode >= 300 {
			t.Fatalf("stop: %d %s", r.StatusCode, r.Body)
		}
	}
}
