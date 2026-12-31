package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/playback"
)

// Automatic download with no exact match for the file: the best of the
// others, when the server can check that it fits.

// guessEnv is a film whose own text track is English, watched by someone who
// wants French subtitles downloaded for them. The provider's are all French.
func guessEnv(t *testing.T, results ...int64) (*syncEnv, *filmProvider) {
	t.Helper()
	var p *filmProvider
	e := newSyncEnv(t, func(d *Deps) {
		d.Activity = activity.New(d.Conn, d.Bus, d.Log, activity.Options{})
		p = newFilmProvider(t, d, "fr", results...)
	})
	if code := doJSON(t, e.client, http.MethodPut, e.URL+"/api/me/preferences", `{"subtitles":{"mode":"on","languages":["fr"],"automaticDownload":true}}`, nil).StatusCode; code != http.StatusOK {
		t.Fatalf("preferences -> %d", code)
	}
	return e, p
}

// automatic plays the film and asks for a subtitle, as an app does once the
// picture is there. It returns the track, "" for none, and the play's start.
func (e *syncEnv) automatic(t *testing.T) (AutomaticSubtitleResult, playback.Decision) {
	t.Helper()
	d, _ := e.play(t, e.client, `,"subtitleMode":"auto"`)
	if d.SubtitleID != "" {
		return AutomaticSubtitleResult{}, d
	}
	var got AutomaticSubtitleResult
	if r := doJSON(t, e.client, http.MethodPost, e.at("/subtitles/automatic"), fmt.Sprintf(`{"playId":%q}`, d.PlayID), &got); r.StatusCode != http.StatusOK {
		t.Fatalf("automatic -> %d %s", r.StatusCode, r.Body)
	}
	return got, d
}

func TestAutomaticSubtitleThatFits(t *testing.T) {
	t.Parallel()
	e, p := guessEnv(t, 92, 91, 93)
	e.readFilm(t)
	got, _ := e.automatic(t)
	if got.Track == nil || got.Track.Release != "Release.91" || !got.Track.TimingFixed || !strings.HasSuffix(got.Track.URL, "?v=1") || got.Error != "" {
		t.Fatalf("automatic: %+v", got)
	}
	e.wantInStep(t, got.Track.URL, true)
	if n := p.taken.Load(); n != 2 {
		t.Errorf("%d downloads, want 2: another film's, then this one", n)
	}
	// The next play starts with it, not with the one that came first and
	// isn't this film's, which is still there to pick.
	d, tracks := e.play(t, e.client, `,"subtitleMode":"auto"`)
	if d.SubtitleID != got.Track.ID || len(tracks) != 6 {
		t.Errorf("the next play starts with %q, of %d tracks", d.SubtitleID, len(tracks))
	}
	// Corrected, it fits only while corrections are served.
	e.turn(t, false)
	if d, _ := e.play(t, e.client, `,"subtitleMode":"auto"`); d.SubtitleID != "" {
		t.Errorf("a play while it is off starts with %q, 3 s late", d.SubtitleID)
	}
}

