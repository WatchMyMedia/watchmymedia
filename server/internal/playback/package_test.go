package playback

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// servedSample is one sample of a served segment, as a player reads it:
// its track, decode time, duration, composition offset, whether it is a
// sync sample, and its size and bytes' hash.
type servedSample struct {
	track    uint32
	dts      int64
	dur      uint32
	cto      int32
	sync     bool
	size     uint32
	hash     [8]byte
	segment  int
	fragment int
}

func (s servedSample) String() string {
	return fmt.Sprintf("track %d seg %d frag %d dts %d dur %d cto %d sync %v size %d", s.track, s.segment, s.fragment, s.dts, s.dur, s.cto, s.sync, s.size)
}

// servedSamples reads every sample of the segments, by track.
func servedSamples(t *testing.T, segs [][]byte) map[uint32][]servedSample {
	t.Helper()
	out := map[uint32][]servedSample{}
	for k, seg := range segs {
		top, err := mp4Boxes(seg, 0, len(seg))
		if err != nil {
			t.Fatalf("segment %d: %v", k, err)
		}
		frag := 0
		for i, moof := range top {
			if moof.typ != "moof" {
				continue
			}
			if i+1 >= len(top) || top[i+1].typ != "mdat" {
				t.Fatalf("segment %d: moof without its mdat", k)
			}
			kids, err := mp4Boxes(seg, moof.body, moof.end)
			if err != nil {
				t.Fatal(err)
			}
			for _, traf := range kids {
				if traf.typ != "traf" {
					continue
				}
				tr, err := parseTraf(seg, traf, moof, top[i+1])
				if err != nil {
					t.Fatalf("segment %d: %v", k, err)
				}
				for _, s := range tr.samples {
					h := sha256.Sum256(seg[s.at : s.at+int(s.size)])
					out[tr.id] = append(out[tr.id], servedSample{
						track: tr.id, dts: s.dts, dur: s.dur, cto: s.cto, sync: s.flags&0x10000 == 0,
						size: s.size, hash: [8]byte(h[:8]), segment: k, fragment: frag,
					})
				}
			}
			frag++
		}
	}
	return out
}

// mp4Sample makes an MP4 (or another container by out's extension) of an
// H.264 picture with B-frames and the sound codec given, keyframes where
// keys says.
func h264Sample(t *testing.T, ffmpeg, out string, seconds int, keys, audio string, extra ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), out)
	args := []string{"-v", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=320x180:rate=24000/1001:duration=%d", seconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:sample_rate=48000:duration=%d", seconds),
		"-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-preset", "veryfast", "-bf", "3", "-g", "1000",
		"-force_key_frames", keys, "-c:a", audio}
	args = append(args, extra...)
	if b, err := exec.Command(ffmpeg, append(args, path)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	return path
}

// fileKeyframes waits for the keyframe index of the file.
func fileKeyframes(t *testing.T, ffmpeg, path string) []int64 {
	t.Helper()
	k := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", testLog)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys []int64
	eventually(t, "no keyframe index", func() bool {
		keys, err = k.Get(context.Background(), path, st.Size(), "x")
		return !errors.Is(err, ErrKeyframesPending)
	})
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// playAll plays the file through a session of m and returns its init
// segment and every segment, in order.
func playAll(t *testing.T, m *Manager, spec Spec) (*Session, []byte, [][]byte) {
	t.Helper()
	s, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(s.ID) })
	order := make([]int, s.vod.Segments())
	for i := range order {
		order[i] = i
	}
	_, segs := fetchAll(t, s, order)
	init, _, err := s.VODFile(context.Background(), VODInit)
	if err != nil {
		t.Fatal(err)
	}
	return s, init, segs
}

