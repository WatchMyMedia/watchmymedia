package playback

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// audioSpan is one audio packet of a joined file: when it starts and how
// long it lasts, in seconds.
type audioSpan struct{ pts, dur float64 }

// audioSpans are the joined file's audio packets in the order they are in
// the file, which is the order a player is sent them in.
func audioSpans(t *testing.T, ffmpeg, file string) []audioSpan {
	t.Helper()
	out, err := exec.Command(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "-v", "error", "-select_streams", "a:0",
		"-show_entries", "packet=pts_time,duration_time", "-of", "csv=p=0", file).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", file, err)
	}
	var spans []audioSpan
	for line := range strings.FieldsSeq(string(out)) {
		pts, dur, _ := strings.Cut(line, ",")
		p, err := strconv.ParseFloat(pts, 64)
		if err != nil {
			t.Fatalf("audio packet %q: %v", line, err)
		}
		d, err := strconv.ParseFloat(strings.TrimSuffix(dur, ","), 64)
		if err != nil {
			t.Fatalf("audio packet %q: %v", line, err)
		}
		spans = append(spans, audioSpan{p, d})
	}
	return spans
}

// checkAudioFollows fails unless the joined file's audio covers from..to,
// media time, with every packet starting where the one sent before it
// ends, to within a millisecond and a half: the server writes a run's
// start to the millisecond. A player plays the packets it is sent one after
// the other, so a packet that starts early is sound heard twice and one
// that starts late is sound skipped. checkCovered sorts the packets first
// and allows 100 ms, which shows neither.
func checkAudioFollows(t *testing.T, ffmpeg, file string, from, to float64) {
	t.Helper()
	spans := audioSpans(t, ffmpeg, file)
	if len(spans) == 0 {
		t.Fatal("no audio")
	}
	first, last := spans[0], spans[len(spans)-1]
	if first.pts-vodTimeOffset > from || last.pts+last.dur-vodTimeOffset < to {
		t.Errorf("audio runs %.3f .. %.3f s, want %.3f .. %.3f", first.pts-vodTimeOffset, last.pts+last.dur-vodTimeOffset, from, to)
	}
	for i := 1; i < len(spans); i++ {
		switch d := spans[i].pts - (spans[i-1].pts + spans[i-1].dur); {
		case d > 0.0015:
			t.Errorf("audio: %.0f ms skipped at %.3f s", d*1000, spans[i].pts-vodTimeOffset)
		case d < -0.0015:
			t.Errorf("audio: %.0f ms sent twice at %.3f s", -d*1000, spans[i].pts-vodTimeOffset)
		}
	}
}

// junctionSeconds is how long junctionSample is, and junctionAt where its
// runs meet: the start of its fourth segment of six seconds.
const (
	junctionSeconds = 42
	junctionAt      = 18
)

// junctionSample is an MKV with a keyframe every 2 s, as films bought or
// recorded from a streaming service have, with or without B-frames: with
// them ffmpeg backs a seek to a keyframe off to the keyframe before.
func junctionSample(t *testing.T, ffmpeg string, bframes int, audio string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "junction.mkv")
	cmd := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=320x180:rate=24:duration=%d", junctionSeconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:sample_rate=48000:duration=%d", junctionSeconds),
		"-map", "0:v", "-map", "1:a", "-c:v", "mpeg4", "-q:v", "5", "-bf", strconv.Itoa(bframes), "-g", "1000",
		"-force_key_frames", "expr:eq(mod(n,48),0)", "-c:a", audio, "-b:a", "192k", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	return out
}

