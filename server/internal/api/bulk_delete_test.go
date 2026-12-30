package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/integrations/arrtest"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/dvr"
)

// bulkDeleteEnv is a server with a Radarr and a Sonarr that hold some of
// its library, and a finished recording.
type bulkDeleteEnv struct {
	*testEnv
	deletes        *bulkDeletes
	radarr, sonarr *arrtest.App
	// hold, when set, keeps Radarr's delete of its movie 5 waiting until
	// it is closed.
	hold     chan struct{}
	asked    chan struct{}
	movies   map[string]int64
	shows    map[string]int64
	episodes map[string]int64
	recorded string
}

func newBulkDeleteEnv(t *testing.T, hold bool) *bulkDeleteEnv {
	t.Helper()
	e := &bulkDeleteEnv{deletes: &bulkDeletes{}, movies: map[string]int64{}, shows: map[string]int64{}, episodes: map[string]int64{}}
	var svc *integrations.Service
	e.testEnv = newTestServerWith(t, func(d *Deps) {
		svc = integrations.New(d.Queries, &pathRecorder{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		d.Integrations = svc
		d.LiveTV = livetv.New(d.Queries, d.Settings, nil)
		recorder := dvr.New(d.Queries, d.Settings, d.LiveTV, nil, dvr.Options{})
		d.Recordings = recorder
		d.deletes = e.deletes
		t.Cleanup(recorder.Close)
	})
	ctx := t.Context()
	q := e.q
	now := db.FormatTime(time.Now())
	file := func(libraryID int64, path string, size int64) db.MediaFile {
		t.Helper()
		f, err := q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: libraryID, Path: path, Size: size, Mtime: now, AddedAt: now, LastSeenAt: now, Parsed: "{}", SeenInScan: 1})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}

	mroot := t.TempDir()
	movies, err := q.UpsertLibrary(ctx, db.UpsertLibraryParams{Type: "movie", Name: "Films", Path: mroot})
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range []struct {
		title string
		tmdb  int64
	}{{"Quiet Field", 700001}, {"North Road", 700002}, {"Paper Moon", 700003}} {
		movie, err := q.UpsertMovie(ctx, db.UpsertMovieParams{LibraryID: movies.ID, TmdbID: m.tmdb, Title: m.title, Genres: "[]", Credits: "[]"})
		if err != nil {
			t.Fatal(err)
		}
		e.movies[m.title] = movie.ID
		name := fmt.Sprintf("%s (2019)", m.title)
		f := file(movies.ID, filepath.Join(mroot, name, name+".mkv"), int64(10*(i+1)))
		if err := q.SetMediaFileMatch(ctx, db.SetMediaFileMatchParams{MatchStatus: "matched", MovieID: &movie.ID, ID: f.ID}); err != nil {
			t.Fatal(err)
		}
	}

	troot := t.TempDir()
	tv, err := q.UpsertLibrary(ctx, db.UpsertLibraryParams{Type: "tv", Name: "Television", Path: troot})
	if err != nil {
		t.Fatal(err)
	}
	type ep struct {
		season, number int64
		file           string
	}
	for _, s := range []struct {
		title string
		tmdb  int64
		eps   []ep
	}{
		// The first two episodes of Harbor Lights are one file.
		{"Harbor Lights", 800001, []ep{{1, 1, "S01E01-E02"}, {1, 2, "S01E01-E02"}, {2, 1, "S02E01"}, {2, 2, "S02E02"}}},
		{"Glass Coast", 800002, []ep{{1, 1, "S01E01"}}},
	} {
		show, err := q.UpsertShow(ctx, db.UpsertShowParams{LibraryID: tv.ID, TmdbID: s.tmdb, Title: s.title, Genres: "[]"})
		if err != nil {
			t.Fatal(err)
		}
		e.shows[s.title] = show.ID
		seasons := map[int64]db.Season{}
		files := map[string]db.MediaFile{}
		for _, x := range s.eps {
			se, ok := seasons[x.season]
			if !ok {
				se, err = q.UpsertSeason(ctx, db.UpsertSeasonParams{ShowID: show.ID, Number: x.season, Name: fmt.Sprintf("Season %d", x.season), EpisodeCount: 2})
				if err != nil {
					t.Fatal(err)
				}
				seasons[x.season] = se
			}
			episode, err := q.UpsertEpisode(ctx, db.UpsertEpisodeParams{SeasonID: se.ID, ShowID: show.ID, Number: x.number, Title: fmt.Sprintf("Part %d", x.number)})
			if err != nil {
				t.Fatal(err)
			}
			e.episodes[fmt.Sprintf("%s S%02dE%02d", s.title, x.season, x.number)] = episode.ID
			f, ok := files[x.file]
			if !ok {
				f = file(tv.ID, filepath.Join(troot, s.title, fmt.Sprintf("Season %02d", x.season), s.title+" "+x.file+".mkv"), 100)
				files[x.file] = f
				_ = q.SetMediaFileMatch(ctx, db.SetMediaFileMatchParams{MatchStatus: "matched", ID: f.ID})
			}
			if err := q.InsertEpisodeFile(ctx, db.InsertEpisodeFileParams{EpisodeID: episode.ID, MediaFileID: f.ID}); err != nil {
				t.Fatal(err)
			}
		}
	}

	// A finished recording of the evening news, in the TV library and on
	// disk, which is the server's to delete.
	e.recorded = filepath.Join(troot, "Evening News", "Evening News 2026-12-01.ts")
	if err := os.MkdirAll(filepath.Dir(e.recorded), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.recorded, []byte("fictional broadcast"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf(`{"id":"rec-news","title":"Evening News","bytes":19,"Path":%q,"LibraryID":%d,"gaps":[]}`, e.recorded, tv.ID)
	if err := q.PutDVRRecording(ctx, db.PutDVRRecordingParams{ID: "rec-news", SourceID: "source", ChannelID: "channel", Number: "7.1",
		StartAt: time.Now().Add(-time.Hour).Unix(), EndAt: time.Now().Unix(), Priority: 1, State: "done", Section: "recorded",
		Path: &e.recorded, Data: data, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}

	e.radarr = arrtest.New(t, "radarr")
	e.radarr.RecycleBin = "/data/recycle"
	for i, title := range []string{"Quiet Field", "North Road"} {
		id := 5 + i
		name := title + " (2019)"
		e.radarr.Movies = append(e.radarr.Movies, map[string]any{"id": id, "title": title, "tmdbId": 700001 + i, "monitored": true, "hasFile": true,
			"path": "/movies/" + name, "movieFile": map[string]any{"id": id*10 + 1, "path": "/movies/" + name + "/" + name + ".mkv",
				"relativePath": name + ".mkv", "size": 10 * (i + 1)}})
	}
	radarrURL := e.radarr.URL
	if hold {
		e.hold, e.asked = make(chan struct{}), make(chan struct{}, 1)
		target, _ := url.Parse(e.radarr.URL)
		proxy := httputil.NewSingleHostReverseProxy(target)
		front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/movie/5") {
				e.asked <- struct{}{}
				<-e.hold
			}
			proxy.ServeHTTP(w, r)
		}))
		t.Cleanup(front.Close)
		radarrURL = front.URL
	}
	if _, err := svc.Create(ctx, integrations.Input{Kind: "radarr", Name: new("Radarr"), URL: new(radarrURL), APIKey: new(e.radarr.Key),
		PathMap: &integrations.PathMap{{From: "/movies", To: mroot}}}); err != nil {
		t.Fatal(err)
	}

	e.sonarr = arrtest.New(t, "sonarr")
	e.sonarr.Series = []map[string]any{
		{"id": 7, "title": "Harbor Lights", "path": "/tv/Harbor Lights", "tmdbId": 800001, "monitored": true,
			"seasons": []any{map[string]any{"seasonNumber": 1, "monitored": true}, map[string]any{"seasonNumber": 2, "monitored": true}}},
		{"id": 8, "title": "Glass Coast", "path": "/tv/Glass Coast", "tmdbId": 800002, "monitored": true,
			"seasons": []any{map[string]any{"seasonNumber": 1, "monitored": true}}},
	}
	e.sonarr.EpisodeFiles = []map[string]any{
		{"id": 701, "seriesId": 7, "seasonNumber": 1, "path": "/tv/Harbor Lights/Season 01/Harbor Lights S01E01-E02.mkv", "relativePath": "Season 01/Harbor Lights S01E01-E02.mkv", "size": 300},
		{"id": 702, "seriesId": 7, "seasonNumber": 2, "path": "/tv/Harbor Lights/Season 02/Harbor Lights S02E01.mkv", "relativePath": "Season 02/Harbor Lights S02E01.mkv", "size": 200},
		{"id": 703, "seriesId": 7, "seasonNumber": 2, "path": "/tv/Harbor Lights/Season 02/Harbor Lights S02E02.mkv", "relativePath": "Season 02/Harbor Lights S02E02.mkv", "size": 200},
		{"id": 801, "seriesId": 8, "seasonNumber": 1, "path": "/tv/Glass Coast/Season 01/Glass Coast S01E01.mkv", "relativePath": "Season 01/Glass Coast S01E01.mkv", "size": 400},
	}
	e.sonarr.Episodes = []map[string]any{
		{"id": 71, "seriesId": 7, "seasonNumber": 1, "episodeNumber": 1, "episodeFileId": 701, "hasFile": true, "monitored": true},
		{"id": 72, "seriesId": 7, "seasonNumber": 1, "episodeNumber": 2, "episodeFileId": 701, "hasFile": true, "monitored": true},
		{"id": 81, "seriesId": 7, "seasonNumber": 2, "episodeNumber": 1, "episodeFileId": 702, "hasFile": true, "monitored": true},
		{"id": 82, "seriesId": 7, "seasonNumber": 2, "episodeNumber": 2, "episodeFileId": 703, "hasFile": true, "monitored": true},
		{"id": 91, "seriesId": 8, "seasonNumber": 1, "episodeNumber": 1, "episodeFileId": 801, "hasFile": true, "monitored": true},
	}
	if _, err := svc.Create(ctx, integrations.Input{Kind: "sonarr", Name: new("Sonarr"), URL: new(e.sonarr.URL), APIKey: new(e.sonarr.Key),
		PathMap: &integrations.PathMap{{From: "/tv", To: troot}}}); err != nil {
		t.Fatal(err)
	}
	return e
}

