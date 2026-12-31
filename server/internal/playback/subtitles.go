package playback

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"watchmymedia/server/internal/ffexec"
)

// Subtitles converts subtitle tracks for clients and caches the results.
//
// Pulling one track out of a video reads the whole file (its packets are
// spread through it), which takes minutes for a large file on a slow disk.
// So conversions run in the background, one ffmpeg per file for all the
// tracks wanted, and requests wait for them without owning them: a client
// that gives up does not stop the work, and the next request finds it done.
// Those whole-file reads run at low priority, as trickplay's do, so they wait
// for playback's reads of the same disk rather than starving them. A read
// someone waits for (get) runs Awaited, and a read is stopped only when it
// stops moving (subtitleStall), never for being slow: on a busy Mac the
// background policy made a 1 GB episode take over 90 s, the old limit, and
// each new request started the read again from the beginning (2026-12-02).
// HLS segments don't wait for any of it: EmbeddedWindow cuts them from the
// stretch of the file they cover.
type Subtitles struct {
	ffmpeg string
	dir    string
	// PrepareDelay holds back Prepare's extraction so it does not compete
	// with the start of playback for the disk.
	PrepareDelay time.Duration
	// stall is how long a whole-file read may go without reading another
	// packet before it is stopped; 0 is subtitleStall.
	stall time.Duration
	// version runs upToDate's look at the cache once.
	version sync.Once

	mu     sync.Mutex
	jobs   map[string]*extraction // by cache key, while running or waiting to run
	active int                    // includes delayed jobs: neither workers nor their queue can grow without bound

	// ctx is the extractions' parent, which Close ends.
	ctx    context.Context
	cancel context.CancelFunc
	runs   sync.WaitGroup
}

const maxSubtitleJobs = 2
const maxSubtitleBytes = 64 << 20

// subtitleStall stops a whole-file read that has read nothing for this long.
// subtitleCeiling bounds one however it goes, so a starved read can't hold
// one of the maxSubtitleJobs slots for good.
const (
	subtitleStall   = time.Minute
	subtitleCeiling = time.Hour
)

// The window cuts (EmbeddedWindow). A cut seeks subtitleWindowLead before
// the window, for a cue already showing where it starts: Matroska seeks to a
// video keyframe, and a cue that began before that is not read. It reads on
// until the video is subtitleWindowPast beyond the window, since a cue's
// packet sits only near its time in the file, then gives the subtitle output
// subtitleWindowSettle to write what it was handed. subtitleWindowLimit
// bounds the cut; past it, the segment waits for the whole track instead.
const (
	subtitleWindowLead   = 15 * time.Second
	subtitleWindowPast   = 5 * time.Second
	subtitleWindowSettle = 150 * time.Millisecond
	subtitleWindowLimit  = 10 * time.Second
)

var ErrSubtitleBusy = errors.New("too many subtitle conversions; try again shortly")

// ErrNoSubtitleWindow is SubtitleWindow's answer for a track it does not cut
// from the file: a sidecar or a downloaded subtitle, which are small files.
var ErrNoSubtitleWindow = errors.New("subtitle track is not cut from the video")

func NewSubtitles(ffmpeg, dir string) *Subtitles {
	ctx, cancel := context.WithCancel(context.Background())
	return &Subtitles{ffmpeg: ffmpeg, dir: dir, PrepareDelay: 10 * time.Second, jobs: map[string]*extraction{}, ctx: ctx, cancel: cancel}
}

// Close stops the extractions and waits for them to end.
func (s *Subtitles) Close() {
	s.cancel()
	s.runs.Wait()
}

// extraction is one ffmpeg run writing one or more cached tracks.
type extraction struct {
	done  chan struct{}
	start chan struct{} // closed to run at once rather than after the delay
	once  sync.Once
	err   error
	// awaited is set when someone waits for the run before it starts: it
	// then runs Awaited (ffexec.Cmd.Awaited). A run already going keeps the
	// policy it started with.
	awaited atomic.Bool
}

func (e *extraction) kick() { e.once.Do(func() { close(e.start) }) }

type output struct {
	key, mapping, format string
}

// opts are more of an output's options: a Matroska output (BurnIn) is the
// stream as it is, with the file's fonts.
func (o output) opts() []string {
	if o.format == "matroska" {
		return []string{"-map", "0:t?", "-c", "copy"}
	}
	return nil
}

