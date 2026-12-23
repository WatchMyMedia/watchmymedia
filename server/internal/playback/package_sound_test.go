package playback

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec/ffexectest"
)

// Converted sound the packager serves has the same samples at the same
// times when its sound runs pause ahead of the player and go on, and
// after seeks, as in a play straight through: every run cuts the sound
// into the same frames, and each segment takes the same ones. Sound far
// behind the player is deleted, and made again when the player goes back.
func TestPackagedSoundGoesOnAfterPausesAndSeeks(t *testing.T) {
	if testing.Short() {
		t.Skip("plays a file at five times its speed")
	}
	if runtime.GOOS == "windows" {
		t.Skip("ffmpeg is slowed by a shell script")
	}
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	// ffmpeg reading at five times the speed of the play: the player
	// catches up with it, as on a small machine. (ffmpeg 8 reads at about
	// twice the speed when asked for 20 or more.)
	slow := filepath.Join(t.TempDir(), "slow-ffmpeg")
	if err := ffexectest.WriteScript(slow, "#!/bin/sh\nexec '"+strings.ReplaceAll(ffmpeg, "'", "'\\''")+"' -readrate 5 \"$@\"\n"); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"src.mp4", "src.mkv"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			src := h264Sample(t, ffmpeg, file, 48, "expr:gte(t,n_forced*2)", "ac3")
			spec := Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeRemux, BurnIn: -1,
				Video: VideoPlan{Codec: "h264", Copy: true, Width: 320, Height: 180},
				Audio: AudioPlan{Index: 1, Codec: "aac", Channels: 2, Bitrate: 128_000, sourceRate: 48_000},
				VOD: &VODOptions{DurationMs: 48_000, Keyframes: fileKeyframes(t, ffmpeg, src), FrameRate: 24, VideoRange: "SDR",
					Bandwidth: 2_000_000, Codecs: "avc1.640015,mp4a.40.2"}}
			_, init, straight := playAll(t, testManager(t, ffmpeg, "software"), spec)
			in, err := parseInit(init)
			if err != nil {
				t.Fatal(err)
			}
			want := soundTimes(t, in.Audio, straight)

			m := testManager(t, slow, "software")
			m.vodAhead, m.vodResume = 10*time.Second, 5*time.Second
			s, err := m.Start(context.Background(), spec)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { m.Stop(s.ID) })
			n := s.vod.Segments()
			got := make([][]byte, n)
			play := func(ks ...int) {
				t.Helper()
				for _, k := range ks {
					b, _, err := s.VODFile(context.Background(), fmt.Sprintf("v%05d.m4s", k))
					if err != nil {
						t.Fatalf("segment %d: %v", k, err)
					}
					got[k] = b
				}
			}
			soundRun := func(f func(r *vodRun) bool) func() bool {
				return func() bool {
					s.vod.mu.Lock()
					defer s.vod.mu.Unlock()
					return s.vod.soundRun != nil && f(s.vod.soundRun)
				}
			}
			play(0, 1)
			eventually(t, "the sound run never paused", soundRun(func(r *vodRun) bool { return r.paused }))
			// The sound is to go on once the player asks for the segment
			// before the one where the run paused.
			s.vod.mu.Lock()
			end := s.vod.soundRun.sound.soundUs(s.vod.soundRun.sound.end)
			next := s.vod.segmentAt(end)
			s.vod.resume = time.Duration(end-s.vod.bounds[next-1]+500_000) * time.Microsecond
			s.vod.mu.Unlock()
			if next < 3 {
				t.Fatalf("the run paused in segment %d", next)
			}
			// A seek past where it paused, and back: once the player is
			// near where it paused, the sound goes on from there.
			play(n-2, 2)
			for k := 3; k < next; k++ {
				play(k)
			}
			if !soundRun(func(r *vodRun) bool { return r.n == 3 && r.seg == next })() {
				t.Errorf("the sound did not go on at segment %d before the player got there", next)
			}
			// Then to the end, keeping 8 s behind the player.
			s.vod.mu.Lock()
			s.vod.keepSound = 8 * time.Second
			s.vod.mu.Unlock()
			for k := next; k < n; k++ {
				play(k)
			}
			if left, _ := filepath.Glob(filepath.Join(s.Dir, "s1-*.m4s")); len(left) != 0 {
				t.Errorf("the first sound run's pieces were kept: %v", left)
			}
			// Back to the start, whose sound was deleted.
			play(0, 1)
			for k, g := range soundTimes(t, in.Audio, got) {
				if fmt.Sprint(g) != fmt.Sprint(want[k]) {
					t.Errorf("segment %d's sound:\n got %v\nwant %v", k, g, want[k])
				}
			}
			for _, r := range s.vod.soundRuns {
				if r.n == 1 {
					t.Error("the first sound run is kept")
				}
			}
			// Left idle, the play lets go of its sound runs and their files.
			if !s.vod.suspendIdle(time.Now().Add(time.Hour), time.Minute) {
				t.Error("the idle play kept its sound runs")
			}
			eventually(t, "the sound runs' files were kept", func() bool {
				left, _ := filepath.Glob(filepath.Join(s.Dir, "s[0-9]*"))
				return len(left) == 0
			})
		})
	}
}