// A copied play the packager serves gives the player what ffmpeg's runs
// give it: the same init segment, and in every segment the same samples
// with the same times, flags and bytes, in the same fragments. It starts
// no ffmpeg run and leaves nothing on disk but the init segment. With the
// sound converted, ffmpeg converts the sound alone, in one run, and the
// packager puts it beside the file's video as ffmpeg's runs do.
func TestPackagedPlaysMatchFFmpeg(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	hevc := []string{"-c:v", "libx265", "-x265-params", "log-level=error", "-tag:v", "hvc1"}
	// Lossless frames of noise: fragments over fragmentMaxBytes, cut for
	// Samsung's player.
	// No scene cuts: ffmpeg's parser would make keyframes of the I-frames
	// they add, which a Matroska file's blocks don't mark.
	large := []string{"-qp", "0", "-x264-params", "scenecut=0", "-vf", "noise=alls=90:allf=t"}
	for _, c := range []struct {
		name, file, video, audio string
		extra                    []string
		codecs                   string
		// separate asks for the picture and the sound apart, as Cast does.
		separate bool
		// convert is the codec the sound is converted to.
		convert string
	}{
		{"mp4 aac", "src.mp4", "h264", "aac", nil, "avc1.640015,mp4a.40.2", false, ""},
		{"mp4 ac3", "src.mp4", "h264", "ac3", nil, "avc1.640015,ac-3", false, ""},
		{"mp4 eac3", "src.mp4", "h264", "eac3", nil, "avc1.640015,ec-3", false, ""},
		// 24000/1001 fps in 1/600 s: frames of 25 and 26 ticks.
		{"mov 600", "src.mov", "h264", "aac", []string{"-video_track_timescale", "600"}, "avc1.640015,mp4a.40.2", false, ""},
		{"m4v faststart", "src.m4v", "h264", "aac", []string{"-movflags", "+faststart"}, "avc1.640015,mp4a.40.2", false, ""},
		{"mp4 large fragments", "src.mp4", "h264", "aac", large, "avc1.f4000d,mp4a.40.2", false, ""},
		// x265's open GOPs: frames after a keyframe shown before it.
		{"mp4 hevc", "src.mp4", "hevc", "ac3", hevc, "hvc1.1.6.L60.B0,ac-3", false, ""},
		{"mp4 cast", "src.mp4", "h264", "aac", nil, "avc1.640015,mp4a.40.2", true, ""},
		{"mkv aac", "src.mkv", "h264", "aac", nil, "avc1.640015,mp4a.40.2", false, ""},
		{"mkv ac3", "src.mkv", "h264", "ac3", nil, "avc1.640015,ac-3", false, ""},
		{"mkv eac3", "src.mkv", "h264", "eac3", nil, "avc1.640015,ec-3", false, ""},
		{"mkv large fragments", "src.mkv", "h264", "aac", large, "avc1.f4000d,mp4a.40.2", false, ""},
		{"mkv hevc", "src.mkv", "hevc", "ac3", hevc[:4], "hvc1.1.6.L60.B0,ac-3", false, ""},
		{"mkv cast", "src.mkv", "h264", "aac", nil, "avc1.640015,mp4a.40.2", true, ""},
		{"mp4 to aac", "src.mp4", "h264", "eac3", nil, "avc1.640015,mp4a.40.2", false, "aac"},
		{"mov 600 to eac3", "src.mov", "h264", "aac", []string{"-video_track_timescale", "600"}, "avc1.640015,ec-3", false, "eac3"},
		{"mp4 cast to aac", "src.mp4", "h264", "ac3", nil, "avc1.640015,mp4a.40.2", true, "aac"},
		{"mkv to aac", "src.mkv", "h264", "ac3", nil, "avc1.640015,mp4a.40.2", false, "aac"},
		// A sound the packager can't copy, converted.
		{"mkv flac to eac3", "src.mkv", "h264", "flac", nil, "avc1.640015,ec-3", false, "eac3"},
		{"mkv hevc to aac", "src.mkv", "hevc", "aac", hevc[:4], "hvc1.1.6.L60.B0,mp4a.40.2", false, "aac"},
		{"mkv cast to aac", "src.mkv", "h264", "eac3", nil, "avc1.640015,mp4a.40.2", true, "aac"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := h264Sample(t, ffmpeg, c.file, 20, "0,4,7.5,13,16", c.audio, c.extra...)
			keys := fileKeyframes(t, ffmpeg, src)
			spec := Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeRemux, BurnIn: -1,
				Video: VideoPlan{Codec: c.video, Copy: true, Width: 320, Height: 180}, Audio: AudioPlan{Index: 1, Codec: c.audio, Copy: true},
				VOD: &VODOptions{DurationMs: 20000, Keyframes: keys, FrameRate: 24, VideoRange: "SDR", Bandwidth: 2_000_000, Codecs: c.codecs, SeparateAudio: c.separate}}
			if c.convert != "" {
				spec.Audio = AudioPlan{Index: 1, Codec: c.convert, Channels: 2, Bitrate: 128_000, sourceRate: 48_000}
			}
			ffm := testManager(t, ffmpeg, "software")
			ffm.noPackager = true
			_, wantInit, want := playAll(t, ffm, spec)
			s, gotInit, got := playAll(t, testManager(t, ffmpeg, "software"), spec)
			if s.vod.packaging() == nil {
				t.Fatal("the packager did not take the play")
			}
			if runs := map[bool]int{false: 0, true: 1}[c.convert != ""]; s.vod.runs != runs {
				t.Errorf("%d ffmpeg runs, want %d", s.vod.runs, runs)
			}
			if !bytes.Equal(gotInit, wantInit) {
				t.Error("the init segments differ")
			}
			served := servedSamples(t, got)
			// A Matroska file's times are whole milliseconds, which ffmpeg
			// turns into its own a tick of them apart from the packager's
			// at a fragment's start (the sound's within the rounding): see
			// mkvReader.
			mkv := filepath.Ext(src) == ".mkv"
			frame := map[string]int64{"aac": 1024, "ac3": 1536, "eac3": 1536}[c.audio]
			// ffmpeg's converted sound is on its grid already.
			grid := mkv && c.convert == ""
			var fuzz map[uint32]int64
			if mkv {
				fuzz = msTicks(t, gotInit)
			}
			if grid {
				checkSoundGrid(t, gotInit, served, frame)
			}
			compareServed(t, servedSamples(t, want), served, fuzz)
			checkPresentation(t, ffmpeg, src, gotInit, served)
			if c.separate {
				_, wantSound := soundSegments(t, ffm, spec)
				soundInit, gotSound := soundSegments(t, testManager(t, ffmpeg, "software"), spec)
				served := servedSamples(t, gotSound)
				if mkv {
					fuzz = msTicks(t, soundInit)
				}
				if grid {
					checkSoundGrid(t, soundInit, served, frame)
				}
				compareServed(t, servedSamples(t, wantSound), served, fuzz)
			}
			if strings.HasSuffix(c.name, "large fragments") && !hasCut(t, got) {
				t.Error("no fragment was cut: the sample is too small for the test")
			}
			left, _ := filepath.Glob(filepath.Join(s.Dir, "r*.m4s"))
			if len(left) != 0 {
				t.Errorf("pieces on disk: %v", left)
			}
		})
	}
}

