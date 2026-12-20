package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/workers"
	"watchmymedia/server/internal/workers/claim"
	"watchmymedia/server/internal/workers/macupdate"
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
	noDaemon(t)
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
// own, which hangs up nothing it started, and a hang-up doesn't stop it.
// The command itself does it, before anything else can fail.
func TestWorkerUpdateDetaches(t *testing.T) {
	if os.Getenv("WMM_TEST_DETACH") == "1" {
		daemonFolder = t.TempDir()
		err := workerUpdateCommand([]string{"3.3.1"})
		fmt.Printf("sid=%d pid=%d hup=%v named=%v\n%v\n", must(syscall.Getsid(0)), os.Getpid(), signal.Ignored(syscall.SIGHUP), errors.Is(err, errNotNamed), err)
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWorkerUpdateDetaches$")
	// Named: a host's name (a CI runner's) isn't always a worker's.
	cmd.Env = append(os.Environ(), "WMM_TEST_DETACH=1", "WATCHMYMEDIA_WORKER_DIR="+t.TempDir(), "WATCHMYMEDIA_WORKER_NAME=Test Mac")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var sid, pid int
	var hup, named bool
	if _, err := fmt.Sscanf(strings.SplitN(string(out), "\n", 2)[0], "sid=%d pid=%d hup=%t named=%t", &sid, &pid, &hup, &named); err != nil {
		t.Fatalf("%q: %v", out, err)
	}
	if sid != pid || !hup {
		t.Errorf("in session %d, not its own (%d), or hangs up (ignored %v)", sid, pid, hup)
	}
	if !named {
		t.Errorf("worker-update didn't get as far as update.json: %q", out)
	}
}

// worker-update's installer keeps to the worker's folder and swaps in a
// version only while update.json names it, read again each time: the
// person may turn updates off, or the server change version, while the
// app's plays are waited for.
func TestTheAppsInstallerAsksUpdateJSONEachTime(t *testing.T) {
	dir := t.TempDir()
	in := appInstaller(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if in.Dir != filepath.Join(dir, updateFolder) {
		t.Errorf("its folder is %s", in.Dir)
	}
	for _, tc := range []struct {
		json string
		ok   bool
	}{
		{`{"version":"3.3.1"}`, true},
		{`{"version":"v3.3.1"}`, true},
		{`{"version":"3.3.2"}`, false},
		{"", false},
	} {
		path := filepath.Join(dir, "update.json")
		if tc.json == "" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte(tc.json), 0o600); err != nil {
			t.Fatal(err)
		}
		if in.Wanted == nil || in.Wanted("3.3.1") != tc.ok {
			t.Errorf("update.json %s: wanted %v", tc.json, !tc.ok)
		}
	}
}

// The app is found from the program's real path: started through a link
// (as a terminal's PATH may), the installer still replaces the app the
// program is in, not nothing.
func TestTheInstallersAppIsTheProgramsOwn(t *testing.T) {
	if os.Getenv("WMM_TEST_APP") == "1" {
		fmt.Printf("app=%s\n", macInstaller(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil))).App)
		return
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "WatchMyMedia.app")
	helpers := filepath.Join(app, "Contents", "Helpers")
	if err := os.MkdirAll(helpers, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(helpers, "watchmymedia")
	if err := os.Link(os.Args[0], exe); err != nil {
		t.Skipf("the test program can't be linked into an app: %v", err)
	}
	link := filepath.Join(root, "watchmymedia")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	for _, run := range []string{exe, link} {
		cmd := exec.CommandContext(t.Context(), run, "-test.run=^TestTheInstallersAppIsTheProgramsOwn$")
		cmd.Env = append(os.Environ(), "WMM_TEST_APP=1")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]); got != "app="+app {
			t.Errorf("run as %s: %q", run, got)
		}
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
	t.Run("put back", func(t *testing.T) {
		// The last install's app failed its check and the old one is
		// back: the daemon, from the app that failed, stops for launchd.
		svc := &claim.Service{}
		root := newFakeRoot()
		wait := wireDaemon(t.Context(), svc, root)
		defer wait()
		<-root.started
		root.finish <- fmt.Errorf("%w: 3.3.1, and 3.3.0 is back", macupdate.ErrUnconfirmed)
		select {
		case <-svc.Updated:
		case <-time.After(10 * time.Second):
			t.Fatal("still running once the old app was put back")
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

// noDaemon has the tests' Mac without a launch daemon running its worker.
func noDaemon(t *testing.T) string {
	t.Helper()
	was := daemonFolder
	t.Cleanup(func() { daemonFolder = was })
	daemonFolder = t.TempDir()
	return daemonFolder
}

// Where the launch daemon runs the worker it installs its updates, as
// root: worker-update stands aside before it reads anything, and goes on
// once the daemon is released.
func TestWorkerUpdateStandsAsideForTheDaemon(t *testing.T) {
	root := noDaemon(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "update.json"), []byte(`{"version":"3.3.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, claim.OwnerName), []byte("501\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := workerUpdate(t.Context(), dir, "3.3.1", log); !errors.Is(err, errDaemonInstalls) {
		t.Errorf("with the daemon claimed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, updateFolder)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the installer's folder was made: %v", err)
	}
	if err := os.Remove(filepath.Join(root, claim.OwnerName)); err != nil {
		t.Fatal(err)
	}
	if err := workerUpdate(t.Context(), dir, "3.3.1", log); errors.Is(err, errDaemonInstalls) || err == nil {
		t.Errorf("released: %v", err)
	}
}

// The launch daemon checks the app the last update put in place before
// it starts anything: one that failed stops it at once, for launchd to
// start the old program; anything else that kept it from checking is
// logged, and it goes on. It waits for its installer before it returns.
func TestTheDaemonChecksTheLastUpdateFirst(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var did []string
	start := func() (func(context.Context) error, func()) {
		did = append(did, "start")
		return func(context.Context) error { did = append(did, "run"); return errors.New("stopped") },
			func() { did = append(did, "wait") }
	}
	confirm := func(err error) func(context.Context) error {
		return func(context.Context) error { did = append(did, "confirm"); return err }
	}
	// The held service, which says each next try.
	hold := func() (func(*macupdate.HeldError), func()) {
		did = append(did, "hold")
		return func(h *macupdate.HeldError) { did = append(did, "tell "+h.Version+" "+h.RetryAt.Format(time.RFC3339)) },
			func() { did = append(did, "unhold") }
	}
	for _, tc := range []struct {
		confirm error
		want    string
		stops   bool
	}{
		{nil, "confirm run wait", false},
		{errors.New("the installer's folder: no"), "confirm run wait", false},
		{fmt.Errorf("%w: 3.3.1, and 3.3.0 is back", macupdate.ErrUnconfirmed), "confirm", true},
	} {
		did = nil
		err := runDaemon(t.Context(), confirm(tc.confirm), hold, start, log)
		if got := strings.Join(did, " "); strings.ReplaceAll(got, "start ", "") != tc.want {
			t.Errorf("confirm %v: did %s", tc.confirm, got)
		}
		if stops := errors.Is(err, macupdate.ErrUnconfirmed); stops != tc.stops || !stops && (err == nil || err.Error() != "stopped") {
			t.Errorf("confirm %v: %v", tc.confirm, err)
		}
	}
	// The old app can't be put back yet: only the held service starts,
	// told each next try, and the check runs again at the time it gives,
	// until it settles or the daemon stops; the held service stops first.
	first := time.Now().Truncate(time.Second)
	held := &macupdate.HeldError{Version: "3.3.1", From: "3.3.0", RetryAt: first, Err: errors.New("the swap failed")}
	did = nil
	n := 0
	settles := func(context.Context) error {
		did = append(did, "confirm")
		if n++; n < 4 {
			if n == 3 {
				held.RetryAt = first.Add(time.Second)
			}
			return fmt.Errorf("start: %w", held)
		}
		return nil
	}
	want := "confirm hold tell 3.3.1 " + first.Format(time.RFC3339) + " confirm confirm tell 3.3.1 " + first.Add(time.Second).Format(time.RFC3339) + " confirm unhold start run wait"
	if err := runDaemon(t.Context(), settles, hold, start, log); err == nil || err.Error() != "stopped" || strings.Join(did, " ") != want {
		t.Errorf("held three times: %v, did %v", err, did)
	}
	did = nil
	n = 0
	putBack := func(context.Context) error {
		did = append(did, "confirm")
		if n++; n < 2 {
			return held
		}
		return fmt.Errorf("%w: 3.3.1, and 3.3.0 is back", macupdate.ErrUnconfirmed)
	}
	if err := runDaemon(t.Context(), putBack, hold, start, log); !errors.Is(err, macupdate.ErrUnconfirmed) || strings.Join(did, " ") != "confirm hold tell 3.3.1 "+held.RetryAt.Format(time.RFC3339)+" confirm unhold" {
		t.Errorf("held, then put back: %v, did %v", err, did)
	}
	ctx, cancel := context.WithCancel(t.Context())
	did = nil
	holds := func(context.Context) error {
		did = append(did, "confirm")
		cancel()
		return held
	}
	if err := runDaemon(ctx, holds, hold, start, log); !errors.Is(err, context.Canceled) || strings.Join(did, " ") != "confirm hold tell 3.3.1 "+held.RetryAt.Format(time.RFC3339)+" unhold" {
		t.Errorf("held, then stopped: %v, did %v", err, did)
	}
}

// A worker the app started checks the app the last update put in place
// before anything runs, from its folder's installer, and stops when it
// failed; one the launch daemon started checks the app's install from its
// account's own worker folder, the daemon having checked its own.
func TestAnAppsWorkerChecksTheLastUpdateFirst(t *testing.T) {
	was := confirmApp
	t.Cleanup(func() { confirmApp = was })
	var asked []string
	confirmApp = func(dir string, _ *slog.Logger) func(context.Context) error {
		asked = append(asked, dir)
		return func(context.Context) error { return fmt.Errorf("%w: 3.3.1", macupdate.ErrUnconfirmed) }
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Worker{Dir: t.TempDir()}
	t.Setenv(claim.ChildEnv, "")
	if err := confirmUpdate(t.Context(), cfg, log); !errors.Is(err, macupdate.ErrUnconfirmed) {
		t.Errorf("an app's worker: %v", err)
	}
	if len(asked) != 1 || asked[0] != filepath.Join(cfg.Dir, updateFolder) {
		t.Errorf("checked from %v", asked)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(claim.ChildEnv, "1")
	if err := confirmUpdate(t.Context(), config.Worker{Dir: filepath.Join(t.TempDir(), "data")}, log); !errors.Is(err, macupdate.ErrUnconfirmed) {
		t.Errorf("the daemon's worker: %v", err)
	}
	if want := filepath.Join(home, "Library", "Application Support", "WatchMyMedia Worker", updateFolder); len(asked) != 2 || asked[1] != want {
		t.Errorf("the daemon's worker checked from %v, not %s", asked, want)
	}
}

// The worker command checks the app the last update put in place before
// anything runs, and stops when it failed.
func TestTheWorkerCommandChecksTheLastUpdateFirst(t *testing.T) {
	was := confirmApp
	t.Cleanup(func() { confirmApp = was })
	var asked []string
	confirmApp = func(dir string, _ *slog.Logger) func(context.Context) error {
		asked = append(asked, dir)
		return func(context.Context) error {
			return fmt.Errorf("%w: 3.3.1, and 3.3.0 is back", macupdate.ErrUnconfirmed)
		}
	}
	// Its processes' folder is a file, so a worker that went on without
	// the check fails at once rather than running.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "processes"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvPrefix+"WORKER_DIR", dir)
	t.Setenv(config.EnvPrefix+"WORKER_INSTALL", workers.InstallMacApp)
	t.Setenv(config.EnvPrefix+"WORKER_RUN_AS", "")
	// A name of its own: a runner's host name can be too long for one.
	t.Setenv(config.EnvPrefix+"WORKER_NAME", "Test Mac")
	t.Setenv(claim.ChildEnv, "")
	if err := workerCommand(); !errors.Is(err, macupdate.ErrUnconfirmed) {
		t.Errorf("the worker: %v", err)
	}
	if !slices.Equal(asked, []string{filepath.Join(dir, updateFolder)}) {
		t.Errorf("checked from %v", asked)
	}
}

// worker-update --put-back <version> puts back the app kept in the
// worker's own folder, as the version given, also where the launch daemon
// runs the worker: only the app's way keeps an app there. Anything but
// exactly the flag and a version is refused before anything else.
func TestWorkerUpdatePutsBackTheKeptApp(t *testing.T) {
	if os.Getenv("WMM_TEST_PUT_BACK") == "1" {
		putBackApp = func(dir string, _ *slog.Logger) func(context.Context, string) error {
			return func(_ context.Context, v string) error {
				fmt.Printf("%s %s\n", dir, v)
				return nil
			}
		}
		daemonFolder = t.TempDir()
		if err := os.WriteFile(filepath.Join(daemonFolder, claim.OwnerName), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := workerUpdateCommand([]string{"--put-back", "v3.3.1"}); err != nil {
			fmt.Println(err)
		}
		return
	}
	for _, args := range [][]string{{"--put-back"}, {"--put-back", "3.3.1", "3.3.1"}, {"--put-back3.3.1"}, {"3.3.1", "--put-back"}, {"-x", "3.3.1"}} {
		if err := workerUpdateCommand(args); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%q: %v", args, err)
		}
	}
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWorkerUpdatePutsBackTheKeptApp$")
	cmd.Env = append(os.Environ(), "WMM_TEST_PUT_BACK=1", "WATCHMYMEDIA_WORKER_DIR="+dir, "WATCHMYMEDIA_WORKER_NAME=Test Mac")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, updateFolder) + " v3.3.1\n"; !strings.HasPrefix(string(out), want) {
		t.Errorf("put back %q, want %q", out, want)
	}
}

// controlStatus is the status the worker in dir answers on its control
// address, as its app reads it.
func controlStatus(ctx context.Context, dir string) (workers.ControlStatus, error) {
	var info workers.ControlInfo
	var st workers.ControlStatus
	b, err := os.ReadFile(filepath.Join(dir, workers.ControlFile))
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return st, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.Address+workers.ControlPrefix+"/status", nil)
	if err != nil {
		return st, err
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return st, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return st, fmt.Errorf("status: %s", res.Status)
	}
	return st, json.NewDecoder(res.Body).Decode(&st)
}

// While the old app can't be put back, a worker's start neither joins nor
// converts, but answers its control address: the status's update says
// failed, not_signed, put_back and the next try, though update.json names
// nothing. Once the start settles, the control address goes.
func TestAHeldStartSaysSoOnItsControlAddress(t *testing.T) {
	was := confirmApp
	t.Cleanup(func() { confirmApp = was })
	t.Setenv(claim.ChildEnv, "")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Worker{Dir: t.TempDir(), Name: "attic", Install: workers.InstallMacApp}
	next := time.Now().Add(-time.Second).UTC().Truncate(time.Second)
	var seen workers.ControlStatus
	var seenErr error
	n := 0
	confirmApp = func(string, *slog.Logger) func(context.Context) error {
		return func(ctx context.Context) error {
			if n++; n == 1 {
				return &macupdate.HeldError{Version: "3.3.2", From: "3.3.1", RetryAt: next, Err: errors.New("the swap failed")}
			}
			seen, seenErr = controlStatus(ctx, cfg.Dir)
			return fmt.Errorf("%w: 3.3.2, and 3.3.1 is back", macupdate.ErrUnconfirmed)
		}
	}
	if err := confirmUpdate(t.Context(), cfg, log); !errors.Is(err, macupdate.ErrUnconfirmed) {
		t.Fatalf("confirmUpdate: %v", err)
	}
	u := seen.Update
	if seenErr != nil || u == nil || u.Version != "3.3.2" || u.State != workers.UpdateFailed || u.Error != macupdate.CodeNotSigned || u.Detail != macupdate.DetailPutBack ||
		u.RetryAt == nil || !u.RetryAt.Equal(next) {
		t.Errorf("held: %v, update %+v", seenErr, u)
	}
	if seen.State == workers.Joined || seen.Plays != 0 {
		t.Errorf("held, the worker is %s with %d plays", seen.State, seen.Plays)
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, workers.ControlFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the held control address outlives the hold: %v", err)
	}
}

// A worker the held launch daemon starts checks nothing and joins
// nothing: it answers its control address until it is stopped.
func TestTheHeldDaemonsWorkerOnlyAnswers(t *testing.T) {
	was := confirmApp
	t.Cleanup(func() { confirmApp = was })
	confirmApp = func(string, *slog.Logger) func(context.Context) error {
		t.Error("the held daemon's worker checked an app")
		return func(context.Context) error { return nil }
	}
	t.Setenv(claim.ChildEnv, "1")
	t.Setenv(heldEnv, "1")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Worker{Dir: t.TempDir(), Name: "attic", Install: workers.InstallMacApp}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- confirmUpdate(ctx, cfg, log) }()
	var st workers.ControlStatus
	var err error
	for range 200 {
		if st, err = controlStatus(ctx, cfg.Dir); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil || st.State == workers.Joined {
		t.Errorf("the held daemon's worker: %v, %s", err, st.State)
	}
	select {
	case err := <-done:
		t.Fatalf("returned before it was stopped: %v", err)
	default:
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, workers.ControlFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the control address outlives the worker: %v", err)
	}
}
