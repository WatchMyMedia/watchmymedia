package workers

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/ffexec/ffexectest"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/settings"
)

const testKey = "correct-horse-battery-staple"

var testLog = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

// eventually waits up to 30 s for ok.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// tools are ffmpeg and the ffprobe beside it, or the test is skipped.
func tools(t *testing.T) (ffmpeg, ffprobe string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err = exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	return ffmpeg, ffprobe
}

var (
	capsMu   sync.Mutex
	capsByFF = map[string]func() playback.Capabilities{}
)

// softwareCaps are ffmpeg's capabilities converting on the processor,
// detected once for all the tests.
func softwareCaps(ffmpeg string) playback.Capabilities {
	capsMu.Lock()
	get, ok := capsByFF[ffmpeg]
	if !ok {
		get = sync.OnceValue(func() playback.Capabilities {
			return playback.Detect(context.Background(), ffmpeg, "software", testLog)
		})
		capsByFF[ffmpeg] = get
	}
	capsMu.Unlock()
	return get()
}

// clip renders seconds of 320x180 video with a keyframe every 2 s, sound,
// and a subtitle track with a line every few seconds, into an MKV.
func clip(t *testing.T, ffmpeg string, seconds int) string {
	t.Helper()
	dir := t.TempDir()
	var srt strings.Builder
	for i := range seconds / 4 {
		fmt.Fprintf(&srt, "%d\n00:%02d:%02d,000 --> 00:%02d:%02d,500\nLine %d\n\n", i+1, i*4/60, i*4%60, i*4/60, i*4%60+2, i+1)
	}
	subs := filepath.Join(dir, "subs.srt")
	if err := os.WriteFile(subs, []byte(srt.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "clip.mkv")
	cmd := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=320x180:rate=24:duration=%d", seconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:sample_rate=48000:duration=%d", seconds),
		"-i", subs, "-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "mpeg4", "-q:v", "5", "-g", "48", "-c:a", "aac", "-c:s", "srt", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg clip: %v\n%s", err, b)
	}
	return out
}

// wrapFFmpeg is ffmpeg run by a shell script that runs first first.
func wrapFFmpeg(t *testing.T, ffmpeg, first string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the wrapped ffmpeg is a shell script")
	}
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := ffexectest.WriteScript(path, fmt.Sprintf("#!/bin/sh\n%s\nexec '%s' \"$@\"\n", first, ffmpeg)); err != nil {
		t.Fatal(err)
	}
	return path
}

// records keeps what a server logs at Info and above, and passes it on.
type records struct {
	next slog.Handler
	mu   sync.Mutex
	all  []slog.Record
}

func (r *records) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelInfo }

func (r *records) Handle(ctx context.Context, rec slog.Record) error {
	r.mu.Lock()
	r.all = append(r.all, rec.Clone())
	r.mu.Unlock()
	if r.next.Enabled(ctx, rec.Level) {
		return r.next.Handle(ctx, rec)
	}
	return nil
}

func (r *records) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *records) WithGroup(string) slog.Handler      { return r }

// find is the attributes of the first record logged with msg whose
// attributes include those in want.
func (r *records) find(msg string, want map[string]string) map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.all {
		if rec.Message != msg {
			continue
		}
		attrs := map[string]string{}
		rec.Attrs(func(a slog.Attr) bool { attrs[a.Key] = a.Value.String(); return true })
		ok := true
		for k, v := range want {
			ok = ok && attrs[k] == v
		}
		if ok {
			return attrs
		}
	}
	return nil
}

// pool is a server whose plays are placed on its workers, which join over
// HTTP from this process.
type pool struct {
	m    *playback.Manager
	dir  string // the sessions' folders are in it
	srv  *Server
	q    *db.Queries
	conn *sql.DB
	http *httptest.Server
	logs *records // what srv logged
	// holdPuts, while set, keeps the worker's files from arriving: the run
	// goes on as far as the server can tell. held counts the files held,
	// dones the runs the worker said had ended, sources the requests for a
	// run's library file, and proofs the worker's proofs that it has one.
	holdPuts                     atomic.Bool
	held, dones, sources, proofs atomic.Int32
}

