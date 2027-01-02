package playback

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/ffexec"
)

// The packager builds a copied play's segments in the server, from the
// original file. ffmpeg writes the init segment once, from the session's
// own arguments, so every codec's configuration is still ffmpeg's; the
// packager writes each segment's fragments from the file's own sample
// tables, with the samples, times and fragments ffmpeg's runs give (one
// fragment a keyframe, the sound beside the picture it is decoded with),
// and lays them out over the file (layout.go). A copied play then needs no
// ffmpeg run, no pieces on disk and no joins between runs, and its
// segments go from the file to the connection with sendfile.
//
// It packages plays whose picture (H.264 or HEVC) and sound (AAC, AC-3 or
// E-AC-3) are both copied, from MP4, MOV, M4V and Matroska files it can
// read. Anything else is left to ffmpeg's runs.

// pkgSample is one sample of a source's track: decode time and duration in
// the track's own timescale, composition offset, size, and where its bytes
// are in the file.
type pkgSample struct {
	dts, dur, cto int64
	size          uint32
	off           int64
	sync          bool
}

// pkgReader is a source file's copied tracks.
type pkgReader interface {
	// scales are the video and sound tracks' timescales.
	scales() (video, audio int64)
	// keyframes are the presentation times, in microseconds, of the
	// video's sync samples a segment can start at.
	keyframes() []int64
	// fragments returns the fragments from keyframe a up to keyframe b,
	// the end when b is len(keyframes()): one a sync sample, each with
	// the sound decoded from its first video sample to the next
	// fragment's (from the start of the file for the first, to the end for
	// the last).
	fragments(a, b int) ([]pkgFragment, error)
}

// pkgFragment is a fragment's samples, and its sequence number. next is
// the decode time of the next fragment's first video sample, whose sound
// starts there; last is set for the file's last fragment, which has none.
type pkgFragment struct {
	seq          uint32
	video, audio []pkgSample
	next         int64
	last         bool
}

// packager serves a VOD session's segments from its source file.
type packager struct {
	path string
	// size and mtime are the file's when the play started: the times and
	// places read from it are good only while it is that file.
	size  int64
	mtime time.Time
	r     pkgReader
	// bound[k] is the sync sample segment k starts at.
	bound []int
	// The served init segment's tracks: set by writeInit.
	video, audio pkgTrack
	// convert is set when the sound is converted: ffmpeg's sound runs
	// make it, and the file's sound is not read (package_sound.go).
	convert bool
}

// pkgTrack maps a source track onto the served one: its ID, how many of
// its ticks a source tick is, and where file time zero is.
type pkgTrack struct {
	id            uint32
	factor, start int64
}

// newPackager returns a packager for the session, or why it can't package
// it: ffmpeg's runs serve it then.
func newPackager(spec Spec, bounds []int64) (*packager, error) {
	switch {
	case spec.Audio.None:
		return nil, errors.New("the file has no sound")
	case spec.VOD == nil || !spec.Video.Copy:
		return nil, errors.New("the video is converted")
	case spec.Video.StripDV:
		return nil, errors.New("the video's Dolby Vision is stripped")
	case spec.Growing != nil:
		return nil, errors.New("the file is still being written")
	case spec.sharedKey != "" || spec.SharedOutput:
		return nil, errors.New("the play shares its output")
	case spec.Download:
		// ffmpeg's runs count downloads and run them below plays.
		return nil, errors.New("downloads go through ffmpeg's runs")
	}
	st, err := os.Stat(spec.Path)
	if err != nil {
		return nil, err
	}
	// A converted sound is ffmpeg's: the file's isn't read.
	convert := !spec.Audio.Copy
	sound, codec := spec.Audio.Index, spec.Audio.Codec
	if convert {
		sound, codec = -1, ""
	}
	if !slices.Contains([]string{"h264", "hevc"}, spec.Video.Codec) || (!convert && !slices.Contains([]string{"aac", "ac3", "eac3"}, codec)) {
		return nil, fmt.Errorf("the packager doesn't copy %s with %s", spec.Video.Codec, spec.Audio.Codec)
	}
	var r pkgReader
	switch strings.ToLower(filepath.Ext(spec.Path)) {
	case ".mp4", ".m4v", ".mov":
		r, err = openMP4Reader(spec.Path, sound, spec.Video.Codec, codec)
	case ".mkv":
		r, err = openMKVReader(spec.Path, sound, spec.Video.Codec, codec)
	default:
		return nil, errors.New("the packager doesn't read " + filepath.Ext(spec.Path) + " files")
	}
	if err != nil {
		return nil, err
	}
	p := &packager{path: spec.Path, size: st.Size(), mtime: st.ModTime(), r: r, convert: convert}
	if p.bound, err = matchBounds(r.keyframes(), bounds); err != nil {
		return nil, err
	}
	return p, nil
}

