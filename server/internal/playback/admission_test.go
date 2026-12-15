package playback

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveAndFileAdmissionShareTheLimit(t *testing.T) {
	m := NewManager("unused", t.TempDir(), Capabilities{}, time.Minute, 1, testLog)
	release, err := m.ReserveLive(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	_, _, err = m.newSessionLocked(Spec{FileID: 1}, "libx264")
	m.mu.Unlock()
	if !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("file bypassed live reservation: %v", err)
	}
	if _, err := m.ReserveLive(t.Context()); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("live bypassed live reservation: %v", err)
	}
	release.Release()
	release.Release()
	if m.Running() != 0 {
		t.Fatal("reservation not released exactly once")
	}
	s := fakeSession(t, m, "file", true, time.Now())
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()
	if _, err := m.ReserveLive(t.Context()); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("live bypassed file reservation: %v", err)
	}
	m.StopAll()
}

func TestProcessHandoverWaitsForActualExit(t *testing.T) {
	slots := newProcessSlots(2)
	var active, peak atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 20 {
		wg.Go(func() {
			<-start
			release, err := slots.acquire(t.Context())
			if err != nil {
				t.Error(err)
				return
			}
			n := active.Add(1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			active.Add(-1)
			release()
		})
	}
	close(start)
	wg.Wait()
	slots.mu.Lock()
	used := slots.used
	slots.mu.Unlock()
	if peak.Load() > 2 || used != 0 {
		t.Fatalf("processes=%d slots=%d", peak.Load(), used)
	}
	one, _ := slots.acquire(t.Context())
	two, _ := slots.acquire(t.Context())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := slots.acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// Removing a logical session never releases these process slots: only
	// the process owner calling its release after Wait makes room.
	slots.mu.Lock()
	held := slots.used
	slots.mu.Unlock()
	if held != 2 {
		t.Fatal("canceled waiter freed another process")
	}
	one()
	two()
}

func TestConversionsForSpeed(t *testing.T) {
	for _, c := range []struct {
		speed float64
		want  int
	}{{0, 8}, {-1, 8}, {10, 2}, {40, 5}, {72.4, 9}, {74.8, 9}, {400, 32}} {
		if got := ConversionsForSpeed(c.speed); got != c.want {
			t.Errorf("ConversionsForSpeed(%v) = %d, want %d", c.speed, got, c.want)
		}
	}
}

// The processor's 1080p test gives one conversion for every 40 fps, at
// least one, and never more than before it was measured.
func TestConversionsForSoftwareSpeed(t *testing.T) {
	for _, c := range []struct {
		fps  float64
		want int
	}{{0, 8}, {-1, 8}, {5, 1}, {39.9, 1}, {54, 1}, {80, 2}, {100, 2}, {126, 3}, {319.9, 7}, {320, 8}, {1000, 8}} {
		if got := ConversionsForSoftwareSpeed(c.fps); got != c.want {
			t.Errorf("ConversionsForSoftwareSpeed(%v) = %d, want %d", c.fps, got, c.want)
		}
	}
}

// running puts a session whose ffmpeg is running into m, in mode.
func running(t *testing.T, m *Manager, id string, mode Mode) {
	t.Helper()
	s := fakeSession(t, m, id, true, time.Now())
	m.mu.Lock()
	s.Mode = mode
	m.mu.Unlock()
}

// A remux or an audio-only conversion copies the video: it takes no
// conversion slot, only a place under the ceiling on every ffmpeg, which a
// limit of one doesn't bring below what a limit of eight had.
func TestRemuxesDontTakeConversionSlots(t *testing.T) {
	m := NewManager("unused", t.TempDir(), Capabilities{}, time.Minute, 1, testLog)
	if m.Limit() != 1 || m.ProcessLimit() != 3*defaultConversions {
		t.Fatalf("limits %d / %d", m.Limit(), m.ProcessLimit())
	}
	running(t, m, "film", ModeTranscode)
	admit := func(mode Mode) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		_, _, err := m.newSessionLocked(Spec{FileID: 9, Mode: mode}, "libx264")
		return err
	}
	if err := admit(ModeTranscode); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("a second conversion past a limit of one: %v", err)
	}
	if err := admit(ModeRemux); err != nil {
		t.Fatalf("a remux took a conversion slot: %v", err)
	}
	if err := admit(ModeAudio); err != nil {
		t.Fatalf("an audio-only conversion took a conversion slot: %v", err)
	}
	if m.Claimed() != 1 {
		t.Fatalf("claimed %d, want the one conversion", m.Claimed())
	}
	for i := 1; i < m.ProcessLimit(); i++ {
		mode := ModeRemux
		if i%2 == 0 {
			mode = ModeAudio
		}
		running(t, m, fmt.Sprintf("remux-%d", i), mode)
	}
	if err := admit(ModeRemux); !errors.Is(err, ErrTooManySessions) || !strings.Contains(err.Error(), "processes") {
		t.Fatalf("a remux past the process ceiling: %v", err)
	}
	if m.Running() != m.ProcessLimit() {
		t.Fatalf("running %d", m.Running())
	}
}

