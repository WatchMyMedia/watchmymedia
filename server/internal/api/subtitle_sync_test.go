package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/opensubtitles"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/subcheck"
	"watchmymedia/server/internal/subcheck/subchecktest"
	"watchmymedia/server/internal/subtitles"
)

// Fixing subtitles' timing is off until an admin turns it on, which needs no
// online provider: files beside the video are fixed too.
func TestFixSubtitleTimingSetting(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	url := srv.URL + "/api/settings"
	var s Settings
	doJSON(t, srv.client, http.MethodGet, url, "", &s)
	if s.Subtitles.FixTiming {
		t.Fatal("on before anyone turned it on")
	}
	for _, on := range []bool{true, false} {
		body := `{"subtitles":{"fixTiming":false}}`
		if on {
			body = `{"subtitles":{"fixTiming":true}}`
		}
		s = Settings{}
		if code := doJSON(t, srv.client, http.MethodPut, url, body, &s).StatusCode; code != http.StatusOK || s.Subtitles.FixTiming != on {
			t.Fatalf("saving %t -> %d %+v", on, code, s.Subtitles)
		}
	}
	if v, _ := settings.New(srv.q).Get(t.Context(), settings.KeySubtitleFixTiming, ""); v != "0" {
		t.Errorf("stored as %q", v)
	}
}

// filmLines are when the lines of the tests' film are spoken.
var filmLines = subchecktest.Film(1)

// syncEnv is a server that fixes subtitles' timing, with a film that has an
// English text track (s2) and a picture track (s3). Beside it is a Spanish
// subtitle (x0) that drifts and starts late, and one was downloaded (d1)
// that is 4 s early.
type syncEnv struct {
	*testEnv
	deps Deps // what the server runs with, for what has no route
	src  *subchecktest.Source
	file db.MediaFile
}

func newSyncEnv(t *testing.T, adjust func(*Deps)) *syncEnv {
	t.Helper()
	e := &syncEnv{src: subchecktest.FFmpeg(t, subchecktest.Again(filmLines, 7), nil)}
	e.testEnv = newTestServerWith(t, func(d *Deps) {
		d.Log = slog.New(slog.DiscardHandler)
		d.Subtitles = playback.NewSubtitles(e.src.Bin, filepath.Join(t.TempDir(), "subtitles"))
		d.Subtitles.ReadsAtNormalPriority()
		d.Subtitles.PrepareDelay = 0
		t.Cleanup(d.Subtitles.Close)
		d.SubtitleChecks = subcheck.New(d.Queries, d.Settings, d.Subtitles, d.Log)
		t.Cleanup(d.SubtitleChecks.Close)
		d.OnlineSubtitles = subtitles.New(d.Queries, d.Settings, opensubtitles.New("", "WatchMyMedia vtest", ""), filepath.Join(d.DataDir, "subtitles-downloaded"), d.Log)
		d.handedSubtitles = newHandedSubtitles()
		if adjust != nil {
			adjust(d)
		}
		e.deps = *d
	})
	e.file = languageFile(t, e.testEnv, []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, Language: "eng", Default: true}},
		[]probe.SubtitleStream{{Index: 2, Codec: "subrip", Language: "eng"}, {Index: 3, Codec: "hdmv_pgs_subtitle", Language: "eng", Image: true}})
	e.write(t, ".es.vtt", subchecktest.VTT(subchecktest.Off(filmLines, subchecktest.PAL, 2_000)))
	e.download(t, "77", 0, subchecktest.Off(filmLines, 1, 4_000))
	e.turn(t, true)
	return e
}

func (e *syncEnv) turn(t *testing.T, on bool) {
	t.Helper()
	if code := doJSON(t, e.client, http.MethodPut, e.URL+"/api/settings", fmt.Sprintf(`{"subtitles":{"fixTiming":%t}}`, on), nil).StatusCode; code != http.StatusOK {
		t.Fatalf("setting -> %d", code)
	}
}

