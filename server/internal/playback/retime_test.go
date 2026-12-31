package playback

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A subtitle made for 25 frames a second, on a film at 23.976 that starts
// 2 s later: every time is stretched and then moved, a cue's end too, and
// what a cue looks like stays.
func TestRetimeSubtitle(t *testing.T) {
	t.Parallel()
	const speed = 25 / (24000.0 / 1001)
	vtt := "WEBVTT\n\n00:00:10.000 --> 00:00:12.000 line:90%\nFirst\n\n00:40:00.000 --> 00:40:02.000\nLater\nTwo lines\n"
	ass := "[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:10.00,0:00:12.00,Default,,0,0,0,,First, with a comma\nComment: 0,0:00:10.00,0:00:12.00,Default,,0,0,0,,Kept\n"
	for _, c := range []struct {
		name, format, in string
		r                Retime
		want             string
	}{
		{"nothing to change", "webvtt", vtt, Retime{Speed: 1}, vtt},
		{"stretched and later", "webvtt", vtt, Retime{Speed: speed, ShiftMs: 2_000},
			"WEBVTT\n\n00:00:12.427 --> 00:00:14.513 line:90%\nFirst\n\n00:41:44.500 --> 00:41:46.585\nLater\nTwo lines\n\n"},
		{"one that would end before the film starts", "webvtt", vtt, Retime{ShiftMs: -12_000},
			"WEBVTT\n\n00:39:48.000 --> 00:39:50.000\nLater\nTwo lines\n\n"},
		{"ass", "ass", ass, Retime{Speed: speed, ShiftMs: 2_000},
			"[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:12.43,0:00:14.51,Default,,0,0,0,,First, with a comma\nComment: 0,0:00:10.00,0:00:12.00,Default,,0,0,0,,Kept\n"},
	} {
		if got := string(RetimeSubtitle([]byte(c.in), c.format, c.r)); got != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, got, c.want)
		}
	}
	// A person's timing goes on top of the server's: it isn't stretched.
	if r := (Retime{Speed: speed, ShiftMs: 2_000}).Later(-500); r.ShiftMs != 1_500 || r.Speed != speed {
		t.Errorf("later: %+v", r)
	}
}

func TestCueStarts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		format, in string
		want       []int64
	}{
		{"webvtt", "WEBVTT\n\n00:00:05.500 --> 00:00:06.000\nB\n\n00:00:01.250 --> 00:00:02.000\nA\n\n00:00:01.250 --> 00:00:02.000\nAt the same time\n", []int64{1250, 5500}},
		{"ass", "[Events]\nDialogue: 0,0:01:00.10,0:01:02.00,Default,,0,0,0,,A\nComment: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Not shown\n", []int64{60_100}},
		{TimesFormat, "40\n1000\n", []int64{40, 1000}},
	} {
		if got := CueStarts([]byte(c.in), c.format); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.format, got, c.want)
		}
	}
}

