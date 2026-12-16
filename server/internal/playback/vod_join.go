package playback

import (
	"errors"
	"slices"
)

// Where one run's pieces meet another's, the sound goes on as it does
// inside one run. Runs that copy the sound don't all cut it alike. ffmpeg
// times copied sound from a container that stores whole milliseconds, as
// Matroska does, by counting samples on from the run's first frame, kept
// within half a millisecond of each frame's stored time (av_rescale_delta).
// Each run's times therefore sit a fraction of a millisecond from
// another's, by how the first frame it copied was rounded, and a frame
// stored on a keyframe's millisecond goes into the piece before that
// keyframe in one run and the piece after it in another. Where two such
// runs met, the player was sent that frame twice, or not at all: 21 ms of
// AAC, where a paused run went on and where a play taken back a segment
// played into what the first run had made (2026-12-15).
//
// So a piece of the session's run that follows another run's piece leaves
// out the frames that piece ends with, or takes the frames neither has
// from the run's own copy of that piece (pieceJoin); and another run's piece
// after one of the run's own that doesn't go on from it is deleted, for the
// run to make again (joinLocked).

// soundEdge is how many of a piece's first and last sound samples are kept
// when its sound is read: more than the frame by which two runs' pieces
// differ where they meet.
const soundEdge = 8

var errNoSound = errors.New("no sound in the piece")

// pieceSound is the sound in a piece's file, in its run's own times and
// timescale: where it starts and ends, and its first and last samples.
type pieceSound struct {
	from, to   int64
	head, tail []fragSample
	// tr is the sound's traf without its samples, and data the tail's
	// bytes, in order, when they were read.
	tr   fragTrack
	data []byte
}

// runTail is the sound at the end of a piece a run made that the session
// already had from another run, and where that piece is: the frames a piece
// of the run's that follows the other run's copy may take.
type runTail struct {
	start, end int64
	snd        *pieceSound
}

// pieceJoin is how a piece's sound goes on from another run's piece before
// it: its first cut samples left out, which that piece already ends with,
// or lead sent before its own, the frames neither piece has.
type pieceJoin struct {
	cut  int
	lead fragPart
	// from is where the piece's sound then starts, in its run's times.
	from int64
}

