package api

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
)

// Every file play start is timed step by step, so a slow start can say what
// held it: the steps before the decision, and for a session the storage
// check, the session, the process slot, ffmpeg and the first segment.
func TestFilePlayStartsAreTimedStepByStep(t *testing.T) {
	t.Parallel()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	mgr := playback.NewManager(ffmpeg, filepath.Join(t.TempDir(), "transcode"), playback.Capabilities{}, time.Minute, 8, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(mgr.StopAll)
	srv := newTestServerWith(t, func(d *Deps) { d.Playback = mgr })
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "Clip (2020).mkv")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=10:duration=20",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=20", "-c:v", "mpeg4", "-c:a", "aac", "-shortest", path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	probeJSON := `{"container":"matroska","durationMs":20000,"video":[{"index":0,"codec":"mpeg4","width":64,"height":64}],"audio":[{"index":1,"codec":"aac","channels":2,"default":true}],"subtitles":[]}`
	f, err := srv.q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: srv.fileLibrary(t, path), Path: path, Size: 1, Mtime: db.FormatTime(time.Now()), AddedAt: db.FormatTime(time.Now()),
		Parsed: "{}", Probe: &probeJSON, LastSeenAt: db.FormatTime(time.Now()), SeenInScan: 1})
	if err != nil {
		t.Fatal(err)
	}
	play := func(containers string) {
		t.Helper()
		body := `{"profile":{"containers":` + containers + `,"videoCodecs":["mpeg4"],"audioCodecs":["aac"]}}`
		res, err := srv.client.Post(srv.URL+fmt.Sprintf("/api/files/%d/playback", f.ID), "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("play %s -> %d", containers, res.StatusCode)
		}
	}
	play(`["mkv"]`) // direct
	play(`["mp4"]`) // a remux session

	starts := mgr.RecentStarts()
	if len(starts) != 2 {
		t.Fatalf("recorded %d starts", len(starts))
	}
	names := func(r playback.StartRecord) []string {
		out := make([]string, len(r.Steps))
		for i, s := range r.Steps {
			out[i] = s.Name
		}
		return out
	}
	inOrder := func(got, want []string) bool {
		i := 0
		for _, name := range got {
			if i < len(want) && name == want[i] {
				i++
			}
		}
		return i == len(want)
	}
	before := []string{"file", "path", "sidecars", "encoders", "preferences", "decision", "upload", "watch"}
	direct, remux := starts[0], starts[1]
	if direct.Kind != "file" || direct.Mode != "direct" || direct.Failed || !inOrder(names(direct), append(slices.Clone(before), "extras", "activity")) {
		t.Fatalf("direct start: %+v", direct)
	}
	if slices.Contains(names(direct), "first_segment") {
		t.Fatalf("a direct play has no first segment: %v", names(direct))
	}
	session := append(slices.Clone(before), "storage", "session", "process_slot", "ffmpeg", "first_segment", "extras", "activity")
	if remux.Mode != "remux" || remux.Failed || !inOrder(names(remux), session) {
		t.Fatalf("remux start: %v (%+v)", names(remux), remux)
	}
	var sum int64
	for _, s := range remux.Steps {
		sum += s.Ms
	}
	if sum > remux.TotalMs || remux.TotalMs-sum > int64(len(remux.Steps)) {
		t.Fatalf("steps add to %d ms of %d", sum, remux.TotalMs)
	}
}
