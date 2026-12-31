package playback

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/replace"
)

// remoteMachine runs runs the way a machine other than this server does:
// its ffmpeg reads a copy of the file of its own and writes into a folder
// of its own, with arguments it builds itself, and what ffmpeg finishes is
// sent into the session's folder once whole: the init segment, then each
// piece, then the playlist that lists them, each written to a temporary
// name and renamed.
type remoteMachine struct {
	name   string
	ffmpeg string
	caps   Capabilities
	root   string
	// editInit, when set, changes the init segment of the machine's n-th
	// run (from 1) as another encoder's would differ.
	editInit func(n int32, b []byte) []byte
	// hold stops sending while set: the run goes on as far as the server
	// can tell, as it does while a piece is on its way.
	hold atomic.Bool
	// runs counts the runs started here.
	runs atomic.Int32
	// leaving is what Leaving says: 0 it stays, 1 it should go, 2 it must.
	leaving atomic.Int32

	mu     sync.Mutex
	copies map[string]string // the library's files, by path, to the machine's copies
	leaks  []string          // arguments that named a path on the server
}

func newRemoteMachine(t *testing.T, name, ffmpeg string, caps Capabilities) *remoteMachine {
	return &remoteMachine{name: name, ffmpeg: ffmpeg, caps: caps, root: t.TempDir(), copies: map[string]string{}}
}

func (f *remoteMachine) Name() string { return f.name }

func (f *remoteMachine) Leaving() (leave, must bool) {
	n := f.leaving.Load()
	return n > 0, n > 1
}

