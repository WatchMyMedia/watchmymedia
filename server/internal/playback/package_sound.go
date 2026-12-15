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
				x.samples = append(x.samples, soundSample{dts: s.dts, dur: s.dur, size: s.size, file: file, off: at[0].off})
				x.end = s.dts + int64(s.dur)
			}
		}
	}
	x.files = append(x.files, path)
	return nil
}

// soundUs is a served sound time as file time, µs.
func (x *soundIndex) soundUs(t int64) int64 {
	return t*1_000_000/x.scale - vodTimeOffset*1_000_000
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
		v.indexSoundLocked(r)
	}
	if !v.m.reserveRun(v.s) {
		return v.m.tooMany()
	}
	defer v.s.starting.Store(false)
	release, err := v.m.processes.acquire(v.ctx)
	if err != nil {
		return err
	}
	v.runs++
	r := &vodRun{n: v.runs, seg: k, startUs: max(0, min(v.bounds[k], fromUs)-soundLead.Microseconds()), done: make(chan struct{}), sound: &soundIndex{}}
	if r.startUs > 0 {
		r.sound.from = r.startUs + soundWhole.Microseconds()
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
	fail := func(err error) {
		r.err = err
		r.cancel()
		v.m.log.Error("playback sound run failed", "session", v.s.ID, "run", r.n, "err", err)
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

// goOnSoundLocked starts the sound from where sound run r stopped once
// the player, at fromUs, is within v.resume of it, as a paused run goes
// on, so that it is ready before the player gets there; unless a run
// already makes it.
func (v *vodState) goOnSoundLocked(r *vodRun, fromUs int64) {
	if len(r.sound.samples) == 0 || !v.soundStoppedLocked(r) {
		return
	}
	end := r.sound.soundUs(r.sound.end)
	if fromUs < end-v.resume.Microseconds() {
		return
	}
	if cur := v.soundRun; cur != r && cur.sound.from <= end && !v.soundStoppedLocked(cur) {
		return
	}
	next := v.segmentAt(end)
	if err := v.startSoundLocked(next, v.bounds[next]); err != nil {
		// The sound made still serves; a request past it tries again.
		v.m.log.Warn("playback sound run could not go on", "session", v.s.ID, "segment", next, "err", err)
		return
	}
	v.m.log.Info("playback sound run goes on", "session", v.s.ID, "run", v.soundRun.n, "segment", next, "requested_ms", fromUs/1000)
}

// trimSoundLocked deletes the sound runs that are behind the player and
// the pieces of the others soundBehind behind it.
func (v *vodState) trimSoundLocked() {
	if v.head <= 0 {
		return
	}
	behind := v.head - cmp.Or(v.keepSound, soundBehind).Microseconds()
	kept := v.soundRuns[:0]
	for _, r := range v.soundRuns {
		x := r.sound
		if r != v.soundRun && len(x.samples) > 0 && x.soundUs(x.end) < behind {
			v.dropSoundLocked(r, len(x.files))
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

// soundServingLocked is the sound run that has, or is making, the sound
// from fromUs (file time) to to (served time): the latest started whose
// sound is whole from fromUs and that has not stopped short of to.
func (v *vodState) soundServingLocked(fromUs, to int64) *vodRun {
	for _, r := range slices.Backward(v.soundRuns) {
		if r.failed() != nil || r.sound.from > fromUs {
			continue
		}
		x := r.sound
		if x.end >= to || x.finished || (r == v.soundRun && !r.paused && !r.finished()) {
			return r
		}
	}
	return nil
}

// waitSound waits for a sound run to have the sound from fromUs to to,
// starting one where none is making it: at the play's start, after a seek,
// or past where one stopped. The sound goes on from where a run stopped
// once the player comes within v.resume of it (goOnSoundLocked).
func (v *vodState) waitSound(ctx context.Context, k int, fromUs, to int64) (*vodRun, error) {
	timer := time.NewTimer(vodWait)
	defer timer.Stop()
	starts := 0
	for {
		v.mu.Lock()
		r := v.soundServingLocked(fromUs, to)
		if cur := v.soundRun; r == nil || (r == cur && !r.paused && len(r.sound.samples) > 0 &&
			fromUs > r.sound.soundUs(r.sound.end)+vodLookahead.Microseconds()) {
			if cur != nil && starts > 0 && cur.failed() != nil {
				err := cur.failed()
				v.mu.Unlock()
				return nil, fmt.Errorf("segment %d: %w", k, err)
			}
			if starts++; starts > 3 {
				// Other requests keep starting runs elsewhere.
				v.mu.Unlock()
				return nil, fmt.Errorf("segment %d: the sound run was replaced %d times", k, starts-1)
			}
			err := v.startSoundLocked(k, fromUs)
			v.mu.Unlock()
			if err != nil {
				return nil, err
			}
			continue
		}
		v.goOnSoundLocked(r, fromUs)
		if r.sound.end >= to || r.sound.finished {
			// Each request lets go of what lies far behind the player.
			v.trimSoundLocked()
			v.mu.Unlock()
			return r, nil
		}
		ch := v.waitLocked()
		v.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, fmt.Errorf("segment %d: the sound was not converted in time", k)
		case <-ch:
		}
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
	v.mu.Lock()
	defer v.mu.Unlock()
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
			part.data = appendSpans(part.data, []span{{n, s.off, int64(s.size)}}, 0, int64(s.size))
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
