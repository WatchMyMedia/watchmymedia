package playback

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// ebml is an element: its ID as written, a size of eight bytes, and body.
func ebml(id int64, body []byte) []byte {
	var out []byte
	for shift := 24; shift >= 0; shift -= 8 {
		if b := byte(id >> shift); b != 0 || len(out) > 0 {
			out = append(out, b)
		}
	}
	size := binary.BigEndian.AppendUint64(nil, uint64(len(body)))
	size[0] = 0x01
	return append(append(out, size...), body...)
}

// unknownSize is an element of unknown size: its ID and the size that
// says so, its children following.
func unknownSize(id int64, children ...[]byte) []byte {
	out := ebml(id, nil)
	copy(out[len(out)-8:], []byte{0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF})
	return append(out, bytes.Join(children, nil)...)
}

// mkvBlockBody is a block's body: track, time and flags, lacing header,
// then the frames.
func mkvBlockBody(track byte, rel int16, flags byte, lacing []byte, frames ...[]byte) []byte {
	b := []byte{0x80 | track}
	b = binary.BigEndian.AppendUint16(b, uint16(rel)) //nolint:gosec // G115: the test's offsets are small
	b = append(b, flags)
	b = append(b, lacing...)
	return append(b, bytes.Join(frames, nil)...)
}

// filled is n bytes of b.
func filled(b byte, n int) []byte { return bytes.Repeat([]byte{b}, n) }

func TestMatroskaBlocksAreReadWhereverTheyAre(t *testing.T) {
	t.Parallel()
	ref := binary.BigEndian.AppendUint16(nil, 0xFFD6) // -42
	cluster := ebml(mkvCluster, bytes.Join([][]byte{
		ebml(mkvClusterTimestamp, []byte{0x03, 0xE8}), // 1000
		// Xiph lacing: sizes 10 and 300 (255 + 45), the last the rest.
		ebml(mkvSimpleBlock, mkvBlockBody(2, 0, 0x80|0x02, []byte{2, 10, 255, 45}, filled(1, 10), filled(2, 300), filled(3, 5))),
		// EBML lacing: 100, then 90 as 100 - 10, the last the rest.
		ebml(mkvSimpleBlock, mkvBlockBody(2, 64, 0x80|0x06, []byte{2, 0x80 | 100, 0x80 | 53}, filled(4, 100), filled(5, 90), filled(6, 120))),
		// Fixed lacing: two of 50.
		ebml(mkvSimpleBlock, mkvBlockBody(2, 128, 0x80|0x04, []byte{1}, filled(7, 50), filled(8, 50))),
		// A track the play doesn't take.
		ebml(mkvSimpleBlock, mkvBlockBody(3, 0, 0x80, nil, filled(9, 7))),
		// A block group referring to another: not a keyframe.
		ebml(mkvBlockGroup, bytes.Join([][]byte{
			ebml(mkvBlock, mkvBlockBody(1, 5, 0, nil, filled(10, 40))),
			ebml(mkvBlockDuration, []byte{42}),
			ebml(mkvReferenceBlock, ref),
		}, nil)),
		// One referring to none: a keyframe.
		ebml(mkvBlockGroup, bytes.Join([][]byte{
			ebml(mkvBlock, mkvBlockBody(1, 47, 0, nil, filled(11, 30))),
			ebml(mkvBlockDuration, []byte{41}),
		}, nil)),
	}, nil))
	// A cluster of unknown size, ended by the Cues.
	open := unknownSize(mkvCluster,
		ebml(mkvClusterTimestamp, []byte{0x07, 0xD0}), // 2000
		ebml(mkvSimpleBlock, mkvBlockBody(1, -3, 0x80, nil, filled(12, 20))),
	)
	file := append(append(cluster, open...), ebml(mkvCues, nil)...)
	path := filepath.Join(t.TempDir(), "blocks.mkv")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path) //nolint:gosec // G304: the test's own file
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	r := &mkvReader{video: mkvTrack{number: 1}, audio: mkvTrack{number: 2}, shift: map[int64]int64{2: 21}}
	type frame struct {
		track, pts  int64
		lace, laced int
		key         bool
		dur         int64
		fill        byte
		size        uint32
	}
	var got []frame
	if err := r.walk(f, 0, func(fr mkvFrame) bool {
		b := make([]byte, fr.size)
		if _, err := f.ReadAt(b, fr.off); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, filled(b[0], len(b))) {
			t.Fatalf("frame at %d is not one frame's bytes", fr.off)
		}
		got = append(got, frame{fr.track, fr.pts, fr.lace, fr.laced, fr.key, fr.dur, b[0], fr.size})
		return true
	}); err != nil {
		t.Fatal(err)
	}
	want := []frame{
		{2, 979, 0, 3, true, 0, 1, 10}, {2, 979, 1, 3, true, 0, 2, 300}, {2, 979, 2, 3, true, 0, 3, 5},
		{2, 1043, 0, 3, true, 0, 4, 100}, {2, 1043, 1, 3, true, 0, 5, 90}, {2, 1043, 2, 3, true, 0, 6, 120},
		{2, 1107, 0, 2, true, 0, 7, 50}, {2, 1107, 1, 2, true, 0, 8, 50},
		{1, 1005, 0, 0, false, 42, 10, 40},
		{1, 1047, 0, 0, true, 41, 11, 30},
		{1, 1997, 0, 0, true, 0, 12, 20},
	}
	if len(got) != len(want) {
		t.Fatalf("%d frames, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("frame %d: %+v, want %+v", i, got[i], want[i])
		}
	}

	// A walk ends where visit stops it.
	n := 0
	if err := r.walk(f, 0, func(mkvFrame) bool { n++; return n < 4 }); err != nil || n != 4 {
		t.Errorf("stopped after %d frames (%v), want 4", n, err)
	}
}
