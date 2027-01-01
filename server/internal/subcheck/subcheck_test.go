package subcheck

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/subcheck/subchecktest"
	"watchmymedia/server/internal/subsync"
)

// env is a server's checks of one film: 60 minutes, with an English text
// track (s2) unless a test says otherwise.
type env struct {
	*Service
	t    *testing.T
	conn *sql.DB
	src  *subchecktest.Source
	dir  string
	file File
}

var film = subchecktest.Film(1)

func newEnv(t *testing.T, streams ...probe.SubtitleStream) *env {
	t.Helper()
	conn, q := dbtest.Open(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "The Long Harbour (2031).mkv")
	if err := os.WriteFile(path, []byte("a film"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib, err := q.UpsertLibrary(t.Context(), db.UpsertLibraryParams{Type: "movie", Name: "Movies", Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	now := db.FormatTime(time.Now())
	row, err := q.UpsertMediaFile(t.Context(), db.UpsertMediaFileParams{LibraryID: lib.ID, Path: path, Size: 6, Mtime: now, AddedAt: now, Parsed: "{}", LastSeenAt: now, SeenInScan: 1})
	if err != nil {
		t.Fatal(err)
	}
	src := subchecktest.FFmpeg(t, subchecktest.Again(film, 7), subchecktest.Again(film, 8))
	subs := playback.NewSubtitles(src.Bin, filepath.Join(t.TempDir(), "subtitles"))
	subs.ReadsAtNormalPriority()
	subs.PrepareDelay = 0
	t.Cleanup(subs.Close)
	store := settings.New(q)
	s := New(q, store, subs, slog.New(slog.DiscardHandler))
	t.Cleanup(s.Close)
	if streams == nil {
		streams = []probe.SubtitleStream{{Index: 2, Codec: "subrip", Language: "eng"}}
	}
	e := &env{Service: s, t: t, conn: conn, src: src, dir: dir}
	e.file = NewFile(row, &probe.MediaInfo{DurationMs: subchecktest.FilmMs, Subtitles: streams}, nil)
	e.turn("1")
	return e
}

func (e *env) turn(v string) {
	e.t.Helper()
	if err := e.settings.Set(e.t.Context(), settings.KeySubtitleFixTiming, v); err != nil {
		e.t.Fatal(err)
	}
}

// beside puts a subtitle file beside the film.
func (e *env) beside(name string, starts []int64) Track {
	e.t.Helper()
	side := playback.Sidecar{Path: filepath.Join(e.dir, name), Codec: "webvtt", Language: "es"}
	if err := os.WriteFile(side.Path, []byte(subchecktest.VTT(starts)), 0o600); err != nil {
		e.t.Fatal(err)
	}
	e.file.Beside = append(e.file.Beside, side)
	return Track{Key: BesideKey(side), File: side}
}

// download keeps a subtitle as if it had been downloaded.
func (e *env) download(result string, exact int64, starts []int64) Track {
	e.t.Helper()
	path := filepath.Join(e.t.TempDir(), result+".srt")
	if err := os.WriteFile(path, []byte(subchecktest.SRT(starts)), 0o600); err != nil {
		e.t.Fatal(err)
	}
	row, err := e.q.InsertDownloadedSubtitle(e.t.Context(), db.InsertDownloadedSubtitleParams{MediaFileID: e.file.ID, Provider: "opensubtitles", ProviderFileID: result, Language: "en", HashMatch: exact, Path: path})
	if err != nil {
		e.t.Fatal(err)
	}
	return Download(row)
}

func wait10(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("still not done")
	}
}

// read has the film's own tracks read out of it, as a play does.
func (e *env) read() {
	e.t.Helper()
	refs := e.references(e.file, nil)
	wait10(e.t, e.subs.Prepare(e.file.ID, e.file.Path, refs.text, refs.pictures...))
}

// soon checks the film's subtitles as a play does, and waits for it all.
func (e *env) soon() {
	e.t.Helper()
	wait10(e.t, e.Soon(e.file, "", nil))
	e.runs.Wait()
}

func (e *env) current(t Track) Version {
	return e.Current(e.t.Context(), e.file.ID, e.file.Size, []Track{t})[t.Key]
}

func (e *env) row(t Track) (db.SubtitleCheck, bool) {
	e.t.Helper()
	c, err := e.q.GetSubtitleCheck(e.t.Context(), db.GetSubtitleCheckParams{FileID: e.file.ID, TrackKey: t.Key})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		e.t.Fatal(err)
	}
	return c, err == nil
}

func (e *env) want(t Track, answer Answer, by string, number int64) {
	e.t.Helper()
	c, ok := e.row(t)
	if !ok || c.Answer != string(answer) || c.Reference != by || c.Base != number {
		e.t.Fatalf("%s: %+v (kept %t), want %s by %q, version %d", t.Key, c, ok, answer, by, number)
	}
	if v := e.current(t); v.Number != number {
		e.t.Errorf("%s: version %d is served, want %d", t.Key, v.Number, number)
	}
}

func near(v Version, speed float64, shift int64) bool {
	return math.Abs(v.Fix.Speed-speed) < 1e-4 && math.Abs(float64(v.Fix.ShiftMs-shift)) < 100
}

// Only one speed and one shift for the whole subtitle is a correction.
func TestJudge(t *testing.T) {
	t.Parallel()
	one := []subsync.Stretch{{Shift: 1499.6}}
	for _, c := range []struct {
		name string
		r    subsync.Result
		want Answer
		fix  playback.Retime
	}{
		{"in step", subsync.Result{Answer: subsync.InStep, Speed: 1, Stretches: one}, InStep, playback.Retime{}},
		{"off by one shift", subsync.Result{Answer: subsync.Corrected, Speed: 1.001, Stretches: one}, Corrected, playback.Retime{Speed: 1.001, ShiftMs: 1500}},
		{"another cut", subsync.Result{Answer: subsync.Corrected, Speed: 1, Stretches: []subsync.Stretch{{}, {First: 300, Shift: 90_000}}}, NotSure, playback.Retime{}},
		{"lines with no place", subsync.Result{Answer: subsync.Corrected, Speed: 1, Stretches: one, Dropped: [][2]int{{4, 9}}}, NotSure, playback.Retime{}},
		{"not sure", subsync.Result{Answer: subsync.NotSure}, NotSure, playback.Retime{}},
		{"another film's", subsync.Result{Answer: subsync.NotThis}, NotThis, playback.Retime{}},
	} {
		if got, fix := judge(c.r); got != c.want || fix != c.fix {
			t.Errorf("%s: %s %+v, want %s %+v", c.name, got, fix, c.want, c.fix)
		}
	}
}

func TestAnswers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	drifts := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, subchecktest.PAL, 2_000))
	late := e.download("77", 0, subchecktest.Off(film, 1, -4_000))
	fits := e.beside("The Long Harbour (2031).fr.vtt", film)
	cut := e.beside("The Long Harbour (2031).de.vtt", subchecktest.Cut(film))
	other := e.beside("The Long Harbour (2031).it.vtt", subchecktest.Film(99))
	exact := e.download("78", 1, subchecktest.Off(film, 1, 6_000))
	e.read()
	e.soon()
	e.want(drifts, Corrected, byText, 1)
	e.want(late, Corrected, byText, 1)
	e.want(fits, InStep, byText, 0)
	e.want(cut, NotSure, "", 0)
	e.want(other, NotThis, byText, 0)
	if c, ok := e.row(exact); ok {
		t.Errorf("a download made for this very file was checked: %+v", c)
	}
	if v := e.current(drifts); !near(v, subchecktest.PAL, 2_000) {
		t.Errorf("drifting: %+v", v)
	}
	if v := e.current(late); !near(v, 1, -4_000) {
		t.Errorf("late: %+v", v)
	}
	if e.src.Reads() != 1 {
		t.Errorf("the film was read %d times, want once", e.src.Reads())
	}

	// Done once: what is known isn't found again at the next play.
	if _, err := e.conn.ExecContext(t.Context(), `UPDATE subtitle_checks SET checked_at = 'before'`); err != nil {
		t.Fatal(err)
	}
	e.soon()
	for _, track := range []Track{drifts, late, fits, cut, other} {
		if c, _ := e.row(track); c.CheckedAt != "before" {
			t.Errorf("%s was checked again", track.Key)
		}
	}
	// Until the way of checking changes.
	if _, err := e.conn.ExecContext(t.Context(), `UPDATE subtitle_checks SET method = 0 WHERE track_key = ?`, drifts.Key); err != nil {
		t.Fatal(err)
	}
	e.soon()
	e.want(drifts, Corrected, byText, 1)
	if c, _ := e.row(drifts); c.CheckedAt == "before" || c.Method != method {
		t.Errorf("not checked again for a new method: %+v", c)
	}
}