// readPieceSound reads the sound of track id in a piece's file: only its
// moofs, and with withData the bytes of its last samples.
func readPieceSound(path string, id uint32, withData bool) (*pieceSound, error) {
	f, err := OpenShared(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	l, err := readLayout(f, st.Size(), 0)
	if err != nil {
		return nil, err
	}
	var s *pieceSound
	var where [][]span // each tail sample's bytes in the file
	for i := range l {
		b, moof, mdat, ok := l.fragmentAt(i)
		if !ok {
			continue
		}
		tr, err := fragmentTrack(b, moof, mdat, id)
		if err != nil {
			return nil, err
		}
		if len(tr.samples) == 0 {
			continue
		}
		if s == nil {
			s = &pieceSound{from: tr.samples[0].dts, head: slices.Clone(tr.samples[:min(soundEdge, len(tr.samples))]),
				tr: fragTrack{id: tr.id, tfhd: slices.Clone(tr.tfhd), cto: tr.cto, signed: tr.signed}}
		}
		last := tr.samples[len(tr.samples)-1]
		s.to = last.dts + int64(last.dur)
		for _, smp := range tr.samples[max(0, len(tr.samples)-soundEdge):] {
			s.tail = append(s.tail, smp)
			where = append(where, appendSpans(nil, l[i+1].data, int64(smp.at-mdat.body), int64(smp.size)))
		}
		if n := len(s.tail) - soundEdge; n > 0 {
			s.tail, where = s.tail[n:], where[n:]
		}
	}
	if s == nil {
		return nil, errNoSound
	}
	if withData {
		for _, spans := range where {
			for _, sp := range spans {
				at := len(s.data)
				s.data = append(s.data, make([]byte, sp.n)...)
				if _, err := f.ReadAt(s.data[at:], sp.off); err != nil {
					return nil, err
				}
			}
		}
	}
	return s, nil
}

// fragmentTrack is track id's traf in the fragment, parsed; it has no
// samples when the fragment holds none of the track.
func fragmentTrack(b []byte, moof, mdat mp4Box, id uint32) (fragTrack, error) {
	kids, err := mp4Boxes(b, moof.body, moof.end)
	if err != nil {
		return fragTrack{}, err
	}
	for _, k := range kids {
		if k.typ != "traf" {
			continue
		}
		tr, err := parseTraf(b, k, moof, mdat)
		if err != nil {
			return fragTrack{}, err
		}
		if tr.id == id {
			return tr, nil
		}
	}
	return fragTrack{}, nil
}

// apply lays the piece's file out joined, in its run's own times (before
// segLayout.patch): track id's first j.cut samples left out of the
// fragments that hold them, and j.lead sent in a fragment of its own
// before the first.
func (j *pieceJoin) apply(l segLayout, id uint32) (segLayout, error) {
	left := j.cut
	for i := 0; left > 0 && i < len(l); i++ {
		b, moof, mdat, ok := l.fragmentAt(i)
		if !ok {
			continue
		}
		kids, err := mp4Boxes(b, moof.body, moof.end)
		if err != nil {
			return nil, err
		}
		var mfhd []byte
		var parts []fragPart
		cut := false
		for _, k := range kids {
			switch k.typ {
			case "mfhd":
				mfhd = b[k.start:k.end]
			case "traf":
				tr, err := parseTraf(b, k, moof, mdat)
				if err != nil {
					return nil, err
				}
				samples := tr.samples
				if tr.id == id && len(samples) > 0 {
					n := min(left, len(samples))
					samples, left, cut = samples[n:], left-n, true
				}
				part := fragPart{tr: tr}
				for _, s := range samples {
					part.samples = append(part.samples, s)
					part.data = appendSpans(part.data, l[i+1].data, int64(s.at-mdat.body), int64(s.size))
				}
				if len(part.samples) > 0 {
					parts = append(parts, part)
				}
			}
		}
		if !cut {
			continue
		}
		if mfhd == nil {
			return nil, errors.New("mp4: moof without mfhd")
		}
		var frag []layoutBox
		if len(parts) > 0 {
			frag = writeFragment(mfhd, parts)
		}
		l = slices.Concat(l[:i], frag, l[i+2:])
		i += len(frag) - 1
	}
	if len(j.lead.samples) > 0 {
		at := slices.IndexFunc(l, func(x layoutBox) bool { return x.typ() == "moof" })
		if at < 0 {
			return l, nil
		}
		mfhd, err := moofMfhd(l[at].head)
		if err != nil {
			return nil, err
		}
		l = slices.Concat(l[:at], writeFragment(mfhd, []fragPart{j.lead}), l[at:])
	}
	return l, nil
}

// moofMfhd is the mfhd box of the moof in m.
func moofMfhd(m []byte) ([]byte, error) {
	top, err := mp4Boxes(m, 0, len(m))
	if err != nil || len(top) != 1 {
		return nil, errors.New("mp4: bad moof")
	}
	kids, err := mp4Boxes(m, top[0].body, top[0].end)
	if err != nil {
		return nil, err
	}
	for _, k := range kids {
		if k.typ == "mfhd" {
			return m[k.start:k.end], nil
		}
	}
	return nil, errors.New("mp4: moof without mfhd")
}

// soundLocked is the sound in piece p's file, read once; nil when it has
// none or can't be read.
func (v *vodState) soundLocked(p *vodPiece) *pieceSound {
	if !p.sndRead {
		p.sndRead = true
		if id := p.run.init.Audio; id != 0 {
			p.snd, _ = readPieceSound(p.file, id, false)
		}
	}
	return p.snd
}

// soundIn is time t of run a's sound in run b's: their edit lists place
// the runs on the served timeline. ok is false when the runs' sound tracks
// don't share a timescale.
func soundIn(t int64, a, b *vodRun) (int64, bool) {
	ta, okA := a.init.Tracks[a.init.Audio]
	tb, okB := b.init.Tracks[b.init.Audio]
	if !okA || !okB || ta.Timescale == 0 || ta.Timescale != tb.Timescale {
		return 0, false
	}
	return t + ta.Offset - tb.Offset, true
}

// tailOfLocked keeps the end of the sound of the copy run r has made of
// piece old, at path, when another run's piece is to follow old: none
// starts where old ends.
func (v *vodState) tailOfLocked(r *vodRun, path string, i int) {
	old, tol := v.pieces[i], vodTolerance.Microseconds()
	if r.init.Audio == 0 || (i+1 < len(v.pieces) && abs64(v.pieces[i+1].start-old.end) <= tol) {
		return
	}
	snd, err := readPieceSound(path, r.init.Audio, true)
	if err != nil {
		return
	}
	r.last = &runTail{start: old.start, end: old.end, snd: snd}
}

// joinLocked joins piece i, which the session's run has just indexed, to
// other runs' pieces beside it. A run's first piece doesn't continue the one
// before it whatever is done (partial), and is left as it is.
func (v *vodState) joinLocked(i int) {
	p, tol := v.pieces[i], vodTolerance.Microseconds()
	if p.run.init.Audio == 0 || p.partial() {
		return
	}
	if i > 0 {
		if x := v.pieces[i-1]; x.run != p.run && abs64(x.end-p.start) <= tol {
			v.joinAfterLocked(x, p)
		}
	}
	if i+1 >= len(v.pieces) {
		return
	}
	y, r := v.pieces[i+1], p.run
	if y.run == r || y.partial() || abs64(y.start-p.end) > tol || r != v.run || r.paused || r.finished() || r.failed() != nil {
		return
	}
	if v.followsLocked(p, y) {
		return
	}
	// The run makes it next, from where its own piece ends.
	v.dropLocked(y)
	v.pieces = slices.Delete(v.pieces, i+1, i+2)
	v.m.log.Info("playback piece made again where its sound did not go on from the run's", "session", v.s.ID, "run", r.n, "at_ms", y.start/1000)
}

// followsLocked reports whether piece b's sound goes on from where piece
// a's ends, to within half a frame; true when that can't be told.
func (v *vodState) followsLocked(a, b *vodPiece) bool {
	as, bs := v.soundLocked(a), v.soundLocked(b)
	if as == nil || bs == nil {
		return true
	}
	end, ok := soundIn(as.to, a.run, b.run)
	if !ok {
		return true
	}
	from := bs.from
	if b.join != nil {
		from = b.join.from
	}
	return abs64(from-end) <= int64(bs.head[0].dur)/2
}

// joinAfterLocked makes piece p's sound go on from where piece x's ends: x
// is another run's, and p a piece the session's run has just made, which
// no request has read yet.
func (v *vodState) joinAfterLocked(x, p *vodPiece) {
	xs, ps := v.soundLocked(x), v.soundLocked(p)
	if xs == nil || ps == nil {
		return
	}
	end, ok := soundIn(xs.to, x.run, p.run)
	if !ok {
		return
	}
	half := int64(ps.head[0].dur) / 2
	switch {
	case ps.from < end-half:
		// p begins with frames x ends with: leave them out.
		cut := 0
		for cut < len(ps.head) && ps.head[cut].dts+int64(ps.head[cut].dur)/2 <= end {
			cut++
		}
		if cut == len(ps.head) {
			v.m.log.Warn("playback run's sound repeats more of another run's than it can leave out", "session", v.s.ID, "run", p.run.n, "at_ms", p.start/1000)
			return
		}
		p.join = &pieceJoin{cut: cut, from: ps.head[cut].dts}
		v.m.log.Info("playback run's sound joined to another run's", "session", v.s.ID, "run", p.run.n, "at_ms", p.start/1000, "frames_left_out", cut)
	case ps.from > end+half:
		// Neither has the frames between: take them from the run's own
		// copy of x.
		t, tol := p.run.last, vodTolerance.Microseconds()
		var lead fragPart
		if t != nil && abs64(t.end-x.end) <= tol {
			lead.tr = t.snd.tr
			at, from := 0, 0
			for _, s := range t.snd.tail {
				mid := s.dts + int64(s.dur)/2
				if mid <= end {
					at += int(s.size)
					from = at
					continue
				}
				if mid >= ps.from {
					break
				}
				lead.samples = append(lead.samples, s)
				at += int(s.size)
			}
			if n := len(lead.samples); n > 0 {
				last := lead.samples[n-1]
				if abs64(last.dts+int64(last.dur)-ps.from) > half {
					lead.samples = nil // they don't reach p's own
				} else {
					lead.data = []span{{mem: t.snd.data[from:at], n: int64(at - from)}}
				}
			}
		}
		if len(lead.samples) == 0 {
			v.m.log.Warn("playback run's sound does not go on from another run's, and nothing fills the gap", "session", v.s.ID, "run", p.run.n, "at_ms", p.start/1000)
			return
		}
		p.join = &pieceJoin{lead: lead, from: lead.samples[0].dts}
		p.run.last = nil
		v.m.log.Info("playback run's sound joined to another run's", "session", v.s.ID, "run", p.run.n, "at_ms", p.start/1000, "frames_added", len(lead.samples))
	}
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
