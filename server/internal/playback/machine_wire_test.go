package playback

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fieldsOf are the names of struct v's fields.
func fieldsOf(v any) []string {
	t := reflect.TypeOf(v)
	names := make([]string, t.NumField())
	for i := range names {
		names[i] = t.Field(i).Name
	}
	return names
}

// checkAllSet fails for each of v's fields left at its zero value but
// those named in except: a field added to the type is then added to the
// test, and to the wire form.
func checkAllSet(t *testing.T, what string, v any, except ...string) {
	t.Helper()
	rv := reflect.ValueOf(v)
	for i := range rv.NumField() {
		name := rv.Type().Field(i).Name
		if rv.Field(i).IsZero() && !slices.Contains(except, name) {
			t.Errorf("%s.%s is not set in this test: set it, and send it to other machines if their ffmpeg's arguments read it", what, name)
		}
	}
}

// fullPlacedSpec is a play that may be placed with every field its
// arguments are built from set.
func fullPlacedSpec() Spec {
	sp := Spec{FileID: 9, PlayID: "p", UserID: 3, Path: "/srv/library/Film (2020)/Film.mkv", Mode: ModeTranscode, StartMs: 61_000,
		Video: VideoPlan{Codec: "hevc", Width: 1920, Height: 800, HDR: "hdr10", DVProfile: 8, BitDepth: 10, ToneMap: true, Encoder: "hevc_videotoolbox",
			KeepDV: true, StripDV: true, Deinterlace: true, Turned: true},
		Audio: AudioPlan{Index: 2, Codec: "eac3", Channels: 6, Bitrate: 640_000, Effects: AudioEffects{Dialogue: "high", Loudness: "medium"},
			sourceLayout: "5.1(side)", sourceChannels: 6, filters: AudioFilters{NoDialogueEnhance: true, NoCompressor: true, NoLimiter: true}, sourceRate: 48_000},
		MaxBitrate: 8_000_000, BurnIn: 3, BurnInImage: true, BurnInSub: 1, BurnInFile: "/srv/library/Film (2020)/Film.en.srt", BurnInTimingMs: -250,
		VOD: &VODOptions{DurationMs: 7_200_000, StartUs: new(int64(1_400_000)), Keyframes: []int64{0, 6e6}, FrameRate: 23.976, Bandwidth: 9e6, VideoRange: "PQ", Codecs: "hvc1",
			SeparateAudio: true, AudioChannels: 6, AudioLanguage: "en", DeclaredAudio: "en", NoClosedCaptions: true}}
	sp.run, sp.preRollMs = 4, 3000
	return sp
}

