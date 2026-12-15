package playback

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
)

// An MP4, MOV or M4V file's samples, read from the sample tables in its
// moov, for the packager (package.go). The tables are kept as the file
// stores them, run-lengths and all, a few bytes a sample; a cursor walks
// them, and a mark every mp4MarkEvery samples lets it start anywhere.

// mp4MarkEvery is how many samples apart a track's cursor marks are.
const mp4MarkEvery = 512

// mp4Run is a run of samples sharing a value: a duration (stts) or a
// composition offset (ctts).
type mp4Run struct {
	n uint32
	v int64
}

// mp4ChunkRun says how many samples each chunk holds, from chunk first
// (counted from 0) to the next run's.
type mp4ChunkRun struct {
	first, per int
}

// mp4Table is one track's sample tables.
type mp4Table struct {
	id      uint32
	stream  int    // ffmpeg's index for the track: its place among the traks
	handler string // vide, soun
	// entry is the first sample description's type: avc1, mp4a, ac-3…
	entry string
	// entries is how many sample descriptions the track has.
	entries   int
	timescale uint32
	count     int
	sizes     []uint32 // nil when every sample is size bytes
	size      uint32
	stts      []mp4Run
	ctts      []mp4Run
	stsc      []mp4ChunkRun
	chunks    []int64
	sync      []int // the sync samples, counted from 0; nil when all are
	// shift is added to every time, in the track's timescale: the edit
	// list's empty edit less its media time, as ffmpeg applies them.
	shift int64
	// editEnd is the media time where the edit list ends the track;
	// math.MaxInt64 when it plays the track to its end.
	editEnd int64
	marks   []mp4Cursor
}

// mp4Cursor is a place in a track's tables: sample i, its decode time
// (before shift) and where its bytes are.
type mp4Cursor struct {
	i              int
	dts            int64
	stts, sttsLeft int
	ctts, cttsLeft int
	stsc           int
	chunk, inChunk int
	off            int64
}

// mp4Sample is one sample as the tables give it, times in the track's
// timescale with the shift applied.
type mp4Sample struct {
	dts, pts int64
	dur      int64
	size     uint32
	off      int64
	sync     bool
}