// Two that don't fit are the end of it, for this file and language, however
// often it is played. Neither is shown by itself.
func TestAutomaticSubtitleStopsAtTwo(t *testing.T) {
	t.Parallel()
	e, p := guessEnv(t, 92, 93, 91)
	e.readFilm(t)
	for range 3 {
		if got, d := e.automatic(t); got.Track != nil || got.Error != "" || d.SubtitleID != "" {
			t.Fatalf("automatic: %+v, a play that starts with %q", got, d.SubtitleID)
		}
	}
	if n := p.taken.Load(); n != 2 {
		t.Errorf("%d downloads, want 2", n)
	}
	if n := len(e.deps.OnlineSubtitles.List(t.Context(), e.file.ID)); n != 3 {
		t.Errorf("%d downloads are listed, want these two beside the one there was", n)
	}
	// Deleting them doesn't buy others, nor the same ones again.
	for _, r := range e.deps.OnlineSubtitles.List(t.Context(), e.file.ID) {
		if err := e.deps.OnlineSubtitles.Delete(t.Context(), e.file.ID, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := e.automatic(t); got.Track != nil || p.taken.Load() != 2 {
		t.Errorf("after deleting them: %+v, %d downloads", got, p.taken.Load())
	}
}

// One that didn't belong is passed over at a later play, though nothing of it
// is left on the server.
func TestAutomaticSubtitleRemembersWhatDidNotFit(t *testing.T) {
	t.Parallel()
	e, p := guessEnv(t, 92, 91)
	e.readFilm(t)
	p.left.Store(6) // enough for one
	if got, _ := e.automatic(t); got.Track != nil || p.taken.Load() != 1 {
		t.Fatalf("another film's: %+v after %d downloads", got, p.taken.Load())
	}
	rows := e.deps.OnlineSubtitles.List(t.Context(), e.file.ID)
	if err := e.deps.OnlineSubtitles.Delete(t.Context(), e.file.ID, rows[len(rows)-1].ID); err != nil {
		t.Fatal(err)
	}
	p.left.Store(20)
	if got, _ := e.automatic(t); got.Track == nil || got.Track.Release != "Release.91" || p.taken.Load() != 2 {
		t.Errorf("the next day: %+v after %d downloads", got, p.taken.Load())
	}
}

// A provider that is down is asked once for a play, and what it didn't give
// isn't held against the file: the next play gets it.
func TestAutomaticSubtitleAfterAnOutage(t *testing.T) {
	t.Parallel()
	e, p := guessEnv(t, 91, 92, 93)
	e.readFilm(t)
	p.broken.Store(true)
	for n := range int32(3) { // more often than there are guesses
		if got, _ := e.automatic(t); got.Track != nil || got.Error == "" {
			t.Fatalf("while it is down: %+v", got)
		}
		if asked := p.asked.Load(); asked != n+1 {
			t.Fatalf("asked %d times in %d plays", asked, n+1)
		}
	}
	p.broken.Store(false)
	if got, _ := e.automatic(t); got.Track == nil || got.Track.Release != "Release.91" || p.taken.Load() != 1 {
		t.Errorf("once it is back: %+v after %d downloads", got, p.taken.Load())
	}
}

// What an exact match does is as it was, and nothing is spent on a guess
// that can't be checked, isn't wanted, or would leave people too few.
func TestAutomaticSubtitleGuessesOnlyWhenItCan(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		results []int64
		set     func(*testing.T, *syncEnv, *filmProvider)
		release string // the one shown, "" for none
		taken   int32
	}{
		{"an exact match is there", []int64{91, 90}, func(*testing.T, *syncEnv, *filmProvider) {}, "Release.90", 1},
		{"an exact match, with the last download", []int64{91, 90}, func(_ *testing.T, _ *syncEnv, p *filmProvider) { p.left.Store(1) }, "Release.90", 1},
		{"timing isn't fixed", []int64{91}, func(t *testing.T, e *syncEnv, _ *filmProvider) { e.turn(t, false) }, "", 0},
		{"five are left", []int64{91}, func(_ *testing.T, _ *syncEnv, p *filmProvider) { p.left.Store(5) }, "", 0},
		{"six are left", []int64{91}, func(_ *testing.T, _ *syncEnv, p *filmProvider) { p.left.Store(6) }, "Release.91", 1},
		{"the film has nothing to check it with", []int64{91}, func(t *testing.T, e *syncEnv, _ *filmProvider) {
			if _, err := e.conn.ExecContext(t.Context(), `UPDATE media_files SET probe = json_set(probe, '$.subtitles', json('[]'))`); err != nil {
				t.Fatal(err)
			}
		}, "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e, p := guessEnv(t, c.results...)
			c.set(t, e, p)
			if c.name != "the film has nothing to check it with" {
				e.readFilm(t)
			}
			got, _ := e.automatic(t)
			release := ""
			if got.Track != nil {
				release = got.Track.Release
			}
			if release != c.release || p.taken.Load() != c.taken {
				t.Errorf("shown %q after %d downloads, want %q after %d (%+v)", release, p.taken.Load(), c.release, c.taken, got)
			}
		})
	}
}

// The film's own subtitles are read once it plays, and a guess waits for
// them: nothing is downloaded before there is something to check it with.
func TestAutomaticSubtitleWaitsForTheFilm(t *testing.T) {
	t.Parallel()
	e, p := guessEnv(t, 91)
	release := e.src.Hold(t)
	done := make(chan AutomaticSubtitleResult, 1)
	d, _ := e.play(t, e.client, `,"subtitleMode":"auto"`)
	go func() {
		var got AutomaticSubtitleResult
		doJSON(t, e.client, http.MethodPost, e.at("/subtitles/automatic"), fmt.Sprintf(`{"playId":%q}`, d.PlayID), &got)
		done <- got
	}()
	select {
	case got := <-done:
		t.Fatalf("answered while the film is read: %+v", got)
	case <-e.src.Reading(t):
	}
	if n := p.taken.Load(); n != 0 {
		t.Errorf("%d downloads before there was anything to check them with", n)
	}
	release()
	if got := <-done; got.Track == nil || !got.Track.TimingFixed {
		t.Errorf("once it was read: %+v", got)
	}
	if n := e.src.Reads(); n != 1 {
		t.Errorf("the film was read %d times, want once", n)
	}
}
