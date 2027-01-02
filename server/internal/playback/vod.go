package playback

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"watchmymedia/server/internal/logline"
)

// VOD sessions serve the whole file as one VOD playlist, so native players
// (AVPlayer above all) show a real timeline and can seek anywhere. The
// playlist lists every segment before any exists: on a fixed grid when the
// video is transcoded (keyframes are forced onto it), on groups of the
// file's own keyframes when it is copied.
//
// Each ffmpeg run cuts a piece at every keyframe. A segment is served as
// the pieces that cover it, joined, with their decode times made absolute
// (see fmp4.go), so pieces from different runs fit together. A request for
// a segment no run is about to reach starts a new run there; the old run
// stops but its pieces stay usable. A run pauses once it is vodAhead past
// the latest segment asked for, and goes on from where it paused when
// requests come within vodResume of it, so ffmpeg works no more than about
// a minute and a half ahead of the player (transcode.vod_ahead). Players
// keep 30–45 s buffered, so this is a reserve for a slow moment of the
// encoder, not for the network; four minutes made every new play race
// ahead at full speed, and plays started together took the encoder and the
// drive from each other. The pieces also stay within a byte budget,
// three quarters of the per-session storage limit (vodBudget): a few
// minutes of a high bit rate file is more than that limit, and the storage
// watchdog stops a session past it. At the budget, pieces behind the player
// go first, then those furthest ahead, and the run pauses until the player
// has used up half the budget. After the idle timeout ffmpeg stops and the
// pieces go, but the playlist stays valid for hours and the next request
// starts ffmpeg again where it is needed.
const (
	vodSegmentSeconds = 6
	// vodLookahead is how far ahead of a running ffmpeg a request may be
	// and still wait for it rather than start a new run.
	vodLookahead = 45 * time.Second
	// vodTolerance is how far a piece's start may sit from where it was
	// expected: edit lists store run starts in milliseconds.
	vodTolerance = 25 * time.Millisecond
	// vodKeepBehind is how long pieces are kept behind the segment served last.
	vodKeepBehind = 2 * time.Minute
	// vodAhead is how far past the latest segment asked for a run encodes
	// before it pauses, and how much a seek keeps of what lies ahead of it;
	// vodResume is how close to where a run paused requests come before it
	// goes on.
	vodAhead  = 90 * time.Second
	vodResume = 45 * time.Second
	vodWait   = 30 * time.Second
	// vodStopWait is how long the storage watchdog waits for a run it
	// paused to exit before it measures the session's folder.
	vodStopWait = 2 * time.Second
	// vodBudgetShare is the share of the per-session storage limit a VOD
	// session's pieces may fill. The rest is room for the piece ffmpeg is
	// writing, the init segments and the playlists, which the storage
	// watchdog counts too.
	vodBudgetShare = 0.75
	// vodBudgetRefill is how close to the end of a run paused at the byte
	// budget the player comes before it goes on, however full the budget.
	vodBudgetRefill = 3 * vodSegmentSeconds * time.Second
	// vodRunBack is how far before its segment a copy run may start, to
	// start at a keyframe with a long enough gap after it (runGap).
	vodRunBack = 10 * time.Second
	// vodStartTries is how many times a run whose first piece came without
	// its audio starts again from an earlier keyframe (startEarlierLocked).
	vodStartTries = 3
	// vodPreRoll is how much earlier a run converting an MPEG stream reads
	// it: more than a broadcast's groups of pictures last (half a
	// second to two). vodLongPreRoll is for a file whose groups turn out
	// longer: x264's default is 250 frames, ten seconds at 25 a second.
	vodPreRoll     = 3 * time.Second
	vodLongPreRoll = 12 * time.Second
	// vodSeekClear is how far past its first keyframe a copy run's seek
	// must stay: ffmpeg's 130 ms back-off (seekTarget), with room to spare.
	vodSeekClear = 150 * time.Millisecond
	// vodPartialGuard is how long before its keyframe a piece's audio may
	// begin: the video's reorder delay, a few frames, with room to spare.
	// A piece whose run began its audio later than that is partial.
	vodPartialGuard = 300 * time.Millisecond
	// VODKeep is how long a VOD session stays usable without requests.
	VODKeep = 6 * time.Hour
)

// VODOptions describe the file to a VOD session.
type VODOptions struct {
	DurationMs int64
	// StartUs is the time the file's own timestamps start at (ffprobe's
	// start_time), which Keyframes count from; nil when it isn't known.
	StartUs *int64
	// Keyframes are the video keyframes in microseconds from the start of
	// the file; needed when the video is copied.
	Keyframes []int64
	FrameRate float64
	// Bandwidth is the peak bit rate for the master playlist.
	Bandwidth int64
	// VideoRange is SDR, PQ or HLG.
	VideoRange string
	// Codecs is the master playlist's CODECS attribute (HLSCodecs), or ""
	// to leave it out; SupplementalCodecs its SUPPLEMENTAL-CODECS
	// (HLSSupplementalCodecs), written only beside CODECS.
	Codecs             string
	SupplementalCodecs string
	// SeparateAudio serves the audio as its own rendition (audio.m3u8),
	// cut from the muxed segments, and the video without it.
	SeparateAudio bool
	// AudioChannels and AudioLanguage (BCP 47) describe that rendition.
	AudioChannels int
	AudioLanguage string
	// DeclaredAudio, for Apple's players (master.go), names the audio's
	// language in the master: muxed audio is declared as an AUDIO
	// rendition with no URI, and a separate rendition without its own
	// AudioLanguage takes this one. "" declares nothing, as before; pass
	// UndeterminedLanguage when the language is not known.
	DeclaredAudio string
	// NoClosedCaptions writes CLOSED-CAPTIONS=NONE on the variant, so
	// Apple's players invent no closed-caption track.
	NoClosedCaptions bool
	Subtitles        []VODSubtitle
	// Subtitle returns a subtitle track as WebVTT in file time.
	Subtitle func(ctx context.Context, id string) ([]byte, error)
	// SubtitleWindow, when set, serves a segment of a track without waiting
	// for the whole of it: the cues that overlap [from, to) (µs of file
	// time) as WebVTT in file time, or the whole track when it is ready
	// (whole). ErrNoSubtitleWindow says the track is not one it cuts, and
	// Subtitle serves it.
	SubtitleWindow func(ctx context.Context, id string, from, to int64) (data []byte, whole bool, err error)
	// IFrames offers the file's seek thumbnails as an I-frame stream
	// (iframes.go); nil offers none.
	IFrames *IFrameStream
}

// VODSubtitle is a text subtitle offered as a rendition.
type VODSubtitle struct {
	ID       string
	Name     string
	Language string
	Forced   bool
	Default  bool
}

// File names inside a VOD session, as served under /playback/{session}/.
const (
	VODMaster    = "master.m3u8"
	VODMedia     = "video.m3u8"
	VODInit      = "init.mp4"
	VODAudio     = "audio.m3u8"
	VODAudioInit = "audio-init.mp4"
)

// copyPlan groups keyframes into segments of at least target, all times in
// microseconds. The last boundary is the duration.
func copyPlan(keys []int64, duration, target int64) []int64 {
	b := []int64{0}
	for _, k := range keys {
		last := b[len(b)-1]
		// Skip keyframes too close to the previous cut or to the end, so
		// no segment is a sliver.
		if k-last >= target && duration-k >= target/4 {
			b = append(b, k)
		}
	}
	return append(b, duration)
}

// gridPlan cuts every step microseconds, folding a short tail into the last segment.
func gridPlan(duration, step int64) []int64 {
	b := []int64{0}
	for t := step; duration-t >= step/4; t += step {
		b = append(b, t)
	}
	return append(b, duration)
}

type vodState struct {
	m            *Manager
	s            *Session
	ctx          context.Context
	viewerCtx    context.Context
	viewerCancel context.CancelFunc
	spec         Spec
	opts         VODOptions
	bounds       []int64

	// live counts ffmpeg processes still running, read without mu so the
	// manager can count sessions under its own lock.
	live atomic.Int32
	// going is every run launched that may still write into the session's
	// folder, the ones stopped and no longer v.run or v.soundRun included
	// (an idle pause, a sound run let go, a run replaced): waitStopped
	// waits for them all. Under goingMu, not mu, which the run's own
	// ending can't take: a seek holds mu while it waits for the run.
	goingMu sync.Mutex
	going   []*vodRun
	// joins counts segments joined from pieces (for tests).
	joins atomic.Int64
	// flight shares one join among the requests for a segment, as the
	// video and audio requests of a SeparateAudio session are.
	flight singleflight.Group

	mu     sync.Mutex
	run    *vodRun
	runs   int
	pieces []*vodPiece // by start time
	init   []byte      // the first run's init segment, without edit lists
	// machine runs the session's runs, and initOn made init; nil is this
	// server for both (on). place is the place the session holds on
	// machine, which it gives back when it ends or moves (moveLocked), and
	// left is set once it has ended.
	machine, initOn Machine
	place           *Placement
	left            bool
	// preRoll is how much earlier runs read the file when vodPreRoll
	// wasn't enough (readEarlierLocked).
	preRoll time.Duration
	// soundRuns are the packager's runs converting the sound, by start;
	// soundRun is the latest (package_sound.go).
	soundRuns []*vodRun
	soundRun  *vodRun
	// keepSound is how much sound behind the player is kept: soundBehind,
	// or less in a test.
	keepSound time.Duration
	video     uint32
	audio     uint32 // 0 when the output has no audio
	cues      map[string][]vttCue
	warnInit  bool
	// stepped is set once the frames moved to the processor part way
	// (recoverLocked): a run's init segment must then match the first's.
	stepped bool
	// gaveUp is the segments no way of converting could make.
	gaveUp *gaveUp
	// noStart holds the keyframes, µs, that a run of copied video cannot
	// start at: one that started there had its first piece cut before any
	// of its audio (startEarlierLocked).
	noStart map[int64]bool
	// windows holds, per track, the last stretch cut from the file while
	// the whole track was still being read (SubtitleWindow).
	windows map[string]subtitleWindow
	// videoStart is where the video's first frame is, µs, once a run from
	// the start of the file has said. It is after zero when the audio
	// begins first, as it does in many recordings, and the video is
	// copied; a transcode fills the gap (see Manager.args).
	videoStart int64
	// videoEnd is where the video's last frame ends, µs, once a run has
	// gone to the end of the file without being stopped; zero until then.
	// It may be before the file's duration, which counts the sound too.
	videoEnd int64
	// changed is closed, and replaced, whenever there is something new for
	// requests waiting on it: pieces, the init segment, a run ending.
	changed chan struct{}
	// waits holds the requests waiting for a segment, the latest to come
	// last (waitChain).
	waits []*chainWait
	// joined holds the last segments served, newest first.
	joined []joinedSegment
	// pkg serves a copied play's segments from its file, when it can read
	// it (package.go); pkgInit is the init segment's tracks once written.
	pkg     *packager
	pkgInit fmp4Init
	// A shared copy's first complete segment and init are admitted together.
	// Only the small init stays with this viewer; media stays in the bounded
	// cache and is fetched under this viewer's own route.
	startupIndex      int
	startupInit       []byte
	startupHash       string
	startupVideo      uint32
	startupAudio      uint32
	startupProduction time.Duration
	startupProducedAt time.Time
	// Private ladder requests share one seekable worker per viewer/rung.
	// Serialize cache misses so parallel segment requests cannot cancel one
	// another's cold seek. Cache hits and other viewers remain independent.
	segmentWork chan struct{}
	// head is where the latest segment asked for ends, µs: where the
	// player has buffered to, near enough.
	head int64
	// ahead and resume are vodAhead and vodResume (shorter in tests).
	ahead, resume time.Duration
	// bytes is the size of the indexed pieces' files, and budget how much
	// of that the session keeps (vodBudget); zero is no byte budget.
	bytes, budget int64
}