// Where one run's pieces meet another's, the audio goes on without a gap
// and without a repeat, whether the video and the audio are copied or
// converted: a paused run going on, and a play taken back a segment into
// what another run made.
//
// A run used to start where the last one stopped unless the video was
// copied and the audio converted. With converted video and copied audio,
// in a film with B-frames and a keyframe every 2 s, each run's first piece
// then began with the 2 s of audio before it, and a Google TV Streamer
// repeated 2 s of dialogue every time the run went on, about every 86 s
// (2026-12-10). With both converted 50 to 85 ms were skipped instead, and
// with copied video and converted audio up to a frame of audio, 5 to 19 ms,
// was skipped or repeated, because each run cut its own audio frames.
//
// Its cases run beside each other and not beside the package's other
// tests: forty of them converting at once kept a run in TestVODThrottle
// from pausing within that test's five seconds on a Windows runner.
func TestVODRunJunctions(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	ctx := context.Background()
	for _, src := range []struct {
		name    string
		bframes int
		audio   string
		targets []string // what the audio is sent as
	}{
		{"b-frames", 2, "aac", []string{"copy", "aac", "eac3", "flac"}},
		{"b-frames, E-AC-3", 2, "eac3", []string{"copy"}},
		{"no b-frames", 0, "aac", []string{"copy", "aac", "eac3", "flac"}},
	} {
		path := junctionSample(t, ffmpeg, src.bframes, src.audio)
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		keys, err := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog).Get(ctx, path, st.Size(), "x")
		if err != nil {
			t.Fatal(err)
		}
		for _, video := range []string{"copy", "h264"} {
			for _, audio := range src.targets {
				spec := Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: path, BurnIn: -1, Mode: ModeTranscode,
					Video: VideoPlan{Codec: "h264", Width: 320, Height: 180},
					Audio: AudioPlan{Index: 1, Codec: audio, Channels: 2, sourceRate: 48_000},
					VOD:   &VODOptions{DurationMs: junctionSeconds * 1000, FrameRate: 24}}
				if audio == "copy" {
					spec.Audio = AudioPlan{Index: 1, Copy: true}
				}
				if video == "copy" {
					spec.Video = VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}
					spec.VOD.Keyframes = keys
					spec.Mode = ModeAudio
					if audio == "copy" {
						spec.Mode = ModeRemux
					}
				}
				start := func(t *testing.T, startMs int64) *Session {
					t.Helper()
					m := testManager(t, ffmpeg, "software")
					m.vodAhead = time.Hour
					spec := spec
					spec.StartMs = startMs
					s, err := m.Start(ctx, spec)
					if err != nil {
						t.Fatal(err)
					}
					// A run may still be converting: wait for the server to remove
					// its folder, or t.TempDir's cleanup races ffmpeg's last writes.
					t.Cleanup(func() { m.Stop(s.ID); waitRemoved(m) })
					return s
				}
				runs := func(s *Session) int {
					s.vod.mu.Lock()
					defer s.vod.mu.Unlock()
					return s.vod.runs
				}
				name := fmt.Sprintf("%s/video %s/audio %s", src.name, video, audio)

				// A run paused at junctionAt goes on as the player reaches it.
				t.Run(name+"/goes on", func(t *testing.T) {
					t.Parallel()
					s := start(t, 0)
					pauseOnBoundary(t, s, s.vod.segmentAt(junctionAt*1_000_000))
					order := make([]int, s.vod.Segments())
					for k := range order {
						order[k] = k
					}
					f, _ := fetchAll(t, s, order)
					if n := runs(s); n != 2 {
						t.Fatalf("%d runs, want the one that paused and the one that went on", n)
					}
					checkCovered(t, ffmpeg, f, "v:0", 0, junctionSeconds-0.1)
					checkAudioFollows(t, ffmpeg, f, 0.05, junctionSeconds-0.1)
				})

				// A play that starts at junctionAt, and is taken back a
				// segment once it has played a little: the run from there
				// plays into what the first one made.
				t.Run(name+"/taken back", func(t *testing.T) {
					t.Parallel()
					s := start(t, junctionAt*1000)
					at := s.vod.segmentAt(junctionAt * 1_000_000)
					for _, k := range []int{at, at + 1} {
						if _, _, err := s.VODFile(ctx, fmt.Sprintf("v%05d.m4s", k)); err != nil {
							t.Fatal(err)
						}
					}
					f, _ := fetchAll(t, s, []int{at - 1, at, at + 1, at + 2})
					if n := runs(s); n != 2 {
						t.Fatalf("%d runs, want the first and the one from the segment before", n)
					}
					from, to := float64(s.vod.bounds[at-1])/1e6, float64(s.vod.bounds[at+3])/1e6
					// A seek's first piece starts its converted audio up
					// to half a second in (seekTarget).
					checkAudioFollows(t, ffmpeg, f, from+0.6, to-0.2)
				})
			}
		}
	}
}

