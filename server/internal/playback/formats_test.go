package playback

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"watchmymedia/server/internal/parser"
	"watchmymedia/server/internal/probe"
)

// Video with more color than 4:2:0, and 12-bit HEVC, have keys of their
// own, read from the pixel format every stored probe has: a profile that
// lists the plain codec gets them converted.
func TestVideoKey(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		codec, profile, pix string
		depth               int
		want                string
	}{
		{"h264", "High", "yuv420p", 8, "h264"},
		{"h264", "High", "yuvj420p", 8, "h264"},
		{"h264", "High 10", "yuv420p10le", 10, "h264high10"},
		{"h264", "High 10", "", 0, "h264high10"},
		{"h264", "High 4:2:2", "yuv422p", 8, "h264high422"},
		{"h264", "High 4:2:2", "yuv422p10le", 10, "h264high422"},
		{"h264", "High 4:2:2", "", 10, "h264high422"},
		{"h264", "High 4:4:4 Predictive", "yuv444p", 8, "h264high444"},
		{"h264", "High 4:4:4 Predictive", "gbrp", 8, "h264high444"},
		{"hevc", "Main", "yuv420p", 0, "hevc"},
		{"hevc", "Main 10", "yuv420p10le", 10, "hevc10"},
		{"hevc", "Main 10", "", 10, "hevc10"},
		// What was stored before: no depth for 12-bit, whose name has no "10".
		{"hevc", "Rext", "yuv420p12le", 0, "hevcrext"},
		{"hevc", "Rext", "yuv422p", 0, "hevcrext"},
		{"hevc", "Rext", "yuv422p10le", 10, "hevcrext"},
		{"hevc", "Rext", "yuv444p", 0, "hevcrext"},
		{"hevc", "Rext", "gray", 0, "hevcrext"},
		{"vp9", "Profile 0", "yuv420p", 8, "vp9"},
		{"vp9", "Profile 2", "yuv420p10le", 10, "vp9"},
		{"vp9", "Profile 1", "yuv444p", 8, "vp9high"},
		{"vp9", "Profile 3", "yuv422p10le", 10, "vp9high"},
		{"av1", "Main", "yuv420p10le", 10, "av1"},
		{"av1", "High", "yuv444p", 8, "av1high"},
		{"av1", "Professional", "yuv422p", 8, "av1high"},
		{"mpeg2video", "4:2:2", "yuv422p", 8, "mpeg2video"},
	} {
		if got := videoKey(probe.VideoStream{Codec: c.codec, Profile: c.profile, PixelFormat: c.pix, BitDepth: c.depth}); got != c.want {
			t.Errorf("%s %q %s %d-bit: %s, want %s", c.codec, c.profile, c.pix, c.depth, got, c.want)
		}
	}
	// A stored 4:1:0 picture was read as 10-bit.
	if got := sourceDepth(probe.VideoStream{PixelFormat: "yuv410p", BitDepth: 10}); got != 8 {
		t.Errorf("yuv410p is %d-bit", got)
	}
}

// A file with no sound maps and declares none: stream 0, which an empty
// plan's index names, is most often the picture.
func TestNoSoundIsNotMapped(t *testing.T) {
	t.Parallel()
	info := mkInfo("matroska", "h264", 8, "", "aac", 2)
	info.Audio = nil
	caps := Capabilities{Encoder: "libx264", HWAccel: "software"}
	small := webProfile()
	small.MaxHeight = 480
	for name, c := range map[string]struct {
		p    Profile
		mode Mode
	}{"remux": {webProfile(), ModeRemux}, "transcode": {small, ModeTranscode}} {
		d := Decide(info, ".mkv", Request{Profile: c.p}, nil, caps)
		if d.Mode != c.mode || !d.Audio.None || d.Audio.Codec != "" {
			t.Fatalf("%s: mode %s, audio %+v (%v)", name, d.Mode, d.Audio, d.Reasons)
		}
		if got := HLSCodecs(info, d); strings.Contains(got, ",") {
			t.Errorf("%s: CODECS %q names a sound", name, got)
		}
		args := strings.Join((&Manager{}).args(Spec{Mode: d.Mode, Video: d.Video, Audio: d.Audio, BurnIn: -1, caps: &caps}, t.TempDir()), " ")
		if strings.Count(args, "-map ") != 1 || strings.Contains(args, "-c:a") {
			t.Errorf("%s: %s", name, args)
		}
	}
	// A track with no codec name is a track.
	if (AudioPlan{Index: 1, Copy: true}).None {
		t.Error("an unnamed track counts as none")
	}
}