// selection is every kind at once: three movies, one of them no app's,
// a whole show and one of its episodes, two episodes of another show, an
// episode that isn't there, and a recording.
func (e *bulkDeleteEnv) selection() string {
	return fmt.Sprintf(`{"movies":[%d,%d,%d],"shows":[%d],"episodes":[%d,%d,%d,999],"recordings":["rec-news"]`,
		e.movies["Quiet Field"], e.movies["North Road"], e.movies["Paper Moon"], e.shows["Glass Coast"],
		e.episodes["Harbor Lights S01E01"], e.episodes["Harbor Lights S02E01"], e.episodes["Glass Coast S01E01"])
}

func (e *bulkDeleteEnv) wait(t *testing.T) BulkDeleteRun {
	t.Helper()
	e.deletes.mu.Lock()
	done := e.deletes.done
	e.deletes.mu.Unlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the run didn't end")
	}
	var r BulkDeleteRun
	if got := doJSON(t, e.client, http.MethodGet, e.URL+"/api/delete/bulk", "", &r); got.StatusCode != http.StatusOK {
		t.Fatalf("get run -> %d %s", got.StatusCode, got.Body)
	}
	return r
}

func numbers(v any) []int {
	var out []int
	for _, x := range v.([]any) {
		out = append(out, int(x.(float64)))
	}
	slices.Sort(out)
	return out
}

