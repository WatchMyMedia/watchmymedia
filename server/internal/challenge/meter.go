package challenge

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// meterWriteEvery is how often Run writes the count to Settings.
const meterWriteEvery = time.Minute

// Meter counts one provider's checks by calendar month (UTC), for a
// provider with a free monthly limit, and remembers whether its last reply
// said the limit is used up. The count is only this server's: other sites
// can share the provider's limit. It is kept in Settings as "2026-11 1240",
// written by Run once a minute while it changes and by Flush at shutdown,
// never by the sign-in that counted a check, which would wait on the
// database for it. A crash loses at most a minute's.
type Meter struct {
	// Free is how many checks a month the provider gives free.
	Free int

	key   string
	store Store
	now   func() time.Time

	mu    sync.Mutex
	month string
	count int
	dirty bool // counted since last written
	over  atomic.Bool
	// writeMu keeps writes in order, so an older count never lands after
	// a newer one.
	writeMu sync.Mutex
}

// NewMeter returns a meter of free checks a month, kept in Settings under
// key. store may be nil, for a count kept in memory only.
func NewMeter(free int, key string, store Store) *Meter {
	return &Meter{Free: free, key: key, store: store, now: time.Now}
}

func monthOf(t time.Time) string { return t.UTC().Format("2006-01") }

// Load reads the saved count. A count from an earlier month reads as none.
func (m *Meter) Load(ctx context.Context) error {
	if m == nil || m.store == nil {
		return nil
	}
	v, err := m.store.Get(ctx, m.key, "")
	if err != nil || v == "" {
		return err
	}
	month, n, ok := strings.Cut(v, " ")
	count, err := strconv.Atoi(n)
	if !ok || err != nil || count < 0 {
		return fmt.Errorf("saved check count %q", v)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if month == monthOf(m.now()) {
		m.month, m.count = month, count
	}
	return nil
}

// Add counts one check the provider answered.
func (m *Meter) Add() {
	if m == nil {
		return
	}
	month := monthOf(m.now())
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.month != month {
		m.month, m.count = month, 0
	}
	m.count++
	m.dirty = true
}

// Run writes the count to Settings once a minute while it has changed,
// until ctx ends. Flush writes what is left.
func (m *Meter) Run(ctx context.Context) {
	if m == nil || m.store == nil {
		return
	}
	t := time.NewTicker(meterWriteEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = m.Flush(ctx)
		}
	}
}

// Flush writes the count to Settings if it changed since it was last
// written.
func (m *Meter) Flush(ctx context.Context) error {
	if m == nil || m.store == nil {
		return nil
	}
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	m.mu.Lock()
	if !m.dirty {
		m.mu.Unlock()
		return nil
	}
	m.dirty = false
	value := m.month + " " + strconv.Itoa(m.count)
	m.mu.Unlock()
	if err := m.store.Set(ctx, m.key, value); err != nil {
		m.mu.Lock()
		m.dirty = true
		m.mu.Unlock()
		return err
	}
	return nil
}

// Count is this month's checks so far.
func (m *Meter) Count() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.month != monthOf(m.now()) {
		return 0
	}
	return m.count
}

// ScarcePercent is the share of the free monthly checks past which what is
// left is scarce (Scarce).
const ScarcePercent = 80

// Scarce reports whether this month's checks have used ScarcePercent of the
// free ones: from there the server keeps what is left from junk (the
// ceiling on rejected checks in auth). A restart reads the saved count
// (Load), so it holds across one.
func (m *Meter) Scarce() bool {
	return m != nil && m.Free > 0 && m.Count()*100 >= m.Free*ScarcePercent
}

// OverQuota reports whether the provider's last answer said this month's
// free checks are used up.
func (m *Meter) OverQuota() bool { return m != nil && m.over.Load() }

// SetOverQuota records whether the last answer said so: true on such an
// answer, false once a check passes.
func (m *Meter) SetOverQuota(over bool) {
	if m != nil {
		m.over.Store(over)
	}
}