// muxer is the format ffmpeg writes the output in. A WebVTT track is
// written as SubRip, which keeps where each cue is drawn, and made WebVTT
// here (cuesFromSRT).
func (o output) muxer() string {
	if o.format == "webvtt" {
		return "srt"
	}
	return o.format
}

// Track is an embedded text track and the format a client will ask for.
type Track struct {
	Index  int
	Format string // webvtt or ass
}

func embeddedKey(fileID int64, index int, format string) string {
	return fmt.Sprintf("%d-s%d.%s", fileID, index, ext(format))
}

// Embedded extracts stream index from the video as WebVTT or ASS.
func (s *Subtitles) Embedded(ctx context.Context, fileID int64, videoPath string, streamIndex int, format string) ([]byte, error) {
	key := embeddedKey(fileID, streamIndex, format)
	return s.get(ctx, key, videoPath, "", []output{{key, fmt.Sprintf("0:%d", streamIndex), format}}, true)
}

// BurnIn extracts stream index from the video for another machine to burn
// in: the stream as it is, with the file's fonts, in a Matroska file of
// its own, which ffmpeg's subtitles filter draws as it draws the stream in
// the video (as the file's first subtitle stream). That machine reads this
// rather than the whole video a second time. It returns the file's path,
// which stays while the video is unchanged.
func (s *Subtitles) BurnIn(ctx context.Context, fileID int64, videoPath string, streamIndex int) (string, error) {
	key := embeddedKey(fileID, streamIndex, "matroska")
	if err := s.ready(ctx, key, videoPath, "", []output{{key, fmt.Sprintf("0:%d", streamIndex), "matroska"}}, true); err != nil {
		return "", err
	}
	return filepath.Join(s.dir, key), nil
}

// EmbeddedWindow returns an embedded track's cues that overlap [from, to),
// µs of file time, as WebVTT in file time, without waiting for the whole
// track. When the track is cached it returns that instead, with whole set.
// Otherwise it hurries the background read of the whole track along (for
// later requests, without waiting for it) and cuts the window from the
// file: ffmpeg seeks to just before from and is stopped once its read has
// passed to. That reads a few megabytes, so it runs at normal priority.
func (s *Subtitles) EmbeddedWindow(ctx context.Context, fileID int64, videoPath string, streamIndex int, from, to int64) (data []byte, whole bool, err error) {
	key := embeddedKey(fileID, streamIndex, "webvtt")
	if b, ok := s.fresh(key, videoPath); ok {
		return b, true, nil
	}
	s.start(videoPath, "", []output{{key, fmt.Sprintf("0:%d", streamIndex), "webvtt"}}, 0, true, false).kick()
	b, err := s.cut(ctx, videoPath, streamIndex, from, to)
	return b, false, err
}

// cut runs one window cut (EmbeddedWindow). The cues go to a file, flushed
// one by one, and the copied video and audio to framecrc on stdout, whose
// lines say how far the read has got: an output time limit alone stops a
// subtitle output only at its next cue, which after a quiet stretch can be
// minutes of video later, and ffmpeg's -progress follows the subtitle
// output's time, which stands still in that stretch.
//
// The cut keeps file time (-copyts, less the file's start time as the whole
// track has it, -start_at_zero), so its limit is -to, not -t. Without it the
// output's time starts at the first cue it writes, not at -ss: a cue that
// began between the keyframe ffmpeg seeks to and -ss moved every cue after
// it, 1.5 s on a real episode (2026-12-02).
func (s *Subtitles) cut(ctx context.Context, videoPath string, streamIndex int, from, to int64) ([]byte, error) {
	seek := max(from-subtitleWindowLead.Microseconds(), 0)
	limit := to + subtitleWindowPast.Microseconds()
	ctx, cancel := context.WithTimeout(ctx, subtitleWindowLimit)
	defer cancel()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(s.dir, ".window-*.srt")
	if err != nil {
		return nil, err
	}
	tmp := f.Name()
	_ = f.Close()
	defer func() { _ = os.Remove(tmp) }()
	passed := make(chan struct{})
	var once sync.Once
	read := &frameTimes{packet: func(us int64) {
		if us >= limit {
			once.Do(func() { close(passed) })
		}
	}}
	args := ffexec.FFmpegArgs("-y", "-copyts", "-start_at_zero", "-ss", ffexec.Seconds(seek/1000), "-i", videoPath,
		"-map", fmt.Sprintf("0:%d", streamIndex), "-to", ffexec.Seconds(limit/1000), "-flush_packets", "1", "-f", "srt", tmp,
		"-map", "0:V:0?", "-map", "0:a:0?", "-c", "copy", "-f", "framecrc", "-")
	cmd := ffexec.Command(ctx, s.ffmpeg, args...)
	cmd.Stdout = read
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	stopped := false
	select {
	case err = <-exited: // the end of the file, or a failure
	case <-passed:
		settle := time.NewTimer(subtitleWindowSettle)
		select {
		case err = <-exited:
		case <-settle.C:
			stopped = true
			cancel()
			err = <-exited
		}
		settle.Stop()
	case <-ctx.Done():
		err = <-exited
	}
	switch {
	case stopped:
		// Stopped once past the window: the kill it reports is no failure.
	case ctx.Err() != nil:
		return nil, fmt.Errorf("cut subtitles: %w", ctx.Err())
	case err != nil:
		return nil, fmt.Errorf("cut subtitles: %w", err)
	}
	data, err := readSubtitle(tmp)
	if err != nil {
		return nil, err
	}
	var in []vttCue
	for _, c := range cuesFromSRT(data, placesLines(videoPath)) {
		if c.end > from && c.start < to {
			in = append(in, c)
		}
	}
	return vttFile(in), nil
}

