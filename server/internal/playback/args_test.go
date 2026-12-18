package playback

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// argsGolden is every case of argCases as Manager.args built it before
// ffmpeg's arguments became a function of the machine's capabilities and
// paths (WMM_UPDATE_GOLDEN=1 writes it to testdata/ for the next build to
// embed). It is compiled in rather than read, so Go's test cache checks it
// by content.
//
//go:embed testdata/ffmpeg_args.txt
var argsGolden string

// argDir is the session folder the cases write into. Only the arguments
// built from it hold the platform's separator, which argText writes as /.
var argDir = filepath.Join(string(filepath.Separator)+"sessions", "s1")

// argCase is one session's spec and the capabilities its ffmpeg runs with.
type argCase struct {
	name string
	caps Capabilities
	spec Spec
}

// argCases are specs of every kind a session runs: copied, converted, tone
// mapped, subtitles burned in from the file, a sidecar and a picture track,
// sound runs, init runs, downloads, a shared rung, event runs and a file
// still being written, on the processor and on hardware. Hardware whose
// arguments name a render node found on the machine (QSV and VAAPI on
// Linux) is left out, so the text is the same on every platform.
func argCases() []argCase {
	one, zero := 1, 0
	sw := Capabilities{FFmpeg: "ffmpeg", Encoders: []string{"libx264"}, Encoder: "libx264", HWAccel: "software", MaxHeight: 1080,
		ToneMap: true, LibASS: true, Overlay: true, DoviToneMap: true, zscale: true, doviStrip: true}
	bare := Capabilities{FFmpeg: "ffmpeg", Encoder: "libx264", HWAccel: "software", MaxHeight: 1080}
	vt := Capabilities{FFmpeg: "ffmpeg", Encoders: []string{"h264_videotoolbox", "hevc_videotoolbox", "libx264"}, Encoder: "h264_videotoolbox",
		HEVCEncoder: "hevc_videotoolbox", HWAccel: "videotoolbox", MaxHeight: 2160, GPUFilters: true, ToneMap: true, LibASS: true, Overlay: true, gpuToneMap: true}
	nv := Capabilities{FFmpeg: "ffmpeg", Encoders: []string{"h264_nvenc", "hevc_nvenc", "libx264"}, Encoder: "h264_nvenc", HEVCEncoder: "hevc_nvenc",
		HWAccel: "nvenc", MaxHeight: 2160, Device: &one, GPUFilters: true, ToneMap: true, LibASS: true, Overlay: true, gpuToneMap: true, zscale: true}
	swNoDovi := sw
	swNoDovi.DoviToneMap = false
	nvTenBit := nv
	nvTenBit.tenBitOnCPU = true
	amf := Capabilities{FFmpeg: "ffmpeg", Encoders: []string{"h264_amf", "libx264"}, Encoder: "h264_amf", HWAccel: "amf", MaxHeight: 1080, Device: &zero, zscale: true}

	const path = "/media/Films/Film: Part 1's Cut [2160p].mkv"
	keys := []int64{0, 6_000_000, 12_000_000, 18_000_000, 24_000_000, 30_000_000, 36_000_000, 42_000_000, 48_000_000, 54_000_000}
	vod := &VODOptions{DurationMs: 60_000, Keyframes: keys, FrameRate: 24}
	copied := Spec{FileID: 1, PlayID: "p", UserID: 1, Path: path, Mode: ModeRemux, BurnIn: -1, VOD: vod, run: 1,
		Video: VideoPlan{Codec: "h264", Copy: true, Width: 1920, Height: 1080}, Audio: AudioPlan{Index: 1, Copy: true}}
	converted := Spec{FileID: 1, PlayID: "p", UserID: 1, Path: path, Mode: ModeTranscode, BurnIn: -1, VOD: vod, run: 1,
		Video: VideoPlan{Codec: "h264", Width: 1280, Height: 720}, Audio: AudioPlan{Index: 1, Copy: true}}
	sound := Spec{FileID: 1, PlayID: "p", UserID: 1, Path: path, Mode: ModeAudio, BurnIn: -1, VOD: vod, run: 1,
		Video: VideoPlan{Codec: "h264", Copy: true}, Audio: AudioPlan{Index: 1, Codec: "aac", Channels: 2, sourceRate: 48_000}}
	hdr := converted
	hdr.Video = VideoPlan{Codec: "h264", Height: 1080, HDR: "hdr10", BitDepth: 10, ToneMap: true}

	with := func(s Spec, f func(*Spec)) Spec { f(&s); return s }
	return []argCase{
		{"copy from the start", sw, copied},
		{"copy, a seeked run", sw, with(copied, func(s *Spec) { s.StartMs, s.run = 30_500, 3 })},
		{"copy keeping Dolby Vision 5", sw, with(copied, func(s *Spec) {
			s.Video = VideoPlan{Codec: "hevc", Copy: true, KeepDV: true, DVProfile: 5, HDR: "dolbyvision"}
		})},
		{"copy keeping Dolby Vision 8", sw, with(copied, func(s *Spec) { s.Video = VideoPlan{Codec: "hevc", Copy: true, KeepDV: true, DVProfile: 8} })},
		{"copy without Dolby Vision", sw, with(copied, func(s *Spec) { s.Video = VideoPlan{Codec: "hevc", Copy: true, StripDV: true} })},
		{"copy without Dolby Vision, no dovi_rpu", bare, with(copied, func(s *Spec) { s.Video = VideoPlan{Codec: "hevc", Copy: true, StripDV: true} })},
		{"copy of HEVC", sw, with(copied, func(s *Spec) { s.Video = VideoPlan{Codec: "hevc", Copy: true} })},
		{"sound converted", sw, with(sound, func(s *Spec) { s.StartMs, s.run = 12_250, 2 })},
		{"sound converted to E-AC-3 with effects", sw, with(sound, func(s *Spec) {
			s.Audio = AudioPlan{Index: 2, Codec: "eac3", Channels: 6, Effects: AudioEffects{Dialogue: EffectMedium, Loudness: EffectHigh},
				sourceLayout: "5.1(side)", sourceChannels: 6, sourceRate: 48_000}
		})},
		{"sound converted to FLAC", sw, with(sound, func(s *Spec) {
			s.Audio = AudioPlan{Index: 1, Codec: "flac", Channels: 2, sourceRate: 44_100}
			s.StartMs = 6_000
		})},
		{"a sound run", sw, with(sound, func(s *Spec) { s.soundOnly, s.run, s.StartMs = true, 3, 10_000 })},
		{"an init run", sw, with(copied, func(s *Spec) { s.initOnly, s.run = true, 0 })},
		{"an init run of five seconds", sw, with(sound, func(s *Spec) { s.initOnly, s.initSeconds, s.run = true, 5, 0 })},
		{"converted from the start", sw, converted},
		{"converted, a seeked run", sw, with(converted, func(s *Spec) { s.StartMs, s.run = 36_000, 4 })},
		{"converted with sound converted", sw, with(converted, func(s *Spec) {
			s.Audio = AudioPlan{Index: 1, Codec: "aac", Channels: 2, sourceRate: 48_000}
			s.StartMs = 18_000
		})},
		{"converted to a bit rate", sw, with(converted, func(s *Spec) { s.MaxBitrate = 3_000_000 })},
		{"converted by height only", sw, with(converted, func(s *Spec) { s.Video = VideoPlan{Codec: "h264", Height: 480} })},
		{"deinterlaced", sw, with(converted, func(s *Spec) { s.Video.Deinterlace = true })},
		{"tone mapped", sw, hdr},
		{"tone mapped without zscale", bare, hdr},
		{"Dolby Vision 5 tone mapped through its RPU", sw, with(hdr, func(s *Spec) { s.Video.HDR = "dolbyvision" })},
		{"Dolby Vision 5 tone mapped without tonemapx", swNoDovi, with(hdr, func(s *Spec) { s.Video.HDR = "dolbyvision" })},
		{"a download", sw, with(converted, func(s *Spec) { s.Download, s.SessionID, s.PlayID = true, "o-1", "" })},
		{"text burned in from the file", sw, with(converted, func(s *Spec) { s.BurnIn, s.BurnInSub = 3, 1 })},
		{"text burned in without libass", bare, with(converted, func(s *Spec) { s.BurnIn, s.BurnInSub = 3, 1 })},
		{"a sidecar burned in", sw, with(converted, func(s *Spec) { s.BurnInFile = "/media/Films/Film: Part 1's Cut [2160p].en.srt" })},
		{"a picture track at the start", sw, with(converted, func(s *Spec) { s.BurnIn, s.BurnInImage = 4, true })},
		{"a picture track later", sw, with(converted, func(s *Spec) { s.BurnIn, s.BurnInImage, s.StartMs, s.run = 4, true, 36_000, 2 })},
		{"a picture track later, shown later", sw, with(converted, func(s *Spec) {
			s.BurnIn, s.BurnInImage, s.StartMs, s.BurnInTimingMs = 4, true, 36_000, 1_500
		})},
		{"a picture track at the start, shown earlier", sw, with(converted, func(s *Spec) { s.BurnIn, s.BurnInImage, s.BurnInTimingMs = 4, true, -800 })},
		{"a picture track without the overlay", bare, with(converted, func(s *Spec) { s.BurnIn, s.BurnInImage, s.StartMs = 4, true, 36_000 })},
		{"a shared rung", sw, with(converted, func(s *Spec) { s.SharedOutput, s.ReserveSlot, s.sharedKey, s.StartMs = true, true, "k", 12_000 })},
		{"VideoToolbox", vt, with(converted, func(s *Spec) { s.Video = VideoPlan{Codec: "h264", Width: 1920, Height: 1080}; s.StartMs = 6_000 })},
		{"VideoToolbox tone mapping", vt, hdr},
		{"VideoToolbox HEVC keeping HDR", vt, with(converted, func(s *Spec) {
			s.Video = VideoPlan{Codec: "hevc", Encoder: "hevc_videotoolbox", Width: 3840, Height: 2160, HDR: "hdr10", BitDepth: 10}
		})},
		{"VideoToolbox, a picture track later", vt, with(hdr, func(s *Spec) { s.BurnIn, s.BurnInImage, s.StartMs, s.Video.BitDepth = 3, true, 36_000, 8 })},
		{"VideoToolbox, text burned in", vt, with(hdr, func(s *Spec) { s.BurnIn, s.BurnInSub = 3, 1 })},
		{"VideoToolbox, deinterlaced on the processor", vt, with(converted, func(s *Spec) { s.Video.Deinterlace = true })},
		{"NVENC on a second GPU", nv, with(hdr, func(s *Spec) { s.StartMs = 24_000 })},
		{"NVENC keeping HDR", nv, with(converted, func(s *Spec) {
			s.Video = VideoPlan{Codec: "hevc", Encoder: "hevc_nvenc", Height: 2160, HDR: "hdr10", BitDepth: 10}
		})},
		{"NVENC, 10-bit on the processor", nvTenBit, with(converted, func(s *Spec) { s.Video.BitDepth = 10 })},
		{"NVENC fallen back to software", nv, with(converted, func(s *Spec) { s.Video.Encoder = "libx264" })},
		{"AMF with its filters on the processor", amf, converted},
		{"AMF, a sidecar burned in", amf, with(converted, func(s *Spec) { s.BurnInFile = "/subs/film.srt" })},
		{"an event copy", sw, with(copied, func(s *Spec) { s.VOD, s.run, s.StartMs, s.eventChunk = nil, 0, 5_000, 30*time.Second })},
		{"an event copy ending before a keyframe", sw, with(copied, func(s *Spec) { s.VOD, s.run, s.StartMs, s.eventRunUs = nil, 0, 6_000, 29_958_333 })},
		{"an event conversion", sw, with(converted, func(s *Spec) { s.VOD, s.run, s.StartMs = nil, 0, 2_000 })},
		{"an event picture track later", sw, with(converted, func(s *Spec) {
			s.VOD, s.run, s.StartMs, s.BurnIn, s.BurnInImage, s.BurnInTimingMs = nil, 0, 40_000, 4, true, 700
		})},
		{"a recording still being written", sw, with(converted, func(s *Spec) {
			s.VOD, s.run, s.StartMs, s.growingInputStartMs, s.eventChunk = nil, 0, 65_000, 61_500, 30*time.Second
			s.Growing = func(context.Context, int64) (GrowingInput, error) { return GrowingInput{}, nil }
		})},
	}
}

