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
	// causeHang is a run on the GPU that got nowhere (stalled). It rests the
	// GPU as an unknown cause does.
	causeHang
)

func (c failureCause) String() string {
	switch c {
	case causeSource:
		return "source"
	case causeDevice:
		return "device"
	case causeHang:
		return "hang"
	}
	return "unknown"
}

// errStalled is a run that stopped getting anywhere (stalledLocked).
var errStalled = errors.New("ffmpeg stopped getting anywhere")

// deviceMessages are what ffmpeg says, in lower case, when the graphics
// hardware or its driver fails. Each names the device, its session or its
// frames: a general one ("Input/output error", "Error while opening
// encoder") is also what a full disk or a bad option gives, and a
// decoder's is often one file's. An encoder that refuses a session is not
// here either ("OpenEncodeSessionEx failed", "No capable devices found",
// "cannot create compression session"): one that works says the same of a
// size it doesn't take, or when it has all the sessions it allows. What
// isn't here is unknown, which costs one play a slower conversion; a wrong
// entry would rest a GPU that works.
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
	"cannot load libcuda", "cannot load nvcuda", "cannot load libnvidia-encode", "cannot load nvencodeapi",
	"cuda_error_no_device", "cuda_error_device_unavailable", "cuda_error_system_not_ready", "cuda_error_system_driver_mismatch",
	// AMD
	"createcomponent(amfvideoencoder", "amf failed to",
}

