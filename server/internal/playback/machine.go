package playback

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"

	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/logline"
)

// A Machine runs the ffmpeg of a VOD play's runs: this server, or another
// machine a play that converts its video was placed on (Placer). Every run
// of a session goes to the session's machine. The server indexes and
// serves what a run makes the same way wherever it ran, so a machine must
// leave the run's files in the session's folder as ffmpeg here does (Run).
//
// Machines are told apart by ==: implement Machine on a pointer, or on a
// comparable value that is equal only to itself.
type Machine interface {
	// Name names the machine in the server's logs.
	Name() string
	// Run starts job's ffmpeg. Until the Process's Wait returns, the run's
	// files appear in job.Dir under the names ffmpeg here gives them, each
	// one whole when it appears: the init segment (Job.Name()+"-init.mp4")
	// before the playlist first does, each piece before the playlist that
	// lists it, and the playlist written whole each time (a temporary file
	// renamed over it), only ever adding pieces. ffmpeg's -progress lines go
	// to job.Progress. Cancelling ctx stops the run; nothing more appears in
	// job.Dir once Wait has returned.
	Run(ctx context.Context, job Job) (Process, error)
}

// A Process is a run's ffmpeg, started by a Machine.
type Process interface {
	// Wait waits for the run to end: nil once it has made all of its part
	// of the file, an error when it failed. Its error once ctx was
	// cancelled is of no interest.
	Wait() error
	// Tail is the end of what ffmpeg wrote to stderr, for the logs.
	Tail() string
}

// A Job is one run of a session for a Machine.
type Job struct {
	// Session is the session's ID, for the logs.
	Session string
	// Dir is the session's folder, where the run's files must appear.
	Dir string
	// Progress takes ffmpeg's -progress output, which says how far the run
	// has got and how fast.
	Progress io.Writer
	// LowPriority runs ffmpeg at the lowest CPU and I/O priority, and
	// Awaited says someone is waiting for it all the same (ffexec.Cmd):
	// a download's.
	LowPriority, Awaited bool

	spec Spec
}

// Name is the prefix of the run's files: r3 for the session's third run,
// s3 for a run converting the sound alone.
func (j Job) Name() string {
	if j.spec.soundOnly {
		return fmt.Sprintf("s%d", j.spec.run)
	}
	return fmt.Sprintf("r%d", j.spec.run)
}

// Files are the paths the run opens on this server: the library file, a
// sidecar it burns in, and the session's folder. A machine that reads them
// some other way puts its own paths in their place (Args).
func (j Job) Files() Files { return localFiles(j.spec, j.Dir) }

// Args are the run's ffmpeg arguments on a machine with caps, opening the
// files f names: on this server, Args(its capabilities, j.Files()).
func (j Job) Args(caps Capabilities, f Files) []string {
	return ffmpegArgs(caps, encoderOf(j.spec, caps), j.spec, f)
}

// localMachine is this server: ffmpeg runs here, in the session's folder.
type localMachine struct{ m *Manager }

func (l localMachine) Name() string { return "this server" }

func (l localMachine) Run(ctx context.Context, job Job) (Process, error) {
	args := l.m.args(job.spec, job.Dir)
	cmd := ffexec.Command(ctx, l.m.ffmpeg, args...)
	cmd.Dir = job.Dir // where the init segment lands on Windows (see Manager.start)
	cmd.LowPriority, cmd.Awaited = job.LowPriority, job.Awaited
	cmd.Stdout = job.Progress
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if l.m.log.Enabled(ctx, slog.LevelDebug) {
		l.m.log.Debug("ffmpeg", "session", job.Session, "args", strings.Join(args, " "))
	}
	return cmd, nil
}

// Machine names the machine the session's ffmpeg runs on: "" for this
// server.
func (s *Session) Machine() string {
	if name := s.machine.Load(); name != nil {
		return *name
	}
	return ""
}

// setMachine notes the machine the session's runs go to: nil for this
// server.
func (s *Session) setMachine(mach Machine) {
	name := ""
	if mach != nil {
		name = mach.Name()
	}
	s.machine.Store(&name)
}

