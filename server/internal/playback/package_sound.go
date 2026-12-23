package playback

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"watchmymedia/server/internal/logline"
)

// Converted sound for the packager (package.go). When a copied play's
// sound is converted, ffmpeg converts the sound alone: sound runs, which
// are the session's runs (launchLocked) with their own files (s1…) and
// pieces of about a second (Spec.soundOnly). The packager lays each
// fragment's sound beside its video from the file, by time: from the
// decode time of the fragment's first video sample to the next fragment's,
// as ffmpeg's muxer interleaves them. A sound run pauses ahead of the
// player and another goes on from where it paused, as runs do, and every
// run cuts the sound into the same frames (AudioPlan.frameGrid), so their
// sound meets without a gap or an overlap.

const (
	// soundLead is how much earlier than its segment a sound run starts:
	// a segment's sound starts at its first keyframe's decode time, before
	// the keyframe is shown, and a run's sound a little after its seek.
	soundLead = 2 * time.Second
	// soundBehind is how much sound behind the player is kept, for a
	// player going back a little.
	soundBehind = 2 * time.Minute
	// soundWhole is how long after its start a sound run's sound is whole:
	// it starts on the frame after vodAudioLead (frameGrid), and the
	// encoder's first frame is its priming.
	soundWhole = 500 * time.Millisecond
)

// soundIndex is what a sound run has made: its samples, in its pieces.
type soundIndex struct {
	samples []soundSample
	// files are the pieces read, by index; "" once deleted.
	files []string
	// scale is the sound's timescale, and end where its samples end on
	// the served timeline, in it.
	scale, end int64
	// from is where the sound is whole from, µs of the file: soundWhole
	// after the run's start, 0 for a run from the start, or where its
	// first piece kept starts once earlier ones are deleted.
	from int64
	// finished is set once ffmpeg made the sound to the end of the file.
	finished bool
	// rate and frame are the grid a run from part way puts its frames on,
	// whole frames of file time (AudioPlan.frameGrid); frame is 0 for a
	// run from the start. snap moves the run's times onto it, once read:
	// the run's edit list places it to the millisecond.
	rate, frame, snap int64
	snapped           bool
}

// soundSample is a converted sound sample: its served decode time,
// duration and size, and where it is in its piece.
type soundSample struct {
	dts       int64
	dur, size uint32
	file      int
	off       int64
}

