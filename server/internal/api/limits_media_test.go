package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/livetv/guide"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/scanner"
)

// The media routes with limits: a file a person may not have answers as
// one that doesn't exist, wherever it is served, and a file above their
// quality plays converted down to it. The leak test walks the reads; these
// cover what it can't: plays, plans, downloads and what happens after.

// missingFile is a file id no test makes.
const missingFile = 999999

// playProfile plays the limits world's files directly: Matroska, H.264.
const playProfile = `{"containers":["mkv"],"videoCodecs":["h264"],"audioCodecs":["aac"],"subtitleFormats":["webvtt"]}`

// saveMemberLimits replaces the member's limits with body (without its
// version, which it reads first).
func saveMemberLimits(t *testing.T, srv *testEnv, w limitsWorld, body string) {
	t.Helper()
	path := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	var st UserLimitsState
	doJSON(t, srv.client, http.MethodGet, path, "", &st)
	version := int64(0)
	if st.Limits != nil {
		version = st.Limits.Version
	}
	body = strings.TrimSuffix(body, "}") + fmt.Sprintf(`,"version":%d}`, version)
	if r := doJSON(t, srv.client, http.MethodPut, path, body, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("saving the member's limits: %d %s", r.StatusCode, r.Body)
	}
}

// sameAsMissing checks that a request about each hidden file answers as the
// same request about a file that doesn't exist.
func sameAsMissing(t *testing.T, c *http.Client, method, url func(id int64) string, body string, hidden []int64, header ...string) {
	t.Helper()
	missing := doJSON(t, c, method(missingFile), url(missingFile), body, nil, header...)
	if missing.StatusCode < 400 {
		t.Fatalf("%s %s for a missing file: %d", method(missingFile), url(missingFile), missing.StatusCode)
	}
	for _, id := range hidden {
		got := doJSON(t, c, method(id), url(id), body, nil, header...)
		if got.StatusCode != missing.StatusCode {
			t.Errorf("%s %s answers %d %.200s, and %d for a file that doesn't exist", method(id), url(id), got.StatusCode, got.Body, missing.StatusCode)
		}
	}
}

func method(m string) func(int64) string { return func(int64) string { return m } }

func TestLimitsMediaHiddenFileIsMissing(t *testing.T) {
	t.Parallel()
	skipPlayingOnWindows(t)
	srv := newTestServerWith(t, castServerDeps)
	w := seedLimitsWorld(t, srv)
	// Hidden by its rating, and outside the member's folders.
	hidden := []int64{w.hiddenFile, w.outFile}
	at := func(suffix string) func(int64) string {
		return func(id int64) string { return fmt.Sprintf("%s/api/files/%d%s", srv.URL, id, suffix) }
	}
	play := `{"profile":` + playProfile + `}`
	sameAsMissing(t, w.member, method(http.MethodPost), at("/playback"), play, hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/stream"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/subtitles/s0.vtt"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/subtitles/x0.vtt?v=1"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/subtitles/search"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/trickplay"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/trickplay/v1/0.jpg"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodPut), at("/subtitles/s0/timing"), `{"timingMs":500}`, hidden)
	sameAsMissing(t, w.member, method(http.MethodPut), at("/subtitles/x0/timing?v=1"), `{"timingMs":500}`, hidden)
	sameAsMissing(t, w.member, method(http.MethodPost), at("/subtitles/x0/sync"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodPut), at("/subtitles/x0/sync"), `{"use":"original"}`, hidden)

	// The file the member can see plays.
	var d playback.Decision
	if r := doJSON(t, w.member, http.MethodPost, at("/playback")(w.visibleFile), play, &d); r.StatusCode != http.StatusOK || d.Mode != playback.ModeDirect {
		t.Fatalf("playing the visible film: %d %s", r.StatusCode, r.Body)
	}

	// Plans leave a hidden file out, as a missing one.
	var plans PlanList
	body := fmt.Sprintf(`{"profile":%s,"fileIds":[%d,%d,%d,%d]}`, playProfile, w.hiddenFile, w.outFile, missingFile, w.visibleFile)
	doJSON(t, w.member, http.MethodPost, srv.URL+"/api/playback/plans", body, &plans)
	if len(plans.Items) != 1 || plans.Items[0].FileID != w.visibleFile {
		t.Errorf("plans for hidden, missing and visible files: %+v", plans.Items)
	}

	// A cast token acts as its sender: the same files are refused.
	var ct CastToken
	if r := doJSON(t, w.member, http.MethodPost, srv.URL+"/api/auth/cast-token", "", &ct); r.StatusCode != http.StatusOK {
		t.Fatalf("cast token: %d %s", r.StatusCode, r.Body)
	}
	receiver := &http.Client{}
	bearer := []string{"Authorization", "Bearer " + ct.Token}
	sameAsMissing(t, receiver, method(http.MethodPost), at("/playback"), play, hidden, bearer...)
	if r := doJSON(t, receiver, http.MethodPost, at("/playback")(w.visibleFile), play, nil, bearer...); r.StatusCode != http.StatusOK {
		t.Errorf("casting the visible film: %d %s", r.StatusCode, r.Body)
	}

	// An admin plays everything.
	if r := doJSON(t, srv.client, http.MethodPost, at("/playback")(w.hiddenFile), play, nil); r.StatusCode != http.StatusOK {
		t.Errorf("an admin playing the R film: %d %s", r.StatusCode, r.Body)
	}
}

