package playback

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// What every stream the server sends keeps to, whichever app plays it.
// Each limit is the smallest one player is known to need, so a stream
// within all of them plays on every app; a new way of making or serving a
// stream keeps to these, and TestEveryStreamKeepsTheLimits checks each
// one the server has.
//
// fragmentMaxBytes: no fMP4 fragment (a moof and its mdat) holds more than
// this. A Samsung QN90D's player took a segment that was one 30 MB fragment
// of copied video, buffered it and never finished preparing; the same
// 32 MB as ten fragments of about 3 MB started at once. A larger fragment
// is cut into fragments of at most fragmentEvery of decode time, shorter
// where that would hold more than half of fragmentMaxBytes, and never
// shorter than fragmentShortest. A cut fragment may start between
// keyframes: its samples' flags say which are sync samples.
//
// audioFrameMaxBytes: no frame of converted sound (one sample of the audio
// track) is larger than this, and no lossless sound whose frames may be is
// copied. Android's FLAC decoder takes its input in buffers of 32 KiB and
// refuses a larger frame: a Google TV Streamer given FLAC 5.1 at ffmpeg's
// 4608-sample frames hit that every few frames in loud scenes, where one
// frame was 82 KB, and stopped. 1 KiB is left for the frame's headers.
const (
	fragmentMaxBytes   = 4 << 20
	fragmentEvery      = time.Second
	fragmentShortest   = 200 * time.Millisecond
	audioFrameMaxBytes = 32<<10 - 1<<10
)

// losslessFrameFits reports whether a lossless track of this codec and
// channel count can be copied: whether its largest frame, at the usual
// block size and 24-bit, fits audioFrameMaxBytes. A FLAC or ALAC frame is
// never larger than its samples uncompressed; codecs with short frames
// (TrueHD's are 1/1200 s) always fit.
func losslessFrameFits(codec string, channels int) bool {
	var block int
	switch codec {
	case "flac":
		block = 4608 // ffmpeg's at 44.1 and 48 kHz; libFLAC's is 4096
	case "alac":
		block = 4096
	default:
		return true
	}
	return block*max(channels, 1)*3 <= audioFrameMaxBytes
}

// FitSegment returns an fMP4 media segment with every fragment larger than
// fragmentMaxBytes cut to fit, read by its init segment; seg as it was when
// nothing is that large or either can't be read.
func FitSegment(seg, init []byte) []byte {
	if !hasLargeFragment(seg) {
		return seg
	}
	in, err := parseInit(init)
	if err != nil {
		return seg
	}
	return fitFragments(seg, in)
}

// fitFragments is FitSegment with the init segment read.
func fitFragments(seg []byte, in fmp4Init) []byte {
	return splitLargeFragments(seg, in, fragmentMaxBytes, fragmentEvery)
}

// appendFitted appends seg to dst as fitFragments returns it, cut straight
// into dst. seg must not be part of dst.
func appendFitted(dst, seg []byte, in fmp4Init) []byte {
	return appendSplit(dst, seg, in, fragmentMaxBytes, fragmentEvery)
}

// OpenSegment opens a file to serve, as OpenShared does. An fMP4 media
// segment with a fragment larger than fragmentMaxBytes comes back cut to
// fit by the init segment beside it (initFor), with the file's time and its
// new size; anything else, and a segment that fits, is the file itself.
// Only the box headers are read to tell. Every segment file the server
// serves is opened here.
func OpenSegment(path string) (io.ReadSeekCloser, os.FileInfo, error) {
	f, err := OpenShared(path)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	init := initFor(filepath.Base(path))
	if init == "" || !fileHasLargeFragment(f, st.Size()) {
		return f, st, nil
	}
	b := make([]byte, st.Size())
	_, err = io.ReadFull(io.NewSectionReader(f, 0, st.Size()), b)
	_ = f.Close()
	if err != nil {
		return nil, nil, err
	}
	if ib, err := readShared(filepath.Join(filepath.Dir(path), init)); err == nil {
		b = FitSegment(b, ib)
	}
	return nopSeekCloser{bytes.NewReader(b)}, fittedInfo{st, int64(len(b))}, nil
}