// stallWatch notices a run that has gone quiet (watchStall).
type stallWatch struct {
	last atomic.Int64 // when it last showed signs of life, Unix ns
}

// seen notes a sign of life.
func (w *stallWatch) seen() { w.last.Store(time.Now().UnixNano()) }

// watchStall calls stalled, once, when seen has not been called for d,
// looking a few times every d, until ctx ends.
func watchStall(ctx context.Context, d time.Duration, stalled func()) *stallWatch {
	w := &stallWatch{}
	w.seen()
	go func() {
		tick := time.NewTicker(d / 4)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if time.Since(time.Unix(0, w.last.Load())) >= d {
					stalled()
					return
				}
			}
		}
	}()
	return w
}

// frameTimes reads ffmpeg's framecrc output as it comes and calls packet
// with each packet's time in µs (from the stream's own time base, which a
// "#tb" line gives).
type frameTimes struct {
	packet  func(us int64)
	partial []byte
	tb      map[string][2]int64
}

func (f *frameTimes) Write(p []byte) (int, error) {
	n := len(p)
	f.partial = append(f.partial, p...)
	for {
		i := bytes.IndexByte(f.partial, '\n')
		if i < 0 {
			break
		}
		f.line(string(f.partial[:i]))
		f.partial = f.partial[i+1:]
	}
	if len(f.partial) > 4096 {
		f.partial = f.partial[:0]
	}
	return n, nil
}

func (f *frameTimes) line(l string) {
	if rest, ok := strings.CutPrefix(l, "#tb "); ok {
		// "#tb 0: 1/1000"
		stream, base, ok := strings.Cut(rest, ":")
		num, den, ok2 := strings.Cut(strings.TrimSpace(base), "/")
		n, err1 := strconv.ParseInt(num, 10, 64)
		d, err2 := strconv.ParseInt(den, 10, 64)
		if ok && ok2 && err1 == nil && err2 == nil && n > 0 && d > 0 {
			if f.tb == nil {
				f.tb = map[string][2]int64{}
			}
			f.tb[strings.TrimSpace(stream)] = [2]int64{n, d}
		}
		return
	}
	if strings.HasPrefix(l, "#") {
		return
	}
	// "stream, dts, pts, duration, size, hash"
	fields := strings.Split(l, ",")
	if len(fields) < 3 {
		return
	}
	tb, ok := f.tb[strings.TrimSpace(fields[0])]
	if !ok {
		return
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 64)
	if err != nil {
		if ts, err = strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64); err != nil {
			return
		}
	}
	if f.packet != nil {
		f.packet(ts * 1_000_000 * tb[0] / tb[1])
	}
}

// Prepare starts extracting a video's text tracks in the background, in one
// read of the file and after PrepareDelay, so a track is usually ready by
// the time someone picks it. Tracks already cached or on their way are
// skipped.
func (s *Subtitles) Prepare(fileID int64, videoPath string, tracks []Track) {
	var outs []output
	seen := map[string]bool{}
	for _, t := range tracks {
		if len(outs) >= 64 {
			break
		}
		key := embeddedKey(fileID, t.Index, t.Format)
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, ok := s.fresh(key, videoPath); !ok {
			outs = append(outs, output{key, fmt.Sprintf("0:%d", t.Index), t.Format})
		}
	}
	if len(outs) > 0 {
		s.start(videoPath, "", outs, s.PrepareDelay, true, false)
	}
}

