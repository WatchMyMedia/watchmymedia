package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/playlog"
)

// playLogServer is a test server whose play log is kept, on gateway g.
func playLogServer(t *testing.T, g ai.Gateway) (*testEnv, *playlog.Keeper, *slog.Logger) {
	t.Helper()
	k := playlog.NewKeeper()
	srv := newTestServerWith(t, func(d *Deps) {
		d.AI.Gateway = g
		ctx, cancel := context.WithCancel(context.Background())
		done := k.Start(ctx, playlog.Options{Conn: d.Conn, Queries: d.Queries, Gateway: g, Log: slog.New(slog.DiscardHandler)})
		t.Cleanup(func() { cancel(); <-done })
		d.AI.Matching.PlayLog = k
	})
	return srv, k, slog.New(logline.Wrap(slog.DiscardHandler, k))
}

// addPlay adds a play of the test server's file.
func addPlay(t *testing.T, srv *testEnv, public string) int64 {
	t.Helper()
	ctx := t.Context()
	var h int64
	if err := srv.conn.QueryRowContext(ctx, `INSERT INTO history_items (item_type, item_id, title) VALUES ('file', 1, 'Heat')
		ON CONFLICT DO UPDATE SET title = title RETURNING id`).Scan(&h); err != nil {
		t.Fatal(err)
	}
	r, err := srv.conn.ExecContext(ctx, `INSERT INTO plays (public_id, user_name, history_item_id, media_file_id, item_type, started_at, last_seen_at, mode, local_day, local_hour, local_weekday)
		VALUES (?, 'admin', ?, 1, 'file', '2026-12-01T20:00:00Z', '2026-12-01T20:30:00Z', 'transcode', '2026-12-01', 20, 2)`, public, h)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := r.LastInsertId()
	return id
}

func TestPlayLogRoutes(t *testing.T) {
	t.Parallel()
	g := aitest.New()
	srv, k, log := playLogServer(t, g)
	ctx := t.Context()
	id := addPlay(t, srv, "p-log")
	quiet := addPlay(t, srv, "p-quiet")
	log.Info("playback session started", "play", "p-log", "mode", "transcode", "ip", "192.168.1.9")
	log.Info("variant playlist served", "play", "p-log")
	log.Warn("playback segment not ready", "play", "p-log", "segment", 3)
	k.Flush(ctx)
	path := func(id int64, what string) string {
		return fmt.Sprintf("%s/api/history/plays/%d/%s", srv.URL, id, what)
	}

	var l PlayLog
	if got := doJSON(t, srv.client, http.MethodGet, path(id, "log?all=true"), "", &l); got.StatusCode != 200 || l.Total != 3 || len(l.Lines) != 3 || l.Explanation != nil || l.Sends == "" {
		t.Fatalf("all lines -> %d %+v", got.StatusCode, l)
	}
	// What Explain would send, and never sends, as phrases a page puts in
	// its own sentences.
	if l.Sends != "this play's record, the file's format, the kind of device and its 3 log lines" || l.NotSent != "addresses, folder paths or the person's name" {
		t.Errorf("sends %q, never %q", l.Sends, l.NotSent)
	}
	if strings.Contains(string(mustJSON(t, l)), "192.168") {
		t.Errorf("a line keeps an address: %+v", l.Lines)
	}
	var worth PlayLog
	if got := doJSON(t, srv.client, http.MethodGet, path(id, "log"), "", &worth); got.StatusCode != 200 || len(worth.Lines) != 2 || worth.Total != 3 {
		t.Errorf("lines worth reading -> %d %+v", got.StatusCode, worth.Lines)
	}
	if got := doJSON(t, srv.client, http.MethodGet, path(999, "log"), "", nil); got.StatusCode != http.StatusNotFound {
		t.Errorf("no such play -> %d", got.StatusCode)
	}

	// A failed call is a failure in the reply, and nothing is kept.
	g.Fail(ai.Explain, &ai.Error{Reason: ai.ReasonProvider, Detail: "no answer in time"})
	var out PlayExplained
	if got := doJSON(t, srv.client, http.MethodPost, path(id, "explain"), "", &out); got.StatusCode != 200 || out.Failure == nil || out.Failure.Reason != "provider" || out.Explanation != nil {
		t.Errorf("failed explain -> %d %+v", got.StatusCode, out)
	}
	g.Fail(ai.Explain, nil)
	g.Script(ai.Explain, aitest.Form(map[string]any{"summary": "The converter fell behind.", "cause": "Software conversion.", "try": "Turn on hardware conversion.", "lines": []int{3}}))
	out = PlayExplained{}
	if got := doJSON(t, srv.client, http.MethodPost, path(id, "explain"), "", &out); got.StatusCode != 200 || out.Explanation == nil || out.Failure != nil ||
		out.Explanation.Summary != "The converter fell behind." || len(out.Explanation.Lines) != 1 || out.Explanation.Lines[0] != 3 || out.Explanation.Key == nil {
		t.Fatalf("explain -> %d %+v", got.StatusCode, out)
	}
	l = PlayLog{}
	if got := doJSON(t, srv.client, http.MethodGet, path(id, "log?all=true"), "", &l); got.StatusCode != 200 || l.Explanation == nil || !l.Lines[2].Marked || l.Lines[0].Marked {
		t.Errorf("log after explaining -> %d %+v", got.StatusCode, l)
	}
	if got := doJSON(t, srv.client, http.MethodPost, path(quiet, "explain"), "", nil); got.StatusCode != http.StatusConflict {
		t.Errorf("explain a play with no lines -> %d, want 409", got.StatusCode)
	}
	if got := doJSON(t, srv.client, http.MethodPost, path(999, "explain"), "", nil); got.StatusCode != http.StatusNotFound {
		t.Errorf("explain no play -> %d, want 404", got.StatusCode)
	}

	// With AI off the lines still show, and explaining is refused with
	// the type apps read.
	off, k2, log2 := playLogServer(t, ai.Off{})
	offID := addPlay(t, off, "p-off")
	log2.Info("playback session started", "play", "p-off")
	k2.Flush(ctx)
	if got := doJSON(t, off.client, http.MethodGet, fmt.Sprintf("%s/api/history/plays/%d/log", off.URL, offID), "", &l); got.StatusCode != 200 || len(l.Lines) != 1 {
		t.Errorf("lines with AI off -> %d %+v", got.StatusCode, l)
	}
	got := doJSON(t, off.client, http.MethodPost, fmt.Sprintf("%s/api/history/plays/%d/explain", off.URL, offID), "", nil)
	var p struct{ Type string }
	_ = json.Unmarshal(got.Body, &p)
	if got.StatusCode != http.StatusForbidden || !strings.HasSuffix(p.Type, "ai-unavailable") {
		t.Errorf("explain with AI off -> %d %s", got.StatusCode, got.Body)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
