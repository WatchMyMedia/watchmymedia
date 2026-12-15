package playback

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"sync/atomic"
)

// Matroska sources for the packager (package.go). A Matroska file has no
// sample tables: its Cues say which cluster each keyframe is in, and a
// segment's frames are read from its clusters when it is asked for, from
// the block headers alone. Times are worked out the way ffmpeg's are:
//
//   - A block holds a presentation time. A video frame's decode time is the
//     (delay+1)th latest presentation time of the frames up to it, delay
//     being how far the file reorders frames, as ffmpeg's demuxer has it;
//     the first frames of the file, which have fewer before them, mirror
//     the ones after.
//   - Sound frames sit on a grid of whole frames, as the encoder wrote
//     them: each is the grid point nearest its block's time, kept within
//     what that time rounds from, as ffmpeg's copy does.
//
// Both are worked out from a frame and its neighbours, never from the
// whole file, so every segment agrees with the next whichever is asked
// for first.

// mkvReader is a Matroska file's copied tracks.
type mkvReader struct {
	path string
	// ticks is how many timestamps a second has: the video's timescale.
	ticks int64
	// The video track, and the sound track that is ffmpeg's stream audio.
	video, audio mkvTrack
	cues         []mkvCue
	keys         []int64
	// first is where the first cluster starts.
	first int64
	// delay is how many frames the video reorders.
	delay int
	// rate is the sound's sample rate, frame its samples a frame, and
	// phase where its grid of frames is, in samples.
	rate, frame, phase int64
	// lastDur is a video frame's duration, in ticks, for the file's last.
	lastDur int64
	// shift is each track's codec delay in ticks, which ffmpeg takes off
	// its blocks' times.
	shift map[int64]int64
	// soundEnd is, once a walk has found it, a time by which the sound
	// track has ended, in ticks: 0 until then.
	soundEnd atomic.Int64
}

// mkvCodecs are the codecs the packager copies, by Matroska codec ID.
var mkvCodecs = map[string]string{
	"V_MPEG4/ISO/AVC":  "h264",
	"V_MPEGH/ISO/HEVC": "hevc",
	"A_AAC":            "aac",
	"A_AC3":            "ac3",
	"A_EAC3":           "eac3",
}

// mkvCodec is the codec a Matroska codec ID names, "" when the packager
// doesn't copy it.
func mkvCodec(id string) string {
	if c, ok := mkvCodecs[id]; ok {
		return c
	}
	if strings.HasPrefix(id, "A_AAC/") {
		return "aac"
	}
	return ""
}

// ffmpegStream reports whether ffmpeg makes a stream of a Matroska track:
// it skips tracks of other kinds, and tracks without a codec.
func ffmpegStream(t mkvTrack) bool {
	switch t.typ {
	case 1, 2, 0x11, 0x21:
		return t.codec != ""
	}
	return false
}