type vodRun struct {
	n   int
	seg int
	// from is the keyframe the run was started at, µs (seekTarget), and
	// tries how many runs before it were started for the same segment and
	// failed at their first piece (startEarlierLocked).
	from    int64
	tries   int
	startUs int64
	cancel  context.CancelFunc
	done    chan struct{}
	// exitErr is ffmpeg's failure (a runFailure), set before done closes.
	exitErr error
	// started is when ffmpeg was started.
	started time.Time
	// stopped is set before done closes when the server stopped ffmpeg
	// part way, so that its playlist may not list every piece it finished.
	stopped bool
	// machine is where the run's ffmpeg runs, nil for this server, and
	// proc that ffmpeg.
	machine Machine
	proc    Process
	// Keep final publication separate from mu: a seek waits for done while
	// holding vodState.mu. Only the playlist reader and writer exit use this.
	playlistMu sync.Mutex
	// Under vodState.mu:
	// err is why the server gave up on the run while ffmpeg ran.
	err    error
	init   *fmp4Init
	listed int
	// movedTo is how far ffmpeg said it had got when it last got further,
	// ms, and movedAt when that was (stalledLocked).
	movedTo int64
	movedAt time.Time
	reached int64 // end of the latest piece indexed, µs
	next    int64 // where the next piece starts, µs
	// audioFrom is where the run's audio starts, µs, from its init's edit
	// list: converted audio starts on ffmpeg's seek target, after the
	// run's first keyframe (seekTarget). It is zero until the init is read,
	// and for a run without audio.
	audioFrom int64
	// ragged is set for a seeked run: its first piece does not continue
	// the piece before it (partial). ffmpeg starts each stream where its
	// seek left it, not where a run playing through would have cut it:
	// copied video without the frames that are stored after the keyframe
	// and shown before it, converted video on the seek with copied audio
	// from the keyframe ffmpeg seeked the file to, up to a whole keyframe
	// interval early, and converted audio a little after the seek
	// (AudioPlan.frameGrid).
	ragged bool
	// trimmed is set once pieces this run made have been deleted, so it
	// no longer holds everything from where it started.
	trimmed bool
	// paused is set when the server stopped the run for being too far
	// ahead of the player: its pieces are good up to reached, and nothing
	// past it was made. full is set as well when that was the byte budget.
	paused, full bool
	// plOffset is how much of the run's playlist has been read, up to the
	// end of plLast, the last piece's line.
	plOffset int64
	plLast   string
	// sound is the converted sound a sound run has made, for the
	// packager (package_sound.go); nil for a run of the play.
	sound *soundIndex
	// readLast is that what a sound run made was read after its ffmpeg
	// exited (indexSoundLocked).
	readLast bool
	// last is the end of the sound of the latest piece the run made that
	// the session already had from another run, when another run's piece
	// is to follow it: the frames the run's next piece may need to go on
	// from that one (joinAfterLocked).
	last *runTail
}

func (r *vodRun) finished() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// failed is why the run is of no more use: the server gave up on it, or
// ffmpeg failed. Call it under vodState.mu.
func (r *vodRun) failed() error {
	if r.err != nil {
		return r.err
	}
	if r.finished() {
		return r.exitErr
	}
	return nil
}

// passed reports whether the run has indexed pieces up to us.
func (r *vodRun) passed(us int64) bool { return r.reached >= us }

type vodPiece struct {
	start, end int64
	file       string
	run        *vodRun
	// pins counts requests reading the file; a piece deleted meanwhile is
	// dropped, and the last of them deletes the file.
	pins    int
	dropped bool
	size    int64
	// snd is the sound in the file, read under vodState.mu when the piece
	// meets another run's (soundLocked); sndRead is set once it was tried.
	snd     *pieceSound
	sndRead bool
	// join is how the piece's sound goes on from another run's piece
	// before it (vod_join.go), set before any request can read the piece.
	join *pieceJoin
}

// partial reports whether the piece does not continue the piece before it,
// so that a player going from one to the other skips sound or hears it
// twice, or drops frames. A seeked run's first piece is one (vodRun.ragged).
// With copied video and converted audio, whose audio starts on the seek
// target after the piece's keyframe, so is every piece that starts before
// that or just after. Another run's copy of the piece, from a run that was
// going by then, is whole.
func (p *vodPiece) partial() bool {
	r := p.run
	if r == nil {
		return false
	}
	if r.ragged && p.start <= r.startUs+vodTolerance.Microseconds() {
		return true
	}
	return r.audioFrom > max(p.start-vodPartialGuard.Microseconds(), r.startUs+vodTolerance.Microseconds())
}

// joinedSegment is a segment as laid out over its pieces, kept with its
// pieces pinned for the next request for it.
type joinedSegment struct {
	k     int
	chain []*vodPiece
	l     segLayout
}

// The joined segments a session keeps: enough for the audio request of a
// SeparateAudio segment to find what the video request laid out, and for a
// player asking again for one it has just had. vodJoinedBytes counts their
// pieces, kept on disk past the session's budget while they are.
const (
	vodJoinedSegments = 3
	vodJoinedBytes    = 64 << 20
)

func newVOD(m *Manager, s *Session, ctx context.Context, spec Spec) (*vodState, error) {
	o := *spec.VOD
	dur := o.DurationMs * 1000
	if dur <= 0 {
		return nil, errors.New("vod: unknown duration")
	}
	v := &vodState{m: m, s: s, ctx: ctx, spec: spec, opts: o, cues: map[string][]vttCue{}, windows: map[string]subtitleWindow{}, changed: make(chan struct{}),
		ahead: cmp.Or(m.vodAhead, vodAhead), resume: cmp.Or(m.vodResume, vodResume), budget: vodBudget(m.resources.MaxSessionBytes)}
	if spec.SharedOutput && spec.ReserveSlot {
		v.segmentWork = make(chan struct{}, 1)
	}
	if spec.Video.Copy {
		if len(o.Keyframes) < 2 {
			return nil, errors.New("vod: copied video needs its keyframes")
		}
		v.bounds = copyPlan(o.Keyframes, dur, vodSegmentSeconds*1e6)
		if !m.noPackager {
			if p, err := newPackager(spec, v.bounds); err == nil {
				v.pkg = p
			} else if spec.Audio.Copy {
				m.log.Info("ffmpeg copies the play", "session", s.ID, "reason", err)
			}
		}
	} else {
		v.bounds = gridPlan(dur, vodSegmentSeconds*1e6)
	}
	v.startupIndex = v.segmentAt(spec.StartMs * 1000)
	v.viewerCtx, v.viewerCancel = context.WithCancel(ctx)
	return v, nil
}

// Segments is how many segments the playlist lists.
func (v *vodState) Segments() int { return len(v.bounds) - 1 }

// vodBudget is how many bytes of pieces a VOD session keeps under the
// per-session storage limit (zero for none).
func vodBudget(limit int64) int64 {
	if limit <= 0 {
		return 0
	}
	return int64(float64(limit) * vodBudgetShare)
}

func (v *vodState) segmentAt(us int64) int {
	k := sort.Search(len(v.bounds), func(i int) bool { return v.bounds[i] > us }) - 1
	return min(max(k, 0), v.Segments()-1)
}

// waitLocked is what to wait on for something new.
func (v *vodState) waitLocked() <-chan struct{} {
	if v.changed == nil {
		v.changed = make(chan struct{})
	}
	return v.changed
}

// notifyLocked wakes the requests waiting for something new.
func (v *vodState) notifyLocked() {
	if v.changed != nil {
		close(v.changed)
	}
	v.changed = make(chan struct{})
}

// startRunLocked starts ffmpeg for segment k, stopping the current run. It
// starts at k, or a segment before when that keeps the audio continuous
// (runFromLocked).
func (v *vodState) startRunLocked(k int) error {
	if v.ctx.Err() != nil {
		return ErrStopped
	}
	if v.run != nil {
		v.run.cancel()
		<-v.run.done // do not overlap processes while seeking
		// Nothing looks at its playlist once it is replaced, so what it
		// finished after the last look would stay on disk.
		v.dropUnlistedLocked(v.run)
	}
	k = v.runFromLocked(k)
	if leave, must := v.leavingLocked(); leave {
		if err := v.moveLocked(must); err != nil {
			return err
		}
	}
	if !v.m.reserveRun(v.s) {
		return v.m.tooMany()
	}
	v.dropPartialAheadLocked(k)
	defer v.s.starting.Store(false)
	release, err := v.processSlot()
	if err != nil {
		return err
	}
	v.s.timing.Load().Mark("process_slot")
	v.runs++
	from, target := v.seekTarget(k)
	r := &vodRun{n: v.runs, seg: k, from: from, startUs: v.bounds[k], next: v.bounds[k], done: make(chan struct{})}
	spec := v.spec
	spec.StartMs = target / 1000
	spec.preRollMs = v.preRollLocked(from, target) / 1000
	if spec.preRollMs > 0 && spec.Video.Copy {
		spec.keyUs = from
	}
	r.ragged = spec.StartMs > 0
	if err := v.launchLocked(r, spec, release); err != nil {
		return err
	}
	v.run = r
	v.notifyLocked()
	v.m.log.Info("playback run started", "session", v.s.ID, "run", r.n, "segment", k, "start_ms", spec.StartMs, "encoder", v.s.Encoder)
	go v.watch(r)
	return nil
}

