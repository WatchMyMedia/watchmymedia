package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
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
	sameAsMissing(t, w.member, method(http.MethodGet), at("/subtitles/search"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/trickplay"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodGet), at("/trickplay/v1/0.jpg"), "", hidden)
	sameAsMissing(t, w.member, method(http.MethodPut), at("/subtitles/s0/timing"), `{"timingMs":500}`, hidden)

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

// A file above the person's quality is hidden, or with convertAbove plays
// converted down to it and never as it is; a file within it plays as asked.
func TestLimitsMediaQualityCap(t *testing.T) {
	t.Parallel()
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
}