// Sidecar converts a subtitle file next to the video.
func (s *Subtitles) Sidecar(ctx context.Context, fileID int64, n int, sidecar Sidecar, format string) ([]byte, error) {
	return s.file(ctx, fmt.Sprintf("%d-x%d.%s", fileID, n, ext(format)), sidecar.Path, sidecar.Codec, format)
}

// Downloaded converts a subtitle downloaded from a provider (SRT).
func (s *Subtitles) Downloaded(ctx context.Context, id int64, path, format string) ([]byte, error) {
	return s.file(ctx, fmt.Sprintf("d%d.%s", id, ext(format)), path, "subrip", format)
}

// file converts a subtitle file. One already in the wanted format and in
// UTF-8 is served as it is; others that are not UTF-8 are read as
// Windows-1252, the usual code page of older subtitle files, since ffmpeg
// otherwise refuses them.
func (s *Subtitles) file(ctx context.Context, key, path, codec, format string) ([]byte, error) {
	data, err := readSubtitle(path)
	if err != nil {
		return nil, err
	}
	charset := ""
	if !utf8.Valid(data) && !bytes.HasPrefix(data, []byte{0xff, 0xfe}) && !bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		charset = "CP1252"
	}
	if charset == "" && ((format == "webvtt" && codec == "webvtt") || (format == "ass" && codec == "ass")) {
		return data, nil
	}
	return s.get(ctx, key, path, charset, []output{{key, "0:s:0", format}}, false)
}

func ext(format string) string {
	switch format {
	case "ass":
		return "ass"
	case "matroska":
		return "mks"
	}
	return "vtt"
}

// fresh returns the cached track when it is newer than its source.
func (s *Subtitles) fresh(key, source string) ([]byte, bool) {
	if !s.cached(key, source) {
		return nil, false
	}
	b, err := readSubtitle(filepath.Join(s.dir, key))
	return b, err == nil
}

// webVTTVersion names how tracks are made WebVTT. It goes up when a change
// to that changes what a track's file holds, and the tracks cached before
// are then converted again when next asked for (upToDate): 2 since a cue
// the track places at the top of the picture says so.
const webVTTVersion = "2"

// versionFile, in the cache's folder, holds the webVTTVersion its WebVTT
// tracks were made at.
const versionFile = ".webvtt-version"

// upToDate removes the WebVTT tracks a server cached that made them
// another way, once, before the cache is first read: a cached track is
// otherwise kept for as long as its source is unchanged. Tracks in other
// formats stay.
func (s *Subtitles) upToDate() {
	s.version.Do(func() {
		marker := filepath.Join(s.dir, versionFile)
		if b, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(b)) == webVTTVersion {
			return
		}
		entries, _ := os.ReadDir(s.dir)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".vtt") {
				_ = os.Remove(filepath.Join(s.dir, e.Name()))
			}
		}
		if err := os.MkdirAll(s.dir, 0o755); err == nil {
			_ = os.WriteFile(marker, []byte(webVTTVersion+"\n"), 0o600)
		}
	})
}

// cached reports whether the cached track is there and newer than its source.
func (s *Subtitles) cached(key, source string) bool {
	s.upToDate()
	st, err := os.Stat(filepath.Join(s.dir, key))
	if err != nil {
		return false
	}
	src, err := os.Stat(source)
	return err == nil && !src.ModTime().After(st.ModTime())
}

// get returns the cached track, else waits (as long as ctx allows) for the
// background run that makes it, starting one if none is on its way. low
// runs ffmpeg at low priority: for a source that is the video itself.
func (s *Subtitles) get(ctx context.Context, key, source, charset string, outs []output, low bool) ([]byte, error) {
	if b, ok := s.fresh(key, source); ok {
		return b, nil
	}
	if err := s.ready(ctx, key, source, charset, outs, low); err != nil {
		return nil, err
	}
	return readSubtitle(filepath.Join(s.dir, key))
}