// The sound goes on from where a run stopped once, and only when no other
// run has or makes the sound past it; and a request takes its sound from a
// run that has it before one still making it.
func TestSoundGoesOnOnce(t *testing.T) {
	t.Parallel()
	sec := time.Second.Microseconds()
	// run's sound is whole from fromUs to endUs, file time, on a timescale
	// of 1000.
	run := func(n int, fromUs, endUs int64, paused bool) *vodRun {
		x := &soundIndex{scale: 1000, from: fromUs, end: endUs/1000 + vodTimeOffset*1000}
		x.samples = []soundSample{{dts: x.end - 32, dur: 32}}
		return &vodRun{n: n, paused: paused, done: make(chan struct{}), sound: x}
	}
	state := func(cur *vodRun, runs ...*vodRun) *vodState {
		return &vodState{bounds: []int64{0, 6 * sec, 12 * sec, 18 * sec, 24 * sec, 30 * sec, 60 * sec},
			soundRuns: runs, soundRun: cur, resume: 5 * time.Second}
	}
	// A run just started: its init segment isn't read yet, so its sound has
	// no timescale.
	started := func(n int, fromUs int64) *vodRun {
		return &vodRun{n: n, done: make(chan struct{}), sound: &soundIndex{from: fromUs}}
	}
	paused := run(1, 0, 14*sec, true)
	for _, c := range []struct {
		name string
		v    *vodState
		atUs int64
		next int
	}{
		{"the player is near where it paused", state(paused, paused), 10 * sec, 2},
		{"the player is not near yet", state(paused, paused), 8 * sec, -1},
		{"another run goes on from there", state(run(2, 10*sec, 10*sec, false), paused, run(2, 10*sec, 10*sec, false)), 10 * sec, -1},
		{"another run has only started there", state(started(2, 10*sec), paused, started(2, 10*sec)), 10 * sec, -1},
		{"a run from before a seek never made any", state(run(4, 50*sec, 52*sec, false), paused, started(3, 10*sec), run(4, 50*sec, 52*sec, false)), 10 * sec, 2},
		{"a run before a seek back has it", state(run(4, 50*sec, 52*sec, false), paused, run(3, 0, 40*sec, true), run(4, 50*sec, 52*sec, false)), 10 * sec, -1},
		{"the session's run is past a seek", state(run(4, 50*sec, 52*sec, false), paused, run(4, 50*sec, 52*sec, false)), 10 * sec, 2},
	} {
		// "another run goes on": the session's run is the one listed.
		if c.v.soundRun.n != 1 {
			c.v.soundRun = c.v.soundRuns[len(c.v.soundRuns)-1]
		}
		next, ok := c.v.goOnFromLocked(paused, c.atUs)
		if !ok {
			next = -1
		}
		if next != c.next {
			t.Errorf("%s: goes on from segment %d, want %d", c.name, next, c.next)
		}
	}
	// The session's run makes the sound from 5 s but hasn't reached 20 s;
	// a run from before has it.
	before, making := run(1, 0, 40*sec, true), run(2, 5*sec, 8*sec, false)
	v := state(making, before, making)
	if r := v.soundServingLocked(10*sec, (20+vodTimeOffset)*1000); r != before {
		t.Errorf("the sound is taken from run %d, want the one that has it", r.n)
	}
	// No run has the sound to 20 s, and the session's has paused.
	short, stopped := run(1, 0, 15*sec, true), run(2, 5*sec, 8*sec, true)
	if r := state(stopped, short, stopped).soundServingLocked(10*sec, (20+vodTimeOffset)*1000); r != nil {
		t.Errorf("run %d serves sound it neither has nor makes", r.n)
	}
}

// Two requests at the point where the sound goes on: the first starts the
// run that goes on, and the second finds that run before its init segment
// is read. The second takes its sound from the run that has it, as the
// first did, and the play's lock is let go of afterwards. Before, the
// second divided by the new run's timescale, still 0, and panicked with
// the lock held, so every later request of the play waited for good
// (2026-12-22).
func TestSoundWhileTheNextRunStarts(t *testing.T) {
	t.Parallel()
	sec := time.Second.Microseconds()
	x := &soundIndex{scale: 1000, end: (14 + vodTimeOffset) * 1000}
	x.samples = []soundSample{{dts: x.end - 32, dur: 32}}
	paused := &vodRun{n: 1, paused: true, done: make(chan struct{}), sound: x}
	started := &vodRun{n: 2, done: make(chan struct{}), sound: &soundIndex{from: 10 * sec}}
	v := &vodState{bounds: []int64{0, 6 * sec, 12 * sec, 18 * sec}, soundRuns: []*vodRun{paused, started}, soundRun: started, resume: 5 * time.Second}
	r, err := v.waitSound(t.Context(), 1, 10*sec, (12+vodTimeOffset)*1000)
	if err != nil {
		t.Fatal(err)
	}
	if r != paused {
		t.Errorf("the sound is taken from run %d, want the one that has it", r.n)
	}
	if v.mu.TryLock() {
		t.Error("the lock was let go of before the caller had opened the run's pieces")
	}
	v.mu.Unlock()
	if len(v.soundRuns) != 2 || v.soundRun != started {
		t.Errorf("%d sound runs, want the two there were", len(v.soundRuns))
	}
}

