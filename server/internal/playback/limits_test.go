package playback

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// heavySample is the worst a stream gets: a noisy picture whose first
// keyframe interval is seven seconds (about 17 MB, so one fragment of it is
// far over fragmentMaxBytes) and loud 24-bit 5.1 sound, which compresses
// least.
func heavySample(t *testing.T, ffmpeg string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "heavy.mkv")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=8,noise=alls=90:allf=t",
		"-f", "lavfi", "-i", "anoisesrc=color=white:amplitude=0.9:sample_rate=48000:duration=8",
		"-filter_complex", "[1:a]aformat=sample_fmts=s32,pan=5.1|c0=c0|c1=0.9*c0|c2=0.8*c0|c3=0.7*c0|c4=0.6*c0|c5=0.5*c0[a]",
		"-map", "0:v", "-map", "[a]", "-c:v", "mpeg4", "-q:v", "1", "-g", "1000", "-force_key_frames", "0,7",
		"-c:a", "pcm_s24le", "-shortest", out).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	return out
}

// Every way the server makes and serves a stream keeps to the limits in
// limits.go, with the heaviest picture and sound: an event play's segments
// as served, for each sound the server converts to, and a VOD play's video
// and audio segments. A new way of making a stream belongs in this list.
func TestEveryStreamKeepsTheLimits(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	src := heavySample(t, ffmpeg)
	m := testManager(t, ffmpeg, "software")
	ctx := context.Background()
	video := VideoPlan{Codec: "mpeg4", Copy: true, Width: 320, Height: 180}
	sounds := []AudioPlan{
		{Index: 1, Codec: "flac", Channels: 6, sourceRate: 48_000},
		{Index: 1, Codec: "flac", Channels: 2, sourceRate: 48_000},
		{Index: 1, Codec: "flac", Channels: 6}, // the source's rate not known
		{Index: 1, Codec: "eac3", Channels: 6, Bitrate: 640_000, sourceRate: 48_000},
		{Index: 1, Codec: "ac3", Channels: 6, Bitrate: 640_000, sourceRate: 48_000},
		{Index: 1, Codec: "aac", Channels: 6, Bitrate: 384_000, sourceRate: 48_000},
	}
	for i, a := range sounds {
		name := fmt.Sprintf("event %s %d channels, rate %d", a.Codec, a.Channels, a.sourceRate)
		s, err := m.Start(ctx, Spec{FileID: int64(200 + i), Path: src, Mode: ModeAudio, Video: video, Audio: a, BurnIn: -1})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-s.done:
		case <-time.After(60 * time.Second):
			t.Fatalf("%s: ffmpeg did not finish", name)
		}
		if s.Err() != nil {
			t.Fatalf("%s: %v", name, s.Err())
		}
		init, err := os.ReadFile(filepath.Join(s.Dir, "init.mp4"))
		if err != nil {
			t.Fatal(err)
		}
		names, _ := filepath.Glob(filepath.Join(s.Dir, "seg*.m4s"))
		sort.Strings(names)
		large := false
		for _, n := range names {
			if raw, err := os.ReadFile(n); err == nil && hasLargeFragment(raw) {
				large = true
			}
			f, _, err := OpenSegment(n)
			if err != nil {
				t.Fatal(err)
			}
			seg, err := io.ReadAll(f)
			_ = f.Close()
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range checkLimits(seg, init) {
				t.Errorf("%s, %s as served: %s", name, filepath.Base(n), v)
			}
		}
		if len(names) == 0 || !large {
			t.Errorf("%s: %d segments, a large fragment among them %v: the sample is too light to test the limits", name, len(names), large)
		}
	}

	keys, err := NewKeyframes(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), "", m.log).Get(ctx, src, 1, "heavy")
	if err != nil {
		t.Fatal(err)
	}
	s, err := m.Start(ctx, Spec{FileID: 299, PlayID: "p1", UserID: 1, Path: src, Mode: ModeAudio, BurnIn: -1, Video: video,
		Audio: AudioPlan{Index: 1, Codec: "flac", Channels: 6, sourceRate: 48_000},
		VOD:   &VODOptions{DurationMs: 8000, Keyframes: keys, FrameRate: 24, SeparateAudio: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	for _, r := range []struct{ init, prefix string }{{VODInit, "v"}, {VODAudioInit, "a"}} {
		init, _, err := s.VODFile(ctx, r.init)
		if err != nil {
			t.Fatal(err)
		}
		for k := range s.vod.Segments() {
			name := fmt.Sprintf("%s%05d.m4s", r.prefix, k)
			seg, _, err := s.VODFile(ctx, name)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for _, v := range checkLimits(seg, init) {
				t.Errorf("VOD %s: %s", name, v)
			}
		}
	}
}

// Every server ffmpeg command's segment names find their init segment.
func TestSegmentsFindTheirInit(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"seg00004.m4s":                "init.mp4",     // an event play
		"segment-000000012.m4s":       "init.mp4",     // Live TV
		"low-segment-000000012.m4s":   "low-init.mp4", // Live TV's adaptive renditions
		"audio-segment-000000001.m4s": "audio-init.mp4",
		"segment-000000012.ts":        "",
		"init.mp4":                    "",
		"index.m3u8":                  "",
	} {
		if got := initFor(name); got != want {
			t.Errorf("initFor(%q) = %q, want %q", name, got, want)
		}
	}
}

// Sound whose frames may be too large is converted, not copied: FLAC and
// ALAC above two channels. Codecs with short frames are copied as before.
func TestLosslessFramesThatMayNotFitAreConverted(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		codec    string
		channels int
		fits     bool
	}{
		{"flac", 1, true}, {"flac", 2, true}, {"flac", 6, false}, {"flac", 8, false},
		{"alac", 2, true}, {"alac", 6, false}, {"truehd", 8, true}, {"eac3", 6, true}, {"dts", 6, true},
	} {
		if got := losslessFrameFits(c.codec, c.channels); got != c.fits {
			t.Errorf("%s %d channels fits = %v, want %v", c.codec, c.channels, got, c.fits)
		}
	}
	p := Profile{Containers: []string{"mkv", "mp4"}, VideoCodecs: []string{"h264"}, AudioCodecs: []string{"aac", "flac", "eac3"},
		MaxAudioChannels: 8, SubtitleFormats: []string{"webvtt"}}
	for _, c := range []struct {
		channels int
		mode     Mode
		copied   bool
	}{{2, ModeDirect, true}, {6, ModeAudio, false}} {
		info := mkInfo("matroska", "h264", 8, "", "flac", c.channels)
		info.Audio[0].SampleRate = 48_000
		d := Decide(info, ".mkv", Request{Profile: p}, nil, Capabilities{})
		if d.Mode != c.mode || d.Audio.Copy != c.copied {
			t.Errorf("FLAC %d channels: mode %s, copied %v, want %s, %v (%v)", c.channels, d.Mode, d.Audio.Copy, c.mode, c.copied, d.Reasons)
		}
		if !c.copied && (d.Audio.Codec != "flac" || flacBlockSize(48_000, d.Audio.Channels)*d.Audio.Channels*3 > audioFrameMaxBytes) {
			t.Errorf("FLAC %d channels converted to %s %d channels", c.channels, d.Audio.Codec, d.Audio.Channels)
		}
	}
}