// Tracks no ffmpeg draws are left out of the list, and the ones after them
// keep their place among the file's subtitle streams, which the filter
// that burns them in counts by.
func TestUndrawableSubtitlesAreLeftOut(t *testing.T) {
	t.Parallel()
	info := mkInfo("mov", "h264", 8, "", "aac", 2,
		probe.SubtitleStream{Index: 2, Codec: "ttml"}, probe.SubtitleStream{Index: 3, Codec: "eia_608"},
		probe.SubtitleStream{Index: 4, Codec: "mov_text"}, probe.SubtitleStream{Index: 5, Codec: "dvb_teletext"},
		probe.SubtitleStream{Index: 6, Codec: "hdmv_pgs_subtitle", Image: true})
	d := Decide(info, ".mp4", Request{Profile: webProfile(), SubtitleID: "s2"}, nil, Capabilities{})
	var got []string
	for _, s := range d.Subtitles {
		got = append(got, s.ID)
	}
	if !slices.Equal(got, []string{"s4", "s5", "s6"}) {
		t.Errorf("listed %v", got)
	}
	if d.BurnIn != nil || d.Mode != ModeDirect {
		t.Errorf("a track that isn't listed was burned in: %s %+v", d.Mode, d.BurnIn)
	}
	if at := d.Subtitles[0].StreamIndex(); at != 2 {
		t.Errorf("the third subtitle stream is %d", at)
	}
}

// A picture turned to be shown is converted at the size it is shown, on
// the processor: ffmpeg turns no frame that stays on the GPU.
func TestTurnedPicture(t *testing.T) {
	t.Parallel()
	caps := Capabilities{HWAccel: "videotoolbox", Encoder: "h264_videotoolbox", GPUFilters: true}
	p := webProfile()
	p.MaxWidth, p.MaxHeight = 1280, 720
	for _, c := range []struct{ turn, w, h int }{{0, 1280, 720}, {90, 404, 720}, {180, 1280, 720}, {270, 404, 720}} {
		info := mkInfo("mov", "h264", 8, "", "aac", 2)
		info.Video[0].Width, info.Video[0].Height, info.Video[0].Rotation, info.Video[0].RotationRead = 1920, 1080, c.turn, true
		d := Decide(info, ".mov", Request{Profile: p}, nil, caps)
		if d.Mode != ModeTranscode || abs(float64(d.Video.Width-c.w)) > 2 || d.Video.Height != c.h {
			t.Errorf("turned %d: %s %dx%d, want %dx%d", c.turn, d.Mode, d.Video.Width, d.Video.Height, c.w, c.h)
		}
		if gpu := usesGPUFrames(caps, "h264_videotoolbox", Spec{Video: d.Video}); gpu != (c.turn == 0) {
			t.Errorf("turned %d: on the GPU %v", c.turn, gpu)
		}
		// Played as it is, it keeps its size and its own turn.
		if d := Decide(info, ".mov", Request{Profile: webProfile()}, nil, caps); d.Mode != ModeDirect || d.Video.Width != 1920 {
			t.Errorf("turned %d, direct: %s %d wide", c.turn, d.Mode, d.Video.Width)
		}
	}
}

// makeMedia writes a 12 s file with ffmpeg, or skips the test where this
// ffmpeg can't.
func makeMedia(t *testing.T, ffmpeg, name string, args ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	in := []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=12", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=12"}
	if b, err := exec.Command(ffmpeg, append(append(in, args...), out)...).CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg can't write %s: %s", name, b)
	}
	return out
}

