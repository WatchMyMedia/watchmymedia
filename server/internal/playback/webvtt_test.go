package playback

import (
	"strings"
	"testing"
)

func TestVTTSegments(t *testing.T) {
	t.Parallel()
	in := "WEBVTT\r\n\r\nNOTE made by hand\r\n\r\n00:00:01.000 --> 00:00:03.500\r\nFirst line\r\n\r\n2\r\n00:07.900 --> 00:00:09.200 line:90%\r\nAcross a\r\nboundary\r\n\r\n00:00:30.000 --> 00:00:33.000\r\nHalf way\r\n\r\nbroken --> nope\r\nx\r\n"
	cues := parseVTT([]byte(in))
	if len(cues) != 3 || cues[1].start != 7_900_000 || cues[1].settings != "line:90%" || cues[1].text != "Across a\nboundary" {
		t.Fatalf("cues = %+v", cues)
	}
	seg := string(vttSegment(cues, 4_000_000, 8_000_000))
	if !strings.HasPrefix(seg, "WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:900000,LOCAL:00:00:00.000\n\n") || strings.Contains(seg, "First line") || !strings.Contains(seg, "00:00:07.900 --> 00:00:09.200 line:90%\nAcross a\nboundary\n") {
		t.Errorf("segment 4-8:\n%s", seg)
	}
	// The spanning cue repeats in the next segment; an empty one is still valid.
	if next := string(vttSegment(cues, 8_000_000, 12_000_000)); !strings.Contains(next, "Across a") {
		t.Errorf("segment 8-12:\n%s", next)
	}
	if empty := string(vttSegment(cues, 12_000_000, 16_000_000)); strings.Contains(empty, "-->") {
		t.Errorf("segment 12-16:\n%s", empty)
	}
	if formatVTTTime(3_723_004_000) != "01:02:03.004" {
		t.Error(formatVTTTime(3_723_004_000))
	}
}

// A SubRip file as ffmpeg writes one becomes WebVTT cues that say which the
// track places at the top of the picture.
func TestCuesFromSRT(t *testing.T) {
	t.Parallel()
	in := "\ufeff1\n00:00:01,000 --> 00:00:03,000\nAt the bottom\n\n" +
		"2\r\n00:00:04,000 --> 00:00:06,500\r\n{\\an8}<i>At the top\r\nover two lines</i>\r\n\r\n" +
		"3\n00:00:07,000 --> 00:00:08,000\n{\\an7}Top left\n\n" +
		"4\n00:00:08,000 --> 00:00:09,000\n{\\an9}Top right\n\n" +
		"5\n00:00:09,000 --> 00:00:10,000\n{\\an2}Told to stay at the bottom\n\n" +
		"6\n00:00:10,000 --> 00:00:11,000\n{\\an5}In the middle\n\n" +
		"7\n00:00:11,000 --> 00:00:12,000\n<font face=\"Arial\" size=\"20\" color=\"#ffff00\">In yellow</font> and <b>bold</b>, <FONT>twice</FONT>\n\n" +
		// A blank line inside a cue's text, and a number alone under it.
		"8\n00:00:12,000 --> 00:00:13,000\nThe year was\n\n1999\nor so {she said}\n\n" +
		// Times that can't be read: dropped with its text.
		"9\n00:00:xx,000 --> nope\nLost\n\n" +
		// Ends before it starts, and nothing to show.
		"10\n00:00:15,000 --> 00:00:14,000\nBackwards\n\n" +
		"11\n00:00:15,000 --> 00:00:16,000\n{\\an8}\n\n" +
		// The first tag is the cue's place.
		"12\n01:02:03,004 --> 01:02:05,000\n{\\an8}First{\\an2} wins\n"
	want := []vttCue{
		{1_000_000, 3_000_000, "", "At the bottom"},
		{4_000_000, 6_500_000, "line:0", "<i>At the top\nover two lines</i>"},
		{7_000_000, 8_000_000, "line:0", "Top left"},
		{8_000_000, 9_000_000, "line:0", "Top right"},
		{9_000_000, 10_000_000, "", "Told to stay at the bottom"},
		{10_000_000, 11_000_000, "", "In the middle"},
		{11_000_000, 12_000_000, "", "In yellow and <b>bold</b>, twice"},
		{12_000_000, 13_000_000, "", "The year was\n1999\nor so {she said}"},
		{3_723_004_000, 3_725_000_000, "line:0", "First wins"},
	}
	got := cuesFromSRT([]byte(in), true)
	if len(got) != len(want) {
		t.Fatalf("%d cues, want %d: %+v", len(got), len(want), got)
	}
	for i, c := range got {
		if c != want[i] {
			t.Errorf("cue %d = %+v, want %+v", i+1, c, want[i])
		}
	}
	// A track that can't place a line: the same cues and words, none placed.
	for i, c := range cuesFromSRT([]byte(in), false) {
		if unplaced := (vttCue{start: want[i].start, end: want[i].end, text: want[i].text}); c != unplaced {
			t.Errorf("cue %d of a track with no places = %+v, want %+v", i+1, c, unplaced)
		}
	}
	// The file they make is read back as the same cues.
	file := vttFile(got)
	if !strings.HasPrefix(string(file), "WEBVTT\n\n00:00:01.000 --> 00:00:03.000\nAt the bottom\n\n00:00:04.000 --> 00:00:06.500 line:0\n<i>At the top\nover two lines</i>\n\n") {
		t.Errorf("file:\n%s", file)
	}
	back := parseVTT(file)
	if len(back) != len(got) {
		t.Fatalf("read back %d cues, want %d", len(back), len(got))
	}
	for i := range back {
		if back[i] != got[i] {
			t.Errorf("cue %d read back as %+v, want %+v", i+1, back[i], got[i])
		}
	}
	if cues := cuesFromSRT(nil, true); len(cues) != 0 || string(vttFile(cues)) != "WEBVTT\n\n" {
		t.Errorf("an empty track: %+v", cues)
	}
}
