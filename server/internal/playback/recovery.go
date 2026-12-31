package playback

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/ffexec"
)

// What happens when ffmpeg fails part way through a play that converts its
// video. A play has up to three ways to convert, tried in order and two
// tries each: on the GPU, as decided; decoded and filtered on the
// processor and encoded on the GPU; and all on the processor. A failed run
// is started again while the request that waits for it goes on waiting, so
// a single failure is never seen. A step whose pieces can't follow the
// ones the player has ends the session as a move between machines does
// (refreshLocked): its requests answer that it has gone, the app asks for
// the play again at its place, and the play is decided for the way it is
// now on (CapabilitiesFor). A GPU that has failed a play down to the
// processor rests, so that new plays start on the processor instead of
// each failing first.

// failureCause is what a failed run's messages say was at fault.
type failureCause int

const (
	// causeUnknown is anything the messages don't settle. It moves the play
	// that failed and nothing else.
	causeUnknown failureCause = iota
	// causeSource is the file: missing, unreadable, or not what it says. No
	// other way of converting helps, and the GPU isn't to blame.
	causeSource
	// causeDevice is the graphics hardware or its driver.
	causeDevice
)

func (c failureCause) String() string {
	switch c {
	case causeSource:
		return "source"
	case causeDevice:
		return "device"
	}
	return "unknown"
}

// errStalled is a run that stopped getting anywhere (stalledLocked).
var errStalled = errors.New("ffmpeg stopped getting anywhere")

// deviceMessages are what ffmpeg says, in lower case, when the graphics
// hardware or its driver fails. Each names the device, its session or its
// frames: a general one ("Input/output error", "Error while opening
// encoder") is also what a full disk or a bad option gives, and a
// decoder's is often one file's. What isn't here is unknown, which costs
// one play a slower conversion; a wrong entry would rest a GPU that works.
var deviceMessages = []string{
	"device creation failed",
	"failed to set value 'cuda=", "failed to set value 'qsv=", "failed to set value 'vaapi=",
	"failed to set value 'd3d11va=", "failed to set value 'rkmpp=", "failed to set value 'opencl=",
	// Quick Sync
	"error creating a mfx session", "error initializing an internal mfx session", "device failed (-17)",
	"gpu hang", "device lost",
	// VAAPI
	"failed to initialise vaapi connection", "no va display found", "failed to end picture encode issue", "failed to begin picture encode issue",
	// NVIDIA
	"openencodesessionex failed", "no capable devices found", "cannot load libcuda", "cannot load nvcuda", "cannot load libnvidia-encode",
	"cannot load nvencodeapi", "cuda_error_",
	// VideoToolbox
	"cannot create compression session",
	// AMD
	"createcomponent(amfvideoencoder", "amf failed to",
}

// sourceMessages are what ffmpeg says, in lower case, when it can't read
// its input.
var sourceMessages = []string{"error opening input", "error during demuxing", "moov atom not found"}

// causeOf reads why a run of the file at path failed, from what ffmpeg said
// (tail). It looks at the disk first, so call it without a session's lock.
func causeOf(tail, path string) failureCause {
	if _, err := os.Stat(path); err != nil {
		return causeSource
	}
	return causeSaid(tail)
}

// causeSaid is what ffmpeg's own words say was at fault.
func causeSaid(tail string) failureCause {
	said := strings.ToLower(tail)
	says := func(m string) bool { return strings.Contains(said, m) }
	switch {
	case slices.ContainsFunc(deviceMessages, says):
		// First: a device that can't be opened stops ffmpeg from opening
		// its input too.
		return causeDevice
	case slices.ContainsFunc(sourceMessages, says):
		return causeSource
	}
	return causeUnknown
}

// runFailure is why a run failed, with what was at fault.
type runFailure struct {
	error
	cause failureCause
}

func (f *runFailure) Unwrap() error { return f.error }

// tailOf is what ffmpeg said before it failed with err.
func tailOf(err error) string {
	if exit, ok := errors.AsType[*ffexec.ExitError](err); ok {
		return exit.Tail
	}
	return ""
}

// faultOf is the cause err carries (runFailure), unknown without one.
func faultOf(err error) failureCause {
	if f, ok := errors.AsType[*runFailure](err); ok {
		return f.cause
	}
	return causeUnknown
}

