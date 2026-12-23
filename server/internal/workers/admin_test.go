package workers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/settings"
)

// nvenc are capabilities of a machine converting on an NVIDIA GPU, for
// tests that run no ffmpeg.
var nvenc = playback.Capabilities{Encoder: "h264_nvenc", HEVCEncoder: "hevc_nvenc", HWAccel: "nvenc", LibASS: true, MaxHeight: 2160}

// placed reports which worker the pool's server places a play on: "" for
// this server.
func (p *pool) placed(t *testing.T) string {
	t.Helper()
	place, err := p.srv.Place(context.Background(), playback.Play{})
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
	// Plays at once is 0 (Automatic) to 16, as every app offers it.
	for _, n := range []int{16, 0} {
		if err := p.srv.SetLimit(ctx, "attic", &n); err != nil {
			t.Errorf("a limit of %d: %v", n, err)
		}
	}
	for _, n := range []int{17, 64, -1} {
		if err := p.srv.SetLimit(ctx, "attic", &n); !errors.Is(err, ErrSetting) {
			t.Errorf("a limit of %d taken: %v", n, err)
		}
	}
	// A limit above 16 that an earlier server kept reads as 16.
	if _, err := p.conn.ExecContext(ctx, `UPDATE workers SET max_plays = 64 WHERE name = 'attic'`); err != nil {
		t.Fatal(err)
	}
	if status, _ := p.joinAs(t, joinRequest{Key: testKey, Name: "attic", Version: "test", Max: 2}, x264); status != http.StatusOK {
		t.Fatalf("joining again: %d", status)
	}
	if w := p.worker(t, "attic"); w.MaxPlays == nil || *w.MaxPlays != MaxPlaysSetting || w.Limit != MaxPlaysSetting {
		t.Errorf("a limit of 64 kept from before: %+v", w)
	}
	if err := p.srv.SetLimit(ctx, "attic", nil); err != nil {
		t.Fatal(err)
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
	var w perAddress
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
	// The worker has it, not only the server's order for it: one that stops
	// before its order reaches it leaves at once.
	eventually(t, "the run did not start", func() bool { return p.worker(t, "attic").Runs == 1 && c.active() == 1 })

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

// A worker that leaves is listed as last heard when it left, not when its
// record last noted it, which is only every few minutes while joined.
func TestLastHeard(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	var mu sync.Mutex
	clock := time.Now().Truncate(time.Millisecond)
	p.srv.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	_, token := p.joinBy(t, testKey, "attic")
	if token == "" {
		t.Fatal("joining")
	}
	mu.Lock()
	clock = clock.Add(3 * time.Minute)
	left := clock
	mu.Unlock()
	if code, _ := p.call(t, http.MethodPost, Prefix+"/leave", token, nil); code != http.StatusNoContent {
		t.Fatalf("leaving: %d", code)
	}
	eventually(t, "last heard is not when it left", func() bool {
		w := p.worker(t, "attic")
		return !w.Joined && w.LastSeen.Equal(left)
	})
}

// placeWith reports where the pool's server places a play ranked by rank,
// with this server's conversions free as here says: "" for this server.
func (p *pool) placeWith(t *testing.T, rank func(playback.Capabilities) int, here bool) (string, error) {
	t.Helper()
	place, err := p.srv.Place(context.Background(), playback.Play{Rank: rank, Here: func() bool { return here }})
	if place == nil {
		return "", err
	}
	defer place.Release()
	return place.Machine().Name(), err
}

// The admin's placement picks between this server and the workers, and is
// kept; among workers, the kind that gives the device more of what it
// asked for comes first, each kind ranked once, then the one with the most
// of its limit free.
func TestPlacementSetting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	if p.srv.Placement() != WorkersFirst {
		t.Errorf("by default: %s", p.srv.Placement())
	}
	if err := p.srv.SetPlacement(ctx, "anywhere"); !errors.Is(err, ErrPlacement) {
		t.Errorf("another placement: %v", err)
	}
	flat := func(playback.Capabilities) int { return 0 }

	// No worker yet.
	for _, how := range []Placement{WorkersFirst, ServerFirst} {
		if err := p.srv.SetPlacement(ctx, how); err != nil {
			t.Fatal(err)
		}
		if got, err := p.placeWith(t, flat, false); got != "" || err != nil {
			t.Errorf("%s with no worker: %q, %v", how, got, err)
		}
	}
	if err := p.srv.SetPlacement(ctx, WorkersOnly); err != nil {
		t.Fatal(err)
	}
	if _, err := p.placeWith(t, flat, true); !errors.Is(err, playback.ErrTooManySessions) {
		t.Errorf("workers only with no worker: %v", err)
	}

	// Two workers that convert on the processor, one with room for two
	// plays and one for four, and one on a GPU.
	p.joinBy(t, testKey, "attic")
	if _, token := p.joinAs(t, joinRequest{Key: testKey, Name: "cellar", Version: "test", Max: 4}, x264); token == "" {
		t.Fatal("joining")
	}
	p.allow(t, "cellar", x264)
	if _, token := p.joinAs(t, joinRequest{Key: testKey, Name: "rack", Version: "test", Max: 1}, nvenc); token == "" {
		t.Fatal("joining")
	}
	if got, err := p.placeWith(t, flat, true); got == "" || err != nil {
		t.Errorf("workers only: %q, %v", got, err)
	}
	if err := p.srv.SetPlacement(ctx, ServerFirst); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.placeWith(t, flat, true); got != "" {
		t.Errorf("this server first, with room here: %q", got)
	}
	if got, _ := p.placeWith(t, flat, false); got == "" {
		t.Error("this server first, full here: stayed here")
	}
	if err := p.srv.SetPlacement(ctx, WorkersFirst); err != nil {
		t.Fatal(err)
	}

	// The GPU gives 4K where the processor gives 1080p: it comes first
	// while it has room, though it has less of its limit free.
	ranked := 0
	tall := func(c playback.Capabilities) int { ranked++; return c.MaxHeight }
	place, err := p.srv.Place(ctx, playback.Play{Rank: tall})
	if err != nil || place == nil || place.Machine().Name() != "rack" || ranked != 2 {
		t.Fatalf("placed %v, %v, ranked %d kinds", place, err, ranked)
	}
	// Full, the processors take the next: the one with more of its limit
	// free, then, with as much, more places free, then the first by name.
	if got, _ := p.placeWith(t, tall, true); got != "cellar" {
		t.Errorf("with the GPU full: %q", got)
	}
	held := []*playback.Placement{place}
	h, _ := p.srv.Place(ctx, playback.Play{Rank: tall})
	held = append(held, h)
	// cellar has 3 of 4 places free, attic 2 of 2: attic.
	if got, _ := p.placeWith(t, tall, true); got != "attic" {
		t.Errorf("with cellar a quarter full: %q", got)
	}
	// A kind the play can't run on is passed over.
	noGPU := func(c playback.Capabilities) int {
		if software(c) {
			return -1
		}
		return 0
	}
	if got, _ := p.placeWith(t, noGPU, true); got != "" {
		t.Errorf("with the only kind it runs on full: %q", got)
	}
	for _, h := range held {
		h.Release()
	}
	if got, _ := p.placeWith(t, noGPU, true); got != "rack" {
		t.Errorf("the only kind it runs on: %q", got)
	}

	// Another start of the server reads the placement kept.
	if err := p.srv.SetPlacement(ctx, ServerFirst); err != nil {
		t.Fatal(err)
	}
	again, err := NewServer(ctx, Options{Keys: p.srv.keys, Queries: p.q, Settings: settings.New(p.q)})
	if err != nil || again.Placement() != ServerFirst {
		t.Errorf("read again: %v, %v", again, err)
	}
}

// What the admin's pages read of the workers comes from memory: each
// joined worker's address, its automatic limit beside the admin's, its
// share in use, and how each play's worker reads the play's file.
func TestAdminReadsFromMemory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	if m, r := p.srv.Machines(), p.srv.Reads(); m != nil || r != nil {
		t.Errorf("no worker: machines %v, reads %v", m, r)
	}
	_, token := p.joinAs(t, joinRequest{Key: testKey, Name: "rack", Version: "test", Max: 3}, nvenc)
	if token == "" {
		t.Fatal("joining")
	}
	one := 1
	if err := p.srv.SetLimit(ctx, "rack", &one); err != nil {
		t.Fatal(err)
	}
	if w := p.worker(t, "rack"); w.Address != "127.0.0.1" || w.Automatic != 3 || w.Limit != 1 {
		t.Errorf("listed: address %q, automatic %d, limit %d", w.Address, w.Automatic, w.Limit)
	}
	if w, err := p.srv.Worker(ctx, "rack"); err != nil || w.Name != "rack" {
		t.Errorf("one worker: %+v, %v", w, err)
	}
	if _, err := p.srv.Worker(ctx, "nobody"); !errors.Is(err, ErrNoSuchWorker) {
		t.Errorf("no such worker: %v", err)
	}
	want := []MachineLoad{{Name: "rack", State: StateReady, Encoder: "h264_nvenc", HWAccel: "nvenc", Limit: 1}}
	if got := p.srv.Machines(); !slices.Equal(got, want) {
		t.Errorf("machines %+v, want %+v", got, want)
	}

	// Three plays on it: one in a folder it reads itself, one in a folder
	// it reads through this server, and one whose answer it hasn't sent.
	p.srv.mu.Lock()
	wk := p.srv.workers[token]
	wk.reads["/media/movies"] = FolderRead{Folder: "/media/movies", Direct: true}
	wk.reads["/media/tv"] = FolderRead{Folder: "/media/tv", Why: "it has no such file"}
	wk.folders["s1"], wk.folders["s2"], wk.folders["s3"] = "/media/movies", "/media/tv", "/media/films"
	p.srv.mu.Unlock()
	if got := p.srv.Reads(); len(got) != 2 || !got["s1"] || got["s2"] {
		t.Errorf("reads %v", got)
	}
}