// The file's own text track comes first, then an exact download, then a
// picture track; forced tracks and a DVD's pictures aren't asked.
func TestReferences(t *testing.T) {
	t.Parallel()
	text := probe.SubtitleStream{Index: 2, Codec: "subrip"}
	forced := probe.SubtitleStream{Index: 3, Codec: "subrip", Forced: true}
	pgs := probe.SubtitleStream{Index: 4, Codec: "hdmv_pgs_subtitle", Image: true}
	dvb := probe.SubtitleStream{Index: 5, Codec: "dvb_subtitle", Image: true}
	dvd := probe.SubtitleStream{Index: 6, Codec: "dvd_subtitle", Image: true}
	for _, c := range []struct {
		name    string
		streams []probe.SubtitleStream
		exact   bool
		answer  Answer
		by      string
		reads   int
	}{
		{"text before all", []probe.SubtitleStream{forced, text, pgs}, true, Corrected, byText, 1},
		{"a download made for the file", []probe.SubtitleStream{forced, pgs}, true, Corrected, byDownload, 0},
		{"pictures of a Blu-ray", []probe.SubtitleStream{forced, pgs}, false, Corrected, byPicture, 1},
		{"pictures of a broadcast", []probe.SubtitleStream{dvb}, false, Corrected, byPicture, 1},
		{"pictures of a DVD", []probe.SubtitleStream{dvd}, false, NoReference, "", 0},
		{"only foreign lines", []probe.SubtitleStream{forced}, false, NoReference, "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, c.streams...)
			track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
			if c.exact {
				e.download("77", 1, film)
			}
			if refs := e.references(e.file, nil); len(refs.text) > 0 {
				e.read()
			}
			e.soon()
			if e.src.Reads() != c.reads {
				t.Errorf("the film was read %d times, want %d", e.src.Reads(), c.reads)
			}
			if c.answer == NoReference {
				if row, ok := e.row(track); ok {
					t.Fatalf("kept an answer with nothing to compare with: %+v", row)
				}
				return
			}
			e.want(track, c.answer, c.by, 1)
		})
	}
}

