package api

import (
	"cmp"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// choiceClip is a short film with sound in two languages and a subtitle, as
// an hour-long one. Without ffmpeg it can only be sent as it is.
func choiceClip(t *testing.T, ffmpeg string) (path, probed string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "Clip (2020).mkv")
	if ffmpeg == "" {
		if err := os.WriteFile(path, make([]byte, 4096), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		srt := filepath.Join(t.TempDir(), "clip.srt")
		if err := os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:09,000\nHello.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, err := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=10:duration=10",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=10", "-i", srt, "-map", "0", "-map", "1", "-map", "1", "-map", "2",
			"-c:v", "mpeg4", "-c:a", "aac", "-c:s", "srt", path).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v\n%s", err, b)
		}
	}
	b, err := probe.Encode(&probe.MediaInfo{Container: "matroska", DurationMs: time.Hour.Milliseconds(),
		Video:     []probe.VideoStream{{Index: 0, Codec: "mpeg4", Width: 1920, Height: 1080, FrameRate: 10, PixelFormat: "yuv420p"}},
		Audio:     []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, SampleRate: 44100, Language: "eng", Default: true}, {Index: 2, Codec: "aac", Channels: 2, SampleRate: 44100, Language: "spa"}},
		Subtitles: []probe.SubtitleStream{{Index: 3, Codec: "subrip", Language: "eng"}}})
	if err != nil {
		t.Fatal(err)
	}
	return path, string(b)
}

