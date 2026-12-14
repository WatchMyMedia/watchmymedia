package livetv

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/ffexec/ffexectest"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
)

// A broadcast's A/53 captions are video frame side data, so -sn alone does
// not leave them out. Converted video keeps them with the encoders that can
// write them, at the same moments as in the broadcast, interlaced or
// progressive, and leaves them out with VideoToolbox, which fails the
// encode with them on.
func TestLiveBroadcastCaptions(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	for _, progressive := range []bool{false, true} {
		t.Run(fmt.Sprintf("progressive=%v", progressive), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			input := filepath.Join(t.TempDir(), "broadcast.ts")
			if err := (hdhrtest.CaptionedBroadcast{Seconds: 12, Language: "eng", Captions: true, Progressive: progressive}).Write(ctx, "ffmpeg", input); err != nil {
				t.Fatal(err)
			}
			want, err := hdhrtest.ReadCaptions(ctx, "ffmpeg", input)
			if err != nil || len(want) < 5 {
				t.Fatalf("broadcast's captions: %+v %v", want, err)
			}
			source := inspectFile(t, input)
			if !source.Captions || !source.CaptionsKnown || source.AudioLanguage != "eng" || source.Interlaced == progressive {
				t.Fatalf("inspected: %+v", source)
			}
			plan := chooseLivePlan(appLiveProfile([]string{"mpegts"}, 2), source, "720")
			if plan.Mode != "video" || plan.frameDeinterlace != progressive {
				t.Fatalf("plan: %+v", plan)
			}
			for _, encoder := range []string{"libx264", "h264_videotoolbox"} {
				t.Run(encoder, func(t *testing.T) {
					if encoder == "h264_videotoolbox" && !videoToolbox(ctx) {
						t.Skip("VideoToolbox requires macOS hardware")
					}
					dir := t.TempDir()
					runLiveEncode(ctx, t, input, HLSArgsForPlan(dir, plan, encoder, 480, 2000, nil))
					got := captionsOf(ctx, t, dir, "", "segment-*.ts")
					if !liveKeepsCaptions(encoder) {
						if len(got) > 0 {
							t.Fatalf("%s wrote captions: %+v", encoder, got)
						}
						return
					}
					sameCaptions(t, got, want, 100*time.Millisecond)
				})
			}
			// The adaptive family's 30 fps rungs carry them too.
			family, err := newLiveFamily(SourceInfo{VideoCodec: "mpeg2video", AudioCodec: "ac3", AudioPresent: true, AudioChannels: 2,
				Width: 320, Height: 240, Bitrate: 2_000_000, ScanKnown: true, Interlaced: !progressive, SquarePixels: true}, appLiveProfile([]string{"fmp4"}, 2), "720")
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			runLiveEncode(ctx, t, input, family.args(dir))
			for _, rung := range []string{"low", "high"} {
				// The rungs' times are moved to start at zero.
				got := captionsOf(ctx, t, dir, rung+"-init.mp4", rung+"-segment-*.m4s")
				sameCaptions(t, got, want, 600*time.Millisecond)
			}
		})
	}
}

func inspectFile(t *testing.T, path string) SourceInfo {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source, err := InspectSample(t.Context(), "ffprobe", b[:min(len(b), InspectBytes)], 0)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func videoToolbox(ctx context.Context) bool {
	return runtime.GOOS == "darwin" && ffexec.Command(ctx, "ffmpeg", ffexec.FFmpegArgs("-f", "lavfi", "-i", "testsrc2=size=160x120", "-frames:v", "1", "-c:v", "h264_videotoolbox", "-f", "null", "-")...).Run() == nil
}

func runLiveEncode(ctx context.Context, t *testing.T, input string, args []string) {
	t.Helper()
	in, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	cmd := ffexec.Command(ctx, "ffmpeg", args...)
	cmd.Stdin = in
	if err := cmd.Run(); err != nil {
		t.Fatalf("encode: %v\n%s", err, cmd.Tail())
	}
}

// captionsOf reads the captions in an output's segments, played in order
// after init (if any).
func captionsOf(ctx context.Context, t *testing.T, dir, init, segments string) []hdhrtest.Cue {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, segments))
	if err != nil || len(names) == 0 {
		t.Fatalf("no %s in %s: %v", segments, dir, err)
	}
	slices.Sort(names)
	if init != "" {
		names = append([]string{filepath.Join(dir, init)}, names...)
	}
	var all []byte
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	played := filepath.Join(t.TempDir(), "played"+filepath.Ext(segments))
	if init != "" {
		played = strings.TrimSuffix(played, filepath.Ext(played)) + ".mp4"
	}
	if err := os.WriteFile(played, all, 0o600); err != nil {
		t.Fatal(err)
	}
	cues, err := hdhrtest.ReadCaptions(ctx, "ffmpeg", played)
	if err != nil {
		t.Fatal(err)
	}
	return cues
}

