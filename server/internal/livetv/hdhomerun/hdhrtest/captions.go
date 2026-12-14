package hdhrtest

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math/bits"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/ffexec"
)

// CaptionText is what a captioned broadcast's captions say, one line every
// two seconds: CaptionText(0), CaptionText(1) and on.
func CaptionText(n int) string { return "CAPTION LINE " + strconv.Itoa(n+1) }

// CaptionedBroadcast describes a fictional ATSC 1.0 broadcast written to a
// file: interlaced MPEG-2 at 29.97 frames a second with AC-3 sound, as
// HDHomeRun tuners send, with CEA-608 captions where a station puts them.
type CaptionedBroadcast struct {
	Seconds int
	// Language is the sound's ISO 639-2 code in the PMT, "" for none.
	Language string
	// Captions puts CEA-608 captions in A/53 user data in every picture,
	// twenty cc_data a picture as ATSC sends them, saying CaptionText.
	Captions bool
	// Width and Height default to 320x240.
	Width, Height int
	// Progressive makes progressive pictures, as some stations and IPTV
	// send, in place of interlaced ones.
	Progressive bool
}

// Write makes the broadcast at path. ffmpeg writes the pictures and the
// transport stream; it has no caption encoder, so the captions go into the
// pictures' user data here, between the two.
func (b CaptionedBroadcast) Write(ctx context.Context, ffmpeg, path string) error {
	w, h := b.Width, b.Height
	if w == 0 {
		w, h = 320, 240
	}
	video := filepath.Join(filepath.Dir(path), filepath.Base(path)+".m2v")
	defer func() { _ = os.Remove(video) }()
	// No B-frames: pictures are then stored in the order they are shown,
	// which is the order the captions are read in.
	scan := []string{"-flags", "+ilme+ildct", "-top", "1"}
	if b.Progressive {
		scan = nil
	}
	args := ffexec.FFmpegArgs("-y", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=30000/1001:duration=%d", w, h, b.Seconds),
		"-c:v", "mpeg2video", "-bf", "0", "-g", "15")
	args = append(args, scan...)
	cmd := ffexec.Command(ctx, ffmpeg, append(args, "-b:v", "1500k", "-f", "mpeg2video", video)...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("mpeg2video: %w", err)
	}
	if b.Captions {
		es, err := os.ReadFile(video)
		if err != nil {
			return err
		}
		if err := os.WriteFile(video, withCaptions(es), 0o600); err != nil {
			return err
		}
	}
	args = ffexec.FFmpegArgs("-y", "-fflags", "+genpts", "-r", "30000/1001", "-f", "mpegvideo", "-i", video,
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:sample_rate=48000:duration=%d", b.Seconds),
		"-map", "0:v", "-map", "1:a", "-c:v", "copy", "-c:a", "ac3", "-ac", "2", "-b:a", "192k")
	if b.Language != "" {
		args = append(args, "-metadata:s:a:0", "language="+b.Language)
	}
	args = append(args, "-f", "mpegts", path)
	if err := ffexec.Command(ctx, ffmpeg, args...).Run(); err != nil {
		return fmt.Errorf("mpegts: %w", err)
	}
	return nil
}

// Replay serves a broadcast file as a tuner would: at its own pace, over
// and over, until the viewer goes.
func Replay(ffmpeg, path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cmd := ffexec.Command(r.Context(), ffmpeg, ffexec.FFmpegArgs("-re", "-stream_loop", "-1", "-i", path, "-map", "0", "-c", "copy", "-f", "mpegts", "pipe:1")...)
		cmd.Stdout = w
		_ = cmd.Run()
	}
}

// Cue is a caption as a player shows it: its text, from At.
type Cue struct {
	At   time.Duration
	Text string
}

