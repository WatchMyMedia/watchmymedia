package playback

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec/ffexectest"
)

// slowFFmpeg is a stand-in ffmpeg that takes a while, counts its runs, and
// writes one cue to every output file it is given (the argument after -f's;
// not stdout, where a read of the video sends framecrc).
func slowFFmpeg(t *testing.T, delay string) (bin, runs string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	runs = filepath.Join(dir, "runs")
	bin = filepath.Join(dir, "ffmpeg")
	script := `#!/bin/sh
echo run >> "` + runs + `"
sleep ` + delay + `
while [ $# -gt 0 ]; do
  if [ "$1" = "-f" ]; then shift; shift; [ "$1" = "-" ] || printf '1\n00:00:01,000 --> 00:00:02,000\nHi\n\n' > "$1"; fi
  shift
done
`
	if err := ffexectest.WriteScript(bin, script); err != nil {
		t.Fatal(err)
	}
	return bin, runs
}

func countRuns(t *testing.T, runs string) int {
	b, _ := os.ReadFile(runs)
	return strings.Count(string(b), "run")
}

func TestExtractionOutlivesTheRequest(t *testing.T) {
	t.Parallel()
	bin, runs := slowFFmpeg(t, "0.4")
	video := filepath.Join(t.TempDir(), "v.mkv")
	if err := os.WriteFile(video, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	subs := NewSubtitles(bin, filepath.Join(t.TempDir(), "subs"))
	subs.ReadsAtNormalPriority()

	// The first request gives up; the extraction carries on.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := subs.Embedded(ctx, 1, video, 2, "webvtt"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first request: %v", err)
	}
	// Two more arrive meanwhile and share the same run.
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			b, err := subs.Embedded(context.Background(), 1, video, 2, "webvtt")
			if err != nil || !strings.Contains(string(b), "Hi") {
				t.Errorf("waiting request: %q, %v", b, err)
			}
		})
	}
	wg.Wait()
	if n := countRuns(t, runs); n != 1 {
		t.Errorf("ffmpeg ran %d times, want 1", n)
	}
	// Then it is cached.
	if _, err := subs.Embedded(context.Background(), 1, video, 2, "webvtt"); err != nil || countRuns(t, runs) != 1 {
		t.Errorf("cached: %v, runs %d", err, countRuns(t, runs))
	}
}

