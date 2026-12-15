package playback

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
)

// heavyPieces makes a clip like a high bit rate film, a noisy picture of
// about 2.4 MB a second with a keyframe at each of keys, and cuts it into
// pieces the way a VOD run does. It returns the init segment and the
// pieces' files in order.
func heavyPieces(t *testing.T, ffmpeg, seconds, keys string) ([]byte, []string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "heavy.mkv")
	if b, err := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration="+seconds+",noise=alls=90:allf=t",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration="+seconds,
		"-map", "0:v", "-map", "1:a", "-c:v", "mpeg4", "-q:v", "1", "-g", "1000", "-force_key_frames", keys,
		"-c:a", "aac", "-shortest", src).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample: %v\n%s", err, b)
	}
	dir := filepath.Join(t.TempDir(), "r")
	init, _ := hlsPieces(t, ffmpeg, src, dir, "")
	names, _ := filepath.Glob(filepath.Join(dir, "p*.m4s"))
	sort.Strings(names)
	return init, names
}

// chainOf is the pieces as a session holds them, all from one run.
func chainOf(names []string, in fmp4Init) []*vodPiece {
	r := &vodRun{init: &in}
	chain := make([]*vodPiece, 0, len(names))
	for _, n := range names {
		chain = append(chain, &vodPiece{file: n, run: r})
	}
	return chain
}

// cutApart is what a segment's bytes should be: each piece with absolute
// decode times and its large fragments cut, one after another. whole is the
// same without the cut.
func cutApart(t *testing.T, names []string, in fmp4Init) (want, whole []byte, largest int) {
	t.Helper()
	for _, n := range names {
		raw, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		x, err := patchFragment(raw, in)
		if err != nil {
			t.Fatal(err)
		}
		whole = append(whole, x...)
		want = append(want, splitLargeFragments(x, in, fragmentMaxBytes, fragmentEvery)...)
		largest = max(largest, len(raw))
	}
	return want, whole, largest
}

// A segment of copied video at a high bit rate is tens of megabytes, and
// each of its pieces is one fragment over fragmentMaxBytes. Joining it
// takes one buffer of about the segment's size, with room beside it for
// one piece, and gives the bytes that joining the pieces whole and cutting
// the segment afterwards gave. A 4K film's segments are 50 to 70 MB every
// six seconds: built two and three times over, one play took the server
// from 200 MB to 800.
//
// Not parallel: it reads how much the whole process allocated.
func TestASegmentIsJoinedInOneBuffer(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	init, names := heavyPieces(t, ffmpeg, "12.5", "0,3,6,9,12")
	in, err := parseInit(init)
	if err != nil {
		t.Fatal(err)
	}
	want, whole, largest := cutApart(t, names, in)
	cut, small := 0, 0
	for _, n := range names {
		if raw, _ := os.ReadFile(n); hasLargeFragment(raw) {
			cut++
		} else {
			small++
		}
	}
	if len(names) != 5 || cut != 4 || small != 1 {
		t.Fatalf("%d pieces, %d with a large fragment and %d without: the sample should give 4 and 1", len(names), cut, small)
	}
	if !bytes.Equal(want, splitLargeFragments(whole, in, fragmentMaxBytes, fragmentEvery)) {
		t.Fatal("pieces cut one at a time differ from the segment cut whole")
	}

	chain := chainOf(names, in)
	var got []byte
	allocated := ^uint64(0)
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		b, err := joinPieces(chain)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		got, allocated = b, min(allocated, after.TotalAlloc-before.TotalAlloc)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the joined segment is %d bytes and differs from the pieces cut one at a time, %d bytes", len(got), len(want))
	}
	for _, v := range checkLimits(got, init) {
		t.Error(v)
	}
	if limit := uint64(len(got) + largest + len(got)/8); allocated > limit {
		t.Errorf("joining a %d MB segment allocated %d MB; the segment, its largest piece and an eighth over are %d MB",
			len(got)>>20, allocated>>20, limit>>20)
	}
}

// A Cast receiver takes a segment's picture and its sound as two requests,
// each cut from the joined segment. Each takes one buffer of what it sends:
// the sound of a 4K segment is a hundredth of it, and was cut into a buffer
// sized for the whole segment.
//
// Not parallel: it reads how much the whole process allocated.
func TestARenditionIsCutInOneBuffer(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	init, names := heavyPieces(t, ffmpeg, "6.5", "0,3,6")
	in, err := parseInit(init)
	if err != nil {
		t.Fatal(err)
	}
	seg, err := joinPieces(chainOf(names, in))
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[uint32]int{}
	for _, track := range []struct {
		name string
		id   uint32
	}{{"picture", in.Video}, {"sound", in.Audio}} {
		var out []byte
		allocated := ^uint64(0)
		for range 3 {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			b, err := splitFragment(seg, track.id)
			runtime.ReadMemStats(&after)
			if err != nil {
				t.Fatalf("%s: %v", track.name, err)
			}
			out, allocated = b, min(allocated, after.TotalAlloc-before.TotalAlloc)
		}
		sizes[track.id] = len(out)
		if limit := uint64(len(out) + len(out)/8 + 256<<10); allocated > limit {
			t.Errorf("cutting the %s out of a %d KB segment allocated %d KB for %d KB", track.name, len(seg)>>10, allocated>>10, len(out)>>10)
		}
	}
	// The two together hold the segment's samples: the sample is the right
	// shape for the test when the sound is a small part of it.
	if v, a := sizes[in.Video], sizes[in.Audio]; v+a < len(seg)*9/10 || a == 0 || a > len(seg)/20 {
		t.Errorf("a %d byte segment gave %d bytes of picture and %d of sound", len(seg), v, a)
	}
}

// A piece whose fragment the cut can't read is served as it was, as before,
// and the pieces around it are still cut.
func TestAPieceTheCutCannotReadStaysWhole(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	init, names := heavyPieces(t, ffmpeg, "9", "0,3,6")
	in, err := parseInit(init)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 3 {
		t.Fatalf("%d pieces, want 3", len(names))
	}
	// The second piece's first run says it has no data offset.
	raw, err := os.ReadFile(names[1])
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(raw, []byte("trun"))
	if i < 0 {
		t.Fatal("no trun in the piece")
	}
	raw[i+7] &^= trunDataOffset
	if err := os.WriteFile(names[1], raw, 0o600); err != nil {
		t.Fatal(err)
	}
	want, _, _ := cutApart(t, names, in)
	broken, err := patchFragment(raw, in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(want, broken) || !hasLargeFragment(broken) {
		t.Fatal("the broken piece should be large and stay whole")
	}
	got, err := joinPieces(chainOf(names, in))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the joined segment is %d bytes, want %d: the broken piece whole and the other two cut", len(got), len(want))
	}
}
