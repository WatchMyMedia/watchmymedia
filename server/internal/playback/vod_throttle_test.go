package playback

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// pausedAhead waits for s's run to have paused ahead of the player, for as
// long as the run goes on converting.
func pausedAhead(t *testing.T, s *Session, what string) {
	t.Helper()
	eventuallyWhile(t, what, func() int64 {
		var ms int64
		for _, r := range s.Preparation().Ranges {
			ms += r.EndMs - r.StartMs
		}
		return ms
	}, func() bool { p, _, _ := runState(s); return p && !s.vod.running() })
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
// its segment's start, whether the video and the audio are copied or
// converted.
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
	bothCopied := Spec{Video: VideoPlan{Codec: "mpeg4", Copy: true}, Audio: AudioPlan{Copy: true}}
	bothConverted := Spec{Video: VideoPlan{Codec: "h264"}, Audio: AudioPlan{Codec: "aac"}}
	videoConverted := Spec{Video: VideoPlan{Codec: "h264"}, Audio: AudioPlan{Copy: true}}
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
		// A run seeked to k made k's first piece with its audio from the
		// seek target on: it is no reason to start at k.
		{"a seeked run's first piece there", converted, made(0, 2, &vodPiece{start: 12 * sec, end: 18 * sec,
			run: &vodRun{startUs: 12 * sec, audioFrom: 12*sec + 438_000}}), 2, 1},
		{"a whole piece there", converted, made(0, 2, &vodPiece{start: 12 * sec, end: 18 * sec,
			run: &vodRun{startUs: 6 * sec, audioFrom: 6*sec + 438_000}}), 2, 2},
		{"both copied", bothCopied, made(0, 2), 2, 1},
		{"both copied, a seek past the pieces", bothCopied, made(0, 1), 2, 2},
		{"both copied, a seeked run's first piece there", bothCopied, made(0, 2, &vodPiece{start: 12 * sec, end: 18 * sec,
			run: &vodRun{startUs: 12 * sec, audioFrom: 12 * sec, ragged: true}}), 2, 1},
		{"both converted", bothConverted, made(0, 2), 2, 1},
		{"converted video, copied audio", videoConverted, made(0, 2), 2, 1},
		{"converted video, a seek past the pieces", videoConverted, made(0, 1), 2, 2},
		// A seeked run with converted video starts its first piece's audio
		// where ffmpeg seeked the file to, not where the piece before ends.
		{"converted video, a seeked run's first piece there", videoConverted, made(0, 2, &vodPiece{start: 12 * sec, end: 18 * sec,
			run: &vodRun{startUs: 12 * sec, audioFrom: 10 * sec, ragged: true}}), 2, 1},
		{"converted video, a seeked run's second piece there", videoConverted, made(0, 2, &vodPiece{start: 12 * sec, end: 18 * sec,
			run: &vodRun{startUs: 6 * sec, audioFrom: 4 * sec, ragged: true}}), 2, 2},
	} {
		v := &vodState{spec: c.spec, opts: VODOptions{FrameRate: 24}, bounds: bounds, pieces: c.pieces}
		if got := v.runFromLocked(c.k); got != c.want {
			t.Errorf("%s: a run for segment %d starts at %d, want %d", c.name, c.k, got, c.want)
		}
	}
}