// A server that never had a key reads nothing for the admin's pages: no
// worker can have joined it.
func TestNoKeyEverReadsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conn, q := dbtest.Open(t)
	keys, err := NewKeyring(ctx, q, "")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(ctx, Options{Keys: keys, Queries: q, Settings: settings.New(q)})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if list, err := srv.Workers(ctx); err != nil || len(list) != 0 {
		t.Errorf("workers: %v, %v", list, err)
	}
	if list, err := srv.Keys(ctx); err != nil || len(list) != 0 {
		t.Errorf("keys: %v, %v", list, err)
	}
	if keys.Ever() {
		t.Error("a key ever")
	}
}

// A placement set in the configuration wins, and the admin's choice is
// refused rather than kept and ignored.
func TestPlacementInConfiguration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, q := dbtest.Open(t)
	keys, err := NewKeyring(ctx, q, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewServer(ctx, Options{Keys: keys, Queries: q, Settings: settings.New(q), Placement: "anywhere"}); !errors.Is(err, ErrPlacement) {
		t.Errorf("an unknown placement: %v", err)
	}
	if err := settings.New(q).Set(ctx, settings.KeyWorkersPlacement, string(WorkersFirst)); err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(ctx, Options{Keys: keys, Queries: q, Settings: settings.New(q), Placement: ServerFirst})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if srv.Placement() != ServerFirst || !srv.PlacementConfigured() {
		t.Errorf("placement %s, configured %v", srv.Placement(), srv.PlacementConfigured())
	}
	if err := srv.SetPlacement(ctx, WorkersOnly); !errors.Is(err, ErrPlacementConfigured) || srv.Placement() != ServerFirst {
		t.Errorf("changed: %v, %s", err, srv.Placement())
	}
}

