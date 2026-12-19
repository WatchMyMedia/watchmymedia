package workers

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/playback"
)

// A text track burned in on a worker is drawn from the track alone, which
// the server extracts, so the worker reads the file through the server
// about once; drawn from the file, ffmpeg's subtitles filter reads all of
// it a second time first.
func TestBurnedInTrackReadOnce(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	if testing.Short() {
		t.Skip("reads a larger file")
	}
	t.Parallel()
	caps := softwareCaps(ffmpeg)
	if !caps.LibASS {
		t.Skip("ffmpeg has no subtitles filter")
	}
	dir := t.TempDir()
	var srt strings.Builder
	for i := range 20 {
		fmt.Fprintf(&srt, "%d\n00:00:%02d,000 --> 00:00:%02d,500\nLine %d\n\n", i+1, i*3, i*3+2, i+1)
	}
	subs := filepath.Join(dir, "film.srt")
	if err := os.WriteFile(subs, []byte(srt.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	// A minute of 360p, of tens of megabytes so that a second read shows:
	// at 720p each of the test's three conversions took ten seconds of
	// processor time, and the test ran past its wait on CI's three-core
	// macOS runner, beside the other packages' conversions.
	src := filepath.Join(dir, "film.mkv")
	cmd := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=60",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=60", "-i", subs,
		"-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:v", "mpeg4", "-q:v", "1", "-g", "48", "-c:a", "aac", "-c:s", "srt", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	info := probeClip(t, ffprobe, src)
	burn := playback.Request{Profile: convertTo, SubtitleID: "s2", BurnIn: true}
	order := []int{0, 1, 2}
	here := localManager(t, ffmpeg, caps, 4*time.Minute)
	local, _ := start(t, here, src, info, burn)
	waitPaused(t, local)

	read := map[bool]int64{}
	for _, extracted := range []bool{true, false} {
		p := newServer(t, ffmpeg, caps)
		if !extracted {
			p.srv.subtitles = nil
		}
		aheadOf(p.m, 4*time.Minute)
		worker := p.join(t, ffmpeg, caps, nil)
		var mu sync.Mutex
		var sources []*source
		worker.onSource = func(s *source) { mu.Lock(); sources = append(sources, s); mu.Unlock() }
		s, took := start(t, p.m, src, info, burn)
		waitPaused(t, s)
		checkSame(t, s, local, order)
		p.m.Stop(s.ID)
		checkNothingLeft(t, p, worker)
		mu.Lock()
		if len(sources) != 1 {
			t.Fatalf("%d runs", len(sources))
		}
		f := sources[0].file
		mu.Unlock()
		read[extracted] = f.bytes.Load()
		t.Logf("track extracted %v: read %.1f MB of the %.1f MB file through the server; first piece after %v",
			extracted, float64(f.bytes.Load())/1e6, float64(f.size)/1e6, took.Round(time.Millisecond))
		window := f.size + int64(defaultBlocks.Ahead+1)*defaultBlocks.Size
		if extracted && f.bytes.Load() > window {
			t.Errorf("read %d bytes of a %d-byte file", f.bytes.Load(), f.size)
		}
		if !extracted && f.bytes.Load() < f.size*3/2 {
			t.Errorf("read %d bytes of a %d-byte file drawing the track from it: the test no longer shows a second read", f.bytes.Load(), f.size)
		}
	}
}