// sameCaptions says got shows what want does: every line, once, in order,
// each within off of when the broadcast shows it, apart from the last,
// which the encode may end before.
func sameCaptions(t *testing.T, got, want []hdhrtest.Cue, off time.Duration) {
	t.Helper()
	if len(got) < len(want)-1 || len(got) > len(want) {
		t.Fatalf("%d captions, want %d:\ngot  %+v\nwant %+v", len(got), len(want), got, want)
	}
	for i, cue := range got {
		if cue.Text != want[i].Text || cue.At < want[i].At-off || cue.At > want[i].At+off {
			t.Fatalf("caption %d = %+v, want %+v\ngot  %+v\nwant %+v", i, cue, want[i], got, want)
		}
	}
}

// What a channel says of its sound's language and its captions is read from
// the broadcast, and an ffprobe too old to read the frames leaves the
// captions unknown and changes nothing else.
func TestInspectCaptionsAndLanguage(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	dir := t.TempDir()
	spanish := filepath.Join(dir, "spanish.ts")
	if err := (hdhrtest.CaptionedBroadcast{Seconds: 4, Language: "spa", Captions: true}).Write(t.Context(), "ffmpeg", spanish); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "plain.ts")
	if err := (hdhrtest.CaptionedBroadcast{Seconds: 4}).Write(t.Context(), "ffmpeg", plain); err != nil {
		t.Fatal(err)
	}
	if got := inspectFile(t, spanish); !got.Captions || !got.CaptionsKnown || got.AudioLanguage != "spa" {
		t.Errorf("Spanish channel with captions: %+v", got)
	}
	if got := inspectFile(t, plain); got.Captions || !got.CaptionsKnown || got.AudioLanguage != "" {
		t.Errorf("channel without captions or a language: %+v", got)
	}
	if runtime.GOOS == "windows" {
		return
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "ffprobe")
	if err := ffexectest.WriteScript(old, "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = -analyze_frames ]; then echo \"Unrecognized option 'analyze_frames'.\" >&2; exit 1; fi\ndone\nexec '"+ffprobe+"' \"$@\"\n"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(spanish)
	if err != nil {
		t.Fatal(err)
	}
	got, err := InspectSample(t.Context(), old, b[:min(len(b), InspectBytes)], 0)
	want := inspectFile(t, spanish)
	want.Captions, want.CaptionsKnown = false, false
	if err != nil || got != want {
		t.Errorf("with an older ffprobe: %+v %v, want %+v", got, err, want)
	}
}