// A player that stalls asks for the stream again, and what it asks for then
// can differ from before without the viewer having touched anything: that
// wait counts like any other. The one for a change they have just made
// doesn't.
func TestOnlyTheViewersOwnChangeExcusesAWait(t *testing.T) {
	t.Parallel()
	ffmpeg, _ := exec.LookPath("ffmpeg")
	path, probed := choiceClip(t, ffmpeg)
	mgr := playback.NewManager(ffmpeg, filepath.Join(t.TempDir(), "transcode"), playback.Capabilities{Encoder: "libx264"}, time.Minute, 8, slog.New(slog.DiscardHandler))
	t.Cleanup(mgr.StopAll)
	e := newHistoryEnv(t, activity.Config{Group: true}, func(d *Deps) {
		d.Playback = mgr
		// A player's address is the one the proxy in front says.
		trusted, _ := netguard.Parse([]string{"127.0.0.1", "::1"})
		admin, _ := netguard.Parse([]string{"local"})
		d.Net = netguard.New(trusted, admin)
	})
	url := adaptiveLibraryFile(t, e.testEnv, path, probed)
	progress := url[:len(url)-len("playback")] + "progress"

	const (
		browser = `"profile":{"containers":["mkv"],"videoCodecs":["mpeg4","h264"],"audioCodecs":["aac"]}`
		// app changes between a file's audio tracks itself.
		app      = `"profile":{"containers":["mkv"],"videoCodecs":["mpeg4","h264"],"audioCodecs":["aac"],"selectsAudioTrack":true}`
		original = `,"quality":"original","subtitleMode":"auto"`
		home     = "192.168.1.5"
	)
	prefer := func(body string) func(string) string {
		return func(id string) string {
			t.Helper()
			if r := doJSON(t, e.member, http.MethodPut, e.URL+"/api/me/preferences", body, nil); r.StatusCode != http.StatusOK {
				t.Fatalf("preferences -> %d %s", r.StatusCode, r.Body)
			}
			return id
		}
	}
	// saved dates what the person has set by the clock of the test.
	saved := func(ago time.Duration) {
		t.Helper()
		if _, err := e.conn.ExecContext(t.Context(), `UPDATE user_preferences SET updated_at = ?`, db.FormatTime(e.time().Add(-ago))); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name string
		// What the player asked for at first, and what it asks for again.
		first string
		again []string
		// meanwhile happens in between, and says which play goes on.
		meanwhile func(id string) string
		from      string // where it asks again from; home when empty
		theirs    bool   // the viewer has just changed something
		converts  bool   // some of the streams come through ffmpeg
	}{
		{name: "asked for the same again", first: browser + original, again: []string{browser + original}},
		{name: "a quality they picked", first: browser + original, again: []string{browser + `,"quality":"auto","subtitleMode":"auto"`}, theirs: true},
		{name: "the phone's quality away from home", first: browser + original, again: []string{browser + `,"quality":"auto","subtitleMode":"auto"`}, from: "203.0.113.9"},
		// The page or the app turned them on without asking for anything.
		{name: "subtitles the player draws", first: browser + original, again: []string{browser + `,"quality":"original","subtitleMode":"off","subtitleId":"s3"`}},
		{name: "a play the server had lost", first: browser + `,"quality":"720","subtitleMode":"off","subtitleId":"s3"`, again: []string{browser + `,"quality":"original","subtitleMode":"off","subtitleId":"s3"`}, meanwhile: func(id string) string {
			var p Progress
			for _, state := range []string{"stopped", "playing"} {
				body := fmt.Sprintf(`{"positionMs":30000,"playId":%q,"state":%q}`, id, state)
				if r := doJSON(t, e.member, http.MethodPut, progress, body, &p); r.StatusCode != http.StatusOK {
					t.Fatalf("progress -> %d %s", r.StatusCode, r.Body)
				}
			}
			if p.PlayID == "" || p.PlayID == id {
				t.Fatalf("a report for a lost play went on as %q", p.PlayID)
			}
			return p.PlayID
		}, converts: true},
		{name: "sound the app changed itself", first: app + original, again: []string{app + original + `,"audioIndex":2`}},
		{name: "sound the TV changed itself", first: browser + `,"quality":"original","subtitleMode":"off"`, again: []string{browser + `,"quality":"original","subtitleMode":"off","audioIndex":2`}, converts: true},
		{name: "a track they picked", first: browser + original, again: []string{browser + original + `,"audioIndex":2`}, theirs: true, converts: true},
		{name: "a language set on another device", first: browser + original, again: []string{browser + original}, meanwhile: prefer(`{"audio":{"languages":["es"]}}`), converts: true},
		{name: "a sound setting from before", first: browser + original, again: []string{browser + original}, meanwhile: func(id string) string {
			prefer(`{"audio":{"dialogueBoost":"high"}}`)(id)
			saved(time.Minute)
			return id
		}, converts: true},
		{name: "a sound setting they just changed", first: browser + original, again: []string{browser + original}, meanwhile: func(id string) string {
			prefer(`{"audio":{"dialogueBoost":"high"}}`)(id)
			saved(time.Second)
			return id
		}, theirs: true, converts: true},
		{name: "a subtitle they had drawn into the picture", first: browser + original, again: []string{browser + `,"quality":"original","subtitleMode":"off","subtitleId":"s3","burnIn":true`}, theirs: true, converts: true},
		{name: "that subtitle turned off", first: browser + `,"quality":"original","subtitleMode":"off","subtitleId":"s3","burnIn":true`, again: []string{browser + `,"quality":"original","subtitleMode":"off"`}, theirs: true, converts: true},
		// An app that has a styled one drawn for it asks twice: which it is,
		// and then for it.
		{name: "a subtitle the preferences picked, drawn into the picture", first: browser + original + `,"subtitleId":"s3","burnIn":true`,
			again: []string{browser + original, browser + original + `,"subtitleId":"s3","burnIn":true`}, meanwhile: prefer(`{"subtitles":{"mode":"on","languages":["en"]}}`), converts: true},
		// Last, as the limit stays.
		{name: "the quality under a new limit", first: browser + `,"quality":"2160","subtitleMode":"auto"`, again: []string{browser + `,"quality":"1080","subtitleMode":"auto"`}, meanwhile: func(id string) string {
			path := fmt.Sprintf("%s/api/users/%d/limits", e.URL, e.memberID)
			if r := doJSON(t, e.client, http.MethodPut, path, `{"allFolders":true,"titles":[],"maxQuality":"1080p"}`, nil); r.StatusCode != http.StatusOK {
				t.Fatalf("limits -> %d %s", r.StatusCode, r.Body)
			}
			return id
		}},
	} {
		if c.converts && ffmpeg == "" {
			continue
		}
		prefer(`{"audio":{"languages":[],"dialogueBoost":"off"},"subtitles":{"mode":"off","languages":[]}}`)("")
		saved(time.Hour)
		id := ""
		ask := func(body, from string) {
			t.Helper()
			var d playback.Decision
			body = `{` + body + `,"startMs":0`
			if id != "" {
				body += fmt.Sprintf(`,"playId":%q`, id)
			}
			if r := doJSON(t, e.member, http.MethodPost, url, body+`}`, &d, "X-Forwarded-For", from); r.StatusCode != http.StatusOK || d.Protocol != "file" && !c.converts {
				t.Fatalf("%s: playback -> %d %s", c.name, r.StatusCode, r.Body)
			}
			id = d.PlayID
		}
		report := func(after, pos time.Duration, state string) {
			t.Helper()
			e.after(after)
			body := fmt.Sprintf(`{"positionMs":%d,"playId":%q,"state":%q}`, pos.Milliseconds(), id, state)
			if r := doJSON(t, e.member, http.MethodPut, progress, body, nil); r.StatusCode != http.StatusOK {
				t.Fatalf("%s: progress -> %d %s", c.name, r.StatusCode, r.Body)
			}
		}
		const second = time.Second
		ask(c.first, home)
		report(second, 0, "playing")
		for pos := 10 * second; pos <= 30*second; pos += 10 * second {
			report(10*second, pos, "playing")
		}
		if c.meanwhile != nil {
			id = c.meanwhile(id)
		}
		for _, body := range c.again {
			ask(body, cmp.Or(c.from, home))
		}
		report(0, 30*second, "buffering")
		report(21*second, 30*second, "playing")
		report(10*second, 40*second, "stopped")

		var page activity.Page
		e.get(e.member, "/history?grouped=false&limit=1", &page)
		want, kind := `{"waits":1,"waitedMs":21000,"trouble":true}`, activity.PlayWaited
		if c.theirs {
			want, kind = `{"waits":0,"waitedMs":0}`, activity.PlaySwitched
		}
		if got := asJSON(t, page.Items[0].Waited); got != want {
			t.Errorf("%s: waited %s, want %s", c.name, got, want)
		}
		var v viewingEvents
		e.get(e.member, fmt.Sprintf("/history/%d", page.Items[0].GroupID), &v)
		along := slices.DeleteFunc(v.Events, func(ev activity.PlayEvent) bool {
			return ev.PlayID != page.Items[0].ID || ev.Kind == activity.PlayStarted || ev.Kind == activity.PlayStopped
		})
		if len(along) != 1 || along[0].Kind != kind || along[0].WaitedMs != 21000 || along[0].PositionMs != 30_000 {
			t.Errorf("%s: along it %s, want one %s", c.name, asJSON(t, along), kind)
		}
		e.after(time.Hour)
	}
}