// Close returns only once what the server does as it stops has ended: a
// joined worker's record says when it left, and a request's sign-ins have
// been told how it ended, before Close returns, so nothing touches the
// database after. Before, the record was written in a goroutine nothing
// waited for: on Windows the database was still open as the test's
// folder was removed, and the test failed.
func TestCloseWaitsForWhatTouchesTheDatabase(t *testing.T) {
	t.Parallel()
	// closing calls Close and fails if it returns before free is called.
	closing := func(t *testing.T, p *pool, what string, free func()) {
		t.Helper()
		closed := make(chan struct{})
		go func() {
			p.srv.Close()
			close(closed)
		}()
		select {
		case <-closed:
			t.Fatalf("Close returned while %s", what)
		case <-time.After(300 * time.Millisecond):
		}
		free()
		<-closed
	}
	t.Run("a worker's record", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		p := newServer(t, "ffmpeg", x264)
		var mu sync.Mutex
		clock := time.Now().UTC().Truncate(time.Second)
		p.srv.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
		p.joinAs(t, joinRequest{Key: testKey, Name: "rack", Version: "test"}, nvenc)
		mu.Lock()
		clock = clock.Add(time.Minute)
		mu.Unlock()
		// Another writer holds the database, so the record waits.
		tx, err := p.conn.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		closing(t, p, "the worker's record was waiting to be written", func() {
			if err := tx.Rollback(); err != nil {
				t.Error(err)
			}
		})
		rec, err := p.q.GetWorker(ctx, "rack")
		if err != nil || rec.LastSeen != db.FormatTime(clock) {
			t.Errorf("the worker's record after Close: last seen %q, want %q (%v)", rec.LastSeen, db.FormatTime(clock), err)
		}
	})
	t.Run("a sign-in told", func(t *testing.T) {
		t.Parallel()
		p := newServer(t, "ffmpeg", x264)
		_, made, _ := p.ask(t, mac)
		// A sign-in being told how its request ended, which writes to the
		// database, is held until the test lets it go.
		telling, told := make(chan struct{}), make(chan struct{})
		if err := p.srv.ForApproval(made.ID, func(Ended) {
			close(telling)
			<-told
		}); err != nil {
			t.Fatal(err)
		}
		if err := p.srv.TurnAway(made.ID); err != nil {
			t.Fatal(err)
		}
		<-telling
		closing(t, p, "a sign-in was being told", func() { close(told) })
	})
}