// newServer starts a server that places its plays on the workers that
// join it, and converts with caps itself.
func newServer(t *testing.T, ffmpeg string, caps playback.Capabilities) *pool {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "transcode")
	p := &pool{m: playback.NewManager(ffmpeg, dir, caps, time.Minute, 2, testLog), dir: dir}
	t.Cleanup(p.m.StopAll)
	conn, q := dbtest.Open(t)
	p.q, p.conn = q, conn
	keys, err := NewKeyring(context.Background(), p.q, testKey)
	if err != nil {
		t.Fatal(err)
	}
	keys.InTransactions(conn)
	// The server says who it is in hellos as in GET /api/server (front).
	for k, v := range map[string]string{settings.KeyServerID: serverID, settings.KeyServerName: "Robin's Server"} {
		if err := q.AddSetting(context.Background(), db.AddSettingParams{Key: k, Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	subs := playback.NewSubtitles(ffmpeg, filepath.Join(t.TempDir(), "subtitles"))
	subs.ReadsAtNormalPriority()
	t.Cleanup(subs.Close)
	p.logs = &records{next: testLog.Handler()}
	if p.srv, err = NewServer(context.Background(), Options{Keys: keys, Queries: p.q, Settings: settings.New(p.q), Version: "test", Log: slog.New(p.logs), Subtitles: subs}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.srv.Close)
	p.m.SetPlacer(p.srv)
	held := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && p.holdPuts.Load() {
			// Taken and dropped: the server notices the worker hang up
			// only once it has read the request.
			p.held.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/done"):
			p.dones.Add(1)
		case strings.HasSuffix(r.URL.Path, "/source"):
			p.sources.Add(1)
		case strings.HasSuffix(r.URL.Path, "/direct"):
			p.proofs.Add(1)
		}
		p.srv.ServeHTTP(w, r)
	})
	p.http = httptest.NewServer(netguard.Default().Middleware(held))
	t.Cleanup(p.http.Close)
	return p
}

// join runs a worker called "attic" with caps and ffmpeg, as edit changes
// it, until the test ends, and returns once it has joined.
func (p *pool) join(t *testing.T, ffmpeg string, caps playback.Capabilities, edit func(*ClientConfig)) *Client {
	t.Helper()
	c, _ := p.run(t, ffmpeg, caps, edit)
	return c
}

// run is join, and stops the worker at once when kill is called.
func (p *pool) run(t *testing.T, ffmpeg string, caps playback.Capabilities, edit func(*ClientConfig)) (c *Client, kill func()) {
	t.Helper()
	// A worker in a test has the server's files at their paths: it reads
	// them through the server unless the test lets it read them itself.
	cfg := ClientConfig{Server: p.http.URL, Key: testKey, Name: "attic", Version: "test", Dir: t.TempDir(), FFmpeg: ffmpeg, Caps: caps, Max: 2,
		ThroughServer: true, Log: testLog}
	if edit != nil {
		edit(&cfg)
	}
	c = NewClient(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		// A worker whose key is revoked stops.
		if err := c.Run(ctx); ctx.Err() == nil && !errors.Is(err, ErrRefused) {
			t.Errorf("the worker stopped: %v", err)
		}
	}()
	kill = func() { cancel(); <-stopped }
	t.Cleanup(kill)
	eventually(t, "the worker did not join", func() bool { return p.state(t, cfg.Name) != StateNotAnswering })
	p.allow(t, cfg.Name, cfg.Caps)
	return c, kill
}

// allow lets the worker called name take plays converting on its
// processor, as the tests' workers do, when caps are a processor's.
func (p *pool) allow(t *testing.T, name string, caps playback.Capabilities) {
	t.Helper()
	if !software(caps) {
		return
	}
	if err := p.srv.AllowSoftware(context.Background(), name, true); err != nil {
		t.Fatal(err)
	}
}

// worker is how the pool's server lists the worker called name: not
// answering when it doesn't.
func (p *pool) worker(t *testing.T, name string) WorkerInfo {
	t.Helper()
	list, err := p.srv.Workers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(list, func(w WorkerInfo) bool { return w.Name == name }); i >= 0 {
		return list[i]
	}
	return WorkerInfo{Name: name, State: StateNotAnswering}
}