// seedTallKite adds a PG film in the member's kids' folder whose only file
// is 4K, and returns that file. The member's visible set takes it in at
// their next save.
func seedTallKite(t *testing.T, srv *testEnv) int64 {
	t.Helper()
	ctx := t.Context()
	res, err := srv.conn.ExecContext(ctx, `INSERT INTO movies (library_id, tmdb_id, title, year, genres, rating, content_rating, overview, credits)
		VALUES (1, 9610, 'Tall Kite', 2001, '["Drama"]', 7.1, 'PG', 'Tall Kite overview', '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	movie, _ := res.LastInsertId()
	res, err = srv.conn.ExecContext(ctx, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, probe, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
		VALUES (1, '/k/Tall Kite (2001).mkv', 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}',
		'{"container":"matroska","durationMs":5000,"video":[{"codec":"h264","width":3840,"height":2160}],"audio":[],"subtitles":[]}',
		2160, 3840, 'h264', 'matroska', 5000, '2026-11-01T10:00:00.000Z', 'matched', ?)`, movie)
	if err != nil {
		t.Fatal(err)
	}
	file, _ := res.LastInsertId()
	return file
}

// memberFolders are the member's folders and band in limitsWorld, for a
// save that changes something else.
func memberFolders(w limitsWorld) string {
	return fmt.Sprintf(`"allFolders":false,"folderIds":[%d,%d],"ratingBand":"olderKids","titles":[]`, w.kidsFolder, w.tvFolder)
}

// A body that names a key twice is refused, not read by the last one: what
// was checked and what is saved are then the same value.
func TestLimitsRefuseAKeyNamedTwice(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	path := fmt.Sprintf("%s/api/users/%d/limits", srv.URL, w.memberID)
	body := `{` + memberFolders(w) + `,"ratingBand":"littleKids","version":0}`
	if r := doJSON(t, srv.client, http.MethodPut, path, body, nil); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("a body with ratingBand twice: %d %s", r.StatusCode, r.Body)
	}
	var st UserLimitsState
	doJSON(t, srv.client, http.MethodGet, path, "", &st)
	if st.Limits != nil && st.Limits.RatingBand == "littleKids" {
		t.Errorf("the refused body was saved: %+v", st.Limits)
	}
}

// A file above the person's quality is hidden, or with convertAbove plays
// converted down to it and never as it is; a file within it plays as asked.
func TestLimitsMediaQualityCap(t *testing.T) {
	t.Parallel()
	skipPlayingOnWindows(t)
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	tall := seedTallKite(t, srv)
	folders := memberFolders(w)
	plan := func(file int64) (PlaybackPlan, bool) {
		var out PlanList
		doJSON(t, w.member, http.MethodPost, srv.URL+"/api/playback/plans", fmt.Sprintf(`{"profile":%s,"fileIds":[%d]}`, playProfile, file), &out)
		if len(out.Items) != 1 {
			return PlaybackPlan{}, false
		}
		return out.Items[0], true
	}

	saveMemberLimits(t, srv, w, `{`+folders+`,"maxQuality":"1080p"}`)
	if p, ok := plan(tall); ok {
		t.Errorf("a 4K file at a 1080p limit is offered: %+v", p)
	}
	if p, ok := plan(w.visibleFile); !ok || p.Mode != playback.ModeDirect {
		t.Errorf("a 1080p file at a 1080p limit: %+v %t", p, ok)
	}

	saveMemberLimits(t, srv, w, `{`+folders+`,"maxQuality":"1080p","convertAbove":true}`)
	p, ok := plan(tall)
	if !ok || p.Mode == playback.ModeDirect || p.Video.Copy || p.Video.Height > 1080 || p.Video.Width > 1920 {
		t.Errorf("a 4K file converted down to 1080p: %+v %t", p, ok)
	}
	if p, ok := plan(w.visibleFile); !ok || p.Mode != playback.ModeDirect {
		t.Errorf("a 1080p file still plays as it is: %+v %t", p, ok)
	}
	// Asking for the original changes nothing.
	var d playback.Decision
	r := doJSON(t, w.member, http.MethodPost, fmt.Sprintf("%s/api/files/%d/playback", srv.URL, tall), `{"quality":"original","profile":`+playProfile+`}`, &d)
	if r.StatusCode == http.StatusOK && (d.Mode == playback.ModeDirect || d.Protocol == "file") {
		t.Errorf("the original of a 4K file at a 1080p limit: %+v", d)
	}
	// Nobody else is capped.
	var admin PlanList
	doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/playback/plans", fmt.Sprintf(`{"profile":%s,"fileIds":[%d]}`, playProfile, tall), &admin)
	if len(admin.Items) != 1 || admin.Items[0].Mode != playback.ModeDirect {
		b, _ := json.Marshal(admin)
		t.Errorf("an admin's plan for the 4K file: %s", b)
	}
}