// launchLocked starts ffmpeg for run r of the session with spec, on the
// session's machine, holding a process slot it gives back through release
// when ffmpeg exits. When ffmpeg exits by itself the run's playlist is
// finished; when the server stops it, what it left part way is deleted.
func (v *vodState) launchLocked(r *vodRun, spec Spec, release func()) error {
	spec.run = r.n
	spec.soundOnly = r.sound != nil
	ctx, cancel := context.WithCancel(v.ctx)
	r.cancel = cancel
	r.machine = v.machine
	r.started = v.m.recovery.gpu.clock()
	v.s.outMs.Store(0)
	v.s.runStart.Store(spec.StartMs)
	// A download must never slow a play down, and someone is waiting for it.
	low := v.spec.Download && !v.m.downloadsNormal.Load()
	proc, err := v.on(r.machine).Run(ctx, Job{Session: v.s.ID, Dir: v.s.Dir, Progress: &progressWriter{s: v.s}, LowPriority: low, Awaited: low, spec: spec})
	if err != nil {
		release()
		cancel()
		if v.ctx.Err() != nil {
			return ErrStopped
		}
		return fmt.Errorf("start ffmpeg: %w", err)
	}
	r.proc = proc
	v.s.timing.Load().Mark("ffmpeg")
	v.live.Add(1)
	v.goingMu.Lock()
	v.going = append(v.going, r)
	v.goingMu.Unlock()
	go func() {
		err := proc.Wait()
		release()
		if err == nil && ctx.Err() == nil {
			r.playlistMu.Lock()
			err = finishPlaylist(r.path(v.s.Dir, ".m3u8"))
			r.playlistMu.Unlock()
		}
		switch {
		case err == nil || ctx.Err() != nil:
		case errors.Is(err, ErrMachineGone):
			r.exitErr = err
			v.m.log.Warn("playback run's machine is gone; the play goes on elsewhere", logline.CodeKey, logline.CodeWorkerLeft, "session", v.s.ID, "run", r.n, "err", err)
		default:
			cause := causeOf(proc.Tail(), spec.Path)
			if r.machine != nil && cause == causeSource && causeOf("", spec.Path) != causeSource {
				// The file is here: it is the machine that can't read it.
				cause = causeUnknown
			}
			r.exitErr = &runFailure{err, cause}
			v.m.log.Error("playback run failed", logline.CodeKey, logline.CodePartFailed, "session", v.s.ID, "run", r.n, "encoder", v.m.encoderFor(spec), "cause", cause.String(), "err", err)
		}
		if ctx.Err() != nil {
			// A run stopped part way leaves the piece it was writing as a
			// .tmp file, and perhaps its playlist's, which nothing reads:
			// they would only take room.
			r.stopped = true
			tmps, _ := filepath.Glob(r.path(v.s.Dir, "-*.m4s.tmp"))
			tmps = append(tmps, r.path(v.s.Dir, ".m3u8.tmp"))
			for _, f := range tmps {
				_ = os.Remove(f)
			}
		}
		v.live.Add(-1)
		// It writes nothing more into the session's folder.
		v.goingMu.Lock()
		v.going = slices.DeleteFunc(v.going, func(x *vodRun) bool { return x == r })
		v.goingMu.Unlock()
		close(r.done)
	}()
	return nil
}

// processSlot holds one of this server's process slots for a run, until
// release; a run on another machine needs none (Session.elsewhere).
func (v *vodState) processSlot() (release func(), err error) {
	if v.s.elsewhere {
		return func() {}, nil
	}
	return v.m.processes.acquire(v.ctx)
}

// on is mach, or this server for nil.
func (v *vodState) on(mach Machine) Machine {
	if mach != nil {
		return mach
	}
	return localMachine{v.m}
}

// path is the file of run r's named by suffix: its playlist (.m3u8), init
// segment (-init.mp4) or pieces. A sound run's are s1…, a run's r1….
func (r *vodRun) path(dir, suffix string) string {
	prefix := "r"
	if r.sound != nil {
		prefix = "s"
	}
	return filepath.Join(dir, fmt.Sprintf("%s%d%s", prefix, r.n, suffix))
}

// vodPoll is how often a run's playlist is read for new pieces.
const vodPoll = 100 * time.Millisecond

// watch indexes the run's pieces as ffmpeg finishes them, until the run
// ends or another replaces it, and wakes the requests waiting for them.
// It is the one reader of the run's playlist, however many requests wait.
func (v *vodState) watch(r *vodRun) {
	t := time.NewTicker(vodPoll)
	defer t.Stop()
	for {
		finished := false
		select {
		case <-r.done:
			finished = true
		case <-t.C:
		}
		if !v.refreshRun(r, finished) || finished {
			return
		}
	}
}

// catchUp indexes what the session's run has written so far and brings the
// pieces within the byte budget now, rather than at the run's next look at
// its playlist. A run that copies can write many pieces between two looks,
// and the storage watchdog asks for this before it judges the folder.
//
// When the run is paused, by this look or an earlier one, catchUp waits up
// to vodStopWait for ffmpeg to exit and looks once more. ffmpeg goes on
// writing for a moment after it is told to stop, longer on a busy machine,
// and the folder measured in that moment holds pieces that the run's last
// look trims or deletes.
func (v *vodState) catchUp() {
	v.mu.Lock()
	r := v.run
	v.mu.Unlock()
	if r == nil {
		return
	}
	finished := r.finished()
	if !v.refreshRun(r, finished) || finished {
		return
	}
	v.mu.Lock()
	stopping := r.paused
	v.mu.Unlock()
	if !stopping {
		return
	}
	t := time.NewTimer(vodStopWait)
	defer t.Stop()
	select {
	case <-r.done:
		v.refreshRun(r, true)
	case <-t.C:
	}
}

// refreshRun indexes what is new of run r, which must still be the
// session's run, and wakes the waiting requests when there is something.
// It reports whether r is still the session's run.
func (v *vodState) refreshRun(r *vodRun, finished bool) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.run != r {
		return false
	}
	listed, init, failed, reached := r.listed, r.init, r.err != nil, r.reached
	v.refreshLocked()
	if v.run != r {
		// Its first piece had no audio and another run started in its
		// place (startEarlierLocked), with a watcher of its own.
		return false
	}
	if r.listed != listed {
		v.madeLocked(r, r.reached-max(reached, r.startUs))
	}
	now := time.Now()
	if !finished && r.err == nil && v.stalledLocked(r, now) {
		r.err = stalled(now.Sub(r.movedAt))
		r.cancel()
		v.m.log.Error("playback run failed", logline.CodeKey, logline.CodePartFailed, "session", v.s.ID, "run", r.n, "encoder", v.m.encoderFor(v.spec), "cause", causeHang.String(), "err", r.err)
	}
	if finished && r.stopped {
		v.dropUnlistedLocked(r)
	}
	if finished || r.listed != listed || r.init != init || (r.err != nil) != failed {
		v.notifyLocked()
	}
	if v.budget > 0 && v.bytes > v.budget {
		// Also once the run has ended: a run that copies the video can make
		// many pieces between two looks at its playlist.
		v.fitBudgetLocked(r)
	}
	if !finished && !r.paused && v.head > 0 && r.reached-v.head > v.ahead.Microseconds() {
		// Far enough ahead of the player: stop, keeping the pieces, until
		// requests come close (requested).
		r.paused = true
		r.cancel()
		v.m.log.Info("playback run paused ahead of the player", "session", v.s.ID, "run", r.n, "reached_ms", r.reached/1000, "requested_ms", v.head/1000)
	}
	return true
}

// fitBudgetLocked brings the session's pieces back within its byte budget
// and pauses run r, the session's run, when it cannot go on. Pieces behind
// the player go first, down to half the budget so that the run has room to
// go on; then, if that is not enough, pieces furthest ahead of the player,
// which a run makes again when the player gets there.
func (v *vodState) fitBudgetLocked(r *vodRun) {
	v.shedBehindLocked(v.budget / 2)
	trimmed := false
	if v.bytes > v.budget {
		kept := len(v.pieces)
		for kept > 0 && v.bytes > v.budget && v.pieces[kept-1].start >= v.head {
			kept--
			v.dropLocked(v.pieces[kept])
			trimmed = true
		}
		clear(v.pieces[kept:])
		v.pieces = v.pieces[:kept]
		// The run goes on, when it does, from the end of what is left of it.
		reached := r.startUs
		for _, p := range v.pieces {
			if p.run == r {
				reached = max(reached, p.end)
			}
		}
		r.reached = min(r.reached, reached)
	}
	// Shedding behind may have made room enough for the run to go on; if
	// not, it pauses, as it does when its own end was cut.
	if !r.paused && (trimmed || v.bytes > v.budget) {
		r.paused, r.full = true, true
		r.cancel()
		v.m.log.Info("playback run paused at the session's byte budget", "session", v.s.ID, "run", r.n, "reached_ms", r.reached/1000,
			"requested_ms", v.head/1000, "bytes", v.bytes, "byte_budget", v.budget)
	}
}

// dropUnlistedLocked deletes the pieces run r, which has ended, finished
// but the session never indexed: ffmpeg was stopped between finishing a
// piece and listing it, or the run was replaced before the session looked
// at its playlist again. Nothing indexes them later, and until the session
// ended they took room under its storage limit, more with every stop.
// ffmpeg numbers a run's pieces from 0 in the order it lists them, so they
// are the ones from r.listed on.
func (v *vodState) dropUnlistedLocked(r *vodRun) {
	prefix := filepath.Base(r.path(v.s.Dir, "-"))
	files, _ := filepath.Glob(filepath.Join(v.s.Dir, prefix+"*.m4s"))
	for _, f := range files {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), prefix), ".m4s"))
		if err == nil && n >= r.listed {
			_ = os.Remove(f)
		}
	}
}

// shedBehindLocked deletes pieces behind the player, oldest first, until
// the session's pieces fit in target bytes or none behind are left. It
// keeps the segment before the latest asked for, whose pieces a request
// may be about to read.
func (v *vodState) shedBehindLocked(target int64) {
	if v.head <= 0 {
		return
	}
	k := v.segmentAt(v.head - 1)
	cutoff := v.bounds[max(k-1, 0)]
	kept := v.pieces[:0]
	for _, p := range v.pieces {
		if v.bytes > target && p.end <= cutoff {
			v.dropLocked(p)
			continue
		}
		kept = append(kept, p)
	}
	clear(v.pieces[len(kept):])
	v.pieces = kept
}

// requested notes that segment k was asked for, and starts a paused run
// again from where it stopped when k is within v.resume of that. A request
// far past it is a seek, which ensureLocked handles.
func (v *vodState) requested(k int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.head = v.bounds[k+1]
	r := v.run
	if r == nil || !r.paused || r.failed() != nil {
		return
	}
	at := v.bounds[k]
	if at < r.reached-v.resume.Microseconds() || at > r.reached+vodLookahead.Microseconds() {
		return
	}
	if low := v.budget / 2; r.full && v.bytes > low {
		// Paused at the byte budget: go on once there is room for the run
		// to make a fair stretch before it pauses again, rather than
		// restarting ffmpeg for every segment, or once the player is
		// about to run out of pieces.
		v.shedBehindLocked(low)
		if v.bytes > low && at < r.reached-vodBudgetRefill.Microseconds() {
			return
		}
	}
	next := v.segmentAt(r.reached)
	if err := v.startRunLocked(next); err != nil {
		// The pieces there still serve; a request past them tries again.
		v.m.log.Warn("playback run could not go on", "session", v.s.ID, "segment", next, "err", err)
		return
	}
	v.m.log.Info("playback run goes on", "session", v.s.ID, "segment", v.run.seg, "requested_ms", v.head/1000)
}