// write puts a file beside the film.
func (e *syncEnv) write(t *testing.T, suffix, text string) string {
	t.Helper()
	path := strings.TrimSuffix(e.file.Path, ".mp4") + suffix
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (e *syncEnv) download(t *testing.T, result string, exact int64, starts []int64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), result+".srt")
	if err := os.WriteFile(path, []byte(subchecktest.SRT(starts)), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := e.q.InsertDownloadedSubtitle(t.Context(), db.InsertDownloadedSubtitleParams{MediaFileID: e.file.ID, Provider: "opensubtitles", ProviderFileID: result, Language: "en", HashMatch: exact, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	return subtitles.TrackID(r.ID)
}

func (e *syncEnv) at(format string, args ...any) string {
	return fmt.Sprintf("%s/api/files/%d", e.URL, e.file.ID) + fmt.Sprintf(format, args...)
}

// play starts or, with a playId, decides again a play, and gives its tracks.
func (e *syncEnv) play(t *testing.T, c *http.Client, extra string) (playback.Decision, map[string]playback.SubtitleTrack) {
	t.Helper()
	var d playback.Decision
	if r := doJSON(t, c, http.MethodPost, e.at("/playback"), subtitleProfileBody(extra), &d); r.StatusCode != http.StatusOK {
		t.Fatalf("playback -> %d %s", r.StatusCode, r.Body)
	}
	tracks := map[string]playback.SubtitleTrack{}
	for _, s := range d.Subtitles {
		tracks[s.ID] = s
	}
	return d, tracks
}

// ask checks a track as an admin does.
func (e *syncEnv) ask(t *testing.T, track, want string) playback.SubtitleTrack {
	t.Helper()
	var out SubtitleCheck
	if r := doJSON(t, e.client, http.MethodPost, e.at("/subtitles/%s/sync", track), "", &out); r.StatusCode != http.StatusOK || out.Answer != want {
		t.Fatalf("checking %s -> %d %s, want %s", track, r.StatusCode, r.Body, want)
	}
	return out.Track
}

func (e *syncEnv) use(t *testing.T, track, which string) playback.SubtitleTrack {
	t.Helper()
	var out SubtitleChoice
	if r := doJSON(t, e.client, http.MethodPut, e.at("/subtitles/%s/sync", track), `{"use":"`+which+`"}`, &out); r.StatusCode != http.StatusOK {
		t.Fatalf("using %s of %s -> %d %s", which, track, r.StatusCode, r.Body)
	}
	return out.Track
}

func (e *syncEnv) timing(t *testing.T, c *http.Client, method, track, body string) SubtitleTiming {
	t.Helper()
	var out SubtitleTiming
	if r := doJSON(t, c, method, e.at("/subtitles/%s", track), body, &out); r.StatusCode != http.StatusOK {
		t.Fatalf("%s %s -> %d %s", method, track, r.StatusCode, r.Body)
	}
	return out
}

// inStep reports whether a subtitle's lines show when the film's are spoken,
// give or take what nobody sees.
func inStep(b []byte, format string, later int64) bool {
	starts := playback.CueStarts(b, format)
	if len(starts) != len(filmLines) {
		return false
	}
	for i, at := range filmLines {
		if d := starts[i] - later - at; d < -150 || d > 150 {
			return false
		}
	}
	return true
}

func (e *syncEnv) fetch(t *testing.T, c *http.Client, path string) []byte {
	t.Helper()
	r := doJSON(t, c, http.MethodGet, e.URL+path, "", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("GET %s -> %d", path, r.StatusCode)
	}
	return r.Body
}

func (e *syncEnv) wantInStep(t *testing.T, path string, want bool) {
	t.Helper()
	if got := inStep(e.fetch(t, e.client, path), "webvtt", 0); got != want {
		t.Errorf("%s in step: %t, want %t", path, got, want)
	}
}

func TestFixSubtitleTiming(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	exact := e.download(t, "78", 1, filmLines)
	sam, _ := securityTestUser(t, e.testEnv, "sam")

	// Only admins are offered it, and only for what can be off.
	_, mine := e.play(t, e.client, "")
	_, sams := e.play(t, sam, "")
	for id, want := range map[string]bool{"x0": true, "d1": true, exact: false, "s2": false, "s3": false} {
		if mine[id].CanFixTiming != want || sams[id].CanFixTiming {
			t.Errorf("%s can be fixed: admin %t, member %t; want %t and false", id, mine[id].CanFixTiming, sams[id].CanFixTiming, want)
		}
	}
	refuse := func(c *http.Client, method, track, body string, want int, says string) {
		t.Helper()
		if r := doJSON(t, c, method, e.at("/subtitles/%s/sync", track), body, nil); r.StatusCode != want || !strings.Contains(string(r.Body), says) {
			t.Errorf("%s %s -> %d %s, want %d %q", method, track, r.StatusCode, r.Body, want, says)
		}
	}
	refuse(sam, http.MethodPost, "x0", "", http.StatusForbidden, "")
	refuse(sam, http.MethodPut, "x0", `{"use":"original"}`, http.StatusForbidden, "")
	refuse(e.client, http.MethodPost, "x9", "", http.StatusNotFound, "")
	refuse(e.client, http.MethodPost, "s2", "", http.StatusUnprocessableEntity, "")
	refuse(e.client, http.MethodPost, exact, "", http.StatusUnprocessableEntity, "")
	refuse(e.client, http.MethodPut, "x0", `{"use":"corrected"}`, http.StatusConflict, "no corrected timing")
	refuse(e.client, http.MethodPut, "x0", `{"use":"both"}`, http.StatusUnprocessableEntity, "")

	fixed := e.ask(t, "x0", "corrected")
	if want := fmt.Sprintf("/api/files/%d/subtitles/x0.vtt?v=1", e.file.ID); fixed.URL != want || !fixed.TimingFixed || !fixed.CanFixTiming || fixed.TimingMs != 0 || fixed.Language != "es" {
		t.Fatalf("the corrected track: %+v, want it at %s", fixed, want)
	}
	e.wantInStep(t, fixed.URL, true)
	e.wantInStep(t, mine["x0"].URL, false)
	if _, tracks := e.play(t, e.client, ""); tracks["x0"].URL != fixed.URL || !tracks["x0"].TimingFixed || tracks["d1"].TimingFixed {
		t.Errorf("the next play: %+v", tracks)
	}

	// The subtitle as it came, for everyone, until an admin says otherwise.
	if tr := e.use(t, "x0", "original"); tr.TimingFixed || !tr.CanFixTiming || !strings.HasSuffix(tr.URL, "?v=0") {
		t.Errorf("the original: %+v", tr)
	}
	if _, tracks := e.play(t, sam, ""); tracks["x0"].TimingFixed {
		t.Errorf("Sam's play after the original was chosen: %+v", tracks["x0"])
	}
	if tr := e.use(t, "x0", "corrected"); tr.URL != fixed.URL || !tr.TimingFixed {
		t.Errorf("corrected again: %+v", tr)
	}
	e.use(t, "x0", "original")
	if tr := e.ask(t, "x0", "corrected"); tr.URL != fixed.URL {
		t.Errorf("asking again takes the choice back: %+v", tr)
	}

	// Another cut's is served as it came, and another film's too.
	e.write(t, ".fr.vtt", subchecktest.VTT(subchecktest.Cut(filmLines))) // x1
	e.write(t, ".it.vtt", subchecktest.VTT(subchecktest.Film(99)))       // x2
	e.write(t, ".pt.vtt", subchecktest.VTT(filmLines))                   // x3
	for track, want := range map[string]string{"x1": "notSure", "x2": "notThis", "x3": "inStep"} {
		if tr := e.ask(t, track, want); tr.TimingFixed || !strings.HasSuffix(tr.URL, "?v=0") {
			t.Errorf("%s: %+v", track, tr)
		}
	}

	// Off: nothing is offered, asked for or served corrected; what was found
	// is kept.
	e.turn(t, false)
	refuse(e.client, http.MethodPost, "x0", "", http.StatusConflict, fixTimingOffType)
	refuse(e.client, http.MethodPost, "x0", "", http.StatusConflict, "Settings › Audio & subtitles")
	refuse(e.client, http.MethodPut, "x0", `{"use":"original"}`, http.StatusConflict, fixTimingOffType)
	if _, tracks := e.play(t, e.client, ""); tracks["x0"].TimingFixed || tracks["x0"].CanFixTiming || !strings.HasSuffix(tracks["x0"].URL, "?v=0") {
		t.Errorf("a play while it is off: %+v", tracks["x0"])
	}
	e.wantInStep(t, strings.TrimSuffix(fixed.URL, "?v=1"), false)
	e.turn(t, true)
	if _, tracks := e.play(t, e.client, ""); !tracks["x0"].TimingFixed {
		t.Errorf("a play after it was turned on again: %+v", tracks["x0"])
	}
}

// A version's URL can be kept by an app; one that names none gives whatever
// is served now, so it is asked for again each time.
func TestSubtitleVersionCaching(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	e.ask(t, "x0", "corrected")
	path := fmt.Sprintf("/api/files/%d/subtitles/x0.vtt", e.file.ID)
	get := func(query string, header ...string) reply {
		t.Helper()
		return doJSON(t, e.client, http.MethodGet, e.URL+path+query, "", nil, header...)
	}
	came, fixed, now := get("?v=0"), get("?v=1"), get("")
	if came.Header.Get("ETag") == fixed.Header.Get("ETag") || now.Header.Get("ETag") != fixed.Header.Get("ETag") || now.Header.Get("ETag") == "" {
		t.Errorf("tags: as it came %s, corrected %s, now %s", came.Header.Get("ETag"), fixed.Header.Get("ETag"), now.Header.Get("ETag"))
	}
	if !inStep(now.Body, "webvtt", 0) || !inStep(fixed.Body, "webvtt", 0) || inStep(came.Body, "webvtt", 0) {
		t.Error("the versions aren't what they say")
	}
	if a, b := fixed.Header.Get("Cache-Control"), now.Header.Get("Cache-Control"); a != "private, max-age=3600" || b != "private, no-cache" {
		t.Errorf("Cache-Control: %q for a version, %q for whatever is served now", a, b)
	}
	if r := get("?v=1", "If-None-Match", fixed.Header.Get("ETag")); r.StatusCode != http.StatusNotModified || len(r.Body) != 0 {
		t.Errorf("the same version again -> %d, %d bytes", r.StatusCode, len(r.Body))
	}
	// An event playlist's start moves whichever version it is.
	if r := get("?v=1&shift=10000"); !inStep(r.Body, "webvtt", -10_000) {
		t.Error("the corrected version isn't moved to the session's start")
	}
	for _, bad := range []string{"?v=-1", "?v=x"} {
		if r := get(bad); r.StatusCode != http.StatusNotFound {
			t.Errorf("%s -> %d", bad, r.StatusCode)
		}
	}
	// Another subtitle in its place gets no other's correction, whatever
	// version is asked for.
	path2 := e.write(t, ".es.vtt", subchecktest.VTT(filmLines))
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path2, later, later); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "?v=0", "?v=1"} {
		if r := get(q); !inStep(r.Body, "webvtt", 0) {
			t.Errorf("the new subtitle at %q was moved", q)
		}
	}
}