// A copy run starts half way into the gap after its first keyframe, at most
// half a second in, and that keyframe is the segment's own unless a short
// gap follows it: then it is the latest one before, within ten seconds,
// with a long enough gap, or failing that the longest.
func TestVODSeekTarget(t *testing.T) {
	t.Parallel()
	const ms = int64(time.Millisecond / time.Microsecond)
	keys := []int64{0, 876 * ms, 900 * ms, // a frame after the second
		5_124 * ms, 6_000 * ms, 6_876 * ms, // 6 s: a long gap after it
		11_124 * ms, 12_000 * ms, 12_125 * ms, 13_000 * ms, // 12 s: a scene cut 3 frames on
		17_124 * ms, 18_000 * ms, 18_042 * ms, 18_167 * ms, 19_000 * ms, // 18 s: two in a row
		23_600 * ms, 24_000 * ms, 24_400 * ms, // 24 s: 400 ms, long enough at 60 fps only
		30_000 * ms, 32_000 * ms}
	for x := int64(32_200); x <= 42_000; x += 200 {
		keys = append(keys, x*ms) // 42 s: nothing but short gaps for ten seconds
	}
	keys = append(keys, 42_100*ms, 48_000*ms)
	bounds := []int64{0, 876 * ms, 6_000 * ms, 12_000 * ms, 18_000 * ms, 24_000 * ms, 30_000 * ms, 42_000 * ms, 48_000 * ms}
	copied := Spec{Video: VideoPlan{Codec: "hevc", Copy: true}, Audio: AudioPlan{Codec: "eac3"}}
	onFrames := Spec{Video: VideoPlan{Codec: "hevc", Copy: true}, Audio: AudioPlan{Codec: "eac3", sourceRate: 48_000}}
	for _, c := range []struct {
		name string
		spec Spec
		fps  float64
		k    int
		// failed are the keyframes runs have failed to start at, ms.
		failed     []int64
		from, want int64
	}{
		{"the first segment", copied, 24, 0, nil, 0, 0},
		{"back to the start of the file", copied, 24, 1, nil, 0, 0},
		{"a long gap", copied, 24, 2, nil, 6_000 * ms, 6_438 * ms},
		{"a short gap", copied, 24, 3, nil, 11_124 * ms, 11_562 * ms},
		{"two short gaps", copied, 24, 4, nil, 17_124 * ms, 17_562 * ms},
		{"400 ms at 24 fps", copied, 24, 5, nil, 19_000 * ms, 19_500 * ms},
		{"400 ms at 60 fps", copied, 60, 5, nil, 24_000 * ms, 24_200 * ms},
		{"half a second at most", copied, 24, 6, nil, 30_000 * ms, 30_500 * ms},
		{"no long gap within ten seconds", copied, 24, 7, nil, 41_800 * ms, 41_900 * ms},
		{"transcoded", Spec{Video: VideoPlan{Codec: "h264"}, Audio: AudioPlan{Codec: "aac"}}, 24, 3, nil, 12_000 * ms, 12_000 * ms},
		{"a run failed at the segment's keyframe", copied, 24, 2, []int64{6_000}, 5_124 * ms, 5_562 * ms},
		{"and at the one before", copied, 24, 2, []int64{6_000, 5_124}, 900 * ms, 1_400 * ms},
		{"a short gap, and a run failed before it", copied, 24, 3, []int64{11_124}, 6_876 * ms, 7_376 * ms},
		{"runs failed at every keyframe near", copied, 24, 6, []int64{30_000, 24_400, 24_000, 23_600}, 30_000 * ms, 30_500 * ms},
		// With the audio's sample rate known, the frame boundary before:
		// E-AC-3's frames are 32 ms at 48 kHz.
		{"on an audio frame", onFrames, 24, 2, nil, 6_000 * ms, 6_432 * ms},
		{"on an audio frame, half a second at most", onFrames, 24, 6, nil, 30_000 * ms, 30_496 * ms},
		// 24.2 s is 200 ms past the keyframe; the boundary before it,
		// 24.192 s, still clears ffmpeg's back-off.
		{"on an audio frame, a short gap", onFrames, 60, 5, nil, 24_000 * ms, 24_192 * ms},
	} {
		v := &vodState{spec: c.spec, opts: VODOptions{FrameRate: c.fps, Keyframes: keys}, bounds: bounds}
		for _, at := range c.failed {
			if v.noStart == nil {
				v.noStart = map[int64]bool{}
			}
			v.noStart[at*ms] = true
		}
		if from, got := v.seekTarget(c.k); from != c.from || got != c.want {
			t.Errorf("%s: segment %d's run starts at %d ms and seeks to %d ms, want %d and %d", c.name, c.k, from/ms, got/ms, c.from/ms, c.want/ms)
		}
	}
}

// bframedSample is keyedSample with B-frames, which makes ffmpeg back a
// seek in it off by 130 ms (seekTarget).
func bframedSample(t *testing.T, ffmpeg string, seconds int, keys string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "bframed.mkv")
	cmd := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=320x180:rate=24:duration=%d", seconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:sample_rate=48000:duration=%d", seconds),
		"-map", "0:v", "-map", "1:a", "-c:v", "mpeg4", "-q:v", "5", "-bf", "2", "-g", "1000", "-force_key_frames", keys,
		"-c:a", "aac", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	return out
}

