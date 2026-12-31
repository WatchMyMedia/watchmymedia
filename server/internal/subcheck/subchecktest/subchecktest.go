// Package subchecktest makes up a film's lines for tests of putting
// subtitles' timing right, and stands in for the ffmpeg that reads them.
package subchecktest

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/ffexec/ffexectest"
)

// FilmMs is how long the made-up films are.
const FilmMs = 3_600_000

// PAL is what puts right a subtitle made for 25 frames a second on a film
// at 23.976.
const PAL = 25 / (24000.0 / 1001)

// Film is when a film's lines start, in ms: talk in scenes, with pauses.
// Each seed is another film.
func Film(seed uint64) []int64 {
	r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // G404: a test's, the same each time
	var out []int64
	for t := int64(40_000); t < FilmMs-60_000; {
		out = append(out, t)
		t += 1200 + int64(r.ExpFloat64()*2200)
		if r.Float64() < 0.02 {
			t += int64(r.Float64() * 60_000)
		}
	}
	return out
}

// Again is the same lines as another track has them: each a little off.
func Again(starts []int64, seed uint64) []int64 {
	r := rand.New(rand.NewPCG(seed, 2)) //nolint:gosec // G404: a test's, the same each time
	out := make([]int64, len(starts))
	for i, t := range starts {
		out[i] = t + int64(r.NormFloat64()*40)
	}
	slices.Sort(out)
	return out
}

// Off is the lines as a subtitle has them that multiplying by speed and
// then adding shiftMs puts right.
func Off(starts []int64, speed float64, shiftMs int64) []int64 {
	out := make([]int64, len(starts))
	for i, t := range starts {
		out[i] = int64(float64(t-shiftMs) / speed)
	}
	return out
}

// Cut is the lines as a subtitle has them that was made for a cut of the
// film without 90 s of it: right until then, and early after.
func Cut(starts []int64) []int64 {
	var out []int64
	for _, t := range starts {
		switch {
		case t < FilmMs/2:
			out = append(out, t)
		case t >= FilmMs/2+90_000:
			out = append(out, t-90_000)
		}
	}
	return out
}

// SRT is a subtitle file with a line of one second at each start.
func SRT(starts []int64) string { return cues("", ",", starts) }

// VTT is SRT as WebVTT, which the server reads with no conversion.
func VTT(starts []int64) string { return cues("WEBVTT\n\n", ".", starts) }

// ASS is SRT as ASS, whose times are hundredths of a second.
func ASS(starts []int64) string {
	at := func(ms int64) string {
		return fmt.Sprintf("%d:%02d:%02d.%02d", ms/3_600_000, ms/60_000%60, ms/1000%60, ms%1000/10)
	}
	var b strings.Builder
	b.WriteString("[Script Info]\nScriptType: v4.00+\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for i, t := range starts {
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,Line %d\n", at(t), at(t+1000), i+1)
	}
	return b.String()
}

func cues(head, point string, starts []int64) string {
	at := func(ms int64) string {
		return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, point, ms%1000)
	}
	var b strings.Builder
	b.WriteString(head)
	for i, t := range starts {
		fmt.Fprintf(&b, "%d\n%s --> %s\nLine %d\n\n", i+1, at(t), at(t+1000), i+1)
	}
	return b.String()
}

