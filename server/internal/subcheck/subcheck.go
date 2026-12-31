// Package subcheck puts right the timing of subtitles from outside a video:
// the files beside it, and the downloads that weren't made for that very
// file. One made for another frame rate drifts away from the film, and one
// made for another release can start seconds late.
//
// It compares such a subtitle with something known to fit the file
// (references.go), keeps what it found, and says which version of each track
// a play gets. Package subsync does the comparing, and playback.Retime the
// moving of cues. A subtitle it isn't sure of is served as it came.
//
// Nothing here runs on a schedule or goes through a library: a file's
// subtitles are looked at when it is played, once, or when an admin asks.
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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/subsync"
)

// method is the version of how a subtitle is checked. It goes up when a
// change to that can change an answer, and every track is then checked again
// at its next play.
const method = 2

const (
	// askWait is how long an admin's request waits for the file's own
	// subtitles to be read. A large file takes minutes: past this the check
	// follows in the background.
	askWait = 20 * time.Second
	// maxWaiting bounds the files waiting to be looked at, each a goroutine
	// that mostly sleeps until a read of the file ends.
	maxWaiting = 32
	// sameShift is how far apart two checks of one subtitle may put it and
	// still be the same correction, ms: less than anyone sees, and a new
	// number would leave the timings people saved on the old one behind.
	sameShift = 100
)

// Answer is what a check found, as it is stored.
type Answer string

const (
	InStep    Answer = "in_step"
	Corrected Answer = "corrected"
	NotSure   Answer = "not_sure"
	NotThis   Answer = "not_this"
	// NoReference is never stored: something to compare with may come later.
	NoReference Answer = "no_reference"
)

// ErrNoCorrection refuses choosing the corrected timing of a track that has
// none.
var ErrNoCorrection = errors.New("subcheck: the track has no corrected timing")

// File is a media file as a check needs it.
type File struct {
	ID, Size   int64
	Path       string
	DurationMs int64
	Subtitles  []probe.SubtitleStream
	Beside     []playback.Sidecar
}

// NewFile is row's file, with the subtitle files beside it.
func NewFile(row db.MediaFile, info *probe.MediaInfo, beside []playback.Sidecar) File {
	f := File{ID: row.ID, Size: row.Size, Path: row.Path, Beside: beside}
	if info != nil {
		f.DurationMs, f.Subtitles = info.DurationMs, info.Subtitles
	}
	return f
}

// Track is a subtitle from outside the video. Key names it for a file as the
// timings people save do.
type Track struct {
	Key  string
	File playback.Sidecar
}

// BesideKey keys a subtitle file beside the video by its name: its x<n> id
// counts the files beside the video, which another file moves.
func BesideKey(s playback.Sidecar) string { return "x:" + filepath.Base(s.Path) }

// Download is a downloaded subtitle as a track.
func Download(r db.DownloadedSubtitle) Track {
	return Track{Key: "d" + strconv.FormatInt(r.ID, 10), File: playback.Sidecar{Path: r.Path, Codec: "subrip", Language: r.Language, Forced: r.Forced == 1}}
}

// Version is one version of a track: number 0 is the subtitle as it came,
// and each correction the server made of it has the next number.
type Version struct {
	Number int64
	Fix    playback.Retime
}

// Service checks subtitles and says which version of each is served. A nil
// one does neither: every track is as it came.
type Service struct {
	q        *db.Queries
	settings *settings.Store
	subs     *playback.Subtitles
	log      *slog.Logger
	askWait  time.Duration

	// one lets a single check run at a time: each is a second or two of one
	// processor core on a small server, while a film is starting.
	one chan struct{}

	mu      sync.Mutex
	waiting int

	// ctx is the background work's, which Close ends and waits for.
	ctx    context.Context
	cancel context.CancelFunc
	runs   sync.WaitGroup
}

func New(q *db.Queries, store *settings.Store, subs *playback.Subtitles, log *slog.Logger) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{q: q, settings: store, subs: subs, log: log, askWait: askWait, one: make(chan struct{}, 1), ctx: ctx, cancel: cancel}
}

// Close stops the background work and waits for it. Close it before what it
// uses: the subtitle cache and the database.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.runs.Wait()
}

// On reports whether an admin has the server fix subtitles' timing.
func (s *Service) On(ctx context.Context) bool {
	if s == nil {
		return false
	}
	v, err := s.settings.Get(ctx, settings.KeySubtitleFixTiming, "")
	return err == nil && v == "1"
}