// checkCovered fails unless the joined file's stream (v:0 or a:0) runs
// from..to, media time, give or take a few frames, with no gap longer
// than a few frames. B-frames move a piece's first presentation time a
// frame or two before its keyframe, which checkContinuous does not allow.
func checkCovered(t *testing.T, ffmpeg, f, stream string, from, to float64) {
	t.Helper()
	pts, _ := packets(t, ffmpeg, f, stream)
	sort.Float64s(pts)
	if len(pts) == 0 {
		t.Fatalf("%s: no packets", stream)
	}
	if pts[0] < vodTimeOffset+from-0.15 || pts[0] > vodTimeOffset+from+0.1 || pts[len(pts)-1] < vodTimeOffset+to-0.2 {
		t.Fatalf("%s runs %.3f .. %.3f, want %.3f .. %.3f", stream, pts[0], pts[len(pts)-1], vodTimeOffset+from, vodTimeOffset+to)
	}
	for i := 1; i < len(pts); i++ {
		if d := pts[i] - pts[i-1]; d > 0.1 {
			t.Errorf("%s: %.3f s missing at %.3f s", stream, d, pts[i-1]-vodTimeOffset)
		}
	}
}

// A keyframe a few frames after a segment's own, as at a scene cut, is no
// place for a run to start: seeked to the segment's keyframe, ffmpeg landed
// a keyframe early, the run's first piece had no audio, and ffmpeg could
// not write an E-AC-3 track into the init segment. The init it left had no
// mvex, which players refuse, and no start for the audio, so the audio of
// every piece the run made was placed by the file's start: a Google TV
// Streamer froze, video buffered and no sound, at each such run (2026-12-10).
func TestVODShortGapAfterKeyframe(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := bframedSample(t, ffmpeg, 60, "expr:eq(mod(n,144),0)+eq(mod(n,144),3)")
	k := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog)
	st, _ := os.Stat(src)
	keys, err := k.Get(context.Background(), src, st.Size(), "x")
	if err != nil {
		t.Fatal(err)
	}
	start := func(t *testing.T, startMs int64) *Session {
		m := testManager(t, ffmpeg, "software")
		m.vodAhead = time.Hour
		s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeAudio, BurnIn: -1, StartMs: startMs,
			Video: VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}, Audio: AudioPlan{Index: 1, Codec: "eac3", Channels: 2},
			VOD: &VODOptions{DurationMs: 60_000, Keyframes: keys, FrameRate: 24}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Stop(s.ID) })
		if s.vod.Segments() != 10 {
			t.Fatalf("segments = %d, want one per 6 s", s.vod.Segments())
		}
		return s
	}
	t.Run("seek", func(t *testing.T) {
		t.Parallel()
		s := start(t, 30_000)
		order := []int{5, 6, 7, 8, 9}
		f, _ := fetchAll(t, s, order)
		checkCovered(t, ffmpeg, f, "v:0", 30, 60)
		checkCovered(t, ffmpeg, f, "a:0", 30, 60)
	})
	t.Run("goes on", func(t *testing.T) {
		t.Parallel()
		s := start(t, 0)
		pauseOnBoundary(t, s, 5)
		order := make([]int, s.vod.Segments())
		for k := range order {
			order[k] = k
		}
		f, _ := fetchAll(t, s, order)
		checkCovered(t, ffmpeg, f, "v:0", 0, 60)
		checkCovered(t, ffmpeg, f, "a:0", 0, 60)
	})
}