// runFromLocked is the segment a run for segment k starts at: k, or the
// segment before where the pieces already made end at k's start, as when a
// paused run goes on there. A seeked run's first piece does not continue
// the piece before it (partial), and a player going from one to the other
// skips sound, hears it twice or drops frames. The run's later pieces do
// continue each other, and they continue an earlier run's pieces as well,
// because every run puts the same frames in the same pieces: copied
// streams are the file's own frames, converted video has its keyframes at
// the same times, and converted audio is cut into the same frames by every
// run (AudioPlan.frameGrid). So the run starts a segment early, its copy of
// that segment is dropped as already made, and the pieces meet where two
// of its own would. Copied sound can still put a frame that starts on the
// keyframe on the other side of it, and joinLocked mends that.
//
// What a run from k did instead, where a play's run went on. With copied
// video and converted audio, whose audio starts on the seek target after
// the keyframe (seekTarget), a Google TV Streamer skipped 0.56 s and
// dropped a frame at about half of them (2026-12-07). With converted video
// and copied audio, ffmpeg cut the video on the seek and started the audio
// at the keyframe it had seeked the file to, 2 s earlier in a film with a
// keyframe every 2 s, and the Streamer repeated those 2 s every time,
// about every 86 s (2026-12-10). With both converted, 50 to 85 ms of sound
// were missing. With both copied, the frames stored after the keyframe and
// shown before it, two in a test file with B-frames, came with times
// ffmpeg had moved onto the keyframe's, and were not shown.
//
// Where nothing ends at k, as after a seek, the run starts at k: the player
// starts there, and plays nothing before it. A piece already made at k
// counts only when whole: a seeked run's first piece is partial, and this
// run's copy takes its place (refreshLocked). Without that, a run that went
// on at k after another had started there kept the first one's gap
// (2026-12-10).
func (v *vodState) runFromLocked(k int) int {
	if k == 0 {
		return k
	}
	at, tol := v.bounds[k], vodTolerance.Microseconds()
	ends := false
	for _, p := range v.pieces {
		if p.start >= at-tol && p.start <= at+v.slack() && !p.partial() {
			return k // a run from k makes nothing new before it
		}
		if p.end >= at-tol && p.end <= at+tol {
			ends = true
		}
	}
	if !ends {
		return k
	}
	return k - 1
}

// dropPartialAheadLocked deletes the partial pieces after segment k's
// start, where a run is about to start: it makes them again, whole, as it
// passes. Left there, a request finds the old piece before the run reaches
// it, and the player goes into it from the run's piece before: a play that
// started in the middle of the film and was then taken back a little
// skipped or repeated sound where it had started.
func (v *vodState) dropPartialAheadLocked(k int) {
	after := v.bounds[k] + v.slack()
	kept := v.pieces[:0]
	for _, p := range v.pieces {
		if p.start > after && p.partial() {
			v.dropLocked(p)
			v.forgetJoinedLocked(nil)
			continue
		}
		kept = append(kept, p)
	}
	clear(v.pieces[len(kept):])
	v.pieces = kept
}

// seekTarget is where a run for segment k starts: from, the keyframe its
// video begins at, and target, where it asks ffmpeg to seek, both in µs.
// Copied video starts at the keyframe before the target, but ffmpeg backs
// a seek off by 3/23 s (130 ms) when the video has B-frames and the
// container is not seeked by presentation time, as Matroska is not, so a
// target right on a keyframe lands one early. The target therefore sits
// between the run's first keyframe and the next: half way, at most half a
// second in. A transcode starts on the dot.
//
// The run's first keyframe is the segment's own unless a short gap follows
// it (runGap), as where a scene cut comes a few frames after it, or a run
// from it has already failed at its first piece (noStart): then it is the
// nearest keyframe before with a long enough gap, and the run makes a few
// pieces before the segment.
func (v *vodState) seekTarget(k int) (from, target int64) {
	t := v.bounds[k]
	if !v.spec.Video.Copy || t == 0 {
		return t, t
	}
	keys := v.opts.Keyframes
	i := sort.Search(len(keys), func(i int) bool { return keys[i] > t })
	from, gap := t, int64(1_000_000)
	if i < len(keys) {
		gap = keys[i] - t
	}
	if need := v.runGap(); gap < need || v.noStart[t] {
		own := gap
		if v.noStart[t] {
			gap = 0 // any keyframe a run can start at is better
		}
		// The latest keyframe within vodRunBack whose gap is long enough,
		// or failing that the one with the longest.
		for j := i - 1; j >= 0 && keys[j] >= t-vodRunBack.Microseconds(); j-- {
			if keys[j] >= t || v.noStart[keys[j]] {
				continue // the segment's own keyframe (from already), or one a run failed at
			}
			if g := keys[j+1] - keys[j]; g > gap {
				from, gap = keys[j], g
				if g >= need {
					break
				}
			}
		}
		if from == t {
			gap = own // nowhere else to start
		}
	}
	if from <= 0 {
		return 0, 0
	}
	if seeksByBytes(v.spec.Path) {
		// The run reads from before the keyframe (preRollLocked) and drops
		// the sound before this, so the sound starts right at it.
		if at, ok := v.spec.Audio.frameAtOrBefore(from); ok {
			return from, at
		}
		return from, from
	}
	target = from + min(gap/2, 500_000)
	// Converted audio starts on a frame boundary every run shares
	// (AudioPlan.frameGrid): the one before the target, so that the audio
	// starts no later than it did, unless that is too close to the keyframe
	// for ffmpeg's back-off.
	if at, ok := v.spec.Audio.frameAtOrBefore(target); ok && at >= from+vodSeekClear.Microseconds() {
		return from, at
	}
	return from, target
}

// vodKeyPreRoll is how much before its keyframe a run of copied video reads
// an MPEG stream: more than ffmpeg's 130 ms back-off (seekTarget) and the
// video's reorder delay together, and little enough to read again.
const vodKeyPreRoll = time.Second

// preRollLocked is how much earlier than target, in µs, a run reads a file
// ffmpeg can't seek to a keyframe in (seeksByBytes). Copied video is read
// from a second before the run's own keyframe, and dropped until it
// (fromKeyframe). Converted video reads from before any keyframe that its
// first frame may need, and drops what comes before it.
func (v *vodState) preRollLocked(from, target int64) int64 {
	if target <= 0 || !seeksByBytes(v.spec.Path) {
		return 0
	}
	if !v.spec.Video.Copy {
		return min(max(v.preRoll, vodPreRoll).Microseconds(), target)
	}
	return target - max(from-vodKeyPreRoll.Microseconds(), 0)
}

// readEarlierLocked has the session's next runs read from further back, and
// reports whether that is new: run r converted video from a file it can't
// seek to a keyframe in, and the next keyframe came after the segment's
// start.
func (v *vodState) readEarlierLocked(r *vodRun) bool {
	if v.spec.Video.Copy || r.startUs <= 0 || v.preRoll >= vodLongPreRoll || !seeksByBytes(v.spec.Path) {
		return false
	}
	v.preRoll = vodLongPreRoll
	return true
}

// runGap is the shortest gap after a keyframe that a copy run can start
// at. Half of it has to be past ffmpeg's 130 ms back-off (seekTarget), and
// the other half has to be longer than the video's reorder delay, which
// can be five or six frames in an open GOP: audio converted from the target
// on reaches the first piece only after the decode time of the keyframe
// that ends it, which comes that much before its presentation time. A
// first piece without audio leaves ffmpeg unable to write the init segment
// for AC-3 or E-AC-3 (it needs a frame of the audio to describe it): the
// init it writes stops part way, without the audio track's start, and the
// run's audio was then placed as if the run had started at the beginning
// of the file. A Google TV Streamer playing a film with scene cuts just
// after keyframes froze, picture buffered and no sound, at three such runs
// in a row (2026-12-10).
func (v *vodState) runGap() int64 {
	fps := v.opts.FrameRate
	if fps <= 0 {
		fps = 24
	}
	return max(int64(320_000), int64(12e6/fps))
}

// errInitUnfinished is a run's init segment that ffmpeg stopped writing
// part way: the run's first piece had none of its audio (runGap).
var errInitUnfinished = errors.New("ffmpeg did not finish it")

// startEarlierLocked starts the segment of run r, the session's run, again
// from an earlier keyframe, and reports whether it did. It is for a run
// whose first piece ffmpeg cut before any of its audio, so that it could
// not finish the init segment. seekTarget keeps runs away from the
// keyframes it can see a short gap after, but a file's index need not list
// every keyframe ffmpeg cuts at: an MKV made from a streaming service's
// episode listed one every 2 s, from the stream's own markers, and had
// others at scene cuts, which ffmpeg finds in the video itself. A play
// resumed at a listed keyframe with a scene cut inside the next half second
// failed with "unusable init segment" every time it was tried, and so did
// each run that went on at one, about one in seventeen (2026-12-10).
//
// A run from the keyframe before has its audio going by the time it
// reaches the cut. The keyframe is remembered (noStart), so later runs of
// this session start before it at once.
func (v *vodState) startEarlierLocked(r *vodRun) bool {
	if !v.spec.Video.Copy || r.from <= 0 || r.tries >= vodStartTries {
		return false
	}
	if v.noStart == nil {
		v.noStart = map[int64]bool{}
	}
	v.noStart[r.from] = true
	from, target := v.seekTarget(r.seg)
	if v.noStart[from] {
		return false // no other keyframe near enough to start at
	}
	if err := v.startRunLocked(r.seg); err != nil {
		v.m.log.Warn("playback run could not start earlier", "session", v.s.ID, "run", r.n, "err", err)
		return false
	}
	v.run.tries = r.tries + 1
	v.m.log.Warn("playback run's first piece had no audio; started again from the keyframe before",
		"session", v.s.ID, "run", r.n, "keyframe_ms", r.from/1000, "again", v.run.n, "start_ms", target/1000)
	return true
}

// anchor is where a run really started, from its init's edit list (in
// milliseconds) snapped to the keyframe or grid time it must be. Copied
// video starts at a keyframe: the one nearest the edit list's start, which
// need not be the first within the tolerance (nearestKeyframe). A UHD
// film's play failed at runs that started a frame after another keyframe,
// twice in an evening, on every retry and when started afresh there.
func (v *vodState) anchor(startUs int64) int64 {
	tol := 50 * time.Millisecond.Microseconds()
	if v.spec.Video.Copy {
		if i, ok := nearestKeyframe(v.opts.Keyframes, startUs, tol); ok {
			return v.opts.Keyframes[i]
		}
		return startUs
	}
	k := v.segmentAt(startUs + tol)
	if b := v.bounds[k]; startUs >= b-tol && startUs <= b+v.slack() {
		return b
	}
	return startUs
}

// playlistEntry is a piece as the run's playlist lists it.
type playlistEntry struct {
	dur  float64
	name string
}

// newEntriesLocked reads the pieces added to run r's playlist since the
// last read. ffmpeg rewrites the playlist whole each time but only ever
// adds pieces to it; its header can change length (the target duration
// grows), so the read goes on from where it ended only while the line it
// ended on is still there, and starts again from the top otherwise.
func (v *vodState) newEntriesLocked(r *vodRun) []playlistEntry {
	r.playlistMu.Lock()
	defer r.playlistMu.Unlock()
	f, err := openPlaylist(r.path(v.s.Dir, ".m3u8"))
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	if r.plOffset > 0 {
		last := []byte(r.plLast + "\n")
		got := make([]byte, len(last))
		if _, err := f.ReadAt(got, r.plOffset-int64(len(last))); err != nil || !bytes.Equal(got, last) {
			r.plOffset = 0
		}
	}
	if _, err := f.Seek(r.plOffset, io.SeekStart); err != nil {
		return nil
	}
	skip := 0
	if r.plOffset == 0 {
		skip = r.listed // a read from the top passes what is indexed
	}
	var out []playlistEntry
	var dur float64
	pos := r.plOffset
	rd := bufio.NewReader(f)
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			break // the end, or a line not finished yet
		}
		pos += int64(len(line))
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "#EXTINF:"):
			d, _, _ := strings.Cut(strings.TrimPrefix(t, "#EXTINF:"), ",")
			dur, _ = strconv.ParseFloat(d, 64)
		case t != "" && !strings.HasPrefix(t, "#"):
			if skip > 0 {
				skip--
			} else {
				out = append(out, playlistEntry{dur, t})
			}
			r.plOffset, r.plLast = pos, strings.TrimSuffix(line, "\n")
		}
	}
	return out
}