// copyOf is the machine's own copy of a file on the server.
func (f *remoteMachine) copyOf(path string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.copies[path]; ok {
		return c, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	c := filepath.Join(f.root, "library", fmt.Sprintf("%d%s", len(f.copies), filepath.Ext(path)))
	if err := os.MkdirAll(filepath.Dir(c), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(c, b, 0o600); err != nil {
		return "", err
	}
	f.copies[path] = c
	return c, nil
}

func (f *remoteMachine) Run(ctx context.Context, job Job) (Process, error) {
	n := f.runs.Add(1)
	here := job.Files()
	own := filepath.Join(f.root, fmt.Sprintf("%s-%s", job.Session, job.Name()))
	if err := os.MkdirAll(own, 0o755); err != nil {
		return nil, err
	}
	src, err := f.copyOf(here.Source)
	if err != nil {
		return nil, err
	}
	files := Files{Source: src, PictureSubtitles: src, TextSubtitles: src, Out: own}
	if here.Sidecar != "" {
		if files.Sidecar, err = f.copyOf(here.Sidecar); err != nil {
			return nil, err
		}
	}
	args := job.Args(f.caps, files)
	for _, a := range args {
		if strings.Contains(a, job.Dir) || strings.Contains(a, here.Source) {
			f.mu.Lock()
			f.leaks = append(f.leaks, a)
			f.mu.Unlock()
		}
	}
	cmd := ffexec.Command(ctx, f.ffmpeg, args...)
	cmd.Dir = own
	cmd.Stdout = job.Progress
	cmd.LowPriority, cmd.Awaited = job.LowPriority, job.Awaited
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &remoteRun{m: f, n: n, cmd: cmd, own: own, dir: job.Dir, name: job.Name(), done: make(chan struct{})}
	go p.send(ctx)
	return p, nil
}

// remoteRun is a run on a remoteMachine: its ffmpeg, and the sending of
// what it made, which Wait waits for.
type remoteRun struct {
	m         *remoteMachine
	n         int32
	cmd       *ffexec.Cmd
	own, dir  string
	name      string
	done      chan struct{}
	err       error
	sendError error
}

func (p *remoteRun) Wait() error  { <-p.done; return p.err }
func (p *remoteRun) Tail() string { return p.cmd.Tail() }

// send sends what ffmpeg finishes until it has exited and everything is
// sent, or until the run is stopped, and then deletes the run's folder.
func (p *remoteRun) send(ctx context.Context) {
	defer close(p.done)
	defer func() { _ = os.RemoveAll(p.own) }()
	exited := make(chan error, 1)
	go func() { exited <- p.cmd.Wait() }()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	sender := RunSender{Dir: p.own, Name: p.name, Put: p.put}
	var exitErr error
	hasExited := false
	for {
		select {
		case err := <-exited:
			exited, exitErr, hasExited = nil, err, true
		case <-tick.C:
		}
		if ctx.Err() != nil {
			// Stopped: nothing more is sent, and Wait returns once ffmpeg,
			// which its context kills, has exited.
			if hasExited {
				p.err = exitErr
				return
			}
			continue
		}
		if p.m.hold.Load() {
			continue
		}
		if err := sender.Send(); err != nil && p.sendError == nil {
			p.sendError = err
		}
		if !hasExited {
			continue
		}
		if exitErr == nil {
			exitErr = sender.Finish()
		}
		p.err = firstErr(exitErr, p.sendError)
		return
	}
}

// firstErr is the first of errs that is not nil.
func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// put places a file the run sends into the session's folder, its init
// segment edited as editInit says.
func (p *remoteRun) put(name string, body io.Reader, _ int64) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if p.m.editInit != nil && strings.HasSuffix(name, "-init.mp4") {
		b = p.m.editInit(p.n, b)
	}
	return place(p.dir, name, b)
}

// place writes a file into dir whole: to name.tmp, renamed to name.
func place(dir, name string, b []byte) error {
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	// As a worker's are: the session may be claiming the playlist.
	if err := replace.File(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// placerFunc is a Placer.
type placerFunc func(ctx context.Context, play Play) (*Placement, error)

func (f placerFunc) Place(ctx context.Context, play Play) (*Placement, error) { return f(ctx, play) }

// placeOn makes m place every play on machine but one that avoids it,
// counting the places given back.
func placeOn(m *Manager, machine *remoteMachine) *atomic.Int32 {
	var freed atomic.Int32
	m.SetPlacer(placerFunc(func(_ context.Context, play Play) (*Placement, error) {
		if slices.Contains(play.Avoid, Machine(machine)) {
			return nil, nil
		}
		return NewPlacement(machine, machine.caps, func() { freed.Add(1) }), nil
	}))
	return &freed
}

// startPlaced starts spec as the API does with a placer: placed, decided
// with the placement's capabilities, the placement released after Start.
func startPlaced(t *testing.T, m *Manager, spec Spec) *Session {
	t.Helper()
	ctx := context.Background()
	p, err := m.PlaceConversion(ctx, spec.PlayID, spec.UserID, nil)
	if err != nil || p == nil {
		t.Fatalf("placed %v: %v", p, err)
	}
	defer p.Release()
	caps := p.Capabilities()
	s, err := m.Start(ctx, Decision{caps: &caps}.BindCapabilities(spec))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(s.ID) })
	return s
}

// checkSentWhole fails if a machine's run named a path on the server or
// left a file of its own in the session's folder.
func checkSentWhole(t *testing.T, machine *remoteMachine, s *Session) {
	t.Helper()
	machine.mu.Lock()
	leaks := machine.leaks
	machine.mu.Unlock()
	if len(leaks) > 0 {
		t.Errorf("the machine's ffmpeg named the server's paths: %q", leaks)
	}
	tmps, _ := filepath.Glob(filepath.Join(s.Dir, "*.tmp"))
	if len(tmps) > 0 {
		t.Errorf("temporary files left in the session's folder: %q", tmps)
	}
}

// A play placed on another machine runs every run there, and is served as
// one run here is: played through, pausing ahead of the player and going
// on, and seeked.
func TestRemoteMachinePlays(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 180, "0")
	spec := vodTranscodeSpec(src)
	spec.VOD.DurationMs = 180_000
	t.Run("through", func(t *testing.T) {
		t.Parallel()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead, m.vodResume = 30*time.Second, 12*time.Second
		machine := newRemoteMachine(t, "mini PC", ffmpeg, detectedCaps(ffmpeg, "software"))
		freed := placeOn(m, machine)
		s := startPlaced(t, m, spec)
		if s.vod.machine != Machine(machine) {
			t.Fatalf("the session runs on %v", s.vod.machine)
		}
		pausedAhead(t, s, "the run did not pause ahead of the player")
		order := make([]int, s.vod.Segments())
		for k := range order {
			order[k] = k
		}
		f, _ := fetchAll(t, s, order)
		pts, _ := packets(t, ffmpeg, f, "v:0")
		checkContinuous(t, pts, 0, 179.9)
		s.vod.mu.Lock()
		runs := s.vod.runs
		s.vod.mu.Unlock()
		if runs < 2 || machine.runs.Load() != int32(runs) {
			t.Errorf("%d runs, %d on the machine: every run goes there, and the play went on after a pause", runs, machine.runs.Load())
		}
		checkSentWhole(t, machine, s)
		m.Stop(s.ID)
		<-s.done
		if n := freed.Load(); n != 1 {
			t.Errorf("the place was given back %d times, want once", n)
		}
	})
	t.Run("seek", func(t *testing.T) {
		t.Parallel()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead, m.vodResume = 30*time.Second, 12*time.Second
		machine := newRemoteMachine(t, "mini PC", ffmpeg, detectedCaps(ffmpeg, "software"))
		placeOn(m, machine)
		s := startPlaced(t, m, spec)
		order := []int{25, 26, 27, 28, 29}
		f, _ := fetchAll(t, s, order)
		pts, _ := packets(t, ffmpeg, f, "v:0")
		checkContinuous(t, pts, 150, 179.9)
		if machine.runs.Load() < 2 {
			t.Errorf("%d runs on the machine; the seek should have started one there", machine.runs.Load())
		}
		checkSentWhole(t, machine, s)
	})
}