// matchBounds finds the sync sample each segment starts at, the nearest
// its start (nearestKeyframe): at 50 or 60 frames a second, one a frame
// before is within the tolerance too. The last bound, the file's end, is
// past the last one.
func matchBounds(keys, bounds []int64) ([]int, error) {
	out := make([]int, len(bounds))
	for k, b := range bounds[:len(bounds)-1] {
		j, ok := nearestKeyframe(keys, b, vodTolerance.Microseconds())
		if !ok {
			return nil, fmt.Errorf("segment %d starts at %d µs, where the file has no sync sample", k, b)
		}
		out[k] = j
	}
	out[len(bounds)-1] = len(keys)
	return out, nil
}

// writeInit has ffmpeg write the session's init segment, as its first run
// would, and returns it with its edit lists stripped.
func (p *packager) writeInit(ctx context.Context, m *Manager, spec Spec, dir string) (fmp4Init, error) {
	spec.StartMs = 0
	spec.run = 0
	defer func() {
		for _, pattern := range []string{"r0-*", "r0.*"} {
			names, _ := filepath.Glob(filepath.Join(dir, pattern))
			for _, n := range names {
				_ = os.Remove(n)
			}
		}
	}()
	// ffmpeg writes the init segment with the first frame, but a sound
	// that starts later needs its own first frame: a run of a few seconds
	// then.
	b, err := initRun(ctx, m, spec, dir, 0)
	if err == nil && initWhole(b) != nil {
		b, err = initRun(ctx, m, spec, dir, initSeconds)
	}
	if err == nil {
		err = initWhole(b)
	}
	if err != nil {
		return fmp4Init{}, err
	}
	in, err := parseInit(b)
	if err != nil {
		return fmp4Init{}, err
	}
	if m, ok := p.r.(*mkvReader); ok {
		t := in.Tracks[in.Video]
		m.useDelay(t.MediaTime, int64(t.Timescale))
	}
	vs, as := p.r.scales()
	if p.convert {
		// ffmpeg's sound runs make the sound on its own timescale.
		as = int64(in.Tracks[in.Audio].Timescale)
	}
	if p.video, err = servedTrack(in, in.Video, vs); err == nil {
		p.audio, err = servedTrack(in, in.Audio, as)
	}
	return in, err
}

// initSeconds is how long an init run goes on for a sound that starts
// after the picture.
const initSeconds = 5

// initRun has ffmpeg write the session's init segment, as run 0, stopping
// after its first video frame, or after seconds when not 0, and returns it.
func initRun(ctx context.Context, m *Manager, spec Spec, dir string, seconds int) ([]byte, error) {
	spec.initOnly, spec.initSeconds = true, seconds
	cmd := ffexec.Command(ctx, m.ffmpeg, m.args(spec, dir)...)
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg init segment: %w", err)
	}
	return os.ReadFile(filepath.Join(dir, "r0-init.mp4"))
}

// sampleEntryConfig is the box a sample description holds its codec's
// configuration in, by the description's type, and where its boxes start
// in its payload: after a visual or a sound sample entry's fields.
var sampleEntryConfig = map[string]struct {
	box  string
	skip int
}{
	"avc1": {"avcC", 78}, "avc3": {"avcC", 78}, "hvc1": {"hvcC", 78}, "hev1": {"hvcC", 78},
	"dvh1": {"hvcC", 78}, "dvhe": {"hvcC", 78},
	"mp4a": {"esds", 28}, "ac-3": {"dac3", 28}, "ec-3": {"dec3", 28}, "fLaC": {"dfLa", 28}, "Opus": {"dOps", 28},
}

// initWhole reports an error when a track of init segment b has no sample
// description, or one without its codec's configuration. ffmpeg writes
// AC-3's and E-AC-3's from their first packet, so an init run that stops
// before the sound starts leaves it out, and players refuse the track.
func initWhole(b []byte) error {
	top, err := mp4Boxes(b, 0, len(b))
	if err != nil {
		return err
	}
	for _, moov := range top {
		if moov.typ != "moov" {
			continue
		}
		kids, err := mp4Boxes(b, moov.body, moov.end)
		if err != nil {
			return err
		}
		for _, trak := range kids {
			if trak.typ != "trak" {
				continue
			}
			x, ok := trak, true
			for _, typ := range []string{"mdia", "minf", "stbl", "stsd"} {
				if ok {
					x, ok = childBox(b, x, typ)
				}
			}
			var entries []mp4Box
			if ok && x.end-x.body >= 8 {
				entries, err = mp4Boxes(b, x.body+8, x.end)
			}
			if !ok || err != nil || len(entries) == 0 {
				return errors.New("the init segment has a track without a sample description")
			}
			e := entries[0]
			c, ok := sampleEntryConfig[e.typ]
			if !ok {
				continue
			}
			skip := c.skip
			if skip == 28 && e.end-e.body >= 10 {
				// QuickTime's sound descriptions of versions 1 and 2 have
				// more fields.
				skip += map[uint16]int{1: 16, 2: 36}[binary.BigEndian.Uint16(b[e.body+8:])]
			}
			var boxes []mp4Box
			if e.end-e.body >= skip {
				boxes, err = mp4Boxes(b, e.body+skip, e.end)
			}
			if err != nil || !slices.ContainsFunc(boxes, func(x mp4Box) bool { return x.typ == c.box }) {
				return fmt.Errorf("the init segment's %s track has no %s", e.typ, c.box)
			}
		}
	}
	return nil
}