// A run is sent to another machine as what its ffmpeg's arguments are
// built from and no path of this server's: built there with the same
// capabilities, its arguments are this server's but for the paths, which
// are the machine's own.
func TestJobWire(t *testing.T) {
	t.Parallel()
	spec := fullPlacedSpec()
	// A placed play converts its video; its sound copied is tried below.
	checkAllSet(t, "VideoPlan", spec.Video, "Copy")
	checkAllSet(t, "AudioPlan", spec.Audio, "Copy", "None")
	// Every field of Spec is sent, or is the server's own business, or
	// belongs to plays that are never placed (placeable).
	sent := []string{"Mode", "StartMs", "Video", "Audio", "MaxBitrate", "BurnIn", "BurnInImage", "BurnInSub", "BurnInFile", "BurnInTimingMs", "VOD", "run", "Path", "preRollMs"}
	notSent := []string{
		"FileID", "PlayID", "UserID", "SessionID", "PreservePrevious", "caps", // this server's bookkeeping, and the machine's own capabilities
		"Growing", "growingInputStartMs", "EventMaster", "Keyframes", "eventChunk", "eventRunUs", // event and growing plays
		"Download", "SharedOutput", "sharedKey", "ReserveSlot", "initOnly", "initSeconds", "soundOnly", "keyUs", // never placed
	}
	for _, f := range fieldsOf(Spec{}) {
		if !slices.Contains(sent, f) && !slices.Contains(notSent, f) {
			t.Errorf("Spec.%s is new: send it in MarshalJob, or say here why another machine needs none of it", f)
		}
	}

	job := Job{Session: "abc", Dir: "/srv/transcode/abc", LowPriority: true, Awaited: true, spec: spec}
	b, err := MarshalJob(job)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("/srv")) {
		t.Fatalf("the job names a path on the server: %s", b)
	}
	got, err := UnmarshalJob(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Session != "abc" || got.Dir != "" || !got.LowPriority || !got.Awaited || got.Name() != "r4" {
		t.Errorf("job %+v, name %s", got, got.Name())
	}
	if src, sub := got.Inputs(); src != ".mkv" || sub != ".srt" {
		t.Errorf("inputs %q %q", src, sub)
	}
	g := got.spec
	if !reflect.DeepEqual(g.Video, spec.Video) || !reflect.DeepEqual(g.Audio, spec.Audio) {
		t.Errorf("plans\n%+v\n%+v\nwant\n%+v\n%+v", g.Video, g.Audio, spec.Video, spec.Audio)
	}
	if g.Mode != spec.Mode || g.StartMs != spec.StartMs || g.MaxBitrate != spec.MaxBitrate || g.BurnIn != spec.BurnIn || g.BurnInImage != spec.BurnInImage ||
		g.BurnInSub != spec.BurnInSub || g.BurnInTimingMs != spec.BurnInTimingMs || g.VOD.FrameRate != spec.VOD.FrameRate || g.run != spec.run || g.preRollMs != spec.preRollMs || !reflect.DeepEqual(g.VOD.StartUs, spec.VOD.StartUs) {
		t.Errorf("spec %+v", g)
	}

	// A file with no sound says so, or the machine would map its picture twice.
	silent := spec
	silent.Audio = AudioPlan{None: true}
	if b, err = MarshalJob(Job{spec: silent}); err != nil {
		t.Fatal(err)
	}
	if got, err := UnmarshalJob(b); err != nil || got.spec.Audio != silent.Audio {
		t.Errorf("no sound came back as %+v (%v)", got.spec.Audio, err)
	}

	// The machine's own paths, and any capabilities: the arguments match
	// this server's for the same.
	own := Files{Source: "http://127.0.0.1:4000/x/source.mkv", PictureSubtitles: "http://127.0.0.1:4000/x/source.mkv",
		TextSubtitles: "http://127.0.0.1:4000/x/source.mkv", Sidecar: "/work/job/sidecar.srt", Out: "/work/job"}
	gpu := 1
	for _, caps := range []Capabilities{
		{Encoder: "libx264", HWAccel: "software", LibASS: true, Overlay: true, zscale: true},
		{Encoder: "hevc_videotoolbox", HEVCEncoder: "hevc_videotoolbox", HWAccel: "videotoolbox", GPUFilters: true, LibASS: true, Overlay: true, DoviToneMap: true, gpuToneMap: true},
		{Encoder: "h264_vaapi", HEVCEncoder: "hevc_vaapi", HWAccel: "vaapi", Device: &gpu, GPUFilters: true, tenBitOnCPU: true, doviStrip: true},
	} {
		for _, burn := range []func(*Spec){
			func(*Spec) {},
			func(s *Spec) { s.BurnInImage = false },                    // a text track inside the file
			func(s *Spec) { s.BurnIn, s.BurnInImage = -1, false },      // the sidecar
			func(s *Spec) { s.BurnIn, s.BurnInFile = -1, "" },          // none
			func(s *Spec) { s.Video.ToneMap, s.Video.HDR = false, "" }, // SDR
			func(s *Spec) { s.Audio.Copy = true },                      // the sound copied
		} {
			sp := spec
			burn(&sp)
			b, err := MarshalJob(Job{Session: "abc", spec: sp})
			if err != nil {
				t.Fatal(err)
			}
			there, err := UnmarshalJob(b)
			if err != nil {
				t.Fatal(err)
			}
			want := Job{spec: sp}.Args(caps, own)
			if args := there.Args(caps, own); !slices.Equal(args, want) {
				t.Errorf("%s: arguments differ\n%q\nwant\n%q", caps.Encoder, args, want)
			}
			for _, a := range want {
				if strings.Contains(a, "/srv") {
					t.Errorf("an argument names the server's path: %q", a)
				}
			}
		}
	}
}