// unlistKeyframes takes keyframes out of an MKV's Cues index and leaves the
// frames as they are: the CuePoint of each time drop picks, in milliseconds,
// becomes a Void element of the same size. Files muxed from a stream whose
// container marked only some of its keyframes are like that: the index
// lists one every two seconds, and ffmpeg finds the others, at scene cuts,
// in the video itself.
func unlistKeyframes(t *testing.T, path string, drop func(ms int64) bool) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.LastIndex(b, []byte{0x1C, 0x53, 0xBB, 0x6B})
	if at < 0 {
		t.Fatal("no Cues index")
	}
	cues, err := readElem(bytes.NewReader(b[at:]))
	if err != nil || cues.id != mkvCues || cues.size < 0 || int64(at)+cues.dataStart+cues.size > int64(len(b)) {
		t.Fatalf("Cues index not read: %v", err)
	}
	body := b[int64(at)+cues.dataStart : int64(at)+cues.dataStart+cues.size]
	elems, bodies, err := children(body)
	if err != nil {
		t.Fatal(err)
	}
	dropped, next := 0, int64(0)
	for i, e := range elems {
		id := next // an element's ID starts where the one before it ended
		next = e.dataStart + e.size
		if e.id != mkvCuePoint {
			continue
		}
		ks, kb, err := children(bodies[i])
		if err != nil {
			t.Fatal(err)
		}
		for j, k := range ks {
			if k.id == mkvCueTime && drop(mkvUint(kb[j])) {
				body[id] = 0xEC // Void
				dropped++
			}
		}
	}
	if dropped == 0 {
		t.Fatal("no keyframe taken out of the Cues index")
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A keyframe the file's index does not list, a few frames after one it
// does, cuts a run's first piece short like a listed one (see
// TestVODShortGapAfterKeyframe), but the session cannot know to start
// elsewhere: ffmpeg cut the piece before the converted audio began, left
// the init segment unfinished, and the play failed with "unusable init
// segment" every time it was resumed there. A streaming service's episode
// in an MKV, with Boost dialogue on, did at 24:44 and wherever a paused run
// went on at such a keyframe (2026-12-10). The run starts again from the
// keyframe before.
func TestVODUnlistedKeyframeAfterStart(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := bframedSample(t, ffmpeg, 60, "expr:eq(mod(n,144),0)+eq(n,723)")
	unlistKeyframes(t, src, func(ms int64) bool { return ms%6000 != 0 })
	k := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog)
	st, _ := os.Stat(src)
	keys, err := k.Get(context.Background(), src, st.Size(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 10 {
		t.Fatalf("the index lists %d keyframes, want the 10 six seconds apart: %v", len(keys), keys)
	}
	start := func(t *testing.T, startMs int64) *Session {
		m := testManager(t, ffmpeg, "software")
		m.vodAhead = time.Hour
		s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeAudio, BurnIn: -1, StartMs: startMs,
			Video: VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}, Audio: AudioPlan{Index: 1, Codec: "eac3", Channels: 2, sourceRate: 48_000},
			VOD: &VODOptions{DurationMs: 60_000, Keyframes: keys, FrameRate: 24}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Stop(s.ID) })
		return s
	}
	t.Run("seek", func(t *testing.T) {
		t.Parallel()
		s := start(t, 30_000)
		f, _ := fetchAll(t, s, []int{5, 6, 7, 8, 9})
		checkCovered(t, ffmpeg, f, "v:0", 30, 60)
		checkCovered(t, ffmpeg, f, "a:0", 30, 60)
	})
	t.Run("goes on", func(t *testing.T) {
		t.Parallel()
		s := start(t, 0)
		// Paused a segment past the keyframe, so the run that goes on
		// starts at it (runFromLocked).
		pauseOnBoundary(t, s, 6)
		order := make([]int, s.vod.Segments())
		for k := range order {
			order[k] = k
		}
		f, _ := fetchAll(t, s, order)
		checkCovered(t, ffmpeg, f, "v:0", 0, 60)
		checkCovered(t, ffmpeg, f, "a:0", 0, 60)
		checkAudioFollows(t, ffmpeg, f, 0.05, 59.9)
	})
}