// convertWay is how a play's video is converted.
type convertWay int

const (
	wayDecided   convertWay = iota // as the machine's capabilities have it
	wayFramesOff                   // decoded and filtered on the processor, encoded on the GPU
	wayProcessor                   // all of it on the processor
)

func (w convertWay) String() string {
	switch w {
	case wayFramesOff:
		return "gpu-encode"
	case wayProcessor:
		return "processor"
	}
	return "decided"
}

const (
	// triesPerWay is how many failures a way of converting is given.
	triesPerWay = 2
	// triesForget is how much video a way makes after a failure before that
	// failure no longer counts against it.
	triesForget = 2 * time.Minute
	// healthKeep is how long a play's record is kept after it was last
	// used, and healthMax how many are.
	healthKeep = 30 * time.Minute
	healthMax  = 512
)

// playKey names a play and whose it is.
type playKey struct {
	play string
	user int64
}

// playHealth is what is remembered of a play whose conversion failed. A
// play that never failed has none.
type playHealth struct {
	way convertWay
	// tries is how many runs have failed on way, and made how much video it
	// has made since the last, µs.
	tries int
	made  int64
	// why is the reason shown for a play on the processor.
	why string
	// elsewhere is how many runs in a row have failed on the machine other
	// than this server that has the play, and avoid the machines that
	// failed it for good.
	elsewhere int
	avoid     []Machine
	used      time.Time
}

// step is what to do about a failed run.
type step int

const (
	stepFail      step = iota // give the request its error
	stepAgain                 // start another run the same way
	stepFramesOff             // go on with the frames on the processor
	stepProcessor             // convert on the processor
)

// next is what to do when a run fails on the play's way, and moves the
// play to that way. framesOff says whether the way that keeps only the
// encoder on the GPU is another way than the one the run took.
func (h *playHealth) next(cause failureCause, framesOff bool) step {
	if cause == causeSource {
		return stepFail
	}
	if h.made >= triesForget.Microseconds() {
		h.tries = 0
	}
	h.tries++
	h.made = 0
	if h.tries < triesPerWay {
		return stepAgain
	}
	h.tries = 0
	switch {
	case h.way == wayProcessor:
		return stepFail
	case h.way == wayDecided && framesOff:
		h.way = wayFramesOff
		return stepFramesOff
	}
	h.way = wayProcessor
	return stepProcessor
}

const (
	// restFirst is how long a GPU rests after it fails a play down to the
	// processor: about what a player holds, so the play that starts again
	// doesn't meet the same failure. Each further failure doubles it, up to
	// restLongest.
	restFirst   = 30 * time.Second
	restLongest = 15 * time.Minute
	// restsToDetect is how many of the longest rests a GPU has before the
	// server looks again at what it converts with.
	restsToDetect = 3
	// restCleared is how much video a run started after the rest makes
	// before the failures are forgotten.
	restCleared = time.Minute
	// restTogether is how close two plays' failures of unknown cause are
	// for the GPU to be what they share.
	restTogether = time.Minute
)

// Rest is the record of a machine's GPU that failed plays: while it
// rests, new plays aren't given to it. Its zero value is a GPU that never
// failed. It may be used from several goroutines.
type Rest struct {
	mu     sync.Mutex
	until  time.Time
	length time.Duration
	// longest counts the rests of restLongest.
	longest int
	// lastPlay is the play that last failed for no known cause, at lastAt.
	lastPlay playKey
	lastAt   time.Time
	now      func() time.Time // time.Now when nil
}

func (r *Rest) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// Resting reports whether the GPU rests now.
func (r *Rest) Resting() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.clock().Before(r.until)
}

// failed notes that the GPU failed play for good. It reports how long the
// GPU rests for it, 0 when it doesn't: a failure of unknown cause is one
// play's until another play has one soon after. detect says that it has had
// its longest rest several times over and still fails.
func (r *Rest) failed(play playKey, cause failureCause) (rest time.Duration, detect bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock()
	if cause != causeDevice {
		shared := r.lastPlay != (playKey{}) && r.lastPlay != play && now.Sub(r.lastAt) <= restTogether
		r.lastPlay, r.lastAt = play, now
		if !shared {
			return 0, false
		}
	}
	if now.Before(r.until) {
		return r.until.Sub(now), false // another play already had it rest
	}
	r.length = min(max(2*r.length, restFirst), restLongest)
	if r.length == restLongest {
		r.longest++
	}
	if r.longest > restsToDetect {
		r.clearLocked()
		return 0, true
	}
	r.until = now.Add(r.length)
	return r.length, false
}