// Current is the version a play starting now gets of each of the file's
// tracks that has a corrected one; the others are served as they came. It
// touches a subtitle's file only when there is a correction to check it for.
func (s *Service) Current(ctx context.Context, fileID, fileSize int64, tracks []Track) map[string]Version {
	if len(tracks) == 0 || !s.On(ctx) {
		return nil
	}
	rows, err := s.q.ListSubtitleCorrections(ctx, db.ListSubtitleCorrectionsParams{FileID: fileID, FileSize: fileSize})
	if err != nil {
		s.log.WarnContext(ctx, "could not read the corrected subtitles", "file", fileID, "err", err)
		return nil
	}
	var out map[string]Version
	for _, r := range rows {
		i := slices.IndexFunc(tracks, func(t Track) bool { return t.Key == r.TrackKey })
		if i < 0 || !madeFor(r, tracks[i]) {
			continue
		}
		if out == nil {
			out = map[string]Version{}
		}
		out[r.TrackKey] = versionOf(r)
	}
	return out
}

// Numbered is the version of a track a play was given, so that the play
// keeps it whatever is found or chosen meanwhile, the setting turned off
// included. False says the subtitle isn't the one it was made for any more.
func (s *Service) Numbered(ctx context.Context, fileID int64, t Track, number int64) (Version, bool) {
	if number <= 0 || s == nil {
		return Version{}, number == 0
	}
	r, err := s.q.GetSubtitleCorrection(ctx, db.GetSubtitleCorrectionParams{FileID: fileID, TrackKey: t.Key, Base: number})
	if err != nil || !madeFor(r, t) {
		return Version{}, false
	}
	return versionOf(r), true
}

func versionOf(r db.SubtitleCorrection) Version {
	return Version{Number: r.Base, Fix: playback.Retime{Speed: r.Speed, ShiftMs: r.ShiftMs}}
}

// madeFor reports whether a correction was made for the subtitle as it is.
func madeFor(r db.SubtitleCorrection, t Track) bool {
	size, mtime, err := stamp(t.File.Path)
	return err == nil && size == r.SubtitleSize && mtime == r.SubtitleMtime
}

// stamp tells one version of a subtitle's file from another.
func stamp(path string) (size, mtime int64, err error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, 0, err
	}
	return st.Size(), st.ModTime().UnixNano(), nil
}

// Soon checks a file's subtitles in the background: with what there is to
// compare them with now, and again once ready closes, which is when a read
// of the file's own subtitles ends (nil when none is under way). first names
// the track to begin with, the one being watched, and may be empty. The
// channel it returns closes when everything that can be checked now has been.
func (s *Service) Soon(f File, first string, ready <-chan struct{}) <-chan struct{} {
	return s.later(f, first, false, ready)
}

