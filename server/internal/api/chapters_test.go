package api

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// chapterProbe is a stored probe of a five-minute clip with chapters, as
// the scanner keeps it today (extended) or as it kept it before chapters
// were kept.
func chapterProbe(t *testing.T, chapters []probe.Chapter, extended bool) string {
	t.Helper()
	info := &probe.MediaInfo{Container: "mov", DurationMs: 300_000,
		Video:     []probe.VideoStream{{Index: 0, Codec: "h264", Width: 1280, Height: 720}},
		Audio:     []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, Default: true}},
		Subtitles: []probe.SubtitleStream{}, Chapters: chapters, Extended: extended}
	raw, err := probe.Encode(info)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A file's chapters come on its playback decision (API level 45): named
// ones with their names, numbered ones as marks alone, and none for a file
// with fewer than two or whose stored probe predates chapters.
func TestDecisionChapters(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	dir := t.TempDir()
	add := func(name, probeJSON string) int64 {
		t.Helper()
		path := filepath.Join(dir, name+".mp4")
		if err := os.WriteFile(path, []byte("0123456789abcdef"), 0o600); err != nil {
			t.Fatal(err)
		}
		now := db.FormatTime(time.Now())
		f, err := srv.q.UpsertMediaFile(t.Context(), db.UpsertMediaFileParams{LibraryID: srv.fileLibrary(t, path), Path: path, Size: 16,
			Mtime: now, AddedAt: now, Parsed: "{}", Probe: &probeJSON, LastSeenAt: now, SeenInScan: 1})
		if err != nil {
			t.Fatal(err)
		}
		return f.ID
	}
	named := []probe.Chapter{{StartMs: 0, EndMs: 60_000, Title: "Cold open"}, {StartMs: 60_000, EndMs: 280_000, Title: "The Heist"},
		{StartMs: 280_000, EndMs: 300_000, Title: "End Credits"}}
	unnamed := []probe.Chapter{{StartMs: 0, Title: "Chapter 01"}, {StartMs: 100_000, Title: "Chapter 02"}, {StartMs: 200_000, Title: "00:03:20.000"}}
	cases := []struct {
		name  string
		probe string
		want  []playback.Chapter
	}{
		{"named", chapterProbe(t, named, true), []playback.Chapter{{StartMs: 0, Name: "Cold open"}, {StartMs: 60_000, Name: "The Heist"}, {StartMs: 280_000, Name: "End Credits"}}},
		{"unnamed", chapterProbe(t, unnamed, true), []playback.Chapter{{StartMs: 0}, {StartMs: 100_000}, {StartMs: 200_000}}},
		{"one", chapterProbe(t, named[:1], true), nil},
		{"none", chapterProbe(t, nil, true), nil},
		// Probed before chapters were kept: none, and no ffprobe for them.
		{"older probe", chapterProbe(t, named, false), nil},
	}
	for _, c := range cases {
		id := add(c.name, c.probe)
		var d playback.Decision
		res := doJSON(t, srv.client, http.MethodPost, srv.URL+fmt.Sprintf("/api/files/%d/playback", id),
			`{"profile":{"containers":["mp4"],"videoCodecs":["h264"],"audioCodecs":["aac"]}}`, &d)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: decision -> %d %s", c.name, res.StatusCode, res.Body)
		}
		if !reflect.DeepEqual(d.Chapters, c.want) {
			t.Errorf("%s: chapters = %+v, want %+v", c.name, d.Chapters, c.want)
		}
		if c.want == nil && bytes.Contains(res.Body, []byte(`"chapters"`)) {
			t.Errorf("%s: the reply names chapters: %s", c.name, res.Body)
		}
	}
}

// A recording still being written sends no chapters, whatever its probe
// says.
func TestGrowingDecisionHasNoChapters(t *testing.T) {
	t.Parallel()
	info, err := probe.Parse(chapterProbe(t, []probe.Chapter{{StartMs: 0, Title: "A"}, {StartMs: 1000, Title: "B"}}, true))
	if err != nil {
		t.Fatal(err)
	}
	d := playback.Decision{Growing: &playback.Growing{}}
	addChapters(info, &d)
	if d.Chapters != nil {
		t.Errorf("growing recording's chapters = %+v", d.Chapters)
	}
	d.Growing = nil
	addChapters(info, &d)
	if len(d.Chapters) != 2 {
		t.Errorf("finished file's chapters = %+v", d.Chapters)
	}
}

// A download's decision carries the chapters too, for the offline player.
func TestOfflineDecisionChapters(t *testing.T) {
	t.Parallel()
	e := newOfflineEnv(t, nil)
	stored := chapterProbe(t, []probe.Chapter{{StartMs: 0, Title: "Opening"}, {StartMs: 120_000, Title: "Chapter 2"}}, true)
	if _, err := e.conn.ExecContext(t.Context(), `UPDATE media_files SET probe = ? WHERE id = ?`, stored, e.file.ID); err != nil {
		t.Fatal(err)
	}
	d, code := e.download(t, e.admin, "admin-phone", "")
	if code != http.StatusCreated || d.Decision == nil {
		t.Fatalf("download -> %d %+v", code, d)
	}
	want := []playback.Chapter{{StartMs: 0, Name: "Opening"}, {StartMs: 120_000}}
	if !reflect.DeepEqual(d.Decision.Chapters, want) {
		t.Errorf("download's chapters = %+v, want %+v", d.Decision.Chapters, want)
	}
}

// Chapters came with API level 45, as an optional field: the Swift client
// rejects a reply that lacks a required one, and older servers send none.
func TestChaptersLevelAndOptionalContract(t *testing.T) {
	t.Parallel()
	if APILevel < 45 {
		t.Fatalf("APILevel = %d; chapters need 45", APILevel)
	}
	srv := newTestServer(t)
	var info ServerInfo
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/server", "", &info)
	if info.APILevel != APILevel {
		t.Errorf("server says level %d, want %d", info.APILevel, APILevel)
	}
	type schema struct {
		Required   []string
		Properties map[string]any
	}
	var doc struct {
		Components struct {
			Schemas map[string]schema
		}
	}
	doJSON(t, srv.client, http.MethodGet, srv.URL+OpenAPIPath+".json", "", &doc)
	decision, chapter := doc.Components.Schemas["Decision"], doc.Components.Schemas["Chapter"]
	if _, ok := decision.Properties["chapters"]; !ok || slices.Contains(decision.Required, "chapters") {
		t.Errorf("decision's chapters must be an optional field: required %v", decision.Required)
	}
	if !slices.Contains(chapter.Required, "startMs") || slices.Contains(chapter.Required, "name") {
		t.Errorf("a chapter needs startMs and only startMs: required %v", chapter.Required)
	}
}