func TestPrepareReadsOnceForAllTracks(t *testing.T) {
	t.Parallel()
	bin, runs := slowFFmpeg(t, "0.1")
	video := filepath.Join(t.TempDir(), "v.mkv")
	if err := os.WriteFile(video, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	subs := NewSubtitles(bin, filepath.Join(t.TempDir(), "subs"))
	subs.ReadsAtNormalPriority()
	subs.PrepareDelay = time.Hour // only a request starts it early
	subs.Prepare(1, video, []Track{{2, "webvtt"}, {3, "webvtt"}, {3, "ass"}, {2, "webvtt"}})
	if n := countRuns(t, runs); n != 0 {
		t.Fatalf("ran before the delay: %d", n)
	}
	// Asking for one track starts the shared run at once.
	if _, err := subs.Embedded(context.Background(), 1, video, 3, "ass"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"1-s2.vtt", "1-s3.vtt", "1-s3.ass"} {
		if _, err := os.Stat(filepath.Join(subs.dir, key)); err != nil {
			t.Errorf("%s not cached: %v", key, err)
		}
	}
	if n := countRuns(t, runs); n != 1 {
		t.Errorf("ffmpeg ran %d times, want 1", n)
	}
	// Nothing left to prepare.
	subs.Prepare(1, video, []Track{{2, "webvtt"}})
	subs.mu.Lock()
	jobs := len(subs.jobs)
	subs.mu.Unlock()
	if jobs != 0 {
		t.Errorf("prepared again: %d jobs", jobs)
	}
}

// A track cached since the caller looked is not extracted again.
func TestStartLooksAtTheCacheAgain(t *testing.T) {
	bin, runs := slowFFmpeg(t, "0.1")
	t.Parallel()
	video := filepath.Join(t.TempDir(), "v.mkv")
	if err := os.WriteFile(video, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	subs := NewSubtitles(bin, filepath.Join(t.TempDir(), "subs"))
	key := embeddedKey(1, 2, "webvtt")
	// The caller looked first, and found nothing.
	if subs.cached(key, video) {
		t.Fatal("cached before any run")
	}
	// As a run that finished just now leaves it.
	if err := os.WriteFile(filepath.Join(subs.dir, key), []byte("WEBVTT\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := subs.start(video, "", []output{{key, "0:2", "webvtt"}}, nil, 0, true, false)
	select {
	case <-e.done:
	default:
		t.Fatal("waits for a run")
	}
	if e.err != nil || countRuns(t, runs) != 0 {
		t.Errorf("err %v, runs %d", e.err, countRuns(t, runs))
	}
}

// Reading the video for its subtitles runs at low priority, so it waits for
// playback's reads of the same disk; converting a small subtitle file does not.
func TestVideoReadsRunAtLowPriority(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	if _, err := exec.LookPath("nice"); err != nil {
		t.Skip("no nice")
	}
	dir := t.TempDir()
	niceness := filepath.Join(dir, "niceness")
	bin := filepath.Join(dir, "ffmpeg")
	script := `#!/bin/sh
ps -o nice= -p $$ | tr -d ' ' >> "` + niceness + `"
while [ $# -gt 0 ]; do
  if [ "$1" = "-f" ]; then shift; shift; [ "$1" = "-" ] || printf '1\n00:00:01,000 --> 00:00:02,000\nHi\n\n' > "$1"; fi
  shift
done
`
	if err := ffexectest.WriteScript(bin, script); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "v.mkv")
	srt := filepath.Join(dir, "d1.srt")
	for _, f := range []string{video, srt} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The niceness this test runs at: 0 at a terminal, -10 on GitHub's macOS
	// runners. Low priority adds 15, up to 19 on Linux and 20 on macOS.
	own, err := exec.Command("ps", "-o", "nice=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Fatal(err)
	}
	base, err := strconv.Atoi(strings.TrimSpace(string(own)))
	if err != nil {
		t.Fatalf("niceness %q: %v", own, err)
	}
	subs := NewSubtitles(bin, filepath.Join(dir, "subs"))
	if _, err := subs.Embedded(context.Background(), 1, video, 2, "webvtt"); err != nil {
		t.Fatal(err)
	}
	if _, err := subs.Outside(context.Background(), Sidecar{Path: srt, Codec: "subrip"}, "webvtt", Retime{}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(niceness)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(b))
	if len(got) != 2 {
		t.Fatalf("niceness of the video read, then the file conversion = %q, want two values", got)
	}
	read, _ := strconv.Atoi(got[0])
	if read < min(base+15, 19) || got[1] != strconv.Itoa(base) {
		t.Errorf("niceness of the video read, then the file conversion = %q, want [%d %d]", got, min(base+15, 19), base)
	}
}

func TestWindows1252Sidecar(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	dir := t.TempDir()
	srt := filepath.Join(dir, "movie.es.srt")
	// "Café, ¡señor!" in Windows-1252, which ffmpeg refuses as UTF-8.
	if err := os.WriteFile(srt, []byte("1\r\n00:00:01,000 --> 00:00:03,000\r\nCaf\xe9, \xa1se\xf1or!\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	subs := NewSubtitles(ffmpeg, filepath.Join(dir, "subs"))
	vtt, err := subs.Outside(context.Background(), Sidecar{Path: srt, Codec: "subrip"}, "webvtt", Retime{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(vtt), "Café, ¡señor!") {
		t.Errorf("vtt = %q", vtt)
	}
}

func TestShiftSubtitle(t *testing.T) {
	t.Parallel()
	vtt := "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nGone\n\n00:01:59.500 --> 00:02:01.000 line:90%\nSpans\n\n00:02:10.000 --> 00:02:12.250\nLater\n"
	got := string(ShiftSubtitle([]byte(vtt), "webvtt", 120_000))
	want := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000 line:90%\nSpans\n\n00:00:10.000 --> 00:00:12.250\nLater\n\n"
	if got != want {
		t.Errorf("vtt:\n%q\nwant\n%q", got, want)
	}
	ass := "[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Gone\nDialogue: 0,0:02:10.00,0:02:12.25,Default,,0,0,0,,Later, with, commas\n"
	gotASS := string(ShiftSubtitle([]byte(ass), "ass", 120_000))
	wantASS := "[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:10.00,0:00:12.25,Default,,0,0,0,,Later, with, commas\n"
	if gotASS != wantASS {
		t.Errorf("ass:\n%q\nwant\n%q", gotASS, wantASS)
	}
	if string(ShiftSubtitle([]byte(vtt), "webvtt", 0)) != vtt {
		t.Error("no shift changed the track")
	}
}

// A track extracted to be burned in elsewhere is the stream as it is, with
// the file's fonts, alone in a file of its own, the file's first subtitle
// stream; it is extracted once.
func TestBurnInTrack(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	needFFprobe(t)
	t.Parallel()
	clip := sample(t, ffmpeg)
	font := filepath.Join(t.TempDir(), "font.ttf")
	if err := os.WriteFile(font, []byte("not really a font"), 0o600); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(t.TempDir(), "fonts.mkv")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y", "-i", clip, "-attach", font, "-metadata:s:t", "mimetype=application/x-truetype-font",
		"-map", "0", "-c", "copy", video).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	subs := NewSubtitles(ffmpeg, filepath.Join(t.TempDir(), "subs"))
	subs.ReadsAtNormalPriority()
	t.Cleanup(subs.Close)
	path, err := subs.BurnIn(context.Background(), 7, video, 2)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(out)); strings.Join(got, " ") != "subrip,subtitle ttf,attachment" {
		t.Errorf("the track's file holds %q", got)
	}
	before, _ := os.Stat(path)
	if again, err := subs.BurnIn(context.Background(), 7, video, 2); err != nil || again != path {
		t.Fatalf("again: %s, %v", again, err)
	}
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Error("the track was extracted again")
	}
}

// placedSRT has a line at the bottom, two the subtitle's author moved to the
// top of the picture, one in a colour and one told to stay at the bottom.
const placedSRT = "1\n00:00:01,000 --> 00:00:03,000\nAt the bottom\n\n" +
	"2\n00:00:04,000 --> 00:00:06,000\n{\\an8}Moved to the top\nover two lines\n\n" +
	"3\n00:00:07,000 --> 00:00:09,000\n<i>{\\an8}In italics at the top</i>\n\n" +
	"4\n00:00:10,000 --> 00:00:12,000\n<font color=\"#ffff00\">In yellow</font> and <b>bold</b>\n\n" +
	"5\n00:00:13,000 --> 00:00:15,000\n{\\an2}Told to stay at the bottom\n"

// placedCues is what placedSRT's cues come out as: time, setting and text.
var placedCues = []string{
	"00:00:01.000 00:00:03.000 [] At the bottom",
	"00:00:04.000 00:00:06.000 [line:0] Moved to the top\nover two lines",
	"00:00:07.000 00:00:09.000 [line:0] <i>In italics at the top</i>",
	"00:00:10.000 00:00:12.000 [] In yellow and <b>bold</b>",
	"00:00:13.000 00:00:15.000 [] Told to stay at the bottom",
}

func cuesWithSettings(data []byte) []string {
	var out []string
	for _, c := range parseVTT(data) {
		out = append(out, formatVTTTime(c.start)+" "+formatVTTTime(c.end)+" ["+c.settings+"] "+c.text)
	}
	return out
}

// A line the subtitle's author moved to the top of the picture, clear of
// words the picture has at the bottom, stays at the top: in a subtitle file
// beside the video, in a track inside it, and in a window cut from it. The
// words themselves are what ffmpeg's own WebVTT has.
func TestTopCuesKeepTheirPlace(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	dir := t.TempDir()
	srt := filepath.Join(dir, "movie.en.srt")
	if err := os.WriteFile(srt, []byte(placedSRT), 0o600); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "movie.mkv")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=20",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=20",
		"-i", srt, "-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "mpeg4", "-q:v", "5", "-g", "48", "-c:a", "aac", "-c:s", "srt", video).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	subs := NewSubtitles(ffmpeg, filepath.Join(dir, "subs"))
	subs.ReadsAtNormalPriority()
	t.Cleanup(subs.Close)

	beside, err := subs.Outside(context.Background(), Sidecar{Path: srt, Codec: "subrip"}, "webvtt", Retime{})
	if err != nil {
		t.Fatal(err)
	}
	if got := cuesWithSettings(beside); !slices.Equal(got, placedCues) {
		t.Errorf("the file beside the video:\n%q\nwant\n%q", got, placedCues)
	}
	if !strings.HasPrefix(string(beside), "WEBVTT\n\n") || strings.Contains(string(beside), `{\an`) || strings.Contains(string(beside), "<font") {
		t.Errorf("the file beside the video:\n%s", beside)
	}

	// Cut before the whole track is cached, as a play's first segments are.
	cut, whole, err := subs.EmbeddedWindow(context.Background(), 2, video, 2, 0, 20_000_000)
	if err != nil || whole {
		t.Fatalf("window: whole %v, %v", whole, err)
	}
	if got := cuesWithSettings(cut); !slices.Equal(got, placedCues) {
		t.Errorf("the window cut:\n%q\nwant\n%q", got, placedCues)
	}
	inside, err := subs.Embedded(context.Background(), 2, video, 2, "webvtt")
	if err != nil {
		t.Fatal(err)
	}
	if got := cuesWithSettings(inside); !slices.Equal(got, placedCues) {
		t.Errorf("the track inside the video:\n%q\nwant\n%q", got, placedCues)
	}

	// ffmpeg's own WebVTT has the same times and words, and no places.
	own, err := exec.Command(ffmpeg, "-v", "error", "-i", srt, "-f", "webvtt", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cueTimes(beside), cueTimes(own); !slices.Equal(got, want) {
		t.Errorf("cues:\n%q\nffmpeg's own:\n%q", got, want)
	}
	if strings.Contains(string(own), "line:") {
		t.Errorf("ffmpeg's WebVTT now says where cues go; the conversion through SubRip may no longer be needed:\n%s", own)
	}
}

// An MP4's text track has one alignment for all its lines, within a box of
// its own. Zeros there, which some muxers write, are the top of the box, and
// ffmpeg marks every line as at the top of the picture: they stay at the
// bottom, in the whole track and in a window cut from it.
func TestMP4TracksPlaceNoLine(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	dir := t.TempDir()
	srt := filepath.Join(dir, "movie.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:03,000\nFirst\n\n2\n00:00:04,000 --> 00:00:06,000\nSecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "movie.mp4")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=10",
		"-i", srt, "-map", "0:v", "-map", "1:s", "-c:v", "mpeg4", "-c:s", "mov_text", video).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	file, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	// The sample entry: its name, 8 bytes every entry has, 4 of display
	// flags, then the horizontal and vertical alignment.
	at := bytes.Index(file, []byte("tx3g"))
	if at < 0 {
		t.Fatal("no text track in the sample")
	}
	file[at+16], file[at+17] = 0, 0
	if err := os.WriteFile(video, file, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(ffmpeg, "-v", "error", "-i", video, "-map", "0:1", "-f", "srt", "-").Output(); err != nil || strings.Count(string(out), `{\an7}`) != 2 {
		t.Fatalf("ffmpeg no longer marks the lines, %v:\n%s", err, out)
	}
	subs := NewSubtitles(ffmpeg, filepath.Join(dir, "subs"))
	subs.ReadsAtNormalPriority()
	t.Cleanup(subs.Close)
	want := []string{"00:00:01.000 00:00:03.000 [] First", "00:00:04.000 00:00:06.000 [] Second"}
	cut, whole, err := subs.EmbeddedWindow(context.Background(), 1, video, 1, 0, 10_000_000)
	if err != nil || whole {
		t.Fatalf("window: whole %v, %v", whole, err)
	}
	if got := cuesWithSettings(cut); !slices.Equal(got, want) {
		t.Errorf("the window cut: %q, want %q", got, want)
	}
	track, err := subs.Embedded(context.Background(), 1, video, 1, "webvtt")
	if err != nil {
		t.Fatal(err)
	}
	if got := cuesWithSettings(track); !slices.Equal(got, want) {
		t.Errorf("the track: %q, want %q", got, want)
	}
}

// WebVTT tracks cached by a server that made them another way are converted
// again; tracks in other formats stay, and it happens once.
func TestOlderWebVTTCacheIsDropped(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "subs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(t.TempDir(), "v.mkv")
	if err := os.WriteFile(video, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	there := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	for _, name := range []string{"1-s2.vtt", "1-x0.vtt", "d4.vtt", "1-x0.t2000.vtt", "1-s2.ass", "1-s2.mks"} {
		write(name)
	}
	subs := NewSubtitles("ffmpeg", dir)
	if subs.cached("1-s2.vtt", video) || there("1-s2.vtt") || there("1-x0.vtt") || there("d4.vtt") || there("1-x0.t2000.vtt") {
		t.Error("a WebVTT track made the older way is still cached")
	}
	if !subs.cached("1-s2.ass", video) || !there("1-s2.mks") {
		t.Error("tracks in other formats were dropped too")
	}
	if b, err := os.ReadFile(filepath.Join(dir, versionFile)); err != nil || strings.TrimSpace(string(b)) != webVTTVersion {
		t.Errorf("the cache's version: %q, %v", b, err)
	}

	// What is cached from then on stays, for this server and the next start.
	write("1-s2.vtt")
	if !subs.cached("1-s2.vtt", video) || !NewSubtitles("ffmpeg", dir).cached("1-s2.vtt", video) {
		t.Error("a track cached since was dropped")
	}

	// Another version's cache goes; a folder not there yet is made current.
	if err := os.WriteFile(filepath.Join(dir, versionFile), []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if NewSubtitles("ffmpeg", dir).cached("1-s2.vtt", video) {
		t.Error("another version's track is still cached")
	}
	fresh := filepath.Join(t.TempDir(), "none-yet")
	if NewSubtitles("ffmpeg", fresh).cached("1-s2.vtt", video) {
		t.Error("a track in a folder that isn't there")
	}
	if b, err := os.ReadFile(filepath.Join(fresh, versionFile)); err != nil || strings.TrimSpace(string(b)) != webVTTVersion {
		t.Errorf("a new cache's version: %q, %v", b, err)
	}
}
