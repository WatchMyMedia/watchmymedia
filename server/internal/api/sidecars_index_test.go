package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/sidecars"
)

// A play's subtitle files come from what the scanner saw: the decision
// offers one the index knows of, though the folder holds none, so starting
// the play never listed the folder.
func TestPlayStartTakesSubtitleFilesFromTheIndex(t *testing.T) {
	t.Parallel()
	idx := sidecars.New()
	srv := newTestServerWith(t, func(d *Deps) { d.Sidecars = idx })
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "Clip (2020).mkv")
	if err := os.WriteFile(path, []byte("not really a film"), 0o600); err != nil {
		t.Fatal(err)
	}
	idx.Set(filepath.Dir(path), []string{"Clip (2020).en.srt"})
	probeJSON := `{"container":"matroska","durationMs":20000,"video":[{"index":0,"codec":"h264","width":64,"height":64}],"audio":[{"index":1,"codec":"aac","channels":2,"default":true}],"subtitles":[]}`
	f, err := srv.q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: srv.fileLibrary(t, path), Path: path, Size: 1, Mtime: db.FormatTime(time.Now()), AddedAt: db.FormatTime(time.Now()),
		Parsed: "{}", Probe: &probeJSON, LastSeenAt: db.FormatTime(time.Now()), SeenInScan: 1})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"profile":{"containers":["mkv"],"videoCodecs":["h264"],"audioCodecs":["aac"],"subtitleFormats":["vtt","srt"]}}`
	res, err := srv.client.Post(srv.URL+fmt.Sprintf("/api/files/%d/playback", f.ID), "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("play -> %d", res.StatusCode)
	}
	var d playback.Decision
	if err := json.NewDecoder(res.Body).Decode(&d); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range d.Subtitles {
		found = found || s.ID == "x0"
	}
	if !found {
		t.Fatalf("the index's subtitle file was not offered: %+v", d.Subtitles)
	}
}