// Of several text tracks the one with the most lines is asked first, whatever
// its place in the file: a run of close starts is one line, so a track of
// signs drawn frame by frame hasn't the most. Of the pictures it is the ones
// nearest to the subtitle's lines in number. No kind is asked for long.
func TestOrderOfReferences(t *testing.T) {
	t.Parallel()
	r := &references{}
	r.kinds[0].kind, r.kinds[2].kind = byText, byPicture
	read := func(n, frames int) *source {
		return &source{read: func(context.Context) ([]int64, error) {
			var out []int64
			for i := range n * frames {
				out = append(out, int64(i/frames)*10_000+int64(i%frames)*42)
			}
			return out, nil
		}}
	}
	r.kinds[0].sources = []*source{read(30, 120), read(20, 1), read(900, 1), read(400, 1), {read: func(context.Context) ([]int64, error) { return nil, errors.New("broken") }}}
	r.kinds[2].sources = []*source{read(5000, 1), read(800, 3), read(20, 1), read(300, 1)}
	var got []int
	for ref := range r.each(t.Context(), 700) {
		got = append(got, len(ref.starts))
	}
	if want := "[900 400 30 800 300 5000]"; fmt.Sprint(got) != want {
		t.Errorf("asked tracks of %v lines, want %s", got, want)
	}
}