// The trap in all this: on a new subtitle's first play the server finds how
// far off it is while the person is moving it by hand. Their app adds what
// they set to the subtitle it has, so that is what the play keeps and what
// the timing is saved for.
func TestAPlayKeepsItsVersion(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	sam, _ := securityTestUser(t, e.testEnv, "sam")
	d, first := e.play(t, sam, "")
	if first["x0"].TimingFixed || !strings.HasSuffix(first["x0"].URL, "/x0.vtt?v=0") {
		t.Fatalf("the first play: %+v", first["x0"])
	}
	e.ask(t, "x0", "corrected")

	e.wantInStep(t, first["x0"].URL, false) // fetched again in the same play
	if got := e.timing(t, sam, http.MethodPut, "x0/timing", `{"timingMs":2000}`); got.TimingMs != 2000 {
		t.Errorf("saved by an app that names no version: %+v", got)
	}
	again, tracks := e.play(t, sam, fmt.Sprintf(`,"playId":%q`, d.PlayID))
	if tr := tracks["x0"]; again.PlayID != d.PlayID || tr.URL != first["x0"].URL || tr.TimingFixed || tr.TimingMs != 2000 {
		t.Errorf("the same play decided again: %+v", tr)
	}

	// The next play has the corrected one, without the timing made on the
	// other: it would put it 2 s out.
	_, tracks = e.play(t, sam, "")
	if tr := tracks["x0"]; !tr.TimingFixed || !strings.HasSuffix(tr.URL, "?v=1") || tr.TimingMs != 0 {
		t.Errorf("the next play: %+v", tr)
	}
	// What an app saves now is for that one, and one that names a version
	// is taken at its word.
	e.timing(t, sam, http.MethodPut, "x0/timing", `{"timingMs":-300}`)
	e.timing(t, sam, http.MethodPut, "x0/timing?v=0", `{"timingMs":2100}`)
	if _, tracks = e.play(t, sam, ""); tracks["x0"].TimingMs != -300 {
		t.Errorf("a timing on the corrected one: %+v", tracks["x0"])
	}
	// Another person's play doesn't stand for Sam's.
	if got := e.timing(t, e.client, http.MethodPut, "x0/timing", `{"timingMs":100}`); got.TimingMs != 100 {
		t.Errorf("the admin's own: %+v", got)
	}
	// Choosing the subtitle as it came brings back what was made on it.
	e.use(t, "x0", "original")
	if _, tracks = e.play(t, sam, ""); tracks["x0"].TimingMs != 2100 || tracks["x0"].TimingFixed {
		t.Errorf("after the original was chosen: %+v", tracks["x0"])
	}
	if got := e.timing(t, sam, http.MethodDelete, "x0/timing", ""); got.TimingMs != 0 {
		t.Errorf("reset: %+v", got)
	}
	e.use(t, "x0", "corrected")
	if _, tracks = e.play(t, sam, ""); tracks["x0"].TimingMs != -300 {
		t.Errorf("the corrected one's timing went with the other's: %+v", tracks["x0"])
	}
	if _, tracks = e.play(t, e.client, ""); tracks["x0"].TimingMs != 100 {
		t.Errorf("the admin's timing: %+v", tracks["x0"])
	}
}

