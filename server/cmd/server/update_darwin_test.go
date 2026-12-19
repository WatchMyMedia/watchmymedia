package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"watchmymedia/server/internal/workers/claim"
)

// worker-update installs only the version update.json names, either of
// them stamped as a release build is (v3.3.1) or bare, and nothing when it
// names none.
func TestWorkerUpdateTakesOnlyTheNamedVersion(t *testing.T) {
	for _, tc := range []struct {
		named, asked string
		ok           bool
	}{
		{"3.3.1", "3.3.1", true},
		{"3.3.1", "v3.3.1", true},
		{"v3.3.1", "3.3.1", true},
		{"v3.3.1", "v3.3.1", true},
		{"3.3.1", "3.3.2", false},
		{"3.3.1", "vv3.3.1", false},
		{"", "", false},
		{"", "3.3.1", false},
	} {
		if got := namesUpdate(tc.named, tc.asked); got != tc.ok {
			t.Errorf("update.json names %q, asked for %q: %v", tc.named, tc.asked, got)
		}
	}
	// With no update.json, or one naming another, nothing is installed.
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := workerUpdate(t.Context(), dir, "3.3.1", log); !errors.Is(err, errNotNamed) {
		t.Errorf("no update.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "update.json"), []byte(`{"version":"3.3.2"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := workerUpdate(t.Context(), dir, "3.3.1", log); !errors.Is(err, errNotNamed) {
		t.Errorf("update.json names another: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, updateFolder)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the installer's folder was made: %v", err)
	}
	// Named, it goes on to the installer, which this build doesn't have.
	if err := os.WriteFile(filepath.Join(dir, "update.json"), []byte(`{"version":"v3.3.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := workerUpdate(t.Context(), dir, "3.3.1", log); errors.Is(err, errNotNamed) || err == nil {
		t.Errorf("named: %v", err)
	}
}

// The launch daemon's service starts with its installer: the worker's
// wants reach it.
func TestTheDaemonHasItsInstaller(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	svc, wait := daemonService(ctx, t.TempDir(), io.Discard, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if svc.Want == nil || svc.Updated == nil {
		t.Errorf("no installer: want %v, updated %v", svc.Want != nil, svc.Updated != nil)
	}
	cancel()
	wait()
}

// worker-update is the person's: as root it refuses before anything else.
func TestWorkerUpdateRefusesRoot(t *testing.T) {
	was := geteuid
	t.Cleanup(func() { geteuid = was })
	geteuid = func() int { return 0 }
	err := workerUpdateCommand([]string{"3.3.1"})
	if err == nil || !strings.Contains(err.Error(), "launch daemon installs its own") {
		t.Errorf("%v", err)
	}
}

// worker-update leaves the app's session: it is the leader of one of its
// own, which hangs up nothing it started.
func TestWorkerUpdateDetaches(t *testing.T) {
	if os.Getenv("WMM_TEST_DETACH") == "1" {
		detach()
		fmt.Printf("sid=%d pid=%d\n", must(syscall.Getsid(0)), os.Getpid())
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWorkerUpdateDetaches$")
	cmd.Env = append(os.Environ(), "WMM_TEST_DETACH=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var sid, pid int
	if _, err := fmt.Sscanf(strings.SplitN(string(out), "\n", 2)[0], "sid=%d pid=%d", &sid, &pid); err != nil {
		t.Fatalf("%q: %v", out, err)
	}
	if sid != pid {
		t.Errorf("in session %d, not its own (%d)", sid, pid)
	}
}

func must(v int, err error) int {
	if err != nil {
		panic(err)
	}
	return v
}

// The launch daemon's installer keeps to root's folder beside data/,
// never in the owner's data/.
func TestTheDaemonsInstallerIsOutsideData(t *testing.T) {
	root := "/Library/Application Support/WatchMyMedia Worker"
	dir := daemonUpdateDir(root)
	data := filepath.Join(root, claim.DataName)
	if rel, err := filepath.Rel(data, dir); err == nil && !strings.HasPrefix(rel, "..") {
		t.Errorf("%s is in %s", dir, data)
	}
	if filepath.Dir(dir) != root {
		t.Errorf("%s isn't in the daemon's folder", dir)
	}
}

// fakeRoot stands in for the daemon's installer.
type fakeRoot struct {
	wants   chan string
	started chan struct{}
	finish  chan error // what Run returns, once told
	stopped chan struct{}
}

func newFakeRoot() *fakeRoot {
	return &fakeRoot{wants: make(chan string, 4), started: make(chan struct{}), finish: make(chan error, 1), stopped: make(chan struct{})}
}

func (r *fakeRoot) Want(v string) { r.wants <- v }

func (r *fakeRoot) Run(ctx context.Context) error {
	close(r.started)
	defer close(r.stopped)
	select {
	case err := <-r.finish:
		return err
	case <-ctx.Done():
		// Saving what it did takes a moment: the service waits for it.
		time.Sleep(50 * time.Millisecond)
		return ctx.Err()
	}
}

// The service hands the worker's wants to the installer, stops once it has
// installed, or, replaced otherwise, once the installer has stopped; and
// the daemon waits for the installer on its way out.
func TestTheDaemonWaitsForItsInstaller(t *testing.T) {
	t.Run("installed", func(t *testing.T) {
		svc := &claim.Service{}
		root := newFakeRoot()
		wait := wireDaemon(t.Context(), svc, root)
		defer wait()
		if svc.Want == nil {
			t.Fatal("the worker's wants go nowhere")
		}
		svc.Want("3.3.1")
		if got := <-root.wants; got != "3.3.1" {
			t.Errorf("the installer was told %q", got)
		}
		<-root.started
		select {
		case <-svc.Updated:
			t.Fatal("stopped before anything was installed")
		case <-time.After(50 * time.Millisecond):
		}
		root.finish <- nil
		select {
		case <-svc.Updated:
		case <-time.After(10 * time.Second):
			t.Fatal("still running once installed")
		}
	})
	t.Run("replaced", func(t *testing.T) {
		replaced := make(chan struct{})
		svc := &claim.Service{Updated: replaced}
		root := newFakeRoot()
		wait := wireDaemon(t.Context(), svc, root)
		defer wait()
		<-root.started
		close(replaced)
		select {
		case <-svc.Updated:
		case <-time.After(10 * time.Second):
			t.Fatal("still running once replaced")
		}
		select {
		case <-root.stopped:
		default:
			t.Error("stopped while the installer was still running")
		}
	})
	t.Run("failed", func(t *testing.T) {
		svc := &claim.Service{}
		root := newFakeRoot()
		wait := wireDaemon(t.Context(), svc, root)
		defer wait()
		<-root.started
		root.finish <- context.Canceled
		<-root.stopped
		select {
		case <-svc.Updated:
			t.Error("stopped though nothing was installed")
		case <-time.After(50 * time.Millisecond):
		}
	})
	t.Run("shut down", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		svc := &claim.Service{}
		root := newFakeRoot()
		wait := wireDaemon(ctx, svc, root)
		<-root.started
		cancel()
		wait()
		select {
		case <-root.stopped:
		default:
			t.Error("the daemon left before its installer")
		}
	})
}
