package playback

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"slices"
	"sort"
	"time"
)

// A media segment is laid out before it is sent: the boxes the server
// writes itself (moofs with their decode times made absolute, or cut, or
// cut down to one track), and the spans of sample bytes it sends from the
// files that hold them, as they are. The server reads a piece's moofs, a
// few kilobytes, and never its samples: a segment of a 4K film is 50 to
// 70 MB every six seconds, and read into memory to be joined, cut and sent,
// a few of them took a server from 200 MB to 800 (2026-12-15). Sent from a
// layout, the samples go from the files to the connection with sendfile.

// span is a stretch of one source's bytes, sent as they are, or of mem,
// bytes the server holds itself: the few frames of sound a piece takes
// from another copy of the piece before it (pieceJoin).
type span struct {
	src    int // which of the layout's sources
	off, n int64
	mem    []byte
}

// layoutBox is one top-level box as it is sent: head, the bytes the server
// writes, then the spans of its body that are sent as they are. A moof is
// all head; an mdat is its header and spans.
type layoutBox struct {
	head []byte
	data []span
}

func (x layoutBox) typ() string {
	if len(x.head) < 8 {
		return ""
	}
	return string(x.head[4:8])
}

// dataLen is how many bytes the box's spans hold.
func (x layoutBox) dataLen() int64 {
	n := int64(0)
	for _, s := range x.data {
		n += s.n
	}
	return n
}

// segLayout is a media segment's top-level boxes, in order.
type segLayout []layoutBox

// walkBoxes calls fn for each top-level box of the size bytes in r: its
// type, where it starts, its header's length and its whole length. Only
// the headers are read.
func walkBoxes(r io.ReaderAt, size int64, fn func(typ string, at, head, n int64) error) error {
	var h [16]byte
	for at := int64(0); at < size; {
		if size-at < 8 {
			return errors.New("mp4: truncated box header")
		}
		if _, err := r.ReadAt(h[:8], at); err != nil {
			return err
		}
		n := int64(binary.BigEndian.Uint32(h[:4]))
		head := int64(8)
		switch n {
		case 1:
			if size-at < 16 {
				return errors.New("mp4: truncated large box header")
			}
			if _, err := r.ReadAt(h[8:16], at+8); err != nil {
				return err
			}
			n, head = int64(binary.BigEndian.Uint64(h[8:16])), 16 //nolint:gosec // G115: box sizes in a segment file fit
		case 0:
			n = size - at
		}
		if n < head || n > size-at {
			return errors.New("mp4: box runs past its file")
		}
		if err := fn(string(h[4:8]), at, head, n); err != nil {
			return err
		}
		at += n
	}
	return nil
}

// readLayout lays out the media segment in r, size bytes long, as source
// src: each moof read whole, and every other box as its header and a span
// of its body.
func readLayout(r io.ReaderAt, size int64, src int) (segLayout, error) {
	var l segLayout
	err := walkBoxes(r, size, func(typ string, at, head, n int64) error {
		read := head
		if typ == "moof" {
			read = n
		}
		x := layoutBox{head: make([]byte, read)}
		if _, err := r.ReadAt(x.head, at); err != nil {
			return err
		}
		if n > read {
			x.data = []span{{src: src, off: at + read, n: n - read}}
		}
		l = append(l, x)
		return nil
	})
	return l, err
}

// memLayout lays out a segment held in b, as source 0. Its heads are
// copies: changing them leaves b as it was.
func memLayout(b []byte) (segLayout, error) {
	return readLayout(bytes.NewReader(b), int64(len(b)), 0)
}