// Several titles at once: the preview adds up each app's part for one
// dialog, and the run asks each app once a movie or show, a show's
// episodes in one unmonitor and one delete, leaves what no app manages,
// deletes the recording itself, and keeps what it did for the page.
func TestBulkDeleteGroupsByTitle(t *testing.T) {
	t.Parallel()
	e := newBulkDeleteEnv(t, false)
	if got := doJSON(t, e.client, http.MethodGet, e.URL+"/api/delete/bulk", "", nil); got.StatusCode != http.StatusNotFound {
		t.Errorf("run before any -> %d, want 404", got.StatusCode)
	}
	sel := e.selection() + "}"
	var p BulkDeletePreview
	if got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk/preview", sel, &p); got.StatusCode != http.StatusOK {
		t.Fatalf("preview -> %d %s", got.StatusCode, got.Body)
	}
	if p.Movies != 3 || p.Shows != 1 || p.Episodes != 2 || p.Recordings != 1 || p.Skipped != 1 || p.SelectedTitles != 6 || p.Running {
		t.Errorf("preview counts = %+v", p)
	}
	if len(p.Apps) != 2 {
		t.Fatalf("apps = %+v", p.Apps)
	}
	radarr, sonarr := p.Apps[0], p.Apps[1]
	if radarr.Kind != "radarr" || radarr.Titles != 2 || radarr.Files != 2 || radarr.Size != 30 || radarr.RecycleBin != "/data/recycle" {
		t.Errorf("Radarr's part = %+v", radarr)
	}
	if sonarr.Kind != "sonarr" || sonarr.Titles != 2 || sonarr.Files != 3 || sonarr.Size != 900 || sonarr.RecycleBin != "" {
		t.Errorf("Sonarr's part = %+v", sonarr)
	}
	if want := []BulkOtherEpisode{{ShowID: e.shows["Harbor Lights"], Show: "Harbor Lights", Season: 1, Episode: 2}}; !slices.Equal(p.OtherEpisodes, want) {
		t.Errorf("other episodes = %+v, want %+v", p.OtherEpisodes, want)
	}
	if len(p.Kept) != 1 || p.Kept[0].Title != "Paper Moon" || p.Kept[0].Type != "movie" {
		t.Errorf("kept = %+v", p.Kept)
	}
	if p.RecordedFiles != 1 || p.Files != 6 {
		t.Errorf("files = %d, recorded %d", p.Files, p.RecordedFiles)
	}
	if len(e.radarr.CallsTo(http.MethodDelete, "/movie/5")) != 0 {
		t.Fatal("the preview deleted")
	}

	var run BulkDeleteRun
	if got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk", e.selection()+`,"exclude":true}`, &run); got.StatusCode != http.StatusAccepted {
		t.Fatalf("start -> %d %s", got.StatusCode, got.Body)
	}
	if run.Titles != 6 || run.Movies != 3 || run.Shows != 1 || run.Episodes != 2 || run.Recordings != 1 || run.By == "" {
		t.Errorf("run = %+v", run)
	}
	run = e.wait(t)
	if run.State != "finished" || run.Done != 6 || run.Kept != 1 || run.Failed != 0 || run.FinishedAt == nil {
		t.Errorf("finished run = %+v", run)
	}
	states := map[string]string{}
	for _, it := range run.Items {
		states[it.Title] = it.State
	}
	if want := map[string]string{"Quiet Field": "deleted", "North Road": "deleted", "Paper Moon": "kept", "Glass Coast": "deleted",
		"Harbor Lights": "deleted", "Evening News": "deleted"}; fmt.Sprint(states) != fmt.Sprint(want) {
		t.Errorf("items = %v, want %v", states, want)
	}

	for _, id := range []string{"/movie/5", "/movie/6"} {
		if c := e.radarr.CallsTo(http.MethodDelete, id); len(c) != 1 || c[0].Query != "addImportExclusion=true&deleteFiles=true" {
			t.Errorf("Radarr DELETE %s = %+v", id, c)
		}
	}
	if c := e.sonarr.CallsTo(http.MethodDelete, "/series/8"); len(c) != 1 {
		t.Errorf("Sonarr's show deletes = %+v", c)
	}
	if c := e.sonarr.CallsTo(http.MethodDelete, "/series/7"); len(c) != 0 {
		t.Errorf("Harbor Lights was removed from Sonarr: %+v", c)
	}
	mon := e.sonarr.CallsTo(http.MethodPut, "/episode/monitor")
	if len(mon) != 1 || !slices.Equal(numbers(mon[0].Body["episodeIds"]), []int{71, 72, 81}) || mon[0].Body["monitored"] != false {
		t.Errorf("unmonitor = %+v", mon)
	}
	del := e.sonarr.CallsTo(http.MethodDelete, "/episodefile/bulk")
	if len(del) != 1 || !slices.Equal(numbers(del[0].Body["episodeFileIds"]), []int{701, 702}) {
		t.Errorf("episode file deletes = %+v", del)
	}
	if _, err := os.Stat(e.recorded); !os.IsNotExist(err) {
		t.Errorf("the recording is still there: %v", err)
	}

	// A selection too large is refused before anything is read.
	ids := make([]string, maxSelection+1)
	for i := range ids {
		ids[i] = fmt.Sprint(i + 1)
	}
	body := `{"movies":[` + strings.Join(ids, ",") + `]}`
	for _, path := range []string{"/api/delete/bulk/preview", "/api/delete/bulk"} {
		got := doJSON(t, e.client, http.MethodPost, e.URL+path, body, nil)
		var problem struct{ Type string }
		_ = json.Unmarshal(got.Body, &problem)
		if got.StatusCode != http.StatusUnprocessableEntity || problem.Type != selectionTooLargeType {
			t.Errorf("%s with %d -> %d %s", path, len(ids), got.StatusCode, got.Body)
		}
	}
}