// A timing for everyone belongs to its version as a person's own does.
func TestSharedTimingBelongsToItsVersion(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	sam, _ := securityTestUser(t, e.testEnv, "sam")
	e.timing(t, e.client, http.MethodPut, "d1/timing", `{"timingMs":3900,"everyone":true}`)
	if _, tracks := e.play(t, sam, ""); tracks["d1"].TimingMs != 3900 || !tracks["d1"].TimingShared {
		t.Fatalf("timed for everyone: %+v", tracks["d1"])
	}
	if tr := e.ask(t, "d1", "corrected"); tr.TimingMs != 0 || tr.TimingShared || !tr.TimingFixed {
		t.Errorf("corrected on an admin's word: %+v", tr)
	}
	if _, tracks := e.play(t, sam, ""); tracks["d1"].TimingMs != 0 || !tracks["d1"].TimingFixed {
		t.Errorf("corrected, for Sam: %+v", tracks["d1"])
	}
	if tr := e.use(t, "d1", "original"); tr.TimingMs != 3900 || !tr.TimingShared || tr.TimingFixed {
		t.Errorf("the original: %+v", tr)
	}
	if _, tracks := e.play(t, sam, ""); tracks["d1"].TimingMs != 3900 || !tracks["d1"].TimingShared {
		t.Errorf("the original, for Sam: %+v", tracks["d1"])
	}
}