// state is the state the pool's server lists the worker called name in.
func (p *pool) state(t *testing.T, name string) State {
	t.Helper()
	return p.worker(t, name).State
}

// newPool is a server with one worker, both converting with caps.
func newPool(t *testing.T, ffmpeg string, caps playback.Capabilities) (*pool, *Client) {
	t.Helper()
	p := newServer(t, ffmpeg, caps)
	return p, p.join(t, ffmpeg, caps, nil)
}

// convertTo is a profile that plays only H.264 and AAC, so the clip's
// MPEG-4 video is converted.
var convertTo = playback.Profile{Name: "test", Containers: []string{"mp4"}, VideoCodecs: []string{"h264"}, AudioCodecs: []string{"aac"}, SubtitleFormats: []string{"webvtt"}}

// placedSpec decides a play of path as the API does: placed when m has a
// place for it, and decided with that place's capabilities. Release the
// place once Start has returned.
func placedSpec(t *testing.T, m *playback.Manager, path string, info *probe.MediaInfo, req playback.Request) (spec playback.Spec, release func()) {
	t.Helper()
	rank := func(c playback.Capabilities) int {
		return playback.Fidelity(playback.Decide(info, filepath.Ext(path), req, nil, c))
	}
	place, err := m.PlaceConversion(context.Background(), "", 0, rank)
	if err != nil {
		t.Fatal(err)
	}
	caps, release := m.Capabilities(), func() {}
	if place != nil {
		caps, release = place.Capabilities(), place.Release
	}
	d := playback.Decide(info, filepath.Ext(path), req, nil, caps)
	if d.Mode != playback.ModeTranscode || d.Video.Copy {
		t.Fatalf("decided %s, copy %v", d.Mode, d.Video.Copy)
	}
	spec = playback.Spec{FileID: 1, PlayID: playback.NewPlayID(), UserID: 1, Path: path, Mode: d.Mode, StartMs: req.Start(), Video: d.Video, Audio: d.Audio,
		BurnIn: -1, VOD: &playback.VODOptions{DurationMs: info.DurationMs, FrameRate: info.Video[0].FrameRate}}
	if d.BurnIn != nil {
		// The clip's one subtitle track: the first among its subtitles.
		if _, err := fmt.Sscanf(d.BurnIn.ID, "s%d", &spec.BurnIn); err != nil {
			t.Fatal(err)
		}
	}
	return d.BindCapabilities(spec), release
}

// start starts a play of path as the API does, and returns it and how long
// its first piece took.
func start(t *testing.T, m *playback.Manager, path string, info *probe.MediaInfo, req playback.Request) (*playback.Session, time.Duration) {
	t.Helper()
	begun := time.Now()
	spec, release := placedSpec(t, m, path, info, req)
	defer release()
	s, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(s.ID) })
	return s, time.Since(begun)
}

// segments fetches the play's init segment and the segments order names,
// and returns them and the media playlist.
func segments(t *testing.T, s *playback.Session, order []int) (playlist []byte, init []byte, segs map[int][]byte) {
	t.Helper()
	ctx := context.Background()
	var err error
	if playlist, _, err = s.VODFile(ctx, playback.VODMedia); err != nil {
		t.Fatal(err)
	}
	if init, _, err = s.VODFile(ctx, playback.VODInit); err != nil {
		t.Fatal(err)
	}
	segs = map[int][]byte{}
	for _, k := range order {
		b, _, err := s.VODFile(ctx, fmt.Sprintf("v%05d.m4s", k))
		if err != nil {
			t.Fatalf("segment %d: %v", k, err)
		}
		segs[k] = b
	}
	return playlist, init, segs
}