// refreshLocked indexes the pieces the current run has finished.
func (v *vodState) refreshLocked() {
	r := v.run
	if r == nil || r.err != nil {
		return
	}
	// Seen before its playlist is read: once ffmpeg has exited the playlist
	// lists every piece, and the last ends where the video does.
	ended, failed := false, false
	if r.finished() && !r.stopped {
		_, failed = errors.AsType[*runFailure](r.exitErr)
		ended = r.exitErr == nil
	}
	if r.init == nil {
		// The playlist appears after the first piece, so once it is there
		// the init segment is whole.
		if _, err := os.Stat(filepath.Join(v.s.Dir, fmt.Sprintf("r%d.m3u8", r.n))); err != nil {
			return
		}
		b, err := ReadShared(filepath.Join(v.s.Dir, fmt.Sprintf("r%d-init.mp4", r.n)))
		if err != nil {
			return
		}
		in, err := parseInit(b)
		switch {
		case err != nil:
		case in.Video == 0:
			err = errors.New("no video track")
		case !in.Fragmented:
			// ffmpeg stopped writing it part way (runGap): the tracks'
			// timing in it is wrong, and players refuse it.
			err = errInitUnfinished
		}
		if errors.Is(err, errInitUnfinished) && v.startEarlierLocked(r) {
			return // another run has taken its place
		}
		if err != nil {
			// Nothing this run makes can be served: stop it, and fail the
			// requests waiting for it now rather than when they time out.
			r.err = fmt.Errorf("unusable init segment: %w", err)
			r.cancel()
			v.m.log.Error("playback run failed", logline.CodeKey, logline.CodePartFailed, "session", v.s.ID, "run", r.n, "err", r.err)
			return
		}
		if v.init != nil && (r.machine != v.initOn || v.stepped) && !bytes.Equal(v.init, in.Stripped) {
			// The play moved to a machine whose encoder writes another init
			// segment, or its frames moved to the processor and the encoder
			// then writes another: its pieces can't follow the ones the
			// player has. The session ends, every request saying so, and the
			// play starts again as a new one.
			r.err = fmt.Errorf("%w: the init segment %s made differs from the one %s made", ErrStopped, v.on(r.machine).Name(), v.on(v.initOn).Name())
			r.cancel()
			v.m.log.Warn("playback session ends: its new pieces can't follow the last ones, and the play starts again", "session", v.s.ID, "run", r.n, "err", r.err)
			v.m.Stop(v.s.ID)
			return
		}
		r.init = &in
		// ffmpeg may have started before the segment asked for (a copy
		// seek lands on a keyframe at or before its target); the pieces
		// count from where it really did.
		r.next = v.anchor(in.Tracks[in.Video].StartUs)
		r.startUs = r.next
		if in.Audio != 0 {
			r.audioFrom = in.Tracks[in.Audio].StartUs
		}
		if r.seg == 0 {
			// It was not seeked, so nothing comes before its first piece.
			v.videoStart = r.startUs
		}
		if v.init == nil {
			v.init, v.video, v.audio = in.Stripped, in.Video, in.Audio
			v.initOn = r.machine
		} else if !bytes.Equal(v.init, in.Stripped) && !v.warnInit {
			v.warnInit = true
			v.m.log.Warn("playback run's init segment differs from the first run's", "session", v.s.ID, "run", r.n)
		}
	}
	// A piece starts where the one before it ended, and the first where the
	// run started: ffmpeg's durations are the gaps between the keyframes'
	// own timestamps. The fragments cannot say: the muxer rewrites the
	// first frame's presentation time to the earliest in the piece, which
	// in an open GOP (x265's default) is a leading frame before the keyframe.
	tol := vodTolerance.Microseconds()
	for _, e := range v.newEntriesLocked(r) {
		path := filepath.Join(v.s.Dir, e.name)
		p := &vodPiece{start: r.next, file: path, run: r}
		st, statErr := os.Stat(path)
		if statErr == nil {
			p.size = st.Size()
		}
		p.end = p.start + int64(math.Round(e.dur*1e6))
		r.next = p.end
		r.listed++
		r.reached = max(r.reached, p.end)
		if errors.Is(statErr, os.ErrNotExist) {
			// Deleted as never listed (dropUnlistedLocked), when a look at
			// the playlist failed: a later run makes it again.
			r.trimmed = true
			continue
		}
		i := sort.Search(len(v.pieces), func(i int) bool { return v.pieces[i].start >= p.start-tol })
		if i < len(v.pieces) && v.pieces[i].start <= p.start+tol {
			if old := v.pieces[i]; old.partial() && !p.partial() {
				// The copy already made lacks the start of its audio, and
				// served after the piece before it, the player skips that:
				// this run's copy is whole.
				v.dropLocked(old)
				v.pieces[i] = p
				v.bytes += p.size
				v.forgetJoinedLocked(nil)
				v.joinLocked(i)
				continue
			}
			v.tailOfLocked(r, path, i)
			_ = os.Remove(path) // already have it from an earlier run
			continue
		}
		v.pieces = slices.Insert(v.pieces, i, p)
		v.bytes += p.size
		v.joinLocked(i)
	}
	if ended && r.listed > 0 {
		v.videoEnd = r.next
	}
	if failed {
		v.dropCutLocked(r)
	}
}

// dropCutLocked deletes the last piece of run r, which failed, unless it
// ends where a segment does. ffmpeg that gives up part way still finishes
// the piece it was writing and lists it, shorter than it should be: kept, it
// stands in the place of the whole one another run makes, and its segment
// can never be put together.
func (v *vodState) dropCutLocked(r *vodRun) {
	tol := vodTolerance.Microseconds()
	i := slices.IndexFunc(v.pieces, func(p *vodPiece) bool { return p.run == r && p.end == r.next })
	if i < 0 {
		return
	}
	end := v.pieces[i].end
	b := sort.Search(len(v.bounds), func(b int) bool { return v.bounds[b] >= end-v.slack() })
	if b < len(v.bounds) && v.bounds[b] <= end+tol {
		return
	}
	v.dropLocked(v.pieces[i])
	v.pieces = slices.Delete(v.pieces, i, i+1)
	v.forgetJoinedLocked(nil)
}

// slack is how late after a boundary a segment's first piece may start: a
// forced keyframe falls on the first frame at or after the grid time.
func (v *vodState) slack() int64 {
	fps := v.opts.FrameRate
	if fps <= 0 {
		fps = 10
	}
	return max(int64(1.2e6/fps), vodTolerance.Microseconds())
}

// chainLocked returns the pieces that cover segment k, if all are there:
// the piece that starts at the boundary (or up to a frame after it) and
// the pieces joined to it up to the next boundary. Segment 0 starts with
// the video's first frame, wherever that is, and the last segment ends with
// its last.
func (v *vodState) chainLocked(k int) ([]*vodPiece, bool) {
	tol := vodTolerance.Microseconds()
	from, to := v.bounds[k], v.bounds[k+1]
	if k == 0 && v.videoStart < to {
		from = max(from, v.videoStart)
	}
	last := k == v.Segments()-1
	var out []*vodPiece
	cur, late := from, v.slack()
	i := sort.Search(len(v.pieces), func(i int) bool { return v.pieces[i].start >= cur-tol })
	for i < len(v.pieces) && v.pieces[i].start <= cur+late {
		late = tol // after the first piece, pieces follow each other exactly
		p := v.pieces[i]
		out = append(out, p)
		cur = p.end
		if cur >= to-tol {
			return out, true
		}
		i++
	}
	// The last segment ends where the video does, which may be before the
	// file's duration: it is whole once its pieces reach there, whichever
	// run made them. It used to be whole only once the session's run had
	// made its last piece and ended; a play taken back a segment near the
	// end kept its first run's pieces of the last segment, as the run from
	// the segment before made them again and dropped its copies, and was
	// told the segment could not be made (2026-12-15).
	if last && len(out) > 0 && v.videoEnd > 0 && cur >= v.videoEnd-tol {
		return out, true
	}
	return nil, false
}

// ensureLocked starts a run at k unless the current one will reach k soon.
// Starting one is a seek, or a run that ended or was trimmed: pieces more
// than v.ahead past k go, as a run playing from k would not have made them.
func (v *vodState) ensureLocked(k int) error {
	if r := v.run; r != nil && !r.finished() && r.seg <= k && !r.passed(v.bounds[k+1]) {
		reached := max(r.reached, r.startUs)
		wait := time.Duration(v.bounds[k]-reached)*time.Microsecond <= vodLookahead
		if v.spec.SharedOutput && v.spec.ReserveSlot && r.seg != k {
			// A private ladder promises cold-rung capacity. At a slow
			// encoder, 45 seconds of timeline is far longer than the
			// request's readiness budget. Include the segment's end and
			// reserve half the timeout for startup/encoding after a seek.
			// Never restart the run already producing this exact segment.
			speed, _ := v.s.Progress()
			if math.IsNaN(speed) || math.IsInf(speed, 0) || speed <= 0 || speed > 1 {
				speed = 1
			}
			remaining := time.Duration(v.bounds[k+1]-reached) * time.Microsecond
			budget := vodWait
			if v.s.ladder.Load() != nil {
				budget = ladderSegmentDeadline
			}
			// Keep the run already reaching this segment. Restarting at an
			// adjacent boundary throws away AAC priming and opens an audible
			// gap under load. The caller's deadline still bounds the wait.
			adjacent := v.bounds[k] <= reached+v.slack()
			wait = wait && (adjacent || remaining <= time.Duration(float64(budget/2)*speed))
		}
		if wait {
			return nil
		}
	}
	v.dropAheadLocked(k)
	return v.startRunLocked(k)
}

// dropAheadLocked deletes pieces that start more than v.ahead past
// segment k's end.
func (v *vodState) dropAheadLocked(k int) {
	cutoff := v.bounds[k+1] + v.ahead.Microseconds()
	kept := v.pieces[:0]
	for _, p := range v.pieces {
		if p.start > cutoff {
			v.dropLocked(p)
			continue
		}
		kept = append(kept, p)
	}
	clear(v.pieces[len(kept):])
	v.pieces = kept
}