// ErrMachineGone is a run's failure when the machine running it went away
// part way (a worker that stopped answering or was cut off): the play's
// next run goes to another machine (vodState.moveLocked).
var ErrMachineGone = errors.New("the machine running the play is gone")

// A Leaving machine may stop taking a play's runs: a worker that is gone,
// stopping, or paused by an admin.
type Leaving interface {
	// Leaving reports whether the play's next run should go to another
	// machine, and whether it must: a run sent there would fail. One that
	// should and needn't stays when no other machine can take the run.
	Leaving() (leave, must bool)
}

// canRun reports whether a machine with caps can run a play's runs as
// spec has them: it has an encoder for the video's codec, converts to its
// height, maps HDR to SDR where spec does, and burns in the subtitles spec
// burns in.
func canRun(spec Spec, caps Capabilities) bool {
	switch {
	case caps.MaxHeight > 0 && spec.Video.Height > caps.MaxHeight, spec.Video.ToneMap && !caps.ToneMap:
		return false
	case spec.Video.Codec == "hevc" && caps.HEVCEncoder == "":
		return false
	case spec.Video.Codec != "hevc" && caps.Encoder == "":
		return false
	case spec.BurnIn >= 0 && spec.BurnInImage && !caps.Overlay:
		return false
	case ((spec.BurnIn >= 0 && !spec.BurnInImage) || spec.BurnInFile != "") && !caps.LibASS:
		return false
	}
	return true
}

// retarget is spec run by a machine with caps: its encoder for the
// video's codec, and caps pinned for the arguments.
func retarget(spec Spec, caps Capabilities) Spec {
	if spec.Video.Codec == "hevc" {
		spec.Video.Encoder = caps.HEVCEncoder
	} else {
		spec.Video.Encoder = caps.Encoder
	}
	caps.placement = nil
	spec.caps = &caps
	return spec
}

// moveLocked moves the play's next runs off its machine, which is leaving
// (must: it can't take them at all), to another machine that can run
// them, by the Placer's rule: another worker, or this server. A machine of
// the kind that made the play's init segment comes first, as its pieces
// follow the ones the player has; another's make another init segment, and
// the session then ends (refreshLocked) for the play to start again. A
// play that needn't move (its machine is paused, say) goes only to a
// machine of that kind, where the viewer sees nothing; otherwise it
// finishes where it is. With nowhere to go, a play that must move ends.
func (v *vodState) moveLocked(must bool) error {
	from := v.machine
	fromKind := v.m.capsFor(v.spec).Kind()
	here := v.m.recovered(v.m.currentCaps(), v.s.key())
	spec := v.spec
	takes := func(c Capabilities) bool { return canRun(spec, c) && (must || c.Kind() == fromKind) }
	canHere := takes(here)
	h, _ := v.m.recovery.of(v.s.key())
	play := Play{From: from, Avoid: h.avoid, Here: func() bool { return canHere && v.m.conversionFree() },
		Rank: func(c Capabilities) int {
			switch {
			case !takes(c):
				return -1
			case c.Kind() == fromKind:
				return 1
			}
			return 0
		}}
	var place *Placement
	var err error
	if v.m.placer != nil {
		place, err = v.m.placer.Place(v.ctx, play)
	}
	switch {
	case place != nil:
		if !place.take() {
			place.Release()
			return errors.New("the play's new place was given back")
		}
	case err == nil && canHere && (must || play.Here()):
	case must:
		v.m.log.Warn("playback session ends: its machine is gone and no other can take its runs", logline.CodeKey, logline.CodeWorkerLeft, "session", v.s.ID, "machine", v.on(from).Name(), "err", err)
		v.m.Stop(v.s.ID)
		return fmt.Errorf("%w: its machine is gone", ErrStopped)
	default:
		return nil // it stays, paused or not
	}
	if v.left {
		place.end()
		return ErrStopped
	}
	old := v.place
	v.place, v.machine = place, nil
	caps := here
	if place != nil {
		v.machine, caps = place.machine, place.caps
	}
	v.spec = retarget(v.spec, caps)
	v.s.setEncoder(v.spec.Video.Encoder)
	v.m.mu.Lock()
	v.s.elsewhere = place != nil
	v.s.landed = caps.gpuFailed != ""
	v.m.mu.Unlock()
	v.s.setMachine(v.machine)
	old.end()
	v.m.log.Info("playback session moved", "session", v.s.ID, "last_machine", v.on(from).Name(), "machine", v.on(v.machine).Name(), "encoder", v.spec.Video.Encoder)
	return nil
}