// A film whose text tracks are its talk and its signs. The signs start
// thousands of times over, and say nothing about a subtitle of the talk,
// whichever of the two tracks is asked first.
func TestSignsBesideTheTalk(t *testing.T) {
	t.Parallel()
	streams := []probe.SubtitleStream{{Index: 2, Codec: "ass", Language: "eng", Title: "Signs"}, {Index: 3, Codec: "ass", Language: "eng"}}
	for _, c := range []struct {
		name  string
		signs []int64
		other Answer // of another film's subtitle, which a few signs leave open
	}{
		{"few signs, frame by frame", subchecktest.Signs(1, 60, 60), NotSure},
		{"more signs than lines", subchecktest.Signs(1, 1600, 3), NotThis},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if len(c.signs) <= len(film) {
				t.Fatalf("%d starts of signs, %d of talk", len(c.signs), len(film))
			}
			e := newEnv(t, streams...)
			e.src.Track(t, 2, c.signs)
			late := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
			cut := e.beside("The Long Harbour (2031).de.vtt", subchecktest.Cut(film))
			other := e.beside("The Long Harbour (2031).it.vtt", subchecktest.Film(99))
			e.read()
			e.soon()
			e.want(late, Corrected, byText, 1)
			if v := e.current(late); !near(v, 1, 3_000) {
				t.Errorf("late: %+v", v)
			}
			e.want(cut, NotSure, "", 0)
			if c.other == NotThis {
				e.want(other, NotThis, byText, 0)
			} else {
				e.want(other, NotSure, "", 0)
			}
		})
	}
	// With the signs alone nothing is known.
	e := newEnv(t, streams[0])
	e.src.Track(t, 2, subchecktest.Signs(1, 300, 12))
	fits := e.beside("The Long Harbour (2031).es.vtt", film)
	e.read()
	e.soon()
	e.want(fits, NotSure, "", 0)
}

// A reference that couldn't be read when a check wasn't sure is asked the
// next time. Only the ones that were read are done with.
func TestUnreadReferenceIsTriedAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	cut := e.beside("The Long Harbour (2031).de.vtt", subchecktest.Cut(film))
	exact := e.download("77", 1, subchecktest.Cut(film))
	away := exact.File.Path + ".away"
	if err := os.Rename(exact.File.Path, away); err != nil {
		t.Fatal(err)
	}
	e.read()
	e.soon()
	e.want(cut, NotSure, "", 0)
	if c, _ := e.row(cut); c.Tried != "s2" {
		t.Errorf("tried %q, though only s2 was read", c.Tried)
	}
	if err := os.Rename(away, exact.File.Path); err != nil {
		t.Fatal(err)
	}
	e.soon()
	e.want(cut, InStep, byDownload, 0)
}

// Without anything to compare with, nothing is kept: a later play finds it.
// One that wasn't sure is asked again only when there is something new.
func TestLaterReference(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	cut := e.beside("The Long Harbour (2031).de.vtt", subchecktest.Cut(film))
	e.soon()
	if row, ok := e.row(track); ok || e.src.Reads() != 0 {
		t.Fatalf("before the film was read: %+v, %d reads", row, e.src.Reads())
	}
	e.read()
	e.soon()
	e.want(track, Corrected, byText, 1)
	e.want(cut, NotSure, "", 0)
	if c, _ := e.row(cut); c.Tried != "s2" {
		t.Errorf("tried %q", c.Tried)
	}

	// A download made for this file has the cut's own timing: it fits.
	e.download("77", 1, subchecktest.Cut(film))
	e.soon()
	e.want(cut, InStep, byDownload, 0)
}