// Once closed, the server starts nothing that would touch the database: a
// worker dropped after Close (one that joined after it, dropped by Close
// again) leaves its record as it was, and a request that ends after it
// tells its sign-ins nothing (the next start signs them out). The second
// Close waits for anything that did start, so either shows.
func TestNothingStartsAfterClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	var mu sync.Mutex
	clock := time.Now().UTC().Truncate(time.Second)
	p.srv.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	_, made, _ := p.ask(t, mac)
	told := make(chan Ended, 1)
	if err := p.srv.ForApproval(made.ID, func(how Ended) { told <- how }); err != nil {
		t.Fatal(err)
	}
	p.srv.Close()
	joined := db.FormatTime(clock)
	p.joinAs(t, joinRequest{Key: testKey, Name: "rack", Version: "test"}, nvenc)
	mu.Lock()
	clock = clock.Add(time.Minute)
	mu.Unlock()
	if err := p.srv.TurnAway(made.ID); err != nil {
		t.Fatal(err)
	}
	p.srv.Close()
	if rec, err := p.q.GetWorker(ctx, "rack"); err != nil || rec.LastSeen != joined {
		t.Errorf("the record of a worker dropped after Close: last seen %q, want %q as it joined (%v)", rec.LastSeen, joined, err)
	}
	select {
	case how := <-told:
		t.Errorf("a sign-in was told %+v after Close", how)
	default:
	}
}