// ReadCaptions decodes the CEA-608 captions on CC1 in the video of the
// file at path, as a player shows them.
func ReadCaptions(ctx context.Context, ffmpeg, path string) ([]Cue, error) {
	// The movie filter reads a name, not a path: Windows' drive colons and
	// backslashes would need escaping, so it runs beside the file.
	cmd := ffexec.Command(ctx, ffmpeg, "-v", "error", "-f", "lavfi", "-i", "movie="+filepath.Base(path)+"[out0+subcc]", "-map", "0:1", "-f", "srt", "pipe:1")
	cmd.Dir = filepath.Dir(path)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var cues []Cue
	var cue *Cue
	lines := bufio.NewScanner(bytes.NewReader(out))
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if m := srtTime.FindStringSubmatch(line); m != nil {
			var n [4]int
			for i := range n {
				n[i], _ = strconv.Atoi(m[i+1])
			}
			cues = append(cues, Cue{At: time.Duration(n[0])*time.Hour + time.Duration(n[1])*time.Minute + time.Duration(n[2])*time.Second + time.Duration(n[3])*time.Millisecond})
			cue = &cues[len(cues)-1]
			continue
		}
		if cue != nil && line != "" {
			cue.Text = strings.TrimSpace(cue.Text + " " + srtMarkup.ReplaceAllString(line, ""))
		} else if line == "" {
			cue = nil
		}
	}
	return cues, lines.Err()
}

var (
	srtTime   = regexp.MustCompile(`^(\d+):(\d+):(\d+),(\d+) -->`)
	srtMarkup = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)
)

// withCaptions puts A/53 caption data into each picture of an MPEG-2
// video stream, before its first slice.
func withCaptions(es []byte) []byte {
	pairs := captionPairs(bytes.Count(es, []byte{0, 0, 1, 0}))
	var out bytes.Buffer
	picture, inPicture := 0, false
	last := 0
	for i := 0; i+3 < len(es); i++ {
		if es[i] != 0 || es[i+1] != 0 || es[i+2] != 1 {
			continue
		}
		code := es[i+3]
		switch {
		case code == 0x00:
			inPicture = true
		case inPicture && code >= 0x01 && code <= 0xAF:
			out.Write(es[last:i])
			last = i
			pair := [2]byte{0x80, 0x80}
			if picture < len(pairs) {
				pair = pairs[picture]
			}
			out.Write(a53UserData(pair))
			picture++
			inPicture = false
		}
	}
	out.Write(es[last:])
	return out.Bytes()
}

// a53UserData is one picture's caption data: the CEA-608 pair for the
// first field, padding for the second, and DTV padding to twenty.
func a53UserData(pair [2]byte) []byte {
	const count = 20
	b := []byte{0, 0, 1, 0xB2, 'G', 'A', '9', '4', 0x03, 0xC0 | count, 0xFF}
	b = append(b, 0xFC, pair[0], pair[1], 0xFD, 0x80, 0x80)
	for range count - 2 {
		b = append(b, 0xFA, 0x00, 0x00)
	}
	return append(b, 0xFF)
}

// captionPairs is the CEA-608 caption channel 1 a picture at a time: a
// pop-on caption every 60 pictures (about two seconds), each control code
// sent twice as stations send them.
func captionPairs(pictures int) [][2]byte {
	var pairs [][2]byte
	control := func(b2 byte) { pairs = append(pairs, odd2(0x14, b2), odd2(0x14, b2)) }
	for n := 0; n*60 < pictures; n++ {
		for len(pairs) < n*60 {
			pairs = append(pairs, [2]byte{0x80, 0x80})
		}
		control(0x20) // resume caption loading
		control(0x2E) // erase non-displayed memory
		control(0x60) // row 15, white
		text := CaptionText(n)
		for i := 0; i < len(text); i += 2 {
			second := byte(0)
			if i+1 < len(text) {
				second = text[i+1]
			}
			pairs = append(pairs, odd2(text[i], second))
		}
		// Erasing what is shown before showing the next is what many
		// stations send. FFmpeg's decoder needs it: outside real-time mode
		// it ignores erase non-displayed memory, so a fragment read from
		// the middle of a caption, as a live window starts, stayed on
		// another row and came back two captions later.
		control(0x2C) // erase displayed memory
		control(0x2F) // end of caption: show it
	}
	return pairs
}

func odd2(a, b byte) [2]byte { return [2]byte{odd(a), odd(b)} }

// odd sets the parity bit CEA-608 bytes carry.
func odd(b byte) byte {
	if bits.OnesCount8(b&0x7F)%2 == 0 {
		return b | 0x80
	}
	return b & 0x7F
}