// compareServed fails where the packaged samples differ from ffmpeg's,
// but for the composition offset of a fragment's first sample: ffmpeg's
// muxer writes that sample with its track's first offset, whatever the
// file says, which moves a keyframe that follows its leading frames (an
// open GOP, or B-frames after it) onto one of theirs. The packager keeps
// the file's offset, which checkPresentation holds it to. fuzz is how many
// ticks of each track a decode time, duration or presentation time may
// be from ffmpeg's.
func compareServed(t *testing.T, want, got map[uint32][]servedSample, fuzz map[uint32]int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d tracks, want %d", len(got), len(want))
	}
	for id, w := range want {
		g := got[id]
		if len(g) != len(w) {
			t.Errorf("track %d: %d samples, want %d", id, len(g), len(w))
		}
		bad := 0
		for i := range min(len(g), len(w)) {
			a, b := g[i], w[i]
			if i == 0 || b.fragment != w[i-1].fragment || b.segment != w[i-1].segment {
				a.cto = b.cto
			}
			if f := fuzz[id]; abs64(a.dts-b.dts) <= f && abs64(int64(a.dur)-int64(b.dur)) <= 2*f &&
				abs64(a.dts+int64(a.cto)-b.dts-int64(b.cto)) <= f {
				a.dts, a.dur, a.cto = b.dts, b.dur, b.cto
				// A sample that close to where a fragment is cut may
				// fall on either side of it.
				if abs64(int64(a.fragment)-int64(b.fragment)) == 1 {
					a.fragment = b.fragment
				}
			}
			if a != b {
				if bad++; bad <= 5 {
					t.Errorf("track %d sample %d:\n got %v\nwant %v", id, i, g[i], w[i])
				}
			}
		}
		if bad > 5 {
			t.Errorf("track %d: %d samples differ", id, bad)
		}
	}
}