// A play placed on another machine stops part way like one here: its run
// ends, nothing of it is left, and its place there is given back.
func TestRemoteMachineStopsMidRun(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 60, "0")
	m := testManager(t, ffmpeg, "software")
	m.vodAhead = time.Hour
	machine := newRemoteMachine(t, "mini PC", ffmpeg, detectedCaps(ffmpeg, "software"))
	freed := placeOn(m, machine)
	s := startPlaced(t, m, vodTranscodeSpec(src))
	if _, _, err := s.VODFile(context.Background(), "v00000.m4s"); err != nil {
		t.Fatal(err)
	}
	// Nothing more arrives: the run is part way as far as the server knows.
	machine.hold.Store(true)
	s.vod.mu.Lock()
	r := s.vod.run
	s.vod.mu.Unlock()
	if r == nil || r.finished() {
		t.Fatal("no run going")
	}
	m.Stop(s.ID)
	select {
	case <-s.done:
	case <-time.After(eventuallyLimit):
		t.Fatal("the session did not end")
	}
	if !r.stopped {
		t.Error("the run was not marked as stopped part way")
	}
	if n := freed.Load(); n != 1 {
		t.Errorf("the place was given back %d times, want once", n)
	}
	if runs, _ := filepath.Glob(filepath.Join(machine.root, s.ID+"-*")); len(runs) > 0 {
		t.Errorf("the machine kept its run's folders: %q", runs)
	}
	waitRemoved(m)
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Errorf("the session's folder is still there: %v", err)
	}
	if _, _, err := s.VODFile(context.Background(), "v00001.m4s"); !errors.Is(err, ErrStopped) {
		t.Errorf("a request after the stop: %v, want ErrStopped", err)
	}
}

