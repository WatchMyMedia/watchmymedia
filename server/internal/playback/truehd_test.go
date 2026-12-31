package playback

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"watchmymedia/server/internal/probe"
)

// TrueHD reaches a receiver that takes it only in direct play: whatever
// else has the film sent as a stream has its sound converted, since fMP4
// can't carry TrueHD to the players.
func TestTrueHDCopiedOnlyInDirectPlay(t *testing.T) {
	t.Parallel()
	p := androidTVTrueHD
	p.VideoCodecs = []string{"h264", "hevc", "hevc10"}
	p.HDR, p.HDRTypes = true, []string{"hdr10"}
	dovi7 := p
	dovi7.VideoCodecs = append([]string{"dovi7"}, p.VideoCodecs...)
	dovi7.HDRTypes = []string{"hdr10", "dovi"}
	noFLAC := p
	noFLAC.AudioCodecs = []string{"aac", "ac3", "eac3", "truehd"}
	hdr10 := hdrSource("hevc", "hdr10")
	caps := Capabilities{Encoder: "libx264", HEVCEncoder: "libx265", MaxHeight: 2160}
	for _, c := range []struct {
		name  string
		video probe.VideoStream
		ext   string
		req   Request
		mode  Mode
		codec string
	}{
		{"direct play", hdr10, ".mkv", Request{Profile: p}, ModeDirect, "truehd"},
		{"direct play of an MP4", hdr10, ".mp4", Request{Profile: p}, ModeDirect, "truehd"},
		{"Dolby Vision 7 kept", dvNew(7, 6), ".mkv", Request{Profile: dovi7}, ModeDirect, "truehd"},
		{"Dolby Vision 7 as HDR10", dvNew(7, 6), ".mkv", Request{Profile: p}, ModeAudio, "flac"},
		{"Dolby Vision 7 as HDR10, no FLAC", dvNew(7, 6), ".mkv", Request{Profile: noFLAC}, ModeAudio, "eac3"},
		{"a container the device can't open", hdr10, ".avi", Request{Profile: p}, ModeAudio, "flac"},
		{"subtitles burned in", hdr10, ".mkv", Request{Profile: p, SubtitleID: "s2"}, ModeTranscode, "eac3"},
		{"a lower quality", hdr10, ".mkv", Request{Profile: capped(p, 20_000_000)}, ModeTranscode, "eac3"},
	} {
		info := &probe.MediaInfo{DurationMs: 60000, BitRate: 60_000_000, Video: []probe.VideoStream{c.video},
			Audio:     []probe.AudioStream{{Index: 1, Codec: "truehd", Channels: 8, Default: true}},
			Subtitles: []probe.SubtitleStream{{Index: 2, Codec: "hdmv_pgs_subtitle", Image: true}}}
		d := Decide(info, c.ext, c.req, nil, caps)
		direct := c.mode == ModeDirect
		if d.Mode != c.mode || d.Audio.Codec != c.codec || d.Audio.Copy != direct {
			t.Errorf("%s: %s, sound %s (copied %v), want %s, %s", c.name, d.Mode, d.Audio.Codec, d.Audio.Copy, c.mode, c.codec)
		}
		if slices.Contains(d.Reasons, "TrueHD audio is copied only in direct play") == direct {
			t.Errorf("%s: reasons %q", c.name, d.Reasons)
		}
	}
}

// A Dolby Vision 7 film with TrueHD starts on a device that takes TrueHD
// but not that Dolby Vision: ffmpeg refused to write the copied sound, and
// the play failed before its first segment.
func TestTrueHDFilmSentAsAStreamStarts(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	clip := filepath.Join(t.TempDir(), "truehd.mkv")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=6",
		"-c:v", "mpeg4", "-g", "24", "-c:a", "truehd", "-strict", "-2", "-ac", "6", clip).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	p := androidTVTrueHD
	p.VideoCodecs = []string{"hevc10"}
	p.HDR, p.HDRTypes = true, []string{"hdr10"}
	info := &probe.MediaInfo{DurationMs: 6000, Video: []probe.VideoStream{dvNew(7, 6)},
		Audio: []probe.AudioStream{{Index: 1, Codec: "truehd", Channels: 6, SampleRate: 48000, Default: true}}}
	d := Decide(info, ".mkv", Request{Profile: p}, nil, Capabilities{})
	// The clip's picture stands in for the film's: only the sound matters.
	video := VideoPlan{Codec: "mpeg4", Copy: d.Video.Copy}
	s, err := testManager(t, ffmpeg, "software").Start(context.Background(),
		Spec{FileID: 1, PlayID: "truehd", UserID: 1, Path: clip, Mode: d.Mode, Video: video, Audio: d.Audio, BurnIn: -1})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.done:
	case <-time.After(30 * time.Second):
		t.Fatal("ffmpeg did not finish")
	}
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
}