// checkPresentation fails unless every video sample served is presented
// when the file says, as ffprobe reads it, each at a time of its own.
func checkPresentation(t *testing.T, ffmpeg, src string, init []byte, served map[uint32][]servedSample) {
	t.Helper()
	out, err := exec.Command(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=time_base:packet=pts", "-of", "csv=p=0", src).Output()
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(out))
	var den int64
	var pts []int64
	for _, l := range lines {
		if num, d, ok := strings.Cut(l, "/"); ok && num == "1" {
			den, _ = strconv.ParseInt(d, 10, 64)
			continue
		}
		v, err := strconv.ParseInt(strings.TrimSuffix(l, ","), 10, 64)
		if err != nil {
			t.Fatalf("ffprobe line %q", l)
		}
		pts = append(pts, v)
	}
	in, err := parseInit(init)
	if err != nil {
		t.Fatal(err)
	}
	scale := int64(in.Tracks[in.Video].Timescale)
	if den == 0 || scale%den != 0 {
		t.Fatalf("time base 1/%d, served timescale %d", den, scale)
	}
	video := served[in.Video]
	if len(video) != len(pts) {
		t.Fatalf("%d video samples served, the file has %d", len(video), len(pts))
	}
	seen := map[int64]bool{}
	for i, s := range video {
		want := pts[i]*(scale/den) + vodTimeOffset*scale
		if got := s.dts + int64(s.cto); got != want || seen[got] {
			t.Fatalf("video sample %d presented at %d, the file says %d (or another sample is shown then)", i, got, want)
		}
		seen[s.dts+int64(s.cto)] = true
	}
}

// soundSegments plays the file through a session of m and returns the
// sound's init segment, and the sound of every segment, asked for apart.
func soundSegments(t *testing.T, m *Manager, spec Spec) ([]byte, [][]byte) {
	t.Helper()
	s, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(s.ID) })
	init, _, err := s.VODFile(context.Background(), VODAudioInit)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for k := range s.vod.Segments() {
		b, _, err := s.VODFile(context.Background(), fmt.Sprintf("a%05d.m4s", k))
		if err != nil {
			t.Fatalf("sound of segment %d: %v", k, err)
		}
		out = append(out, b)
	}
	return init, out
}

// hasCut reports whether a segment holds more fragments than keyframes.
func hasCut(t *testing.T, segs [][]byte) bool {
	t.Helper()
	for _, seg := range segs {
		top, err := mp4Boxes(seg, 0, len(seg))
		if err != nil {
			t.Fatal(err)
		}
		moofs, keys := 0, 0
		for _, x := range top {
			if x.typ == "moof" {
				moofs++
			}
		}
		for _, ss := range servedSamples(t, [][]byte{seg}) {
			for _, s := range ss {
				if s.sync && s.track == 1 {
					keys++
				}
			}
		}
		if moofs > keys {
			return true
		}
	}
	return false
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// msTicks is a millisecond in each of the init's tracks' timescales.
func msTicks(t *testing.T, init []byte) map[uint32]int64 {
	t.Helper()
	in, err := parseInit(init)
	if err != nil {
		t.Fatal(err)
	}
	out := map[uint32]int64{}
	for id, tr := range in.Tracks {
		out[id] = int64(tr.Timescale) / 1000
	}
	return out
}

// checkSoundGrid fails unless the sound's samples follow each other a
// whole frame apart, as the encoder wrote them.
func checkSoundGrid(t *testing.T, init []byte, served map[uint32][]servedSample, frame int64) {
	t.Helper()
	in, err := parseInit(init)
	if err != nil {
		t.Fatal(err)
	}
	sound := served[in.Audio]
	for i := 1; i < len(sound); i++ {
		if d := sound[i].dts - sound[i-1].dts; d != frame || int64(sound[i-1].dur) != frame {
			t.Fatalf("sound sample %d at %d, %d after the one before, which lasts %d: want %d", i, sound[i].dts, d, sound[i-1].dur, frame)
		}
	}
}