// checkSame fails unless the worker's segments are the same as this
// server's: the playlist, the init segment and each segment, byte for byte.
func checkSame(t *testing.T, there, here *playback.Session, order []int) {
	t.Helper()
	plThere, initThere, segsThere := segments(t, there, order)
	plHere, initHere, segsHere := segments(t, here, order)
	if !bytes.Equal(plThere, plHere) {
		t.Errorf("playlists differ\n%s\nhere\n%s", plThere, plHere)
	}
	if !bytes.Equal(initThere, initHere) {
		t.Errorf("init segments differ: %d bytes, %d here", len(initThere), len(initHere))
	}
	for _, k := range order {
		if !bytes.Equal(segsThere[k], segsHere[k]) {
			at := 0
			for at < min(len(segsThere[k]), len(segsHere[k])) && segsThere[k][at] == segsHere[k][at] {
				at++
			}
			t.Errorf("segment %d differs from byte %d: %d bytes, %d here", k, at, len(segsThere[k]), len(segsHere[k]))
			if os.Getenv("WORKERS_DUMP") != "" {
				_ = os.WriteFile(filepath.Join(os.Getenv("WORKERS_DUMP"), fmt.Sprintf("there%d.m4s", k)), segsThere[k], 0o600)
				_ = os.WriteFile(filepath.Join(os.Getenv("WORKERS_DUMP"), fmt.Sprintf("here%d.m4s", k)), segsHere[k], 0o600)
			}
		}
	}
}

// checkNothingLeft fails if a play's run left anything on the worker or
// in the server's records of it.
func checkNothingLeft(t *testing.T, p *pool, c *Client) {
	t.Helper()
	eventually(t, "the worker kept a run's folder", func() bool {
		entries, _ := os.ReadDir(filepath.Join(c.cfg.Dir, "jobs"))
		return len(entries) == 0
	})
	eventually(t, "the server kept a run", func() bool {
		p.srv.mu.Lock()
		defer p.srv.mu.Unlock()
		return len(p.srv.jobs) == 0
	})
	eventually(t, "the worker's place was not given back", func() bool { return p.worker(t, "attic").Used == 0 })
}

