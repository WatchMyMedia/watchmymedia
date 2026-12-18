//go:build !windows

package segments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/ffexec/ffexectest"
	"watchmymedia/server/internal/probe"
)

// fakeFFmpeg writes a script that fails as ffmpeg would.
func fakeFFmpeg(t *testing.T, stderr string, code string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ffmpeg")
	script := "#!/bin/sh\necho '" + stderr + "' >&2\nexit " + code + "\n"
	if err := ffexectest.WriteScript(path, script); err != nil {
		t.Fatal(err)
	}
	return path
}

// ffmpeg that could not run, or ran out of open files, says nothing about
// the file; ffmpeg rejecting the file does.
func TestDecoderTellsNoDecoderFromBadFile(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "ffmpeg")
	for _, c := range []struct {
		name      string
		dec       Decoder
		noDecoder bool
	}{
		{"missing", Decoder{FFmpeg: missing}, true},
		{"missing under nice", Decoder{FFmpeg: missing, Nice: true}, true},
		{"system out of open files", Decoder{FFmpeg: fakeFFmpeg(t, "/m/e.mkv: Too many open files in system", "1"), Nice: true}, true},
		{"cannot execute", Decoder{FFmpeg: fakeFFmpeg(t, "", "126")}, true},
		{"bad file", Decoder{FFmpeg: fakeFFmpeg(t, "/m/e.mkv: Invalid data found when processing input", "1"), Nice: true}, false},
	} {
		_, err := c.dec.PCM(context.Background(), "/m/e.mkv", 1, 0, 1000)
		if err == nil {
			t.Fatalf("%s: no error", c.name)
		}
		if got := errors.Is(err, ErrNoDecoder); got != c.noDecoder {
			t.Errorf("%s: %v, no decoder = %v, want %v", c.name, err, got, c.noDecoder)
		}
	}
}

// A decode stopped at its timeout having had almost no CPU says the machine
// was busy, not that the file is bad; one that could not open a file that
// is not there, or was interrupted opening it, says nothing about the file
// either. A file ffmpeg rejects is still a bad file.
func TestDecoderTellsNotNowFromBadFile(t *testing.T) {
	t.Parallel()
	asleep := filepath.Join(t.TempDir(), "ffmpeg")
	if err := ffexectest.WriteScript(asleep, "#!/bin/sh\nexec sleep 30\n"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name         string
		dec          Decoder
		notNow, busy bool
	}{
		{"starved", Decoder{FFmpeg: asleep, Timeout: 300 * time.Millisecond}, true, true},
		{"file gone", Decoder{FFmpeg: fakeFFmpeg(t, "[in#0 @ 0x1] Error opening input: No such file or directory", "254"), Nice: true}, true, false},
		{"open interrupted", Decoder{FFmpeg: fakeFFmpeg(t, "[in#0 @ 0x1] Error opening input: Interrupted system call", "252")}, true, false},
		{"bad file", Decoder{FFmpeg: fakeFFmpeg(t, "/m/e.mkv: Invalid data found when processing input", "1")}, false, false},
	} {
		_, err := c.dec.PCM(t.Context(), "/m/e.mkv", 1, 0, 1000)
		if err == nil {
			t.Fatalf("%s: no error", c.name)
		}
		if errors.Is(err, ErrNoDecoder) {
			t.Errorf("%s: %v is ErrNoDecoder", c.name, err)
		}
		if got := errors.Is(err, ErrNotNow); got != c.notNow {
			t.Errorf("%s: %v, not now = %v, want %v", c.name, err, got, c.notNow)
		}
		if got := errors.Is(err, ErrBusy); got != c.busy {
			t.Errorf("%s: %v, busy = %v, want %v", c.name, err, got, c.busy)
		}
	}
	// The caller ending the decode is neither.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (Decoder{FFmpeg: asleep}).PCM(ctx, "/m/e.mkv", 1, 0, 1000); err == nil || errors.Is(err, ErrNotNow) {
		t.Errorf("cancelled: %v", err)
	}
}

// A decode that worked the CPU for most of its time and still did not
// finish is a slow file, recorded as it was; one that had a sliver of it
// was starved.
func TestStarved(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cpu  time.Duration
		want bool
	}{{0, true}, {10 * time.Second, true}, {74 * time.Second, true}, {75 * time.Second, false}, {4 * time.Minute, false}} {
		if got := starved(c.cpu, 5*time.Minute); got != c.want {
			t.Errorf("starved(%s) = %v, want %v", c.cpu, got, c.want)
		}
	}
}

