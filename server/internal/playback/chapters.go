package playback

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"watchmymedia/server/internal/probe"
)

// Chapter is where one of a file's chapters starts, for a mark on the
// player's scrubber (API level 45).
type Chapter struct {
	StartMs int64  `json:"startMs" doc:"Where the chapter starts, in the file's time, as startMs and segments count it."`
	Name    string `json:"name,omitempty" required:"false" doc:"The chapter's name, when the file gives it one. Absent when the file names it only by its number or its time (Chapter 03, 00:12:30.000): show a mark without a name."`
}

// The limits on what a decision says about chapters: a file with more
// marks than maxChapters is a file whose chapters mean nothing on a
// scrubber (some tools write one every few seconds), and a name is cut at
// maxChapterName characters.
const (
	maxChapters    = 500
	maxChapterName = 120
)

// numberedChapter matches names that say no more than where a chapter is:
// a number alone ("03", "3."), a word for chapter and a number ("Chapter
// 03", "Ch. 3", "Kapitel 3", "Chapitre 3", "Capítulo 3", "Capitolo 3",
// "Hoofdstuk 3", "Chapter #3", as authoring tools write in each language),
// or a time ("00:12:30.000", "12:30", "0:12:30,5").
var numberedChapter = regexp.MustCompile(`(?i)^(?:(?:chapter|chap|ch|kapitel|chapitre|cap[ií]tulo|capitolo|hoofdstuk)\s*[.:#-]?\s*)?\d+\s*\.?$|^\d{1,2}(?::\d{2}){1,2}(?:[.,]\d+)?$`)

// ChapterMarks is what a decision says about a file's chapters: where each
// starts, earliest first, with its name when the file gives it a real one.
// Starts before the file are moved to its start, chapters that start at or
// after its end are dropped, and so is a second chapter at the same start
// (the named one is kept). A file left with fewer than two has none: one
// chapter is the whole file, and a mark at its start says nothing.
func ChapterMarks(chapters []probe.Chapter, durationMs int64) []Chapter {
	marks := make([]Chapter, 0, len(chapters))
	for _, c := range chapters {
		start := max(c.StartMs, 0)
		if durationMs > 0 && start >= durationMs {
			continue
		}
		marks = append(marks, Chapter{StartMs: start, Name: chapterName(c.Title)})
	}
	slices.SortStableFunc(marks, func(a, b Chapter) int {
		switch {
		case a.StartMs < b.StartMs:
			return -1
		case a.StartMs > b.StartMs:
			return 1
		}
		return 0
	})
	out := marks[:0]
	for _, m := range marks {
		if n := len(out); n > 0 && out[n-1].StartMs == m.StartMs {
			if out[n-1].Name == "" {
				out[n-1].Name = m.Name
			}
			continue
		}
		out = append(out, m)
	}
	if len(out) < 2 || len(out) > maxChapters {
		return nil
	}
	return out
}

// chapterName is a chapter's title as a player shows it: trimmed, cut at
// maxChapterName characters, and empty when it names only the chapter's
// number or time.
func chapterName(title string) string {
	name := strings.Join(strings.Fields(title), " ")
	if name == "" || numberedChapter.MatchString(name) {
		return ""
	}
	if utf8.RuneCountInString(name) > maxChapterName {
		runes := []rune(name)
		name = strings.TrimSpace(string(runes[:maxChapterName-1])) + "…"
	}
	return name
}