// Files of the types scans read, made by ffmpeg, are recognized, probed and
// converted, and play from the middle, the end and the start, every frame
// in its place.
func TestFileTypesPlay(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	mpeg2 := []string{"-c:v", "mpeg2video", "-g", "12", "-c:a", "mp2"}
	wmv := []string{"-c:v", "wmv2", "-g", "50", "-c:a", "wmav2", "-ac", "2", "-f", "asf"}
	real := []string{"-c:v", "rv20", "-s", "352x288", "-g", "50", "-c:a", "ac3", "-f", "rm"}
	for name, args := range map[string][]string{
		"film.ts":     append(slices.Clone(mpeg2), "-f", "mpegts"),
		"film.m2ts":   append(slices.Clone(mpeg2), "-f", "mpegts", "-mpegts_m2ts_mode", "1"),
		"film.mpg":    append(slices.Clone(mpeg2), "-f", "mpeg"),
		"film.vob":    append(slices.Clone(mpeg2), "-f", "vob"),
		"film.avi":    {"-c:v", "mpeg4", "-g", "250", "-c:a", "ac3"},
		"film.wmv":    wmv,
		"film.flv":    {"-c:v", "flv1", "-g", "50", "-c:a", "adpcm_swf", "-ar", "44100"},
		"film.ogv":    {"-c:v", "libtheora", "-c:a", "flac", "-f", "ogg"},
		"film.webm":   {"-c:v", "libvpx", "-g", "50", "-deadline", "realtime", "-c:a", "libopus"},
		"long.ts":     {"-c:v", "mpeg2video", "-g", "250", "-sc_threshold", "1000000000", "-c:a", "mp2", "-f", "mpegts"},
		"film.asf":    wmv,
		"film.dvr-ms": wmv,
		"film.wtv":    append(slices.Clone(mpeg2), "-f", "wtv"),
		"long.wtv":    {"-c:v", "mpeg2video", "-g", "100", "-sc_threshold", "1000000000", "-c:a", "mp2", "-f", "wtv"},
		"film.m2t":    append(slices.Clone(mpeg2), "-f", "mpegts"),
		"film.tp":     append(slices.Clone(mpeg2), "-f", "mpegts"),
		"film.trp":    append(slices.Clone(mpeg2), "-f", "mpegts"),
		"film.mpe":    append(slices.Clone(mpeg2), "-f", "mpeg"),
		"film.vro":    append(slices.Clone(mpeg2), "-f", "vob"),
		"film.mxf":    {"-c:v", "mpeg2video", "-c:a", "pcm_s16le", "-f", "mxf"},
		"film.dv":     {"-s", "720x576", "-pix_fmt", "yuv420p", "-c:v", "dvvideo", "-c:a", "pcm_s16le", "-ac", "2", "-f", "dv"},
		"film.qt":     {"-c:v", "mjpeg", "-pix_fmt", "yuvj420p", "-c:a", "pcm_s16le", "-f", "mov"},
		"film.f4v":    {"-c:v", "mpeg4", "-c:a", "aac", "-f", "mp4"},
		"film.3gp":    {"-c:v", "h263", "-s", "176x144", "-c:a", "aac", "-f", "3gp"},
		"film.3g2":    {"-c:v", "h263", "-s", "176x144", "-c:a", "aac", "-f", "3g2"},
		"film.mk3d":   {"-c:v", "mpeg4", "-c:a", "ac3", "-f", "matroska"},
		"film.rm":     real,
		"film.rmvb":   real,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := makeMedia(t, ffmpeg, name, args...)
			if !parser.IsVideo(name) {
				t.Errorf("%s is not taken as a video", name)
			}
			info, err := (&probe.Prober{Path: filepath.Join(filepath.Dir(ffmpeg), "ffprobe")}).Probe(context.Background(), src)
			if err != nil {
				t.Fatal(err)
			}
			m := testManager(t, ffmpeg, "software")
			p := webProfile()
			p.VideoCodecs = []string{"h264"}
			d := Decide(info, filepath.Ext(name), Request{Profile: p}, nil, m.Capabilities())
			if d.Mode != ModeTranscode || info.DurationMs < 11_000 || info.DurationMs > 13_000 {
				t.Fatalf("mode %s, %d ms (%v)", d.Mode, info.DurationMs, d.Reasons)
			}
			s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: name, UserID: 1, Path: src, Mode: d.Mode, BurnIn: -1, StartMs: 7000, Video: d.Video, Audio: d.Audio,
				VOD: &VODOptions{DurationMs: info.DurationMs, FrameRate: info.Video[0].FrameRate, Codecs: HLSCodecs(info, d)}})
			if err != nil {
				t.Fatal(err)
			}
			n := s.vod.Segments()
			order := []int{n / 2, n - 1}
			for k := range n {
				if !slices.Contains(order, k) {
					order = append(order, k)
				}
			}
			f, _ := fetchAll(t, s, order)
			if got := streamTypes(t, ffmpeg, f); got != "video,audio" {
				t.Errorf("streams %s", got)
			}
			pts, _ := packets(t, ffmpeg, f, "v:0")
			checkContinuous(t, pts, 0, 11.8)
			m.Stop(s.ID)
			<-s.done
		})
	}
}

