package workers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/settings"
)

// x264 are capabilities of a machine that converts with libx264 and burns
// in text subtitles, for tests
// that run no ffmpeg.
var x264 = playback.Capabilities{Encoder: "libx264", HWAccel: "software", LibASS: true}

// film is a library file of random bytes that probes as a minute of MPEG-4
// video with sound, which convertTo converts.
func film(t *testing.T) (string, *probe.MediaInfo) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library", "film.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 1<<20)
	for i := range b {
		b[i] = byte(i * 7)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, &probe.MediaInfo{Container: "matroska", DurationMs: 60_000, Size: int64(len(b)),
		Video: []probe.VideoStream{{Index: 0, Codec: "mpeg4", Width: 320, Height: 180, FrameRate: 24, PixelFormat: "yuv420p"}},
		Audio: []probe.AudioStream{{Index: 1, Codec: "aac", Channels: 2, SampleRate: 48000}}}
}

// call sends a request to the pool's server with token, and returns the
// reply's status and body.
func (p *pool) call(t *testing.T, method, path, token string, body io.Reader, header ...string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, p.http.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

// joinBy joins the pool's server over plain HTTP, as a worker does, and
// returns the reply's status and the connection's token. A worker that
// joins is allowed to convert on its processor (x264).
func (p *pool) joinBy(t *testing.T, key, name string) (int, string) {
	t.Helper()
	status, token := p.joinAs(t, joinRequest{Key: key, Name: name, Version: "test", Max: 2}, x264)
	if status == http.StatusOK {
		p.allow(t, name, x264)
	}
	return status, token
}

// joinAs joins as req says, with caps.
func (p *pool) joinAs(t *testing.T, req joinRequest, caps playback.Capabilities) (int, string) {
	t.Helper()
	var err error
	if req.Capabilities, err = playback.MarshalCapabilities(caps); err != nil {
		t.Fatal(err)
	}
	status, b := p.proveTo(t, Prefix+"/join", req)
	var reply joinReply
	_ = json.Unmarshal(b, &reply)
	return status, reply.Token
}

// proveTo sends req to path as a worker program does (proveVia), over
// plain HTTP.
func (p *pool) proveTo(t *testing.T, path string, req joinRequest) (int, []byte) {
	t.Helper()
	return p.proveVia(t, path, req, func(path string, body []byte) (int, []byte) {
		return p.call(t, http.MethodPost, path, "", bytes.NewReader(body))
	})
}

func TestJoin(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	if status, _ := p.joinBy(t, "not-the-key-at-all", "attic"); status != http.StatusUnauthorized {
		t.Errorf("a wrong key: %d", status)
	}
	if status, _ := p.joinBy(t, testKey, "  "); status != http.StatusBadRequest {
		t.Errorf("no name: %d", status)
	}
	if p.state(t, "attic") != StateNotAnswering {
		t.Fatal("a worker joined")
	}
	// A worker with a wrong key gives up at once.
	c := NewClient(ClientConfig{Server: p.http.URL, Key: "not-the-key-at-all", Name: "attic", Dir: t.TempDir(), Caps: x264, Log: testLog})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Run(ctx); !errors.Is(err, ErrRefused) {
		t.Errorf("the worker with a wrong key: %v", err)
	}

	status, first := p.joinBy(t, testKey, "attic")
	if status != http.StatusOK || first == "" {
		t.Fatalf("joining: %d", status)
	}
	if status, _ := p.call(t, http.MethodGet, Prefix+"/orders", "", nil); status != http.StatusUnauthorized {
		t.Errorf("orders without a token: %d", status)
	}
	// Joining again under the same name forgets the first connection.
	_, second := p.joinBy(t, testKey, "attic")
	if status, _ := p.call(t, http.MethodGet, Prefix+"/orders", first, nil); status != http.StatusUnauthorized {
		t.Errorf("orders on a connection joined again: %d", status)
	}
	if w := p.worker(t, "attic"); !w.Joined || w.State != StateReady || w.Limit != 2 || w.Capabilities.Encoder != "libx264" || w.KeyID != nil {
		t.Errorf("workers: %+v", w)
	}
	// A worker that stops asking for orders is taken as gone.
	p.srv.lostAfter = 50 * time.Millisecond
	_, third := p.joinBy(t, testKey, "cellar")
	eventually(t, "a silent worker stayed", func() bool { return p.state(t, "cellar") == StateNotAnswering })
	if status, _ := p.call(t, http.MethodGet, Prefix+"/orders", third, nil); status != http.StatusUnauthorized {
		t.Errorf("orders from a worker taken as gone: %d", status)
	}
	_ = second
}

// Only the local network reaches the routes.
func TestWorkerRoutesLocalOnly(t *testing.T) {
	t.Parallel()
	srv, err := NewServer(context.Background(), Options{}) // no guard in front: not known to be local
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, Prefix+"/join", strings.NewReader("{}")))
	if rec.Code != http.StatusForbidden {
		t.Errorf("a join from anywhere: %d", rec.Code)
	}
}

