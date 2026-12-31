package playback

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// vttCue is one WebVTT cue with its times in microseconds.
type vttCue struct {
	start, end int64
	settings   string
	text       string
}

// parseVTT reads the cues of a WebVTT file (as ffmpeg writes them); header,
// NOTE, STYLE and REGION blocks are dropped.
func parseVTT(data []byte) []vttCue {
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	var cues []vttCue
	for block := range strings.SplitSeq(text, "\n\n") {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		i := 0
		for i < len(lines) && !strings.Contains(lines[i], "-->") {
			i++
		}
		if i >= len(lines) || i > 1 { // no timing line, or not one where a cue's would be
			continue
		}
		timing := strings.SplitN(lines[i], "-->", 2)
		start, ok1 := parseVTTTime(strings.TrimSpace(timing[0]))
		rest := strings.Fields(timing[1])
		if len(rest) == 0 {
			continue
		}
		end, ok2 := parseVTTTime(rest[0])
		if !ok1 || !ok2 || end <= start {
			continue
		}
		cues = append(cues, vttCue{start: start, end: end, settings: strings.Join(rest[1:], " "), text: strings.Join(lines[i+1:], "\n")})
	}
	return cues
}

// parseVTTTime reads hh:mm:ss.ttt or mm:ss.ttt.
func parseVTTTime(s string) (int64, bool) {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var total float64
	for _, p := range parts[:len(parts)-1] {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return 0, false
		}
		total = total*60 + float64(n)
	}
	sec, err := strconv.ParseFloat(parts[len(parts)-1], 64)
	if err != nil || sec < 0 {
		return 0, false
	}
	return int64((total*60+sec)*1e6 + 0.5), true
}

func formatVTTTime(us int64) string {
	ms := us / 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, ms%1000)
}

// write adds the cue to a WebVTT file, with the blank line that ends it.
func (c vttCue) write(b *strings.Builder) {
	b.WriteString(formatVTTTime(c.start))
	b.WriteString(" --> ")
	b.WriteString(formatVTTTime(c.end))
	if c.settings != "" {
		b.WriteString(" " + c.settings)
	}
	b.WriteString("\n" + c.text + "\n\n")
}

// vttFile is a WebVTT file of cues, in the cues' own time.
func vttFile(cues []vttCue) []byte {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		c.write(&b)
	}
	return []byte(b.String())
}

// topLine is the WebVTT setting of a cue drawn at the top of the picture:
// its first line on the picture's first.
const topLine = "line:0"

var (
	// srtTiming is a SubRip cue's timing line.
	srtTiming = regexp.MustCompile(`^\s*(\d+):(\d\d):(\d\d)[,.](\d{3})\s+-->\s+(\d+):(\d\d):(\d\d)[,.](\d{3})`)
	// placeTag says where a cue is drawn, by the keys of a number pad: 1 to
	// 3 along the bottom, 7 to 9 along the top.
	placeTag = regexp.MustCompile(`\{\\an([1-9])\}`)
	// fontTag is SubRip's font markup, which WebVTT has none of.
	fontTag = regexp.MustCompile(`(?i)</?font(\s[^>]*)?>`)
)