// Downloads: planning or making one of a hidden file is refused as for a
// missing file; one already made of something the person can no longer see
// reads as revoked for access, leaves their list and names nothing; a file
// above their quality downloads converted down to it.
func TestLimitsMediaDownloads(t *testing.T) {
	t.Parallel()
	skipPlayingOnWindows(t)
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	tall := seedTallKite(t, srv)
	ctx := t.Context()
	if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings/offline", `{"access":"everyone"}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("offline access: %d %s", r.StatusCode, r.Body)
	}
	at := func(suffix string) func(int64) string {
		return func(id int64) string { return fmt.Sprintf("%s/api/files/%d%s", srv.URL, id, suffix) }
	}
	client := `"client":{"deviceId":"limits-phone","name":"Phone"}`
	hidden := []int64{w.hiddenFile, w.outFile}
	sameAsMissing(t, w.member, method(http.MethodPost), at("/offline/plan"), `{"profile":`+playProfile+`}`, hidden)
	sameAsMissing(t, w.member, method(http.MethodPost), at("/offline"), `{"profile":`+playProfile+`,`+client+`}`, hidden)

	// A download of the film the member can see, and one of the R film
	// made before their limits hid it.
	var visible OfflineDownload
	if r := doJSON(t, w.member, http.MethodPost, at("/offline")(w.visibleFile), `{"profile":`+playProfile+`,`+client+`}`, &visible); r.StatusCode != http.StatusCreated {
		t.Fatalf("downloading the visible film: %d %s", r.StatusCode, r.Body)
	}
	var key string
	if err := srv.conn.QueryRowContext(ctx, `SELECT device_key FROM offline_downloads WHERE public_id = ?`, visible.ID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	item, _ := json.Marshal(activity.Item{Type: "movie", ItemID: w.ratedMovie, MovieID: &w.ratedMovie, Title: "Zebrahidden Night"})
	file := w.hiddenFile
	rec, err := srv.q.CreateOfflineDownload(ctx, db.CreateOfflineDownloadParams{PublicID: "zzzzzzzzzzzzzzzz", UserID: w.memberID, DeviceKey: key, DeviceName: "Phone",
		MediaFileID: &file, ItemType: "movie", ItemID: w.ratedMovie, Item: string(item), FileSize: 1000, FileMtime: "2020-01-01T00:00:00.000Z",
		Mode: "direct", Quality: "original", Request: fmt.Sprintf(`{"fileId":%d}`, file), SizeBytes: 1000})
	if err != nil {
		t.Fatal(err)
	}

	var list OfflineDownloadList
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/offline/downloads", "", &list)
	if len(list.Items) != 1 || list.Items[0].ID != visible.ID {
		t.Errorf("the member's downloads: %+v", list.Items)
	}
	var sync OfflineSync
	if r := doJSON(t, w.member, http.MethodPost, srv.URL+"/api/offline/sync", `{"sentAt":"2026-11-30T10:00:00Z",`+client+`}`, &sync); r.StatusCode != http.StatusOK {
		t.Fatalf("sync: %d %s", r.StatusCode, r.Body)
	}
	states := map[string]OfflineDownload{}
	for _, d := range sync.Downloads {
		states[d.ID] = d
	}
	if d := states[rec.PublicID]; d.State != offlineRevoked || d.RevokedBy != "access" || d.Item.Title != "" {
		t.Errorf("the hidden film's download at sync: %+v", d)
	}
	if d := states[visible.ID]; d.State != offlineReady {
		t.Errorf("the visible film's download at sync: %+v", d)
	}
	if b, _ := json.Marshal(sync); strings.Contains(strings.ToLower(string(b)), leakMarker) {
		t.Errorf("sync names the hidden film: %s", b)
	}
	if r := doJSON(t, w.member, http.MethodPost, srv.URL+"/api/offline/downloads/"+rec.PublicID+"/token", "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("a token for the hidden film's download: %d", r.StatusCode)
	}
	if r := doJSON(t, w.member, http.MethodGet, srv.URL+"/api/offline/"+rec.PublicID+"/stream", "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("fetching the hidden film's download: %d", r.StatusCode)
	}
	// Progress made offline on it goes nowhere, as for a deleted file.
	progress := fmt.Sprintf(`{"sentAt":"2026-11-30T10:00:00Z",%s,"progress":[{"fileId":%d,"positionMs":1000,"durationMs":5000,"at":"2026-11-30T09:00:00Z"}]}`, client, w.hiddenFile)
	doJSON(t, w.member, http.MethodPost, srv.URL+"/api/offline/sync", progress, &sync)
	if len(sync.Progress) != 1 || sync.Progress[0].Outcome != "unavailable" {
		t.Errorf("offline progress on the hidden film: %+v", sync.Progress)
	}
	// An admin sees it, revoked for access, with its title.
	var all OfflineDownloadList
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/offline/downloads?all=true", "", &all)
	found := false
	for _, d := range all.Items {
		if d.ID == rec.PublicID {
			found = d.State == offlineRevoked && d.RevokedBy == "access" && d.Item.Title == "Zebrahidden Night"
		}
	}
	if !found {
		t.Errorf("an admin's list of everyone's downloads: %+v", all.Items)
	}

	// Hiding the visible film by name revokes its download too.
	saveMemberLimits(t, srv, w, `{"allFolders":false,"folderIds":[`+fmt.Sprint(w.kidsFolder)+`],"ratingBand":"olderKids","titles":[{"type":"movie","tmdbId":9601,"allow":false}]}`)
	doJSON(t, w.member, http.MethodPost, srv.URL+"/api/offline/sync", `{"sentAt":"2026-11-30T10:00:00Z",`+client+`}`, &sync)
	if len(sync.Downloads) != 2 {
		t.Errorf("the device's downloads after hiding the film: %+v", sync.Downloads)
	}
	for _, d := range sync.Downloads {
		if d.State != offlineRevoked || d.RevokedBy != "access" {
			t.Errorf("after hiding the film by name: %+v", d)
		}
	}

	// Above the quality, with converting on, original isn't the file.
	saveMemberLimits(t, srv, w, `{`+memberFolders(w)+`,"maxQuality":"1080p","convertAbove":true}`)
	var plan OfflinePlan
	if r := doJSON(t, w.member, http.MethodPost, at("/offline/plan")(tall), `{"profile":`+playProfile+`}`, &plan); r.StatusCode != http.StatusOK {
		t.Fatalf("planning a 4K download: %d %s", r.StatusCode, r.Body)
	}
	for _, q := range plan.Qualities {
		if q.Mode == string(playback.ModeDirect) || q.Video.Copy || q.Video.Height > 1080 {
			t.Errorf("a 4K file's %s download at a 1080p limit: %+v", q.Quality, q)
		}
	}
	// The steps offered stop at the person's quality.
	saveMemberLimits(t, srv, w, `{`+memberFolders(w)+`,"maxQuality":"720p","convertAbove":true}`)
	plan = OfflinePlan{}
	doJSON(t, w.member, http.MethodPost, at("/offline/plan")(tall), `{"profile":`+playProfile+`}`, &plan)
	var steps []string
	for _, q := range plan.Qualities {
		steps = append(steps, q.Quality)
	}
	if !slices.Equal(steps, []string{"original", "720", "480"}) {
		t.Errorf("download steps at a 720p limit: %v, want original, 720, 480", steps)
	}
}