// add indexes the piece at path, on the served timeline by its run's init.
func (x *soundIndex) add(path string, in fmp4Init) error {
	f, err := OpenShared(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	l, err := readLayout(f, st.Size(), 0)
	if err == nil {
		l, err = l.patch(in)
	}
	if err != nil {
		return err
	}
	file := len(x.files)
	for i := range l {
		if l[i].typ() != "moof" {
			continue
		}
		b, moof, mdat, ok := l.fragmentAt(i)
		if !ok {
			return errors.New("mp4: moof without its mdat")
		}
		kids, err := mp4Boxes(b, moof.body, moof.end)
		if err != nil {
			return err
		}
		for _, k := range kids {
			if k.typ != "traf" {
				continue
			}
			tr, err := parseTraf(b, k, moof, mdat)
			if err != nil {
				return err
			}
			if tr.id != in.Audio {
				continue
			}
			for _, s := range tr.samples {
				at := appendSpans(nil, l[i+1].data, int64(s.at-mdat.body), int64(s.size))
				if len(at) != 1 {
					return errors.New("mp4: a sound sample is not where its piece says")
				}
				if !x.snapped {
					x.snapped = true
					x.snap = x.gridSnap(s.dts)
				}
				dts := s.dts + x.snap
				x.samples = append(x.samples, soundSample{dts: dts, dur: s.dur, size: s.size, file: file, off: at[0].off})
				x.end = dts + int64(s.dur)
			}
		}
	}
	x.files = append(x.files, path)
	return nil
}

// gridSnap is how far the run's first sample, at served time dts, is from
// the nearest frame of the grid, when no more than the millisecond its
// edit list rounds to: 0 otherwise, or without a grid.
func (x *soundIndex) gridSnap(dts int64) int64 {
	if x.frame <= 0 || x.rate != x.scale {
		return 0
	}
	t := dts - vodTimeOffset*x.scale
	d := floorDiv(t+x.frame/2, x.frame)*x.frame - t
	if d < -x.scale/1000 || d > x.scale/1000 {
		return 0
	}
	return d
}

// soundUs is a served sound time as file time, µs. The run must have made
// sound: before, its timescale may still be 0.
func (x *soundIndex) soundUs(t int64) int64 {
	return t*1_000_000/x.scale - vodTimeOffset*1_000_000
}

// past reports whether the run has made sound past us, file time. A run
// just started has made none, and has no timescale (scale is 0) to tell a
// time by until its init segment is read (indexSoundLocked).
func (x *soundIndex) past(us int64) bool {
	return len(x.samples) > 0 && x.soundUs(x.end) > us
}

// startSoundLocked starts a sound run for segment k, soundLead before it
// or before fromUs, its sound's start, in place of the session's sound run.
func (v *vodState) startSoundLocked(k int, fromUs int64) error {
	if v.ctx.Err() != nil {
		return ErrStopped
	}
	if r := v.soundRun; r != nil {
		r.cancel()
		<-r.done // do not overlap processes while seeking
		// What it finished after the last look, which nothing would list.
		v.indexSoundLocked(r)
		v.dropUnlistedLocked(r)
	}
	if !v.m.reserveRun(v.s) {
		return v.m.tooMany()
	}
	defer v.s.starting.Store(false)
	release, err := v.processSlot()
	if err != nil {
		return err
	}
	v.runs++
	r := &vodRun{n: v.runs, seg: k, startUs: max(0, min(v.bounds[k], fromUs)-soundLead.Microseconds()), done: make(chan struct{}), sound: &soundIndex{}}
	if r.startUs > 0 {
		r.sound.from = r.startUs + soundWhole.Microseconds()
		if rate, frame, ok := v.spec.Audio.frames(); ok {
			r.sound.rate, r.sound.frame = rate, frame
		}
	}
	spec := v.spec
	spec.StartMs = r.startUs / 1000
	if err := v.launchLocked(r, spec, release); err != nil {
		return err
	}
	v.soundRuns = append(v.soundRuns, r)
	v.soundRun = r
	v.notifyLocked()
	v.m.log.Info("playback sound run started", "session", v.s.ID, "run", r.n, "segment", k, "start_ms", spec.StartMs)
	go v.watchSound(r)
	return nil
}

// watchSound indexes what sound run r makes, and pauses it once it is
// v.ahead past the latest segment asked for, as runs pause.
func (v *vodState) watchSound(r *vodRun) {
	t := time.NewTicker(vodPoll)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			v.mu.Lock()
			v.indexSoundLocked(r)
			v.notifyLocked()
			v.mu.Unlock()
			return
		case <-t.C:
		}
		v.mu.Lock()
		before := len(r.sound.samples)
		v.indexSoundLocked(r)
		if x := r.sound; !r.paused && v.head > 0 && len(x.samples) > 0 && x.soundUs(x.end)-v.head > v.ahead.Microseconds() {
			r.paused = true
			r.cancel()
			v.m.log.Info("playback sound run paused ahead of the player", "session", v.s.ID, "run", r.n, "reached_ms", x.soundUs(x.end)/1000, "requested_ms", v.head/1000)
		}
		if len(r.sound.samples) != before || r.err != nil {
			v.notifyLocked()
		}
		v.mu.Unlock()
	}
}