// servedTrack maps a source track of timescale scale onto the init's
// track id, whose timescale ffmpeg makes a whole multiple of it.
func servedTrack(in fmp4Init, id uint32, scale int64) (pkgTrack, error) {
	t, ok := in.Tracks[id]
	if !ok || id == 0 || t.Timescale == 0 || scale <= 0 || int64(t.Timescale)%scale != 0 {
		return pkgTrack{}, fmt.Errorf("track %d's timescale is not a multiple of the file's %d", id, scale)
	}
	return pkgTrack{id: id, factor: int64(t.Timescale) / scale, start: vodTimeOffset * int64(t.Timescale)}, nil
}

// segment lays out segment k over the source file (source 0): a fragment
// for each keyframe in it, each with the sound decoded from that keyframe
// to the next, then cut to fit as pieces are (fit). A converted sound
// comes from sound, which is given the fragments' video; with sound nil
// the segment has none.
func (p *packager) segment(k int, in fmp4Init, sound func([]pkgFragment) ([]fragPart, error)) (segLayout, error) {
	if k < 0 || k+1 >= len(p.bound) {
		return nil, os.ErrNotExist
	}
	frags, err := p.r.fragments(p.bound[k], p.bound[k+1])
	if err != nil {
		return nil, fmt.Errorf("%w: segment %d: %w", errUnpackable, k, err)
	}
	frags = slices.DeleteFunc(frags, func(f pkgFragment) bool { return len(f.video) == 0 })
	if err := checkVideo(frags); err != nil {
		return nil, fmt.Errorf("%w: segment %d: %w", errUnpackable, k, err)
	}
	var converted []fragPart
	if p.convert && sound != nil {
		if converted, err = sound(frags); err != nil {
			return nil, err
		}
	}
	var l segLayout
	for i, f := range frags {
		parts := []fragPart{p.part(p.video, f.video, true)}
		switch {
		case converted != nil && len(converted[i].samples) > 0:
			parts = append(parts, converted[i])
		case len(f.audio) > 0:
			parts = append(parts, p.part(p.audio, f.audio, false))
		}
		l = append(l, writeFragment(mfhd(f.seq), parts)...)
	}
	return l.fit(in, fragmentMaxBytes, fragmentEvery), nil
}

// servedDTS is a video decode time of the file on the served timeline.
func (p *packager) servedDTS(dts int64) int64 {
	return dts*p.video.factor + p.video.start
}

// part is a fragment's samples of one track, on the served timeline, with
// the spans of the file that hold them.
func (p *packager) part(t pkgTrack, samples []pkgSample, video bool) fragPart {
	part := fragPart{tr: fragTrack{id: t.id, tfhd: tfhd(t.id)}, samples: make([]fragSample, 0, len(samples))}
	for _, s := range samples {
		flags := uint32(sampleSync)
		if !s.sync {
			flags = sampleNonSync
		}
		cto := s.cto * t.factor
		if video && cto != 0 {
			part.tr.cto = true
		}
		if cto < 0 {
			part.tr.signed = true
		}
		part.samples = append(part.samples, fragSample{
			dts: s.dts*t.factor + t.start, dur: uint32(s.dur * t.factor), size: s.size, flags: flags, //nolint:gosec // G115: a sample lasts seconds at most
			cto: int32(max(min(cto, math.MaxInt32), math.MinInt32)), //nolint:gosec // G115: clamped
		})
		part.data = appendSpans(part.data, []span{{src: 0, off: s.off, n: int64(s.size)}}, 0, int64(s.size))
	}
	return part
}

// The sample flags ffmpeg writes: a sync sample depends on no other; any
// other depends on others and is not a sync sample.
const (
	sampleSync    = 0x02000000
	sampleNonSync = 0x01010000
)