// Segment returns segment k, starting or moving ffmpeg as needed and
// waiting for it. The bytes may be shared with other requests: do not
// change them.
func (v *vodState) Segment(ctx context.Context, k int) ([]byte, error) {
	if k < 0 || k >= v.Segments() {
		return nil, os.ErrNotExist
	}
	if v.spec.sharedKey != "" && v.m.renditions != nil {
		if err := v.sharedSourceUnchanged(); err != nil {
			return nil, err
		}
		// The cache has no viewer authority; the HTTP route still checks the
		// requesting session and counts every response independently.
		v.requested(k)
		if k == v.startupIndex {
			_, segment, err := v.sharedStartup(ctx)
			return segment, err
		}
		v.mu.Lock()
		initHash := v.startupHash
		v.mu.Unlock()
		if initHash == "" {
			if _, _, err := v.sharedStartup(ctx); err != nil {
				return nil, err
			}
			v.mu.Lock()
			initHash = v.startupHash
			v.mu.Unlock()
		}
		key := fmt.Sprintf("%s/init/%s/segment/%d", v.spec.sharedKey, initHash, k)
		b, release, err := v.sharedRendition(ctx, key,
			func(work context.Context) ([]byte, error) {
				b, err := v.segmentUncached(work, k)
				if err != nil {
					return nil, err
				}
				if err := v.sharedSourceUnchanged(); err != nil {
					return nil, err
				}
				if err := v.sharedGeneratedInitMatches(); err != nil {
					return nil, err
				}
				return b, nil
			}, validateRenditionFragment)
		if err == nil {
			// The response keeps one bounded copy after releasing the cache
			// pin; an eviction cannot invalidate bytes while HTTP writes.
			out := bytes.Clone(b)
			release()
			return out, nil
		}
		if !errors.Is(err, ErrStopped) || ctx.Err() != nil || v.viewerCtx.Err() != nil {
			return nil, err
		}
		// A different viewer's producer stopped during this request. This
		// viewer retains its own VOD worker and can make the missing segment.
	}
	return v.segmentUncached(ctx, k)
}