// ready waits until the track key is cached, as get does.
func (s *Subtitles) ready(ctx context.Context, key, source, charset string, outs []output, low bool) error {
	if s.cached(key, source) {
		return nil
	}
	e := s.start(source, charset, outs, 0, low, true)
	e.kick()
	select {
	case <-e.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	return e.err
}

func readSubtitle(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxSubtitleBytes+1))
	if len(b) > maxSubtitleBytes {
		return nil, errors.New("subtitle track too large")
	}
	return b, err
}

// start returns the run that makes outs[0], starting one for every output
// neither cached nor already on its way. delay holds a new run back unless
// someone kicks it. The cache is looked at again here, under the lock: a
// run renames its files into the cache before it leaves s.jobs, so a run
// that finished since the caller looked is not started again. low runs
// ffmpeg at low priority; awaited says the caller will wait for the run,
// which then runs Awaited if it has not started yet.
func (s *Subtitles) start(input, charset string, outs []output, delay time.Duration, low, awaited bool) *extraction {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs == nil {
		s.jobs = map[string]*extraction{}
	}
	var todo []output
	for _, o := range outs {
		if _, ok := s.jobs[o.key]; !ok && !s.cached(o.key, input) {
			todo = append(todo, o)
		}
	}
	if len(todo) > 0 {
		if s.active >= maxSubtitleJobs {
			if existing := s.jobs[outs[0].key]; existing != nil {
				if awaited {
					existing.awaited.Store(true)
				}
				return existing
			}
			e := &extraction{done: make(chan struct{}), start: make(chan struct{}), err: ErrSubtitleBusy}
			close(e.done)
			return e
		}
		e := &extraction{done: make(chan struct{}), start: make(chan struct{})}
		e.awaited.Store(awaited)
		s.active++
		for _, o := range todo {
			s.jobs[o.key] = e
		}
		s.runs.Add(1)
		go s.run(e, input, charset, todo, delay, low)
	}
	if e := s.jobs[outs[0].key]; e != nil {
		if awaited {
			e.awaited.Store(true)
		}
		return e
	}
	// Cached meanwhile: nothing to wait for.
	e := &extraction{done: make(chan struct{}), start: make(chan struct{})}
	close(e.done)
	return e
}

func (s *Subtitles) run(e *extraction, input, charset string, outs []output, delay time.Duration, low bool) {
	defer s.runs.Done()
	if delay > 0 {
		t := time.NewTimer(delay)
		select {
		case <-t.C:
		case <-e.start:
		case <-s.ctx.Done():
		}
		t.Stop()
	}
	e.err = s.convert(input, charset, outs, low, e.awaited.Load())
	s.mu.Lock()
	s.active--
	for _, o := range outs {
		if s.jobs[o.key] == e {
			delete(s.jobs, o.key)
		}
	}
	s.mu.Unlock()
	close(e.done)
}

// convert runs ffmpeg once for every output, writing each to the cache.
//
// low marks a read of the video: it runs at low CPU and disk priority
// (ffexec.Cmd.LowPriority), Awaited when someone waits for it, since reading
// a large video end to end at full speed on a spinning disk starved the
// stream of the same file, so playback buffered until it gave up. Such a
// read also copies the video and audio to framecrc on stdout, whose lines
// say it is still reading: it is stopped when it has read nothing for
// s.stall, however long the whole read takes (up to subtitleCeiling).
// A subtitle file has a minute and a half.
func (s *Subtitles) convert(input, charset string, outs []output, low, awaited bool) error {
	limit := 90 * time.Second
	if low {
		limit = subtitleCeiling
	}
	ctx, cancel := context.WithTimeout(s.ctx, limit)
	defer cancel()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	args := ffexec.FFmpegArgs("-y")
	if charset != "" {
		args = append(args, "-sub_charenc", charset)
	}
	args = append(args, "-i", input)
	tmps := make([]string, len(outs))
	for i, o := range outs {
		tmps[i] = filepath.Join(s.dir, "."+o.key+"."+strconv.FormatInt(time.Now().UnixNano(), 36)+".tmp")
		args = append(append(append(args, "-map", o.mapping), o.opts()...), "-f", o.muxer(), tmps[i])
	}
	defer func() {
		for _, t := range tmps {
			_ = os.Remove(t)
		}
	}()
	var stalled atomic.Bool
	if low {
		args = append(args, "-map", "0:V:0?", "-map", "0:a:0?", "-c", "copy", "-f", "framecrc", "-")
	}
	cmd := ffexec.Command(ctx, s.ffmpeg, args...)
	cmd.LowPriority = low
	cmd.Awaited = awaited
	if low {
		w := watchStall(ctx, cmp.Or(s.stall, subtitleStall), func() {
			stalled.Store(true)
			cancel()
		})
		cmd.Stdout = &frameTimes{packet: func(int64) { w.seen() }}
	}
	if err := cmd.Run(); err != nil {
		if stalled.Load() {
			return fmt.Errorf("convert subtitles: read nothing for %s: %w", cmp.Or(s.stall, subtitleStall), err)
		}
		return fmt.Errorf("convert subtitles: %w", err)
	}
	for i, o := range outs {
		if st, err := os.Stat(tmps[i]); err != nil {
			return err
		} else if st.Size() > maxSubtitleBytes {
			return fmt.Errorf("subtitle track too large")
		}
		if o.format == "webvtt" {
			if err := srtToVTT(tmps[i], placesLines(input)); err != nil {
				return err
			}
		}
		if err := os.Rename(tmps[i], filepath.Join(s.dir, o.key)); err != nil {
			return err
		}
	}
	return nil
}