// worked notes that a run started at started has made that much video on
// the GPU: enough, by a run begun since the last rest, forgets the
// failures. One going on from before says nothing of whether the GPU takes
// another.
func (r *Rest) worked(started time.Time, made time.Duration) {
	if made < restCleared {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.length > 0 && !started.Before(r.until) {
		r.clearLocked()
	}
}

// Clear forgets the failures.
func (r *Rest) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearLocked()
}

func (r *Rest) clearLocked() {
	r.until, r.length, r.longest, r.lastPlay, r.lastAt = time.Time{}, 0, 0, playKey{}, time.Time{}
}

// A Resting machine keeps the record of its GPU's failures, so that new
// plays aren't given to it while it rests.
type Resting interface{ Rest() *Rest }

// recovery is what a Manager remembers of conversions that failed. Its
// lock is taken last, under any other.
type recovery struct {
	mu    sync.Mutex
	plays map[playKey]*playHealth
	// gpu is this server's own.
	gpu Rest
}

// healthLocked is key's record, made if it has none.
func (c *recovery) healthLocked(key playKey) *playHealth {
	now := c.gpu.clock()
	h := c.plays[key]
	if h == nil {
		if c.plays == nil {
			c.plays = map[playKey]*playHealth{}
		}
		c.pruneLocked(now)
		h = &playHealth{}
		c.plays[key] = h
	}
	h.used = now
	return h
}

// pruneLocked drops the records that have gone unused, and the oldest one
// where there would be too many.
func (c *recovery) pruneLocked(now time.Time) {
	var oldest playKey
	at := now
	for key, h := range c.plays {
		if now.Sub(h.used) > healthKeep {
			delete(c.plays, key)
		} else if !h.used.After(at) {
			oldest, at = key, h.used
		}
	}
	if len(c.plays) >= healthMax {
		delete(c.plays, oldest)
	}
}

// failed moves key's play on after a failed run (playHealth.next). onCPU
// says the run converted on the processor already.
func (c *recovery) failed(key playKey, cause failureCause, onCPU, framesOff bool, why string) step {
	if cause == causeSource {
		return stepFail
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.healthLocked(key)
	if onCPU && h.way != wayProcessor {
		// Decided so: a machine with no GPU, or one whose GPU rests.
		h.way, h.tries = wayProcessor, 0
	}
	s := h.next(cause, framesOff)
	if s == stepProcessor {
		h.why = why
	}
	return s
}

// made notes how much more video key's play has had converted, µs.
func (c *recovery) made(key playKey, us int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if h := c.plays[key]; h != nil {
		h.made += us
	}
}

// onProcessor records that key's play converts on the processor from now
// on, and why.
func (c *recovery) onProcessor(key playKey, why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.healthLocked(key)
	h.way, h.tries, h.why = wayProcessor, 0, why
}

// failedOn counts a failed run of key's play on a machine other than this
// server, apart from the ways it is converted here, and reports whether the
// play leaves that machine, which it then doesn't come back to.
func (c *recovery) failedOn(key playKey, machine Machine) (leaves bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.healthLocked(key)
	if h.made >= triesForget.Microseconds() {
		h.elsewhere = 0
	}
	h.elsewhere++
	h.made = 0
	if h.elsewhere < triesPerWay {
		return false
	}
	h.avoidLocked(machine)
	return true
}

// avoids has key's play not come back to machine.
func (c *recovery) avoids(key playKey, machine Machine) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.healthLocked(key).avoidLocked(machine)
}

func (h *playHealth) avoidLocked(machine Machine) {
	h.elsewhere = 0
	h.avoid = append(slices.Clone(h.avoid), machine) // of's copies share it
}

