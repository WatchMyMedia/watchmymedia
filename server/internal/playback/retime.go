package playback

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Retime is a change of a subtitle's times: each is multiplied by Speed and
// then moved ShiftMs later (or, below zero, earlier). A person's timing, an
// event playlist's start and the server's own correction of a subtitle are
// all one, so there is one place that moves cues.
type Retime struct {
	Speed   float64 // 0 is 1, the times' own speed
	ShiftMs int64
}

// None reports whether it leaves every time where it is.
func (r Retime) None() bool { return (r.Speed == 0 || r.Speed == 1) && r.ShiftMs == 0 }

// Later is the change with everything ms later on top.
func (r Retime) Later(ms int64) Retime {
	r.ShiftMs += ms
	return r
}

// String names the change, for the file that holds a track after it.
func (r Retime) String() string {
	if r.Speed == 0 {
		r.Speed = 1
	}
	return "r" + strconv.FormatFloat(r.Speed, 'g', -1, 64) + "t" + strconv.FormatInt(r.ShiftMs, 10)
}

// at is where a time, in ms, goes.
func (r Retime) at(ms int64) int64 {
	if r.Speed != 0 && r.Speed != 1 {
		ms = int64(math.Round(float64(ms) * r.Speed))
	}
	return ms + r.ShiftMs
}

// span is where a cue goes, and false for one that would end before the
// film starts, which is dropped.
func (r Retime) span(start, end int64) (int64, int64, bool) {
	start, end = r.at(start), r.at(end)
	return max(start, 0), end, end > 0
}

// RetimeSubtitle changes the times of a WebVTT or ASS track's cues.
func RetimeSubtitle(data []byte, format string, r Retime) []byte {
	if r.None() {
		return data
	}
	if format == "ass" {
		return retimeASS(data, r)
	}
	var kept []vttCue
	for _, c := range parseVTT(data) {
		if start, end, ok := r.span(c.start/1000, c.end/1000); ok {
			c.start, c.end = start*1000, end*1000
			kept = append(kept, c)
		}
	}
	return vttFile(kept)
}

// ShiftSubtitle moves every cue of a WebVTT or ASS track ms earlier, or for
// a negative ms later: an event playlist's time starts at the session's
// start, while tracks are in file time.
func ShiftSubtitle(data []byte, format string, ms int64) []byte {
	return RetimeSubtitle(data, format, Retime{ShiftMs: -ms})
}

// retimeASS changes the Start and End of each Dialogue line.
func retimeASS(data []byte, r Retime) []byte {
	var b strings.Builder
	for line := range strings.SplitAfterSeq(string(data), "\n") {
		d, ok := parseDialogue(line)
		if !ok {
			b.WriteString(line)
			continue
		}
		if start, end, ok := r.span(d.start, d.end); ok {
			b.WriteString("Dialogue:" + d.layer + "," + formatASSTime(start) + "," + formatASSTime(end) + "," + d.rest)
		}
	}
	return []byte(b.String())
}

// dialogue is an ASS event line that shows something, with its times in ms.
type dialogue struct {
	layer, rest string
	start, end  int64
}

func parseDialogue(line string) (dialogue, bool) {
	line, ok := strings.CutPrefix(line, "Dialogue:")
	f := strings.SplitN(line, ",", 4)
	if !ok || len(f) < 4 {
		return dialogue{}, false
	}
	start, ok1 := parseASSTime(f[1])
	end, ok2 := parseASSTime(f[2])
	return dialogue{layer: f[0], rest: f[3], start: start, end: end}, ok1 && ok2
}

// parseASSTime reads H:MM:SS.cc, hundredths of a second, as ms.
func parseASSTime(s string) (int64, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, err1 := strconv.ParseInt(parts[0], 10, 64)
	m, err2 := strconv.ParseInt(parts[1], 10, 64)
	sec, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	return ((h*3600+m*60)*100 + int64(sec*100+0.5)) * 10, true
}

func formatASSTime(ms int64) string {
	cs := (ms + 5) / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

// TimesFormat is a picture track's cached form: the times it puts a picture
// up at, in ms, one to a line. Its pictures can't be read, but when they
// appear says when the film's lines are spoken.
const TimesFormat = "times"

// pictureBytes is the least a packet that draws something holds. The ones
// that only clear the picture before are a few short segments, PGS and DVB
// alike: about 40 bytes, against a kilobyte or more for a line of text.
const pictureBytes = 64

// packetsToTimes makes the framecrc list ffmpeg wrote of a picture track's
// packets, at path, the track's times.
func packetsToTimes(path string) error {
	data, err := readSubtitle(path)
	if err != nil {
		return err
	}
	var at []int64
	list := &frameTimes{packet: func(us, size int64) {
		if size >= pictureBytes {
			at = append(at, us/1000)
		}
	}}
	_, _ = list.Write(data) // it never fails
	var b strings.Builder
	for _, ms := range inOrder(at) {
		b.WriteString(strconv.FormatInt(ms, 10) + "\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

// CueStarts are the times a track's cues start at, in ms, in order and each
// once: of a WebVTT or ASS track, or of a picture track in TimesFormat.
func CueStarts(data []byte, format string) []int64 {
	var at []int64
	switch format {
	case "ass":
		for line := range strings.Lines(string(data)) {
			if d, ok := parseDialogue(line); ok {
				at = append(at, d.start)
			}
		}
	case TimesFormat:
		for line := range strings.Lines(string(data)) {
			if ms, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64); err == nil {
				at = append(at, ms)
			}
		}
	default:
		for _, c := range parseVTT(data) {
			at = append(at, c.start/1000)
		}
	}
	return inOrder(at)
}

func inOrder(at []int64) []int64 {
	slices.Sort(at)
	return slices.Compact(at)
}
