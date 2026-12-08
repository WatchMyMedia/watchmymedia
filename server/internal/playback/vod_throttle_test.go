package playback

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// runState reads the session's run under its lock.
func runState(s *Session) (paused bool, reached int64, pieces int) {
	s.vod.mu.Lock()
	defer s.vod.mu.Unlock()
	if r := s.vod.run; r != nil {
		paused, reached = r.paused, r.reached
	}
	return paused, reached, len(s.vod.pieces)
}

// pauseOnBoundary leaves session s as a run paused at the start of segment
// k leaves it: the pieces end there, and nothing after was made. The
// session's first run makes the whole file, because the test's window ahead
// is longer than the file, and its pieces from k on are dropped. A run the
// session pauses itself stops wherever ffmpeg has got to at one of its looks,
// which depends on the machine's speed; this state does not.
func pauseOnBoundary(t *testing.T, s *Session, k int) {
	t.Helper()
	v := s.vod
	v.waitStopped()
	v.mu.Lock()
	r := v.run
	v.mu.Unlock()
	v.refreshRun(r, true) // index its last pieces now, not at its watcher's next look
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := r.failed(); err != nil {
		t.Fatal(err)
	}
	at, tol := v.bounds[k], vodTolerance.Microseconds()
	kept := v.pieces[:0]
	for _, p := range v.pieces {
		if p.start >= at-tol {
			v.dropLocked(p)
			continue
		}
		kept = append(kept, p)
	}
	clear(v.pieces[len(kept):])
	v.pieces = kept
	if len(kept) == 0 || abs(float64(kept[len(kept)-1].end-at)) > float64(tol) {
		t.Fatalf("pieces do not end at segment %d's start, %d ms", k, at/1000)
	}
	r.paused, r.reached = true, kept[len(kept)-1].end
	v.joined = nil
}

// A paused run that goes on keeps converted audio continuous where the two
// runs meet. ffmpeg starts copied video at the keyframe at or before the
// seek and converted audio on the seek itself, up to half a second later
// (seekTarget). A run that went on at the boundary where the last one
// stopped therefore began its first piece without that half second of
// sound: a Google TV Streamer skipped 0.56 s of audio, and dropped a frame,
// at about half the points where a play's run went on (2026-12-07).
func TestVODContinuedRunKeepsTheAudio(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSample(t, ffmpeg, 60, "expr:eq(mod(n,144),0)")
	k := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog)
	st, _ := os.Stat(src)
	keys, err := k.Get(context.Background(), src, st.Size(), "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, codec := range []string{"aac", "eac3"} {
		t.Run(codec, func(t *testing.T) {
			m := testManager(t, ffmpeg, "software")
			m.vodAhead = time.Hour
			s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeAudio, BurnIn: -1,
				Video: VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}, Audio: AudioPlan{Index: 1, Codec: codec, Channels: 2},
				VOD: &VODOptions{DurationMs: 60_000, Keyframes: keys, FrameRate: 24}})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Stop(s.ID)
			if s.vod.Segments() != 10 {
				t.Fatalf("segments = %d, want one per keyframe", s.vod.Segments())
			}
			pauseOnBoundary(t, s, 5)
			order := make([]int, s.vod.Segments())
			for k := range order {
				order[k] = k
			}
			f, _ := fetchAll(t, s, order)
			s.vod.mu.Lock()
			runs := s.vod.runs
			s.vod.mu.Unlock()
			if runs != 2 {
				t.Fatalf("runs = %d; the paused run should have gone on once", runs)
			}
			pts, _ := packets(t, ffmpeg, f, "v:0")
			checkContinuous(t, pts, 0, 59.9)
			audio, _ := packets(t, ffmpeg, f, "a:0")
			sort.Float64s(audio)
			if len(audio) == 0 || audio[0] > vodTimeOffset+0.1 || audio[len(audio)-1] < vodTimeOffset+59.8 {
				t.Fatalf("audio runs %v .. %v", audio[0], audio[len(audio)-1])
			}
			for i := 1; i < len(audio); i++ {
				if d := audio[i] - audio[i-1]; d > 0.1 {
					t.Errorf("%.3f s without audio at %.3f s", d, audio[i-1]-vodTimeOffset)
				}
			}
		})
	}
}

