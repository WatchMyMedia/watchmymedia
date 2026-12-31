package playback

import (
	"context"
	"sync"
	"time"
)

// processSlots is the final process admission gate shared by event, VOD,
// downloads and live television. Logical session replacement/yielding can
// release an admission reservation before the previous process has exited;
// this gate keeps the actual processes bounded through that handover.
// A slot is returned only after Wait, including on cancellation. Its
// ceiling can change while processes hold slots (setMax): a lower ceiling
// admits nothing new until enough of them have exited.
type processSlots struct {
	mu   sync.Mutex
	used int
	max  int
	// freed is closed, and replaced, whenever a slot frees or the ceiling rises.
	freed chan struct{}
}

func newProcessSlots(n int) *processSlots {
	return &processSlots{max: n, freed: make(chan struct{})}
}

func (p *processSlots) setMax(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.max = n
	p.wakeLocked()
}

func (p *processSlots) wakeLocked() {
	close(p.freed)
	p.freed = make(chan struct{})
}

// free reports whether a slot is free now.
func (p *processSlots) free() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.used < p.max
}

func (p *processSlots) acquire(ctx context.Context) (func(), error) {
	timer := time.NewTimer(stopWait)
	defer timer.Stop()
	for {
		p.mu.Lock()
		if p.used < p.max {
			p.used++
			p.mu.Unlock()
			var once sync.Once
			release := func() {
				once.Do(func() {
					p.mu.Lock()
					p.used--
					p.wakeLocked()
					p.mu.Unlock()
				})
			}
			if ctx.Err() != nil {
				release()
				return nil, ctx.Err()
			}
			return release, nil
		}
		freed := p.freed
		p.mu.Unlock()
		select {
		case <-freed:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, ErrTooManySessions
		}
	}
}

// defaultConversions is the conversion limit until the encoder's speed is
// measured, and where it can't be.
const defaultConversions = 8

// fpsPerConversion is how much of the 4K test's speed one conversion is
// given. A Mac converting 4K HDR to SDR at 72 fps alone ran eight such
// conversions together at 1.4× real time each, and a Mac at 75 fps ran
// eight mixed 4K and 1080p ones at 1.3× or better; one for every 8 fps
// lets both run nine, which keeps 4K-only work above real time.
const fpsPerConversion = 8

// ConversionsForSpeed is the default conversion limit for a machine whose
// 4K HDR-to-SDR test (Capabilities.Speed4K) ran at speed4k frames a second:
// from 2 to 32.
func ConversionsForSpeed(speed4k float64) int {
	if speed4k <= 0 {
		return defaultConversions
	}
	return min(max(int(speed4k/fpsPerConversion), 2), 32)
}

// fpsPerSoftwareConversion is how much of the processor's 1080p test
// (softwareBenchmarkArgs) one conversion is given. libx264 already spreads
// one conversion over every core, so several together share what one gets,
// and a 30-second conversion gets less than the short test: limited to four
// of an M5's cores, the test ran at 100 fps, one conversion alone at 81,
// two together at 39 each and three at 24; limited to two, the test ran at
// 54 fps and two together at 26 each. A film needs 24 fps, and a conversion
// at 24 falls behind as soon as anything else runs. One for every 40 fps
// gives each about 30, 1.25 times real time: two on the first, one on the
// second.
const fpsPerSoftwareConversion = 40

// ConversionsForSoftwareSpeed is the default conversion limit for a machine
// that converts on its processor, whose 1080p test ran at fps frames a
// second: from 1 to defaultConversions, the limit before the test. A short
// test on a fast processor overstates what many long conversions together
// get, so it only ever lowers the limit.
func ConversionsForSoftwareSpeed(fps float64) int {
	if fps <= 0 {
		return defaultConversions
	}
	return min(max(int(fps/fpsPerSoftwareConversion), 1), defaultConversions)
}

// fpsPerHardwareConversion is how much of a hardware encoder's 1080p test
// (speed1080, run where the encoder has no 4K result) one conversion is
// given: the 4K test's one for every fpsPerConversion scaled by the pixels,
// since a 1080p frame has a quarter of a 4K one's. It takes the test's
// speed as all the encoder has, shared by every conversion, as it is on a
// board with one encoder core: each then keeps 32 fps, 1.33 times a 24 fps
// film, like the 4K rule's 1.3. That is cautious where an encoder runs
// several streams faster than one: a Mac's VideoToolbox ran this test at
// 178 fps, which gives 5, where its 4K test (75 fps) gives 9; but the 4K
// test sets the limit wherever there is one.
const fpsPerHardwareConversion = 4 * fpsPerConversion

// ConversionsForHardwareSpeed is the default conversion limit for a
// hardware encoder whose 1080p test ran at fps frames a second: from 1 to
// defaultConversions, the limit before the test. The encoders it runs on
// are the small ones, which convert no 4K (a Rockchip RK3566's is rated
// for one 1080p stream at 60 fps), on boards with 4 or 8 GB of memory
// shared with the GPU; a short test with one stream is not enough to let
// such a board take more than eight.
func ConversionsForHardwareSpeed(fps float64) int {
	if fps <= 0 {
		return defaultConversions
	}
	return min(max(int(fps/fpsPerHardwareConversion), 1), defaultConversions)
}