// Every place that serves a subtitle from outside the video serves the same
// version of it.
func TestCorrectedSubtitlesEverywhere(t *testing.T) {
	t.Parallel()
	var mgr *playback.Manager
	e := newSyncEnv(t, func(d *Deps) {
		mgr = playback.NewManager("ffmpeg-is-not-run", t.TempDir(), playback.Capabilities{Encoder: "libx264", LibASS: true}, time.Minute, 4, d.Log)
		t.Cleanup(mgr.StopAll)
		d.Playback = mgr
	})
	// An ASS file keeps its form when it is burned in or an app draws it.
	e.write(t, ".fr.ass", subchecktest.ASS(subchecktest.Off(filmLines, 1, -7_000))) // x1
	for _, id := range []string{"x0", "x1", "d1"} {
		e.ask(t, id, "corrected")
	}
	ctx := auth.WithUser(t.Context(), auth.User{ID: 1, IsAdmin: true})
	row, err := e.q.GetMediaFile(ctx, e.file.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, err := probe.Parse(*row.Probe)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("the route", func(t *testing.T) {
		_, tracks := e.play(t, e.client, "")
		for _, id := range []string{"x0", "d1"} { // the stand-in ffmpeg makes no WebVTT of x1
			if tr := tracks[id]; !tr.TimingFixed || !inStep(e.fetch(t, e.client, tr.URL), "webvtt", 0) {
				t.Errorf("%+v", tr)
			}
		}
		if b := e.fetch(t, e.client, fmt.Sprintf("/api/files/%d/subtitles/x1.ass?v=1", e.file.ID)); !inStep(b, "ass", 0) || !strings.Contains(string(b), "[Script Info]") {
			t.Errorf("as ASS: %.200s", b)
		}
	})

	// decided is a play that converts the film, with a track burned in or not.
	decided := func(t *testing.T, burn string) (playback.Decision, []playback.Sidecar, playback.Request) {
		t.Helper()
		sidecars := playback.FindSidecars(row.Path)
		req := playback.Request{Profile: playback.Profile{Containers: []string{"mp4"}, VideoCodecs: []string{"h264"}, AudioCodecs: []string{"aac"}, MaxHeight: 360, SubtitleFormats: []string{"webvtt"}},
			SubtitleID: burn, BurnIn: burn != "", Playlist: "vod"}
		d, _ := decideTracks(ctx, e.deps, row, info, req, sidecars, mgr.Capabilities(), trackPreferences{})
		if d.Protocol != "hls" || d.Video.Copy {
			t.Fatalf("the decision: %+v", d)
		}
		withSubtitleVersions(ctx, e.deps, row, d.Subtitles, nil)
		syncBurnIn(&d)
		return d, sidecars, req
	}

	t.Run("HLS renditions", func(t *testing.T) {
		d, _, req := decided(t, "")
		o, err := vodOptions(ctx, e.deps, row, info, d, req)
		if err != nil {
			t.Fatal(err)
		}
		read := func(id string) bool {
			t.Helper()
			b, err := o.Subtitle(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			return inStep(b, "webvtt", 0)
		}
		if !read("x0") || !read("d1") {
			t.Error("a rendition isn't the corrected subtitle")
		}
		// The session keeps it when an admin chooses the other.
		e.use(t, "x0", "original")
		defer e.use(t, "x0", "corrected")
		if !read("x0") {
			t.Error("a rendition changed in the middle of the play")
		}
	})

	t.Run("burned in", func(t *testing.T) {
		for _, c := range []struct {
			id     string
			timing int64
		}{{"x0", 0}, {"x0", 1500}, {"x1", 0}, {"x1", -800}} {
			d, sidecars, _ := decided(t, c.id)
			d.BurnIn.TimingMs = c.timing
			spec := sessionSpec(row, 1, d, 0, sidecars)
			own := spec.BurnInFile
			withBurnInTiming(ctx, e.deps, row, mgr.Capabilities(), &d, &spec)
			b, err := os.ReadFile(spec.BurnInFile)
			// As ASS, whatever it came as: WebVTT would put a sign's words
			// at the top of the picture down among the talk.
			if err != nil || spec.BurnInFile == own || !inStep(b, "ass", c.timing) {
				t.Errorf("%s moved %d: burned from %s, %v", c.id, c.timing, spec.BurnInFile, err)
			}
			if d.BurnIn.TimingApplied != (c.timing != 0) || !d.BurnIn.TimingFixed {
				t.Errorf("%s moved %d: %+v", c.id, c.timing, d.BurnIn)
			}
		}
		// The person's own timing alone moves it as well.
		e.use(t, "x0", "original")
		d, sidecars, _ := decided(t, "x0")
		d.BurnIn.TimingMs = 700
		spec := sessionSpec(row, 1, d, 0, sidecars)
		withBurnInTiming(ctx, e.deps, row, mgr.Capabilities(), &d, &spec)
		if b, err := os.ReadFile(spec.BurnInFile); err != nil || len(playback.CueStarts(b, "ass")) != len(filmLines) || !d.BurnIn.TimingApplied || d.BurnIn.TimingFixed {
			t.Errorf("moved by hand alone: burned from %s, %v, %+v", spec.BurnInFile, err, d.BurnIn)
		}
		e.use(t, "x0", "corrected")
		// Nothing to change: the file itself, as before.
		e.use(t, "x0", "original")
		defer e.use(t, "x0", "corrected")
		d, sidecars, _ = decided(t, "x0")
		spec = sessionSpec(row, 1, d, 0, sidecars)
		withBurnInTiming(ctx, e.deps, row, mgr.Capabilities(), &d, &spec)
		if spec.BurnInFile != sidecars[0].Path {
			t.Errorf("as it came: burned from %s", spec.BurnInFile)
		}
	})

	t.Run("burned in while films are read", func(t *testing.T) {
		e.write(t, ".pt.vtt", subchecktest.VTT(subchecktest.Off(filmLines, 1, -2_000))) // x2
		e.ask(t, "x2", "corrected")
		release := e.src.Hold(t)
		var read []<-chan struct{}
		for id := range int64(2) { // as many as there may be
			read = append(read, e.deps.Subtitles.Prepare(1000+id, row.Path, []playback.Track{{Index: 2, Format: "webvtt"}}))
		}
		defer func() {
			release()
			for _, done := range read {
				<-done
			}
		}()
		d, sidecars, _ := decided(t, "x2")
		spec := sessionSpec(row, 1, d, 0, sidecars)
		withBurnInTiming(ctx, e.deps, row, mgr.Capabilities(), &d, &spec)
		if b, err := os.ReadFile(spec.BurnInFile); err != nil || !inStep(b, "webvtt", 0) || !d.BurnIn.TimingFixed {
			t.Errorf("burned from %s: %v, %+v", spec.BurnInFile, err, d.BurnIn)
		}
	})

	t.Run("a question about the scene", func(t *testing.T) {
		read := func() map[string]bool {
			t.Helper()
			out := map[string]bool{}
			for _, tr := range sceneTracks(ctx, e.deps, &scene{row: row, info: info}) {
				b, whole, err := tr.read(ctx, 0, subchecktest.FilmMs)
				if err != nil || !whole {
					t.Fatalf("%s %s: whole %t, %v", tr.source, tr.language, whole, err)
				}
				out[tr.source+" "+tr.language] = inStep(b, "webvtt", 0)
			}
			return out
		}
		if got := read(); !got["file es"] || !got["downloaded en"] {
			t.Errorf("in step: %v", got)
		}
		// Whoever is watching it as it came is asked about what they see.
		me := auth.User{ID: 1}
		e.deps.handedSubtitles.remember(me, row.ID, "watching", []playback.SubtitleTrack{{ID: "x0", External: true, File: playback.FindSidecars(row.Path)[0]}})
		if got := read(); got["file es"] || !got["downloaded en"] {
			t.Errorf("in step, for a play that has it as it came: %v", got)
		}
	})

	t.Run("offline", func(t *testing.T) {
		create := func(profile, extra, device string) OfflineDownload {
			t.Helper()
			var d OfflineDownload
			body := `{"profile":` + profile + extra + `,"client":{"deviceId":"` + device + `","name":"phone"}}`
			if r := doJSON(t, e.client, http.MethodPost, e.at("/offline"), body, &d); r.StatusCode != http.StatusCreated {
				t.Fatalf("offline -> %d %s", r.StatusCode, r.Body)
			}
			return d
		}
		spanish := func(d OfflineDownload) playback.SubtitleTrack {
			for _, s := range d.Decision.Subtitles {
				if s.ID == "x0" {
					return s
				}
			}
			return playback.SubtitleTrack{}
		}
		tokenFor := func(d OfflineDownload) string {
			t.Helper()
			var tok OfflineToken
			doJSON(t, e.client, http.MethodPost, e.URL+"/api/offline/downloads/"+d.ID+"/token", "", &tok)
			return tok.Token
		}
		file := create(directProfile, "", "phone-1")
		burned := create(strings.TrimSuffix(directProfile, "}")+`,"maxHeight":360}`, `,"subtitleId":"x0","burnIn":true`, "phone-2")
		e.use(t, "x0", "original")
		asItCame := create(directProfile, "", "phone-3")
		if s := spanish(file); s.URL != "/api/offline/"+file.ID+"/subtitles/x0.vtt" || !s.TimingFixed {
			t.Errorf("a download with the corrected one: %+v", s)
		}
		if s := spanish(asItCame); s.TimingFixed {
			t.Errorf("a download with the original: %+v", s)
		}
		// Each device gets what it was given, whatever is chosen since.
		check := func(d OfflineDownload, want bool) {
			t.Helper()
			code, _, b := get(t, e.URL+"/api/offline/"+d.ID+"/subtitles/x0.vtt?access_token="+tokenFor(d))
			if code != http.StatusOK || inStep(b, "webvtt", 0) != want {
				t.Errorf("download %s -> %d, in step %t; want %t", d.ID, code, !want, want)
			}
		}
		check(file, true)
		check(asItCame, false)
		e.use(t, "x0", "corrected")
		check(file, true)
		check(asItCame, false)

		rec, err := e.q.GetOfflineDownload(ctx, burned.ID)
		if err != nil {
			t.Fatal(err)
		}
		e.use(t, "x0", "original")
		defer e.use(t, "x0", "corrected")
		spec, err := offlineSpec(ctx, e.deps, offlineMedia{rec: rec, file: row, user: auth.User{ID: 1}})
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(spec.BurnInFile)
		if err != nil || !inStep(b, "ass", 0) {
			t.Errorf("burned into a download from %s: %v", spec.BurnInFile, err)
		}
		if b, err := spec.VOD.Subtitle(ctx, "x0"); err != nil || !inStep(b, "webvtt", 0) {
			t.Errorf("a download's rendition isn't what it was given: %v", err)
		}
		var stored offlineRequest
		if err := json.Unmarshal([]byte(rec.Request), &stored); err != nil || stored.Versions["x:"+filepath.Base(playback.FindSidecars(row.Path)[0].Path)] != 1 {
			t.Errorf("kept with the download: %+v, %v", stored.Versions, err)
		}
	})
}

// Playing a film is what gets its subtitles checked, in the background, from
// the read of the film's own that the play starts anyway.
func TestAPlayChecksSubtitles(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	served := func() (string, string) {
		_, tracks := e.play(t, e.client, "")
		return tracks["x0"].URL, tracks["d1"].URL
	}
	if x, d := served(); !strings.HasSuffix(x, "?v=0") || !strings.HasSuffix(d, "?v=0") {
		t.Fatalf("the first play waited for the check: %s %s", x, d)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		x, d := served()
		if strings.HasSuffix(x, "?v=1") && strings.HasSuffix(d, "?v=1") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never corrected: %s %s", x, d)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e.src.Reads() != 1 {
		t.Errorf("the film was read %d times, want once", e.src.Reads())
	}

	off := newSyncEnv(t, nil)
	off.turn(t, false)
	off.play(t, off.client, "")
	if err := off.deps.Subtitles.Read(t.Context(), off.file.ID, off.file.Path, []playback.Track{{Index: 2, Format: "webvtt"}}); err != nil {
		t.Fatal(err)
	}
	off.deps.SubtitleChecks.Close() // and whatever it was doing is done
	var checks int
	if err := off.conn.QueryRowContext(t.Context(), `SELECT count(*) FROM subtitle_checks`).Scan(&checks); err != nil || checks != 0 {
		t.Errorf("%d checks while it is off, %v", checks, err)
	}
	if _, ok := off.deps.Subtitles.Extracted(off.file.ID, off.file.Path, 3, playback.TimesFormat); ok {
		t.Error("a picture track's times were read while it is off")
	}
}

// The record of what plays were given stays small, and is each person's own.
func TestHandedSubtitles(t *testing.T) {
	t.Parallel()
	h := newHandedSubtitles()
	now := time.Now()
	h.now = func() time.Time { now = now.Add(time.Second); return now }
	track := func(v int64, format string) []playback.SubtitleTrack {
		return []playback.SubtitleTrack{{ID: "d1", External: true, Version: v, Format: format}, {ID: "s2"}}
	}
	tv, phone, other := auth.User{ID: 1, SignInID: "tv"}, auth.User{ID: 1, SignInID: "phone"}, auth.User{ID: 2, SignInID: "other"}
	h.remember(tv, 7, "first", track(0, "ass"))
	h.remember(tv, 7, "second", track(1, "webvtt"))
	h.remember(other, 7, "other", track(3, "webvtt"))
	h.remember(tv, 7, "none", []playback.SubtitleTrack{{ID: "s2"}})
	if v := h.last(tv, 7); v["d1"] != 1 || len(v) != 1 {
		t.Errorf("the latest play: %v", v)
	}
	if v := h.play(1, 7, "first"); v["d1"] != 0 || len(v) != 1 {
		t.Errorf("the first play: %v", v)
	}
	if h.play(1, 7, "other") != nil || h.play(1, 8, "first") != nil || h.last(tv, 8) != nil {
		t.Error("another person's or another file's play")
	}
	if f := h.format(tv, 7, "d1"); f != "webvtt" {
		t.Errorf("format %q", f)
	}
	h.replace(tv, 7, track(2, "webvtt")[0])
	if h.last(tv, 7)["d1"] != 2 || h.play(1, 7, "first")["d1"] != 0 {
		t.Error("a new version belongs to the latest play")
	}
	// Another of the person's devices has what it was given itself, and
	// until it has been given something, what the other one has.
	if h.last(phone, 7)["d1"] != 2 {
		t.Error("a device that wasn't given anything")
	}
	h.replace(phone, 7, track(9, "webvtt")[0])
	if h.last(tv, 7)["d1"] != 2 {
		t.Error("what the phone was given is taken for the TV's")
	}
	h.remember(phone, 7, "on the phone", track(5, "ass"))
	if a, b := h.last(tv, 7)["d1"], h.last(phone, 7)["d1"]; a != 2 || b != 5 || h.format(tv, 7, "d1") != "webvtt" || h.format(phone, 7, "d1") != "ass" {
		t.Errorf("the TV has version %d and the phone %d, want 2 and 5", a, b)
	}
	// A track that is gone is forgotten in every play of its file.
	h.remember(phone, 8, "another film", track(4, "ass"))
	h.forget(7, "d1")
	if len(h.last(tv, 7)) != 0 || len(h.last(phone, 7)) != 0 || len(h.play(1, 7, "first")) != 0 || h.last(phone, 8)["d1"] != 4 {
		t.Errorf("after d1 went: %v %v %v, another film's %v", h.last(tv, 7), h.last(phone, 7), h.play(1, 7, "first"), h.last(phone, 8))
	}
	for i := range maxHandedSubtitles {
		h.remember(auth.User{ID: 3}, 7, fmt.Sprint("play ", i), track(0, "webvtt"))
	}
	if n := len(h.plays); n != maxHandedSubtitles {
		t.Errorf("%d plays remembered, want %d", n, maxHandedSubtitles)
	}
	if h.last(tv, 7) != nil || h.last(auth.User{ID: 3}, 7) == nil {
		t.Error("the oldest plays go first")
	}
}

// Someone who watches on two devices has a version on each. An app that
// doesn't say which one it moved means its own.
func TestTimingIsForTheDevicesVersion(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	tv, _ := securityTestUser(t, e.testEnv, "sam")
	phone, r := loginFor(t, e.URL, "sam", "synthetic-password", "")
	if r.StatusCode != http.StatusOK {
		t.Fatalf("the phone's sign-in -> %d", r.StatusCode)
	}
	if _, tracks := e.play(t, tv, ""); tracks["x0"].TimingFixed {
		t.Fatalf("the TV's play: %+v", tracks["x0"])
	}
	e.ask(t, "x0", "corrected")
	if _, tracks := e.play(t, phone, ""); !tracks["x0"].TimingFixed {
		t.Fatalf("the phone's play: %+v", tracks["x0"])
	}
	e.timing(t, tv, http.MethodPut, "x0/timing", `{"timingMs":2000}`) // on the subtitle as it came
	if _, tracks := e.play(t, phone, ""); tracks["x0"].TimingMs != 0 {
		t.Errorf("the TV's timing was put on the corrected subtitle: %+v", tracks["x0"])
	}
	e.use(t, "x0", "original")
	if _, tracks := e.play(t, phone, ""); tracks["x0"].TimingMs != 2000 {
		t.Errorf("the subtitle as it came: %+v", tracks["x0"])
	}
}

// The original can be chosen before the server has looked at a subtitle, and
// a play that looks at it later leaves it.
func TestOriginalChosenBeforeAnyCheck(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	if tr := e.use(t, "x0", "original"); tr.TimingFixed || !tr.CanFixTiming {
		t.Fatalf("chosen: %+v", tr)
	}
	e.readFilm(t)
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, tracks := e.play(t, e.client, "")
		if tracks["x0"].TimingFixed {
			t.Fatalf("a play took back the choice: %+v", tracks["x0"])
		}
		if tracks["d1"].TimingFixed { // looked at after x0
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the other subtitle was never corrected")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Removing a download removes what was found of it: the next one can have
// its ID.
func TestDeletedDownloadIsForgotten(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, nil)
	e.ask(t, "d1", "corrected")
	e.timing(t, e.client, http.MethodPut, "d1/timing", `{"timingMs":200}`)
	if code := doJSON(t, e.client, http.MethodDelete, e.at("/subtitles/d1"), "", nil).StatusCode; code != http.StatusNoContent {
		t.Fatalf("delete -> %d", code)
	}
	if id := e.download(t, "79", 0, filmLines); id != "d1" {
		t.Fatalf("the next download is %s: this test needs the ID used again", id)
	}
	d, tracks := e.play(t, e.client, "")
	if tracks["d1"].TimingFixed || tracks["d1"].TimingMs != 0 {
		t.Errorf("a new download has the old one's timing: %+v", tracks["d1"])
	}
	// Nor does that play, which had this one as it came, keep to that for the
	// next, which is late.
	if code := doJSON(t, e.client, http.MethodDelete, e.at("/subtitles/d1"), "", nil).StatusCode; code != http.StatusNoContent {
		t.Fatalf("delete -> %d", code)
	}
	if id := e.download(t, "80", 0, subchecktest.Off(filmLines, 1, -3_000)); id != "d1" {
		t.Fatalf("the next download is %s: this test needs the ID used again", id)
	}
	e.readFilm(t)
	if _, err := e.deps.SubtitleChecks.Check(t.Context(), e.checkFile(t), subcheck.Download(e.deps.OnlineSubtitles.List(t.Context(), e.file.ID)[0])); err != nil {
		t.Fatal(err)
	}
	if _, tracks := e.play(t, e.client, fmt.Sprintf(`,"playId":%q`, d.PlayID)); !tracks["d1"].TimingFixed {
		t.Errorf("the play has the version of the old one for a new download: %+v", tracks["d1"])
	}
}

// checkFile is the film as checks of its subtitles see it.
func (e *syncEnv) checkFile(t *testing.T) subcheck.File {
	t.Helper()
	row, err := e.q.GetMediaFile(t.Context(), e.file.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, err := probe.Parse(*row.Probe)
	if err != nil {
		t.Fatal(err)
	}
	return subcheck.NewFile(row, info, playback.FindSidecars(row.Path))
}

// filmProvider has subtitles for the film: 90 made for its very file, 91
// that is 3 s late, 92 of another film and 93 of another cut. It finds the
// ones in results, in that order, and counts what it gives away.
type filmProvider struct {
	results  []int64
	language string
	left     atomic.Int32 // of the day's downloads, for a server with an account
	broken   atomic.Bool  // it answers every download with an error
	asked    atomic.Int32 // for a download
	taken    atomic.Int32
	server   *httptest.Server
}

func newFilmProvider(t *testing.T, d *Deps, language string, results ...int64) *filmProvider {
	t.Helper()
	p := &filmProvider{language: language, results: results}
	p.left.Store(20)
	texts := map[int64][]int64{90: filmLines, 91: subchecktest.Off(filmLines, 1, -3_000), 92: subchecktest.Film(99), 93: subchecktest.Cut(filmLines)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/login", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"user":{"allowed_downloads":20},"token":"t"}`))
	})
	mux.HandleFunc("GET /api/v1/infos/user", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":{"allowed_downloads":20,"remaining_downloads":%d}}`, p.left.Load())
	})
	mux.HandleFunc("GET /api/v1/subtitles", func(w http.ResponseWriter, _ *http.Request) {
		var found []string
		for i, id := range p.results {
			found = append(found, fmt.Sprintf(`{"attributes":{"language":%q,"download_count":%d,"release":"Release.%d","moviehash_match":%t,"files":[{"file_id":%d}]}}`, p.language, 100-i, id, id == 90, id))
		}
		_, _ = fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(found, ","))
	})
	mux.HandleFunc("POST /api/v1/download", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			FileID int64 `json:"file_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		p.asked.Add(1)
		if p.broken.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		p.taken.Add(1)
		_, _ = fmt.Fprintf(w, `{"link":"%s/%d.srt","remaining":%d}`, p.server.URL, in.FileID, p.left.Add(-1))
	})
	mux.HandleFunc("GET /{name}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(strings.TrimSuffix(r.PathValue("name"), ".srt"), 10, 64)
		_, _ = w.Write([]byte(subchecktest.SRT(texts[id])))
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	client := opensubtitles.New("key", "WatchMyMedia vtest", p.server.URL+"/api/v1")
	client.SetCredentials("someone", "a password")
	d.OnlineSubtitles = subtitles.New(d.Queries, d.Settings, client, filepath.Join(d.DataDir, "subtitles-downloaded"), d.Log)
	return p
}

// readFilm has the film's own text track read out of it, as an earlier play
// of it did.
func (e *syncEnv) readFilm(t *testing.T) {
	t.Helper()
	if err := e.deps.Subtitles.Read(t.Context(), e.file.ID, e.file.Path, []playback.Track{{Index: 2, Format: "webvtt"}}); err != nil {
		t.Fatal(err)
	}
}

// Someone who downloads a subtitle while they watch gets it with its timing
// right already, and what they set by hand is saved for that version.
func TestDownloadedSubtitleIsChecked(t *testing.T) {
	t.Parallel()
	e := newSyncEnv(t, func(d *Deps) { newFilmProvider(t, d, "en", 90, 91, 92, 93) })
	e.readFilm(t)
	d, _ := e.play(t, e.client, "")
	var found subtitles.SubtitleSearch
	doJSON(t, e.client, http.MethodGet, e.at("/subtitles/search"), "", &found)
	if len(found.Results) != 4 {
		t.Fatalf("search: %+v", found)
	}
	take := func(id string) playback.SubtitleTrack {
		t.Helper()
		var tr playback.SubtitleTrack
		if r := doJSON(t, e.client, http.MethodPost, e.at("/subtitles/download"), `{"resultId":"`+id+`"}`, &tr); r.StatusCode != http.StatusOK {
			t.Fatalf("download %s -> %d %s", id, r.StatusCode, r.Body)
		}
		return tr
	}
	late := take("91")
	if !late.TimingFixed || !late.CanFixTiming || !strings.HasSuffix(late.URL, "/"+late.ID+".vtt?v=1") {
		t.Fatalf("a late one: %+v", late)
	}
	e.wantInStep(t, late.URL, true)
	if exact := take("90"); exact.TimingFixed || exact.CanFixTiming || !strings.HasSuffix(exact.URL, "?v=0") {
		t.Errorf("one made for the file: %+v", exact)
	}
	if other := take("92"); other.TimingFixed || !other.CanFixTiming || !strings.HasSuffix(other.URL, "?v=0") {
		t.Errorf("another film's: %+v", other)
	}
	e.timing(t, e.client, http.MethodPut, late.ID+"/timing", `{"timingMs":250}`)
	if _, tracks := e.play(t, e.client, fmt.Sprintf(`,"playId":%q`, d.PlayID)); tracks[late.ID].URL != late.URL || tracks[late.ID].TimingMs != 250 {
		t.Errorf("the play decided again: %+v", tracks[late.ID])
	}
	// The same result again, for a play that has it: the same version.
	e.use(t, late.ID, "original")
	if again := take("91"); again.ID != late.ID || again.TimingFixed {
		t.Errorf("picked again: %+v", again)
	}
}