// seasonsOfTwo makes two seasons of two 40-minute episodes each, named
// /tv/Show/S<s>E<e>.mkv, and returns their file IDs by season.
func seasonsOfTwo(t *testing.T, ctx context.Context, q *db.Queries) [2][]int64 {
	t.Helper()
	lib, _ := q.UpsertLibrary(ctx, db.UpsertLibraryParams{Type: "tv", Name: "TV", Path: "/tv"})
	show, _ := q.UpsertShow(ctx, db.UpsertShowParams{LibraryID: lib.ID, TmdbID: 1, Title: "Show", Genres: "[]", Credits: "[]"})
	raw := mustJSON(t, probe.MediaInfo{DurationMs: 40 * 60_000, Audio: []probe.AudioStream{{Index: 1, Default: true}}})
	var files [2][]int64
	for s := range int64(2) {
		season, _ := q.UpsertSeason(ctx, db.UpsertSeasonParams{ShowID: show.ID, Number: s + 1, Name: "Season", EpisodeCount: 2})
		for e := range int64(2) {
			f, err := q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: lib.ID, Path: fmt.Sprintf("/tv/Show/S%dE%d.mkv", s+1, e+1), Size: 1,
				Mtime: db.FormatTime(time.Now()), AddedAt: db.FormatTime(time.Now()), Parsed: "{}", Probe: &raw, LastSeenAt: db.FormatTime(time.Now()), SeenInScan: 1})
			if err != nil {
				t.Fatal(err)
			}
			ep, _ := q.UpsertEpisode(ctx, db.UpsertEpisodeParams{SeasonID: season.ID, ShowID: show.ID, Number: e + 1, Title: "E"})
			_ = q.InsertEpisodeFile(ctx, db.InsertEpisodeFileParams{EpisodeID: ep.ID, MediaFileID: f.ID})
			files[s] = append(files[s], f.ID)
		}
	}
	return files
}

func analysed(ctx context.Context, q *db.Queries, id int64) bool {
	_, err := q.GetSegmentAnalysis(ctx, db.GetSegmentAnalysisParams{MediaFileID: id, Source: "fingerprint"})
	return err == nil
}

// A season with a file that could not be opened just then (being replaced
// in place, as Tdarr does) records nothing and stays to do; the next season
// goes on, and a file ffmpeg rejects there is recorded as analysed.
func TestDetectorPutsOffASeasonWithAFileNotThere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	conn := dbtest.OpenPath(t, filepath.Join(t.TempDir(), "t.db"))
	q := db.New(conn)
	files := seasonsOfTwo(t, ctx, q)
	ffmpeg := filepath.Join(t.TempDir(), "ffmpeg")
	script := "#!/bin/sh\ncase \"$*\" in\n*S1E2.mkv*) echo '[in#0 @ 0x1] Error opening input: No such file or directory' >&2; exit 254;;\n" +
		"*) echo 'Invalid data found when processing input' >&2; exit 1;;\nesac\n"
	if err := ffexectest.WriteScript(ffmpeg, script); err != nil {
		t.Fatal(err)
	}
	d := NewDetector(q, conn, events.NewBus(), Decoder{FFmpeg: ffmpeg}, slog.New(slog.DiscardHandler))
	if err := d.RunOnce(ctx); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, id := range files[0] {
		if analysed(ctx, q, id) {
			t.Errorf("season 1 file %d recorded although one of its files was not there", id)
		}
	}
	for _, id := range files[1] {
		if !analysed(ctx, q, id) {
			t.Errorf("season 2 file %d not recorded", id)
		}
	}
	if pending, _ := q.ListSeasonsToFingerprint(ctx, AlgoVersion); len(pending) != 1 {
		t.Errorf("pending seasons = %v, want season 1 only", pending)
	}
}

// When the machine is too busy to give a decode the CPU, the run stops at
// once: nothing is recorded and the next season is not tried.
func TestDetectorStopsWhenTheMachineIsBusy(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	conn := dbtest.OpenPath(t, filepath.Join(t.TempDir(), "t.db"))
	q := db.New(conn)
	files := seasonsOfTwo(t, ctx, q)
	dir := t.TempDir()
	ffmpeg, calls := filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "calls")
	if err := ffexectest.WriteScript(ffmpeg, "#!/bin/sh\necho call >> '"+calls+"'\nexec sleep 30\n"); err != nil {
		t.Fatal(err)
	}
	d := NewDetector(q, conn, events.NewBus(), Decoder{FFmpeg: ffmpeg, Timeout: 300 * time.Millisecond}, slog.New(slog.DiscardHandler))
	if err := d.RunOnce(ctx); !errors.Is(err, ErrBusy) {
		t.Fatalf("run: %v, want ErrBusy", err)
	}
	for _, s := range files {
		for _, id := range s {
			if analysed(ctx, q, id) {
				t.Errorf("file %d recorded", id)
			}
		}
	}
	if b, _ := os.ReadFile(calls); strings.Count(string(b), "call") != 1 {
		t.Errorf("ffmpeg ran %d times, want once", strings.Count(string(b), "call"))
	}
}