// measuredConversions is the conversion limit c's measured speed gives, and
// false when nothing was measured: the 4K test on a hardware encoder, the
// 1080p test on the processor or on a hardware encoder without a 4K result.
func measuredConversions(c Capabilities) (int, bool) {
	switch {
	case c.Speed4K > 0:
		return ConversionsForSpeed(c.Speed4K), true
	case c.speed1080 > 0 && c.HWAccel == "software":
		return ConversionsForSoftwareSpeed(c.speed1080), true
	case c.speed1080 > 0:
		return ConversionsForHardwareSpeed(c.speed1080), true
	}
	return 0, false
}

// followSpeed sets the conversion limit from c's measured speed when
// transcode.max_sessions is 0, and back to defaultConversions when c
// measured nothing. Keeping the last limit then kept one measured on
// hardware that had gone: a GPU's 4K test gives up to 32, and a server
// whose GPU was taken out converts on its processor, whose own test may not
// run for a long while (it waits until nothing plays).
func (m *Manager) followSpeed(c Capabilities) {
	defer func() { m.cpuLimit.Store(int64(m.processorLimit(c))) }()
	if !m.autoLimit {
		return
	}
	m.setLimit(ConversionLimit(c))
}

// unmeasuredProcessor is how many conversions the processor of a machine
// with a hardware encoder is given before its own test has run.
const unmeasuredProcessor = 2

// processorLimit is how many conversions the processor takes when the GPU
// fails them (processorFullLocked): what its own test gives, within the
// machine's limit; or that limit where an admin set it.
func (m *Manager) processorLimit(c Capabilities) int {
	switch {
	case !m.autoLimit || c.HWAccel == "software":
		return m.Limit()
	case c.processor1080 > 0:
		return min(ConversionsForSoftwareSpeed(c.processor1080), m.Limit())
	}
	return min(unmeasuredProcessor, m.Limit())
}

// LiveSlotFree reports whether ReserveLive could take a slot now without
// waiting for one or stopping a download. It reserves nothing: a Live TV
// channel change asks before keeping the channel it leaves playing beside
// the new one, and leaves the old one first when it answers no.
func (m *Manager) LiveSlotFree() bool {
	if m.admitStorage() != nil {
		return false
	}
	m.mu.Lock()
	free := m.ctx.Err() == nil && m.claimedLocked(nil) < m.Limit()
	m.mu.Unlock()
	return free && m.processes.free()
}

// ReserveLive reserves capacity before opening a tuner: a conversion slot,
// since what the output does isn't known until the broadcast has been read,
// and a place under the process ceiling. Release must run after the
// upstream is closed and the encoder is joined. Live TV uses the same
// process gate as file playback, including VOD restarts.
func (m *Manager) ReserveLive(ctx context.Context) (*LiveReservation, error) {
	if err := m.admitStorage(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.ctx.Err() != nil {
		m.mu.Unlock()
		return nil, ErrStopped
	}
	if m.claimedLocked(nil) >= m.Limit() && !m.yieldLocked() {
		m.mu.Unlock()
		return nil, m.tooMany()
	}
	m.liveReservations++
	m.mu.Unlock()
	release, err := m.processes.acquire(ctx)
	if err != nil {
		m.mu.Lock()
		m.liveReservations--
		m.mu.Unlock()
		return nil, err
	}
	return &LiveReservation{m: m, process: release}, nil
}

// LiveReservation is what a Live TV output holds of the manager's capacity
// (ReserveLive).
type LiveReservation struct {
	m       *Manager
	process func()
	once    sync.Once
	// copies, onCPU and released are guarded by m.mu.
	copies, onCPU, released bool
}

// OnProcessor says the output's picture is encoded on the processor, which
// plays the GPU failed then share with it (processorFullLocked). landed says
// the GPU's failure is why, and it is refused like them, with
// ErrTooManySessions, when the processor has all it keeps up with.
func (r *LiveReservation) OnProcessor(landed bool) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	if r.onCPU || r.released {
		return nil
	}
	if landed && r.m.processorFullLocked(nil) {
		return r.m.tooMany()
	}
	r.onCPU = true
	r.m.liveOnCPU++
	return nil
}

// Copies says the output sends the broadcast's picture as it is: in
// original, remux or audio mode only the sound is converted, if anything,
// which costs as little as a file's remux. It gives back the conversion
// slot and keeps the place under the process ceiling, as a remux takes no
// conversion slot. Without it, a measured limit of one let a single copied
// channel hold off every conversion and every second channel.
func (r *LiveReservation) Copies() {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	if r.copies || r.released {
		return
	}
	r.copies = true
	r.m.liveCopies++
}

// Release gives back what the reservation holds. It runs once; later calls
// do nothing.
func (r *LiveReservation) Release() {
	r.once.Do(func() {
		r.process()
		r.m.mu.Lock()
		r.released = true
		r.m.liveReservations--
		if r.copies {
			r.m.liveCopies--
		}
		if r.onCPU {
			r.m.liveOnCPU--
		}
		r.m.mu.Unlock()
	})
}