// otherInit is an init segment as another encoder might write it: its
// file type's minor version differs.
func otherInit(b []byte) []byte {
	b = bytes.Clone(b)
	if len(b) >= 16 && string(b[4:8]) == "ftyp" {
		b[15] ^= 1
	}
	return b
}

// A play's runs share one init segment. A run on the machine the play
// started on that writes another is only logged, as it always was; when
// the play moved to another machine, the pieces made there go on from the
// ones the player has only if its init segment is the same byte for byte,
// and otherwise the session ends so that the play starts again as a new one.
func TestMovedPlayKeepsItsInit(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 60, "0")
	caps := detectedCaps(ffmpeg, "software")
	// start plays from this server, its first run making the whole file
	// and kept as a run paused at segment 5 leaves it.
	start := func(t *testing.T) (*Manager, *Session) {
		m := testManager(t, ffmpeg, "software")
		m.vodAhead = time.Hour
		s, err := m.Start(context.Background(), vodTranscodeSpec(src))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Stop(s.ID) })
		pauseOnBoundary(t, s, 5)
		return m, s
	}
	moveTo := func(s *Session, machine Machine) {
		s.vod.mu.Lock()
		s.vod.machine = machine
		s.vod.mu.Unlock()
	}
	t.Run("the same init", func(t *testing.T) {
		t.Parallel()
		m, s := start(t)
		machine := newRemoteMachine(t, "mini PC", ffmpeg, caps)
		moveTo(s, machine)
		order := make([]int, s.vod.Segments())
		for k := range order {
			order[k] = k
		}
		f, _ := fetchAll(t, s, order)
		pts, _ := packets(t, ffmpeg, f, "v:0")
		checkContinuous(t, pts, 0, 59.9)
		if machine.runs.Load() == 0 {
			t.Fatal("nothing ran on the machine")
		}
		if _, ok := m.Get(s.ID); !ok {
			t.Error("the session ended")
		}
		checkSentWhole(t, machine, s)
	})
	t.Run("another init", func(t *testing.T) {
		t.Parallel()
		m, s := start(t)
		machine := newRemoteMachine(t, "mini PC", ffmpeg, caps)
		machine.editInit = func(_ int32, b []byte) []byte { return otherInit(b) }
		moveTo(s, machine)
		if _, _, err := s.VODFile(context.Background(), "v00006.m4s"); !errors.Is(err, ErrStopped) {
			t.Fatalf("segment 6 after the move: %v, want the session stopped", err)
		}
		if _, ok := m.Get(s.ID); ok {
			t.Error("the session goes on with pieces its player can't follow")
		}
		select {
		case <-s.done:
		case <-time.After(eventuallyLimit):
			t.Fatal("the session did not end")
		}
	})
	t.Run("another init on the same machine", func(t *testing.T) {
		t.Parallel()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead = time.Hour
		machine := newRemoteMachine(t, "mini PC", ffmpeg, caps)
		machine.editInit = func(n int32, b []byte) []byte {
			if n > 1 {
				return otherInit(b)
			}
			return b
		}
		placeOn(m, machine)
		s := startPlaced(t, m, vodTranscodeSpec(src))
		pauseOnBoundary(t, s, 5)
		order := make([]int, s.vod.Segments())
		for k := range order {
			order[k] = k
		}
		f, _ := fetchAll(t, s, order)
		pts, _ := packets(t, ffmpeg, f, "v:0")
		checkContinuous(t, pts, 0, 59.9)
		s.vod.mu.Lock()
		warned := s.vod.warnInit
		s.vod.mu.Unlock()
		if machine.runs.Load() < 2 || !warned {
			t.Errorf("%d runs, warned %v: the second run's init segment differs and is only logged", machine.runs.Load(), warned)
		}
		if _, ok := m.Get(s.ID); !ok {
			t.Error("the session ended")
		}
	})
}