// openMKVReader reads the file's head and its first frames: its first
// video track, and the sound track that is ffmpeg's stream audio, none
// when audio is -1.
func openMKVReader(path string, audio int, videoCodec, audioCodec string) (*mkvReader, error) {
	f, err := OpenShared(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	h, err := readMatroskaHead(f)
	if err != nil {
		return nil, err
	}
	r := &mkvReader{path: path, video: mkvTrack{number: -1}, audio: mkvTrack{number: -1}}
	scale := h.timestampScale()
	if 1_000_000_000%scale != 0 {
		return nil, fmt.Errorf("mkv: timestamps of %d ns", scale)
	}
	r.ticks = 1_000_000_000 / scale
	stream := 0
	for _, t := range h.trackEntries() {
		if !ffmpegStream(t) {
			continue
		}
		switch {
		case t.typ == 1 && r.video.number < 0:
			r.video = t
		case stream == audio:
			r.audio = t
		}
		stream++
	}
	sound := audio >= 0
	switch {
	case r.video.number < 0 || (sound && (r.audio.number < 0 || r.audio.typ != 2)):
		return nil, fmt.Errorf("mkv: no video track, or stream %d is not sound", audio)
	case mkvCodec(r.video.codec) != videoCodec || (sound && mkvCodec(r.audio.codec) != audioCodec):
		return nil, fmt.Errorf("mkv: tracks of %s and %s, not %s and %s", r.video.codec, r.audio.codec, videoCodec, audioCodec)
	case r.video.encoded || r.audio.encoded:
		return nil, errors.New("mkv: compressed or encrypted frames")
	case len(r.video.private) == 0 || r.video.private[0] != 1:
		// Frames that start with start codes, which ffmpeg rewrites.
		return nil, errors.New("mkv: the video has no avcC or hvcC header")
	case r.video.scaled || r.audio.scaled:
		return nil, errors.New("mkv: a track's times are scaled")
	}
	if !sound {
		r.audio = mkvTrack{number: -1}
	}
	r.shift = map[int64]int64{}
	for _, t := range []mkvTrack{r.video, r.audio} {
		// As ffmpeg's av_rescale_q, to the nearest tick.
		r.shift[t.number] = floorDiv(2*t.codecDelay*r.ticks+1_000_000_000, 2_000_000_000)
	}
	if sound {
		r.rate, r.frame = int64(r.audio.rate), 1536
		if audioCodec == "aac" {
			r.frame = 1024
			if r.audio.outRate == 2*r.audio.rate {
				r.rate, r.frame = int64(r.audio.outRate), 2048
			}
		}
		if r.rate <= 0 || float64(r.rate) != max(r.audio.rate, r.audio.outRate) {
			return nil, fmt.Errorf("mkv: sound at %g Hz", r.audio.rate)
		}
	}
	if h.cues == nil {
		return nil, errors.New("mkv: no Cues index")
	}
	if r.cues, err = h.cuePoints(r.video.number); err != nil {
		return nil, err
	}
	r.keys = make([]int64, len(r.cues))
	for i, c := range r.cues {
		r.keys[i] = c.time * scale / 1000
	}
	r.first = h.firstCluster
	if r.first < 0 {
		r.first = r.cues[0].pos
	}
	if err := r.probe(f); err != nil {
		return nil, err
	}
	return r, nil
}

// useDelay takes how far the video reorders from ffmpeg's init segment for
// the file, whose edit list starts the video at the first frame's
// composition offset, mediaTime in scale: delay frames. ffmpeg has it from
// the stream's own header, which the file's opening frames can understate
// when its B-frames start later.
func (r *mkvReader) useDelay(mediaTime, scale int64) {
	frame := float64(r.video.defaultDur) / 1e9
	if frame <= 0 && r.lastDur > 0 {
		frame = float64(r.lastDur) / float64(r.ticks)
	}
	if frame <= 0 || scale <= 0 || mediaTime < 0 {
		return
	}
	r.delay = int(math.Round(float64(mediaTime) / float64(scale) / frame))
}

// probe reads the file's first frames: how far its video reorders, how
// long a frame is, and where its sound's grid is.
func (r *mkvReader) probe(f *os.File) error {
	var pts []int64
	var sound []mkvFrame
	keys := 0
	err := r.walk(f, r.first, func(fr mkvFrame) bool {
		if fr.track == r.video.number {
			if fr.key {
				keys++
			}
			pts = append(pts, fr.pts)
		} else if fr.lace == 0 {
			sound = append(sound, fr)
		}
		return (keys < 3 || (r.audio.number >= 0 && len(sound) < 64)) && len(pts) < 2000
	})
	if err != nil {
		return err
	}
	if len(pts) == 0 || (r.audio.number >= 0 && len(sound) == 0) {
		return errors.New("mkv: no frames")
	}
	for i := range pts {
		later := 0
		for _, p := range pts[:i] {
			if p > pts[i] {
				later++
			}
		}
		r.delay = max(r.delay, later)
	}
	r.lastDur = r.video.defaultDur * r.ticks / 1_000_000_000
	if r.lastDur <= 0 {
		sorted := slices.Sorted(slices.Values(pts))
		var gaps []int64
		for i := 1; i < len(sorted); i++ {
			gaps = append(gaps, sorted[i]-sorted[i-1])
		}
		if len(gaps) > 0 {
			slices.Sort(gaps)
			r.lastDur = gaps[len(gaps)/2]
		}
	}
	if len(sound) == 0 {
		return nil
	}
	// The grid's phase: every value that puts each of the first frames
	// within what its time rounds from, counting frames from the first.
	n := int64(0)
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	prev := sound[0].pts
	for i, fr := range sound {
		if i > 0 {
			n += max(1, int64(sound[i-1].laced))
			if step := r.nearestFrames(fr.pts - prev); step != max(1, int64(sound[i-1].laced)) {
				// A gap: the grid starts again here, so stop.
				break
			}
		}
		a, b := r.rounds(fr.pts)
		lo, hi = max(lo, a-n*r.frame), min(hi, b-n*r.frame)
		prev = fr.pts
	}
	if lo > hi {
		lo, hi = r.rounds(sound[0].pts)
	}
	r.phase = floorDiv(lo+hi, 2)
	return nil
}

// nearestFrames is how many sound frames d timestamps is closest to.
func (r *mkvReader) nearestFrames(d int64) int64 {
	return floorDiv(2*d*r.rate+r.frame*r.ticks, 2*r.frame*r.ticks)
}

// rounds is the range of sample times that round to timestamp ts, as
// ffmpeg's av_rescale_delta has it.
func (r *mkvReader) rounds(ts int64) (int64, int64) {
	a := floorDiv((2*ts-1)*r.rate, r.ticks) >> 1
	b := (ceilDiv((2*ts+1)*r.rate, r.ticks) + 1) >> 1
	return a, b
}

// soundAt is the sample time of a sound block at timestamp ts: the grid
// point nearest it, kept within what ts rounds from.
func (r *mkvReader) soundAt(ts int64) int64 {
	a, b := r.rounds(ts)
	grid := r.phase + floorDiv(2*(ts*r.rate-r.phase*r.ticks)+r.frame*r.ticks, 2*r.frame*r.ticks)*r.frame
	return min(max(grid, a), b)
}

func (r *mkvReader) scales() (int64, int64) { return r.ticks, r.rate }

func (r *mkvReader) keyframes() []int64 { return r.keys }

// fragments reads the clusters from keyframe a's (and the one before it,
// for the decode times) up to keyframe b's, and the sound past it.
func (r *mkvReader) fragments(a, b int) ([]pkgFragment, error) {
	f, err := OpenShared(r.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	for back := 1; ; back++ {
		frags, short, err := r.fragmentsFrom(f, a, b, back)
		if err != nil || !short || a-back <= 0 {
			return frags, err
		}
	}
}

// mkvVideo is a video frame read for a segment, with its decode time.
type mkvVideo struct {
	mkvFrame
	dts int64
	// known is false for the first frames of a walk, whose decode times
	// are worked out once the frames after them are read.
	known bool
}

// fragmentsFrom is fragments, its walk starting back keyframes before a.
// short is set when too few frames came before keyframe a for its decode
// times, so the walk should start further back.
func (r *mkvReader) fragmentsFrom(f *os.File, a, b, back int) (frags []pkgFragment, short bool, err error) {
	start := r.first
	if a-back >= 0 {
		start = r.cues[a-back].pos
	}
	if a == 0 {
		start = r.first
	}
	var video []mkvVideo
	var sound []pkgSample
	top := make([]int64, 0, r.delay+1) // the latest presentation times, ascending
	begin, end := -1, -1
	endTime := int64(math.MaxInt64)
	if b < len(r.cues) {
		endTime = r.cues[b].time
	}
	// The walk goes on past keyframe b for the sound up to it, but not
	// more than half a minute of the file.
	stop := int64(math.MaxInt64)
	if endTime < math.MaxInt64-30*r.ticks {
		stop = endTime + 30*r.ticks
		if e := r.soundEnd.Load(); e > 0 && e < endTime {
			// No sound lies past it: only what is stored a little late.
			stop = endTime + 2*r.ticks
		}
	}
	soundDone := r.audio.number < 0
	lastSound := int64(math.MinInt64)
	var laced error
	err = r.walk(f, start, func(fr mkvFrame) bool {
		if fr.track == r.video.number {
			if fr.laced > 0 {
				laced = errors.New("mkv: laced video")
				return false
			}
			v := mkvVideo{mkvFrame: fr}
			i, _ := slices.BinarySearch(top, fr.pts)
			top = slices.Insert(top, i, fr.pts)
			if len(top) > r.delay+1 {
				top = slices.Delete(top, 0, 1)
			}
			if len(top) == r.delay+1 {
				v.dts, v.known = top[0], true
			}
			if fr.key && begin < 0 && fr.pts == r.cues[a].time {
				begin = len(video)
			}
			if fr.key && begin >= 0 && end < 0 && fr.pts == endTime {
				end = len(video)
			}
			video = append(video, v)
		} else {
			t := r.soundAt(fr.pts) + int64(fr.lace)*r.frame
			if end >= 0 && t*r.ticks >= video[end].dts*r.rate {
				soundDone = true
			}
			lastSound = max(lastSound, fr.pts)
			sound = append(sound, pkgSample{dts: t, size: fr.size, off: fr.off, sync: true})
		}
		return (end < 0 || !soundDone) && fr.pts < stop
	})
	if err == nil {
		err = laced
	}
	if err != nil {
		return nil, false, err
	}
	if end >= 0 && !soundDone && stop-endTime == 30*r.ticks {
		// Half a minute, or the rest of the file, without the sound past
		// keyframe b: it ends at the last sound seen, or before the walk.
		e := max(lastSound, r.cues[a].time) + 1
		for old := r.soundEnd.Load(); e > old && !r.soundEnd.CompareAndSwap(old, e); old = r.soundEnd.Load() {
		}
	}
	if begin < 0 || (b < len(r.cues) && end < 0) {
		return nil, false, fmt.Errorf("mkv: keyframe %d or %d is not where the Cues say", a, b)
	}
	if !video[begin].known && start != r.first {
		return nil, true, nil
	}
	r.firstTimes(video)
	if end < 0 {
		end = len(video)
	}
	return r.split(video, begin, end, sound, a), false, nil
}

// firstTimes gives the frames at the start of the file the decode times of
// the ones after them, mirrored: as many frames before the first
// presentation time as the reordering needs, spaced as the frames are.
func (r *mkvReader) firstTimes(video []mkvVideo) {
	n := 0
	for n < len(video) && !video[n].known {
		n++
	}
	if n == 0 {
		return
	}
	// The earliest presentation times, from enough frames to hold them.
	var window []int64
	for i := 0; i < len(video) && i < 4*(r.delay+1); i++ {
		window = append(window, video[i].pts)
	}
	slices.Sort(window)
	window = window[:min(len(window), r.delay+1)]
	for i := range n {
		j := min(r.delay-i, len(window)-1)
		video[i].dts = window[0] - (window[j] - window[0])
		video[i].known = true
	}
}

// split makes the fragments of video[begin:end], one a keyframe, each
// with the sound decoded from its first frame to the next fragment's.
func (r *mkvReader) split(video []mkvVideo, begin, end int, sound []pkgSample, a int) []pkgFragment {
	var frags []pkgFragment
	for i := begin; i < end; {
		j := i + 1
		for j < end && !video[j].key {
			j++
		}
		frag := pkgFragment{seq: uint32(a + len(frags) + 1), last: j == len(video)} //nolint:gosec // G115: keyframes are thousands
		if !frag.last {
			frag.next = video[j].dts
		}
		for k := i; k < j; k++ {
			v := video[k]
			dur := r.lastDur
			if k+1 < len(video) {
				dur = video[k+1].dts - v.dts
			} else if v.dur > 0 {
				dur = v.dur
			}
			frag.video = append(frag.video, pkgSample{dts: v.dts, dur: dur, cto: v.pts - v.dts, size: v.size, off: v.off, sync: v.key})
		}
		// The sound decoded from this fragment's first frame, from the
		// start of the file for the first; up to the next one's.
		for s, smp := range sound {
			if i > begin || a > 0 {
				if smp.dts*r.ticks < video[i].dts*r.rate {
					continue
				}
			}
			if j < len(video) && smp.dts*r.ticks >= video[j].dts*r.rate {
				break
			}
			smp.dur = r.frame
			if s+1 < len(sound) {
				smp.dur = sound[s+1].dts - smp.dts
			}
			frag.audio = append(frag.audio, smp)
		}
		frags = append(frags, frag)
		i = j
	}
	return frags
}

// mkvFrame is a frame of the video or sound track, as its block has it.
type mkvFrame struct {
	track int64
	// pts is the block's time; a laced frame's is the block's, and lace
	// says which of laced frames it is.
	pts         int64
	lace, laced int
	key         bool
	off         int64
	size        uint32
	// dur is the block's duration, 0 when it gives none.
	dur int64
}

// walk calls visit with every frame of the video and sound tracks, in the
// file's order, from the cluster at from to the end of the clusters or
// until visit returns false.
func (r *mkvReader) walk(f *os.File, from int64, visit func(mkvFrame) bool) error {
	c := newFileCursor(f)
	pos := from
	for {
		if err := c.seek(pos); err != nil {
			return err
		}
		e, err := readElem(c)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if e.id != mkvCluster {
			if e.size < 0 {
				return nil
			}
			pos = e.dataStart + e.size
			continue
		}
		next, more, err := r.cluster(c, e, visit)
		if err != nil || !more {
			return err
		}
		pos = next
	}
}

// mkvTopLevel are the elements that end a cluster of unknown size.
var mkvTopLevel = []int64{mkvCluster, mkvCues, mkvTags, mkvChapters, mkvAttachments, mkvSeekHead, mkvInfo, mkvTracks}

// cluster reads a cluster's blocks; next is where the element after it
// starts, and more is false when visit stopped or the file ended.
func (r *mkvReader) cluster(c *fileCursor, cl mkvElem, visit func(mkvFrame) bool) (next int64, more bool, err error) {
	end := int64(-1)
	if cl.size >= 0 {
		end = cl.dataStart + cl.size
	}
	var base int64
	for {
		at := c.pos
		if end >= 0 && at >= end {
			return end, true, nil
		}
		e, err := readElem(c)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, false, nil
		}
		if err != nil {
			return 0, false, err
		}
		if end < 0 && slices.Contains(mkvTopLevel, e.id) {
			return at, true, nil
		}
		if e.size < 0 {
			return 0, false, errors.New("mkv: a cluster's element of unknown size")
		}
		var frames []mkvFrame
		switch e.id {
		case mkvClusterTimestamp:
			b := make([]byte, e.size)
			if _, err := io.ReadFull(c, b); err != nil {
				return 0, false, err
			}
			base = mkvUint(b)
		case mkvSimpleBlock:
			var flags byte
			if frames, flags, err = r.block(c, e, base); err != nil {
				return 0, false, err
			}
			for i := range frames {
				frames[i].key = flags&0x80 != 0
			}
		case mkvBlockGroup:
			if frames, err = r.blockGroup(c, e, base); err != nil {
				return 0, false, err
			}
		}
		for _, fr := range frames {
			if !visit(fr) {
				return 0, false, nil
			}
		}
		if err := c.seek(e.dataStart + e.size); err != nil {
			return 0, false, err
		}
	}
}

// blockGroup reads a BlockGroup's block: a keyframe when it refers to no
// other, with the group's duration.
func (r *mkvReader) blockGroup(c *fileCursor, g mkvElem, base int64) ([]mkvFrame, error) {
	var frames []mkvFrame
	var dur int64
	key := true
	for c.pos < g.dataStart+g.size {
		e, err := readElem(c)
		if err != nil {
			return nil, err
		}
		if e.size < 0 {
			return nil, errors.New("mkv: a block group's element of unknown size")
		}
		switch e.id {
		case mkvBlock:
			if frames, _, err = r.block(c, e, base); err != nil {
				return nil, err
			}
		case mkvBlockDuration, mkvReferenceBlock:
			b := make([]byte, e.size)
			if _, err := io.ReadFull(c, b); err != nil {
				return nil, err
			}
			if e.id == mkvBlockDuration {
				dur = mkvUint(b)
			} else {
				key = false
			}
		}
		if err := c.seek(e.dataStart + e.size); err != nil {
			return nil, err
		}
	}
	for i := range frames {
		frames[i].key, frames[i].dur = key, dur
	}
	return frames, nil
}

// block reads a block's header: its frames when it is of the video or
// sound track, and its flags.
func (r *mkvReader) block(c *fileCursor, e mkvElem, base int64) ([]mkvFrame, byte, error) {
	track, _, err := readVint(c, false)
	if err != nil {
		return nil, 0, err
	}
	var head [3]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return nil, 0, err
	}
	if track != r.video.number && track != r.audio.number {
		return nil, 0, nil
	}
	pts := base + int64(int16(binary.BigEndian.Uint16(head[:2]))) - r.shift[track] //nolint:gosec // G115: a signed 16-bit offset
	flags := head[2]
	sizes, err := laceSizes(c, flags, e.dataStart+e.size)
	if err != nil {
		return nil, 0, err
	}
	frames := make([]mkvFrame, len(sizes))
	off := c.pos
	for i, n := range sizes {
		laced := 0
		if len(sizes) > 1 {
			laced = len(sizes)
		}
		frames[i] = mkvFrame{track: track, pts: pts, lace: i, laced: laced, off: off, size: uint32(n)} //nolint:gosec // G115: a block is under 4 GB
		off += n
	}
	return frames, flags, nil
}

