package playback

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"watchmymedia/server/internal/probe"
)

func TestChapterMarks(t *testing.T) {
	t.Parallel()
	const hour = 3_600_000
	cases := []struct {
		name     string
		chapters []probe.Chapter
		duration int64
		want     []Chapter
	}{
		{name: "none", duration: hour},
		{name: "one chapter is the whole file", duration: hour, chapters: []probe.Chapter{{StartMs: 0, EndMs: hour, Title: "Opening"}}},
		{
			name: "named", duration: hour,
			chapters: []probe.Chapter{{StartMs: 0, Title: "Opening"}, {StartMs: 600_000, Title: "  The   Heist "}, {StartMs: 3_300_000, Title: "End Credits"}},
			want:     []Chapter{{StartMs: 0, Name: "Opening"}, {StartMs: 600_000, Name: "The Heist"}, {StartMs: 3_300_000, Name: "End Credits"}},
		},
		{
			name: "numbered and timed names are left out", duration: hour,
			chapters: []probe.Chapter{
				{StartMs: 0, Title: "Chapter 01"}, {StartMs: 1000, Title: "Chapter 2"}, {StartMs: 2000, Title: "ch. 3"},
				{StartMs: 3000, Title: "04"}, {StartMs: 4000, Title: "00:12:30.000"}, {StartMs: 5000, Title: "12:30"},
				{StartMs: 6000, Title: "Kapitel 7"}, {StartMs: 7000, Title: "Capítulo 8"}, {StartMs: 8000, Title: "Chapter #9"},
				{StartMs: 9000, Title: ""}, {StartMs: 10_000, Title: "Chapter 11: The Return"}, {StartMs: 11_000, Title: "Part 2"},
			},
			want: []Chapter{
				{StartMs: 0}, {StartMs: 1000}, {StartMs: 2000}, {StartMs: 3000}, {StartMs: 4000}, {StartMs: 5000},
				{StartMs: 6000}, {StartMs: 7000}, {StartMs: 8000}, {StartMs: 9000},
				{StartMs: 10_000, Name: "Chapter 11: The Return"}, {StartMs: 11_000, Name: "Part 2"},
			},
		},
		{
			name: "clamped to the file and sorted", duration: 10_000,
			chapters: []probe.Chapter{{StartMs: 4000, Title: "B"}, {StartMs: -20, Title: "A"}, {StartMs: 10_000, Title: "At the end"}, {StartMs: 12_000, Title: "After"}},
			want:     []Chapter{{StartMs: 0, Name: "A"}, {StartMs: 4000, Name: "B"}},
		},
		{
			name: "duplicates keep the named one", duration: hour,
			chapters: []probe.Chapter{{StartMs: 0, Title: "Chapter 1"}, {StartMs: 0, Title: "Cold open"}, {StartMs: 5000, Title: "Titles"}, {StartMs: 5000, Title: "Again"}},
			want:     []Chapter{{StartMs: 0, Name: "Cold open"}, {StartMs: 5000, Name: "Titles"}},
		},
		{
			name: "duplicates leave fewer than two", duration: hour,
			chapters: []probe.Chapter{{StartMs: 0, Title: "A"}, {StartMs: 0, Title: "B"}},
		},
		{
			name: "unknown duration keeps every start", duration: 0,
			chapters: []probe.Chapter{{StartMs: 0}, {StartMs: 90_000_000}},
			want:     []Chapter{{StartMs: 0}, {StartMs: 90_000_000}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := ChapterMarks(c.chapters, c.duration)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("ChapterMarks = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestChapterMarksLimits(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", 200)
	got := ChapterMarks([]probe.Chapter{{StartMs: 0, Title: long}, {StartMs: 1000, Title: "B"}}, 60_000)
	if n := len([]rune(got[0].Name)); n != maxChapterName || !strings.HasSuffix(got[0].Name, "…") {
		t.Errorf("long name = %d characters (%q)", n, got[0].Name)
	}
	many := make([]probe.Chapter, maxChapters+1)
	for i := range many {
		many[i] = probe.Chapter{StartMs: int64(i) * 1000, Title: fmt.Sprint("Scene ", i)}
	}
	if got := ChapterMarks(many, int64(len(many))*1000); got != nil {
		t.Errorf("%d chapters gave %d marks, want none", len(many), len(got))
	}
	if got := ChapterMarks(many[:maxChapters], int64(len(many))*1000); len(got) != maxChapters {
		t.Errorf("%d chapters gave %d marks", maxChapters, len(got))
	}
}