func probeClip(t *testing.T, ffprobe, path string) *probe.MediaInfo {
	t.Helper()
	info, err := (&probe.Prober{Path: ffprobe}).Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// localManager plays on this server alone, for plays on a worker to be
// compared with, its runs going as far ahead as ahead.
func localManager(t *testing.T, ffmpeg string, caps playback.Capabilities, ahead time.Duration) *playback.Manager {
	m := playback.NewManager(ffmpeg, filepath.Join(t.TempDir(), "transcode"), caps, time.Minute, 4, testLog)
	t.Cleanup(m.StopAll)
	aheadOf(m, ahead)
	return m
}

// aheadOf has m's runs go as far ahead of the player as ahead.
func aheadOf(m *playback.Manager, ahead time.Duration) {
	limits := playback.DefaultResourceLimits()
	limits.VODAhead = ahead
	m.SetResourceLimits(limits)
}

// waitPaused waits until s's run has stopped: ahead of the player, or at
// the end of the file. That is as long as converting takes, which on a busy
// machine can be a while for a minute of film: it gives up on a run that has
// made nothing for 30 s.
func waitPaused(t *testing.T, s *playback.Session) {
	t.Helper()
	for made, since := int64(-1), time.Now(); ; time.Sleep(10 * time.Millisecond) {
		p := s.Preparation()
		if p.Paused {
			return
		}
		var ms int64
		for _, r := range p.Ranges {
			ms += r.EndMs - r.StartMs
		}
		if ms != made {
			made, since = ms, time.Now()
		}
		if time.Since(since) > 30*time.Second {
			t.Fatalf("the run did not stop ahead of the player: it has made %d ms, and nothing more for 30 s", made)
		}
	}
}

// checkContinuous fails unless the segments, joined after the init
// segment, play the clip's video from start to end without a gap.
func checkContinuous(t *testing.T, ffprobe string, init []byte, segs map[int][]byte, seconds float64) {
	t.Helper()
	joined := bytes.Clone(init)
	for k := range len(segs) {
		joined = append(joined, segs[k]...)
	}
	f := filepath.Join(t.TempDir(), "joined.mp4")
	if err := os.WriteFile(f, joined, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "v:0", "-show_entries", "packet=pts_time", "-of", "csv=p=0", f).Output()
	if err != nil {
		t.Fatal(err)
	}
	var pts []float64
	for line := range strings.Lines(string(out)) {
		var x float64
		if _, err := fmt.Sscan(strings.TrimSpace(line), &x); err == nil {
			pts = append(pts, x)
		}
	}
	slices.Sort(pts)
	if len(pts) == 0 || pts[len(pts)-1]-pts[0] < seconds-0.2 {
		t.Fatalf("%d frames, from %v to %v", len(pts), pts[0], pts[len(pts)-1])
	}
	for i := 1; i < len(pts); i++ {
		if gap := pts[i] - pts[i-1]; gap > 1.5/24 {
			t.Fatalf("a gap of %.3f s at %.3f s", gap, pts[i-1])
		}
	}
}

// A play placed on a worker is converted there and served as one
// converted here is, byte for byte: played through, seeked, and with text
// subtitles burned in; it pauses ahead of the player and goes on, and
// stopped part way it leaves nothing on either side.
func TestWorkerPlays(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	t.Parallel()
	caps := softwareCaps(ffmpeg)
	src := clip(t, ffmpeg, 90)
	info := probeClip(t, ffprobe, src)
	all := make([]int, 15)
	for k := range all {
		all[k] = k
	}
	plain := playback.Request{Profile: convertTo}

	t.Run("through", func(t *testing.T) {
		t.Parallel()
		p, worker := newPool(t, ffmpeg, caps)
		aheadOf(p.m, 4*time.Minute)
		here := localManager(t, ffmpeg, caps, 4*time.Minute)
		s, took := start(t, p.m, src, info, plain)
		if s.Machine() != "attic" {
			t.Fatalf("the play runs on %q", s.Machine())
		}
		local, tookHere := start(t, here, src, info, plain)
		t.Logf("the first segment was ready after %v on the worker, %v here", took, tookHere)
		if p.m.Claimed() != 0 || p.m.Running() != 0 {
			t.Errorf("the server counts the play as its own: %d claimed, %d running", p.m.Claimed(), p.m.Running())
		}
		waitPaused(t, s)
		waitPaused(t, local)
		checkSame(t, s, local, all)
		p.m.Stop(s.ID)
		checkNothingLeft(t, p, worker)
	})
	t.Run("paused and going on", func(t *testing.T) {
		t.Parallel()
		p, _ := newPool(t, ffmpeg, caps)
		aheadOf(p.m, 30*time.Second)
		s, _ := start(t, p.m, src, info, plain)
		waitPaused(t, s)
		before := p.dones.Load()
		_, init, segs := segments(t, s, all)
		checkContinuous(t, ffprobe, init, segs, 89.9)
		if p.dones.Load() <= before {
			t.Error("the play did not go on with another run on the worker")
		}
	})
	t.Run("seek", func(t *testing.T) {
		t.Parallel()
		// Where a run stopped ahead of the player depends on how fast it
		// went, so the run after it starts in a different place each time:
		// to be compared, both plays start at the same place, as a play
		// resumed part way through does.
		p, _ := newPool(t, ffmpeg, caps)
		here := localManager(t, ffmpeg, caps, 4*time.Minute)
		aheadOf(p.m, 4*time.Minute)
		at := int64(66_000)
		resumed := playback.Request{Profile: convertTo, StartMs: &at}
		s, _ := start(t, p.m, src, info, resumed)
		local, _ := start(t, here, src, info, resumed)
		waitPaused(t, s)
		waitPaused(t, local)
		checkSame(t, s, local, []int{11, 12, 13, 14})
	})
	t.Run("burned-in subtitles", func(t *testing.T) {
		t.Parallel()
		if !caps.LibASS {
			t.Skip("ffmpeg has no subtitles filter")
		}
		p, _ := newPool(t, ffmpeg, caps)
		aheadOf(p.m, 4*time.Minute)
		here := localManager(t, ffmpeg, caps, 4*time.Minute)
		burn := playback.Request{Profile: convertTo, SubtitleID: "s2", BurnIn: true}
		s, _ := start(t, p.m, src, info, burn)
		local, _ := start(t, here, src, info, burn)
		clean, _ := start(t, here, src, info, plain)
		waitPaused(t, s)
		waitPaused(t, local)
		checkSame(t, s, local, []int{0, 1, 2})
		_, _, burned := segments(t, s, []int{0})
		_, _, unburned := segments(t, clean, []int{0})
		if bytes.Equal(burned[0], unburned[0]) {
			t.Error("no subtitles were burned in")
		}
	})
	t.Run("stopped part way", func(t *testing.T) {
		t.Parallel()
		long := clip(t, ffmpeg, 240)
		p, worker := newPool(t, ffmpeg, caps)
		aheadOf(p.m, 4*time.Minute)
		s, _ := start(t, p.m, long, probeClip(t, ffprobe, long), plain)
		// Nothing more arrives: the run is part way as far as the server
		// knows, with a piece on its way.
		p.holdPuts.Store(true)
		eventually(t, "the worker sent nothing more", func() bool { return p.held.Load() > 0 })
		p.m.Stop(s.ID)
		eventually(t, "the session's folder is still there", func() bool { _, err := os.Stat(s.Dir); return os.IsNotExist(err) })
		checkNothingLeft(t, p, worker)
		if _, _, err := s.VODFile(context.Background(), "v00001.m4s"); err == nil {
			t.Error("a segment of a stopped play was served")
		}
	})
}

// The worker builds its ffmpeg's arguments itself, from its own
// capabilities and paths: nothing in them names a path on the server, and
// the subtitle file it burns in is its own copy.
func TestWorkerRunsItsOwnArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake ffmpeg is a shell script")
	}
	t.Parallel()
	seen := t.TempDir()
	ffmpeg := filepath.Join(t.TempDir(), "ffmpeg")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + seen + "/args'\ncp sidecar.srt '" + seen + "/sidecar' 2>/dev/null\nexit 1\n"
	if err := ffexectest.WriteScript(ffmpeg, script); err != nil {
		t.Fatal(err)
	}
	p := newServer(t, "ffmpeg", x264)
	worker := p.join(t, ffmpeg, x264, nil)
	path, info := film(t)
	sidecar := filepath.Join(filepath.Dir(path), "film.srt")
	if err := os.WriteFile(sidecar, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, release := placedSpec(t, p.m, path, info, playback.Request{Profile: convertTo})
	spec.BurnInFile = sidecar
	_, err := p.m.Start(context.Background(), spec)
	release()
	if err == nil {
		t.Fatal("a run whose ffmpeg failed started")
	}
	b, err := os.ReadFile(filepath.Join(seen, "args"))
	if err != nil {
		t.Fatal(err)
	}
	args := string(b)
	for _, here := range []string{filepath.Dir(path), p.dir} {
		if strings.Contains(args, here) {
			t.Errorf("the worker's ffmpeg was given %s:\n%s", here, args)
		}
	}
	for _, there := range []string{"http://127.0.0.1:", "sidecar.srt", "-hls_segment_filename"} {
		if !strings.Contains(args, there) {
			t.Errorf("no %s in the worker's arguments:\n%s", there, args)
		}
	}
	if copied, _ := os.ReadFile(filepath.Join(seen, "sidecar")); !strings.Contains(string(copied), "Hello") {
		t.Errorf("the worker's copy of the subtitles: %q", copied)
	}
	checkNothingLeft(t, p, worker)
}