// of is what is remembered of key's play, and whether anything is.
func (c *recovery) of(key playKey) (playHealth, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.plays[key]
	if h == nil {
		return playHealth{}, false
	}
	now := c.gpu.clock()
	if now.Sub(h.used) > healthKeep {
		delete(c.plays, key)
		return playHealth{}, false
	}
	h.used = now
	return *h, true
}

// onProcessor is c with nothing left to the GPU: what a play is decided
// and converted with when the GPU has failed it, or rests. why is the
// reason the play shows. c is unchanged where it has no GPU, or no
// encoder for the processor.
func (c Capabilities) onProcessor(why string) Capabilities {
	if c.HWAccel == "software" || !slices.Contains(c.Encoders, "libx264") {
		return c
	}
	c.Encoder, c.HEVCEncoder, c.HWAccel, c.Device = "libx264", "", "software", nil
	c.MaxHeight = defaultMaxTranscodeHeight
	c.GPUFilters, c.gpuToneMap, c.tenBitOnCPU = false, false, false
	c.ToneMap = c.zscale
	c.Speed4K, c.speed1080 = 0, c.processor1080
	c.gpuFailed = why
	return c
}

// framesOff is c with frames decoded and filtered on the processor: the
// GPU only encodes.
func (c Capabilities) framesOff() Capabilities {
	c.GPUFilters, c.gpuToneMap = false, false
	return c
}

// failedPartWay and gpuRests are the reasons a play on the processor shows
// after a failure; ReasonKind knows them by their ends.
func failedPartWay(encoder string) string {
	return encoder + " failed part way" + soInSoftware
}

func failedAtStart(encoder string) string { return encoder + " failed" + soInSoftware }

func gpuRests(encoder string) string {
	return encoder + " failed a short while ago" + soInSoftware
}

const soInSoftware = ", so the transcode runs in software"

// CapabilitiesFor is what a person's play is decided with on this server:
// Capabilities, less what has failed that play, and without the GPU while
// it rests.
func (m *Manager) CapabilitiesFor(playID string, userID int64) Capabilities {
	return m.recovered(m.Capabilities(), playKey{playID, userID})
}

// LiveCapabilities is what a Live TV output is converted with:
// CapabilitiesContext, without the GPU while it rests.
func (m *Manager) LiveCapabilities(ctx context.Context) Capabilities {
	return m.recovered(m.CapabilitiesContext(ctx), playKey{})
}

// recovered is c for key's play, a play of its own when it has no ID.
func (m *Manager) recovered(c Capabilities, key playKey) Capabilities {
	if key.play != "" {
		if h, ok := m.recovery.of(key); ok {
			switch h.way {
			case wayProcessor:
				if h.why != "" {
					return c.onProcessor(h.why)
				}
			case wayFramesOff:
				c = c.framesOff()
			}
		}
	}
	if m.recovery.gpu.Resting() {
		return c.onProcessor(gpuRests(c.Encoder))
	}
	return c
}

// RecoversPlay reports whether a person's play ended its session to start
// again another way: its next request continues it.
func (m *Manager) RecoversPlay(playID string, userID int64) bool {
	_, ok := m.recovery.of(playKey{playID, userID})
	return ok && playID != ""
}

// gpuFailed notes that this server's GPU failed key's play down to the
// processor, and rests it when the failure is the GPU's.
func (m *Manager) gpuFailed(key playKey, cause failureCause, encoder string) {
	rest, detect := m.recovery.gpu.failed(key, cause)
	switch {
	case detect:
		m.log.Warn("the GPU still fails after resting; looking again at what the server converts with", "encoder", encoder)
		m.detectAgain()
	case rest > 0:
		m.log.Warn("the GPU rests: new plays convert on the processor meanwhile", "encoder", encoder, "cause", cause.String(), "rest", rest.Round(time.Second))
	}
}

// LiveEncoderFailed notes that encoder failed a Live TV session while the
// broadcast went on, for the GPU to rest as when it fails a film.
func (m *Manager) LiveEncoderFailed(session string, userID int64, encoder string, err error) {
	if cause := causeSaid(tailOf(err)); cause != causeSource {
		m.gpuFailed(playKey{session, userID}, cause, encoder)
	}
}

// key names the session's play in what is remembered of it.
func (s *Session) key() playKey { return playKey{s.PlayID, s.UserID} }

// onCPU reports whether the session's video is converted on the processor.
func (s *Session) onCPU() bool { return s.cpu.Load() }

