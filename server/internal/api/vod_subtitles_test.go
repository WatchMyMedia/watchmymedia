package api

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
)

// A file with 21 subtitle tracks: the Samsung TV app's master lists 16 of
// them, any other client's all 21.
func TestVODSubtitleRenditionsByClient(t *testing.T) {
	t.Parallel()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := playback.NewManager(ffmpeg, filepath.Join(t.TempDir(), "transcode"), playback.Capabilities{}, time.Minute, 8, log)
	t.Cleanup(mgr.StopAll)
	srv := newTestServerWith(t, func(d *Deps) {
		d.Playback = mgr
		d.Keyframes = playback.NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), t.TempDir(), log)
		t.Cleanup(d.Keyframes.Close)
		d.Subtitles = playback.NewSubtitles(ffmpeg, t.TempDir())
	})
	ctx := t.Context()
	dir := t.TempDir()
	srt := filepath.Join(dir, "subs.srt")
	_ = os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:02,500\nA line\n"), 0o600)
	path := filepath.Join(dir, "Many subtitles (2020).mkv")
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=24:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-i", srt, "-map", "0:v", "-map", "1:a"}
	var subs []string
	for i := range 21 {
		args = append(args, "-map", "2:s")
		subs = append(subs, fmt.Sprintf(`{"index":%d,"codec":"subrip","language":"l%02d"}`, i+2, i))
	}
	args = append(args, "-c:v", "mpeg4", "-force_key_frames", "0,3", "-c:a", "aac", "-c:s", "srt", path)
	if b, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	st, _ := os.Stat(path)
	probeJSON := `{"container":"matroska","durationMs":6000,"bitRate":300000,"video":[{"index":0,"codec":"mpeg4","width":64,"height":64,"frameRate":24}],` +
		`"audio":[{"index":1,"codec":"aac","channels":1,"default":true}],"subtitles":[` + strings.Join(subs, ",") + `]}`
	f, err := srv.q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: srv.fileLibrary(t, path), Path: path, Size: st.Size(), Mtime: db.FormatTime(st.ModTime()), AddedAt: db.FormatTime(time.Now()),
		Parsed: "{}", Probe: &probeJSON, LastSeenAt: db.FormatTime(time.Now()), SeenInScan: 1})
	if err != nil {
		t.Fatal(err)
	}
	tv := deviceLogin(t, srv.URL, "admin", "password1", "tv-1", "Living room TV")
	var mt MediaToken
	doJSON(t, nil, http.MethodPost, srv.URL+"/api/auth/media-token", "", &mt, "Authorization", "Bearer "+tv.Token)
	for name, want := range map[string]int{"samsung-tv": tvSubtitleRenditions, "tvos": 21} {
		var d playback.Decision
		body := `{"profile":{"name":"` + name + `","containers":["mp4"],"videoCodecs":["mpeg4"],"audioCodecs":["aac"],"subtitleFormats":["webvtt"]},"playlist":"vod"}`
		if res := doJSON(t, nil, http.MethodPost, srv.URL+fmt.Sprintf("/api/files/%d/playback", f.ID), body, &d, "Authorization", "Bearer "+tv.Token); res.StatusCode != 200 {
			t.Fatalf("%s: playback -> %d", name, res.StatusCode)
		}
		if d.Playlist != "vod" || len(d.Subtitles) != 21 {
			t.Fatalf("%s: playlist %q with %d subtitles", name, d.Playlist, len(d.Subtitles))
		}
		res, err := http.Get(srv.URL + d.URL + "?access_token=" + mt.Token)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if got := strings.Count(string(b), "TYPE=SUBTITLES"); res.StatusCode != 200 || got != want {
			t.Errorf("%s: master -> %d with %d subtitle renditions, want %d:\n%s", name, res.StatusCode, got, want, b)
		}
	}
}