// Signs is a track that only translates what is written in the film: count
// signs, each drawn frames times over, frame by frame.
func Signs(seed uint64, count, frames int) []int64 {
	r := rand.New(rand.NewPCG(seed, 3)) //nolint:gosec // G404: a test's, the same each time
	var out []int64
	for range count {
		at := 1000 + r.Int64N(FilmMs-60_000)
		for f := range int64(frames) {
			out = append(out, at+f*1001/24)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Source is a stand-in ffmpeg and the film it reads.
type Source struct {
	Bin string // what to run
	dir string
}

// FFmpeg stands in for ffmpeg: read from a film, every text track holds
// lines (but see Track), and every picture track puts something up at
// pictures; a subtitle file is given back with its own lines. It is a shell
// script, so the test is skipped on Windows.
func FFmpeg(t testing.TB, lines, pictures []int64) *Source {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	s := &Source{Bin: filepath.Join(dir, "ffmpeg"), dir: dir}
	var packets strings.Builder
	packets.WriteString("#tb 0: 1/1000\n")
	for _, at := range pictures {
		fmt.Fprintf(&packets, "0, %d, %d, 1, 2000, 0x0\n", at, at)
	}
	for name, text := range map[string]string{"film.srt": SRT(lines), "film.ass": ASS(lines), "film.packets": packets.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := `#!/bin/sh
dir="` + dir + `"
in=
what=film
track=film
# The lines of a subtitle file as ASS, the first of each cue.
to_ass() {
  printf '[Script Info]\nScriptType: v4.00+\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n'
  awk 'function at(t) { sub(",", ".", t); sub(/^0/, "", t); return substr(t, 1, length(t) - 1) }
    /-->/ { cue = "Dialogue: 0," at($1) "," at($3) ",Default,,0,0,0,,"; next }
    cue != "" { print cue $0; cue = "" }' "$1"
}
while [ $# -gt 0 ]; do
  case "$1" in
  -i)
    in="$2"
    shift
    case "$in" in
    *.srt | *.vtt) what=outside ;;
    esac
    echo read >> "$dir/$what.reads"
    while [ -e "$dir/$what.hold" ]; do sleep 0.05; done
    ;;
  -map)
    track=film
    if [ -e "$dir/${2#0:}.srt" ]; then track="${2#0:}"; fi
    shift
    ;;
  -f)
    if [ "$3" != "-" ]; then
      case "$2:$what" in
      framecrc:*) cp "$dir/film.packets" "$3" ;;
      ass:outside) to_ass "$in" > "$3" ;;
      *:outside) cp "$in" "$3" ;;
      ass:*) cp "$dir/$track.ass" "$3" ;;
      *) cp "$dir/$track.srt" "$3" ;;
      esac
    fi
    shift 2
    ;;
  esac
  shift
done
`
	if err := ffexectest.WriteScript(s.Bin, script); err != nil {
		t.Fatal(err)
	}
	return s
}

// Track has one of the film's text tracks hold other lines.
func (s *Source) Track(t testing.TB, index int, lines []int64) {
	t.Helper()
	for ext, text := range map[string]string{".srt": SRT(lines), ".ass": ASS(lines)} {
		if err := os.WriteFile(filepath.Join(s.dir, strconv.Itoa(index)+ext), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Hold keeps reads of the film from ending until release is called.
func (s *Source) Hold(t testing.TB) (release func()) { return s.holding(t, "film") }

// HoldOutside is Hold for the reads of subtitle files.
func (s *Source) HoldOutside(t testing.TB) (release func()) { return s.holding(t, "outside") }

func (s *Source) holding(t testing.TB, what string) (release func()) {
	t.Helper()
	hold := filepath.Join(s.dir, what+".hold")
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	release = func() { _ = os.Remove(hold) }
	t.Cleanup(release)
	return release
}

// Reading closes when a read of the film has begun.
func (s *Source) Reading(t testing.TB) <-chan struct{} { return begun(t, s.Reads) }

// ReadingOutside closes when a read of a subtitle file has begun.
func (s *Source) ReadingOutside(t testing.TB) <-chan struct{} {
	return begun(t, func() int { return s.reads("outside") })
}

func begun(t testing.TB, reads func() int) <-chan struct{} {
	done := make(chan struct{})
	ctx := t.Context()
	go func() {
		defer close(done)
		for reads() == 0 && ctx.Err() == nil {
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return done
}

// Reads is how many times the film was read.
func (s *Source) Reads() int { return s.reads("film") }

func (s *Source) reads(what string) int {
	b, _ := os.ReadFile(filepath.Join(s.dir, what+".reads"))
	return strings.Count(string(b), "read")
}