// A placed play's place is given back once: by the caller when no session
// took it, by the session when it ends. A play that can't run elsewhere
// is refused, its place given back.
func TestPlacement(t *testing.T) {
	t.Parallel()
	m := NewManager("ffmpeg", t.TempDir(), Capabilities{Encoder: "libx264", HWAccel: "software"}, time.Minute, 4, testLog)
	if p, err := m.PlaceConversion(context.Background(), "", 0, nil); p != nil || err != nil {
		t.Fatalf("without a placer: %v, %v", p, err)
	}
	var freed atomic.Int32
	machine := &remoteMachine{name: "mini PC"}
	p := NewPlacement(machine, Capabilities{Encoder: "h264_vaapi", HWAccel: "vaapi"}, func() { freed.Add(1) })
	if c := p.Capabilities(); c.Encoder != "h264_vaapi" || c.placement != p || p.Machine() != Machine(machine) {
		t.Fatalf("capabilities %+v", c)
	}
	p.Release()
	p.Release()
	if freed.Load() != 1 {
		t.Errorf("released twice, given back %d times", freed.Load())
	}

	taken := NewPlacement(machine, Capabilities{}, func() { freed.Add(1) })
	if !taken.take() || taken.take() {
		t.Fatal("a place is taken once")
	}
	taken.Release() // the caller's, after Start
	if freed.Load() != 1 {
		t.Error("the caller gave back a place a session holds")
	}
	taken.end()
	taken.end()
	if freed.Load() != 2 {
		t.Errorf("given back %d times, want 2", freed.Load())
	}

	copied := NewPlacement(machine, Capabilities{}, func() { freed.Add(1) })
	caps := copied.Capabilities()
	spec := Spec{FileID: 1, PlayID: "p", UserID: 1, Path: "/media/a.mkv", Mode: ModeRemux, BurnIn: -1,
		Video: VideoPlan{Codec: "h264", Copy: true}, Audio: AudioPlan{Index: 1, Copy: true}, VOD: &VODOptions{DurationMs: 60_000}}
	if _, err := m.Start(context.Background(), Decision{caps: &caps}.BindCapabilities(spec)); !errors.Is(err, errNotPlaceable) {
		t.Errorf("a copy placed elsewhere: %v", err)
	}
	if freed.Load() != 3 {
		t.Error("the refused play's place was not given back")
	}
}

// A play placed on another machine holds its place there and none of this
// server's: with both conversion slots here taken and every ffmpeg slot
// busy, placed plays start and seek, and this server still refuses a
// conversion of its own.
func TestPlacedPlaysTakeNoSlotsHere(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 60, "0")
	m := NewManager(ffmpeg, filepath.Join(t.TempDir(), "transcode"), detectedCaps(ffmpeg, "software"), time.Minute, 2, testLog)
	m.vodAhead = time.Hour
	running(t, m, "here-1", ModeTranscode)
	running(t, m, "here-2", ModeTranscode)
	m.processes.mu.Lock()
	m.processes.used = m.processes.max
	m.processes.mu.Unlock()
	machine := newRemoteMachine(t, "mini PC", ffmpeg, detectedCaps(ffmpeg, "software"))
	// Before the machine's folder and the server's go: the placed plays'
	// runs write into both until they stop, and on Windows a folder being
	// written to can't be deleted.
	t.Cleanup(m.StopAll)
	placeOn(m, machine)
	var placed []*Session
	for i := range 3 {
		spec := vodTranscodeSpec(src)
		spec.PlayID = fmt.Sprintf("placed-%d", i)
		placed = append(placed, startPlaced(t, m, spec))
	}
	if _, _, err := placed[0].VODFile(context.Background(), "v00008.m4s"); err != nil {
		t.Fatalf("a seek in a placed play: %v", err)
	}
	if c, r := m.Claimed(), m.Running(); c != 2 || r != 2 {
		t.Errorf("claimed %d, running %d here: the placed plays count", c, r)
	}
	for _, s := range placed {
		if s.Machine() != "mini PC" {
			t.Errorf("session runs on %q", s.Machine())
		}
	}
	m.mu.Lock()
	_, _, err := m.newSessionLocked(Spec{FileID: 9, Mode: ModeTranscode}, "libx264")
	m.mu.Unlock()
	if !errors.Is(err, ErrTooManySessions) {
		t.Errorf("a conversion here past both slots: %v", err)
	}
}