// One run at a time, and Stop ends it after the title in hand, which
// finishes.
func TestBulkDeleteStopsAfterTheTitleInHand(t *testing.T) {
	t.Parallel()
	e := newBulkDeleteEnv(t, true)
	sel := fmt.Sprintf(`{"movies":[%d,%d],"shows":[%d]}`, e.movies["Quiet Field"], e.movies["North Road"], e.shows["Glass Coast"])
	if got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk", sel, nil); got.StatusCode != http.StatusAccepted {
		t.Fatalf("start -> %d %s", got.StatusCode, got.Body)
	}
	select {
	case <-e.asked:
	case <-time.After(10 * time.Second):
		t.Fatal("Radarr wasn't asked")
	}
	var p BulkDeletePreview
	doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk/preview", sel, &p)
	if !p.Running {
		t.Error("the preview doesn't say a run is going")
	}
	got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk", sel, nil)
	var problem struct{ Type string }
	_ = json.Unmarshal(got.Body, &problem)
	if got.StatusCode != http.StatusConflict || problem.Type != deleteRunningType {
		t.Errorf("second run -> %d %s", got.StatusCode, got.Body)
	}
	var stopping BulkDeleteRun
	if got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk/stop", "", &stopping); got.StatusCode != http.StatusOK || stopping.State != "stopping" {
		t.Errorf("stop -> %d %s", got.StatusCode, got.Body)
	}
	close(e.hold)
	run := e.wait(t)
	if run.State != "stopped" || run.Done != 1 || len(run.Items) != 3 || run.Items[0].State != "deleted" ||
		run.Items[1].State != "stopped" || run.Items[2].State != "stopped" {
		t.Errorf("stopped run = %+v", run)
	}
	if n := len(e.radarr.CallsTo(http.MethodDelete, "/movie/6")) + len(e.sonarr.CallsTo(http.MethodDelete, "/series/8")); n != 0 {
		t.Errorf("titles after the stop were deleted (%d calls)", n)
	}
	if got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk/stop", "", nil); got.StatusCode != http.StatusNotFound {
		t.Errorf("stop with none running -> %d", got.StatusCode)
	}
	// The next run may start.
	if got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk", fmt.Sprintf(`{"movies":[%d]}`, e.movies["North Road"]), nil); got.StatusCode != http.StatusAccepted {
		t.Fatalf("next run -> %d %s", got.StatusCode, got.Body)
	}
	if run := e.wait(t); run.State != "finished" || run.Done != 1 || len(e.radarr.CallsTo(http.MethodDelete, "/movie/6")) != 1 {
		t.Errorf("next run = %+v", run)
	}
}