// A Live TV output that copies the picture gives back the conversion slot
// it took before the broadcast was read, and keeps its process: with a
// measured limit of one, a copied channel leaves room for a conversion and
// for another channel.
func TestLiveCopiesGiveBackTheirConversionSlot(t *testing.T) {
	m := NewManager("unused", t.TempDir(), Capabilities{}, time.Minute, 0, testLog)
	m.setCaps(m.newDetection(), Capabilities{Encoder: "libx264", HWAccel: "software", speed1080: 30})
	if m.Limit() != 1 || m.ProcessLimit() != 3*defaultConversions {
		t.Fatalf("limits %d / %d", m.Limit(), m.ProcessLimit())
	}
	copied, err := m.ReserveLive(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if m.Claimed() != 1 || m.LiveSlotFree() {
		t.Fatalf("claimed %d before the plan was known", m.Claimed())
	}
	copied.Copies()
	copied.Copies()
	if m.Claimed() != 0 || m.Running() != 1 {
		t.Fatalf("a copied channel: claimed %d, running %d", m.Claimed(), m.Running())
	}
	converted, err := m.ReserveLive(t.Context())
	if err != nil {
		t.Fatalf("a second channel beside a copied one: %v", err)
	}
	admitConversion := func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		_, _, err := m.newSessionLocked(Spec{FileID: 9, Mode: ModeTranscode}, "libx264")
		return err
	}
	if err := admitConversion(); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("a conversion past a converting channel: %v", err)
	}
	converted.Release()
	if err := admitConversion(); err != nil {
		t.Fatalf("a conversion beside a copied channel: %v", err)
	}
	copied.Release()
	copied.Release()
	copied.Copies()
	m.mu.Lock()
	live, copies := m.liveReservations, m.liveCopies
	m.mu.Unlock()
	if live != 0 || copies != 0 || m.Claimed() != 0 || m.Running() != 0 {
		t.Fatalf("released twice or copied after release: %d reservations, %d copies, claimed %d", live, copies, m.Claimed())
	}
}

// With transcode.max_sessions 0 the limit follows the measured speed once
// detection finishes, the 4K test's on a hardware encoder and the
// processor's 1080p test's without one; a number the admin set stays.
func TestAutomaticLimitFollowsTheMeasuredSpeed(t *testing.T) {
	m := NewManager("unused", t.TempDir(), Capabilities{}, time.Minute, 0, testLog)
	if m.Limit() != defaultConversions {
		t.Fatalf("before detection %d", m.Limit())
	}
	m.setCaps(m.newDetection(), Capabilities{Encoder: "h264_videotoolbox", Speed4K: 72.4})
	if m.Limit() != 9 || m.ProcessLimit() != 27 {
		t.Fatalf("after detection %d / %d", m.Limit(), m.ProcessLimit())
	}
	m.processes.mu.Lock()
	ceiling := m.processes.max
	m.processes.mu.Unlock()
	if ceiling != 27 {
		t.Fatalf("process gate %d", ceiling)
	}
	// A detection that measured nothing, as when the GPU has gone and the
	// processor's test hasn't run yet, doesn't keep the GPU's limit.
	m.setCaps(m.newDetection(), Capabilities{Encoder: "libx264", HWAccel: "software"})
	if m.Limit() != defaultConversions || m.ProcessLimit() != 3*defaultConversions {
		t.Fatalf("a detection that measured nothing left the limit at %d / %d", m.Limit(), m.ProcessLimit())
	}
	if NewManager("unused", t.TempDir(), Capabilities{Speed4K: 40}, time.Minute, 0, testLog).Limit() != 5 {
		t.Fatal("a known speed at start was not used")
	}
	// On the processor, its own test sets the limit, down to one; the
	// process ceiling stays where a limit of eight put it.
	m.setCaps(m.newDetection(), Capabilities{Encoder: "libx264", HWAccel: "software", speed1080: 30})
	if m.Limit() != 1 || m.ProcessLimit() != 3*defaultConversions {
		t.Fatalf("after the processor's test %d / %d", m.Limit(), m.ProcessLimit())
	}
	// A hardware encoder's limit comes from its 4K test, and from its 1080p
	// test without one: one for every 32 fps, from 1 to 8.
	m.setCaps(m.newDetection(), Capabilities{Encoder: "h264_nvenc", HWAccel: "nvenc", Speed4K: 72.4, speed1080: 300})
	if m.Limit() != 9 {
		t.Fatalf("a 1080p test overrode the 4K one: %d", m.Limit())
	}
	for fps, want := range map[float64]int{100: 3, 60: 1, 20: 1, 1000: defaultConversions} {
		m.setCaps(m.newDetection(), Capabilities{Encoder: "h264_rkmpp", HWAccel: "rkmpp", speed1080: fps})
		if m.Limit() != want || m.ProcessLimit() != 3*defaultConversions {
			t.Fatalf("a hardware 1080p test at %v fps: %d / %d, want %d", fps, m.Limit(), m.ProcessLimit(), want)
		}
	}
	if NewManager("unused", t.TempDir(), Capabilities{HWAccel: "software", speed1080: 100}, time.Minute, 0, testLog).Limit() != 2 {
		t.Fatal("a known processor speed at start was not used")
	}
	set := NewManager("unused", t.TempDir(), Capabilities{}, time.Minute, 5, testLog)
	set.setCaps(set.newDetection(), Capabilities{Speed4K: 72.4})
	set.setCaps(set.newDetection(), Capabilities{HWAccel: "software", speed1080: 30})
	if set.Limit() != 5 {
		t.Fatalf("the admin's limit became %d", set.Limit())
	}
}

// Lowering the ceiling stops nothing that runs; nothing new starts until
// enough processes have exited.
func TestLoweringTheProcessCeiling(t *testing.T) {
	slots := newProcessSlots(3)
	var releases []func()
	for range 3 {
		release, err := slots.acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	slots.setMax(1)
	releases[0]()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := slots.acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("admitted with two of one running: %v", err)
	}
	got := make(chan error, 1)
	go func() {
		release, err := slots.acquire(t.Context())
		if err == nil {
			release()
		}
		got <- err
	}()
	releases[1]()
	releases[2]()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a freed slot did not wake the waiter")
	}
}
