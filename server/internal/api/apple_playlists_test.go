package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// The iPhone, iPad and Apple TV apps get masters that name the audio's
// language and say there are no closed captions, and a master around an
// event playlist, so that their player offers the subtitles it makes from
// the speech; every other client gets the playlists it had.
func TestApplePlaylists(t *testing.T) {
	t.Parallel()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := playback.NewManager(ffmpeg, filepath.Join(t.TempDir(), "transcode"), playback.Capabilities{}, time.Minute, 16, log)
	t.Cleanup(mgr.StopAll)
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	srv := newTestServerWith(t, func(d *Deps) {
		d.Playback = mgr
		d.Keyframes = playback.NewKeyframes(ffprobe, t.TempDir(), log)
		t.Cleanup(d.Keyframes.Close)
	})
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "Clip (2020).mkv")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=24:duration=20",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=20", "-c:v", "mpeg4", "-g", "1000", "-force_key_frames", "0,3,7,9,13,17",
		"-c:a", "aac", "-metadata:s:a:0", "language=fre", path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	st, _ := os.Stat(path)
	probeJSON := `{"container":"matroska","durationMs":20000,"bitRate":300000,"video":[{"index":0,"codec":"mpeg4","width":64,"height":64,"frameRate":24}],"audio":[{"index":1,"codec":"aac","channels":1,"language":"fre","default":true}],"subtitles":[]}`
	f, err := srv.q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: srv.fileLibrary(t, path), Path: path, Size: st.Size(), Mtime: db.FormatTime(st.ModTime()), AddedAt: db.FormatTime(time.Now()),
		Parsed: "{}", Probe: &probeJSON, LastSeenAt: db.FormatTime(time.Now()), SeenInScan: 1})
	if err != nil {
		t.Fatal(err)
	}
	var mt MediaToken
	doJSON(t, srv.client, http.MethodPost, srv.URL+"/api/auth/media-token", "", &mt)
	q := "?access_token=" + mt.Token
	get := func(t *testing.T, u string) (int, string) {
		t.Helper()
		res := doJSON(t, nil, http.MethodGet, srv.URL+u+q, "", nil)
		return res.StatusCode, string(res.Body)
	}
	play := func(t *testing.T, name, playlist string) playback.Decision {
		t.Helper()
		body := fmt.Sprintf(`{"profile":{"name":%q,"containers":["mp4"],"videoCodecs":["mpeg4"],"audioCodecs":["aac"]}%s}`, name, playlist)
		var d playback.Decision
		if res := doJSON(t, srv.client, http.MethodPost, srv.URL+fmt.Sprintf("/api/files/%d/playback", f.ID), body, &d); res.StatusCode != http.StatusOK {
			t.Fatalf("playback -> %d %s", res.StatusCode, res.Body)
		}
		return d
	}
	const declared = `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="fr",DEFAULT=YES,AUTOSELECT=YES` + "\n"

	for _, name := range []string{"tvos", "ios"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := play(t, name, `,"playlist":"vod"`)
			if d.Playlist != "vod" || !strings.HasSuffix(d.URL, "/"+playback.VODMaster) {
				t.Fatalf("decision = %q %s", d.Playlist, d.URL)
			}
			code, master := get(t, d.URL)
			if code != http.StatusOK || !strings.Contains(master, declared) || !strings.Contains(master, `,AUDIO="audio",CLOSED-CAPTIONS=NONE`+"\n"+playback.VODMedia+q) {
				t.Fatalf("VOD master -> %d:\n%s", code, master)
			}

			ev := play(t, name, "")
			if ev.Playlist != "event" || !strings.HasSuffix(ev.URL, "/"+playback.EventMasterName) {
				t.Fatalf("event decision = %q %s", ev.Playlist, ev.URL)
			}
			code, master = get(t, ev.URL)
			want := "#EXTM3U\n#EXT-X-VERSION:7\n" + declared + `#EXT-X-STREAM-INF:BANDWIDTH=`
			if code != http.StatusOK || !strings.HasPrefix(master, want) || !strings.Contains(master, `,RESOLUTION=64x64,AUDIO="audio",CLOSED-CAPTIONS=NONE`+"\n"+playback.PlaylistName+q+"\n") {
				t.Fatalf("event master -> %d:\n%s", code, master)
			}
			code, media := get(t, strings.TrimSuffix(ev.URL, playback.EventMasterName)+playback.PlaylistName)
			if code != http.StatusOK || !strings.Contains(media, "seg00000.m4s"+q) {
				t.Fatalf("event playlist -> %d:\n%s", code, media)
			}
		})
	}
	for _, name := range []string{"", "web", "web-native", "android", "samsung-tv-9", "cast"} {
		t.Run("not "+name, func(t *testing.T) {
			t.Parallel()
			d := play(t, name, `,"playlist":"vod"`)
			code, master := get(t, d.URL)
			if code != http.StatusOK || strings.Contains(master, "CLOSED-CAPTIONS") || strings.Contains(master, "TYPE=AUDIO") || strings.Contains(master, "AUDIO=") {
				t.Fatalf("VOD master -> %d:\n%s", code, master)
			}
			ev := play(t, name, "")
			if ev.Playlist != "event" || !strings.HasSuffix(ev.URL, "/"+playback.PlaylistName) {
				t.Fatalf("event decision = %q %s", ev.Playlist, ev.URL)
			}
			if code, _ := get(t, strings.TrimSuffix(ev.URL, playback.PlaylistName)+playback.EventMasterName); code != http.StatusNotFound {
				t.Errorf("event master for %q -> %d", name, code)
			}
		})
	}
}

