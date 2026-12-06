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
// measured, and on machines without a hardware encoder, which aren't.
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

// ReserveLive reserves capacity before opening a tuner. The returned release
// must run after the upstream is closed and the encoder is joined. Live TV
// uses the same process gate as file playback, including VOD restarts.
func (m *Manager) ReserveLive(ctx context.Context) (func(), error) {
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
	var once sync.Once
	return func() { once.Do(func() { release(); m.mu.Lock(); m.liveReservations--; m.mu.Unlock() }) }, nil
}