// initFor is the init segment beside an fMP4 media segment of this name, as
// the server's ffmpeg commands name them: "<rendition>-init.mp4" for
// "<rendition>-segment-…" (Live TV's adaptive renditions), else
// "init.mp4" (event plays' seg…, Live TV's segment-…). "" for a name that
// is no media segment.
func initFor(name string) string {
	if !strings.HasSuffix(name, ".m4s") {
		return ""
	}
	if i := strings.LastIndex(name, "segment-"); i > 0 {
		return name[:i] + "init.mp4"
	}
	return "init.mp4"
}

func readShared(path string) ([]byte, error) {
	f, err := OpenShared(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// hasLargeFragment reports whether a segment's top-level boxes hold an
// mdat larger than fragmentMaxBytes.
func hasLargeFragment(b []byte) bool {
	return fileHasLargeFragment(bytes.NewReader(b), int64(len(b)))
}

// fileHasLargeFragment is hasLargeFragment from box headers read at their
// offsets, without the media between them.
func fileHasLargeFragment(r io.ReaderAt, size int64) bool {
	var h [16]byte
	for at := int64(0); at+8 <= size; {
		if _, err := r.ReadAt(h[:8], at); err != nil {
			return false
		}
		n := int64(binary.BigEndian.Uint32(h[:4]))
		head := int64(8)
		switch n {
		case 1:
			if _, err := r.ReadAt(h[8:16], at+8); err != nil {
				return false
			}
			n, head = int64(binary.BigEndian.Uint64(h[8:16])), 16 //nolint:gosec // G115: box sizes in a segment file fit
		case 0:
			n = size - at
		}
		if n < head || at+n > size {
			return false
		}
		if string(h[4:8]) == "mdat" && n-head > fragmentMaxBytes {
			return true
		}
		at += n
	}
	return false
}

// checkLimits lists where an fMP4 media segment breaks the limits, read by
// its init segment: a fragment over fragmentMaxBytes that could be cut (it
// holds more than one video sample), and an audio sample over
// audioFrameMaxBytes. Empty when it keeps to them.
func checkLimits(seg, init []byte) []string {
	in, err := parseInit(init)
	if err != nil {
		return []string{"init segment: " + err.Error()}
	}
	top, err := mp4Boxes(seg, 0, len(seg))
	if err != nil {
		return []string{"segment: " + err.Error()}
	}
	var out []string
	for i := 0; i+1 < len(top); i++ {
		moof, mdat := top[i], top[i+1]
		if moof.typ != "moof" || mdat.typ != "mdat" {
			continue
		}
		kids, err := mp4Boxes(seg, moof.body, moof.end)
		if err != nil {
			return append(out, fmt.Sprintf("moof at %d: %v", moof.start, err))
		}
		videoSamples := 0
		for _, traf := range kids {
			if traf.typ != "traf" {
				continue
			}
			tr, err := parseTraf(seg, traf, moof, mdat)
			if err != nil {
				return append(out, fmt.Sprintf("traf at %d: %v", traf.start, err))
			}
			if tr.id == in.Video {
				videoSamples += len(tr.samples)
			}
			if tr.id != in.Audio {
				continue
			}
			for _, s := range tr.samples {
				if s.size > audioFrameMaxBytes {
					out = append(out, fmt.Sprintf("audio frame of %d bytes at %d, over %d", s.size, s.dts, audioFrameMaxBytes))
				}
			}
		}
		if size := mdat.end - mdat.body; size > fragmentMaxBytes && videoSamples > 1 {
			out = append(out, fmt.Sprintf("fragment at %d holds %d bytes, over %d", moof.start, size, fragmentMaxBytes))
		}
	}
	return out
}

type nopSeekCloser struct{ *bytes.Reader }

func (nopSeekCloser) Close() error { return nil }

// fittedInfo is a segment file's information with the size of the bytes
// it was cut to.
type fittedInfo struct {
	os.FileInfo
	size int64
}

func (f fittedInfo) Size() int64 { return f.size }