// setEncoder notes which of the two encodes the session's video.
func (s *Session) setEncoder(encoder string) {
	s.cpu.Store(encoder != "copy" && hwaccelOf(encoder) == "software")
}

// recovers reports whether a failed run of the session is started again:
// one of a play that converts its video for a viewer and has been served.
// Copied video has no other way to be made; a shared rendition or a
// ladder's rung is already on the processor, and its family replaces it;
// and a session that never began is Start's to begin again.
func (s *Session) recovers(spec Spec) bool {
	return s.served.Load() && s.PlayID != "" && !spec.Video.Copy && converting(spec.Mode) &&
		!spec.Download && !spec.ReserveSlot && spec.sharedKey == ""
}

// recoverLocked decides what follows run r's failure err: nil when the
// request that waits is to go on waiting for another run, which starts at
// the first piece missing; ErrStopped when the session ended for the play
// to start again; else the error to give it.
func (v *vodState) recoverLocked(r *vodRun, err error) error {
	switch {
	case errors.Is(err, ErrMachineGone):
		// The play carries on on another machine (startRunLocked).
		return nil
	case errors.Is(err, ErrStopped) || !v.s.recovers(v.spec):
		return err
	}
	key, cause := v.s.key(), faultOf(err)
	if r.machine != nil {
		return v.recoverElsewhereLocked(r, err)
	}
	caps := v.m.capsFor(v.spec)
	encoder := v.m.encoderFor(v.spec)
	framesOff := usesGPUFrames(caps, encoder, v.spec) && (!v.spec.Video.ToneMap || caps.zscale)
	s := v.m.recovery.failed(key, cause, v.s.onCPU(), framesOff, failedPartWay(encoder))
	log := v.m.log.With("session", v.s.ID, "run", r.n, "encoder", encoder, "cause", cause.String())
	switch s {
	case stepAgain:
		log.Warn("playback run starts again after a failure")
		return nil
	case stepFramesOff:
		log.Warn("playback goes on with its frames on the processor")
		caps = caps.framesOff()
		v.spec.caps = &caps
		v.stepped = true
		return nil
	case stepProcessor:
		log.Warn("playback session ends: the GPU can't convert it, and the play starts again on the processor")
		v.m.gpuFailed(key, cause, encoder)
		v.m.Stop(v.s.ID)
		return fmt.Errorf("%w: %s can't convert it", ErrStopped, encoder)
	}
	if cause != causeSource {
		// Asking again for the same segment would fail the same way; a seek
		// past what ffmpeg can't convert is worth a try.
		v.gaveUp = &gaveUp{segment: r.seg, err: err}
	}
	return err
}

// gaveUp is the segment a play could not be converted at, any way, and why.
type gaveUp struct {
	segment int
	err     error
}

// recoverElsewhereLocked is recoverLocked for a run on another machine: a
// second failure there moves the play off it as if it were leaving.
func (v *vodState) recoverElsewhereLocked(r *vodRun, err error) error {
	key, cause, machine := v.s.key(), faultOf(err), r.machine
	log := v.m.log.With("session", v.s.ID, "run", r.n, "encoder", v.spec.Video.Encoder, "cause", cause.String(), "machine", machine.Name())
	if cause == causeSource {
		return err
	}
	if !v.m.recovery.failedOn(key, machine) {
		log.Warn("playback run starts again after a failure")
		return nil
	}
	log.Warn("playback leaves a machine that can't convert it")
	v.m.machineFailed(key, cause, machine)
	return v.moveLocked(true)
}

// machineFailed is gpuFailed for another machine's GPU.
func (m *Manager) machineFailed(key playKey, cause failureCause, machine Machine) {
	rests, ok := machine.(Resting)
	if !ok {
		return
	}
	if rest, _ := rests.Rest().failed(key, cause); rest > 0 {
		m.log.Warn("a machine's GPU rests: new plays go elsewhere meanwhile", "machine", machine.Name(), "rest", rest.Round(time.Second))
	}
}