// Subtitles are checked with what there is while the film is being read,
// and with the rest when that ends.
func TestSoonWhileTheFilmIsRead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	release := e.src.Hold(t)
	refs := e.references(e.file, nil)
	checked := e.Soon(e.file, track.Key, e.subs.Prepare(e.file.ID, e.file.Path, refs.text))
	wait10(t, checked)
	if _, ok := e.row(track); ok {
		t.Fatal("an answer before the film was read")
	}
	release()
	e.runs.Wait()
	e.want(track, Corrected, byText, 1)
}

// A replaced video or subtitle is a new one: what was found of the old one
// is neither served nor kept as the answer.
func TestReplacedFiles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	e.read()
	e.soon()
	e.want(track, Corrected, byText, 1)
	first := e.current(track)

	if err := os.WriteFile(track.File.Path, []byte(subchecktest.VTT(subchecktest.Off(film, 1, -5_000))), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(track.File.Path, later, later); err != nil {
		t.Fatal(err)
	}
	if v := e.current(track); v.Number != 0 {
		t.Errorf("the new subtitle got the old one's correction: %+v", v)
	}
	if v, ok := e.Numbered(t.Context(), e.file.ID, track, first.Number); ok {
		t.Errorf("version 1 of the old subtitle was found for the new one: %+v", v)
	}
	e.soon()
	e.want(track, Corrected, byText, 2)
	if v := e.current(track); !near(v, 1, -5_000) {
		t.Errorf("the new subtitle: %+v", v)
	}

	e.file.Size++ // the scanner saw another video
	if v := e.current(track); v.Number != 0 {
		t.Errorf("the new video got the old one's correction: %+v", v)
	}
	e.soon()
	// The same correction of the same subtitle keeps its number, and the
	// timings people saved on it.
	e.want(track, Corrected, byText, 2)
}

func TestAdminChoices(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	if err := e.Choose(ctx, e.file, track, false); !errors.Is(err, ErrNoCorrection) {
		t.Errorf("choosing a correction there isn't: %v", err)
	}
	// An admin timed it for everyone by hand: that is left alone, unless
	// they ask.
	if err := e.q.InsertSubtitleTiming(ctx, db.InsertSubtitleTimingParams{FileID: e.file.ID, TrackKey: track.Key, TimingMs: 2_900, FileSize: e.file.Size}); err != nil {
		t.Fatal(err)
	}
	e.read()
	e.soon()
	if row, ok := e.row(track); ok {
		t.Fatalf("checked one timed by hand for everyone: %+v", row)
	}
	check := func(want Answer) {
		t.Helper()
		if got, err := e.Check(ctx, e.file, track); err != nil || got.Answer != want || got.Reading {
			t.Fatalf("check: %+v, %v, want %s", got, err, want)
		}
	}
	check(Corrected)
	e.want(track, Corrected, byText, 1)

	if err := e.Choose(ctx, e.file, track, true); err != nil {
		t.Fatal(err)
	}
	if v := e.current(track); v.Number != 0 {
		t.Errorf("the original was chosen, and version %d is served", v.Number)
	}
	if v, ok := e.Numbered(ctx, e.file.ID, track, 1); !ok || !near(v, 1, 3_000) {
		t.Errorf("a play that had version 1 lost it: %+v", v)
	}
	if err := e.q.DeleteSharedSubtitleTiming(ctx, db.DeleteSharedSubtitleTimingParams{FileID: e.file.ID, TrackKey: track.Key}); err != nil {
		t.Fatal(err)
	}
	e.soon()
	if v := e.current(track); v.Number != 0 {
		t.Error("a play took back an admin's choice of the original")
	}
	if err := e.Choose(ctx, e.file, track, false); err != nil {
		t.Fatal(err)
	}
	e.want(track, Corrected, byText, 1)

	if err := e.Choose(ctx, e.file, track, true); err != nil {
		t.Fatal(err)
	}
	check(Corrected) // asking again takes the choice back
	e.want(track, Corrected, byText, 1)
}

