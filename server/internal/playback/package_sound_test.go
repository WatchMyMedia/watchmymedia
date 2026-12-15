package playback

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec/ffexectest"
)

// Converted sound the packager serves has the same samples at the same
// times when its sound runs pause ahead of the player and go on, and
// after seeks, as in a play straight through: every run cuts the sound
// into the same frames, and each segment takes the same ones. Sound far
// behind the player is deleted, and made again when the player goes back.
func TestPackagedSoundGoesOnAfterPausesAndSeeks(t *testing.T) {
	if testing.Short() {
		t.Skip("plays a file at five times its speed")
	}
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	// ffmpeg reading at five times the speed of the play: the player
	// catches up with it, as on a small machine. (ffmpeg 8 reads at about
	// twice the speed when asked for 20 or more.)
	slow := filepath.Join(t.TempDir(), "slow-ffmpeg")
	if err := ffexectest.WriteScript(slow, "#!/bin/sh\nexec '"+strings.ReplaceAll(ffmpeg, "'", "'\\''")+"' -readrate 5 \"$@\"\n"); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"src.mp4", "src.mkv"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			src := h264Sample(t, ffmpeg, file, 48, "expr:gte(t,n_forced*2)", "ac3")
			spec := Spec{FileID: 1, PlayID: "p1", UserID: 1, Path: src, Mode: ModeRemux, BurnIn: -1,
				Video: VideoPlan{Codec: "h264", Copy: true, Width: 320, Height: 180},
				Audio: AudioPlan{Index: 1, Codec: "aac", Channels: 2, Bitrate: 128_000, sourceRate: 48_000},
				VOD: &VODOptions{DurationMs: 48_000, Keyframes: fileKeyframes(t, ffmpeg, src), FrameRate: 24, VideoRange: "SDR",
					Bandwidth: 2_000_000, Codecs: "avc1.640015,mp4a.40.2"}}
			_, init, straight := playAll(t, testManager(t, ffmpeg, "software"), spec)
			in, err := parseInit(init)
			if err != nil {
				t.Fatal(err)
			}
			want := soundTimes(t, in.Audio, straight)

			m := testManager(t, slow, "software")
			m.vodAhead, m.vodResume = 10*time.Second, 5*time.Second
			s, err := m.Start(context.Background(), spec)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { m.Stop(s.ID) })
			n := s.vod.Segments()
			got := make([][]byte, n)
			play := func(ks ...int) {
				t.Helper()
				for _, k := range ks {
					b, _, err := s.VODFile(context.Background(), fmt.Sprintf("v%05d.m4s", k))
					if err != nil {
						t.Fatalf("segment %d: %v", k, err)
					}
					got[k] = b
				}
			}
			soundRun := func(f func(r *vodRun) bool) func() bool {
				return func() bool {
					s.vod.mu.Lock()
					defer s.vod.mu.Unlock()
					return s.vod.soundRun != nil && f(s.vod.soundRun)
				}
			}
			play(0, 1)
			eventually(t, "the sound run never paused", soundRun(func(r *vodRun) bool { return r.paused }))
			// The sound is to go on once the player asks for the segment
			// before the one where the run paused.
			s.vod.mu.Lock()
			end := s.vod.soundRun.sound.soundUs(s.vod.soundRun.sound.end)
			next := s.vod.segmentAt(end)
			s.vod.resume = time.Duration(end-s.vod.bounds[next-1]+500_000) * time.Microsecond
			s.vod.mu.Unlock()
			if next < 3 {
				t.Fatalf("the run paused in segment %d", next)
			}
			// A seek past where it paused, and back: once the player is
			// near where it paused, the sound goes on from there.
			play(n-2, 2)
			for k := 3; k < next; k++ {
				play(k)
			}
			if !soundRun(func(r *vodRun) bool { return r.n == 3 && r.seg == next })() {
				t.Errorf("the sound did not go on at segment %d before the player got there", next)
			}
			// Then to the end, keeping 8 s behind the player.
			s.vod.mu.Lock()
			s.vod.keepSound = 8 * time.Second
			s.vod.mu.Unlock()
			for k := next; k < n; k++ {
				play(k)
			}
			if left, _ := filepath.Glob(filepath.Join(s.Dir, "s1-*.m4s")); len(left) != 0 {
				t.Errorf("the first sound run's pieces were kept: %v", left)
			}
			// Back to the start, whose sound was deleted.
			play(0, 1)
			for k, g := range soundTimes(t, in.Audio, got) {
				if fmt.Sprint(g) != fmt.Sprint(want[k]) {
					t.Errorf("segment %d's sound:\n got %v\nwant %v", k, g, want[k])
				}
			}
			for _, r := range s.vod.soundRuns {
				if r.n == 1 {
					t.Error("the first sound run is kept")
				}
			}
		})
	}
}

// soundTimes is when each segment's sound samples are decoded, and for
// how long, by fragment.
func soundTimes(t *testing.T, audio uint32, segs [][]byte) [][]string {
	t.Helper()
	served := servedSamples(t, segs)
	out := make([][]string, len(segs))
	for _, s := range served[audio] {
		out[s.segment] = append(out[s.segment], fmt.Sprintf("%d:%d+%d", s.fragment, s.dts, s.dur))
	}
	return out
}