// A probe of Apple's player saw its transcription of an event play stop
// after about 11 s while the picture went on, and the probe reported no
// position. That isn't the session stopping for a player that reports
// none: it prepares the next window when the player fetches near the end
// of the last, so a player that only fetches plays to the end. The
// playlist begins with a discontinuity (ffmpeg's appending runs write one
// before the first segment too), which alone didn't stop a VOD play's
// transcription in the probe; the test logs whether it is there. What
// stopped it is left for a check on a device.
func TestEventPlayGoesOnForAPlayerThatOnlyFetches(t *testing.T) {
	t.Parallel()
	e := newResumeEnv(t)
	var d playback.Decision
	body := `{"profile":{"name":"tvos","containers":["mp4"],"videoCodecs":["h264"],"audioCodecs":["aac"],"maxAudioChannels":2}}`
	if res := doJSON(t, e.client, http.MethodPost, fmt.Sprintf("%s/api/files/%d/playback", e.URL, e.fileID), body, &d); res.StatusCode != http.StatusOK || d.Playlist != "event" {
		t.Fatalf("playback -> %d %q %s", res.StatusCode, d.Playlist, res.Body)
	}
	base := e.URL + strings.TrimSuffix(d.URL, playback.EventMasterName)
	fetched := map[string]bool{}
	var media, first string
	deadline := time.Now().Add(90 * time.Second)
	for !strings.Contains(media, "#EXT-X-ENDLIST") {
		if time.Now().After(deadline) {
			t.Fatalf("the play stopped at %d segments:\n%s", len(fetched), media)
		}
		res := doJSON(t, e.client, http.MethodGet, base+playback.PlaylistName, "", nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("playlist -> %d", res.StatusCode)
		}
		media = string(res.Body)
		if first == "" {
			first = media
		}
		for line := range strings.SplitSeq(media, "\n") {
			if strings.HasPrefix(line, "seg") && !fetched[line] {
				if r := doJSON(t, e.client, http.MethodGet, base+line, "", nil); r.StatusCode != http.StatusOK {
					t.Fatalf("%s -> %d", line, r.StatusCode)
				}
				fetched[line] = true
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if len(fetched) < 6 {
		t.Errorf("reached the end after %d segments of a 60 s file", len(fetched))
	}
	if i := strings.Index(first, "#EXTINF"); strings.Contains(first[:max(i, 0)], "#EXT-X-DISCONTINUITY\n") {
		t.Logf("the event playlist begins with a discontinuity, as the probe's did")
	}
}

func TestAppleMasterChoices(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"eng": "en", "fre": "fr", "en": "en", "": "und", "und": "und", "  ": "und", "lat": "lat", "QAA": "qaa", "e1": "und", "english": "und"} {
		if got := audioTag(in); got != want {
			t.Errorf("audioTag(%q) = %q, want %q", in, got, want)
		}
	}
	for ua, want := range map[string]bool{
		"WatchMyMedia/1.9.2 (ios; iOS 27.2)":                   true,
		"WatchMyMedia/1.9.2 (tvos; tvOS 27.2)":                 true,
		"WatchMyMedia/1.9.2 (android; Android 16)":             false,
		"AppleCoreMedia/1.0.0.24A335 (Macintosh; U; macOS 27)": false,
		"Mozilla/5.0 (CrKey armv7l 1.56.500000) WatchMyMedia":  false,
		"": false,
	} {
		if got := appleUserAgent(ua); got != want {
			t.Errorf("appleUserAgent(%q) = %v", ua, got)
		}
	}

	ts := &probe.MediaInfo{Container: "mpegts", Audio: []probe.AudioStream{{Index: 1, Language: "spa"}}}
	copied := playback.Decision{Video: playback.VideoPlan{Copy: true}, Audio: playback.AudioPlan{Index: 1, Codec: "aac"}}
	converted := playback.Decision{Video: playback.VideoPlan{Codec: "h264"}, Audio: playback.AudioPlan{Index: 1, Codec: "aac"}}
	apple := playback.Request{Profile: playback.Profile{Name: "tvos"}}
	if m := eventMaster(playback.Request{Profile: playback.Profile{Name: "android"}}, ts, copied, playback.Spec{}); m != nil {
		t.Errorf("an Android event play got a master: %+v", m)
	}
	// A recording's copied video may carry the broadcast's captions.
	if m := eventMaster(apple, ts, copied, playback.Spec{}); m == nil || m.NoClosedCaptions || !m.Audio || m.AudioLanguage != "es" {
		t.Errorf("copied broadcast video: %+v", m)
	}
	if m := eventMaster(apple, ts, converted, playback.Spec{}); m == nil || !m.NoClosedCaptions {
		t.Errorf("converted broadcast video: %+v", m)
	}
	silent := copied
	silent.Audio = playback.AudioPlan{}
	if m := eventMaster(apple, &probe.MediaInfo{Container: "matroska"}, silent, playback.Spec{}); m == nil || m.Audio || !m.NoClosedCaptions {
		t.Errorf("a silent file: %+v", m)
	}
}

// The Apple apps are given the master around each Live TV playlist, as
// their user agent says who they are; adaptive outputs, whose playlist is
// a master already, are left alone, as is every other client.
func TestLiveForClient(t *testing.T) {
	t.Parallel()
	apple := context.WithValue(t.Context(), appleAppKey{}, true)
	v := livetv.SessionView{URL: "/api/live-tv/sessions/a1/hls/live.m3u8",
		Directive: &livetv.LiveDirective{URL: "/api/live-tv/sessions/b2/hls/live.m3u8"}}
	got := liveForClient(apple, v)
	if got.URL != "/api/live-tv/sessions/a1/hls/master.m3u8" || got.Directive.URL != "/api/live-tv/sessions/b2/hls/master.m3u8" {
		t.Errorf("Apple app's session = %s, %s", got.URL, got.Directive.URL)
	}
	if v.Directive.URL != "/api/live-tv/sessions/b2/hls/live.m3u8" {
		t.Errorf("the manager's directive was changed: %s", v.Directive.URL)
	}
	if got := liveForClient(t.Context(), v); got.URL != v.URL || got.Directive.URL != v.Directive.URL {
		t.Errorf("another client's session = %s, %s", got.URL, got.Directive.URL)
	}
	adaptive := livetv.SessionView{URL: v.URL, Adaptive: &playback.AdaptiveStream{},
		Directive: &livetv.LiveDirective{URL: v.Directive.URL, Adaptive: &playback.AdaptiveStream{}}}
	if got := liveForClient(apple, adaptive); got.URL != v.URL || got.Directive.URL != v.Directive.URL {
		t.Errorf("an adaptive output = %s, %s", got.URL, got.Directive.URL)
	}
}