// An admin can choose a subtitle as it came before anything was found of it,
// and a check that comes later leaves it at that, until they ask for one.
func TestOriginalChosenFirst(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	if err := e.Choose(ctx, e.file, track, true); err != nil {
		t.Fatal(err)
	}
	if err := e.Choose(ctx, e.file, track, false); !errors.Is(err, ErrNoCorrection) {
		t.Errorf("choosing a correction there isn't: %v", err)
	}
	e.read()
	e.soon()
	if row, ok := e.row(track); !ok || row.UseOriginal != 1 || row.Answer == string(Corrected) || e.current(track).Number != 0 {
		t.Fatalf("a play took back the choice: %+v", row)
	}
	// Another subtitle in its place is another matter.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(track.File.Path, later, later); err != nil {
		t.Fatal(err)
	}
	e.soon()
	e.want(track, Corrected, byText, 1)
	if err := os.Chtimes(track.File.Path, later.Add(time.Hour), later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Chosen for the new one, whose old row says nothing of it.
	if err := e.Choose(ctx, e.file, track, true); err != nil {
		t.Fatal(err)
	}
	e.soon()
	if v := e.current(track); v.Number != 0 {
		t.Errorf("version %d is served of a subtitle whose original was chosen", v.Number)
	}
	if got, err := e.Check(ctx, e.file, track); err != nil || got.Answer != Corrected {
		t.Fatalf("asked: %+v, %v", got, err)
	}
	e.want(track, Corrected, byText, 2)
}