// The Apple apps' master says what the output's video carries: the
// broadcast's captions where it is copied or converted by an encoder that
// keeps them, none where it carries none, and nothing where the inspection
// couldn't tell, so that the player looks.
func TestLiveMasterCaptions(t *testing.T) {
	t.Parallel()
	captioned := SourceInfo{Captions: true, CaptionsKnown: true, AudioLanguage: "spa"}
	plain := SourceInfo{CaptionsKnown: true, AudioLanguage: "eng"}
	for _, tc := range []struct {
		source    SourceInfo
		converted bool
		encoder   string
		want      outputCaptions
	}{
		{captioned, false, "", captionsCC1},
		{captioned, true, "libx264", captionsCC1},
		{captioned, true, "h264_nvenc", captionsCC1},
		{captioned, true, "h264_videotoolbox", captionsNone},
		{captioned, true, "h264_amf", captionsNone},
		{plain, false, "", captionsNone},
		{plain, true, "libx264", captionsNone},
		{SourceInfo{}, false, "", captionsUnknown},
		{SourceInfo{}, true, "libx264", captionsUnknown},
		{SourceInfo{}, true, "h264_videotoolbox", captionsNone},
	} {
		if got := captionsOut(tc.source, tc.converted, tc.encoder); got != tc.want {
			t.Errorf("captionsOut(%+v, %v, %s) = %d, want %d", tc.source, tc.converted, tc.encoder, got, tc.want)
		}
	}
	view := SessionView{RenditionBitrate: 6_000_000}
	for _, tc := range []struct {
		source   SourceInfo
		captions outputCaptions
		want     string
	}{
		{captioned, captionsCC1, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="es",DEFAULT=YES,AUTOSELECT=YES` + "\n" +
			`#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="Spanish",LANGUAGE="es",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"` + "\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=6000000,AUDIO="audio",CLOSED-CAPTIONS="cc"` + "\n"},
		{plain, captionsNone, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="en",DEFAULT=YES,AUTOSELECT=YES` + "\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=6000000,AUDIO="audio",CLOSED-CAPTIONS=NONE` + "\n"},
		{SourceInfo{}, captionsUnknown, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="und",DEFAULT=YES,AUTOSELECT=YES` + "\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=6000000,AUDIO="audio"` + "\n"},
		{SourceInfo{Captions: true, CaptionsKnown: true}, captionsCC1, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="und",DEFAULT=YES,AUTOSELECT=YES` + "\n" +
			`#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="Captions",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"` + "\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=6000000,AUDIO="audio",CLOSED-CAPTIONS="cc"` + "\n"},
	} {
		want := "#EXTM3U\n#EXT-X-VERSION:7\n" + tc.want + "live.m3u8\n"
		if got := string(liveMaster(view, tc.source, tc.captions)); got != want {
			t.Errorf("master:\n%s\nwant:\n%s", got, want)
		}
	}

	// An adaptive family's master is the same for other players, and has
	// the same added for the Apple apps.
	family, err := newLiveFamily(SourceInfo{VideoCodec: "mpeg2video", AudioCodec: "ac3", AudioPresent: true, AudioChannels: 2,
		Width: 1280, Height: 720, Bitrate: 8_000_000, ScanKnown: true, SquarePixels: true}, appLiveProfile([]string{"fmp4"}, 2), "720")
	if err != nil {
		t.Fatal(err)
	}
	codecs := [2]string{"avc1.64001e", "avc1.64001f"}
	plainMaster := string(family.masterText(codecs, false))
	const audio = `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",DEFAULT=YES,AUTOSELECT=YES,CHANNELS="2",URI="audio-live.m3u8"` + "\n"
	if !strings.Contains(plainMaster, audio) || strings.Contains(plainMaster, "CLOSED-CAPTIONS") || strings.Count(plainMaster, `,AUDIO="audio",VIDEO-RANGE=SDR`) != 2 {
		t.Errorf("family master:\n%s", plainMaster)
	}
	for captions, want := range map[outputCaptions][2]string{
		captionsCC1: {`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Main",LANGUAGE="es",DEFAULT=YES,AUTOSELECT=YES,CHANNELS="2",URI="audio-live.m3u8"` + "\n" +
			`#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID="cc",NAME="Spanish",LANGUAGE="es",DEFAULT=NO,AUTOSELECT=YES,INSTREAM-ID="CC1"` + "\n", `,AUDIO="audio",CLOSED-CAPTIONS="cc",VIDEO-RANGE=SDR`},
		captionsNone:    {`LANGUAGE="es",DEFAULT=YES`, `,AUDIO="audio",CLOSED-CAPTIONS=NONE,VIDEO-RANGE=SDR`},
		captionsUnknown: {`LANGUAGE="es",DEFAULT=YES`, `,AUDIO="audio",VIDEO-RANGE=SDR`},
	} {
		family.language, family.captions = "es", captions
		apple := string(family.masterText(codecs, true))
		if !strings.Contains(apple, want[0]) || strings.Count(apple, want[1]+"\n") != 2 || strings.Count(apple, "\n") != strings.Count(plainMaster, "\n")+strings.Count(want[0], "\n")-1 && captions == captionsCC1 {
			t.Errorf("Apple apps' family master (%d):\n%s", captions, apple)
		}
		if apple == plainMaster || string(family.masterText(codecs, false)) != plainMaster {
			t.Errorf("other players' family master changed (%d)", captions)
		}
	}
}
