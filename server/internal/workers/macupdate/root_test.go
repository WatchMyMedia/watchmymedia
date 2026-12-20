//go:build unix

package macupdate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// The daemon's loop: it takes only versions it would install, tries a
// failure again only when the record lets it, an hour and then two on,
// forgets a version the worker no longer asks for, and returns once one is
// in place.
func TestRootTriesAgainOnlyWhenTheRecordLets(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1"), sig: make([]byte, 64)})
	// The test's clock moves only once every goroutine waits on it, and a
	// connection kept for later waits on the network.
	ti.in.Fetch.Client.Transport.(*http.Transport).DisableKeepAlives = true
	feeds := func() int { return ti.fs.count("/mac/appcast.xml") }
	synctest.Test(t, func(t *testing.T) {
		ti.in.Now = nil
		var mu sync.Mutex
		var told []string
		tell := func(version, state, code, _ string, at time.Time) error {
			mu.Lock()
			line := strings.TrimSpace(version + " " + state + " " + code)
			if !at.IsZero() {
				line += " " + at.Format(time.RFC3339)
			}
			told = append(told, line)
			mu.Unlock()
			return nil
		}
		count := func() int {
			mu.Lock()
			defer mu.Unlock()
			return len(told)
		}
		last := func() string {
			mu.Lock()
			defer mu.Unlock()
			if len(told) == 0 {
				return ""
			}
			return told[len(told)-1]
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := NewRoot(ti.in, ti.in.Log, tell, ti.quiesce)
		done := make(chan error, 1)
		go func() { done <- r.Run(ctx) }()

		// What the daemon's pipe lets through is checked again.
		for _, v := range []string{"3.2.9", "v3.2.9", "3.3.0", "v3.3.0", "vv3.3.1", "latest", "3.3.1 now"} {
			r.Want(v)
			synctest.Wait()
		}
		if n := feeds(); n != 0 {
			t.Fatalf("the feed was read %d times for versions it won't install", n)
		}

		r.Want("v3.3.1") // as a release's tag names it: told bare
		synctest.Wait()
		if n := feeds(); n != 1 || !strings.HasPrefix(last(), "3.3.1 failed signature 2000-01-01T01:00:00Z") {
			t.Fatalf("first try: %d reads, told %s", n, last())
		}
		// Asked again, in the other form, it tries no sooner; and it
		// doesn't try while the clock says it isn't time, though it wakes
		// every ten minutes to read it.
		heard := count()
		r.Want("3.3.1")
		synctest.Wait()
		time.Sleep(59 * time.Minute)
		synctest.Wait()
		if n := feeds(); n != 1 {
			t.Fatalf("read the feed %d times within the hour", n)
		}
		if n := count() - heard; n != 0 {
			t.Fatalf("tried %d times within the hour", n)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if n := feeds(); n != 2 {
			t.Fatalf("an hour on: read the feed %d times", n)
		}
		time.Sleep(118 * time.Minute) // the second try was at 60 minutes
		synctest.Wait()
		if n := feeds(); n != 2 {
			t.Fatalf("within two hours of the second try: read the feed %d times", n)
		}

		// The worker's server no longer runs another version.
		r.Want("")
		synctest.Wait()
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if n := feeds(); n != 2 {
			t.Fatalf("read the feed %d times for a version nobody asks for", n)
		}

		ti.fs.mu.Lock()
		ti.fs.releases = nil
		ti.fs.mu.Unlock()
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		r.Want("3.3.1")
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("once installed: %v", err)
			}
		default:
			t.Fatal("still running once installed")
		}
		if ti.installed() != "3.3.1" {
			t.Errorf("installed %q", ti.installed())
		}
	})
}

// tells records what the daemon tells its worker.
type tells struct {
	mu   sync.Mutex
	told []string
}

func (tl *tells) tell(version, state, code, detail string, _ time.Time) error {
	tl.mu.Lock()
	defer tl.mu.Unlock()
	tl.told = append(tl.told, strings.TrimSpace(version+" "+state+" "+code+" "+detail))
	return nil
}