// indexSoundLocked reads the pieces sound run r has finished, and once
// ffmpeg has exited, whether it made the sound to the end of the file.
func (v *vodState) indexSoundLocked(r *vodRun) {
	if r.err != nil {
		return
	}
	// r.stopped and r.exitErr are set before done closes.
	exited := r.finished()
	r.readLast = r.readLast || exited
	fail := func(err error) {
		r.err = err
		r.cancel()
		v.m.log.Error("playback sound run failed", logline.CodeKey, logline.CodePartFailed, "session", v.s.ID, "run", r.n, "err", err)
	}
	if r.init == nil {
		// The playlist appears after the first piece, so once it is there
		// the init segment is whole.
		if _, err := os.Stat(r.path(v.s.Dir, ".m3u8")); err != nil {
			return
		}
		b, err := ReadShared(r.path(v.s.Dir, "-init.mp4"))
		if err != nil {
			return
		}
		in, err := parseInit(b)
		if err == nil && (in.Audio == 0 || !in.Fragmented) {
			err = errInitUnfinished
		}
		if err != nil {
			fail(fmt.Errorf("unusable init segment: %w", err))
			return
		}
		r.init = &in
		r.sound.scale = int64(in.Tracks[in.Audio].Timescale)
	}
	for _, e := range v.newEntriesLocked(r) {
		if err := r.sound.add(filepath.Join(v.s.Dir, e.name), *r.init); err != nil {
			fail(err)
			return
		}
		r.listed++
	}
	r.sound.finished = exited && r.exitErr == nil && !r.stopped
}

// soundStoppedLocked reports whether sound run r makes no more sound,
// though it did not make it to the end of the file: it paused, the
// server stopped it for another, or it failed.
func (v *vodState) soundStoppedLocked(r *vodRun) bool {
	if r.finished() {
		v.indexSoundLocked(r) // what it made last
		return !r.sound.finished
	}
	return r.paused || r != v.soundRun
}

// goOnFromLocked is the segment to go on from when sound run r, serving
// the player at fromUs, stopped short of the end within v.resume of it,
// so that the sound past it is ready before the player gets there; ok is
// false when it is not time yet, or another run has or makes that sound.
func (v *vodState) goOnFromLocked(r *vodRun, fromUs int64) (next int, ok bool) {
	if len(r.sound.samples) == 0 || !v.soundStoppedLocked(r) {
		return 0, false
	}
	end := r.sound.soundUs(r.sound.end)
	if fromUs < end-v.resume.Microseconds() {
		return 0, false
	}
	for _, o := range v.soundRuns {
		if o == r || o.failed() != nil || o.sound.from > end {
			continue
		}
		if o.sound.past(end) || o.sound.finished || v.soundMakingLocked(o) {
			return 0, false
		}
	}
	return v.segmentAt(end), true
}

// goOnSoundLocked starts the sound from where sound run r stopped, when it
// is time (goOnFromLocked).
func (v *vodState) goOnSoundLocked(r *vodRun, fromUs int64) {
	next, ok := v.goOnFromLocked(r, fromUs)
	if !ok {
		return
	}
	if err := v.startSoundLocked(next, v.bounds[next]); err != nil {
		// The sound made still serves; a request past it tries again.
		v.m.log.Warn("playback sound run could not go on", "session", v.s.ID, "segment", next, "err", err)
		return
	}
	v.m.log.Info("playback sound run goes on", "session", v.s.ID, "run", v.soundRun.n, "segment", next, "requested_ms", fromUs/1000)
}

// trimSoundLocked deletes the sound soundBehind behind atUs, file time:
// the runs whose sound all lies before it, with their files, and the
// pieces of the others; and the runs that stopped without making any.
func (v *vodState) trimSoundLocked(atUs int64) {
	behind := atUs - cmp.Or(v.keepSound, soundBehind).Microseconds()
	kept := v.soundRuns[:0]
	for _, r := range v.soundRuns {
		x := r.sound
		// A run other than the session's is cancelled and has exited.
		if r != v.soundRun && (r.failed() != nil || len(x.samples) == 0 || x.soundUs(x.end) < behind) {
			v.removeRunFilesLocked(r)
			continue
		}
		// The pieces before the first that ends after behind.
		n := 0
		for n < len(x.samples) && x.samples[n].file < len(x.files)-1 {
			s := x.samples[n]
			if x.soundUs(s.dts+int64(s.dur)) >= behind {
				break
			}
			n++
		}
		if n > 0 && n < len(x.samples) {
			v.dropSoundLocked(r, x.samples[n].file)
		}
		kept = append(kept, r)
	}
	clear(v.soundRuns[len(kept):])
	v.soundRuns = kept
}