// leave gives back the place the session holds, once it has ended.
func (v *vodState) leave() {
	v.mu.Lock()
	place := v.place
	v.place, v.left = nil, true
	v.mu.Unlock()
	place.end()
}

// leavingLocked reports whether the session's machine is leaving, and
// whether its runs must go.
func (v *vodState) leavingLocked() (leave, must bool) {
	if l, ok := v.machine.(Leaving); ok {
		return l.Leaving()
	}
	return false, false
}

// A Placer picks the machine a play that converts its video runs on, for
// a server with machines other than itself to convert on. Without one
// every play runs here.
type Placer interface {
	// Place picks a machine for a play and holds a place for it there
	// until the Placement is released. nil (and no error) is this server.
	// An error refuses the play: ErrTooManySessions when no machine may
	// take it.
	Place(ctx context.Context, play Play) (*Placement, error)
}

// A Play is what a Placer places: a new play, or the next run of a play
// whose machine stopped taking its runs (From).
type Play struct {
	// Rank says how near what the device asked for the play comes on a
	// machine with caps (higher is nearer), or below zero that it can't
	// run there. Machines of one Kind rank the same.
	Rank func(caps Capabilities) int
	// Here reports whether this server can take the play now: it has a
	// conversion free, and can run the play.
	Here func() bool
	// From is the machine the play leaves, nil for a new play.
	From Machine
	// Avoid are machines that failed the play before.
	Avoid []Machine
}

// SetPlacer sets what places plays that convert their video (nil: all run
// here). Call it before serving.
func (m *Manager) SetPlacer(p Placer) { m.placer = p }

// PlaceConversion asks where a VOD play that converts its video is to run:
// nil for this server, always when no Placer is set. playID and userID are
// the play it continues ("" for a new one): it isn't given back to a
// machine that failed it, and this server doesn't count as able to take it
// where its GPU failed it or rests. rank is Play.Rank. A play placed elsewhere is decided with the Placement's capabilities, and
// the session Start makes from that decision runs on its machine. Release
// the Placement once Start has returned (defer it): the session holds the
// place while it lasts, and a play that never started gives it back. An
// error refuses the play: ErrTooManySessions as a full server does.
//
// Ask only for a play that converts its video into a VOD playlist: not for
// a copy, a remux, sound alone, a download, a file still being written, a
// shared rendition or Live TV, which all run here.
func (m *Manager) PlaceConversion(ctx context.Context, playID string, userID int64, rank func(Capabilities) int) (*Placement, error) {
	if m.placer == nil {
		return nil, nil
	}
	key := playKey{playID, userID}
	h, _ := m.recovery.of(key)
	here := func() bool { return m.recovered(m.currentCaps(), key).gpuFailed == "" && m.conversionFree() }
	return m.placer.Place(ctx, Play{Rank: rank, Here: here, Avoid: h.avoid})
}

// conversionFree reports whether this server's conversion limit has room.
func (m *Manager) conversionFree() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ctx.Err() == nil && m.claimedLocked(nil) < m.Limit()
}

// A Kind is what of a machine's capabilities a play's decision and its
// ffmpeg arguments depend on: machines of one kind decide every play the
// same way (Decide), so a Placer ranks each kind once. It is comparable.
type Kind struct {
	encoder, hevcEncoder, hwaccel                     string
	maxHeight                                         int
	gpuFilters, toneMap, libASS, overlay, doviToneMap bool
	zscale, gpuToneMap, doviStrip, tenBitOnCPU        bool
	audio                                             AudioFilters
}