// srtToVTT makes the SubRip file ffmpeg wrote at path the WebVTT track it
// is cached as (cuesFromSRT). The file has no reader yet.
func srtToVTT(path string, places bool) error {
	data, err := readSubtitle(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, vttFile(cuesFromSRT(data, places)), 0o600)
}

// ShiftSubtitle moves every cue of a WebVTT or ASS track ms earlier, or
// for a negative ms later, dropping cues that end before zero: an event
// playlist's time starts at the session's start, while tracks are in file
// time; and a burned-in track is drawn at the person's timing.
func ShiftSubtitle(data []byte, format string, ms int64) []byte {
	if ms == 0 {
		return data
	}
	if format == "ass" {
		return shiftASS(data, ms)
	}
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	us := ms * 1000
	for _, c := range parseVTT(data) {
		if c.end-us <= 0 {
			continue
		}
		b.WriteString(formatVTTTime(max(c.start-us, 0)))
		b.WriteString(" --> ")
		b.WriteString(formatVTTTime(c.end - us))
		if c.settings != "" {
			b.WriteString(" " + c.settings)
		}
		b.WriteString("\n" + c.text + "\n\n")
	}
	return []byte(b.String())
}

// Shifted writes data, a track in format, with its cues timingMs later (or
// earlier) into the cache, for a session to burn in, and returns the file.
// key names the track; the file is written again only when its content
// changes, so a session that restarts finds the same file.
func (s *Subtitles) Shifted(key string, data []byte, format string, timingMs int64) (string, error) {
	s.upToDate() // now, not once a session is drawing from the file
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(s.dir, fmt.Sprintf("%s.t%d.%s", key, timingMs, ext(format)))
	shifted := ShiftSubtitle(data, format, -timingMs)
	if old, err := readSubtitle(path); err == nil && bytes.Equal(old, shifted) {
		return path, nil
	}
	tmp, err := os.CreateTemp(s.dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(shifted)
	if cerr := tmp.Close(); werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		return "", errors.Join(werr, cerr)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return path, nil
}

// shiftASS moves the Start and End of each Dialogue line (H:MM:SS.cc).
func shiftASS(data []byte, ms int64) []byte {
	lines := strings.SplitAfter(string(data), "\n")
	var b strings.Builder
	cs := ms / 10
	for _, line := range lines {
		rest, ok := strings.CutPrefix(line, "Dialogue:")
		if !ok {
			b.WriteString(line)
			continue
		}
		f := strings.SplitN(rest, ",", 4)
		if len(f) < 4 {
			b.WriteString(line)
			continue
		}
		start, ok1 := parseASSTime(f[1])
		end, ok2 := parseASSTime(f[2])
		if !ok1 || !ok2 {
			b.WriteString(line)
			continue
		}
		if end-cs <= 0 {
			continue
		}
		b.WriteString("Dialogue:" + f[0] + "," + formatASSTime(max(start-cs, 0)) + "," + formatASSTime(end-cs) + "," + f[3])
	}
	return []byte(b.String())
}

// parseASSTime reads H:MM:SS.cc as centiseconds.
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
	return (h*3600+m*60)*100 + int64(sec*100+0.5), true
}

func formatASSTime(cs int64) string {
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}
