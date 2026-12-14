package playback

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/probe"
)

// high10 is a 10-bit H.264 stream as the probe reports one: profile
// High 10, 10 bits.
func high10(container string) *probe.MediaInfo {
	info := mkInfo(container, "h264", 10, "", "aac", 2)
	info.Video[0].Profile, info.Video[0].PixelFormat = "High 10", "yuv420p10le"
	return info
}

// castTV is what the Cast receiver sends for a 4K HDR TV: h264, which it
// lists for every Cast device, from an 8-bit High question.
func castTV() Profile {
	return Profile{Name: "cast", Containers: []string{"mp4"}, VideoCodecs: []string{"h264", "hevc", "hevc10"}, AudioCodecs: []string{"aac", "ac3", "eac3"},
		MaxWidth: 3840, MaxHeight: 2160, HDR: true, HDRTypes: []string{"hdr10", "hlg"}, SubtitleFormats: []string{"webvtt"}, SeparateAudio: true}
}

// 10-bit H.264 needs a High 10 decoder, which Cast devices, Apple's
// decoders and most TVs lack: a profile that lists only h264 gets it
// converted, to 8-bit, and only h264high10 lets it be copied.
func TestDecideTenBitH264(t *testing.T) {
	t.Parallel()
	vt := Capabilities{Encoder: "h264_videotoolbox", HEVCEncoder: "hevc_videotoolbox", HWAccel: "videotoolbox", MaxHeight: 2160}
	androidTV := Profile{Name: "androidtv", Containers: []string{"mkv", "mp4", "webm", "mpegts"}, VideoCodecs: []string{"h264", "hevc", "hevc10"},
		AudioCodecs: []string{"aac", "ac3", "eac3"}, MaxWidth: 3840, MaxHeight: 2160, HDRTypes: []string{"hdr10"}, SubtitleFormats: []string{"webvtt", "ass"}}
	apple := Profile{Name: "apple", Containers: []string{"mp4"}, VideoCodecs: []string{"h264", "hevc", "hevc10"}, AudioCodecs: []string{"aac", "ac3", "eac3"},
		MaxWidth: 3840, MaxHeight: 2160, HDRTypes: []string{}, SubtitleFormats: []string{"webvtt"}}
	h264Only := Profile{Name: "old", Containers: []string{"mp4"}, VideoCodecs: []string{"h264"}, AudioCodecs: []string{"aac"}}
	for _, c := range []struct {
		name  string
		info  *probe.MediaInfo
		ext   string
		p     Profile
		codec string
	}{
		{"cast, mkv", high10("matroska"), ".mkv", castTV(), "hevc"},
		{"cast, mp4", high10("mov"), ".mp4", castTV(), "hevc"},
		{"android tv, mkv", high10("matroska"), ".mkv", androidTV, "hevc"},
		{"apple, mp4", high10("mov"), ".mp4", apple, "hevc"},
		{"h264 only, mp4", high10("mov"), ".mp4", h264Only, "h264"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := Decide(c.info, c.ext, Request{Profile: c.p}, nil, vt)
			if d.Mode != ModeTranscode || d.Video.Copy {
				t.Fatalf("mode %s copy %v, want a conversion (reasons %v)", d.Mode, d.Video.Copy, d.Reasons)
			}
			if !slices.Contains(d.Reasons, "client cannot decode h264high10 video") {
				t.Errorf("reasons %v", d.Reasons)
			}
			// SDR in, so 8-bit out: nothing to tone map, no HDR to keep.
			spec := Spec{Video: d.Video}
			if d.Video.Codec != c.codec || d.Video.HDR != "" || d.Video.ToneMap || keepsHDR(spec) {
				t.Errorf("video plan %+v", d.Video)
			}
			if got := HLSCodecs(c.info, d); !strings.HasPrefix(got, "avc1.6400") && !strings.HasPrefix(got, "hvc1.1.") {
				t.Errorf("CODECS %q, want 8-bit H.264 High or HEVC Main", got)
			}
		})
	}

	// 8-bit High is copied as before.
	high := mkInfo("mov", "h264", 8, "", "aac", 2)
	high.Video[0].Profile = "High"
	if d := Decide(high, ".mp4", Request{Profile: castTV()}, nil, vt); d.Mode != ModeDirect {
		t.Errorf("8-bit High: mode %s (reasons %v)", d.Mode, d.Reasons)
	}

	// A profile whose decoder says yes to High 10 lists the key and gets it
	// as it is.
	p := castTV()
	p.VideoCodecs = append(p.VideoCodecs, "h264high10")
	if d := Decide(high10("mov"), ".mp4", Request{Profile: p}, nil, vt); d.Mode != ModeDirect {
		t.Errorf("with h264high10: mode %s (reasons %v)", d.Mode, d.Reasons)
	}
	if d := Decide(high10("matroska"), ".mkv", Request{Profile: p}, nil, vt); d.Mode != ModeRemux || HLSCodecs(high10("matroska"), d) != "avc1.6E0028,mp4a.40.2" {
		t.Errorf("with h264high10, mkv: mode %s CODECS %q (reasons %v)", d.Mode, HLSCodecs(high10("matroska"), d), d.Reasons)
	}
}