// A play whose title leaves the person's limits hears why from its next
// report, rather than a 404 a player takes for a failed stream: the message
// saving gave it, or, for one still running, a stop made then.
func TestLimitsMediaHiddenPlayHearsWhy(t *testing.T) {
	t.Parallel()
	var tracker *activity.Tracker
	var limits *access.Service
	srv := newTestServerWith(t, func(d *Deps) {
		tracker = activity.New(d.Conn, d.Bus, nil, activity.Options{})
		d.Activity = tracker
		limits = access.New(d.Queries, d.Conn, nil)
		d.Access = limits
	})
	w := seedLimitsWorld(t, srv)
	ctx := t.Context()
	id := w.visibleMovie
	begin := func() string {
		t.Helper()
		play, err := tracker.Begin(ctx, activity.Start{UserID: w.memberID, UserName: "limited", FileID: w.visibleFile,
			Item: activity.Item{Type: "movie", ItemID: id, MovieID: &id, Title: "Lantern Kite"}, DurationMs: 5000})
		if err != nil {
			t.Fatal(err)
		}
		return play
	}
	report := func(play string) Progress {
		t.Helper()
		var out Progress
		r := doJSON(t, w.member, http.MethodPut, fmt.Sprintf("%s/api/files/%d/progress", srv.URL, w.visibleFile), fmt.Sprintf(`{"positionMs":1000,"durationMs":5000,"playId":%q,"state":"playing"}`, play), &out)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("report: %d %s", r.StatusCode, r.Body)
		}
		return out
	}
	// Hidden by a save: the stop the save made.
	play := begin()
	saveMemberLimits(t, srv, w, `{`+strings.Replace(memberFolders(w), "olderKids", "littleKids", 1)+`}`)
	if got := report(play); got.Directive == nil || got.Directive.Action != "stop" || got.Directive.Message != hiddenTitleMessage {
		t.Errorf("after the save: %+v", got.Directive)
	}
	// Hidden without a save stopping it (a scan or match moved it out):
	// the report stops it.
	saveMemberLimits(t, srv, w, `{`+memberFolders(w)+`}`)
	play = begin()
	if _, err := srv.conn.ExecContext(ctx, `UPDATE movies SET content_rating = 'R' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := limits.RebuildAll(ctx); err != nil {
		t.Fatal(err)
	}
	if got := report(play); got.Directive == nil || got.Directive.Action != "stop" {
		t.Errorf("after a rebuild hid it: %+v", got.Directive)
	}
	// Someone else's play id, or none, is a plain 404.
	if r := doJSON(t, w.member, http.MethodPut, fmt.Sprintf("%s/api/files/%d/progress", srv.URL, w.visibleFile), `{"positionMs":1000,"durationMs":5000}`, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("a report with no play: %d", r.StatusCode)
	}
}

// Live TV: a person's own switch turns every live route off for them while
// the household's is on, and recordings, which are titles of the library,
// follow folders, quality and rating, an unrated one the no-rating switch.
func TestLimitsMediaLiveTV(t *testing.T) {
	t.Parallel()
	var recorder *dvr.Service
	srv := newTestServerWith(t, func(d *Deps) {
		d.LiveTV = livetv.New(d.Queries, d.Settings, nil)
		recorder = dvr.New(d.Queries, d.Settings, d.LiveTV, nil, dvr.Options{})
		d.Recordings = recorder
		t.Cleanup(recorder.Close)
		d.Guide = guide.New(d.Queries, d.Settings, d.LiveTV, guide.Options{ArtDir: t.TempDir()})
	})
	w := seedLimitsWorld(t, srv)
	ctx := t.Context()
	if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings/live-tv", `{"access":"everyone"}`, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("household Live TV: %d %s", r.StatusCode, r.Body)
	}
	root := t.TempDir()
	lib, err := srv.q.UpsertLibrary(ctx, db.UpsertLibraryParams{Type: "tv", Name: "Recordings", Path: root})
	if err != nil {
		t.Fatal(err)
	}
	if err := recorder.SetSettings(ctx, dvr.Settings{Enabled: true, Access: "everyone", TVLibraryID: lib.ID, TVPath: root}); err != nil {
		t.Fatal(err)
	}
	// Finished recordings: one that became the PG film, one that became the
	// R film, and one the library matched to nothing.
	record := func(id string, file *int64) {
		t.Helper()
		path := filepath.Join(root, id+".ts")
		if err := os.WriteFile(path, []byte("fictional-broadcast"), 0o600); err != nil {
			t.Fatal(err)
		}
		data := fmt.Sprintf(`{"title":"Broadcast %s","bytes":19,"Path":%q,"LibraryID":%d,"gaps":[]}`, id, path, lib.ID)
		now := time.Now()
		if err := srv.q.PutDVRRecording(ctx, db.PutDVRRecordingParams{ID: id, SourceID: "source", ChannelID: "channel", Number: "7.1",
			StartAt: now.Add(-time.Hour).Unix(), EndAt: now.Add(-time.Minute).Unix(), Priority: 1, State: "done", Section: "recorded",
			Path: &path, MediaFileID: file, Data: data, CreatedAt: now.Unix(), UpdatedAt: now.Unix(), Bytes: 19}); err != nil {
			t.Fatal(err)
		}
	}
	record("kids", &w.visibleFile)
	record("rated", &w.hiddenFile)
	record("unmatched", nil)
	recorded := func(c *http.Client, header ...string) []string {
		t.Helper()
		var page dvr.Recordings
		if r := doJSON(t, c, http.MethodGet, srv.URL+"/api/live-tv/recordings?section=recorded", "", &page, header...); r.StatusCode != http.StatusOK {
			t.Fatalf("recordings: %d %s", r.StatusCode, r.Body)
		}
		var ids []string
		for _, r := range page.Items {
			ids = append(ids, r.ID)
		}
		slices.Sort(ids)
		return ids
	}
	if got := recorded(w.member); !slices.Equal(got, []string{"kids", "unmatched"}) {
		t.Errorf("the member's recordings: %v", got)
	}
	if got := recorded(srv.client); len(got) != 3 {
		t.Errorf("an admin's recordings: %v", got)
	}
	recording := func(suffix string) func(string) string {
		return func(id string) string { return srv.URL + "/api/live-tv/recordings/" + id + suffix }
	}
	for _, c := range []struct {
		method, suffix, body string
	}{
		{http.MethodGet, "", ""},
		{http.MethodPost, "/playback", `{"profile":` + playProfile + `}`},
		{http.MethodPut, "/progress", `{"positionMs":1000,"durationMs":5000}`},
		{http.MethodPatch, "", `{"prefer":true}`},
		{http.MethodDelete, "", ""},
		{http.MethodDelete, "/file", ""},
	} {
		missing := doJSON(t, w.member, c.method, recording(c.suffix)("nothing"), c.body, nil)
		hidden := doJSON(t, w.member, c.method, recording(c.suffix)("rated"), c.body, nil)
		if hidden.StatusCode != missing.StatusCode {
			t.Errorf("%s a hidden recording%s: %d %.200s, and %d for one that doesn't exist", c.method, c.suffix, hidden.StatusCode, hidden.Body, missing.StatusCode)
		}
	}
	// Hiding what has no rating hides the unmatched recording too.
	saveMemberLimits(t, srv, w, `{`+memberFolders(w)+`,"hideUnrated":true}`)
	if got := recorded(w.member); !slices.Equal(got, []string{"kids"}) {
		t.Errorf("the member's recordings without unrated ones: %v", got)
	}

	// Live TV off for the member alone.
	other, _ := securityTestUser(t, srv, "unlimited")
	saveMemberLimits(t, srv, w, `{`+memberFolders(w)+`,"liveTv":false}`)
	capabilities := func(c *http.Client, header ...string) LiveTVCapabilities {
		t.Helper()
		var out LiveTVCapabilities
		doJSON(t, c, http.MethodGet, srv.URL+"/api/live-tv/capabilities", "", &out, header...)
		return out
	}
	if capabilities(w.member).Allowed || !capabilities(other).Allowed {
		t.Errorf("Live TV allowed: member %t, someone without limits %t", capabilities(w.member).Allowed, capabilities(other).Allowed)
	}
	if capabilities(srv.client, viewAsHeader, fmt.Sprint(w.memberID)).Allowed {
		t.Error("an admin seeing the server as the member sees Live TV")
	}
	for _, path := range []string{"/api/live-tv/channels", "/api/live-tv/guide", "/api/live-tv/guide/search?q=news", "/api/live-tv/reminders",
		"/api/live-tv/recordings?section=recorded", "/api/live-tv/recordings/kids", "/api/live-tv/art/fictional"} {
		if r := doJSON(t, w.member, http.MethodGet, srv.URL+path, "", nil); r.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s with the member's Live TV off: %d", path, r.StatusCode)
		}
		if r := doJSON(t, other, http.MethodGet, srv.URL+path, "", nil); r.StatusCode == http.StatusForbidden {
			t.Errorf("GET %s for someone without limits: %d %s", path, r.StatusCode, r.Body)
		}
	}
	if r := doJSON(t, w.member, http.MethodPut, srv.URL+"/api/live-tv/channels/fictional/favourite", "", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("starring a channel with the member's Live TV off: %d", r.StatusCode)
	}
	var activity LiveTVActivityOutput
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/live-tv/activity", "", &activity.Body)
	if len(activity.Body.Items) != 0 || len(activity.Body.Recordings) != 0 {
		t.Errorf("Live TV activity with the member's Live TV off: %+v", activity.Body)
	}
	if r := doJSON(t, w.member, http.MethodPost, recording("/playback")("kids"), `{"profile":`+playProfile+`}`, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("playing a recording with the member's Live TV off: %d", r.StatusCode)
	}
}

// Where members may delete, a title outside their limits is not found.
func TestLimitsMediaDelete(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	if err := srv.q.SetSetting(t.Context(), db.SetSettingParams{Key: "delete.access", Value: "everyone"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind     string
		hidden   []int64
		preview  string
		deleteAt string
	}{
		{"movie", []int64{w.ratedMovie, w.outMovie}, "movie", "/api/movies/%d/delete"},
		{"episode", []int64{w.hiddenEpisode}, "episode", "/api/episodes/%d/delete"},
	} {
		sameAsMissing(t, w.member, method(http.MethodPost), func(id int64) string { return srv.URL + fmt.Sprintf(c.deleteAt, id) }, `{}`, c.hidden)
		sameAsMissing(t, w.member, method(http.MethodGet), func(id int64) string {
			return fmt.Sprintf("%s/api/delete/preview?type=%s&id=%d", srv.URL, c.preview, id)
		}, "", c.hidden)
	}
	// What the member can see is theirs to delete, and an admin seeing the
	// server as them can't find the hidden show.
	if r := doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/delete/preview?type=movie&id=%d", srv.URL, w.visibleMovie), "", nil); r.StatusCode != http.StatusOK {
		t.Errorf("previewing the visible film's delete: %d %s", r.StatusCode, r.Body)
	}
	as := []string{viewAsHeader, fmt.Sprint(w.memberID)}
	sameAsMissing(t, srv.client, method(http.MethodGet), func(id int64) string {
		return fmt.Sprintf("%s/api/delete/preview?type=show&id=%d", srv.URL, id)
	}, "", []int64{w.hiddenShow}, as...)
}

// Scan and match progress name the file being read, so only admins get
// them; the events around them reach everyone as before.
func TestLimitsMediaProgressEventsReachAdminsOnly(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	stream := func(c *http.Client) func() string {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		lines := bufio.NewScanner(res.Body)
		return func() string {
			t.Helper()
			for lines.Scan() {
				if line := lines.Text(); strings.HasPrefix(line, "event: ") {
					return strings.TrimPrefix(line, "event: ")
				}
			}
			t.Fatalf("stream ended: %v", lines.Err())
			return ""
		}
	}
	member, admin := stream(w.member), stream(srv.client)
	for _, next := range []func() string{member, admin} {
		if got := next(); got != "ping" {
			t.Fatalf("first event %q", got)
		}
	}
	srv.bus.Publish(events.Event{Type: "scan.progress", Data: scanner.ScanProgress{LibraryID: 1, Current: "Zebrahidden Night (2001).mkv"}})
	srv.bus.Publish(events.Event{Type: "match.progress", Data: metadata.MatchProgress{}})
	srv.bus.Publish(events.Event{Type: "scan.finished", Data: scanner.ScanFinished{LibraryID: 1}})
	if got := member(); got != "scan.finished" {
		t.Errorf("the member's next event is %q, want scan.finished", got)
	}
	for _, want := range []string{"scan.progress", "match.progress", "scan.finished"} {
		if got := admin(); got != want {
			t.Errorf("the admin's next event is %q, want %q", got, want)
		}
	}
}

// Activity: with the household's setting on, a member sees others' plays
// but not those of titles they can't see; their own history keeps
// everything they watched but shows only what they can see, and their
// statistics count only that.
func TestLimitsMediaActivity(t *testing.T) {
	t.Parallel()
	var tracker *activity.Tracker
	srv := newTestServerWith(t, func(d *Deps) {
		tracker = activity.New(d.Conn, d.Bus, nil, activity.Options{Config: activity.Config{Group: true}})
		d.Activity = tracker
	})
	w := seedLimitsWorld(t, srv)
	ctx := t.Context()
	if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings", `{"activity":{"minPlaySeconds":0,"groupPlays":true,"retentionDays":0,"trimStats":false,"household":true}}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("household activity: %d %s", r.StatusCode, r.Body)
	}
	var heat int64
	if err := srv.conn.QueryRowContext(ctx, `SELECT id FROM media_files WHERE path = '/m/Heat (1995).mkv'`).Scan(&heat); err != nil {
		t.Fatal(err)
	}
	film := func(id int64, title string) activity.Item {
		return activity.Item{Type: "movie", ItemID: id, MovieID: &id, Title: title}
	}
	type play struct {
		file int64
		item activity.Item
	}
	visible := play{w.visibleFile, film(w.visibleMovie, "Lantern Kite")}
	hidden := []play{
		{w.hiddenFile, film(w.ratedMovie, "Zebrahidden Night")},
		{heat, activity.Item{Type: "file", ItemID: heat, Title: "Heat (1995)"}},
	}
	begin := func(user int64, name string, p play, history bool) string {
		t.Helper()
		id, err := tracker.Begin(ctx, activity.Start{UserID: user, UserName: name, RecordHistory: history, FileID: p.file, Item: p.item, DurationMs: 5000})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// The member watched all three before their limits; their plays end.
	for _, p := range append([]play{visible}, hidden...) {
		if err := tracker.Terminate(ctx, begin(w.memberID, "limited", p, true), ""); err != nil {
			t.Fatal(err)
		}
	}
	// The admin is watching the visible film and the R film now.
	for _, p := range []play{visible, hidden[0]} {
		begin(1, "admin", p, false)
	}

	leaks := func(what string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if body := strings.ToLower(string(b)); strings.Contains(body, leakMarker) || strings.Contains(body, strings.ToLower(heatMarker)) {
			t.Errorf("%s gives a hidden title away: %s", what, b)
		}
	}
	var live LiveActivity
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/activity", "", &live)
	if len(live.Plays) != 1 || live.Plays[0].Item.Title != "Lantern Kite" || live.Summary.Streams != 1 {
		t.Errorf("the member's Now playing: %+v", live)
	}
	leaks("Now playing", live)
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/activity", "", &live)
	if len(live.Plays) != 2 {
		t.Errorf("the admin's Now playing has %d plays", len(live.Plays))
	}
	as := []string{viewAsHeader, fmt.Sprint(w.memberID)}
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/activity", "", &live, as...)
	if len(live.Plays) != 1 || live.Plays[0].Item.Title != "Lantern Kite" {
		t.Errorf("Now playing seen as the member: %+v", live.Plays)
	}

	// Their history: what they can see, though nothing was deleted.
	var page activity.Page
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/history", "", &page)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Item.Title != "Lantern Kite" {
		t.Errorf("the member's history: %+v", page)
	}
	leaks("history", page)
	var plays int
	if err := srv.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM plays WHERE user_id = ?`, w.memberID).Scan(&plays); err != nil || plays != 3 {
		t.Errorf("the member's plays kept: %d %v", plays, err)
	}
	var all activity.Page
	doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/history?user=%d", srv.URL, w.memberID), "", &all)
	if all.Total != 3 {
		t.Errorf("an admin reads %d of the member's plays", all.Total)
	}
	for _, r := range all.Items {
		if r.Item.Title == "Zebrahidden Night" {
			if got := doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/history/%d", srv.URL, r.GroupID), "", nil); got.StatusCode != http.StatusNotFound {
				t.Errorf("the member reading the R film's history row: %d", got.StatusCode)
			}
		}
	}
	csv := doJSON(t, w.member, http.MethodGet, srv.URL+"/api/history.csv", "", nil)
	leaks("the history export", string(csv.Body))
	// Seeing as the member reads none of their history, which is theirs.
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/history", "", &page, as...)
	if len(page.Items) != 0 {
		t.Errorf("history seen as the member: %+v", page.Items)
	}

	// Their statistics count only what they can see.
	var cards activity.Cards
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/stats/cards?days=0", "", &cards)
	if cards.Plays != 1 || len(cards.TopMovies) != 1 || cards.TopMovies[0].Title != "Lantern Kite" || len(cards.Recent) != 1 {
		t.Errorf("the member's cards: %+v", cards)
	}
	leaks("cards", cards)
	var series activity.Series
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/stats/series?days=0", "", &series)
	total := int64(0)
	for _, l := range series.Lines {
		for _, v := range l.Values {
			total += v
		}
	}
	if total != 1 {
		t.Errorf("the member's series counts %d plays: %+v", total, series)
	}
	var heatmap activity.Heatmap
	doJSON(t, w.member, http.MethodGet, srv.URL+"/api/stats/heatmap?days=0", "", &heatmap)
	if heatmap.Max != 1 {
		t.Errorf("the member's heatmap: %+v", heatmap)
	}
	var me activity.UserDetail
	doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/activity/users/%d", srv.URL, w.memberID), "", &me)
	if me.Plays != 1 || len(me.TopMovies) != 1 || me.LastPlayed == nil || me.LastPlayed.Item.Title != "Lantern Kite" {
		t.Errorf("the member's own page: plays %d, top %+v, last %+v", me.Plays, me.TopMovies, me.LastPlayed)
	}
	leaks("the member's own page", me)
	if r := doJSON(t, srv.client, http.MethodGet, fmt.Sprintf("%s/api/activity/users/%d", srv.URL, w.memberID), "", nil, as...); r.StatusCode != http.StatusForbidden {
		t.Errorf("the member's page seen as them: %d", r.StatusCode)
	}
	// An admin's statistics are unchanged.
	doJSON(t, srv.client, http.MethodGet, srv.URL+"/api/stats/cards?days=0", "", &cards)
	if cards.Plays != 3 {
		t.Errorf("the admin's cards count %d plays", cards.Plays)
	}
}

// Whatever a member asks their history and statistics by, or to be totalled,
// is found in and counted from what they can see.
func TestLimitsMediaActivityFiltersAndTotals(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	w := seedLimitsWorld(t, e.testEnv)
	converted := activity.Stream{Mode: "transcode", Reasons: []string{"client cannot decode hevc video"}}
	now := e.time()
	for _, ago := range []int{59, 0} { // the day the period before starts, and in this one
		e.at(now.AddDate(0, 0, -ago))
		for id, title := range map[int64]string{w.visibleMovie: "Lantern Kite", w.ratedMovie: "Zebrahidden Night"} {
			e.start(w.memberID, filmItem(id, title), 0, converted).watch(time.Minute).wait(6 * time.Second).watch(time.Minute).stop()
		}
	}
	e.at(now.Add(time.Hour))
	const played = 120_000
	read := func(path string, out any) string {
		t.Helper()
		body := string(e.get(w.member, path, out).Body)
		if strings.Contains(strings.ToLower(body), leakMarker) {
			t.Errorf("%s gives a hidden title away: %s", path, body)
		}
		return body
	}
	for query, want := range map[string]int{
		"trouble=true": 2, "reason=video-format": 2, "trouble=true&reason=video-format&days=30": 1, "days=30": 1,
		"trouble=true&q=lantern": 2, "trouble=true&q=limited": 2, "trouble=true&q=zebra": 0,
		"reason=video-format&q=lantern": 2, "reason=video-format&q=zebra": 0, "reason=audio-format": 0,
	} {
		for _, every := range []string{"", "&grouped=false"} {
			var page activity.Page
			read("/history?dayTotals=true&"+query+every, &page)
			if len(page.Items) != want || page.Total != int64(want) || len(page.Days) != want || page.PlayedMs != int64(want)*played {
				t.Errorf("%s%s: %s", query, every, asJSON(t, page))
			}
			for _, d := range page.Days {
				if d.Plays != 1 || d.PlayedMs != played {
					t.Errorf("%s%s: a day has %+v", query, every, d)
				}
			}
			if csv := read("/history.csv?"+query+every, nil); strings.Count(csv, "\n") != want+1 {
				t.Errorf("the export of %s%s:\n%s", query, every, csv)
			}
		}
	}
	var cards activity.Cards
	read("/stats/cards?days=30&compare=true&conversions=true", &cards)
	one := activity.Totals{Plays: 1, PlayedMs: played, Watchers: 1}
	if cards.Totals != one || cards.Previous == nil || *cards.Previous != one {
		t.Errorf("the member's figures %+v, before %s", cards.Totals, asJSON(t, cards.Previous))
	}
	if got := asJSON(t, cards.Conversions); got != `{"plays":1,"reasons":[{"reason":"video-format","plays":1}]}` {
		t.Errorf("the member's conversions: %s", got)
	}
	var me activity.UserDetail
	read(fmt.Sprintf("/activity/users/%d", w.memberID), &me)
	if me.Last30Days.Plays != 1 || me.Last30Days.PlayedMs != played || len(me.TopTitles) != 1 || me.TopTitles[0].Title != "Lantern Kite" || me.TopDevice == nil || me.TopDevice.Plays != 1 {
		t.Errorf("the member's habits: %s", asJSON(t, me.Habits))
	}
	// An admin counts them all.
	e.get(e.client, "/stats/cards?days=30&compare=true&conversions=true", &cards)
	if cards.Plays != 2 || cards.Previous.Plays != 2 || cards.Conversions.Plays != 2 {
		t.Errorf("the admin's figures: %s", asJSON(t, cards))
	}
}

// A download of a file matched to nothing has no title: saving limits
// revokes it only when the file is outside them, here once the person
// hides what has no rating.
func TestLimitsMediaUnmatchedDownloadOutlivesASave(t *testing.T) {
	t.Parallel()
	skipPlayingOnWindows(t)
	srv := newTestServer(t)
	w := seedLimitsWorld(t, srv)
	res, err := srv.conn.ExecContext(t.Context(), `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, probe, height, width, video_codec, container, duration_ms, added_at, match_status)
		VALUES (1, '/k/Home Video.mkv', 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}',
		'{"container":"matroska","durationMs":5000,"video":[{"codec":"h264","width":1280,"height":720}],"audio":[],"subtitles":[]}',
		720, 1280, 'h264', 'matroska', 5000, '2026-11-01T10:00:00.000Z', 'unmatched')`)
	if err != nil {
		t.Fatal(err)
	}
	home, _ := res.LastInsertId()
	if r := doJSON(t, srv.client, http.MethodPut, srv.URL+"/api/settings/offline", `{"access":"everyone"}`, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("offline access: %d %s", r.StatusCode, r.Body)
	}
	client := `"client":{"deviceId":"limits-tablet","name":"Tablet"}`
	var d OfflineDownload
	if r := doJSON(t, w.member, http.MethodPost, fmt.Sprintf("%s/api/files/%d/offline", srv.URL, home), `{"profile":`+playProfile+`,`+client+`}`, &d); r.StatusCode != http.StatusCreated {
		t.Fatalf("downloading the home video: %d %s", r.StatusCode, r.Body)
	}
	state := func() OfflineDownload {
		t.Helper()
		var sync OfflineSync
		doJSON(t, w.member, http.MethodPost, srv.URL+"/api/offline/sync", `{"sentAt":"2026-11-30T10:00:00Z",`+client+`}`, &sync)
		if len(sync.Downloads) != 1 {
			t.Fatalf("the tablet's downloads: %+v", sync.Downloads)
		}
		return sync.Downloads[0]
	}
	saveMemberLimits(t, srv, w, `{`+memberFolders(w)+`,"maxQuality":"4K"}`)
	if got := state(); got.State != offlineReady {
		t.Errorf("the home video's download after a save that keeps it: %+v", got)
	}
	saveMemberLimits(t, srv, w, `{`+memberFolders(w)+`,"hideUnrated":true}`)
	if got := state(); got.State != offlineRevoked || got.RevokedBy != "access" {
		t.Errorf("the home video's download once unrated files are hidden: %+v", got)
	}
}

// skipPlayingOnWindows skips a test that plays or downloads the test
// library's files on Windows. Their made-up paths use /, which the playback
// and download routes there read as outside the library before limits are
// asked; a real library's paths and folders agree. What the tests check of
// limits is the same on every system.
func skipPlayingOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test library's / paths are outside its library to Windows' playback routes")
	}
}