// A subtitle from outside the video is converted once for each version of
// it and each change of its times, and never mistaken for another: not for
// the one that had its number before, nor for the one whose place it took.
func TestOutsideIsMadeOnce(t *testing.T) {
	t.Parallel()
	bin, runs := slowFFmpeg(t, "0")
	dir := t.TempDir()
	srt := filepath.Join(dir, "The Quiet Station.en.srt")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(srt, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("1\n00:00:01,000 --> 00:00:02,000\nHi\n")
	subs := NewSubtitles(bin, filepath.Join(dir, "subs"))
	subs.ReadsAtNormalPriority()
	t.Cleanup(subs.Close)
	side := Sidecar{Path: srt, Codec: "subrip"}
	read := func(r Retime, want string) string {
		t.Helper()
		path, err := subs.OutsideFile(t.Context(), side, "webvtt", r)
		if err != nil {
			t.Fatal(err)
		}
		b, err := subs.Outside(t.Context(), side, "webvtt", r)
		if err != nil || !strings.Contains(string(b), want) {
			t.Fatalf("%v: %q, %v, want %s", r, b, err, want)
		}
		return path
	}
	asItCame := read(Retime{}, "00:00:01.000 --> ")
	moved := read(Retime{ShiftMs: 500}, "00:00:01.500 --> ")
	st, _ := os.Stat(moved)
	if again := read(Retime{ShiftMs: 500}, "00:00:01.500 --> "); again != moved || moved == asItCame {
		t.Errorf("paths: %s, then %s; as it came %s", moved, again, asItCame)
	}
	if st2, _ := os.Stat(moved); !st2.ModTime().Equal(st.ModTime()) {
		t.Error("the moved copy was written again")
	}
	if n := countRuns(t, runs); n != 1 {
		t.Errorf("%d conversions of one subtitle, want 1", n)
	}
	// Another file in its place, even an older one of the same size.
	write("1\n00:00:03,000 --> 00:00:04,000\nYo\n")
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(srt, old, old); err != nil {
		t.Fatal(err)
	}
	if again := read(Retime{}, "00:00:01.000 --> "); again == asItCame || countRuns(t, runs) != 2 {
		t.Error("the replaced subtitle was served from the old one's copy")
	}

	// One already in the wanted format is read where it is.
	vtt := Sidecar{Path: filepath.Join(dir, "The Quiet Station.fr.vtt"), Codec: "webvtt"}
	if err := os.WriteFile(vtt.Path, []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nBonjour\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if path, err := subs.OutsideFile(t.Context(), vtt, "webvtt", Retime{}); err != nil || path != vtt.Path {
		t.Errorf("a WebVTT file: %s, %v", path, err)
	}
	if path, err := subs.OutsideFile(t.Context(), vtt, "webvtt", Retime{ShiftMs: 1}); err != nil || path == vtt.Path {
		t.Errorf("a WebVTT file moved: %s, %v", path, err)
	}
	if _, err := subs.Outside(t.Context(), Sidecar{Path: filepath.Join(dir, "gone.srt"), Codec: "subrip"}, "webvtt", Retime{}); !os.IsNotExist(err) {
		t.Errorf("a file that is gone: %v", err)
	}
}

// A picture track's times are when it puts something up: the sample shows a
// box from 1 s to 9 s, and clears the picture at the start and at 9 s.
func TestPictureTimes(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	video := pgsSample(t, ffmpeg)
	subs := NewSubtitles(ffmpeg, filepath.Join(t.TempDir(), "subs"))
	subs.ReadsAtNormalPriority()
	t.Cleanup(subs.Close)
	pictures := []Track{{Index: 2, Format: TimesFormat}}
	if _, ok := subs.Extracted(1, video, 2, TimesFormat); ok {
		t.Fatal("already read")
	}
	if err := subs.Read(t.Context(), 1, video, pictures); err != nil {
		t.Fatal(err)
	}
	format, ok := subs.Extracted(1, video, 2, "webvtt", TimesFormat)
	if !ok || format != TimesFormat {
		t.Fatalf("after reading: %q, %v", format, ok)
	}
	b, err := subs.Embedded(t.Context(), 1, video, 2, format)
	if err != nil {
		t.Fatal(err)
	}
	if got := CueStarts(b, format); !slices.Equal(got, []int64{1000}) {
		t.Errorf("times = %v, want [1000]", got)
	}
}

// Picture tracks' times come along with the text tracks in one read of the
// video. They don't start one of their own, and what waits for the read
// learns when it ends.
func TestPrepareReadsPicturesAlong(t *testing.T) {
	t.Parallel()
	bin, runs := slowFFmpeg(t, "0")
	dir := t.TempDir()
	video := filepath.Join(dir, "v.mkv")
	if err := os.WriteFile(video, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	subs := NewSubtitles(bin, filepath.Join(dir, "subs"))
	subs.ReadsAtNormalPriority()
	subs.PrepareDelay = 0
	t.Cleanup(subs.Close)
	text, picture := Track{Index: 2, Format: "webvtt"}, Track{Index: 3, Format: TimesFormat}
	wait := func(done <-chan struct{}) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("the read never ended")
		}
	}
	wait(subs.Prepare(1, video, nil, picture))
	if n := countRuns(t, runs); n != 0 {
		t.Fatalf("picture times alone started %d reads", n)
	}
	wait(subs.Prepare(1, video, []Track{text}, picture))
	if n := countRuns(t, runs); n != 1 {
		t.Fatalf("%d reads, want 1", n)
	}
	for _, track := range []Track{text, picture} {
		if _, ok := subs.Extracted(1, video, track.Index, track.Format); !ok {
			t.Errorf("track %d (%s) was not read", track.Index, track.Format)
		}
	}
	wait(subs.Prepare(1, video, []Track{text}, picture))
	if n := countRuns(t, runs); n != 1 {
		t.Errorf("%d reads after everything was cached, want 1", n)
	}
}