// patch gives the segment absolute decode times, as a run's pieces need to
// fit one playlist: styp and sidx boxes are dropped (their times are the
// run's), and every tfdt moves by its track's offset in init. Fragments use
// default-base-is-moof, so nothing before a moof is referenced by offset.
// The moofs are changed in place.
func (l segLayout) patch(init fmp4Init) (segLayout, error) {
	out := l[:0]
	for _, x := range l {
		switch x.typ() {
		case "styp", "sidx":
			continue
		case "moof":
			if err := patchMoof(x.head, init); err != nil {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// fragmentAt reads boxes i and i+1 as a moof and its mdat: a buffer of the
// moof and the mdat's header, and the two boxes in it. The mdat's body is
// not in the buffer; it runs past its end, as long as its spans, so that
// sample positions read from the moof are positions in that body.
func (l segLayout) fragmentAt(i int) (b []byte, moof, mdat mp4Box, ok bool) {
	if i+1 >= len(l) || l[i].typ() != "moof" || l[i+1].typ() != "mdat" {
		return nil, moof, mdat, false
	}
	b = append(slices.Clip(l[i].head), l[i+1].head...)
	top, err := mp4Boxes(b, 0, len(l[i].head))
	if err != nil || len(top) != 1 {
		return nil, moof, mdat, false
	}
	at := len(l[i].head)
	mdat = mp4Box{typ: "mdat", start: at, body: at + len(l[i+1].head)}
	mdat.end = mdat.body + int(l[i+1].dataLen())
	return b, top[0], mdat, true
}

// fit cuts every fragment whose mdat is larger than maxBytes into fragments
// of at most every and about maxBytes/2, timed by the video track (see
// cutFragment). The layout is returned as it was when nothing is that
// large, and when one such fragment can't be cut: it still plays where it
// played before.
func (l segLayout) fit(init fmp4Init, maxBytes int, every time.Duration) segLayout {
	if !l.hasLarge(maxBytes) {
		return l
	}
	out := make(segLayout, 0, len(l)*4)
	for i := 0; i < len(l); i++ {
		if b, moof, mdat, ok := l.fragmentAt(i); ok && mdat.end-mdat.body > maxBytes {
			cut, err := cutFragment(b, moof, mdat, l[i+1].data, init, every, maxBytes/2)
			if err != nil {
				return l
			}
			out = append(out, cut...)
			i++
			continue
		}
		out = append(out, l[i])
	}
	return out
}

// hasLarge reports whether an mdat holds more than maxBytes.
func (l segLayout) hasLarge(maxBytes int) bool {
	for _, x := range l {
		if x.typ() == "mdat" && x.dataLen() > int64(maxBytes) {
			return true
		}
	}
	return false
}

// track returns the segment with only track id's samples (splitMoof). Every
// moof must be followed by its mdat, as ffmpeg writes them.
func (l segLayout) track(id uint32) (segLayout, error) {
	out := make(segLayout, 0, len(l))
	for i := 0; i < len(l); i++ {
		switch l[i].typ() {
		case "moof":
			b, moof, mdat, ok := l.fragmentAt(i)
			if !ok {
				return nil, errors.New("mp4: moof without its mdat")
			}
			frag, err := splitMoof(b, moof, mdat, id)
			if err != nil {
				return nil, err
			}
			if frag != nil {
				out = append(out, frag.layout(l[i+1].data, mdat.body)...)
			}
			i++
		case "mdat":
			return nil, errors.New("mp4: mdat without a moof")
		default:
			out = append(out, l[i])
		}
	}
	return out, nil
}

// size is how many bytes the segment is.
func (l segLayout) size() int64 {
	n := int64(0)
	for _, x := range l {
		n += int64(len(x.head)) + x.dataLen()
	}
	return n
}

// appendSpans appends to dst the spans of data that hold n bytes from
// position from of what data holds, joining a span to the one before it
// where they meet.
func appendSpans(dst, data []span, from, n int64) []span {
	for _, s := range data {
		if n == 0 {
			break
		}
		if from >= s.n {
			from -= s.n
			continue
		}
		take := min(s.n-from, n)
		switch k := len(dst) - 1; {
		case s.mem != nil:
			dst = append(dst, span{mem: s.mem[s.off+from : s.off+from+take], n: take})
		case k >= 0 && dst[k].mem == nil && dst[k].src == s.src && dst[k].off+dst[k].n == s.off+from:
			dst[k].n += take
		default:
			dst = append(dst, span{src: s.src, off: s.off + from, n: take})
		}
		from, n = 0, n-take
	}
	return dst
}

// mdatHeader is the 8-byte header of an mdat holding n bytes.
func mdatHeader(n int) []byte {
	return append(binary.BigEndian.AppendUint32(make([]byte, 0, 8), uint32(8+n)), "mdat"...) //nolint:gosec // G115: a segment's mdat is far below 4 GB
}

// layoutReader reads a layout's bytes from its sources: what OpenSegment
// serves, with ranges, and what bytes() copies.
type layoutReader struct {
	l     segLayout
	srcs  []io.ReaderAt
	at    []int64 // where each box starts
	total int64
}

func newLayoutReader(l segLayout, srcs []io.ReaderAt) *layoutReader {
	r := &layoutReader{l: l, srcs: srcs, at: make([]int64, len(l))}
	for i, x := range l {
		r.at[i] = r.total
		r.total += int64(len(x.head)) + x.dataLen()
	}
	return r
}

func (r *layoutReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("layout: negative offset")
	}
	n := 0
	i := sort.Search(len(r.at), func(i int) bool { return r.at[i] > off }) - 1
	for ; i >= 0 && i < len(r.l) && n < len(p); i++ {
		x, pos := r.l[i], off+int64(n)-r.at[i]
		if pos < int64(len(x.head)) {
			n += copy(p[n:], x.head[pos:])
			pos = int64(len(x.head))
		}
		pos -= int64(len(x.head))
		for _, s := range x.data {
			if n == len(p) {
				break
			}
			if pos >= s.n {
				pos -= s.n
				continue
			}
			want := min(int64(len(p)-n), s.n-pos)
			if s.mem != nil {
				n += copy(p[n:n+int(want)], s.mem[s.off+pos:])
				pos = 0
				continue
			}
			got, err := r.srcs[s.src].ReadAt(p[n:n+int(want)], s.off+pos)
			n += got
			if err != nil && (!errors.Is(err, io.EOF) || int64(got) < want) {
				if errors.Is(err, io.EOF) {
					err = io.ErrUnexpectedEOF
				}
				return n, err
			}
			pos = 0
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// bytes copies the layout's bytes from its sources into one buffer of its
// size.
func (l segLayout) bytes(srcs []io.ReaderAt) ([]byte, error) {
	r := newLayoutReader(l, srcs)
	b := make([]byte, r.total)
	if _, err := r.ReadAt(b, 0); err != nil {
		return nil, err
	}
	return b, nil
}

// writeTo sends the layout to w, each span straight from its file: an
// io.LimitedReader over an *os.File is what a connection's ReadFrom sends
// with sendfile, through the ResponseWriters that pass ReadFrom on.
func (l segLayout) writeTo(w io.Writer, files []*os.File) (int64, error) {
	total := int64(0)
	for _, x := range l {
		n, err := w.Write(x.head)
		total += int64(n)
		if err != nil {
			return total, err
		}
		for _, s := range x.data {
			if s.mem != nil {
				n, err := w.Write(s.mem[s.off : s.off+s.n])
				total += int64(n)
				if err != nil {
					return total, err
				}
				continue
			}
			f := files[s.src]
			if _, err := f.Seek(s.off, io.SeekStart); err != nil {
				return total, err
			}
			n, err := io.Copy(w, &io.LimitedReader{R: f, N: s.n})
			total += n
			if err == nil && n < s.n {
				err = io.ErrUnexpectedEOF
			}
			if err != nil {
				return total, err
			}
		}
	}
	return total, nil
}

// Body is a file the server sends: bytes it made, or a media segment laid
// out over the files that hold its samples, sent from them. Close it once
// sent: a segment's files stay open, and its pieces kept, until then.
type Body struct {
	b     []byte
	l     segLayout
	files []*os.File
	done  func()
}

// BytesBody is a Body of bytes the server made.
func BytesBody(b []byte) *Body { return &Body{b: b} }

// Len is how many bytes the body is.
func (b *Body) Len() int64 {
	if b.l != nil {
		return b.l.size()
	}
	return int64(len(b.b))
}

// WriteTo sends the body to w.
func (b *Body) WriteTo(w io.Writer) (int64, error) {
	if b.l != nil {
		return b.l.writeTo(w, b.files)
	}
	n, err := w.Write(b.b)
	return int64(n), err
}

// Bytes returns the body's bytes, read from its files when it is laid out
// over them.
func (b *Body) Bytes() ([]byte, error) {
	if b.l == nil {
		return b.b, nil
	}
	srcs := make([]io.ReaderAt, len(b.files))
	for i, f := range b.files {
		srcs[i] = f
	}
	return b.l.bytes(srcs)
}

// Close lets the body's files go.
func (b *Body) Close() error {
	var errs []error
	for _, f := range b.files {
		errs = append(errs, f.Close())
	}
	b.files = nil
	if b.done != nil {
		b.done()
		b.done = nil
	}
	return errors.Join(errs...)
}