// A run starts a segment early only where the pieces already made end at
// its segment's start, the video is copied and the audio converted.
func TestVODRunFrom(t *testing.T) {
	t.Parallel()
	const sec = int64(time.Second / time.Microsecond)
	bounds := []int64{0, 6 * sec, 12 * sec, 18 * sec, 24 * sec}
	made := func(from, to int, more ...*vodPiece) []*vodPiece {
		var ps []*vodPiece
		for k := from; k < to; k++ {
			ps = append(ps, &vodPiece{start: bounds[k], end: bounds[k+1]})
		}
		return append(ps, more...)
	}
	converted := Spec{Video: VideoPlan{Codec: "mpeg4", Copy: true}, Audio: AudioPlan{Codec: "aac"}}
	for _, c := range []struct {
		name    string
		spec    Spec
		pieces  []*vodPiece
		k, want int
	}{
		{"goes on where the pieces end", converted, made(0, 2), 2, 1},
		{"the pieces end a little early", converted, []*vodPiece{{start: 6 * sec, end: 12*sec - 20_000}}, 2, 1},
		{"the first segment", converted, nil, 0, 0},
		{"nothing made", converted, nil, 2, 2},
		{"a seek past the pieces", converted, made(0, 1), 2, 2},
		{"the segment already made", converted, made(0, 3), 2, 2},
		{"its first piece a frame late", converted, made(0, 2, &vodPiece{start: 12*sec + 40_000, end: 18 * sec}), 2, 2},
		{"copied audio", Spec{Video: VideoPlan{Codec: "mpeg4", Copy: true}, Audio: AudioPlan{Copy: true}}, made(0, 2), 2, 2},
		{"converted video", Spec{Video: VideoPlan{Codec: "h264"}, Audio: AudioPlan{Codec: "aac"}}, made(0, 2), 2, 2},
	} {
		v := &vodState{spec: c.spec, opts: VODOptions{FrameRate: 24}, bounds: bounds, pieces: c.pieces}
		if got := v.runFromLocked(c.k); got != c.want {
			t.Errorf("%s: a run for segment %d starts at %d, want %d", c.name, c.k, got, c.want)
		}
	}
}

// A run pauses once it is far enough ahead of the player and goes on as
// the player catches up, so playing to the end works across the pauses;
// a seek back drops the pieces far ahead of it.
func TestVODThrottle(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	ctx := context.Background()
	src := keyedSampleAt(t, ffmpeg, "24", 180, "0")
	m := testManager(t, ffmpeg, "software")
	m.vodAhead, m.vodResume = 30*time.Second, 12*time.Second
	spec := vodTranscodeSpec(src)
	spec.VOD.DurationMs = 180_000
	s, err := m.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	if s.vod.Segments() != 30 {
		t.Fatalf("segments = %d", s.vod.Segments())
	}

	// Segment 0 asked for (to 6 s): ffmpeg stops some 30 s past it.
	eventually(t, "the run did not pause", func() bool { p, _, _ := runState(s); return p && !s.vod.running() })
	_, reached, _ := runState(s)
	if reached < 36e6 || reached > 90e6 {
		t.Errorf("paused at %d ms, want a little past 36000", reached/1000)
	}

	// Playing on from there needs the run to go on, more than once.
	order := make([]int, 30)
	for k := range order {
		order[k] = k
	}
	f, _ := fetchAll(t, s, order)
	pts, _ := packets(t, ffmpeg, f, "v:0")
	checkContinuous(t, pts, 0, 179.9)
	if s.vod.runs < 2 {
		t.Errorf("runs = %d; the run should have gone on after its pause", s.vod.runs)
	}

	// A play that starts at 90 s pauses some 30 s on; a seek back to
	// 30 s drops what lies more than 30 s past it, all of that run's pieces.
	late := spec
	late.StartMs = 90_000
	s2, err := m.Start(ctx, late)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s2.ID)
	eventually(t, "the run at 90 s did not pause", func() bool { p, _, _ := runState(s2); return p && !s2.vod.running() })
	s2.vod.waitStopped()
	ahead := func() []string {
		s2.vod.mu.Lock()
		defer s2.vod.mu.Unlock()
		var out []string
		for _, p := range s2.vod.pieces {
			if p.run.n == 1 {
				out = append(out, p.file)
			}
		}
		return out
	}
	before := ahead()
	if len(before) == 0 {
		t.Fatal("the run at 90 s made no pieces")
	}
	const back = 5
	if _, _, err := s2.VODFile(ctx, fmt.Sprintf("v%05d.m4s", back)); err != nil {
		t.Fatal(err)
	}
	if left := ahead(); len(left) != 0 {
		t.Errorf("pieces past 66 s left after the seek back: %v", left)
	}
	for _, f := range before {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is still on disk", f)
		}
	}
	for k := back + 1; k < 30; k++ {
		if b, _, err := s2.VODFile(ctx, fmt.Sprintf("v%05d.m4s", k)); err != nil || len(b) == 0 {
			t.Fatalf("segment %d after the seek back: %v", k, err)
		}
	}
}