// readMP4 reads the tracks of the MP4 in r, size bytes long. A file whose
// samples are in fragments (moof), or whose tables it can't follow, is an
// error: the packager leaves it to ffmpeg.
func readMP4(r io.ReaderAt, size int64) ([]*mp4Table, error) {
	var at, n int64 = -1, 0
	err := walkBoxes(r, size, func(typ string, a, _, l int64) error {
		switch typ {
		case "moov":
			at, n = a, l
		case "moof":
			return errors.New("mp4: fragmented")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if at < 0 {
		return nil, errors.New("mp4: no moov")
	}
	if n > 256<<20 {
		return nil, errors.New("mp4: moov too large")
	}
	b := make([]byte, n)
	if _, err := r.ReadAt(b, at); err != nil {
		return nil, err
	}
	top, err := mp4Boxes(b, 0, len(b))
	if err != nil || len(top) != 1 {
		return nil, errors.New("mp4: unreadable moov")
	}
	moov := top[0]
	kids, err := mp4Boxes(b, moov.body, moov.end)
	if err != nil {
		return nil, err
	}
	movieScale := uint32(0)
	if mvhd, ok := childBox(b, moov, "mvhd"); ok && mvhd.end-mvhd.body >= 20 {
		if b[mvhd.body] == 1 && mvhd.end-mvhd.body >= 24 {
			movieScale = binary.BigEndian.Uint32(b[mvhd.body+20:])
		} else {
			movieScale = binary.BigEndian.Uint32(b[mvhd.body+12:])
		}
	}
	var out []*mp4Table
	stream := 0
	cover := false
	for _, k := range kids {
		if k.typ == "mvex" {
			return nil, errors.New("mp4: fragmented")
		}
		// ffmpeg makes a stream of cover art where it reads it, which
		// would number the tracks after it differently.
		if (k.typ == "udta" || k.typ == "meta") && bytes.Contains(b[k.body:k.end], []byte("covr")) {
			cover = true
		}
		if k.typ != "trak" {
			continue
		}
		if cover {
			return nil, errors.New("mp4: cover art before a track")
		}
		t, err := readTrak(b, k, movieScale)
		if err != nil {
			return nil, err
		}
		if t != nil {
			t.stream = stream
			out = append(out, t)
		}
		stream++
	}
	return out, nil
}

// readTrak reads one trak's tables; nil for a track that is neither video
// nor sound.
func readTrak(b []byte, trak mp4Box, movieScale uint32) (*mp4Table, error) {
	t := &mp4Table{}
	id, ok := trakID(b, trak)
	if !ok {
		return nil, errors.New("mp4: trak without tkhd")
	}
	t.id = id
	mdia, ok := childBox(b, trak, "mdia")
	if !ok {
		return nil, errors.New("mp4: trak without mdia")
	}
	if hdlr, ok := childBox(b, mdia, "hdlr"); ok && hdlr.end-hdlr.body >= 12 {
		t.handler = string(b[hdlr.body+8 : hdlr.body+12])
	}
	if t.handler != "vide" && t.handler != "soun" {
		return nil, nil
	}
	mdhd, ok := childBox(b, mdia, "mdhd")
	if !ok || mdhd.end-mdhd.body < 24 {
		return nil, errors.New("mp4: trak without mdhd")
	}
	if b[mdhd.body] == 1 {
		if mdhd.end-mdhd.body < 32 {
			return nil, errors.New("mp4: short mdhd")
		}
		t.timescale = binary.BigEndian.Uint32(b[mdhd.body+20:])
	} else {
		t.timescale = binary.BigEndian.Uint32(b[mdhd.body+12:])
	}
	if t.timescale == 0 {
		return nil, errors.New("mp4: no timescale")
	}
	minf, ok := childBox(b, mdia, "minf")
	if !ok {
		return nil, errors.New("mp4: trak without minf")
	}
	stbl, ok := childBox(b, minf, "stbl")
	if !ok {
		return nil, errors.New("mp4: trak without stbl")
	}
	full := func(typ string, entry int) ([]byte, int, bool) {
		x, ok := childBox(b, stbl, typ)
		if !ok || x.end-x.body < 8 {
			return nil, 0, false
		}
		body := b[x.body:x.end]
		n := int(binary.BigEndian.Uint32(body[4:]))
		if entry > 0 && (n < 0 || len(body)-8 < n*entry) {
			return nil, 0, false
		}
		return body, n, true
	}
	if body, n, ok := full("stsd", 0); ok && n > 0 && len(body) >= 16 {
		t.entry, t.entries = string(body[12:16]), n
	}
	// stsz: one size, or one a sample.
	body, n, ok := full("stsz", 0)
	if !ok || len(body) < 12 {
		return nil, errors.New("mp4: no stsz")
	}
	t.size = binary.BigEndian.Uint32(body[4:])
	t.count = int(binary.BigEndian.Uint32(body[8:]))
	_ = n
	if t.size == 0 {
		if len(body)-12 < t.count*4 {
			return nil, errors.New("mp4: short stsz")
		}
		t.sizes = make([]uint32, t.count)
		for i := range t.sizes {
			t.sizes[i] = binary.BigEndian.Uint32(body[12+4*i:])
		}
	}
	if t.count == 0 {
		return nil, errors.New("mp4: empty track")
	}
	// stts: durations.
	body, n, ok = full("stts", 8)
	if !ok {
		return nil, errors.New("mp4: no stts")
	}
	total := 0
	for i := range n {
		r := mp4Run{n: binary.BigEndian.Uint32(body[8+8*i:]), v: int64(binary.BigEndian.Uint32(body[12+8*i:]))}
		if r.n > 0 {
			t.stts = append(t.stts, r)
			total += int(r.n)
		}
	}
	if total < t.count {
		return nil, errors.New("mp4: stts covers too few samples")
	}
	// ctts: composition offsets, signed in version 1 and as ffmpeg reads
	// version 0 too.
	if body, n, ok = full("ctts", 8); ok {
		for i := range n {
			r := mp4Run{n: binary.BigEndian.Uint32(body[8+8*i:]), v: int64(int32(binary.BigEndian.Uint32(body[12+8*i:])))} //nolint:gosec // G115: offsets are signed
			if r.n > 0 {
				t.ctts = append(t.ctts, r)
			}
		}
	}
	// stsc and the chunk offsets.
	body, n, ok = full("stsc", 12)
	if !ok || n == 0 {
		return nil, errors.New("mp4: no stsc")
	}
	for i := range n {
		first := int(binary.BigEndian.Uint32(body[8+12*i:])) - 1
		per := int(binary.BigEndian.Uint32(body[12+12*i:]))
		if first < 0 || per <= 0 || (len(t.stsc) > 0 && first <= t.stsc[len(t.stsc)-1].first) {
			return nil, errors.New("mp4: unreadable stsc")
		}
		t.stsc = append(t.stsc, mp4ChunkRun{first, per})
	}
	if body, n, ok = full("stco", 4); ok {
		t.chunks = make([]int64, n)
		for i := range n {
			t.chunks[i] = int64(binary.BigEndian.Uint32(body[8+4*i:]))
		}
	} else if body, n, ok = full("co64", 8); ok {
		t.chunks = make([]int64, n)
		for i := range n {
			t.chunks[i] = int64(binary.BigEndian.Uint64(body[8+8*i:])) //nolint:gosec // G115: file offsets fit
		}
	} else {
		return nil, errors.New("mp4: no chunk offsets")
	}
	if t.stsc[0].first != 0 || len(t.chunks) == 0 {
		return nil, errors.New("mp4: unreadable stsc")
	}
	// stss: sync samples; none listed means every sample is one.
	if body, n, ok = full("stss", 4); ok {
		t.sync = make([]int, n)
		for i := range n {
			t.sync[i] = int(binary.BigEndian.Uint32(body[8+4*i:])) - 1
			if t.sync[i] < 0 || t.sync[i] >= t.count || (i > 0 && t.sync[i] <= t.sync[i-1]) {
				return nil, errors.New("mp4: stss lists a sample out of order or out of the track")
			}
		}
	}
	if _, ok := childBox(b, stbl, "stz2"); ok {
		return nil, errors.New("mp4: compact sample sizes")
	}
	var err error
	if t.shift, t.editEnd, err = editShift(b, trak, movieScale, t.timescale); err != nil {
		return nil, err
	}
	return t, t.mark()
}

// editShift is how the trak's edit list moves its times, as ffmpeg applies
// it: an empty edit first delays the track, and the media time of the edit
// that follows is where it starts; end is the media time where that edit
// ends, math.MaxInt64 for none. Other edit lists are an error.
func editShift(b []byte, trak mp4Box, movieScale, timescale uint32) (shift, end int64, err error) {
	end = math.MaxInt64
	edts, ok := childBox(b, trak, "edts")
	if !ok {
		return 0, end, nil
	}
	elst, ok := childBox(b, edts, "elst")
	if !ok || elst.end-elst.body < 8 {
		return 0, end, nil
	}
	body := b[elst.body:elst.end]
	v := body[0]
	n := int(binary.BigEndian.Uint32(body[4:]))
	size := 12
	if v == 1 {
		size = 20
	}
	if len(body)-8 < n*size {
		return 0, end, errors.New("mp4: short elst")
	}
	// A movie time in the track's timescale, rounded as ffmpeg does.
	media := func(movie int64) int64 {
		return (movie*int64(timescale) + int64(movieScale)/2) / int64(movieScale)
	}
	edits := 0
	for i := range n {
		e := body[8+i*size:]
		var dur, at int64
		if v == 1 {
			dur, at = int64(binary.BigEndian.Uint64(e)), int64(binary.BigEndian.Uint64(e[8:])) //nolint:gosec // G115: edit times fit
		} else {
			dur, at = int64(binary.BigEndian.Uint32(e)), int64(int32(binary.BigEndian.Uint32(e[4:]))) //nolint:gosec // G115: media time is signed
		}
		rate := binary.BigEndian.Uint32(e[size-4:])
		switch {
		case at == -1 && edits == 0:
			if movieScale == 0 {
				return 0, end, errors.New("mp4: empty edit without a movie timescale")
			}
			shift += media(dur)
		case edits == 0 && rate == 1<<16:
			shift -= at
			if dur > 0 && movieScale > 0 {
				end = at + media(dur)
			}
			edits++
		default:
			return 0, end, fmt.Errorf("mp4: edit list of %d edits", n)
		}
	}
	return shift, end, nil
}

// start is the cursor at the track's first sample.
func (t *mp4Table) start() mp4Cursor {
	c := mp4Cursor{off: t.chunks[0]}
	if len(t.stts) > 0 {
		c.sttsLeft = int(t.stts[0].n)
	}
	if len(t.ctts) > 0 {
		c.cttsLeft = int(t.ctts[0].n)
	}
	return c
}

// sizeOf is sample i's size.
func (t *mp4Table) sizeOf(i int) uint32 {
	if t.sizes == nil {
		return t.size
	}
	return t.sizes[i]
}

// at is the sample under the cursor.
func (t *mp4Table) at(c mp4Cursor) mp4Sample {
	s := mp4Sample{dts: c.dts + t.shift, size: t.sizeOf(c.i), off: c.off}
	if c.stts < len(t.stts) {
		s.dur = t.stts[c.stts].v
	}
	s.pts = s.dts
	if c.ctts < len(t.ctts) {
		s.pts += t.ctts[c.ctts].v
	}
	s.sync = t.sync == nil
	if !s.sync {
		j := sort.SearchInts(t.sync, c.i)
		s.sync = j < len(t.sync) && t.sync[j] == c.i
	}
	return s
}

// next moves the cursor to the next sample; false past the last, or where
// the tables run out.
func (t *mp4Table) next(c *mp4Cursor) bool {
	if c.i+1 >= t.count {
		c.i = t.count
		return false
	}
	if c.stts < len(t.stts) {
		c.dts += t.stts[c.stts].v
		if c.sttsLeft--; c.sttsLeft == 0 {
			if c.stts++; c.stts < len(t.stts) {
				c.sttsLeft = int(t.stts[c.stts].n)
			}
		}
	}
	if c.ctts < len(t.ctts) {
		if c.cttsLeft--; c.cttsLeft == 0 {
			if c.ctts++; c.ctts < len(t.ctts) {
				c.cttsLeft = int(t.ctts[c.ctts].n)
			}
		}
	}
	c.off += int64(t.sizeOf(c.i))
	c.i++
	if c.inChunk++; c.inChunk == t.stsc[c.stsc].per {
		c.chunk++
		c.inChunk = 0
		if c.chunk >= len(t.chunks) {
			return false
		}
		if c.stsc+1 < len(t.stsc) && t.stsc[c.stsc+1].first == c.chunk {
			c.stsc++
		}
		c.off = t.chunks[c.chunk]
	}
	return true
}

// mark walks the track once, keeping the cursor every mp4MarkEvery samples.
func (t *mp4Table) mark() error {
	c := t.start()
	t.marks = make([]mp4Cursor, 0, t.count/mp4MarkEvery+1)
	for {
		if c.i%mp4MarkEvery == 0 {
			t.marks = append(t.marks, c)
		}
		if !t.next(&c) {
			break
		}
	}
	if c.i < t.count {
		return errors.New("mp4: the chunks hold fewer samples than stsz")
	}
	return nil
}

// lastPTS is the latest presentation time of the track's samples, in
// media time (before shift): one of its last frames, whatever their order.
func (t *mp4Table) lastPTS() int64 {
	latest := int64(math.MinInt64)
	for _, s := range t.samples(max(t.count-32, 0), t.count) {
		latest = max(latest, s.dts+s.cto-t.shift)
	}
	return latest
}

// cursor is the cursor at sample i.
func (t *mp4Table) cursor(i int) mp4Cursor {
	c := t.marks[min(i/mp4MarkEvery, len(t.marks)-1)]
	for c.i < i && t.next(&c) {
	}
	return c
}

// firstAt is the first sample whose decode time, shift applied, is at or
// after dts; t.count when none is.
func (t *mp4Table) firstAt(dts int64) int {
	m := sort.Search(len(t.marks), func(j int) bool { return t.marks[j].dts+t.shift >= dts })
	c := t.marks[max(m-1, 0)]
	for c.dts+t.shift < dts {
		if !t.next(&c) {
			return t.count
		}
	}
	return c.i
}

// mp4Reader is an MP4's copied picture and sound, for the packager.
// mp4Codecs are the codecs the packager copies, by sample description.
var mp4Codecs = map[string]string{
	"avc1": "h264", "avc3": "h264", "hvc1": "hevc", "hev1": "hevc", "dvh1": "hevc", "dvhe": "hevc",
	"mp4a": "aac", "ac-3": "ac3", "ec-3": "eac3",
}

type mp4Reader struct {
	v, a *mp4Table
	keys []int64
}

// openMP4Reader reads the file's tables: its first video track, and the
// sound track that is ffmpeg's stream audio, none when audio is -1.
func openMP4Reader(path string, audio int, videoCodec, audioCodec string) (*mp4Reader, error) {
	f, err := OpenShared(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	tables, err := readMP4(f, st.Size())
	if err != nil {
		return nil, err
	}
	r := &mp4Reader{}
	for _, t := range tables {
		switch {
		case t.handler == "vide" && r.v == nil:
			r.v = t
		case t.handler == "soun" && t.stream == audio:
			r.a = t
		}
	}
	if r.v == nil || (r.a == nil && audio >= 0) {
		return nil, fmt.Errorf("mp4: no video track, or stream %d is not sound", audio)
	}
	tracks := []*mp4Table{r.v}
	if r.a != nil {
		tracks = append(tracks, r.a)
	}
	if mp4Codecs[r.v.entry] != videoCodec || (r.a != nil && mp4Codecs[r.a.entry] != audioCodec) {
		return nil, fmt.Errorf("mp4: tracks of %s and %v, not %s and %s", r.v.entry, r.a, videoCodec, audioCodec)
	}
	for _, t := range tracks {
		for _, run := range t.ctts {
			if run.v < 0 {
				return nil, errors.New("mp4: negative composition offsets")
			}
		}
		if t.entries > 1 {
			// Its samples may change codec settings part way.
			return nil, errors.New("mp4: more than one sample description")
		}
		if t.lastPTS() >= t.editEnd {
			// ffmpeg leaves out the samples past the edit.
			return nil, errors.New("mp4: the edit list trims the end of a track")
		}
	}
	syncs := r.v.sync
	if syncs == nil {
		syncs = make([]int, r.v.count)
		for i := range syncs {
			syncs[i] = i
		}
		r.v.sync = syncs
	}
	r.keys = make([]int64, len(syncs))
	for j, i := range syncs {
		s := r.v.at(r.v.cursor(i))
		if j == 0 && s.pts < 0 {
			return nil, errors.New("mp4: the edit list trims the start of the video")
		}
		r.keys[j] = s.pts * 1_000_000 / int64(r.v.timescale)
	}
	return r, nil
}

func (r *mp4Reader) scales() (int64, int64) {
	if r.a == nil {
		return int64(r.v.timescale), 0
	}
	return int64(r.v.timescale), int64(r.a.timescale)
}

func (r *mp4Reader) keyframes() []int64 { return r.keys }

func (r *mp4Reader) video(a, b int) ([]pkgSample, error) {
	from, to := r.v.sync[a], r.v.count
	if b < len(r.v.sync) {
		to = r.v.sync[b]
	}
	return r.v.samples(from, to), nil
}

// fragments: a fragment a sync sample, with the sound whose decode time
// is from its first sample's to the next one's, in real time.
func (r *mp4Reader) fragments(a, b int) ([]pkgFragment, error) {
	vs, as := r.scales()
	// soundAt is the first sound sample decoded at or after video time v.
	soundAt := func(v int64) int { return r.a.firstAt(ceilDiv(v*as, vs)) }
	var out []pkgFragment
	for key := a; key < b; key++ {
		video, err := r.video(key, key+1)
		if err != nil {
			return nil, err
		}
		if len(video) == 0 {
			continue
		}
		f := pkgFragment{seq: uint32(key + 1), video: video, last: key+1 == len(r.keys)} //nolint:gosec // G115: keyframes are thousands
		if !f.last {
			f.next = r.v.at(r.v.cursor(r.v.sync[key+1])).dts
		}
		if r.a != nil {
			first, last := 0, r.a.count
			if key > 0 {
				first = soundAt(video[0].dts)
			}
			if !f.last {
				last = soundAt(f.next)
			}
			f.audio = r.a.samples(first, last)
		}
		out = append(out, f)
	}
	return out, nil
}

// samples returns samples from up to to.
func (t *mp4Table) samples(from, to int) []pkgSample {
	if from >= to {
		return nil
	}
	out := make([]pkgSample, 0, to-from)
	c := t.cursor(from)
	for c.i < to {
		s := t.at(c)
		out = append(out, pkgSample{dts: s.dts, dur: s.dur, cto: s.pts - s.dts, size: s.size, off: s.off, sync: s.sync})
		if !t.next(&c) {
			break
		}
	}
	return out
}

// ceilDiv is a/b rounded up, for b > 0.
func ceilDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) == (b < 0) {
		q++
	}
	return q
}