// cuesFromSRT reads a SubRip file as ffmpeg writes one into WebVTT cues.
//
// Tracks are converted through SubRip, not straight to WebVTT, for where a
// cue is drawn. A subtitle's author moves a line to the top of the picture
// ({\an8}) when the bottom already holds words: a sign, a caption, or the
// film's own subtitles for a scene in another language. ffmpeg's WebVTT
// writer drops that and its SubRip writer keeps it, so every such line was
// drawn at the bottom, over the words it was moved clear of. Here a cue
// placed along the top gets the setting line:0, which the apps that draw
// cues read, and the tag leaves its text. Bold, italics and underlines stay
// as they are, the same in both formats; font tags go.
//
// places is false for a track that can't say where one line goes, whose
// tags are then only taken out (placesLines).
//
// A cue starts at a number on a line of its own, after a blank line, with a
// timing line under it; anything else is the text of the cue before, so a
// blank line inside a cue's text ends nothing. Such lines are left out, as
// WebVTT ends a cue at one. A cue whose times can't be read is dropped with
// its text.
func cuesFromSRT(data []byte, places bool) []vttCue {
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n")
	var (
		cues []vttCue
		cue  vttCue
		body []string
		open bool
	)
	end := func() {
		if open {
			if c, ok := placed(cue, body, places); ok {
				cues = append(cues, c)
			}
		}
		open, body = false, nil
	}
	for i := 0; i < len(lines); i++ {
		if !srtCueStarts(lines, i) {
			if open {
				body = append(body, lines[i])
			}
			continue
		}
		end()
		i++ // the timing line
		m := srtTiming.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		cue = vttCue{start: srtTime(m[1:5]), end: srtTime(m[5:9])}
		open = cue.end > cue.start
	}
	end()
	return cues
}

// srtCueStarts reports whether line i is a cue's number: digits alone,
// after a blank line or at the start, with a timing line under it.
func srtCueStarts(lines []string, i int) bool {
	if i+1 >= len(lines) || !strings.Contains(lines[i+1], "-->") || (i > 0 && strings.TrimSpace(lines[i-1]) != "") {
		return false
	}
	n := strings.TrimSpace(lines[i])
	return n != "" && strings.Trim(n, "0123456789") == ""
}

// srtTime is hours, minutes, seconds and milliseconds in µs.
func srtTime(parts []string) int64 {
	var n [4]int64
	for i, p := range parts {
		n[i], _ = strconv.ParseInt(p, 10, 64)
	}
	return (((n[0]*60+n[1])*60+n[2])*1000 + n[3]) * 1000
}

// placesLines reports whether a text track of the file at path can place
// one line apart from the others. An MP4 or MOV track can't: it has one
// alignment for all of them, within a box that is itself somewhere on the
// picture. ffmpeg leaves the box out and puts the alignment on every line,
// and a muxer that wrote zeros there, for the top of a box at the bottom,
// would have the whole track drawn at the top of the picture.
func placesLines(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer func() { _ = f.Close() }()
	var head [8]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return true
	}
	switch string(head[4:]) {
	case "ftyp", "moov", "mdat", "wide", "free", "skip", "pnot": // QuickTime's files can begin with any
		return false
	}
	return true
}

// placed is cue with the text of a SubRip cue's lines: its place read from
// the first tag that gives one, when the track places lines, and every such
// tag taken out. It is false for a cue with nothing to show.
func placed(cue vttCue, body []string, places bool) (vttCue, bool) {
	text := strings.Join(body, "\n")
	if m := placeTag.FindStringSubmatch(text); m != nil {
		if places && m[1] >= "7" {
			cue.settings = topLine
		}
		text = placeTag.ReplaceAllString(text, "")
	}
	text = fontTag.ReplaceAllString(text, "")
	var shown []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) != "" {
			shown = append(shown, line)
		}
	}
	cue.text = strings.Join(shown, "\n")
	return cue, len(shown) > 0
}

// vttSegment is one HLS subtitle segment: the cues that overlap [from, to),
// in file time, with a timestamp map that puts file time zero where the
// video's fragments have it (vodTimeOffset). A cue that spans segments is
// repeated in each, as HLS expects.
func vttSegment(cues []vttCue, from, to int64) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:%d,LOCAL:00:00:00.000\n\n", vodTimeOffset*90000)
	for _, c := range cues {
		if c.end <= from || c.start >= to {
			continue
		}
		b.WriteString(formatVTTTime(c.start))
		b.WriteString(" --> ")
		b.WriteString(formatVTTTime(c.end))
		if c.settings != "" {
			b.WriteString(" " + c.settings)
		}
		b.WriteString("\n" + c.text + "\n\n")
	}
	return []byte(b.String())
}