// A run started at a keyframe with another one frame before it, as at a
// scene cut, counts its pieces from the keyframe it started at. Taken for
// the one a frame earlier, every piece it made sat a frame early, too far
// from the segments' starts for any segment to be found, and a request
// for the segment failed with "could not be made" however often it was
// tried. A UHD film failed that way twice in an evening, on its Google TV
// Streamer and again when the play was started afresh there (2026-12-15).
//
// Here each segment's keyframe has a scene cut 11 frames on, too soon for
// a run to start at (seekTarget), so runs start 21 frames before, at a
// keyframe with another a frame before it. A packaged play makes no runs
// of the picture, but its segments start at the same keyframes, and its
// sound runs start beside them.
func TestVODRunStartsBesideAKeyframe(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	keyed := "expr:eq(mod(n,144),0)+eq(mod(n,144),11)+eq(mod(n,144),122)+eq(mod(n,144),123)"
	for _, c := range []struct {
		name  string
		src   func(t *testing.T) string
		video string
		fps   float64
		// packaged is set for a file the server packages itself.
		packaged bool
	}{
		{"ffmpeg's runs", func(t *testing.T) string { return bframedSample(t, ffmpeg, 60, keyed) }, "mpeg4", 24, false},
		{"packaged", func(t *testing.T) string { return h264Sample(t, ffmpeg, "src.mkv", 60, keyed, "aac") }, "h264", 24000.0 / 1001, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := c.src(t)
			keys := fileKeyframes(t, ffmpeg, src)
			start := func(t *testing.T, k int) *Session {
				m := testManager(t, ffmpeg, "software")
				m.vodAhead = time.Hour
				startMs := copyPlan(keys, 60_000_000, vodSegmentSeconds*1e6)[k]/1000 + 1
				s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeAudio, BurnIn: -1, StartMs: startMs,
					Video: VideoPlan{Codec: c.video, Copy: true, Width: 320, Height: 180}, Audio: AudioPlan{Index: 1, Codec: "eac3", Channels: 2, sourceRate: 48_000},
					VOD: &VODOptions{DurationMs: 60_000, Keyframes: keys, FrameRate: c.fps}})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { m.Stop(s.ID) })
				if s.vod.Segments() != 10 {
					t.Fatalf("segments = %d, want one per 6 s", s.vod.Segments())
				}
				if packaged := s.vod.packaging() != nil; packaged != c.packaged {
					t.Fatalf("packaged = %v, want %v", packaged, c.packaged)
				}
				// The layout the test is for: segment 5's run starts before
				// it, a frame after another keyframe.
				from, _ := s.vod.seekTarget(5)
				i, _ := slices.BinarySearch(keys, from)
				if from >= s.vod.bounds[5] || i == 0 || from-keys[i-1] > 50_000 {
					t.Fatalf("segment 5's run starts at %d µs, not a frame after another keyframe", from)
				}
				return s
			}
			t.Run("seek", func(t *testing.T) {
				t.Parallel()
				s := start(t, 5)
				f, _ := fetchAll(t, s, []int{5, 6, 7, 8, 9})
				at := float64(s.vod.bounds[5]) / 1e6
				checkCovered(t, ffmpeg, f, "v:0", at, 59.9)
				checkCovered(t, ffmpeg, f, "a:0", at, 59.9)
			})
			t.Run("goes on", func(t *testing.T) {
				t.Parallel()
				s := start(t, 0)
				if !c.packaged {
					// The run that goes on starts a segment early
					// (runFromLocked), and a short gap after that segment's
					// keyframe moves it earlier still.
					pauseOnBoundary(t, s, 6)
				}
				order := make([]int, s.vod.Segments())
				for k := range order {
					order[k] = k
				}
				f, _ := fetchAll(t, s, order)
				checkCovered(t, ffmpeg, f, "v:0", 0, 59.9)
				checkCovered(t, ffmpeg, f, "a:0", 0, 59.9)
				checkAudioFollows(t, ffmpeg, f, 0.05, 59.9)
			})
		})
	}
}

// A seeked run's first piece has audio only from the seek target on. Once
// the player plays into it from the segment before, another run's whole
// copy takes its place, or the player skips the missing half second.
func TestVODWholePieceReplacesPartial(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	t.Parallel()
	src := keyedSample(t, ffmpeg, 60, "expr:eq(mod(n,144),0)")
	k := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog)
	st, _ := os.Stat(src)
	keys, err := k.Get(context.Background(), src, st.Size(), "x")
	if err != nil {
		t.Fatal(err)
	}
	m := testManager(t, ffmpeg, "software")
	m.vodAhead = time.Hour
	s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeAudio, BurnIn: -1, StartMs: 30_000,
		Video: VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}, Audio: AudioPlan{Index: 1, Codec: "eac3", Channels: 2},
		VOD: &VODOptions{DurationMs: 60_000, Keyframes: keys, FrameRate: 24}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	if s.vod.Segments() != 10 {
		t.Fatalf("segments = %d, want one per keyframe", s.vod.Segments())
	}
	ctx := context.Background()
	if _, _, err := s.VODFile(ctx, "v00005.m4s"); err != nil {
		t.Fatal(err)
	}
	s.vod.mu.Lock()
	first := s.vod.run
	s.vod.mu.Unlock()
	// The player goes back a segment: a run from there makes segment 5 again.
	if _, _, err := s.VODFile(ctx, "v00004.m4s"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "segment 5 was not made again", func() bool {
		s.vod.mu.Lock()
		defer s.vod.mu.Unlock()
		for _, p := range s.vod.pieces {
			if p.start == s.vod.bounds[5] {
				return p.run != first
			}
		}
		return false
	})
	f, _ := fetchAll(t, s, []int{4, 5, 6})
	pts, _ := packets(t, ffmpeg, f, "v:0")
	checkContinuous(t, pts, 24, 41.9)
	// Segment 4 is a seek's: its audio starts half a second in.
	checkCovered(t, ffmpeg, f, "a:0", 24.5, 42)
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
	pausedAhead(t, s, "the run did not pause")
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
	pausedAhead(t, s2, "the run at 90 s did not pause")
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
