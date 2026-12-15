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
	r    pkgReader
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
	case spec.VOD == nil || !spec.Video.Copy:
		return nil, errors.New("the video is converted")
	case spec.Video.StripDV:
		return nil, errors.New("the video's Dolby Vision is stripped")
	case spec.Growing != nil:
		return nil, errors.New("the file is still being written")
	case spec.sharedKey != "" || spec.SharedOutput:
		return nil, errors.New("the play shares its output")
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
	var err error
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
	p := &packager{path: spec.Path, r: r, convert: convert}
	if p.bound, err = matchBounds(r.keyframes(), bounds); err != nil {
		return nil, err
	}
	return p, nil
}

// matchBounds finds the sync sample each segment starts at; the last
// bound, the file's end, is past the last one.
func matchBounds(keys, bounds []int64) ([]int, error) {
	out := make([]int, len(bounds))
	j := 0
	tol := vodTolerance.Microseconds()
	for k, b := range bounds[:len(bounds)-1] {
		for j < len(keys) && keys[j] < b-tol {
			j++
		}
		if j == len(keys) || keys[j] > b+tol {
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
	spec.initOnly = true
	args := m.args(spec, dir)
	cmd := ffexec.Command(ctx, m.ffmpeg, args...)
	cmd.Dir = dir
	err := cmd.Run()
	defer func() {
		for _, pattern := range []string{"r0-*", "r0.*"} {
			names, _ := filepath.Glob(filepath.Join(dir, pattern))
			for _, n := range names {
				_ = os.Remove(n)
			}
		}
	}()
	if err != nil {
		return fmp4Init{}, fmt.Errorf("ffmpeg init segment: %w", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "r0-init.mp4"))
	if err != nil {
		return fmp4Init{}, err
	}
	in, err := parseInit(b)
	if err != nil {
		return fmp4Init{}, err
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
// comes from sound, which is given the fragments' video.
func (p *packager) segment(k int, in fmp4Init, sound func([]pkgFragment) ([]fragPart, error)) (segLayout, error) {
	if k < 0 || k+1 >= len(p.bound) {
		return nil, os.ErrNotExist
	}
	frags, err := p.r.fragments(p.bound[k], p.bound[k+1])
	if err != nil {
		return nil, err
	}
	frags = slices.DeleteFunc(frags, func(f pkgFragment) bool { return len(f.video) == 0 })
	var converted []fragPart
	if p.convert {
		if converted, err = sound(frags); err != nil {
			return nil, err
		}
	}
	var l segLayout
	for i, f := range frags {
		parts := []fragPart{p.part(p.video, f.video, true)}
		switch {
		case p.convert && len(converted[i].samples) > 0:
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
		part.data = appendSpans(part.data, []span{{0, s.off, int64(s.size)}}, 0, int64(s.size))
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
	l, err := p.segment(k, in, func(frags []pkgFragment) ([]fragPart, error) {
		parts, files, err := v.soundParts(ctx, k, p, frags)
		pieces = files
		return parts, err
	})
	if err == nil && id != 0 {
		l, err = l.track(id)
	}
	var f *os.File
	if err == nil {
		f, err = OpenShared(p.path)
	}
	if err != nil {
		closeAll(pieces)
		return nil, err
	}
	return &Body{l: l, files: append([]*os.File{f}, pieces...)}, nil
}