// A panic while a request looks for its sound, which the API recovers
// from, costs that request and not the play: the next one gets the lock.
// The panic is a division by a timescale of 0, which Go raises itself. One
// from a nil pointer reaches Go on Windows as an exception, which can take
// more of the goroutine's stack than Go keeps for one, and Go then ends the
// whole program.
func TestSoundLockIsLetGoOnAPanic(t *testing.T) {
	t.Parallel()
	noScale := &vodRun{done: make(chan struct{}), sound: &soundIndex{samples: []soundSample{{}}}}
	v := &vodState{soundRuns: []*vodRun{noScale}, soundRun: noScale}
	func() {
		defer func() {
			if got := fmt.Sprint(recover()); !strings.Contains(got, "divide by zero") {
				t.Fatalf("got %s, want the division's panic: the test needs another way to cause one", got)
			}
		}()
		_, _ = v.waitSound(t.Context(), 0, 0, 1)
	}()
	if !v.mu.TryLock() {
		t.Fatal("the play's lock is still held")
	}
	v.mu.Unlock()
}

// soundTimes is when each segment's sound samples are decoded, and for
// how long, by fragment.
func soundTimes(t *testing.T, audio uint32, segs [][]byte) [][]string {
	t.Helper()
	served := servedSamples(t, segs)
	out := make([][]string, len(segs))
	for _, s := range served[audio] {
		out[s.segment] = append(out[s.segment], fmt.Sprintf("%d:%d+%d", s.fragment, s.dts, s.dur))
	}
	return out
}

// A request that takes the session's lock after its sound run's ffmpeg has
// exited, before the session has read the run once more, takes its sound
// from that run and starts no other. Before, the run then neither made
// sound nor was known to have made the sound to the end, which only that
// read says, and a Windows runner started a second run for a segment of
// a converted play (TestPackagedPlaysMatchFFmpeg's "mkv late sound to
// eac3", 2026-12-20).
func TestSoundFromARunJustEnded(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	src := sampleFile(t, ffmpeg, "src.mkv", 20, "0,4,7.5,13,16", "aac", []string{"-itsoffset", "0.7"})
	spec := Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeRemux, BurnIn: -1,
		Video: VideoPlan{Codec: "h264", Copy: true, Width: 320, Height: 180},
		Audio: AudioPlan{Index: 1, Codec: "eac3", Channels: 2, Bitrate: 128_000, sourceRate: 48_000},
		VOD:   &VODOptions{DurationMs: 20000, Keyframes: fileKeyframes(t, ffmpeg, src), FrameRate: 24, VideoRange: "SDR", Bandwidth: 2_000_000, Codecs: "avc1.640015,ec-3"}}
	m := testManager(t, ffmpeg, "software")
	s, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(s.ID) })
	v := s.vod
	if v.packaging() == nil {
		t.Fatal("the packager did not take the play")
	}
	// The start's sound run converts the whole file, and the session reads
	// all it made.
	v.mu.Lock()
	ran := v.soundRun
	v.mu.Unlock()
	eventually(t, "the sound run read to its end", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return ran.finished() && ran.sound.finished
	})
	// The same run as a request finds it when it takes the lock first: its
	// pieces read while it ran, its ffmpeg exited, and not yet read that it
	// made the sound to the end. On Windows a read claims the playlist
	// (openPlaylist), so the one after the exit finds none and learns only
	// that; the playlist is removed here on every system, to test the same
	// thing everywhere.
	v.mu.Lock()
	_ = os.Remove(ran.path(v.s.Dir, ".m3u8"))
	sound := *ran.sound
	sound.finished = false
	ended := &vodRun{n: ran.n, seg: ran.seg, startUs: ran.startUs, cancel: func() {}, done: make(chan struct{}),
		init: ran.init, listed: ran.listed, plOffset: ran.plOffset, plLast: ran.plLast, sound: &sound}
	close(ended.done)
	v.soundRuns, v.soundRun = []*vodRun{ended}, ended
	got := v.soundServingLocked(0, math.MaxInt64)
	v.mu.Unlock()
	if got != ended {
		t.Errorf("the sound to the end, asked for once its run had ended: served by %v, want run %d", got, ended.n)
	}
	order := make([]int, v.Segments())
	for i := range order {
		order[i] = i
	}
	fetchAll(t, s, order)
	if v.runs != 1 {
		t.Errorf("%d ffmpeg runs, want 1", v.runs)
	}
}