// removeRunFilesLocked deletes every file run r made, which has exited:
// its pieces, finished or not, its init segment and its playlist.
func (v *vodState) removeRunFilesLocked(r *vodRun) {
	for _, pattern := range []string{"-*", ".m3u8*"} {
		files, _ := filepath.Glob(r.path(v.s.Dir, pattern))
		for _, f := range files {
			_ = os.Remove(f)
		}
	}
	clear(r.sound.files)
	r.sound.samples = nil
}

// dropSoundLocked deletes sound run r's pieces before piece n, and the
// samples in them; the run then starts after them.
func (v *vodState) dropSoundLocked(r *vodRun, n int) {
	x := r.sound
	for i := range n {
		if x.files[i] != "" {
			_ = os.Remove(x.files[i])
			x.files[i] = ""
		}
	}
	i := 0
	for i < len(x.samples) && x.samples[i].file < n {
		i++
	}
	x.samples = x.samples[i:]
	if len(x.samples) > 0 {
		x.from = max(x.from, x.soundUs(x.samples[0].dts))
	}
}

// soundHasLocked reports whether sound run r has made the sound from
// fromUs (file time) to to (served time).
func (v *vodState) soundHasLocked(r *vodRun, fromUs, to int64) bool {
	x := r.sound
	return r.failed() == nil && x.from <= fromUs && (x.end >= to || x.finished)
}

// soundMakingLocked reports whether sound run r is the session's and is
// making sound.
func (v *vodState) soundMakingLocked(r *vodRun) bool {
	return r == v.soundRun && r.failed() == nil && !r.paused && !r.finished()
}

// soundServingLocked is the sound run that has the sound from fromUs (file
// time) to to (served time), the latest started first, or else the
// session's run when it is making the sound from fromUs.
func (v *vodState) soundServingLocked(fromUs, to int64) *vodRun {
	// The session's run whose ffmpeg has exited since anything read it is
	// read now, as watchSound does once it has the lock: until then it
	// neither makes sound nor has what it made last, nor is it known to
	// have made the sound to the end, and a request would start another.
	if r := v.soundRun; r != nil && r.finished() && !r.readLast {
		v.indexSoundLocked(r)
	}
	for _, r := range slices.Backward(v.soundRuns) {
		if v.soundHasLocked(r, fromUs, to) {
			return r
		}
	}
	if r := v.soundRun; r != nil && v.soundMakingLocked(r) && r.sound.from <= fromUs {
		return r
	}
	return nil
}

// waitSound waits for a sound run to have the sound from fromUs to to,
// starting one where none is making it: at the play's start, after a seek,
// or past where one stopped. The sound goes on from where a run stopped
// once the player comes within v.resume of it (goOnSoundLocked). It
// returns with v.mu held, so that nothing deletes the sound before the
// caller has opened its pieces.
func (v *vodState) waitSound(ctx context.Context, k int, fromUs, to int64) (*vodRun, error) {
	timer := time.NewTimer(vodWait)
	defer timer.Stop()
	starts := 0
	for {
		r, ch, err := v.trySound(k, fromUs, to, &starts)
		if r != nil || err != nil {
			return r, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, fmt.Errorf("segment %d: the sound was not converted in time", k)
		case <-ch:
		}
	}
}