// Where runs meet at a keyframe that a frame of copied sound starts on, the
// sound goes on without a repeat or a gap. ffmpeg times sound it copies from
// Matroska, which stores whole milliseconds, by counting samples on from the
// run's first frame (av_rescale_delta), so runs that started at different
// frames time it up to a third of a millisecond apart. The sample's AAC
// frames are 21⅓ ms long, and one starts on every eighth second: at 24 s
// the run from the start of the file and a run from 18 s put that frame on
// either side of the keyframe, and so do a run from 18 s and one from 12 s.
//
// Where a run paused at 24 s went on from 18 s, the frame was in neither
// run's piece, and the player skipped 21 ms. A play started at 18 s and
// taken back a segment, once its first run had made up to 24 s, was sent
// the frame twice: TestVODRunJunctions did that now and then, when its first
// run happened to have stopped at 32 s (2026-12-15).
func TestVODRunJunctionsOnASoundFrame(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	ctx := context.Background()
	path := junctionSample(t, ffmpeg, 0, "aac")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog).Get(ctx, path, st.Size(), "x")
	if err != nil {
		t.Fatal(err)
	}
	const onFrame = 24 // seconds: a keyframe and a segment's start that an AAC frame starts on
	start := func(t *testing.T, startMs int64) *Session {
		t.Helper()
		m := testManager(t, ffmpeg, "software")
		m.vodAhead = time.Hour
		s, err := m.Start(ctx, Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: path, BurnIn: -1, Mode: ModeRemux, StartMs: startMs,
			Video: VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180},
			Audio: AudioPlan{Index: 1, Copy: true},
			VOD:   &VODOptions{DurationMs: junctionSeconds * 1000, FrameRate: 24, Keyframes: keys}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Stop(s.ID); waitRemoved(m) })
		return s
	}
	// sentAsRead fails unless segment k goes out over a connection as the
	// bytes the server reads for it: a joined piece's sound frames are
	// held in memory, not in a file.
	sentAsRead := func(t *testing.T, s *Session, k int, want []byte) {
		t.Helper()
		body, _, err := s.VODBody(ctx, fmt.Sprintf("v%05d.m4s", k))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = body.Close() }()
		var got bytes.Buffer
		if _, err := body.WriteTo(&got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want) {
			t.Fatalf("segment %d: %d bytes sent, %d read", k, got.Len(), len(want))
		}
	}

	t.Run("goes on", func(t *testing.T) {
		t.Parallel()
		s := start(t, 0)
		k := s.vod.segmentAt(onFrame * 1_000_000)
		pauseOnBoundary(t, s, k)
		order := make([]int, s.vod.Segments())
		for i := range order {
			order[i] = i
		}
		f, segs := fetchAll(t, s, order)
		checkAudioFollows(t, ffmpeg, f, 0.05, junctionSeconds-0.1)
		sentAsRead(t, s, k, segs[k])
	})

	t.Run("taken back", func(t *testing.T) {
		t.Parallel()
		s := start(t, 18_000)
		at, k := s.vod.segmentAt(18_000_000), s.vod.segmentAt(onFrame*1_000_000)
		if _, _, err := s.VODFile(ctx, fmt.Sprintf("v%05d.m4s", at)); err != nil {
			t.Fatal(err)
		}
		// The first run has made up to 24 s, and has stopped: the request
		// taken back starts a run of its own rather than letting it go on.
		pauseOnBoundary(t, s, k)
		s.vod.mu.Lock()
		s.vod.run.paused = false
		s.vod.mu.Unlock()
		f, segs := fetchAll(t, s, []int{at - 1, at, k, k + 1})
		from, to := float64(s.vod.bounds[at-1])/1e6, float64(s.vod.bounds[k+2])/1e6
		checkAudioFollows(t, ffmpeg, f, from+0.6, to-0.2)
		sentAsRead(t, s, k, segs[k])
	})
}

// A play's last segment is whole once its pieces reach where the video
// ends, whichever run made them. Copied video ends with its last frame, a
// little before the file's duration, so the last segment's pieces never
// reach the segment's end, and it was whole only when the session's run had
// made its last piece. A play started near the end and taken back a segment
// kept its first run's pieces of the last segment, as the run from the
// segment before made them again and dropped its copies. That run could not
// make the segment, nor could the run the server then started there, and
// the player was told the segment could not be made (2026-12-15).
func TestVODLastSegmentFromAnEarlierRun(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	ctx := context.Background()
	path := junctionSample(t, ffmpeg, 0, "aac")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog).Get(ctx, path, st.Size(), "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		mode  Mode
		video VideoPlan
		audio AudioPlan
	}{
		{"copied", ModeRemux, VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}, AudioPlan{Index: 1, Copy: true}},
		{"sound converted to aac", ModeAudio, VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}, AudioPlan{Index: 1, Codec: "aac", Channels: 2, sourceRate: 48_000}},
		{"sound converted to eac3", ModeAudio, VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}, AudioPlan{Index: 1, Codec: "eac3", Channels: 2, sourceRate: 48_000}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m := testManager(t, ffmpeg, "software")
			m.vodAhead = time.Hour
			spec := Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: path, BurnIn: -1, Mode: c.mode, StartMs: 30_000,
				Video: c.video, Audio: c.audio, VOD: &VODOptions{DurationMs: junctionSeconds * 1000, FrameRate: 24}}
			if c.video.Copy {
				spec.VOD.Keyframes = keys
			}
			s, err := m.Start(ctx, spec)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { m.Stop(s.ID); waitRemoved(m) })
			v := s.vod
			at, last := v.segmentAt(30_000_000), v.Segments()-1
			if at != last-1 {
				t.Fatalf("the play starts in segment %d of %d, want the one before the last", at, last)
			}
			if _, _, err := s.VODFile(ctx, fmt.Sprintf("v%05d.m4s", at)); err != nil {
				t.Fatal(err)
			}
			// The first run makes the rest of the file, the last segment's
			// pieces with it, and ends.
			v.waitStopped()
			v.mu.Lock()
			r := v.run
			v.mu.Unlock()
			v.refreshRun(r, true)
			f, _ := fetchAll(t, s, []int{at - 1, at, last})
			v.mu.Lock()
			n := v.runs
			v.mu.Unlock()
			if n != 2 {
				t.Fatalf("%d runs, want the first and the one from the segment before", n)
			}
			checkCovered(t, ffmpeg, f, "v:0", float64(v.bounds[at-1])/1e6, junctionSeconds-0.1)
		})
	}
}
