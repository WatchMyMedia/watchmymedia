package workers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
)

// nvenc are capabilities of a machine converting on an NVIDIA GPU, for
// tests that run no ffmpeg.
var nvenc = playback.Capabilities{Encoder: "h264_nvenc", HEVCEncoder: "hevc_nvenc", HWAccel: "nvenc", LibASS: true, MaxHeight: 2160}

// placed reports which worker the pool's server places a play on: "" for
// this server.
func (p *pool) placed(t *testing.T) string {
	t.Helper()
	place, err := p.srv.Place(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if place == nil {
		return ""
	}
	defer place.Release()
	return place.Machine().Name()
}

// A worker of another version, or one that would convert on its processor
// before an admin allows it, is listed and takes no plays; what an admin
// set for a worker stays with its name when another machine joins under
// it; a worker not seen for a week leaves the list.
func TestJoiningRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)

	if status, _ := p.joinAs(t, joinRequest{Key: testKey, Name: "old", Version: "0.9"}, nvenc); status != http.StatusOK {
		t.Fatalf("another version: %d", status)
	}
	if w := p.worker(t, "old"); w.State != StateNeedsUpdate || !w.Joined || w.Version != "0.9" {
		t.Errorf("another version: %+v", w)
	}
	if got := p.placed(t); got != "" {
		t.Errorf("a play went to %q", got)
	}

	if status, _ := p.joinAs(t, joinRequest{Key: testKey, Name: "attic", Version: "test", Max: 2}, x264); status != http.StatusOK {
		t.Fatalf("joining: %d", status)
	}
	if w := p.worker(t, "attic"); w.State != StateNoGPU || !w.Software || w.AllowSoftware {
		t.Errorf("a worker with no GPU: %+v", w)
	}
	if got := p.placed(t); got != "" {
		t.Errorf("a play went to %q", got)
	}
	if err := p.srv.AllowSoftware(ctx, "attic", true); err != nil {
		t.Fatal(err)
	}
	if got := p.placed(t); got != "attic" {
		t.Errorf("allowed, a play went to %q", got)
	}

	// Paused and with a limit of 3, it joins again as another machine would
	// under its name: both stay.
	limit := 3
	if err := p.srv.SetPaused(ctx, "attic", true); err != nil {
		t.Fatal(err)
	}
	if err := p.srv.SetLimit(ctx, "attic", &limit); err != nil {
		t.Fatal(err)
	}
	if got := p.placed(t); got != "" {
		t.Errorf("paused, a play went to %q", got)
	}
	if status, _ := p.joinAs(t, joinRequest{Key: testKey, Name: "attic", Version: "test", Max: 2}, x264); status != http.StatusOK {
		t.Fatalf("joining again: %d", status)
	}
	if w := p.worker(t, "attic"); w.State != StatePaused || !w.Paused || !w.AllowSoftware || w.Limit != 3 || w.MaxPlays == nil || *w.MaxPlays != 3 {
		t.Errorf("joined again: %+v", w)
	}
	if err := p.srv.SetPaused(ctx, "attic", false); err != nil {
		t.Fatal(err)
	}
	if err := p.srv.SetLimit(ctx, "attic", nil); err != nil {
		t.Fatal(err)
	}
	if w := p.worker(t, "attic"); w.State != StateReady || w.Limit != 2 || w.MaxPlays != nil {
		t.Errorf("back to its own limit: %+v", w)
	}
	if err := p.srv.SetPaused(ctx, "nobody", true); !errors.Is(err, ErrNoSuchWorker) {
		t.Errorf("pausing no one: %v", err)
	}

	// A GPU worker takes plays without being allowed to.
	if status, _ := p.joinAs(t, joinRequest{Key: testKey, Name: "rack", Version: "test", Max: 4}, nvenc); status != http.StatusOK {
		t.Fatalf("joining: %d", status)
	}
	if w := p.worker(t, "rack"); w.State != StateReady || w.Software {
		t.Errorf("a GPU worker: %+v", w)
	}

	// A week after it was last seen, a worker leaves the list; one joined
	// stays, and one gone can be removed by hand.
	week := db.FormatTime(time.Now().Add(-goneFor - time.Hour))
	if _, err := p.q.RecordWorkerJoin(ctx, db.RecordWorkerJoinParams{Name: "long-gone", Now: week, Version: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.q.RecordWorkerJoin(ctx, db.RecordWorkerJoinParams{Name: "yesterday", Now: db.FormatTime(time.Now().Add(-24 * time.Hour)), Version: "test"}); err != nil {
		t.Fatal(err)
	}
	if w := p.worker(t, "long-gone"); w.LastSeen != (time.Time{}) {
		t.Errorf("a worker gone a week is listed: %+v", w)
	}
	if w := p.worker(t, "yesterday"); w.State != StateNotAnswering || w.Joined || w.LastSeen.IsZero() {
		t.Errorf("a worker gone a day: %+v", w)
	}
	if err := p.srv.Forget(ctx, "attic"); !errors.Is(err, ErrWorkerJoined) {
		t.Errorf("forgetting a joined worker: %v", err)
	}
	if err := p.srv.Forget(ctx, "yesterday"); err != nil {
		t.Fatal(err)
	}
	if w := p.worker(t, "yesterday"); !w.LastSeen.IsZero() {
		t.Errorf("forgotten, still listed: %+v", w)
	}
}

// Ten wrong keys from one address in five minutes have its joins refused
// until they have passed, the right key too; a right key before then
// starts the count again.
func TestWrongKeys(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	clock := time.Now()
	p.srv.now = func() time.Time { return clock }
	wrong := func(n int) {
		t.Helper()
		for range n {
			if status, _ := p.joinBy(t, "wmw_wrong", "attic"); status != http.StatusUnauthorized {
				t.Fatalf("a wrong key: %d", status)
			}
		}
	}
	wrong(9)
	if status, _ := p.joinBy(t, testKey, "attic"); status != http.StatusOK {
		t.Fatalf("the right key: %d", status)
	}
	wrong(9)
	wrong(1)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, p.http.URL+Prefix+"/join", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if after, _ := strconv.Atoi(res.Header.Get("Retry-After")); res.StatusCode != http.StatusTooManyRequests || after < 290 || after > 300 {
		t.Errorf("the eleventh: %d, Retry-After %q", res.StatusCode, res.Header.Get("Retry-After"))
	}
	if status, _ := p.joinBy(t, testKey, "attic"); status != http.StatusTooManyRequests {
		t.Errorf("the right key while refused: %d", status)
	}
	clock = clock.Add(wrongKeyWindow)
	if status, _ := p.joinBy(t, testKey, "attic"); status != http.StatusOK {
		t.Errorf("the right key five minutes on: %d", status)
	}

	// The addresses counted are bounded.
	var w wrongKeys
	for i := range maxWrongAddrs + 10 {
		w.add(strconv.Itoa(i), clock)
	}
	if len(w.by) > maxWrongAddrs {
		t.Errorf("%d addresses counted", len(w.by))
	}
}

// Revoking a key cuts off the workers that joined with it at once: their
// connection is forgotten, and they can't join again with it.
func TestRevokeKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	key, info, err := p.srv.MakeKey(ctx, "cluster")
	if err != nil {
		t.Fatal(err)
	}
	status, token := p.joinBy(t, key, "attic")
	if status != http.StatusOK {
		t.Fatalf("joining with a key made: %d", status)
	}
	if _, other := p.joinBy(t, testKey, "cellar"); other == "" {
		t.Fatal("the configuration's key")
	}
	if w := p.worker(t, "attic"); w.KeyID == nil || *w.KeyID != info.ID {
		t.Errorf("joined with %v", w.KeyID)
	}
	keys, err := p.srv.Keys(ctx)
	if err != nil || len(keys) != 2 || !keys[0].Configured || keys[1].LastUsed == nil {
		t.Errorf("keys: %+v, %v", keys, err)
	}
	if err := p.srv.RevokeKey(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if w := p.worker(t, "attic"); w.State != StateNotAnswering {
		t.Errorf("a worker of a revoked key: %+v", w)
	}
	if p.state(t, "cellar") != StateReady {
		t.Error("another key's worker was cut off")
	}
	if status, _ := p.call(t, http.MethodGet, Prefix+"/orders", token, nil); status != http.StatusUnauthorized {
		t.Errorf("orders after revoking: %d", status)
	}
	if status, _ := p.joinBy(t, key, "attic"); status != http.StatusUnauthorized {
		t.Errorf("joining with a revoked key: %d", status)
	}
	if err := p.srv.RevokeKey(ctx, ConfigKeyID); !errors.Is(err, ErrNoSuchKey) {
		t.Errorf("revoking the configuration's key: %v", err)
	}
}

// A worker told to test again takes no plays until it has said what it
// found, which it then converts with.
func TestRetest(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	found := make(chan playback.Capabilities, 1)
	release := make(chan struct{})
	p.join(t, "ffmpeg", x264, func(c *ClientConfig) {
		c.Retest = func(context.Context) playback.Capabilities {
			<-release
			return <-found
		}
	})
	if err := p.srv.Retest("attic"); err != nil {
		t.Fatal(err)
	}
	if got := p.state(t, "attic"); got != StateTesting {
		t.Errorf("testing: %s", got)
	}
	if got := p.placed(t); got != "" {
		t.Errorf("a play went to %q while it tested", got)
	}
	found <- nvenc
	close(release)
	eventually(t, "the worker's tests did not arrive", func() bool { return p.state(t, "attic") == StateReady })
	if w := p.worker(t, "attic"); w.Capabilities.Encoder != "h264_nvenc" || w.Software {
		t.Errorf("tested again: %+v", w)
	}
	if err := p.srv.Retest("nobody"); !errors.Is(err, ErrNoSuchWorker) {
		t.Errorf("testing no one: %v", err)
	}
}

// A paused worker, and one stopping, take no new plays and finish what
// they have: once a paused one's runs are over it is safe to stop, and one
// stopping leaves, its Run returning nil.
func TestPauseAndDrain(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	t.Parallel()
	ctx := context.Background()
	caps := softwareCaps(ffmpeg)
	src := clip(t, ffmpeg, 60)
	info := probeClip(t, ffprobe, src)
	p := newServer(t, ffmpeg, caps)
	aheadOf(p.m, 4*time.Minute)
	c := NewClient(ClientConfig{Server: p.http.URL, Key: testKey, Name: "attic", Version: "test", Dir: t.TempDir(), FFmpeg: ffmpeg, Caps: caps, Max: 2, Log: testLog})
	ran := make(chan error, 1)
	go func() { ran <- c.Run(ctx) }()
	eventually(t, "the worker did not join", func() bool { return p.state(t, "attic") != StateNotAnswering })
	p.allow(t, "attic", caps)

	// The worker's ffmpeg is held part way: its run goes on.
	p.holdPuts.Store(true)
	spec, release := placedSpec(t, p.m, src, info, playback.Request{Profile: convertTo})
	started := make(chan *playback.Session, 1)
	go func() {
		defer release()
		s, _ := p.m.Start(ctx, spec)
		started <- s
	}()
	eventually(t, "the run did not start", func() bool { return p.worker(t, "attic").Runs == 1 })

	if err := p.srv.SetPaused(ctx, "attic", true); err != nil {
		t.Fatal(err)
	}
	if w := p.worker(t, "attic"); w.State != StatePaused || w.SafeToStop {
		t.Errorf("paused with a run: %+v", w)
	}
	if got := p.placed(t); got != "" {
		t.Errorf("a play went to %q while it was paused", got)
	}
	if err := p.srv.SetPaused(ctx, "attic", false); err != nil {
		t.Fatal(err)
	}

	c.Drain()
	eventually(t, "the worker did not say it was stopping", func() bool { return p.state(t, "attic") == StateDraining })
	if got := p.placed(t); got != "" {
		t.Errorf("a play went to %q while it was stopping", got)
	}
	select {
	case err := <-ran:
		t.Fatalf("the worker stopped with a run: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	// The run ends: the play stops.
	p.holdPuts.Store(false)
	p.m.StopAll()
	if s := <-started; s != nil {
		p.m.Stop(s.ID)
	}
	select {
	case err := <-ran:
		if err != nil {
			t.Errorf("drained: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the worker did not stop once its runs were over")
	}
	if got := p.state(t, "attic"); got != StateNotAnswering {
		t.Errorf("stopped: %s", got)
	}
}

// A paused worker with no runs left is safe to stop.
func TestSafeToStop(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	if _, token := p.joinBy(t, testKey, "attic"); token == "" {
		t.Fatal("joining")
	}
	if w := p.worker(t, "attic"); w.SafeToStop {
		t.Errorf("ready: %+v", w)
	}
	if err := p.srv.SetPaused(context.Background(), "attic", true); err != nil {
		t.Fatal(err)
	}
	if w := p.worker(t, "attic"); !w.SafeToStop {
		t.Errorf("paused with no runs: %+v", w)
	}
}