// A machine that burns in the subtitles asked for comes before one that
// can't, then a taller picture, then HDR kept, colours mapped right and
// HEVC; and machines of one kind are one kind.
func TestFidelity(t *testing.T) {
	t.Parallel()
	gpu := Capabilities{Encoder: "h264_nvenc", HEVCEncoder: "hevc_nvenc", HWAccel: "nvenc", MaxHeight: 2160, ToneMap: true, LibASS: true}
	cpu := Capabilities{Encoder: "libx264", HWAccel: "software", MaxHeight: 1080}
	decided := func(c Capabilities, v VideoPlan, burn *SubtitleTrack) int {
		return Fidelity(Decision{caps: &c, Video: v, BurnIn: burn})
	}
	text := &SubtitleTrack{Format: "webvtt"}
	for _, c := range []struct {
		what          string
		better, worse int
	}{
		{"burned in", decided(cpu, VideoPlan{Height: 720}, nil), decided(cpu, VideoPlan{Height: 2160}, text)},
		{"burned in by the GPU", decided(gpu, VideoPlan{Height: 1080}, text), decided(cpu, VideoPlan{Height: 1080}, text)},
		{"taller", decided(gpu, VideoPlan{Height: 2160}, nil), decided(cpu, VideoPlan{Height: 1080, Codec: "hevc"}, nil)},
		{"HDR kept", decided(gpu, VideoPlan{Height: 1080, HDR: "hdr10", Codec: "hevc"}, nil), decided(gpu, VideoPlan{Height: 1080, HDR: "hdr10", ToneMap: true, Codec: "hevc"}, nil)},
		{"colours mapped", decided(gpu, VideoPlan{Height: 1080, HDR: "hdr10", ToneMap: true}, nil), decided(cpu, VideoPlan{Height: 1080, HDR: "hdr10", ToneMap: true}, nil)},
		{"HEVC", decided(gpu, VideoPlan{Height: 1080, Codec: "hevc"}, nil), decided(gpu, VideoPlan{Height: 1080, Codec: "h264"}, nil)},
	} {
		if c.better <= c.worse {
			t.Errorf("%s: %d, not above %d", c.what, c.better, c.worse)
		}
	}
	other := gpu
	other.Device, other.Speed4K, other.Detected = new(int), 99, time.Now()
	if gpu.Kind() != other.Kind() || gpu.Kind() == cpu.Kind() {
		t.Error("kinds")
	}
}