// How many requests the worker makes of the server for a run's library
// file, and how much it reads, against how many requests ffmpeg makes of
// its source (which a source forwarding each to the server would make);
// and how much longer a run's first piece takes there than here. A 720p
// file as an MKV with its index at the end and as an MP4 with its moov at
// the end, played from the start and from part way.
func TestWorkerReads(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	if testing.Short() {
		t.Skip("measures runs of a larger file")
	}
	caps := softwareCaps(ffmpeg)
	for _, ext := range []string{".mkv", ".mp4"} {
		src := filepath.Join(t.TempDir(), "film"+ext)
		// A file many times what is read ahead, whose small picture is
		// quick to convert: it is converted a dozen times, and only how it
		// is read matters.
		cmd := exec.Command(ffmpeg, "-v", "error", "-y",
			"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=60",
			"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=60",
			"-c:v", "mpeg4", "-q:v", "1", "-g", "1", "-c:a", "aac", src)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v\n%s", err, b)
		}
		info := probeClip(t, ffprobe, src)
		for _, at := range []int64{0, 30_000} {
			req := playback.Request{Profile: convertTo, StartMs: &at}
			// One run at a time, each on a machine with nothing else to do.
			here := localManager(t, ffmpeg, caps, 4*time.Minute)
			local, tookHere := start(t, here, src, info, req)
			waitPaused(t, local)
			here.Stop(local.ID)
			for _, c := range []struct {
				name   string
				blocks Blocks
			}{{"read ahead and kept", defaultBlocks}, {"block by block", Blocks{Size: defaultBlocks.Size}}} {
				p := newServer(t, ffmpeg, caps)
				var mu sync.Mutex
				var sources []*source
				worker := p.join(t, ffmpeg, caps, func(cfg *ClientConfig) { cfg.Blocks = c.blocks })
				worker.onSource = func(s *source) { mu.Lock(); sources = append(sources, s); mu.Unlock() }
				aheadOf(p.m, 4*time.Minute)
				s, took := start(t, p.m, src, info, req)
				waitPaused(t, s)
				p.m.Stop(s.ID)
				checkNothingLeft(t, p, worker)
				mu.Lock()
				if len(sources) != 1 {
					t.Fatalf("%d runs", len(sources))
				}
				f := sources[0].file
				mu.Unlock()
				t.Logf("%s from %2ds, %s: %3d requests, %.1f of %.1f MB; ffmpeg made %d; first piece after %v, %v here",
					ext, at/1000, c.name, f.requests.Load(), float64(f.bytes.Load())/1e6, float64(f.size)/1e6, f.asked.Load(), took.Round(time.Millisecond), tookHere.Round(time.Millisecond))
				if f.requests.Load() != int64(p.sources.Load()) {
					t.Errorf("the source counted %d requests, the server %d", f.requests.Load(), p.sources.Load())
				}
				if c.blocks == defaultBlocks && f.bytes.Load() > f.size+int64(c.blocks.Ahead+1)*c.blocks.Size {
					t.Errorf("read %d bytes of a %d-byte file", f.bytes.Load(), f.size)
				}
			}
		}
	}
}