// sourceMessages are what ffmpeg says, in lower case, when it can't read
// its input, or the disk it writes to is full: converting another way would
// go no better.
var sourceMessages = []string{"error opening input", "error during demuxing", "moov atom not found", "no space left on device"}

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
	if cause == causeHang && h.way != wayProcessor {
		// Finding out took most of what a request waits, and a few of those
		// are all that some players have: no other try on the GPU.
		h.way, h.tries, h.made = wayProcessor, 0, 0
		return stepProcessor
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
	// restTogether is how close the failures of two files or channels, of
	// unknown cause, are for the GPU to be what they share.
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
	// last is what was being converted when a run last failed for no known
	// cause, at lastAt.
	last   string
	lastAt time.Time
	now    func() time.Time // time.Now when nil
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

// failed notes that the GPU failed a play of what (ofFile, or a channel)
// for good. It reports how long the GPU rests for it, 0 when it doesn't: a
// failure of unknown cause is put down to what was converted until another
// file or channel has one soon after. detect says that it has had its
// longest rest several times over and still fails.
func (r *Rest) failed(what string, cause failureCause) (rest time.Duration, detect bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock()
	if cause != causeDevice {
		shared := r.last != "" && r.last != what && now.Sub(r.lastAt) <= restTogether
		r.last, r.lastAt = what, now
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
		r.longest, detect = 0, true
	}
	r.until = now.Add(r.length)
	return r.length, detect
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
	r.until, r.length, r.longest, r.last, r.lastAt = time.Time{}, 0, 0, "", time.Time{}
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

// healthLocked is key's record, a new one if it has none or its last has
// gone unused.
func (c *recovery) healthLocked(key playKey) *playHealth {
	now := c.gpu.clock()
	h := c.plays[key]
	if h == nil || now.Sub(h.used) > healthKeep {
		delete(c.plays, key)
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
	switch {
	case onCPU && h.way != wayProcessor:
		// Decided so: a machine with no GPU, or one whose GPU rests.
		h.way, h.tries = wayProcessor, 0
	case !onCPU && h.way == wayProcessor && h.why == "":
		// It was, and the GPU has rested since: its ways are all untried.
		h.way, h.tries = wayDecided, 0
	}
	s := h.next(cause, framesOff)
	if s == stepProcessor {
		h.why = why
	}
	return s
}

// made notes how much more video key's play has had converted, µs, which
// keeps its record in use.
func (c *recovery) made(key playKey, us int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if h := c.plays[key]; h != nil {
		h.made += us
		h.used = c.gpu.clock()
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

// gpuFailed notes that this server's GPU failed a play of what down to the
// processor, and rests it when the failure is the GPU's (Rest.failed).
func (m *Manager) gpuFailed(what string, cause failureCause, encoder string) {
	rest, detect := m.recovery.gpu.failed(what, cause)
	if rest > 0 {
		m.log.Warn("the GPU rests: new plays convert on the processor meanwhile", "encoder", encoder, "cause", cause.String(), "rest", rest.Round(time.Second))
	}
	if detect {
		m.log.Warn("the GPU still fails after resting; looking again at what the server converts with", "encoder", encoder)
		m.detectAgain()
	}
}

// ofFile names a file for Rest.failed.
func ofFile(id int64) string { return fmt.Sprintf("file %d", id) }

// LiveEncoderFailed notes that encoder failed an output of a Live TV
// channel while the broadcast went on, for the GPU to rest as when it fails
// a film.
func (m *Manager) LiveEncoderFailed(channel, encoder string, err error) {
	if cause := causeSaid(tailOf(err)); cause != causeSource {
		m.gpuFailed("channel "+channel, cause, encoder)
	}
}

// LiveEncoded notes that a Live TV output begun at started has encoded for
// that long on the GPU.
func (m *Manager) LiveEncoded(started time.Time, long time.Duration) {
	m.recovery.gpu.worked(started, long)
}

// key names the session's play in what is remembered of it.
func (s *Session) key() playKey { return playKey{s.PlayID, s.UserID} }

// onCPU reports whether the session's video is converted on the processor.
func (s *Session) onCPU() bool { return s.cpu.Load() }

// setEncoder notes which of the two encodes the session's video.
func (s *Session) setEncoder(encoder string) {
	s.cpu.Store(encoder != "copy" && hwaccelOf(encoder) == "software")
}

// recoverable reports whether the session's video could be made another
// way: that of a play converted for a viewer. Copied video has no other way
// to be made, and a shared rendition or a ladder's rung is already on the
// processor, and its family replaces it.
func (s *Session) recoverable(spec Spec) bool {
	return s.PlayID != "" && !spec.Video.Copy && converting(spec.Mode) &&
		!spec.Download && !spec.ReserveSlot && spec.sharedKey == ""
}

// recovers reports whether a failed run of the session is started again:
// one that never served anything is Start's to begin again.
func (s *Session) recovers(spec Spec) bool { return s.served.Load() && s.recoverable(spec) }

// recoverLocked decides what follows run r's failure err for the request
// that waits for segment k: nil when it is to go on waiting for another run,
// which starts at the first piece missing; ErrStopped when the session ended
// for the play to start again; else the error to give it.
func (v *vodState) recoverLocked(r *vodRun, k int, err error) error {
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
		v.m.gpuFailed(ofFile(v.s.FileID), cause, encoder)
		v.m.Stop(v.s.ID)
		return fmt.Errorf("%w: %s can't convert it", ErrStopped, encoder)
	}
	if cause != causeSource {
		v.giveUpLocked(min(r.seg, k), k, err)
	}
	return err
}

// gaveUp is the segments a play could not be converted at, any way, and
// why. Asking for one again soon would fail the same way; a seek past them
// is worth a try, and so is asking later.
type gaveUp struct {
	from, to int
	at       time.Time
	err      error
}

// giveUpFor is how long asking again starts no run: what one request waits.
const giveUpFor = vodWait

// giveUpLocked notes that no run makes segments from to to, beside those
// around them given up lately: a player asks for several at once.
func (v *vodState) giveUpLocked(from, to int, err error) {
	now := v.m.recovery.gpu.clock()
	if g := v.gaveUp; g != nil && now.Sub(g.at) < giveUpFor && from <= g.to+1 && to >= g.from-1 {
		from, to = min(from, g.from), max(to, g.to)
	}
	v.gaveUp = &gaveUp{from, to, now, err}
}

// gaveUpLocked is why segment k was given up lately, nil when it wasn't.
func (v *vodState) gaveUpLocked(k int) error {
	g := v.gaveUp
	if g == nil || k < g.from || k > g.to || v.m.recovery.gpu.clock().Sub(g.at) >= giveUpFor {
		return nil
	}
	return g.err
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
	v.m.machineFailed(ofFile(v.s.FileID), cause, machine)
	return v.moveLocked(true)
}

// machineFailed is gpuFailed for another machine's GPU.
func (m *Manager) machineFailed(what string, cause failureCause, machine Machine) {
	rests, ok := machine.(Resting)
	if !ok {
		return
	}
	if rest, _ := rests.Rest().failed(what, cause); rest > 0 {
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
	m.machineFailed(ofFile(spec.FileID), f.cause, machine)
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
		if h, _ := m.recovery.of(key); slices.Contains(h.avoid, place.machine) {
			return nil, nil, false // or it would be tried for ever
		}
		caps := place.Capabilities()
		spec = retarget(spec, caps)
		spec.caps = &caps
	} else {
		here := m.recovered(m.currentCaps(), key)
		if can := canRun(spec, here); !can || here.HWAccel == "software" {
			spec = retarget(spec, here)
			if spec, ok = m.softwareSpec(spec, why); !ok || !canRun(spec, m.capsFor(spec)) {
				return nil, nil, false
			}
		} else {
			spec = retarget(spec, here)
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
// has got every 2 s. It is well under what a request waits (vodWait), so
// that the run that takes its place has a chance to answer it. A run that
// has made nothing yet has no longer: a disk that was asleep, or a seek in a
// file with no index, seldom takes this, and such a run was near failing the
// request anyway.
const stallAfter = 20 * time.Second

// stalledLocked reports whether run r has stopped getting anywhere, at now.
func (v *vodState) stalledLocked(r *vodRun, now time.Time) bool {
	if r.machine != nil || r != v.run || v.s.onCPU() || r.paused || !v.s.recoverable(v.spec) {
		return false
	}
	if at := v.s.outMs.Load(); at != r.movedTo || r.movedAt.IsZero() {
		r.movedTo, r.movedAt = at, now
	}
	return len(v.waits) > 0 && now.Sub(r.movedAt) >= v.m.stallAfter
}

// stalled is the failure of a run that got nowhere for that long.
func stalled(long time.Duration) error {
	return &runFailure{fmt.Errorf("%w for %v", errStalled, long.Round(time.Second)), causeHang}
}

// followEvery is how often an event run's progress is looked at.
const followEvery = time.Second

// follow watches an event run that converts for a viewer until exited is
// closed: it notes the video the run makes, as madeLocked does for a VOD
// run, and stops one on the GPU that gets nowhere, whose failure it returns.
// A run of a file still being written may wait for more of it.
func (e *eventState) follow(exited <-chan struct{}, kill context.CancelFunc) error {
	if !e.s.recoverable(e.spec) {
		<-exited
		return nil
	}
	started, moved, made := e.m.recovery.gpu.clock(), time.Now(), int64(0)
	note := func() bool {
		at := e.s.outMs.Load()
		if at <= made {
			return false
		}
		e.m.recovery.made(e.s.key(), (at-made)*1000)
		made = at
		if !e.s.onCPU() {
			e.m.recovery.gpu.worked(started, time.Duration(at)*time.Millisecond)
		}
		return true
	}
	t := time.NewTicker(min(followEvery, e.m.stallAfter))
	defer t.Stop()
	for {
		select {
		case <-exited:
			note()
			return nil
		case now := <-t.C:
			switch {
			case note():
				moved = now
			case !e.s.onCPU() && e.spec.Growing == nil && now.Sub(moved) >= e.m.stallAfter:
				kill()
				<-exited
				return stalled(now.Sub(moved))
			}
		}
	}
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
	e.m.gpuFailed(ofFile(e.s.FileID), cause, encoder)
	return true
}