// A play whose machine is leaving moves its next run to where the Placer
// says; with nowhere to go it ends if it must leave, and stays if it
// needn't. Either way the place it held there is given back once.
func TestPlayLeavesItsMachine(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSampleAt(t, ffmpeg, "24", 120, "0")
	spec := vodTranscodeSpec(src)
	spec.VOD.DurationMs = 120_000
	caps := detectedCaps(ffmpeg, "software")
	// placeFirst places new plays on first, and moves them as next says.
	placeFirst := func(m *Manager, first *remoteMachine, next func(Play) (*Placement, error)) *atomic.Int32 {
		var freed atomic.Int32
		m.SetPlacer(placerFunc(func(_ context.Context, play Play) (*Placement, error) {
			if play.From == nil {
				return NewPlacement(first, first.caps, func() { freed.Add(1) }), nil
			}
			if play.From != Machine(first) || play.Rank(first.caps) != 1 {
				t.Errorf("moving from %v, ranked %d", play.From, play.Rank(first.caps))
			}
			return next(play)
		}))
		return &freed
	}
	paused := func(t *testing.T, m *Manager, s *Session) {
		t.Helper()
		pausedAhead(t, s, "the run did not pause ahead of the player")
	}
	order := make([]int, 20)
	for k := range order {
		order[k] = k
	}

	t.Run("to another machine", func(t *testing.T) {
		t.Parallel()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead, m.vodResume = 30*time.Second, 12*time.Second
		first, second := newRemoteMachine(t, "attic", ffmpeg, caps), newRemoteMachine(t, "cellar", ffmpeg, caps)
		var freedSecond atomic.Int32
		freed := placeFirst(m, first, func(Play) (*Placement, error) {
			return NewPlacement(second, second.caps, func() { freedSecond.Add(1) }), nil
		})
		s := startPlaced(t, m, spec)
		paused(t, m, s)
		first.leaving.Store(1)
		f, _ := fetchAll(t, s, order)
		pts, _ := packets(t, ffmpeg, f, "v:0")
		checkContinuous(t, pts, 0, 119.9)
		if s.Machine() != "cellar" || second.runs.Load() == 0 || freed.Load() != 1 {
			t.Errorf("on %q, %d runs on cellar, attic's place given back %d times", s.Machine(), second.runs.Load(), freed.Load())
		}
		m.Stop(s.ID)
		<-s.done
		if freedSecond.Load() != 1 {
			t.Errorf("cellar's place given back %d times", freedSecond.Load())
		}
	})
	t.Run("here", func(t *testing.T) {
		t.Parallel()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead, m.vodResume = 30*time.Second, 12*time.Second
		first := newRemoteMachine(t, "attic", ffmpeg, caps)
		freed := placeFirst(m, first, func(play Play) (*Placement, error) {
			if !play.Here() {
				t.Error("this server has no room")
			}
			return nil, nil
		})
		s := startPlaced(t, m, spec)
		paused(t, m, s)
		first.leaving.Store(2)
		f, _ := fetchAll(t, s, order)
		pts, _ := packets(t, ffmpeg, f, "v:0")
		checkContinuous(t, pts, 0, 119.9)
		m.mu.Lock()
		elsewhere := s.elsewhere
		m.mu.Unlock()
		if s.Machine() != "" || freed.Load() != 1 || elsewhere {
			t.Errorf("on %q, attic's place given back %d times, elsewhere %v", s.Machine(), freed.Load(), elsewhere)
		}
	})
	t.Run("nowhere, needn't", func(t *testing.T) {
		t.Parallel()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead, m.vodResume = 30*time.Second, 12*time.Second
		first := newRemoteMachine(t, "attic", ffmpeg, caps)
		placeFirst(m, first, func(Play) (*Placement, error) { return nil, ErrTooManySessions })
		s := startPlaced(t, m, spec)
		paused(t, m, s)
		first.leaving.Store(1)
		before := first.runs.Load()
		fetchAll(t, s, order)
		if s.Machine() != "attic" || first.runs.Load() == before {
			t.Errorf("on %q, %d runs on attic", s.Machine(), first.runs.Load())
		}
	})
	t.Run("nowhere, must", func(t *testing.T) {
		t.Parallel()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead, m.vodResume = 30*time.Second, 12*time.Second
		first := newRemoteMachine(t, "attic", ffmpeg, caps)
		freed := placeFirst(m, first, func(Play) (*Placement, error) { return nil, ErrTooManySessions })
		s := startPlaced(t, m, spec)
		paused(t, m, s)
		first.leaving.Store(2)
		if _, err := s.vod.Segment(context.Background(), 19); !errors.Is(err, ErrStopped) {
			t.Errorf("a segment past the pause: %v", err)
		}
		<-s.done
		if freed.Load() != 1 {
			t.Errorf("attic's place given back %d times", freed.Load())
		}
	})
}