func (tl *tells) list() []string {
	tl.mu.Lock()
	defer tl.mu.Unlock()
	return append([]string(nil), tl.told...)
}

// A version the worker stops asking for while its plays are waited for
// isn't swapped in, and isn't recorded: the daemon goes on with what it
// asks for now.
func TestRootDropsAVersionNoLongerWanted(t *testing.T) {
	ti := newTestInstall(t)
	ti.in.Now = nil
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	ti.in.Fetch.Client.Transport.(*http.Transport).DisableKeepAlives = true
	synctest.Test(t, func(t *testing.T) {
		var tl tells
		gate := make(chan struct{})
		waits := 0
		quiesce := func(ctx context.Context) (func(), error) {
			waits++
			if waits == 1 {
				select {
				case <-gate:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return func() {}, nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := NewRoot(ti.in, ti.in.Log, tl.tell, quiesce)
		done := make(chan error, 1)
		go func() { done <- r.Run(ctx) }()
		r.Want("3.3.1")
		synctest.Wait()
		if got := tl.list(); got[len(got)-1] != "3.3.1 waiting_for_plays" {
			t.Fatalf("told %v", got)
		}
		r.Want("") // the server went back to this Mac's version
		close(gate)
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("stopped (%v), with %s installed", err, ti.installed())
		default:
		}
		if ti.installed() != "3.3.0" || slices.Contains(ti.mac.did(), "swap") {
			t.Fatalf("installed %s: %v", ti.installed(), ti.mac.did())
		}
		dir, _ := filepath.EvalSymlinks(ti.in.Dir)
		if r := loadRecord(dir); len(r.Tries) != 0 {
			t.Errorf("recorded %+v", r.Tries)
		}
		// Then another version: installed at once, nothing held against it.
		r.Want("3.3.2")
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("3.3.2 not installed: told %v", tl.list())
		}
		if ti.installed() != "3.3.2" {
			t.Errorf("installed %s", ti.installed())
		}
	})
}

// A failure that couldn't be recorded (the folder can't be made) is tried
// again an hour on, not at once; and a version it will never install is
// dropped, not tried again.
func TestRootNeverTriesInATightLoop(t *testing.T) {
	// Made outside the bubbles: their feed servers wait on the network.
	ti, ti2 := newTestInstall(t), newTestInstall(t)
	synctest.Test(t, func(t *testing.T) {
		ti.in.Now = nil
		// The private folder's parent is a file: nothing is recorded.
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		ti.in.Dir = filepath.Join(file, "update")
		var logged, tries atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// A loop that tries without waiting never lets the bubble settle:
		// stopped after ten tries, it fails rather than hangs.
		ti.in.Log = slog.New(countHandler{&logged, &tries, cancel})
		var tl tells
		r := NewRoot(ti.in, ti.in.Log, tl.tell, ti.quiesce)
		go func() { _ = r.Run(ctx) }()
		r.Want("3.3.1")
		synctest.Wait()
		time.Sleep(59 * time.Minute)
		synctest.Wait()
		if n := logged.Load(); n != 1 {
			t.Errorf("tried %d times within the hour", n)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if n := logged.Load(); n != 2 {
			t.Errorf("an hour on, tried %d times", n)
		}
		cancel()
	})
	synctest.Test(t, func(t *testing.T) {
		ti := ti2
		ti.in.Now = nil
		ti.in.Trust = Trust{} // a build without the installer
		var tl tells
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		tell := func(version, state, code, detail string, at time.Time) error {
			if len(tl.list()) >= 10 {
				cancel()
			}
			return tl.tell(version, state, code, detail, at)
		}
		r := NewRoot(ti.in, ti.in.Log, tell, ti.quiesce)
		go func() { _ = r.Run(ctx) }()
		r.Want("3.3.1")
		synctest.Wait()
		time.Sleep(3 * 24 * time.Hour)
		synctest.Wait()
		if got := tl.list(); !slices.Equal(got, []string{"3.3.1 failed no_installer"}) {
			t.Errorf("told %v", got)
		}
		cancel()
	})
}

// countHandler counts the warnings logged and the daemon's tries, and
// calls stop from the tenth try.
type countHandler struct {
	warnings, tries *atomic.Int32
	stop            func()
}

func (h countHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h countHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		h.warnings.Add(1)
	}
	if strings.HasPrefix(r.Message, "the daemon tries") && h.tries.Add(1) >= 10 {
		h.stop()
	}
	return nil
}
func (h countHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h countHandler) WithGroup(string) slog.Handler      { return h }

// The daemon tells the worker an error's detail with its code: a version
// older than every release the feed keeps is not out, too old.
func TestRootTellsTheDetail(t *testing.T) {
	ti := newTestInstall(t)
	ti.in.Now = nil
	ti.in.Running = "3.4.9"
	for i := range 10 {
		ti.fs.add(release{version: fmt.Sprintf("3.4.%d", i), body: image(fmt.Sprintf("3.4.%d", i))})
	}
	ti.in.Fetch.Client.Transport.(*http.Transport).DisableKeepAlives = true
	synctest.Test(t, func(t *testing.T) {
		var tl tells
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := NewRoot(ti.in, ti.in.Log, tl.tell, ti.quiesce)
		go func() { _ = r.Run(ctx) }()
		r.Want("3.3.9")
		synctest.Wait()
		if got := tl.list(); !slices.Contains(got, "3.3.9 failed not_out too_old") {
			t.Errorf("told %v", got)
		}
		cancel()
	})
}

// Wants come from the worker's pipe as they come, two at once among them:
// none waits for Run, and the newest replaces one Run hasn't taken.
func TestWantsNeverWait(t *testing.T) {
	for try := range 2000 {
		r := NewRoot(&Installer{}, nil, nil, nil)
		start := make(chan struct{})
		done := make(chan struct{}, 2)
		for _, v := range []string{"3.3.1", ""} {
			go func() { <-start; r.Want(v); done <- struct{}{} }()
		}
		close(start)
		for range 2 {
			select {
			case <-done:
			case <-time.After(time.Minute):
				t.Fatalf("try %d: a Want waited a minute with %d queued", try, len(r.wants))
			}
		}
		if len(r.wants) != 1 {
			t.Fatalf("try %d: %d queued", try, len(r.wants))
		}
	}
	r := NewRoot(&Installer{}, nil, nil, nil)
	r.Want("3.3.1")
	r.Want("3.3.2")
	if got := <-r.wants; got != "3.3.2" || len(r.wants) != 0 {
		t.Errorf("Run takes %q with %d more", got, len(r.wants))
	}
	if !r.wanted("3.3.2") || r.wanted("3.3.1") {
		t.Error("the latest want isn't 3.3.2")
	}
}

// The daemon's timers stop while the Mac sleeps, and the clock doesn't: it
// reads the clock again every ten minutes at most, so a try due while the
// Mac slept comes within ten minutes of waking, not an hour later.
func TestRootReadsTheClockAgainAfterASleep(t *testing.T) {
	ti := newTestInstall(t)
	synctest.Test(t, func(t *testing.T) {
		var slept atomic.Int64
		ti.in.Now = func() time.Time { return time.Now().Add(time.Duration(slept.Load())) }
		dir, err := Private(ti.in.Dir)
		if err != nil {
			t.Fatal(err)
		}
		var rec Record
		rec.Failed("3.3.1", CodeDownload, "", "the feed", ti.in.Now())
		if err := rec.save(dir); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var tries atomic.Int32
		ti.in.Log = slog.New(triesHandler{&tries, func(n int32) {
			if n == 2 {
				cancel() // the second try stops at once, with nothing fetched
			}
		}})
		var tl tells
		r := NewRoot(ti.in, ti.in.Log, tl.tell, ti.quiesce)
		go func() { _ = r.Run(ctx) }()
		r.Want("3.3.1")
		synctest.Wait()
		if n := tries.Load(); n != 1 {
			t.Fatalf("tried %d times at first", n)
		}
		// Asleep for 55 minutes, then awake for 10.
		slept.Store(int64(55 * time.Minute))
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if n := tries.Load(); n != 2 {
			t.Errorf("an hour after the failure, 10 minutes awake, tried %d times", n)
		}
		cancel()
	})
}

// triesHandler counts the daemon's tries, calling at with each count.
type triesHandler struct {
	n  *atomic.Int32
	at func(n int32)
}

func (h triesHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h triesHandler) Handle(_ context.Context, r slog.Record) error {
	if strings.HasPrefix(r.Message, "the daemon tries") {
		h.at(h.n.Add(1))
	}
	return nil
}
func (h triesHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h triesHandler) WithGroup(string) slog.Handler      { return h }

// When the app the last install put in place fails its check at the next
// install, and the old one is put back, the daemon's loop returns
// ErrUnconfirmed: the daemon runs the version that failed, and stops for
// launchd to start the one put back.
func TestRootStopsOnceTheOldAppIsBack(t *testing.T) {
	ti := newTestInstall(t)
	installKept(t, ti)
	ti.mac.fail["check-app"] = CodeNotSigned
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	var tl tells
	r := NewRoot(ti.in, ti.in.Log, tl.tell, ti.quiesce)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	r.Want("3.3.2")
	if err := <-done; !errors.Is(err, ErrUnconfirmed) || ti.installed() != "3.3.0" {
		t.Errorf("Run: %v; installed %q", err, ti.installed())
	}
}

// When the old app can't be put back, the daemon's loop tries again when
// the put back may, a minute on and doubling, not when the version wanted
// may.
func TestRootWaitsForAHeldPutBack(t *testing.T) {
	ti := newTestInstall(t)
	installKept(t, ti)
	ti.mac.fail["check-app"] = CodeNotSigned
	sys := &failBackSwap{fakeMac: ti.mac}
	synctest.Test(t, func(t *testing.T) {
		ti.in.Now = nil
		ti.in.Sys = sys
		var tl tells
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := NewRoot(ti.in, ti.in.Log, tl.tell, ti.quiesce)
		go func() { _ = r.Run(ctx) }()
		r.Want("3.3.2")
		for _, step := range []struct {
			wait  time.Duration
			swaps int64
		}{{0, 1}, {59 * time.Second, 1}, {2 * time.Second, 2}, {2 * time.Minute, 3}} {
			time.Sleep(step.wait)
			synctest.Wait()
			if got := sys.swaps.Load(); got != step.swaps {
				t.Errorf("%s on: %d put backs tried, not %d", step.wait, got, step.swaps)
			}
		}
		cancel()
	})
}

// Woken before the next try, the loop waits again no longer than recheck:
// a sleep after the first wake still has the try made once the time has
// come.
func TestRootReadsTheClockAgainWhileItWaits(t *testing.T) {
	ti := newTestInstall(t)
	synctest.Test(t, func(t *testing.T) {
		var slept atomic.Int64
		ti.in.Now = func() time.Time { return time.Now().Add(time.Duration(slept.Load())) }
		dir, err := Private(ti.in.Dir)
		if err != nil {
			t.Fatal(err)
		}
		var rec Record
		rec.Failed("3.3.1", CodeDownload, "", "the feed", ti.in.Now())
		if err := rec.save(dir); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var tries atomic.Int32
		ti.in.Log = slog.New(triesHandler{&tries, func(n int32) {
			if n == 2 {
				cancel()
			}
		}})
		var tl tells
		r := NewRoot(ti.in, ti.in.Log, tl.tell, ti.quiesce)
		go func() { _ = r.Run(ctx) }()
		r.Want("3.3.1")
		synctest.Wait()
		// Awake for 10 minutes: woken, too early to try.
		time.Sleep(10*time.Minute + time.Second)
		synctest.Wait()
		if n := tries.Load(); n != 1 {
			t.Fatalf("tried %d times 10 minutes on", n)
		}
		// Then asleep for 45, and awake for 10 more.
		slept.Store(int64(45 * time.Minute))
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if n := tries.Load(); n != 2 {
			t.Errorf("an hour after the failure, 20 minutes awake, tried %d times", n)
		}
		cancel()
	})
}