// An app that fails leaves its title failed, with why, and the run goes on.
func TestBulkDeleteGoesOnPastAFailure(t *testing.T) {
	t.Parallel()
	e := newBulkDeleteEnv(t, false)
	e.radarr.Fail = map[string]int{"DELETE /movie/5": http.StatusInternalServerError}
	sel := fmt.Sprintf(`{"movies":[%d,%d]}`, e.movies["Quiet Field"], e.movies["North Road"])
	if got := doJSON(t, e.client, http.MethodPost, e.URL+"/api/delete/bulk", sel, nil); got.StatusCode != http.StatusAccepted {
		t.Fatalf("start -> %d %s", got.StatusCode, got.Body)
	}
	run := e.wait(t)
	if run.State != "finished" || run.Done != 2 || run.Failed != 1 || run.Files != 1 || run.Size != 20 {
		t.Errorf("run = %+v", run)
	}
	first := run.Items[0]
	if first.Title != "Quiet Field" || first.State != "failed" || first.Error == "" || len(first.Errors) != 1 || first.Errors[0].Connection != "Radarr" {
		t.Errorf("failed title = %+v", first)
	}
	if run.Items[1].State != "deleted" || len(e.radarr.CallsTo(http.MethodDelete, "/movie/6")) != 1 {
		t.Errorf("the next title = %+v", run.Items[1])
	}
}