// An MPEG stream plays from the middle as it does from the start, its video
// and sound copied or converted: a play that starts there and is then taken
// back a segment has every frame once, and sound and picture as far apart
// as in the file, whose sound starts half a second before its picture, as a
// broadcast's may. AAC framed for a broadcast is copied too.
func TestMPEGStreamsFromTheMiddle(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	ctx := context.Background()
	h264 := []string{"-c:v", "libx264", "-preset", "ultrafast"}
	for name, args := range map[string][]string{
		"aac.ts":  append(slices.Clone(h264), "-bf", "2", "-g", "50", "-c:a", "aac", "-f", "mpegts"),
		"ac3.ts":  append(slices.Clone(h264), "-g", "30", "-c:a", "ac3", "-f", "mpegts"),
		"ac3.mpg": append(slices.Clone(h264), "-g", "30", "-c:a", "ac3", "-f", "vob"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := filepath.Join(t.TempDir(), name)
			cmd := exec.Command(ffmpeg, append([]string{"-v", "error", "-y",
				"-itsoffset", "0.5", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=24",
				"-f", "lavfi", "-i", "sine=sample_rate=48000:duration=24.5", "-map", "0:v", "-map", "1:a", "-fps_mode", "passthrough"}, append(args, src)...)...)
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("ffmpeg sample: %v\n%s", err, b)
			}
			prober := &probe.Prober{Path: filepath.Join(filepath.Dir(ffmpeg), "ffprobe")}
			info, err := prober.Probe(ctx, src)
			if err != nil {
				t.Fatal(err)
			}
			keys, err := prober.Keyframes(ctx, src)
			if err != nil || len(keys) < 4 {
				t.Fatalf("keyframes %v (%v)", keys, err)
			}
			if keys[0] < 400_000 {
				t.Fatalf("the sample's picture starts at %d µs, want it after the sound", keys[0])
			}
			for _, video := range []bool{true, false} {
				for _, sound := range []bool{true, false} {
					m := testManager(t, ffmpeg, "software")
					spec := Spec{FileID: 1, PlayID: name, UserID: 1, Path: src, Mode: ModeTranscode, BurnIn: -1, StartMs: 13_000,
						Video: VideoPlan{Codec: "h264", Copy: video, Width: 320, Height: 180},
						Audio: AudioPlan{Index: info.Audio[0].Index, Codec: info.Audio[0].Codec, Copy: true, Channels: 1},
						VOD:   &VODOptions{DurationMs: info.DurationMs, StartUs: &info.StartUs, FrameRate: 25}}
					if video {
						spec.VOD.Keyframes = keys
					}
					if !sound {
						spec.Audio = AudioPlan{Index: info.Audio[0].Index, Codec: "aac", Channels: 2, sourceRate: 48_000}
					}
					what := fmt.Sprintf("video copied %v, sound copied %v", video, sound)
					s, err := m.Start(ctx, spec)
					if err != nil {
						t.Errorf("%s: %v", what, err)
						continue
					}
					t.Cleanup(func() { m.Stop(s.ID); waitRemoved(m) })
					at := s.vod.segmentAt(13_000_000)
					from := float64(s.vod.bounds[at]) / 1e6
					alone, _ := fetchAll(t, s, []int{at})
					pts, flags := packets(t, ffmpeg, alone, "v:0")
					if !flags[0] || pts[0]-vodTimeOffset < from-0.05 || pts[0]-vodTimeOffset > from+0.1 {
						t.Errorf("%s: the picture starts at %.3f (keyframe %v), want %.3f", what, pts[0]-vodTimeOffset, flags[0], from)
					}
					heard, _ := packets(t, ffmpeg, alone, "a:0")
					if heard[0]-vodTimeOffset < from-0.05 || heard[0]-vodTimeOffset > from+0.25 {
						t.Errorf("%s: the sound starts at %.3f, want %.3f", what, heard[0]-vodTimeOffset, from)
					}
					f, _ := fetchAll(t, s, []int{at - 1, at, at + 1})
					// Every frame is where the file has it, half a second
					// after the sound's own start.
					pts, _ = packets(t, ffmpeg, f, "v:0")
					first := pts[0] - vodTimeOffset
					if before := float64(s.vod.bounds[at-1]) / 1e6; first < before-0.002 || first > before+0.042 {
						t.Errorf("%s: a run from %.3f starts its picture at %.3f", what, before, first)
					}
					checkContinuous(t, pts, first, float64(s.vod.bounds[at+2])/1e6-0.1)
					if off := math.Mod(pts[0]-vodTimeOffset-float64(keys[0])/1e6+1000, 0.04); video && min(off, 0.04-off) > 0.002 {
						t.Errorf("%s: the picture is %.0f ms off the file's", what, off*1000)
					}
					if name == "ac3.mpg" {
						continue // ffmpeg's muxer misplaces a frame of sound in the sample itself
					}
					checkAudioFollows(t, ffmpeg, f, float64(s.vod.bounds[at-1])/1e6+0.3, float64(s.vod.bounds[at+2])/1e6-0.2)
				}
			}
		})
	}
}