// trySound looks once for a sound run that has the sound from fromUs to to,
// and starts one where none is making it, counted in starts. It returns the
// run with v.mu held, or else what changes when there is more sound
// (waitLocked), with v.mu let go of. A panic lets go of it too: the API
// recovers from one, and with the lock still held every later request of
// the play waited for good.
func (v *vodState) trySound(k int, fromUs, to int64, starts *int) (has *vodRun, ch <-chan struct{}, err error) {
	v.mu.Lock()
	defer func() {
		if has == nil {
			v.mu.Unlock()
		}
	}()
	for {
		r := v.soundServingLocked(fromUs, to)
		if cur := v.soundRun; r == nil || (r == cur && !r.paused && len(r.sound.samples) > 0 &&
			fromUs > r.sound.soundUs(r.sound.end)+vodLookahead.Microseconds()) {
			if cur != nil && *starts > 0 && cur.failed() != nil {
				return nil, nil, fmt.Errorf("segment %d: %w", k, cur.failed())
			}
			if *starts++; *starts > 3 {
				// Other requests keep starting runs elsewhere.
				return nil, nil, fmt.Errorf("segment %d: the sound run was replaced %d times", k, *starts-1)
			}
			if err := v.startSoundLocked(k, fromUs); err != nil {
				return nil, nil, err
			}
			continue
		}
		v.goOnSoundLocked(r, fromUs)
		if v.soundHasLocked(r, fromUs, to) {
			return r, nil, nil
		}
		return nil, v.waitLocked(), nil
	}
}

// soundParts gives each fragment of segment k the converted sound decoded
// from its first video sample to the next fragment's, from the start of
// the file for the first and to its end for the last: the same cut as the
// file's own sound (pkgReader.fragments). The parts' data is in the pieces
// files holds open, sources 1 on, which the caller closes.
func (v *vodState) soundParts(ctx context.Context, k int, p *packager, frags []pkgFragment) (parts []fragPart, files []*os.File, err error) {
	if len(frags) == 0 {
		return nil, nil, nil
	}
	v.mu.Lock()
	in := v.pkgInit
	v.mu.Unlock()
	vt, at := int64(in.Tracks[in.Video].Timescale), int64(in.Tracks[in.Audio].Timescale)
	// cut is where the sound from video decode time dts starts.
	cut := func(dts int64) int64 { return ceilDiv(p.servedDTS(dts)*at, vt) }
	bounds := make([]int64, len(frags)+1)
	for i, f := range frags {
		bounds[i] = cut(f.video[0].dts)
	}
	if k == 0 {
		bounds[0] = math.MinInt64
	}
	bounds[len(frags)] = math.MaxInt64
	if f := frags[len(frags)-1]; !f.last {
		bounds[len(frags)] = cut(f.next)
	}
	fromUs := int64(0)
	if k > 0 {
		fromUs = (p.servedDTS(frags[0].video[0].dts) - p.video.start) * 1_000_000 / vt
	}
	r, err := v.waitSound(ctx, k, fromUs, bounds[len(frags)])
	if err != nil {
		return nil, nil, err
	}
	defer v.mu.Unlock()
	// Each request lets go of what lies far behind both it and the latest
	// segment asked for, once it holds its own sound's pieces open.
	defer func() {
		if err == nil {
			v.trimSoundLocked(min(v.head, fromUs))
		}
	}()
	x := r.sound
	if x.scale != at {
		return nil, nil, fmt.Errorf("the sound run's timescale is %d, the init's %d", x.scale, at)
	}
	defer func() {
		if err != nil {
			closeAll(files)
			files = nil
		}
	}()
	parts = make([]fragPart, len(frags))
	src := map[int]int{}
	for i := range frags {
		part := fragPart{tr: fragTrack{id: p.audio.id, tfhd: tfhd(p.audio.id)}}
		first, _ := slices.BinarySearchFunc(x.samples, bounds[i], func(s soundSample, t int64) int { return cmp.Compare(s.dts, t) })
		for _, s := range x.samples[first:] {
			if s.dts >= bounds[i+1] {
				break
			}
			n, ok := src[s.file]
			if !ok {
				if x.files[s.file] == "" {
					return nil, files, fmt.Errorf("segment %d: its sound was deleted", k)
				}
				f, err := OpenShared(x.files[s.file])
				if err != nil {
					return nil, files, err
				}
				files = append(files, f)
				n = len(files)
				src[s.file] = n
			}
			part.samples = append(part.samples, fragSample{dts: s.dts, dur: s.dur, size: s.size, flags: sampleSync})
			part.data = appendSpans(part.data, []span{{src: n, off: s.off, n: int64(s.size)}}, 0, int64(s.size))
		}
		parts[i] = part
	}
	return parts, files, nil
}

// closeAll closes files.
func closeAll(files []*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}