// argText is a case's arguments as the golden file has them: one a line,
// the session folder written with / on every platform.
func argText(args []string) string {
	var b strings.Builder
	for _, a := range args {
		b.WriteString(strings.ReplaceAll(a, argDir+string(filepath.Separator), "/sessions/s1/"))
		b.WriteByte('\n')
	}
	return b.String()
}

// The arguments of every kind of session are what they were, byte for
// byte: the machine that runs ffmpeg changes nothing on this server.
func TestArgsUnchanged(t *testing.T) {
	t.Parallel()
	var got strings.Builder
	for _, c := range argCases() {
		spec := c.spec
		caps := c.caps
		spec.caps = &caps
		got.WriteString("# " + c.name + "\n")
		got.WriteString(argText((&Manager{}).args(spec, argDir)))
		got.WriteByte('\n')
	}
	if os.Getenv("WMM_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(filepath.FromSlash("testdata/ffmpeg_args.txt"), []byte(got.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	// Git on Windows checks text files out with CRLF line endings.
	want := strings.ReplaceAll(argsGolden, "\r\n", "\n")
	if got.String() == want {
		return
	}
	gotCases, wantCases := strings.Split(got.String(), "\n\n"), strings.Split(want, "\n\n")
	for i := range max(len(gotCases), len(wantCases)) {
		var g, w string
		if i < len(gotCases) {
			g = gotCases[i]
		}
		if i < len(wantCases) {
			w = wantCases[i]
		}
		if g != w {
			t.Errorf("arguments changed:\n got:\n%s\nwant:\n%s", g, w)
		}
	}
}