// The probe's word for a stream counts as well as its bits: High 10 with no
// bit depth read, and High 10 Intra.
func TestVideoKeyTenBitH264(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v    probe.VideoStream
		want string
	}{
		{probe.VideoStream{Codec: "h264", Profile: "High", BitDepth: 8}, "h264"},
		{probe.VideoStream{Codec: "h264", Profile: "Main"}, "h264"},
		{probe.VideoStream{Codec: "h264", Profile: "High 10", BitDepth: 10}, "h264high10"},
		{probe.VideoStream{Codec: "h264", Profile: "High 10"}, "h264high10"},
		{probe.VideoStream{Codec: "h264", Profile: "High 10 Intra", BitDepth: 10}, "h264high10"},
		{probe.VideoStream{Codec: "h264", BitDepth: 10}, "h264high10"},
		{probe.VideoStream{Codec: "hevc", Profile: "Main 10", BitDepth: 10}, "hevc10"},
		{probe.VideoStream{Codec: "hevc", Profile: "Main", BitDepth: 8}, "hevc"},
	} {
		if got := videoKey(c.v); got != c.want {
			t.Errorf("%+v: %s, want %s", c.v, got, c.want)
		}
	}
}

// With real ffmpeg: a High 10 clip, probed, goes to a Cast TV converted,
// and the conversion is 8-bit.
func TestTenBitH264Session(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	clip := filepath.Join(t.TempDir(), "high10.mkv")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-profile:v", "high10", "-pix_fmt", "yuv420p10le", "-c:a", "aac", "-shortest", clip).CombinedOutput(); err != nil {
		t.Skipf("no 10-bit libx264: %v\n%s", err, out)
	}
	info, err := (&probe.Prober{Path: ffprobe}).Probe(t.Context(), clip)
	if err != nil {
		t.Fatal(err)
	}
	if v := info.Video[0]; v.Codec != "h264" || v.Profile != "High 10" || v.BitDepth != 10 {
		t.Fatalf("probe: %+v", v)
	}
	m := testManager(t, ffmpeg, "software")
	t.Cleanup(m.StopAll)
	caps := m.Capabilities()
	d := Decide(info, ".mkv", Request{Profile: castTV()}, nil, caps)
	if d.Mode != ModeTranscode || d.Video.Copy {
		t.Fatalf("mode %s copy %v (reasons %v)", d.Mode, d.Video.Copy, d.Reasons)
	}
	s, err := m.Start(context.Background(), Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: clip, Mode: d.Mode, Video: d.Video, Audio: d.Audio, BurnIn: -1})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.done:
	case <-time.After(60 * time.Second):
		t.Fatal("ffmpeg did not finish")
	}
	if s.Err() != nil {
		t.Fatalf("%v\n%s", s.Err(), s.cmd.Tail())
	}
	// The init segment alone tells ffprobe no profile: probe it joined to
	// the first media segment.
	var joined []byte
	for _, name := range []string{"init.mp4", "seg00000.m4s"} {
		b, err := os.ReadFile(filepath.Join(s.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		joined = append(joined, b...)
	}
	first := filepath.Join(t.TempDir(), "first.mp4")
	if err := os.WriteFile(first, joined, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name,profile,pix_fmt",
		"-of", "csv=p=0", first).CombinedOutput()
	got := strings.TrimSpace(string(out))
	if err != nil || (got != "h264,High,yuv420p" && got != "hevc,Main,yuv420p") {
		t.Errorf("converted: %q %v, want 8-bit H.264 High or HEVC Main", got, err)
	}
}