// A server made with no worker yet starts nothing.
func TestNewServerStartsNothing(t *testing.T) {
	_, q := dbtest.Open(t)
	keys, err := NewKeyring(context.Background(), q, "")
	if err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	srv, err := NewServer(context.Background(), Options{Keys: keys, Queries: q, Settings: settings.New(q)})
	if err != nil {
		t.Fatal(err)
	}
	// An earlier test's goroutine can end while this one counts, which
	// lowers the count, so only more than before is one started, once
	// those still ending have had time to.
	if n := goroutinesSettle(before, 5*time.Second); n > before {
		t.Errorf("%d goroutines, %d before", n, before)
	}
	// Without a key, even workers only places nothing and refuses nothing.
	if err := srv.SetPlacement(context.Background(), WorkersOnly); err != nil {
		t.Fatal(err)
	}
	asked := false
	play := playback.Play{Rank: func(playback.Capabilities) int { asked = true; return 0 }, Here: func() bool { asked = true; return true }}
	if p, err := srv.Place(context.Background(), play); p != nil || err != nil || asked {
		t.Errorf("a place with no key: %v, %v, asked %v", p, err, asked)
	}
	srv.Close()
}

// goroutinesSettle waits up to wait for there to be at most want
// goroutines, and is how many there are then.
func goroutinesSettle(want int, wait time.Duration) int {
	deadline := time.Now().Add(wait)
	for {
		n := runtime.NumGoroutine()
		if n <= want || time.Now().After(deadline) {
			return n
		}
		time.Sleep(time.Millisecond)
	}
}

// fakeOrders asks for orders as the worker with token until it has n runs
// to start.
func (p *pool) fakeOrders(t *testing.T, token string, n int) []startOrder {
	t.Helper()
	var got []startOrder
	for len(got) < n {
		status, b := p.call(t, http.MethodGet, Prefix+"/orders", token, nil)
		var o orders
		if status != http.StatusOK || json.Unmarshal(b, &o) != nil {
			t.Fatalf("orders: %d %s", status, b)
		}
		got = append(got, o.Start...)
	}
	return got
}