// mpegSample makes an MPEG stream with ffmpeg and returns it with its probe
// and keyframes.
func mpegSample(t *testing.T, ffmpeg, name string, args ...string) (src string, info *probe.MediaInfo, keys []int64) {
	t.Helper()
	src = filepath.Join(t.TempDir(), name)
	if b, err := exec.Command(ffmpeg, append(append([]string{"-v", "error", "-nostdin", "-y"}, args...), src)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	prober := &probe.Prober{Path: filepath.Join(filepath.Dir(ffmpeg), "ffprobe")}
	info, err := prober.Probe(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if keys, err = prober.Keyframes(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	return src, info, keys
}

// startsTogether starts a play of spec at atMs and checks that the picture
// and the sound of the segment there both start where the segment does.
func startsTogether(t *testing.T, ffmpeg, what string, spec Spec, atMs int64) {
	t.Helper()
	m := testManager(t, ffmpeg, "software")
	spec.StartMs = atMs
	s, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Errorf("%s from %d ms: %v", what, atMs, err)
		return
	}
	defer func() { m.Stop(s.ID); <-s.done }()
	k := s.vod.segmentAt(atMs * 1000)
	if _, _, err := s.VODFile(context.Background(), fmt.Sprintf("v%05d.m4s", k)); err != nil {
		t.Errorf("%s from %d ms: segment %d: %v", what, atMs, k, err)
		return
	}
	f, _ := fetchAll(t, s, []int{k})
	from := float64(s.vod.bounds[k]) / 1e6
	for _, stream := range []string{"v:0", "a:0"} {
		pts, _ := packets(t, ffmpeg, f, stream)
		if at := pts[0] - vodTimeOffset; at < from-0.05 || at > from+0.25 {
			t.Errorf("%s: %s of the segment at %.3f starts at %.3f", what, stream, from, at)
		}
	}
}

// A play of copied video starts at any segment of an MPEG stream, also one
// that starts a frame or a few after another keyframe: ffmpeg backs off for
// pictures shown out of order, and read from there the run began at the
// keyframe before, with no sound, and its sound was put at the file's start.
func TestMPEGStreamsWithKeyframesCloseTogether(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	src, info, keys := mpegSample(t, ffmpeg, "close.ts",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=25", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=25",
		"-c:v", "libx264", "-preset", "veryfast", "-bf", "3", "-x264-params", "scenecut=0:keyint=1000:min-keyint=1",
		"-force_key_frames", "0,3,5.8,6,9,11.92,12,15,17.96,18,21", "-c:a", "ac3", "-f", "mpegts")
	if len(keys) != 11 {
		t.Fatalf("keyframes %v", keys)
	}
	for _, sound := range []bool{true, false} {
		spec := Spec{FileID: 1, PlayID: "close", UserID: 1, Path: src, Mode: ModeRemux, BurnIn: -1,
			Video: VideoPlan{Codec: "h264", Copy: true, Width: 320, Height: 180},
			Audio: AudioPlan{Index: info.Audio[0].Index, Codec: "ac3", Copy: sound, Channels: 1, sourceRate: 48_000},
			VOD:   &VODOptions{DurationMs: info.DurationMs, StartUs: &info.StartUs, FrameRate: 25, Keyframes: keys}}
		for _, b := range copyPlan(keys, info.DurationMs*1000, vodSegmentSeconds*1_000_000)[1:] {
			if b < info.DurationMs*1000-1_000_000 {
				startsTogether(t, ffmpeg, fmt.Sprintf("sound copied %v", sound), spec, b/1000+1)
			}
		}
	}
}

// Sound converted from an MPEG stream starts with the picture when its
// sample rate isn't known too, and not where the run began to read.
func TestMPEGStreamsWithUnknownSampleRate(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	src, info, _ := mpegSample(t, ffmpeg, "rate.ts",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=12", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=12",
		"-c:v", "mpeg2video", "-g", "12", "-c:a", "mp2", "-f", "mpegts")
	for _, start := range []*int64{&info.StartUs, nil} {
		startsTogether(t, ffmpeg, fmt.Sprintf("start known %v", start != nil), Spec{FileID: 1, PlayID: "rate", UserID: 1, Path: src, Mode: ModeTranscode, BurnIn: -1,
			Video: VideoPlan{Codec: "h264", Width: 320, Height: 180}, Audio: AudioPlan{Index: info.Audio[0].Index, Codec: "aac", Channels: 2},
			VOD: &VODOptions{DurationMs: info.DurationMs, StartUs: start, FrameRate: 25}}, 8000)
	}
}

// A play of an MPEG stream keeps to the file's own time whichever sound
// track it uses, one that starts later than the other included.
func TestMPEGStreamsWithALaterSoundTrack(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	src, info, keys := mpegSample(t, ffmpeg, "two.ts",
		"-itsoffset", "0.5", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=24", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=24.5",
		"-itsoffset", "0.5", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=24", "-map", "0:v", "-map", "1:a", "-map", "2:a", "-fps_mode", "passthrough",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "50", "-c:a", "ac3", "-f", "mpegts")
	for track := range 2 {
		for _, video := range []bool{true, false} {
			spec := Spec{FileID: 1, PlayID: "two", UserID: 1, Path: src, Mode: ModeTranscode, BurnIn: -1, Video: VideoPlan{Codec: "h264", Copy: video, Width: 320, Height: 180},
				Audio: AudioPlan{Index: info.Audio[track].Index, Codec: "ac3", Copy: true, Channels: 1},
				VOD:   &VODOptions{DurationMs: info.DurationMs, StartUs: &info.StartUs, FrameRate: 25}}
			if video {
				spec.VOD.Keyframes = keys
			}
			for _, at := range []int64{0, 13_000} {
				if at == 0 && (video || track == 1) {
					continue // the picture, or this track, starts after the first segment does
				}
				startsTogether(t, ffmpeg, fmt.Sprintf("track %d, video copied %v", track, video), spec, at)
			}
		}
	}
}

// pgs is a Blu-ray subtitle stream that shows a white box for a second at
// each of the times.
func pgs(times ...float64) []byte {
	const w, h, x, y = 100, 40, 100, 60
	var out []byte
	u16 := binary.BigEndian.AppendUint16
	segment := func(at float64, kind byte, data []byte) {
		out = append(out, 'P', 'G')
		out = binary.BigEndian.AppendUint32(out, uint32(at*90_000))
		out = binary.BigEndian.AppendUint32(out, 0)
		out = u16(append(out, kind), uint16(len(data)))
		out = append(out, data...)
	}
	screen := func(n int, state, objects byte) []byte {
		return append(u16(append(u16(u16(nil, 320), 180), 0x10), uint16(n)), state, 0, 0, objects)
	}
	window := u16(u16(u16(u16([]byte{1, 0}, x), y), w), h)
	for i, at := range times {
		segment(at, 0x16, u16(u16(append(screen(2*i, 0x80, 1), 0, 0, 0, 0), x), y))
		segment(at, 0x17, window)
		segment(at, 0x14, []byte{0, 0, 1, 235, 128, 128, 255})
		rle := bytes.Repeat([]byte{0, 0xC0, w, 1, 0, 0}, h)
		object := binary.BigEndian.AppendUint32([]byte{0, 0, 0}, 0xC0<<24|uint32(len(rle)+4))
		segment(at, 0x15, append(u16(u16(object, w), h), rle...))
		segment(at, 0x80, nil)
		segment(at+1, 0x16, screen(2*i+1, 0, 0))
		segment(at+1, 0x17, window)
		segment(at+1, 0x80, nil)
	}
	return out
}

// A picture subtitle burned in from an MPEG stream is shown when the file
// shows it, after a seek too, however late the file's first one is.
func TestMPEGStreamsWithPictureSubtitles(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	sup := filepath.Join(t.TempDir(), "s.sup")
	if err := os.WriteFile(sup, pgs(2, 10, 14), 0o644); err != nil {
		t.Fatal(err)
	}
	src, info, _ := mpegSample(t, ffmpeg, "disc.m2ts",
		"-f", "lavfi", "-i", "color=black:size=320x180:rate=25:duration=20", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=20",
		"-itsoffset", "2", "-i", sup, // ffmpeg starts each input at 0
		"-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-c:a", "ac3", "-c:s", "copy", "-f", "mpegts", "-mpegts_m2ts_mode", "1")
	if len(info.Subtitles) != 1 {
		t.Fatalf("subtitles %+v", info.Subtitles)
	}
	m := testManager(t, ffmpeg, "software")
	if !m.Capabilities().Overlay {
		t.Skip("this ffmpeg can't overlay")
	}
	for _, timing := range []int64{0, 500} {
		s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: fmt.Sprint(timing), UserID: 1, Path: src, Mode: ModeTranscode, StartMs: 7000,
			BurnIn: info.Subtitles[0].Index, BurnInImage: true, BurnInTimingMs: timing, Video: VideoPlan{Codec: "h264", Width: 320, Height: 180},
			Audio: AudioPlan{Index: info.Audio[0].Index, Codec: "aac", Channels: 2, sourceRate: 48_000},
			VOD:   &VODOptions{DurationMs: info.DurationMs, StartUs: &info.StartUs, FrameRate: 25}})
		if err != nil {
			t.Fatal(err)
		}
		f, _ := fetchAll(t, s, []int{1, 2})
		b, err := exec.Command(ffmpeg, "-v", "error", "-nostdin", "-copyts", "-i", f, "-map", "0:v:0", "-vf", "signalstats,metadata=print:key=lavfi.signalstats.YMAX:file=-", "-f", "null", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		var shown []float64
		at, on := 0.0, false
		for line := range strings.Lines(string(b)) {
			if _, v, ok := strings.Cut(line, "pts_time:"); ok {
				at, _ = strconv.ParseFloat(strings.TrimSpace(v), 64)
			} else if _, v, ok := strings.Cut(line, "YMAX="); ok {
				y, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
				if was := on; y > 100 != was {
					if on = y > 100; on {
						shown = append(shown, at-vodTimeOffset)
					}
				}
			}
		}
		want := []float64{10 + float64(timing)/1000, 14 + float64(timing)/1000}
		if len(shown) != 2 || math.Abs(shown[0]-want[0]) > 0.1 || math.Abs(shown[1]-want[1]) > 0.1 {
			t.Errorf("timing %d ms: subtitles shown at %.3f, want %.3f", timing, shown, want)
		}
		m.Stop(s.ID)
		<-s.done
	}
}

// A silent file and one a phone held upright recorded, as they come out of
// ffmpeg: one picture each, and the second one upright.
func TestSilentAndTurnedFilesConvert(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	silent := makeMedia(t, ffmpeg, "silent.mkv", "-map", "0:v", "-c:v", "mpeg4", "-g", "50")
	flat := makeMedia(t, ffmpeg, "flat.mp4", "-c:v", "mpeg4", "-c:a", "aac")
	turned := filepath.Join(t.TempDir(), "turned.mp4")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-nostdin", "-display_rotation", "90", "-i", flat, "-c", "copy", turned).CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg can't turn a picture: %s", b)
	}
	copies := webProfile()
	copies.VideoCodecs = append(slices.Clone(copies.VideoCodecs), "mpeg4")
	for _, c := range []struct {
		name, src, streams string
		p                  Profile
		mode               Mode
		w, h               int
		vod                bool
	}{
		{"silent, copied", silent, "video", copies, ModeRemux, 320, 180, false},
		{"silent, converted", silent, "video", webProfile(), ModeTranscode, 320, 180, false},
		{"silent, converted, from the middle", silent, "video", webProfile(), ModeTranscode, 320, 180, true},
		{"turned, converted", turned, "video,audio", webProfile(), ModeTranscode, 180, 320, false},
		{"turned, converted, from the middle", turned, "video,audio", webProfile(), ModeTranscode, 180, 320, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			info, err := (&probe.Prober{Path: ffprobe}).Probe(context.Background(), c.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, pref := range []string{"software", "videotoolbox"} {
				m := testManager(t, ffmpeg, pref)
				if caps := m.Capabilities(); pref != "software" && caps.HWAccel != pref {
					continue
				}
				d := Decide(info, filepath.Ext(c.src), Request{Profile: c.p}, nil, m.Capabilities())
				if d.Mode != c.mode {
					t.Fatalf("mode %s (%v)", d.Mode, d.Reasons)
				}
				spec := Spec{FileID: 1, PlayID: c.name, UserID: 1, Path: c.src, Mode: d.Mode, BurnIn: -1, Video: d.Video, Audio: d.Audio}
				var f string
				if c.vod {
					spec.StartMs = 7000
					spec.VOD = &VODOptions{DurationMs: info.DurationMs, FrameRate: 25, Codecs: HLSCodecs(info, d)}
				}
				s, err := m.Start(context.Background(), spec)
				if err != nil {
					t.Fatal(err)
				}
				if c.vod {
					f, _ = fetchAll(t, s, []int{1, 0})
					pts, _ := packets(t, ffmpeg, f, "v:0")
					checkContinuous(t, pts, 0, 11.8)
				} else {
					<-s.done
					f = filepath.Join(t.TempDir(), "joined.mp4")
					var b []byte
					parts, _ := filepath.Glob(filepath.Join(s.Dir, "seg*.m4s"))
					for _, p := range append([]string{filepath.Join(s.Dir, "init.mp4")}, parts...) {
						one, err := os.ReadFile(p)
						if err != nil {
							t.Fatal(err)
						}
						b = append(b, one...)
					}
					if err := os.WriteFile(f, b, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if got := streamTypes(t, ffmpeg, f); got != c.streams {
					t.Errorf("%s: streams %s, want %s", pref, got, c.streams)
				}
				out, err := (&probe.Prober{Path: ffprobe}).Probe(context.Background(), f)
				if err != nil {
					t.Fatal(err)
				}
				if v := out.Video[0]; v.Width != c.w || v.Height != c.h || v.Rotation != 0 {
					t.Errorf("%s: %dx%d turned %d, want %dx%d", pref, v.Width, v.Height, v.Rotation, c.w, c.h)
				}
				m.Stop(s.ID)
			}
		})
	}
}