// startElsewhere starts a play that machine failed (err) before anything was
// served where the Placer puts it next: on another machine, or on this
// server, on its GPU if it has one, else as softwareSpec has it. ok is
// false when that is no help, and err stands.
func (m *Manager) startElsewhere(ctx context.Context, spec Spec, machine Machine, err error) (_ *Session, _ error, ok bool) {
	f, failed := errors.AsType[*runFailure](err)
	if !failed || f.cause == causeSource || spec.PlayID == "" || ctx.Err() != nil {
		return nil, nil, false
	}
	key, encoder := playKey{spec.PlayID, spec.UserID}, m.encoderFor(spec)
	m.machineFailed(key, f.cause, machine)
	m.recovery.avoids(key, machine)
	place, placeErr := m.PlaceConversion(ctx, spec.PlayID, spec.UserID, func(c Capabilities) int {
		if canRun(spec, c) {
			return 0
		}
		return -1
	})
	if placeErr != nil {
		return nil, nil, false // only other machines convert, and none can take it
	}
	why := failedAtStart(encoder)
	if place != nil {
		defer place.Release()
		caps := place.Capabilities()
		spec = retarget(spec, caps)
		spec.caps = &caps
	} else {
		here := m.recovered(m.currentCaps(), key)
		spec = retarget(spec, here)
		if here.HWAccel == "software" {
			if spec, ok = m.softwareSpec(spec, why); !ok {
				return nil, nil, false
			}
		} else if !canRun(spec, here) {
			return nil, nil, false
		}
	}
	m.log.Warn("another machine could not start a play; starting it elsewhere", "play", spec.PlayID, "file", spec.FileID, "machine", machine.Name(), "encoder", encoder, "cause", f.cause.String(), "err", err)
	s, err := m.Start(ctx, spec)
	if err == nil && s.onCPU() {
		s.Fallback = cmp.Or(s.Fallback, why)
	}
	return s, err, true
}

// madeLocked notes the video run r has made since it had reached before.
func (v *vodState) madeLocked(r *vodRun, us int64) {
	if us <= 0 || v.spec.Video.Copy || r.sound != nil {
		return
	}
	v.m.recovery.made(v.s.key(), us)
	switch rests, elsewhere := r.machine.(Resting); {
	case elsewhere:
		rests.Rest().worked(r.started, time.Duration(r.reached-r.startUs)*time.Microsecond)
	case r.machine == nil && !v.s.onCPU():
		v.m.recovery.gpu.worked(r.started, time.Duration(r.reached-r.startUs)*time.Microsecond)
	}
}

// stallAfter is how long a run on the GPU may get nowhere while a request
// waits for it, before the server gives up on it. ffmpeg says how far it
// has got every 2 s. A run that has made nothing yet has as long as a
// request waits (vodWait): a seek in a file with no index, or a disk that
// was asleep, takes its time.
const stallAfter = 20 * time.Second

// stalledLocked reports whether run r has stopped getting anywhere, at now.
func (v *vodState) stalledLocked(r *vodRun, now time.Time) bool {
	if r.machine != nil || r != v.run || v.s.onCPU() || r.paused || !v.s.recovers(v.spec) {
		return false
	}
	if at := v.s.outMs.Load(); at != r.movedTo || r.movedAt.IsZero() {
		r.movedTo, r.movedAt = at, now
	}
	limit := stallAfter
	if r.movedTo == 0 {
		limit = vodWait
	}
	return v.waiting > 0 && now.Sub(r.movedAt) >= limit
}

// recovered reports whether an event session whose run failed with err
// ends for its play to start again: the app asks for the play at its
// place, as it does for any session that has gone. Its playlist grows from
// what the last run left, so no run takes the failed one's place in it.
func (e *eventState) recovered(err error) bool {
	if !e.s.recovers(e.spec) {
		return false
	}
	cause := faultOf(err)
	encoder := e.s.Encoder
	s := e.m.recovery.failed(e.s.key(), cause, e.s.onCPU(), false, failedPartWay(encoder))
	if s == stepFail {
		return false
	}
	log := e.m.log.With("session", e.s.ID, "encoder", encoder, "cause", cause.String())
	if s == stepAgain {
		log.Warn("playback session ends after a failure, and the play starts again")
		return true
	}
	log.Warn("playback session ends: the GPU can't convert it, and the play starts again on the processor")
	e.m.gpuFailed(e.s.key(), cause, encoder)
	return true
}