// Kind is c's kind.
func (c Capabilities) Kind() Kind {
	return Kind{encoder: c.Encoder, hevcEncoder: c.HEVCEncoder, hwaccel: c.HWAccel, maxHeight: c.MaxHeight, gpuFilters: c.GPUFilters,
		toneMap: c.ToneMap, libASS: c.LibASS, overlay: c.Overlay, doviToneMap: c.DoviToneMap, zscale: c.zscale, gpuToneMap: c.gpuToneMap,
		doviStrip: c.doviStrip, tenBitOnCPU: c.tenBitOnCPU, audio: c.audio}
}

// Fidelity scores how near what the device asked for a play decided as d
// comes, for choosing between machines that would decide it differently
// (Play.Rank): the subtitles burned in as asked first, then the picture's
// height, then HDR kept, colours mapped right, and HEVC.
func Fidelity(d Decision) int {
	caps := Capabilities{}
	if d.caps != nil {
		caps = *d.caps
	}
	score := 0
	switch b := d.BurnIn; {
	case b == nil:
		score += 1_000_000
	case b.Format == "image" && caps.Overlay, b.Format != "image" && caps.LibASS:
		score += 1_000_000
	}
	score += 100 * min(d.Video.Height, 9999)
	if d.Video.HDR != "" && !d.Video.ToneMap {
		score += 50
	}
	if !d.Video.ToneMap || (caps.ToneMap && (d.Video.HDR != "dolbyvision" || caps.DoviToneMap)) {
		score += 20
	}
	if d.Video.Codec == "hevc" {
		score += 10
	}
	return score
}

// A Placement is a place held on a machine for one play.
type Placement struct {
	machine Machine
	caps    Capabilities
	free    func()
	// state is placementOpen until a session takes it or it is released,
	// and placementReleased once its place is given back.
	state atomic.Int32
}

const (
	placementOpen int32 = iota
	placementTaken
	placementReleased
)

// NewPlacement is a place on machine, whose capabilities are caps, that
// free gives back.
func NewPlacement(machine Machine, caps Capabilities, free func()) *Placement {
	caps.placement = nil
	return &Placement{machine: machine, caps: caps, free: free}
}

// Machine is where the play runs.
func (p *Placement) Machine() Machine { return p.machine }

// Capabilities are what the play is decided with (Decide): the machine's.
// The decision carries the placement in them, so the session Start makes
// from it runs on the machine.
func (p *Placement) Capabilities() Capabilities {
	c := p.caps
	c.placement = p
	return c
}

// Release gives the place back unless a session has taken it; a session
// gives it back when it ends. It may be called more than once.
func (p *Placement) Release() {
	if p != nil && p.state.CompareAndSwap(placementOpen, placementReleased) && p.free != nil {
		p.free()
	}
}

// take hands the place to a session, which ends it (end); false when a
// session already has it or it was released.
func (p *Placement) take() bool { return p.state.CompareAndSwap(placementOpen, placementTaken) }

// end gives back the place a session took; nil is no place.
func (p *Placement) end() {
	if p != nil && p.state.CompareAndSwap(placementTaken, placementReleased) && p.free != nil {
		p.free()
	}
}

// errNotPlaceable refuses a placed play that cannot run elsewhere.
var errNotPlaceable = errors.New("only a VOD play that converts its video runs on another machine")

// placeable reports whether a play may run on another machine: a VOD play
// converting its video, from a file that is all there, for a viewer.
func placeable(spec Spec) bool {
	return spec.VOD != nil && !spec.Video.Copy && converting(spec.Mode) && spec.Growing == nil &&
		!spec.Download && !spec.SharedOutput && !spec.ReserveSlot
}

// placementOf is the placement a pinned spec was decided for, or nil.
func placementOf(spec Spec) *Placement {
	if spec.caps == nil {
		return nil
	}
	return spec.caps.placement
}