// A run's routes take its own token only, its own files only, and nothing
// once it is over.
func TestJobRoutes(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	_, token := p.joinBy(t, testKey, "attic")
	path, info := film(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan error, 2)
	for range 2 {
		spec, release := placedSpec(t, p.m, path, info, playback.Request{Profile: convertTo})
		go func() {
			defer release()
			s, err := p.m.Start(ctx, spec) // waits for a first piece, which never comes
			if err == nil {
				p.m.Stop(s.ID)
			}
			started <- err
		}()
	}
	runs := p.fakeOrders(t, token, 2)
	a, b := runs[0], runs[1]
	route := func(o startOrder, rest string) string { return Prefix + "/jobs/" + o.Job + "/" + rest }

	for _, c := range []struct {
		what, token string
	}{{"no token", ""}, {"the connection's token", token}, {"another run's token", b.Token}} {
		if status, _ := p.call(t, http.MethodGet, route(a, "source"), c.token, nil); status != http.StatusUnauthorized {
			t.Errorf("the source with %s: %d", c.what, status)
		}
		if status, _ := p.call(t, http.MethodPut, route(a, "files/r1-init.mp4"), c.token, strings.NewReader("x")); status != http.StatusUnauthorized {
			t.Errorf("a file with %s: %d", c.what, status)
		}
	}
	want, _ := os.ReadFile(path)
	status, got := p.call(t, http.MethodGet, route(a, "source"), a.Token, nil, "Range", "bytes=10-19")
	if status != http.StatusPartialContent || !bytes.Equal(got, want[10:20]) {
		t.Errorf("the source: %d, %v", status, got)
	}
	if status, _ := p.call(t, http.MethodGet, route(a, "sidecar"), a.Token, nil); status != http.StatusNotFound {
		t.Errorf("a sidecar the run doesn't burn in: %d", status)
	}

	job, err := playback.UnmarshalJob(a.Run)
	if err != nil {
		t.Fatal(err)
	}
	name := job.Name()
	for _, bad := range []string{"r999-init.mp4", name + "-0001.m4s", name + "-00001.m4s.tmp", name + "-00001.mp4", name + ".m3u8.tmp",
		"init.mp4", "video.m3u8", "..%2F" + name + "-init.mp4", name + "-init.mp4%2F..%2F..%2Fx"} {
		if status, _ := p.call(t, http.MethodPut, route(a, "files/"+bad), a.Token, strings.NewReader("x")); status != http.StatusForbidden && status != http.StatusNotFound {
			t.Errorf("a file called %s: %d", bad, status)
		}
	}
	big := io.LimitReader(zeros{}, maxInit+1)
	if status, _ := p.call(t, http.MethodPut, route(a, "files/"+name+"-init.mp4"), a.Token, big); status != http.StatusRequestEntityTooLarge {
		t.Errorf("an init segment too big: %d", status)
	}
	if status, _ := p.call(t, http.MethodPut, route(a, "files/"+name+"-00000.m4s"), a.Token, strings.NewReader("piece")); status != http.StatusNoContent {
		t.Errorf("a piece: %d", status)
	}
	dir := ""
	p.srv.mu.Lock()
	if j := p.srv.jobs[a.Job]; j != nil {
		dir = j.dir
	}
	p.srv.mu.Unlock()
	if b, err := os.ReadFile(filepath.Join(dir, name+"-00000.m4s")); err != nil || string(b) != "piece" {
		t.Errorf("the piece in the session's folder: %q, %v", b, err)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(matches) != 0 {
		t.Errorf("left behind: %v", matches)
	}

	// The run ends: its routes refuse it from then on.
	if status, _ := p.call(t, http.MethodPost, route(a, "done"), a.Token, strings.NewReader(`{"error":"stopped"}`)); status != http.StatusNoContent {
		t.Errorf("done: %d", status)
	}
	eventually(t, "the run's routes still take it", func() bool {
		status, _ := p.call(t, http.MethodGet, route(a, "source"), a.Token, nil)
		return status == http.StatusUnauthorized || status == http.StatusGone
	})
	if status, _ := p.call(t, http.MethodPut, route(a, "files/"+name+"-00001.m4s"), a.Token, strings.NewReader("late")); status == http.StatusNoContent {
		t.Error("a file of a run that is over was taken")
	}
	_, _ = p.call(t, http.MethodPost, route(b, "done"), b.Token, strings.NewReader(`{}`))
	cancel()
	for range 2 {
		if err := <-started; err == nil {
			t.Error("a play started with no piece")
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