// A worker whose GPU can't start a play costs the play its place there and
// nothing more: it starts on this server, and new plays go elsewhere while
// that GPU rests, unless only workers may convert.
func TestWorkerWhoseGPUFails(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	t.Parallel()
	bin := wrapFFmpeg(t, ffmpeg, `for a; do
  if [ "$a" = h264_qsv ]; then echo "[h264_qsv @ 0x1] Error initializing an internal MFX session: device failed (-17)" >&2; exit 1; fi
done`)
	p := newServer(t, ffmpeg, softwareCaps(ffmpeg))
	p.join(t, bin, playback.Capabilities{Encoders: []string{"h264_qsv", "libx264"}, Encoder: "h264_qsv", HWAccel: "qsv", MaxHeight: 1080}, nil)
	path := clip(t, ffmpeg, 12)
	info := probeClip(t, ffprobe, path)
	s, _ := start(t, p.m, path, info, playback.Request{Profile: convertTo})
	if s.Encoder != "libx264" || s.Machine() != "" || !strings.Contains(s.Fallback, "h264_qsv failed") {
		t.Errorf("it converts with %s on %q, saying %q", s.Encoder, s.Machine(), s.Fallback)
	}
	flat := func(playback.Capabilities) int { return 0 }
	if got, err := p.placeWith(t, flat, true); got != "" || err != nil {
		t.Errorf("the next play while the GPU rests: %q, %v", got, err)
	}
	if err := p.srv.SetPlacement(context.Background(), WorkersOnly); err != nil {
		t.Fatal(err)
	}
	if got, err := p.placeWith(t, flat, true); got != "attic" || err != nil {
		t.Errorf("with workers only: %q, %v", got, err)
	}
}