// Only a run that may run elsewhere is sent, and only such a run is read:
// a remux, a download, a sound run or an unknown field is refused.
func TestJobWireRefuses(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(*Spec){
		"a copy":       func(s *Spec) { s.Video.Copy = true },
		"a remux":      func(s *Spec) { s.Mode = ModeRemux },
		"an event":     func(s *Spec) { s.VOD = nil },
		"a download":   func(s *Spec) { s.Download = true },
		"a sound run":  func(s *Spec) { s.soundOnly = true },
		"an init run":  func(s *Spec) { s.initOnly = true },
		"a shared one": func(s *Spec) { s.SharedOutput = true },
	} {
		sp := fullPlacedSpec()
		edit(&sp)
		if _, err := MarshalJob(Job{spec: sp}); !errors.Is(err, errNotPlaceable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b, err := MarshalJob(Job{spec: fullPlacedSpec()})
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(string) string{
		"an unknown field": func(s string) string { return strings.Replace(s, `{`, `{"rm":"-rf",`, 1) },
		"a copy":           func(s string) string { return strings.Replace(s, `"copy":false`, `"copy":true`, 1) },
		"a path":           func(s string) string { return strings.Replace(s, `"source":".mkv"`, `"source":"/../../etc/passwd"`, 1) },
		"no run":           func(s string) string { return strings.Replace(s, `"run":4`, `"run":0`, 1) },
	} {
		if _, err := UnmarshalJob([]byte(edit(string(b)))); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}

// A machine's capabilities reach the server whole, with what the API
// leaves out of them.
func TestCapabilitiesWire(t *testing.T) {
	t.Parallel()
	gpu := 2
	caps := Capabilities{FFmpeg: "/usr/lib/watchmymedia/ffmpeg", Encoders: []string{"libx264", "h264_nvenc"}, Encoder: "h264_nvenc", HEVCEncoder: "hevc_nvenc",
		HWAccel: "nvenc", MaxHeight: 2160, Speed4K: 140, Device: &gpu, Diagnostics: []HardwareDiagnostic{{Encoder: "h264_nvenc", Stage: "4k", OK: true, Device: &gpu, Detail: "fine", FPS: 140}},
		GPUFilters: true, ToneMap: true, LibASS: true, Overlay: true, Detected: time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC),
		HardwareUnreachable: "h264_qsv", DoviToneMap: true, zscale: true, gpuToneMap: true, doviStrip: true, tenBitOnCPU: true,
		audio: AudioFilters{NoDialogueEnhance: true}, speed1080: 310, processor1080: 90}
	checkAllSet(t, "Capabilities", caps, "placement", "gpuFailed") // this server's own of a play
	b, err := MarshalCapabilities(caps)
	if err != nil {
		t.Fatal(err)
	}
	got, err := UnmarshalCapabilities(b)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Detected.Equal(caps.Detected) {
		t.Errorf("detected %v", got.Detected)
	}
	got.Detected = caps.Detected
	if !reflect.DeepEqual(got, caps) {
		t.Errorf("capabilities\n%+v\nwant\n%+v", got, caps)
	}
	if ConversionLimit(got) != ConversionsForSpeed(140) || ConversionLimit(Capabilities{Encoder: "libx264", HWAccel: "software"}) != defaultConversions {
		t.Errorf("limits %d, %d", ConversionLimit(got), ConversionLimit(Capabilities{}))
	}
	if _, err := UnmarshalCapabilities([]byte(`{"caps":{}}`)); err == nil {
		t.Error("capabilities with no encoder were read")
	}
}
