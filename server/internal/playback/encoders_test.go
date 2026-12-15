package playback

import (
	"strings"
	"testing"
)

func TestEncoderTable(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"libx264": "software", "hevc_videotoolbox": "videotoolbox", "h264_amf": "amf", "fake_nvenc": "nvenc", "mpeg4": "software", "copy": "software"} {
		if got := hwaccelOf(name); got != want {
			t.Errorf("hwaccelOf(%s) = %s, want %s", name, got, want)
		}
	}
	// Every hardware path has an H.264 and an HEVC encoder; software has H.264 only.
	for _, hw := range []string{"videotoolbox", "nvenc", "qsv", "vaapi", "amf", "rkmpp"} {
		h, ok1 := encoderOn(hw, "h264")
		v, ok2 := encoderOn(hw, "hevc")
		if !ok1 || !ok2 || h.name != "h264_"+hw || v.name != "hevc_"+hw {
			t.Errorf("%s: %s %v, %s %v", hw, h.name, ok1, v.name, ok2)
		}
	}
	if _, ok := encoderOn("software", "hevc"); ok {
		t.Error("software HEVC is listed")
	}
	if got := encoderArgs("mpeg4", 1_000_000, 720, false); len(got) != 2 || got[1] != "1000000" {
		t.Errorf("unknown encoder args = %v", got)
	}
}

// Rockchip's encoders are told their rate control, which they would
// otherwise pick from whether a maxrate is set; Live TV takes the same.
func TestRockchipEncoderArgs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		got  []string
		want string
	}{
		{encoderArgs("h264_rkmpp", 0, 1080, false), "-rc_mode VBR -b:v 8000000 -maxrate 8000000 -bufsize 16000000 -profile:v high"},
		{encoderArgs("hevc_rkmpp", 0, 2160, false), "-rc_mode VBR -b:v 20000000 -maxrate 20000000 -bufsize 40000000 -profile:v main -tag:v hvc1"},
		{H264RateArgs("h264_rkmpp", 4_000_000), "-rc_mode VBR -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -profile:v high"},
	} {
		if got := strings.Join(tc.got, " "); got != tc.want {
			t.Errorf("got %s\nwant %s", got, tc.want)
		}
	}
}