func TestRenditionSubtitles(t *testing.T) {
	t.Parallel()
	ids := func(ts []playback.SubtitleTrack) []string {
		out := make([]string, len(ts))
		for i, t := range ts {
			out[i] = t.ID
		}
		return out
	}

	t.Run("a file with few subtitles offers every text one", func(t *testing.T) {
		d := playback.Decision{Subtitles: []playback.SubtitleTrack{
			{ID: "s2", Language: "eng", Format: "webvtt"},
			{ID: "s3", Language: "eng", Format: "image"},
			{ID: "s4", Language: "fre", Format: "webvtt"},
			{ID: "s5", Language: "ger", Format: "webvtt"},
		}, BurnIn: &playback.SubtitleTrack{ID: "s5"}}
		if got := ids(renditionSubtitles(d, "eng", tvSubtitleRenditions)); !reflect.DeepEqual(got, []string{"s2", "s4"}) {
			t.Fatalf("got %v", got)
		}
	})

	t.Run("a file with 45 keeps the ones a viewer is likeliest to want, in the file's order", func(t *testing.T) {
		// Like the episode that froze a Samsung TV: four English tracks,
		// then one for each of 41 other languages; a sidecar and a download.
		d := playback.Decision{SubtitleID: "s4"}
		d.Subtitles = append(d.Subtitles,
			playback.SubtitleTrack{ID: "s3", Language: "eng", Format: "webvtt", Forced: true},
			playback.SubtitleTrack{ID: "s4", Language: "eng", Format: "webvtt"},
			playback.SubtitleTrack{ID: "s5", Language: "eng", Format: "webvtt"},
			playback.SubtitleTrack{ID: "s6", Language: "eng", Format: "webvtt", HearingImpaired: true},
		)
		for i := 7; i <= 47; i++ {
			d.Subtitles = append(d.Subtitles, playback.SubtitleTrack{ID: fmt.Sprintf("s%d", i), Language: fmt.Sprintf("l%02d", i), Format: "webvtt"})
		}
		d.Subtitles[21].Default = true // s24
		d.Subtitles = append(d.Subtitles,
			playback.SubtitleTrack{ID: "x0", Language: "spa", Format: "webvtt", External: true, Source: "sidecar"},
			playback.SubtitleTrack{ID: "d9", Language: "ita", Format: "webvtt", External: true, Source: "opensubtitles"},
		)
		got := ids(renditionSubtitles(d, "eng", tvSubtitleRenditions))
		want := []string{"s3", "s4", "s5", "s6", "s7", "s8", "s9", "s10", "s11", "s12", "s13", "s14", "s15", "s24", "x0", "d9"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v\nwant %v", got, want)
		}
	})

	t.Run("the audio's language counts without a subtitle on", func(t *testing.T) {
		var d playback.Decision
		for i := range 30 {
			lang := "fre"
			if i >= 25 {
				lang = "jpn"
			}
			d.Subtitles = append(d.Subtitles, playback.SubtitleTrack{ID: fmt.Sprintf("s%d", i), Language: lang, Format: "webvtt"})
		}
		got := renditionSubtitles(d, "jpn", tvSubtitleRenditions)
		if len(got) != tvSubtitleRenditions {
			t.Fatalf("got %d renditions", len(got))
		}
		for _, id := range []string{"s25", "s26", "s27", "s28", "s29"} {
			if !slices.Contains(ids(got), id) {
				t.Fatalf("%s, in the audio's language, left out: %v", id, ids(got))
			}
		}
	})
}

func TestSubtitleRenditionLimit(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{
		"samsung-tv": tvSubtitleRenditions, "samsung-tv-fallback": tvSubtitleRenditions,
		"lg-tv": tvSubtitleRenditions, "lg-tv-fallback": tvSubtitleRenditions,
		"web": 0, "cast": 0, "": 0,
	} {
		if got := subtitleRenditionLimit(playback.Profile{Name: name}); got != want {
			t.Errorf("%q: got %d, want %d", name, got, want)
		}
	}
	var d playback.Decision
	for i := range 45 {
		d.Subtitles = append(d.Subtitles, playback.SubtitleTrack{ID: fmt.Sprintf("s%d", i), Language: "eng", Format: "webvtt"})
	}
	if got := renditionSubtitles(d, "eng", 0); len(got) != 45 {
		t.Fatalf("no limit kept %d of 45", len(got))
	}
}