// tfhd is a track fragment header for track id whose offsets count from
// its moof.
func tfhd(id uint32) []byte {
	b := binary.BigEndian.AppendUint32(make([]byte, 0, 16), 16)
	b = append(b, "tfhd"...)
	b = binary.BigEndian.AppendUint32(b, tfhdDefaultBaseIsMoof)
	return binary.BigEndian.AppendUint32(b, id)
}

// mfhd is a movie fragment header numbered seq.
func mfhd(seq uint32) []byte {
	b := binary.BigEndian.AppendUint32(make([]byte, 0, 16), 16)
	b = append(b, "mfhd"...)
	b = binary.BigEndian.AppendUint32(b, 0)
	return binary.BigEndian.AppendUint32(b, seq)
}

// packaging is the session's packager; nil when ffmpeg's runs serve it.
func (v *vodState) packaging() *packager {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.pkg
}

// dropPackager hands the play to ffmpeg's runs from here, when the
// packager found it can't serve the file after all: the init segment it
// served is ffmpeg's, so the runs' segments follow on from its.
func (v *vodState) dropPackager(err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pkg == nil {
		return
	}
	v.pkg = nil
	v.stopSoundLocked(nil, nil)
	v.m.log.Warn("ffmpeg copies the play from here", "session", v.s.ID, "reason", err)
}

// packagedInit returns the init segment of a session the packager serves,
// having ffmpeg write it the first time; ok is false when ffmpeg's runs
// serve the session. When ffmpeg can't write it, they serve it from then.
func (v *vodState) packagedInit(ctx context.Context) (b []byte, ok bool, err error) {
	p := v.packaging()
	if p == nil {
		return nil, false, nil
	}
	r, err, _ := v.flight.Do("init", func() (any, error) {
		v.mu.Lock()
		init := v.init
		v.mu.Unlock()
		if init != nil {
			return init, nil
		}
		in, err := p.writeInit(v.ctx, v.m, v.spec, v.s.Dir)
		v.mu.Lock()
		defer v.mu.Unlock()
		if err != nil {
			v.pkg = nil
			v.m.log.Warn("ffmpeg copies the play", "session", v.s.ID, "reason", err)
			return nil, err
		}
		v.init, v.video, v.audio, v.pkgInit = in.Stripped, in.Video, in.Audio, in
		return in.Stripped, nil
	})
	if err != nil {
		if v.ctx.Err() != nil {
			return nil, true, ErrStopped
		}
		return nil, false, nil
	}
	return r.([]byte), true, nil
}

// packagedBody returns segment k of a session the packager serves, laid
// out over the file (and a converted sound's pieces), with only track id's
// samples when id is not 0. The init segment must have been written
// (packagedInit).
func (v *vodState) packagedBody(ctx context.Context, k int, id uint32) (*Body, error) {
	if k < 0 || k >= v.Segments() {
		return nil, os.ErrNotExist
	}
	v.requested(k)
	p := v.packaging()
	v.mu.Lock()
	in := v.pkgInit
	v.mu.Unlock()
	var pieces []*os.File
	sound := func(frags []pkgFragment) ([]fragPart, error) {
		parts, files, err := v.soundParts(ctx, k, p, frags)
		pieces = files
		return parts, err
	}
	if id != 0 && id == p.video.id {
		// The picture alone, as Cast asks for it, doesn't wait for the
		// sound.
		sound = nil
	}
	l, err := p.segment(k, in, sound)
	if err == nil && id != 0 {
		l, err = l.track(id)
	}
	var f *os.File
	if err == nil {
		f, err = p.open()
	}
	if err != nil {
		closeAll(pieces)
		return nil, err
	}
	return &Body{l: l, files: append([]*os.File{f}, pieces...)}, nil
}

// errUnpackable is the packager finding, part way through a play, that it
// can't serve the file: ffmpeg's runs serve the rest (vodState.body).
var errUnpackable = errors.New("the packager can't serve the file")

// checkVideo reports an error unless the fragments' video decode times
// rise, every frame lasts, and none is shown before it is decoded: what
// players need, which a file the readers misjudge would break.
func checkVideo(frags []pkgFragment) error {
	prev := int64(math.MinInt64)
	for _, f := range frags {
		for _, s := range f.video {
			if s.dts <= prev || s.dur <= 0 || s.cto < 0 {
				return fmt.Errorf("a frame at %d decodes out of order", s.dts)
			}
			prev = s.dts
		}
	}
	return nil
}

// open opens the file, unless it is no longer the one the play started
// with: replaced by an upgrade or a remux, its samples are elsewhere.
func (p *packager) open() (*os.File, error) {
	f, err := OpenShared(p.path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && (st.Size() != p.size || !st.ModTime().Equal(p.mtime)) {
		err = fmt.Errorf("%w: %s changed since the play started", errUnpackable, filepath.Base(p.path))
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