// later is Soon; asked says an admin asked for the track first, whose check
// is then made whatever was found before.
func (s *Service) later(f File, first string, asked bool, ready <-chan struct{}) <-chan struct{} {
	checked := make(chan struct{})
	done := sync.OnceFunc(func() { close(checked) })
	if s == nil {
		done()
		return checked
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || s.waiting >= maxWaiting {
		done()
		return checked
	}
	s.waiting++
	s.runs.Go(func() {
		defer done()
		defer func() {
			s.mu.Lock()
			s.waiting--
			s.mu.Unlock()
		}()
		if err := s.file(s.ctx, f, first, asked, ready, done); err != nil && s.ctx.Err() == nil {
			s.log.Warn("could not check a subtitle's timing", "file", f.ID, "err", err)
		}
	})
	return checked
}

func wait(ctx context.Context, ready <-chan struct{}) error {
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func closed(ready <-chan struct{}) bool {
	select {
	case <-ready:
		return true
	default:
		return ready == nil
	}
}

// file checks each of a file's subtitles that still needs it, before and
// after ready. When some have no answer even then and the file has picture
// tracks whose times could give one, it has those read, a read of the whole
// file at low priority, and tries again. checked is called after the first.
func (s *Service) file(ctx context.Context, f File, first string, asked bool, ready <-chan struct{}, checked func()) error {
	if !closed(ready) {
		// The read can take minutes, and there may be something to compare
		// with already. What an admin asked for was just checked with that.
		if !asked {
			if _, _, err := s.pass(ctx, f, first, false); err != nil {
				return err
			}
		}
		checked()
		if err := wait(ctx, ready); err != nil {
			return err
		}
	}
	refs, left, err := s.pass(ctx, f, first, asked)
	checked()
	if err != nil || !left || len(refs.pictures) == 0 || len(refs.text) > 0 {
		return err
	}
	if err := wait(ctx, s.subs.Prepare(f.ID, f.Path, refs.pictures)); err != nil {
		return err
	}
	_, _, err = s.pass(ctx, f, first, asked)
	return err
}

// pass checks a file's subtitles against the references there are now. left
// says some of them still have no answer.
func (s *Service) pass(ctx context.Context, f File, first string, asked bool) (refs *references, left bool, err error) {
	if !s.On(ctx) { // turned off while this waited
		return &references{}, false, nil
	}
	downloads, err := s.q.ListDownloadedSubtitles(ctx, f.ID)
	if err != nil {
		return nil, false, err
	}
	refs = s.references(f, downloads)
	tracks := checkable(f, downloads)
	slices.SortStableFunc(tracks, func(a, b Track) int { return b2i(b.Key == first) - b2i(a.Key == first) })
	var errs []error
	for _, t := range tracks {
		answer, err := s.check(ctx, f, t, refs, asked && t.Key == first)
		if ctx.Err() != nil {
			return refs, false, ctx.Err()
		}
		if err != nil {
			errs = append(errs, err) // the others can still be checked
		}
		left = left || answer == NotSure || answer == NoReference
	}
	return refs, left, errors.Join(errs...)
}

// checkable are a file's subtitles whose timing can be off: the files beside
// it, and the downloads that aren't an exact match.
func checkable(f File, downloads []db.DownloadedSubtitle) []Track {
	var out []Track
	for _, b := range f.Beside {
		out = append(out, Track{Key: BesideKey(b), File: b})
	}
	for _, d := range downloads {
		if d.HashMatch == 0 {
			out = append(out, Download(d))
		}
	}
	return out
}

// Result is what an admin's check of a track found. Reading says the file's
// own subtitles are still being read, and the check follows by itself.
type Result struct {
	Answer  Answer
	Reading bool
}

// Check checks one track now, whatever was found before, reading the file's
// own subtitles if they haven't been, and waits for the answer, up to
// askWait for the read. It takes back an admin's choice of the original.
func (s *Service) Check(ctx context.Context, f File, t Track) (Result, error) {
	if err := s.q.SetSubtitleOriginal(ctx, db.SetSubtitleOriginalParams{FileID: f.ID, TrackKey: t.Key}); err != nil {
		return Result{}, err
	}
	downloads, err := s.q.ListDownloadedSubtitles(ctx, f.ID)
	if err != nil {
		return Result{}, err
	}
	refs := s.references(f, downloads)
	answer, err := s.check(ctx, f, t, refs, true)
	unread := slices.Concat(refs.text, refs.pictures)
	if err != nil || (answer != NotSure && answer != NoReference) || len(unread) == 0 {
		return Result{Answer: answer}, err
	}
	reading, cancel := context.WithTimeout(ctx, s.askWait)
	defer cancel()
	err = s.subs.Read(reading, f.ID, f.Path, unread)
	switch {
	case ctx.Err() != nil:
		return Result{}, ctx.Err()
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, playback.ErrSubtitleBusy):
		s.later(f, t.Key, true, s.subs.Prepare(f.ID, f.Path, unread))
		return Result{Answer: answer, Reading: answer == NoReference}, nil
	case err != nil:
		s.log.WarnContext(ctx, "could not read a file's subtitles to check another's timing", "file", f.ID, "err", err)
	}
	// Even after a failure: some of them may have been read.
	answer, err = s.check(ctx, f, t, s.references(f, downloads), true)
	return Result{Answer: answer}, err
}

// Referenced reports whether there is something to compare a subtitle of the
// file with. It waits, as long as ctx allows, for the read of the file's own
// text tracks that a play of it starts. Picture tracks count only once their
// times are known: nothing has them read for a file without a subtitle to
// check.
func (s *Service) Referenced(ctx context.Context, f File) bool {
	if !s.On(ctx) {
		return false
	}
	for range 2 {
		downloads, err := s.q.ListDownloadedSubtitles(ctx, f.ID)
		if err != nil {
			return false
		}
		refs := s.references(f, downloads)
		if len(refs.ids(false)) > 0 {
			return true
		}
		if len(refs.text) == 0 || wait(ctx, s.subs.Prepare(f.ID, f.Path, refs.text)) != nil {
			return false
		}
	}
	return false
}

// Fits checks a track now, against what there is to compare it with, and
// reports whether it is in step with the file, as it came or corrected.
func (s *Service) Fits(ctx context.Context, f File, t Track) (bool, error) {
	downloads, err := s.q.ListDownloadedSubtitles(ctx, f.ID)
	if err != nil {
		return false, err
	}
	answer, err := s.check(ctx, f, t, s.references(f, downloads), false)
	return answer == InStep || answer == Corrected, err
}

// Unproven are the keys of a file's downloads that the server took on a guess
// (package subtitles) and can't say fit it. No play starts with one of them by
// itself. One that had to be corrected fits only while corrections are served.
func (s *Service) Unproven(ctx context.Context, fileID, fileSize int64) map[string]bool {
	if s == nil {
		return nil
	}
	rows, err := s.q.ListGuessedSubtitles(ctx, db.ListGuessedSubtitlesParams{FileID: fileID, FileSize: fileSize})
	if err != nil {
		s.log.WarnContext(ctx, "could not read which subtitles were guesses", "file", fileID, "err", err)
		return nil
	}
	out := map[string]bool{}
	for _, r := range rows {
		if a := Answer(r.Answer); a != InStep && (a != Corrected || !s.On(ctx)) {
			out[Download(db.DownloadedSubtitle{ID: r.ID}).Key] = true
		}
	}
	return out
}

// Choose has everyone served a track as it came, or corrected again. It
// doesn't wait for a check of the track that is running, which keeps the
// choice (SaveSubtitleCheck). The original of a track that was never checked
// can be chosen too: a row of no method holds that, until there is an answer.
func (s *Service) Choose(ctx context.Context, f File, t Track, original bool) error {
	size, mtime, err := stamp(t.File.Path)
	if err != nil {
		return fmt.Errorf("choose a subtitle's timing: %w", err)
	}
	return s.q.Transaction(ctx, func(q *db.Queries) error {
		row, err := q.GetSubtitleCheck(ctx, db.GetSubtitleCheckParams{FileID: f.ID, TrackKey: t.Key})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if known := err == nil && sameFiles(row, f, size, mtime); !known && original {
			if err := q.SaveSubtitleCheck(ctx, db.SaveSubtitleCheckParams{FileID: f.ID, TrackKey: t.Key, FileSize: f.Size,
				SubtitleSize: size, SubtitleMtime: mtime, Answer: string(NotSure)}); err != nil {
				return err
			}
		} else if !original && (!known || row.Base == 0) {
			return ErrNoCorrection
		}
		return q.SetSubtitleOriginal(ctx, db.SetSubtitleOriginalParams{UseOriginal: int64(b2i(original)), FileID: f.ID, TrackKey: t.Key})
	})
}

// sameFiles reports whether a check was made of the video and the subtitle
// as they are.
func sameFiles(c db.SubtitleCheck, f File, size, mtime int64) bool {
	return c.FileSize == f.Size && c.SubtitleSize == size && c.SubtitleMtime == mtime
}

// check checks one track, unless there is nothing new to find: it was
// checked as it is now, or an admin chose its own timing or set one for
// everyone by hand. asked checks it all the same. It returns "" for a track
// left alone for an admin's sake.
func (s *Service) check(ctx context.Context, f File, t Track, refs *references, asked bool) (Answer, error) {
	select {
	case s.one <- struct{}{}:
		defer func() { <-s.one }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	size, mtime, err := stamp(t.File.Path)
	if err != nil {
		return "", fmt.Errorf("check subtitle: %w", err)
	}
	// Read here, with the turn taken: another request may have just checked it.
	was, err := s.q.GetSubtitleCheck(ctx, db.GetSubtitleCheckParams{FileID: f.ID, TrackKey: t.Key})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if known := err == nil && sameFiles(was, f, size, mtime); known && !asked {
		if was.UseOriginal == 1 {
			return "", nil
		}
		if a := Answer(was.Answer); was.Method == method && (a != NotSure || !refs.newer(was.Tried)) {
			return a, nil
		}
	}
	if !asked {
		timed, err := s.q.HasSharedSubtitleTiming(ctx, db.HasSharedSubtitleTimingParams{FileID: f.ID, TrackKey: t.Key, FileSize: f.Size})
		if err != nil || timed {
			return "", err
		}
	}
	if len(refs.ids(false)) == 0 {
		return NoReference, nil
	}
	starts, err := s.starts(ctx, t.File)
	if err != nil {
		return "", fmt.Errorf("check subtitle: %w", err)
	}
	starts = subsync.Firsts(starts)
	found := NoReference
	var fix playback.Retime
	var by string
	for ref := range refs.each(ctx, len(starts)) {
		var answer Answer
		answer, fix = judge(subsync.Check(ctx, starts, ref.starts, ref.whole(f.DurationMs), subsync.Lines))
		if answer == InStep || answer == Corrected {
			found, by = answer, ref.kind
			break
		}
		// That it belongs to another film is the answer only when all agree:
		// a track of the film's signs takes any subtitle for another film's.
		switch {
		case answer == NotSure || apart(len(ref.starts), len(starts)) > maxUnlike:
			found, by = NotSure, ""
		case found == NoReference:
			found, by = NotThis, ref.kind
		}
	}
	if err := ctx.Err(); err != nil || found == NoReference {
		return found, err // a reference that could not be read is none
	}
	row := db.SaveSubtitleCheckParams{FileID: f.ID, TrackKey: t.Key, FileSize: f.Size, SubtitleSize: size, SubtitleMtime: mtime,
		Method: method, Answer: string(found), Reference: by}
	if found == NotSure {
		row.Tried = strings.Join(refs.ids(true), ",")
	}
	if err := s.save(ctx, row, fix); err != nil {
		return "", err
	}
	s.log.InfoContext(ctx, "subtitle timing checked", "file", f.ID, "answer", string(found), "reference", by, "speed", fix.Speed, "shift_ms", fix.ShiftMs)
	return found, nil
}

// judge is a comparison's answer, and the correction when there is one.
//
// The only correction made is one speed and one shift for the whole
// subtitle. One that changes part way, for a subtitle made for another cut
// of the film, was measured to leave some lines further out than they were,
// and the lines of a scene the file doesn't have can't be placed at all. So
// either counts as not sure, and the subtitle is served as it came.
func judge(r subsync.Result) (Answer, playback.Retime) {
	switch r.Answer {
	case subsync.InStep:
		return InStep, playback.Retime{}
	case subsync.NotThis:
		return NotThis, playback.Retime{}
	case subsync.Corrected:
		if len(r.Stretches) == 1 && len(r.Dropped) == 0 {
			return Corrected, playback.Retime{Speed: r.Speed, ShiftMs: int64(math.Round(r.Stretches[0].Shift))}
		}
	}
	return NotSure, playback.Retime{}
}

// save keeps a check's answer and numbers its correction: the next number
// for the track, or the last one again for the same correction of the same
// subtitle.
func (s *Service) save(ctx context.Context, row db.SaveSubtitleCheckParams, fix playback.Retime) error {
	return s.q.Transaction(ctx, func(q *db.Queries) error {
		if row.Answer == string(Corrected) {
			last, err := q.LastSubtitleCorrection(ctx, db.LastSubtitleCorrectionParams{FileID: row.FileID, TrackKey: row.TrackKey})
			if err != nil {
				return err
			}
			if row.Base = last; last > 0 {
				c, err := q.GetSubtitleCorrection(ctx, db.GetSubtitleCorrectionParams{FileID: row.FileID, TrackKey: row.TrackKey, Base: last})
				if err != nil {
					return err
				}
				if c.SubtitleSize == row.SubtitleSize && c.SubtitleMtime == row.SubtitleMtime && c.Speed == fix.Speed && max(c.ShiftMs-fix.ShiftMs, fix.ShiftMs-c.ShiftMs) <= sameShift {
					return q.SaveSubtitleCheck(ctx, row)
				}
			}
			row.Base++
			if err := q.InsertSubtitleCorrection(ctx, db.InsertSubtitleCorrectionParams{FileID: row.FileID, TrackKey: row.TrackKey, Base: row.Base,
				Speed: fix.Speed, ShiftMs: fix.ShiftMs, SubtitleSize: row.SubtitleSize, SubtitleMtime: row.SubtitleMtime}); err != nil {
				return err
			}
		}
		return q.SaveSubtitleCheck(ctx, row)
	})
}

// starts are the times a subtitle's lines start at, as it came.
func (s *Service) starts(ctx context.Context, file playback.Sidecar) ([]int64, error) {
	format := "webvtt"
	if file.Codec == "ass" {
		format = "ass"
	}
	data, err := s.subs.Outside(ctx, file, format, playback.Retime{})
	if err != nil {
		return nil, err
	}
	return playback.CueStarts(data, format), nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