func (v *vodState) segmentUncached(ctx context.Context, k int) ([]byte, error) {
	body, err := v.body(ctx, k, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	return body.Bytes()
}

// segment returns segment k to send: with only its audio or its video
// track when the session sends them apart (SeparateAudio), and laid out
// over its pieces unless it comes from the shared cache.
func (v *vodState) segment(ctx context.Context, k int, audio bool) (*Body, error) {
	if k < 0 || k >= v.Segments() {
		return nil, os.ErrNotExist
	}
	if v.spec.sharedKey != "" && v.m.renditions != nil {
		b, err := v.Segment(ctx, k)
		if err == nil {
			b, err = v.track(b, false, audio)
		}
		if err != nil {
			return nil, err
		}
		return BytesBody(b), nil
	}
	// The tracks are known once the init segment is.
	if _, _, err := v.packagedInit(ctx); err != nil {
		return nil, err
	}
	id, err := v.trackID(audio)
	if err != nil {
		return nil, err
	}
	return v.body(ctx, k, id)
}

// prepare makes segment k ready to send, as a session's start does,
// without reading it into memory.
func (v *vodState) prepare(ctx context.Context, k int) error {
	if k < 0 || k >= v.Segments() {
		return os.ErrNotExist
	}
	body, err := v.body(ctx, k, 0)
	if err != nil {
		return err
	}
	return body.Close()
}

// body returns segment k, with only track id's samples when id is not 0:
// from the packager when it serves the session, else from ffmpeg's pieces.
func (v *vodState) body(ctx context.Context, k int, id uint32) (*Body, error) {
	if _, ok, err := v.packagedInit(ctx); ok {
		if err != nil {
			return nil, err
		}
		b, err := v.packagedBody(ctx, k, id)
		if !errors.Is(err, errUnpackable) {
			return b, err
		}
		v.dropPackager(err)
	}
	return v.segmentBody(ctx, k, id)
}

// segmentBody returns segment k laid out over its pieces, with only track
// id's samples when id is not 0, starting or moving ffmpeg as needed and
// waiting for it. The pieces stay on disk until the body is closed.
func (v *vodState) segmentBody(ctx context.Context, k int, id uint32) (*Body, error) {
	if v.segmentWork != nil {
		select {
		case v.segmentWork <- struct{}{}:
			defer func() { <-v.segmentWork }()
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-v.ctx.Done():
			return nil, ErrStopped
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	v.requested(k)
	j, ok := v.joinedSegment(k)
	if !ok {
		var err error
		if j, err = v.layOut(ctx, k); err != nil {
			return nil, err
		}
	}
	files, err := openPieces(j.chain)
	l := j.l
	if err == nil && id != 0 {
		l, err = l.track(id)
	}
	if err != nil {
		for _, f := range files {
			_ = f.Close()
		}
		v.unpin(j.chain)
		return nil, err
	}
	return &Body{l: l, files: files, done: func() { v.unpin(j.chain) }}, nil
}

// layOut lays out segment k from its pieces, once for the requests that
// ask for it together, and keeps it. It returns it with its pieces pinned
// for the caller.
func (v *vodState) layOut(ctx context.Context, k int) (joinedSegment, error) {
	chain, err := v.waitChain(ctx, k)
	if err != nil {
		return joinedSegment{}, err
	}
	r, err, _ := v.flight.Do(strconv.Itoa(k), func() (any, error) {
		if j, ok := v.keptSegment(k); ok {
			return j, nil
		}
		l, err := layoutPieces(chain)
		if err != nil {
			return nil, err
		}
		v.joins.Add(1)
		j := joinedSegment{k: k, chain: chain, l: l}
		v.mu.Lock()
		defer v.mu.Unlock()
		v.rememberLocked(j)
		return j, nil
	})
	v.mu.Lock()
	defer v.mu.Unlock()
	if err == nil {
		j := r.(joinedSegment)
		// Another request may have laid it out from pieces since let go.
		if pinLocked(j.chain) {
			v.unpinLocked(chain)
			return j, nil
		}
		err = fmt.Errorf("segment %d: its pieces went while it was laid out", k)
	}
	v.unpinLocked(chain)
	return joinedSegment{}, err
}

func (v *vodState) sharedSourceUnchanged() error {
	key, err := renditionContract(v.spec)
	if err != nil {
		return err
	}
	if key != v.spec.sharedKey {
		return errors.New("rendition source or output changed")
	}
	return nil
}

func (v *vodState) sharedGeneratedInitMatches() error {
	v.mu.Lock()
	init := v.init
	want := v.startupHash
	v.mu.Unlock()
	if init == nil || want == "" {
		return nil
	}
	sum := sha256.Sum256(init)
	if fmt.Sprintf("%x", sum) != want {
		return errors.New("rendition init changed across VOD runs")
	}
	return nil
}

func validateRenditionFragment(b []byte) error {
	boxes, err := mp4Boxes(b, 0, len(b))
	if err != nil {
		return err
	}
	fragments := 0
	for i, box := range boxes {
		switch box.typ {
		case "moof":
			if i+1 >= len(boxes) || boxes[i+1].typ != "mdat" || boxes[i+1].end == boxes[i+1].body {
				return errors.New("rendition fragment has no complete media payload")
			}
			fragments++
		case "mdat":
			if i == 0 || boxes[i-1].typ != "moof" {
				return errors.New("rendition media payload has no fragment")
			}
		}
	}
	if fragments == 0 {
		return errors.New("rendition segment has no media fragment")
	}
	return nil
}

// chainWait is one request's wait for a segment.
type chainWait struct {
	// restarted is set once it has started a run, which would do no better
	// a second time.
	restarted bool
	// waiting is set while it is in vodState.waits.
	waiting bool
}

// waitChain waits until the pieces of segment k are there, starting or
// moving ffmpeg as needed, and returns them pinned: unpin them once read.
func (v *vodState) waitChain(ctx context.Context, k int) ([]*vodPiece, error) {
	deadline := time.NewTimer(vodWait)
	defer deadline.Stop()
	w := &chainWait{}
	defer v.stopWaiting(w)
	for {
		chain, wake, err := v.tryChain(k, w)
		if chain != nil || err != nil {
			return chain, err
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-v.ctx.Done():
			return nil, ErrStopped
		case <-deadline.C:
			v.warnNotReady(k)
			return nil, fmt.Errorf("segment %d not ready after %s", k, vodWait)
		}
	}
}

// stopWaiting ends w's wait. If it was the latest, the one before it has
// its turn.
func (v *vodState) stopWaiting(w *chainWait) {
	if !w.waiting {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	i := slices.Index(v.waits, w)
	v.waits = slices.Delete(v.waits, i, i+1)
	if i > 0 && i == len(v.waits) {
		v.notifyLocked()
	}
}

// tryChain returns segment k's pieces, pinned, when they are all there;
// else it makes sure a run is on its way to them and returns what to wait on.
func (v *vodState) tryChain(k int, w *chainWait) ([]*vodPiece, <-chan struct{}, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.tryChainLocked(k, w)
}

func (v *vodState) tryChainLocked(k int, w *chainWait) ([]*vodPiece, <-chan struct{}, error) {
	chain, ok := v.chainLocked(k)
	if r := v.run; !ok && r != nil && r.finished() {
		// A run's watcher indexes its last pieces once it sees the run
		// end, a moment after ffmpeg exits. A request in that moment took
		// the run for one that had ended without making this segment, and
		// started converting it again although it was on disk: a busy test
		// runner caught it at a play's last segment (2026-12-11). Index
		// them first.
		v.refreshLocked()
		chain, ok = v.chainLocked(k)
	}
	if ok {
		for _, p := range chain {
			p.pins++
		}
		v.trimLocked(k)
		return chain, nil, nil
	}
	r := v.run
	if r != nil {
		if err := r.failed(); err != nil {
			v.run = nil
			if err := v.recoverLocked(r, k, err); err != nil {
				return nil, nil, err
			}
			// The play carries on from the first piece missing.
			r = nil
		}
	}
	if err := v.gaveUpLocked(k); err != nil {
		return nil, nil, err
	}
	if !w.waiting {
		w.waiting = true
		v.waits = append(v.waits, w)
	} else if r != nil && w != v.waits[len(v.waits)-1] {
		// A later request says where the player is now, and only it moves
		// the run. Two far apart each moved it back otherwise, woken by the
		// other's start, until both timed out (2026-12-31): an app hangs up
		// on what it asked for before a skip, but a proxy may not pass that
		// on. What this one started is gone when its turn comes.
		w.restarted = false
		return nil, v.waitLocked(), nil
	}
	// A run that has ended, or gone on past this segment, without making
	// it will not make it by waiting.
	if r != nil && (r.finished() || (r.seg <= k && r.passed(v.bounds[k+1]))) {
		if ((r.seg == k && !r.trimmed) || w.restarted) && !v.readEarlierLocked(r) {
			// It started here and went past this segment without making
			// it: another run would do the same.
			v.m.log.Warn("playback run went past a segment without making it", "session", v.s.ID, "run", r.n, "segment", k, "pieces", r.listed, "reached_ms", r.reached/1000)
			return nil, nil, fmt.Errorf("segment %d could not be made", k)
		}
		// Its pieces of this segment were trimmed, or it started after
		// it: start again here.
		if r.finished() {
			v.run = nil
		}
	}
	err := v.ensureLocked(k)
	if v.run != r {
		w.restarted = true
	}
	if err != nil {
		return nil, nil, err
	}
	return nil, v.waitLocked(), nil
}

// unpin lets the chain's pieces go, deleting those dropped meanwhile.
func (v *vodState) unpin(chain []*vodPiece) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.unpinLocked(chain)
}

func (v *vodState) unpinLocked(chain []*vodPiece) {
	for _, p := range chain {
		p.pins--
		if p.pins == 0 && p.dropped {
			_ = os.Remove(p.file)
		}
	}
}

// dropLocked deletes a piece's file, or leaves that to the last request
// reading it, and marks its run as no longer holding all it made.
func (v *vodState) dropLocked(p *vodPiece) {
	v.bytes -= p.size
	p.run.trimmed = true
	if p.pins > 0 {
		p.dropped = true
		v.forgetJoinedLocked(p)
		return
	}
	_ = os.Remove(p.file)
}

// pinLocked pins the chain's pieces again, unless one of them has been
// deleted.
func pinLocked(chain []*vodPiece) bool {
	for _, p := range chain {
		if p.dropped && p.pins == 0 {
			return false
		}
	}
	for _, p := range chain {
		p.pins++
	}
	return true
}

// joinedSegment returns segment k, with its pieces pinned for the caller,
// when it was laid out lately.
func (v *vodState) joinedSegment(k int) (joinedSegment, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, j := range v.joined {
		if j.k == k && pinLocked(j.chain) {
			return j, true
		}
	}
	return joinedSegment{}, false
}

// keptSegment is joinedSegment without the pins.
func (v *vodState) keptSegment(k int) (joinedSegment, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, j := range v.joined {
		if j.k == k {
			return j, true
		}
	}
	return joinedSegment{}, false
}

// rememberLocked keeps segment j, its pieces pinned, for the next request
// for it, and as many recent ones as fit vodJoinedSegments and
// vodJoinedBytes; those it lets go are unpinned.
func (v *vodState) rememberLocked(j joinedSegment) {
	if !pinLocked(j.chain) {
		return
	}
	kept := []joinedSegment{j}
	size := int64(0)
	for _, p := range j.chain {
		size += p.size
	}
	for _, old := range v.joined {
		for _, p := range old.chain {
			size += p.size
		}
		if old.k == j.k || len(kept) >= vodJoinedSegments || size > vodJoinedBytes {
			v.unpinLocked(old.chain)
			continue
		}
		kept = append(kept, old)
	}
	v.joined = kept
}

// forgetJoinedLocked lets go of the kept segments that hold piece p, or of
// every one when p is nil, so that their pieces leave the disk when the
// session drops them.
func (v *vodState) forgetJoinedLocked(p *vodPiece) {
	kept := v.joined[:0]
	for _, j := range v.joined {
		if p == nil || slices.Contains(j.chain, p) {
			v.unpinLocked(j.chain)
			continue
		}
		kept = append(kept, j)
	}
	clear(v.joined[len(kept):])
	v.joined = kept
}

// warnNotReady logs how far ffmpeg had got when a wait for segment k gave
// up: its speed and stderr tell a stalled encoder from a slow one.
func (v *vodState) warnNotReady(k int) {
	v.mu.Lock()
	r := v.run
	if r == nil {
		v.mu.Unlock()
		return
	}
	pieces, reached := r.listed, r.reached
	v.mu.Unlock()
	speed, _ := v.s.Progress()
	v.m.log.Warn("playback segment not ready", logline.CodeKey, logline.CodePartFailed, "session", v.s.ID, "segment", k, "run", r.n, "pieces", pieces, "reached_ms", reached/1000, "speed", speed, "stderr", r.proc.Tail())
}

// layoutPieces lays out the segment the pieces make, piece i as source i
// (segLayout): each piece's decode times made absolute by its run's init,
// and its fragments larger than fragmentMaxBytes cut to fit (limits.go).
// Only their moofs are read. The pieces must be pinned.
func layoutPieces(chain []*vodPiece) (segLayout, error) {
	var out segLayout
	for i, p := range chain {
		l, err := layoutPiece(p, i)
		if err != nil {
			return nil, err
		}
		out = append(out, l...)
	}
	return out, nil
}

func layoutPiece(p *vodPiece, src int) (segLayout, error) {
	f, err := OpenShared(p.file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	l, err := readLayout(f, st.Size(), src)
	if err == nil && p.join != nil {
		l, err = p.join.apply(l, p.run.init.Audio)
	}
	if err == nil {
		l, err = l.patch(*p.run.init)
	}
	if err != nil {
		return nil, err
	}
	return l.fit(*p.run.init, fragmentMaxBytes, fragmentEvery), nil
}

// openPieces opens the chain's piece files, in order.
func openPieces(chain []*vodPiece) ([]*os.File, error) {
	files := make([]*os.File, 0, len(chain))
	for _, p := range chain {
		f, err := OpenShared(p.file)
		if err != nil {
			for _, f := range files {
				_ = f.Close()
			}
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// trimLocked deletes pieces well behind segment k.
func (v *vodState) trimLocked(k int) {
	cutoff := v.bounds[k] - vodKeepBehind.Microseconds()
	kept := v.pieces[:0]
	for _, p := range v.pieces {
		if p.end < cutoff {
			v.dropLocked(p)
			continue
		}
		kept = append(kept, p)
	}
	clear(v.pieces[len(kept):])
	v.pieces = kept
}

// Init returns the init segment, waiting for the first run to write it.
func (v *vodState) Init(ctx context.Context) ([]byte, error) {
	if b, ok, err := v.packagedInit(ctx); ok {
		return b, err
	}
	deadline := time.NewTimer(vodWait)
	defer deadline.Stop()
	for {
		init, wake, err := v.tryInit()
		if init != nil || err != nil {
			return init, err
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-v.ctx.Done():
			return nil, ErrStopped
		case <-deadline.C:
			return nil, errors.New("no init segment yet")
		}
	}
}

func (v *vodState) sharedInit(ctx context.Context) ([]byte, error) {
	if v.spec.sharedKey == "" || v.m.renditions == nil {
		return v.Init(ctx)
	}
	if err := v.sharedSourceUnchanged(); err != nil {
		return nil, err
	}
	v.mu.Lock()
	init := bytes.Clone(v.startupInit)
	v.mu.Unlock()
	if init != nil {
		return init, nil
	}
	init, _, err := v.sharedStartup(ctx)
	return init, err
}

// sharedStartup is one cache flight for the init and the first segment.
// Keeping them together prevents simultaneous starts from choosing different
// viewers as producers for those two files. A cache hit starts no local run.
func (v *vodState) sharedStartup(ctx context.Context) ([]byte, []byte, error) {
	if err := v.sharedSourceUnchanged(); err != nil {
		return nil, nil, err
	}
	k := v.startupIndex
	key := fmt.Sprintf("%s/startup/%d", v.spec.sharedKey, k)
	b, release, err := v.sharedRendition(ctx, key,
		func(work context.Context) ([]byte, error) {
			if err := v.sharedSourceUnchanged(); err != nil {
				return nil, err
			}
			segment, err := v.segmentUncached(work, k)
			if err != nil {
				return nil, err
			}
			init, err := v.Init(work)
			if err != nil {
				return nil, err
			}
			if err := v.sharedSourceUnchanged(); err != nil {
				return nil, err
			}
			return packRenditionStartup(init, segment), nil
		}, func(b []byte) error { return validateRenditionStartup(b, v.opts.SeparateAudio) })
	if err == nil {
		init, segment, _ := unpackRenditionStartup(b)
		init, segment = bytes.Clone(init), bytes.Clone(segment)
		production, producedAt := v.m.renditions.preparation(key)
		release()
		parsed, err := parseInit(init)
		if err != nil || parsed.Video == 0 || (v.opts.SeparateAudio && parsed.Audio == 0) {
			return nil, nil, errors.New("shared rendition startup has incompatible tracks")
		}
		v.mu.Lock()
		if v.startupInit == nil {
			v.startupInit = bytes.Clone(init)
			sum := sha256.Sum256(init)
			v.startupHash = fmt.Sprintf("%x", sum)
		}
		v.startupVideo, v.startupAudio = parsed.Video, parsed.Audio
		v.startupProduction, v.startupProducedAt = production, producedAt
		v.video, v.audio = parsed.Video, parsed.Audio
		v.mu.Unlock()
		return init, segment, nil
	}
	if errors.Is(err, ErrStopped) && ctx.Err() == nil && v.viewerCtx.Err() == nil {
		segment, err := v.segmentUncached(ctx, k)
		if err != nil {
			return nil, nil, err
		}
		init, err := v.Init(ctx)
		if err == nil {
			parsed, parseErr := parseInit(init)
			if parseErr != nil || parsed.Video == 0 || (v.opts.SeparateAudio && parsed.Audio == 0) {
				return nil, nil, errors.New("shared rendition startup has incompatible tracks")
			}
			v.mu.Lock()
			v.startupInit = bytes.Clone(init)
			sum := sha256.Sum256(init)
			v.startupHash = fmt.Sprintf("%x", sum)
			v.startupVideo, v.startupAudio = parsed.Video, parsed.Audio
			v.mu.Unlock()
		}
		return init, segment, err
	}
	return nil, nil, err
}

func packRenditionStartup(init, segment []byte) []byte {
	b := make([]byte, 4, 4+len(init)+len(segment))
	binary.BigEndian.PutUint32(b, uint32(len(init)))
	b = append(b, init...)
	return append(b, segment...)
}

func unpackRenditionStartup(b []byte) ([]byte, []byte, error) {
	if len(b) < 5 {
		return nil, nil, errors.New("rendition startup is truncated")
	}
	n := int(binary.BigEndian.Uint32(b))
	if n == 0 || n >= len(b)-4 {
		return nil, nil, errors.New("rendition startup has invalid lengths")
	}
	return b[4 : 4+n], b[4+n:], nil
}

func validateRenditionStartup(b []byte, requireAudio bool) error {
	init, segment, err := unpackRenditionStartup(b)
	if err != nil {
		return err
	}
	if err := validateRenditionInit(init); err != nil {
		return err
	}
	parsed, err := parseInit(init)
	if err != nil || parsed.Video == 0 || (requireAudio && parsed.Audio == 0) {
		return errors.New("rendition startup has incompatible tracks")
	}
	return validateRenditionFragment(segment)
}

func validateRenditionInit(b []byte) error {
	boxes, err := mp4Boxes(b, 0, len(b))
	if err != nil {
		return err
	}
	ftyp, moov := false, false
	for _, box := range boxes {
		switch box.typ {
		case "ftyp":
			ftyp = true
		case "moov":
			moov = true
		}
	}
	if !ftyp || !moov {
		return errors.New("rendition init is missing file type or movie metadata")
	}
	return nil
}

// tryInit returns the init segment when a run has written it, else starts
// a run if none is on its way and returns what to wait on.
func (v *vodState) tryInit() ([]byte, <-chan struct{}, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.init != nil {
		return v.init, nil, nil
	}
	if v.run == nil {
		if err := v.startRunLocked(0); err != nil {
			return nil, nil, err
		}
	} else if err := v.run.failed(); err != nil {
		return nil, nil, err
	}
	return nil, v.waitLocked(), nil
}

// running reports whether ffmpeg is running for this session.
func (v *vodState) running() bool { return v.live.Load() > 0 }

// suspend stops ffmpeg and deletes the pieces; the next request starts again.
func (v *vodState) suspend() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.suspendLocked()
}

// suspendIdle suspends the session if no request has come since idle
// before now. It does not wait for the session's lock: a session busy now
// is not idle.
func (v *vodState) suspendIdle(now time.Time, idle time.Duration) bool {
	if !v.mu.TryLock() {
		return false
	}
	defer v.mu.Unlock()
	if now.Sub(time.Unix(0, v.s.last.Load())) <= idle || (v.run == nil && len(v.pieces) == 0 && len(v.soundRuns) == 0) {
		return false
	}
	v.suspendLocked()
	return true
}

func (v *vodState) suspendLocked() {
	v.forgetJoinedLocked(nil)
	var done []chan struct{}
	if r := v.run; r != nil {
		r.cancel()
		done = append(done, r.done)
		v.run = nil
	}
	var files []string
	for _, p := range v.pieces {
		if p.pins > 0 {
			p.dropped = true
		} else {
			files = append(files, p.file)
		}
	}
	v.pieces = nil
	v.bytes = 0
	v.stopSoundLocked(done, files)
}

// stopSoundLocked stops the packager's sound runs and, once they and the
// processes whose done channels are given have exited, deletes files and
// every file the sound runs made.
func (v *vodState) stopSoundLocked(done []chan struct{}, files []string) {
	var prefixes []string
	for _, r := range v.soundRuns {
		r.cancel()
		done = append(done, r.done)
		prefixes = append(prefixes, r.path(v.s.Dir, "-*"), r.path(v.s.Dir, ".m3u8*"))
	}
	v.soundRuns, v.soundRun = nil, nil
	v.notifyLocked()
	go func() {
		for _, d := range done {
			<-d
		}
		for _, p := range prefixes {
			more, _ := filepath.Glob(p)
			files = append(files, more...)
		}
		for _, f := range files {
			_ = os.Remove(f)
		}
	}()
}

// waitStopped waits, once the session's context has ended, until every
// run it launched has stopped writing into its folder: the current run and
// sound run, and those stopped before that may still be exiting, on this
// server or on a worker, which stops its run when told and sends nothing
// after. The session's folder is deleted after that (stopOneLocked).
// Before, it waited for the current runs alone, and a run paused for an
// idle player could still be writing as the folder was deleted, which
// Windows refuses ("The directory is not empty").
func (v *vodState) waitStopped() {
	v.mu.Lock()
	runs := []*vodRun{v.run, v.soundRun}
	v.mu.Unlock()
	for _, r := range runs {
		if r != nil {
			<-r.done
		}
	}
	for {
		v.goingMu.Lock()
		var r *vodRun
		if len(v.going) > 0 {
			r = v.going[0]
		}
		v.goingMu.Unlock()
		if r == nil {
			return
		}
		<-r.done
	}
}

// --- playlists ---

// Master is the master playlist: the video and its subtitle renditions.
func (v *vodState) Master() []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	names := map[string]int{}
	for _, t := range v.opts.Subtitles {
		name := t.Name
		if name == "" {
			name = "Subtitles"
		}
		if n := names[name]; n > 0 {
			names[name] = n + 1
			name = fmt.Sprintf("%s (%d)", name, n+1)
		} else {
			names[name] = 1
		}
		fmt.Fprintf(&b, "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=%q", name)
		if t.Language != "" {
			fmt.Fprintf(&b, ",LANGUAGE=%q", t.Language)
		}
		// DEFAULT=YES would switch subtitles on by themselves, and a
		// Matroska file's default flag is usually just the muxer's choice;
		// the apps decide from the decision's subtitles[].default instead.
		forced := "NO"
		if t.Forced {
			forced = "YES"
		}
		fmt.Fprintf(&b, ",DEFAULT=NO,AUTOSELECT=YES,FORCED=%s,URI=%q\n", forced, "sub-"+t.ID+".m3u8")
	}
	if v.opts.SeparateAudio {
		b.WriteString(`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Audio"`)
		if lang := cmp.Or(v.opts.AudioLanguage, v.opts.DeclaredAudio); lang != "" {
			fmt.Fprintf(&b, ",LANGUAGE=%q", lang)
		}
		if v.opts.AudioChannels > 0 {
			fmt.Fprintf(&b, ",CHANNELS=\"%d\"", v.opts.AudioChannels)
		}
		fmt.Fprintf(&b, ",DEFAULT=YES,AUTOSELECT=YES,URI=%q\n", VODAudio)
	} else if v.opts.DeclaredAudio != "" {
		writeDeclaredAudio(&b, v.opts.DeclaredAudio)
	}
	bw := v.opts.Bandwidth
	if bw <= 0 {
		bw = 20_000_000
	}
	fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d", bw)
	if v.opts.Codecs != "" {
		fmt.Fprintf(&b, ",CODECS=%q", v.opts.Codecs)
		if v.opts.SupplementalCodecs != "" {
			fmt.Fprintf(&b, ",SUPPLEMENTAL-CODECS=%q", v.opts.SupplementalCodecs)
		}
	}
	if v.spec.Video.Width > 0 && v.spec.Video.Height > 0 {
		fmt.Fprintf(&b, ",RESOLUTION=%dx%d", v.spec.Video.Width, v.spec.Video.Height)
	}
	if v.opts.FrameRate > 0 {
		fmt.Fprintf(&b, ",FRAME-RATE=%.3f", v.opts.FrameRate)
	}
	if v.opts.VideoRange != "" {
		fmt.Fprintf(&b, ",VIDEO-RANGE=%s", v.opts.VideoRange)
	}
	if v.opts.SeparateAudio || v.opts.DeclaredAudio != "" {
		b.WriteString(",AUDIO=\"audio\"")
	}
	if len(v.opts.Subtitles) > 0 {
		b.WriteString(",SUBTITLES=\"subs\"")
	}
	if v.opts.NoClosedCaptions {
		b.WriteString(",CLOSED-CAPTIONS=NONE")
	}
	b.WriteString("\n" + VODMedia + "\n")
	if f := v.opts.IFrames; f != nil {
		// Tiles are SDR whatever the video is.
		fmt.Fprintf(&b, "#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=%d,CODECS=%q,RESOLUTION=%dx%d,VIDEO-RANGE=SDR,URI=%q\n",
			max(f.Bandwidth, 1), f.Codecs, f.Width, f.Height, VODIFrames)
	}
	return []byte(b.String())
}

// AudioMedia is the audio rendition's playlist, on the video's segments.
func (v *vodState) AudioMedia() []byte {
	return v.mediaPlaylist(VODAudioInit, func(k int) string { return fmt.Sprintf("a%05d.m4s", k) })
}

// track returns a muxed segment or init segment cut down to the video
// (audio false) or the audio track, for SeparateAudio sessions; others get
// b as it is.
func (v *vodState) track(b []byte, init, audio bool) ([]byte, error) {
	if b == nil {
		return b, nil
	}
	id, err := v.trackID(audio)
	if err != nil || id == 0 {
		return b, err
	}
	if init {
		return splitInit(b, id)
	}
	return splitFragment(b, id)
}

// trackID is the output track a SeparateAudio session sends apart for its
// audio or its video requests, and 0 for any other session.
func (v *vodState) trackID(audio bool) (uint32, error) {
	if !v.opts.SeparateAudio {
		return 0, nil
	}
	v.mu.Lock()
	id := v.video
	if audio {
		id = v.audio
	}
	if v.spec.sharedKey != "" && v.startupInit != nil {
		id = v.startupVideo
		if audio {
			id = v.startupAudio
		}
	}
	v.mu.Unlock()
	if id == 0 {
		return 0, errors.New("no such track in the output")
	}
	return id, nil
}

func (v *vodState) target() int {
	longest := int64(0)
	for i := 1; i < len(v.bounds); i++ {
		longest = max(longest, v.bounds[i]-v.bounds[i-1])
	}
	return int(math.Ceil(float64(longest) / 1e6))
}

// mediaPlaylist lists every segment with name(k).
func (v *vodState) mediaPlaylist(mapURI string, name func(int) string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n", v.target())
	if mapURI != "" {
		fmt.Fprintf(&b, "#EXT-X-MAP:URI=%q\n", mapURI)
	}
	for k := 0; k < v.Segments(); k++ {
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%s\n", float64(v.bounds[k+1]-v.bounds[k])/1e6, name(k))
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return []byte(b.String())
}

// Media is the video's playlist.
func (v *vodState) Media() []byte {
	return v.mediaPlaylist(VODInit, func(k int) string { return fmt.Sprintf("v%05d.m4s", k) })
}

func (v *vodState) subtitle(id string) bool {
	for _, t := range v.opts.Subtitles {
		if t.ID == id {
			return true
		}
	}
	return false
}

// SubtitlePlaylist is a subtitle rendition's playlist, on the video's segments.
func (v *vodState) SubtitlePlaylist(id string) ([]byte, bool) {
	if !v.subtitle(id) {
		return nil, false
	}
	return v.mediaPlaylist("", func(k int) string { return fmt.Sprintf("sub-%s-%05d.vtt", id, k) }), true
}

// subtitleWindow is a stretch of a track cut from the file: its cues are
// all those that overlap [start, end), µs of file time.
type subtitleWindow struct {
	start, end int64
	cues       []vttCue
}

// subtitleWindowSpan is how much of the file one cut covers, so a player
// loading ahead finds its next segments in the same cut.
const subtitleWindowSpan = 60 * time.Second

// SubtitleSegment is a subtitle rendition's segment k.
//
// A player loads subtitle segments in step with the video's: Media3, for
// one, loads no further video than one segment past the subtitles. So a
// segment must not wait for the whole track, which takes a read of the
// whole file. Until the whole track is ready, segments are cut from the
// stretch of the file they cover (SubtitleWindow).
func (v *vodState) SubtitleSegment(ctx context.Context, id string, k int) ([]byte, error) {
	if !v.subtitle(id) || k < 0 || k >= v.Segments() || v.opts.Subtitle == nil {
		return nil, os.ErrNotExist
	}
	from, to := v.bounds[k], v.bounds[k+1]
	v.mu.Lock()
	cues, ok := v.cues[id]
	w, cut := v.windows[id]
	v.mu.Unlock()
	if !ok && cut && w.start <= from && to <= w.end {
		return vttSegment(w.cues, from, to), nil
	}
	if !ok && v.opts.SubtitleWindow != nil {
		end := max(to, min(from+subtitleWindowSpan.Microseconds(), v.bounds[len(v.bounds)-1]))
		data, whole, err := v.opts.SubtitleWindow(ctx, id, from, end)
		switch {
		case err == nil && whole:
			cues, ok = parseVTT(data), true
			v.mu.Lock()
			v.cues[id] = cues
			delete(v.windows, id)
			v.mu.Unlock()
		case err == nil:
			w := subtitleWindow{start: from, end: end, cues: parseVTT(data)}
			v.mu.Lock()
			v.windows[id] = w
			v.mu.Unlock()
			return vttSegment(w.cues, from, to), nil
		case errors.Is(err, ErrNoSubtitleWindow):
		case ctx.Err() != nil:
			return nil, ctx.Err()
		default:
			v.m.log.Warn("subtitle segment not cut from the file; waiting for the whole track", "session", v.s.ID, "track", id, "segment", k, "err", err)
		}
	}
	if !ok {
		data, err := v.opts.Subtitle(ctx, id)
		if err != nil {
			return nil, err
		}
		cues = parseVTT(data)
		v.mu.Lock()
		v.cues[id] = cues
		delete(v.windows, id)
		v.mu.Unlock()
	}
	return vttSegment(cues, from, to), nil
}
