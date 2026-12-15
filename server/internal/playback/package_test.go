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
	return fmt.Sprintf("track %d seg %d dts %d dur %d cto %d sync %v size %d", s.track, s.segment, s.dts, s.dur, s.cto, s.sync, s.size)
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
// no ffmpeg run and leaves nothing on disk but the init segment.
func TestPackagedPlaysMatchFFmpeg(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	for _, c := range []struct {
		name, file, audio string
		extra             []string
		codecs            string
		// separate asks for the picture and the sound apart, as Cast does.
		separate bool
	}{
		{"mp4 aac", "src.mp4", "aac", nil, "avc1.640015,mp4a.40.2", false},
		{"mp4 ac3", "src.mp4", "ac3", nil, "avc1.640015,ac-3", false},
		// 24000/1001 fps in 1/600 s: frames of 25 and 26 ticks.
		{"mov 600", "src.mov", "aac", []string{"-video_track_timescale", "600"}, "avc1.640015,mp4a.40.2", false},
		{"m4v faststart", "src.m4v", "aac", []string{"-movflags", "+faststart"}, "avc1.640015,mp4a.40.2", false},
		// Fragments over fragmentMaxBytes, cut for Samsung's player.
		{"mp4 large fragments", "src.mp4", "aac", []string{"-c:v", "mpeg4", "-q:v", "1", "-vf", "noise=alls=90:allf=t"}, "mp4v.20.9,mp4a.40.2", false},
		// x265's open GOPs: frames after a keyframe shown before it.
		{"mp4 hevc", "src.mp4", "ac3", []string{"-c:v", "libx265", "-x265-params", "log-level=error", "-tag:v", "hvc1"}, "hvc1.1.6.L60.B0,ac-3", false},
		{"mp4 cast", "src.mp4", "aac", nil, "avc1.640015,mp4a.40.2", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := h264Sample(t, ffmpeg, c.file, 20, "0,4,7.5,13,16", c.audio, c.extra...)
			keys := fileKeyframes(t, ffmpeg, src)
			spec := Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeRemux, BurnIn: -1,
				Video: VideoPlan{Codec: "h264", Copy: true, Width: 320, Height: 180}, Audio: AudioPlan{Index: 1, Copy: true},
				VOD: &VODOptions{DurationMs: 20000, Keyframes: keys, FrameRate: 24, VideoRange: "SDR", Bandwidth: 2_000_000, Codecs: c.codecs, SeparateAudio: c.separate}}
			ffm := testManager(t, ffmpeg, "software")
			ffm.noPackager = true
			_, wantInit, want := playAll(t, ffm, spec)
			s, gotInit, got := playAll(t, testManager(t, ffmpeg, "software"), spec)
			if s.vod.packaging() == nil {
				t.Fatal("the packager did not take the play")
			}
			if s.vod.runs != 0 {
				t.Errorf("%d ffmpeg runs", s.vod.runs)
			}
			if !bytes.Equal(gotInit, wantInit) {
				t.Error("the init segments differ")
			}
			served := servedSamples(t, got)
			compareServed(t, servedSamples(t, want), served)
			checkPresentation(t, ffmpeg, src, gotInit, served)
			if c.separate {
				wantSound := soundSegments(t, ffm, spec)
				gotSound := soundSegments(t, testManager(t, ffmpeg, "software"), spec)
				compareServed(t, servedSamples(t, wantSound), servedSamples(t, gotSound))
			}
			if c.name == "mp4 large fragments" && !hasCut(t, got) {
				t.Error("no fragment was cut: the sample is too small for the test")
			}
			left, _ := filepath.Glob(filepath.Join(s.Dir, "*.m4s"))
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
// the file's offset, which checkPresentation holds it to.
func compareServed(t *testing.T, want, got map[uint32][]servedSample) {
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
// sound of every segment, asked for apart.
func soundSegments(t *testing.T, m *Manager, spec Spec) [][]byte {
	t.Helper()
	s, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(s.ID) })
	var out [][]byte
	for k := range s.vod.Segments() {
		b, _, err := s.VODFile(context.Background(), fmt.Sprintf("a%05d.m4s", k))
		if err != nil {
			t.Fatalf("sound of segment %d: %v", k, err)
		}
		out = append(out, b)
	}
	return out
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