// laceSizes reads a block's lacing: the size of each frame in it, the
// whole rest of the block when it is not laced.
func laceSizes(c *fileCursor, flags byte, end int64) ([]int64, error) {
	lacing := flags >> 1 & 3
	if lacing == 0 {
		return []int64{end - c.pos}, nil
	}
	b, err := c.r.ReadByte()
	if err != nil {
		return nil, err
	}
	c.pos++
	count := int(b) + 1
	sizes := make([]int64, 0, count)
	switch lacing {
	case 1: // Xiph
		for range count - 1 {
			var n int64
			for {
				x, err := c.r.ReadByte()
				if err != nil {
					return nil, err
				}
				c.pos++
				n += int64(x)
				if x != 255 {
					break
				}
			}
			sizes = append(sizes, n)
		}
	case 3: // EBML
		first, _, err := readVint(c, false)
		if err != nil {
			return nil, err
		}
		sizes = append(sizes, first)
		for range count - 2 {
			v, n, err := readVint(c, false)
			if err != nil {
				return nil, err
			}
			sizes = append(sizes, sizes[len(sizes)-1]+v-(int64(1)<<(7*n-1)-1))
		}
	case 2: // fixed
		each := (end - c.pos) / int64(count)
		for range count - 1 {
			sizes = append(sizes, each)
		}
	}
	var sum int64
	for _, n := range sizes {
		sum += n
	}
	last := end - c.pos - sum
	if last < 0 || slices.ContainsFunc(sizes, func(n int64) bool { return n < 0 }) {
		return nil, errors.New("mkv: lacing larger than its block")
	}
	return append(sizes, last), nil
}

// fileCursor reads a file through a buffer, knowing where it is, and
// seeks within the buffer when it can.
type fileCursor struct {
	f   *os.File
	r   *bufio.Reader
	pos int64
}

func newFileCursor(f *os.File) *fileCursor {
	return &fileCursor{f: f, r: bufio.NewReaderSize(f, 32<<10), pos: -1}
}

func (c *fileCursor) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.pos += int64(n)
	return n, err
}

// Seek is for readElem, which asks where it is.
func (c *fileCursor) Seek(off int64, whence int) (int64, error) {
	if whence != io.SeekCurrent || off != 0 {
		return 0, errors.New("fileCursor: only where it is")
	}
	return c.pos, nil
}

func (c *fileCursor) seek(to int64) error {
	if d := to - c.pos; c.pos >= 0 && d >= 0 && d <= int64(c.r.Buffered()) {
		n, err := c.r.Discard(int(d))
		c.pos += int64(n)
		return err
	}
	if _, err := c.f.Seek(to, io.SeekStart); err != nil {
		return err
	}
	c.r.Reset(c.f)
	c.pos = to
	return nil
}

// floorDiv is a/b rounded down, for b > 0.
func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}
