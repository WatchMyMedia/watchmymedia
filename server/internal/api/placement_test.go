package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// attic is another machine converting for the server, which converts with
// VideoToolbox where the server converts with libx264. It fails every run
// it is given, at once, so a play placed on it does not start.
type attic struct {
	asked, released atomic.Int32
	jobs            chan playback.Job
	// refuse has it take no play, answering err: nil for this server.
	refuse bool
	err    error
}

func (a *attic) Place(_ context.Context, play playback.Play) (*playback.Placement, error) {
	a.asked.Add(1)
	caps := playback.Capabilities{Encoder: "h264_videotoolbox", HWAccel: "videotoolbox"}
	if a.refuse || play.Rank(caps) < 0 {
		a.released.Add(1)
		return nil, a.err
	}
	return playback.NewPlacement(a, caps, func() { a.released.Add(1) }), nil
}

func (a *attic) Name() string { return "attic" }

func (a *attic) Run(_ context.Context, job playback.Job) (playback.Process, error) {
	a.jobs <- job
	return nil, errors.New("the attic is closed")
}

// A play that converts its video into a VOD playlist is placed on another
// machine, decided for what that machine converts with; one that plays the
// file, or converts into an event playlist, is not; and the place is given
// back when the play doesn't start.
func TestPlaybackPlacesConversions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mkv")
	if err := os.WriteFile(path, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := probe.Encode(&probe.MediaInfo{Container: "matroska", DurationMs: 60_000, Size: 4096,
		Video: []probe.VideoStream{{Index: 0, Codec: "mpeg4", Width: 640, Height: 360, FrameRate: 24, PixelFormat: "yuv420p"}},
		Audio: []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, SampleRate: 48000}}})
	if err != nil {
		t.Fatal(err)
	}
	a := &attic{jobs: make(chan playback.Job, 4)}
	pm := playback.NewManager("ffmpeg", t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 2, slog.New(slog.DiscardHandler))
	t.Cleanup(pm.StopAll)
	pm.SetPlacer(a)
	srv := newTestServerWith(t, func(d *Deps) { d.Playback = pm })
	url := adaptiveLibraryFile(t, srv, path, string(encoded))
	const converts = `"profile":{"containers":["mp4"],"videoCodecs":["h264"],"audioCodecs":["aac"]}`

	r := doJSON(t, srv.client, "POST", url, `{"playlist":"vod",`+converts+`}`, nil)
	if r.StatusCode < 500 {
		t.Fatalf("a play whose run failed: %d %s", r.StatusCode, r.Body)
	}
	// The session that took the place gives it back once its runs have
	// stopped, which can be after the reply: a failed start stops its
	// session without waiting for a run, here or on a worker, to end, and
	// a worker's place stays held until its run has.
	for deadline := time.Now().Add(10 * time.Second); a.released.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if a.asked.Load() != 1 || a.released.Load() != 1 {
		t.Fatalf("asked for %d places, %d given back", a.asked.Load(), a.released.Load())
	}
	select {
	case job := <-a.jobs:
		b, err := playback.MarshalJob(job)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"encoder":"h264_videotoolbox"`) {
			t.Errorf("the run on the attic was not decided for it: %s", b)
		}
	default:
		t.Fatal("no run went to the attic")
	}

	for _, body := range []string{
		`{"playlist":"event",` + converts + `}`,
		`{"profile":{"containers":["mkv"],"videoCodecs":["mpeg4"],"audioCodecs":["aac"]}}`,
	} {
		doJSON(t, srv.client, "POST", url, body, nil)
		if a.asked.Load() != 1 {
			t.Errorf("%s: asked for a place", body)
		}
	}
	if len(a.jobs) != 0 {
		t.Error("another run went to the attic")
	}
}

// With only other machines converting, a play none of them can take is
// refused as busy, as on a full server.
func TestPlaybackRefusedWithNoWorkerFree(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mkv")
	if err := os.WriteFile(path, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := probe.Encode(&probe.MediaInfo{Container: "matroska", DurationMs: 60_000, Size: 4096,
		Video: []probe.VideoStream{{Index: 0, Codec: "mpeg4", Width: 640, Height: 360, FrameRate: 24, PixelFormat: "yuv420p"}},
		Audio: []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, SampleRate: 48000}}})
	if err != nil {
		t.Fatal(err)
	}
	a := &attic{jobs: make(chan playback.Job, 4), refuse: true, err: fmt.Errorf("%w: no worker can take the play", playback.ErrTooManySessions)}
	pm := playback.NewManager("ffmpeg", t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 2, slog.New(slog.DiscardHandler))
	t.Cleanup(pm.StopAll)
	pm.SetPlacer(a)
	srv := newTestServerWith(t, func(d *Deps) { d.Playback = pm })
	url := adaptiveLibraryFile(t, srv, path, string(encoded))
	r := doJSON(t, srv.client, "POST", url, `{"playlist":"vod","profile":{"containers":["mp4"],"videoCodecs":["h264"],"audioCodecs":["aac"]}}`, nil)
	if r.StatusCode != http.StatusServiceUnavailable || r.Header.Get("Retry-After") == "" {
		t.Fatalf("refused: %d %q %s", r.StatusCode, r.Header.Get("Retry-After"), r.Body)
	}
	if len(pm.Sessions()) != 0 {
		t.Error("a session started")
	}
}

// A server with no workers key has no worker routes: they are not found,
// rather than asking for a sign-in.
func TestNoWorkerRoutesWithoutAKey(t *testing.T) {
	srv := newTestServerWith(t, nil)
	for _, path := range []string{"/api/worker/join", "/api/worker/orders"} {
		r := doJSON(t, nil, "POST", srv.URL+path, `{}`, nil)
		if r.StatusCode != http.StatusNotFound && r.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", path, r.StatusCode)
		}
	}
}