// So does one chosen while a check of it runs: the check's answer is kept,
// and so is the choice.
func TestOriginalChosenDuringACheck(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	track := e.download("77", 0, subchecktest.Off(film, 1, 3_000))
	e.read()
	release := e.src.HoldOutside(t)
	type result struct {
		Result
		err error
	}
	checked := make(chan result, 1)
	go func() {
		r, err := e.Check(ctx, e.file, track)
		checked <- result{r, err}
	}()
	wait10(t, e.src.ReadingOutside(t)) // the check has its turn, and reads the subtitle
	if err := e.Choose(ctx, e.file, track, true); err != nil {
		t.Fatal(err)
	}
	release()
	if r := <-checked; r.err != nil || r.Answer != Corrected {
		t.Fatalf("the check: %+v", r)
	}
	if row, _ := e.row(track); row.UseOriginal != 1 || row.Base != 1 {
		t.Errorf("after the check: %+v", row)
	}
	if v := e.current(track); v.Number != 0 {
		t.Errorf("version %d is served though the original was chosen", v.Number)
	}
	// The correction it found can be chosen, and asking again undoes the
	// choice of the original.
	if err := e.Choose(ctx, e.file, track, false); err != nil {
		t.Fatal(err)
	}
	e.want(track, Corrected, byText, 1)
	if err := e.Choose(ctx, e.file, track, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Check(ctx, e.file, track); err != nil {
		t.Fatal(err)
	}
	e.want(track, Corrected, byText, 1)
}

// An admin who asks before the film was read waits for its own subtitles,
// and is told when that takes too long; the check follows by itself.
func TestCheckReadsTheFilm(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	release := e.src.Hold(t)
	e.askWait = 50 * time.Millisecond
	if got, err := e.Check(t.Context(), e.file, track); err != nil || got.Answer != NoReference || !got.Reading {
		t.Fatalf("while the film is read: %+v, %v", got, err)
	}
	release()
	e.runs.Wait()
	e.want(track, Corrected, byText, 1)

	other := newEnv(t)
	track = other.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	if got, err := other.Check(t.Context(), other.file, track); err != nil || got.Answer != Corrected {
		t.Fatalf("a film read in time: %+v, %v", got, err)
	}
	// Nothing to read and nothing to compare with.
	none := newEnv(t, probe.SubtitleStream{Index: 6, Codec: "dvd_subtitle", Image: true})
	track = none.beside("The Long Harbour (2031).es.vtt", film)
	if got, err := none.Check(t.Context(), none.file, track); err != nil || got.Answer != NoReference || got.Reading {
		t.Fatalf("a film with nothing to compare with: %+v, %v", got, err)
	}
}

// A check waits for the read of the film that a play started, whichever format
// the play's app takes the track in: the film isn't read twice.
func TestWaitsForTheReadUnderWay(t *testing.T) {
	t.Parallel()
	e := newEnv(t, probe.SubtitleStream{Index: 2, Codec: "ass", Language: "jpn"})
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	release := e.src.Hold(t)
	played := e.subs.Prepare(e.file.ID, e.file.Path, []playback.Track{{Index: 2, Format: "ass"}})
	e.askWait = 50 * time.Millisecond
	if got, err := e.Check(t.Context(), e.file, track); err != nil || !got.Reading {
		t.Fatalf("while the film is read: %+v, %v", got, err)
	}
	release()
	wait10(t, played)
	e.runs.Wait()
	e.want(track, Corrected, byText, 1)
	if n := e.src.Reads(); n != 1 {
		t.Errorf("the film was read %d times, want once", n)
	}
}

// Off means nothing is checked or served corrected. What was found is kept,
// and so is the version of a play under way.
func TestTurnedOff(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	track := e.beside("The Long Harbour (2031).es.vtt", subchecktest.Off(film, 1, 3_000))
	other := e.beside("The Long Harbour (2031).fr.vtt", film)
	e.read()
	if _, err := e.Check(t.Context(), e.file, track); err != nil {
		t.Fatal(err)
	}
	e.turn("0")
	e.soon()
	if _, ok := e.row(other); ok {
		t.Error("checked a subtitle while off")
	}
	if v := e.current(track); v.Number != 0 {
		t.Errorf("version %d is served while off", v.Number)
	}
	if tracks := e.PictureTracks(t.Context(), &probe.MediaInfo{Subtitles: []probe.SubtitleStream{{Index: 4, Codec: "hdmv_pgs_subtitle", Image: true}}}); tracks != nil {
		t.Errorf("reads %v while off", tracks)
	}
	if v, ok := e.Numbered(t.Context(), e.file.ID, track, 1); !ok || v.Number != 1 {
		t.Errorf("the play under way lost its version: %+v", v)
	}
	e.turn("1")
	e.want(track, Corrected, byText, 1)

	var none *Service // a server without the feature
	if none.On(t.Context()) || none.Current(t.Context(), 1, 1, []Track{track}) != nil {
		t.Error("no service, but a version")
	}
	if _, ok := none.Numbered(t.Context(), 1, track, 0); !ok {
		t.Error("the subtitle as it came is always there")
	}
	wait10(t, none.Soon(e.file, "", nil))
	none.Close()
}

// One check runs at a time, and Close ends what waits for its turn or for
// the film to be read.
func TestCloseEndsWaiting(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	track := e.beside("The Long Harbour (2031).es.vtt", film)
	e.one <- struct{}{} // another check is running
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := e.Check(ctx, e.file, track); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a second check at once: %v", err)
	}
	e.Soon(e.file, "", nil)
	e.Soon(e.file, "", make(chan struct{}))
	closed := make(chan struct{})
	go func() { defer close(closed); e.Close() }()
	wait10(t, closed)
	wait10(t, e.Soon(e.file, "", nil)) // and nothing starts after it
}
