package hdhrtest

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec"
)

func TestCaptionedBroadcast(t *testing.T) {
	t.Parallel()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	for name, b := range map[string]CaptionedBroadcast{
		"interlaced":  {Seconds: 7, Language: "spa", Captions: true},
		"progressive": {Seconds: 7, Captions: true, Progressive: true},
		"none":        {Seconds: 3, Language: "eng"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "broadcast.ts")
			if err := b.Write(t.Context(), ffmpeg, path); err != nil {
				t.Fatal(err)
			}
			out, err := ffexec.Command(t.Context(), ffprobe, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream_tags=language", "-of", "csv=p=0", path).Output()
			if err != nil || strings.TrimSpace(string(out)) != b.Language {
				t.Errorf("language %q %v", out, err)
			}
			cues, err := ReadCaptions(t.Context(), ffmpeg, path)
			if err != nil {
				t.Fatal(err)
			}
			if !b.Captions {
				if len(cues) > 0 {
					t.Errorf("captions in a broadcast without: %+v", cues)
				}
				return
			}
			// A caption every two seconds, shown by its end of caption, 15
			// pictures into its two seconds.
			if len(cues) < b.Seconds/2 {
				t.Fatalf("%d captions in %d s: %+v", len(cues), b.Seconds, cues)
			}
			for i, cue := range cues {
				at := time.Duration(i)*2*time.Second*1001/1000 + 500*time.Millisecond
				if cue.Text != CaptionText(i) || cue.At < at-50*time.Millisecond || cue.At > at+50*time.Millisecond {
					t.Errorf("caption %d = %+v, want %q at %v", i, cue, CaptionText(i), at)
				}
			}
		})
	}
}
