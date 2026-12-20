//go:build darwin

package macupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// appTest is an App over a testInstall, with the app and its worker
// standing in as a count of polls they keep running for, and a control
// address that records what it is told.
type appTest struct {
	*testInstall
	app      *App
	mu       sync.Mutex
	reports  []string
	versions []string
	opened   int
	// left is how many more looks find something running from the
	// bundle; open says whether the app is among it at first.
	left int
	open bool
}

func newAppTest(t *testing.T) *appTest {
	t.Helper()
	at := &appTest{testInstall: newTestInstall(t)}
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Progress
		if r.Header.Get("Authorization") != "Bearer secret" || r.URL.Path != "/api/control/update" || json.NewDecoder(r.Body).Decode(&p) != nil {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		at.mu.Lock()
		at.reports = append(at.reports, p.State+":"+p.Error)
		at.versions = append(at.versions, p.Version)
		at.mu.Unlock()
	}))
	t.Cleanup(control.Close)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "control.json"), fmt.Appendf(nil, `{"address":%q,"token":"secret"}`, control.URL), 0o600); err != nil {
		t.Fatal(err)
	}
	at.app = &App{In: at.in, Dir: dir, Log: at.in.Log, poll: 5 * time.Millisecond, client: control.Client(),
		running: func(string) (bool, bool, error) {
			at.mu.Lock()
			defer at.mu.Unlock()
			if at.left > 0 {
				at.left--
				return true, at.open, nil
			}
			return false, false, nil
		},
		open: func(context.Context, string) error {
			at.mu.Lock()
			at.opened++
			at.mu.Unlock()
			return nil
		}}
	return at
}

// The app's installer says how it goes on the worker's control address,
// swaps only once nothing runs from the bundle (the app drained its worker
// and quit), and opens the new app.
func TestAppSwapsOnceTheAppHasQuit(t *testing.T) {
	at := newAppTest(t)
	at.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	at.left, at.open = 5, true
	// Asked for as the app has it, in a release's tag form; told bare.
	if err := at.app.Install(context.Background(), "v3.3.1"); err != nil {
		t.Fatal(err)
	}
	for _, v := range at.versions {
		if v != "3.3.1" {
			t.Errorf("the worker heard of version %q", v)
		}
	}
	if at.left != 0 {
		t.Errorf("swapped with %d looks to go", at.left)
	}
	if at.installed() != "3.3.1" || at.opened != 1 {
		t.Errorf("installed %q, opened %d times", at.installed(), at.opened)
	}
	want := []string{"downloading:", "installing:", "waiting_for_plays:", "installing:"}
	if !slices.Equal(at.reports, want) {
		t.Errorf("the worker heard %v, want %v", at.reports, want)
	}
}

// An app that wasn't open isn't opened, and one that quit for a swap that
// then failed is opened again as it was.
func TestAppOpensTheAppOnlyIfItWasOpen(t *testing.T) {
	at := newAppTest(t)
	at.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	if err := at.app.Install(context.Background(), "3.3.1"); err != nil {
		t.Fatal(err)
	}
	if at.opened != 0 {
		t.Errorf("opened %d times", at.opened)
	}

	at = newAppTest(t)
	at.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	at.left, at.open = 1, true
	at.mac.fail["swap"] = CodeNotWritable
	if err := at.app.Install(context.Background(), "3.3.1"); CodeOf(err) != CodeNotWritable {
		t.Fatalf("%v", err)
	}
	if at.opened != 1 || at.installed() != "3.3.0" {
		t.Errorf("opened %d times, installed %q", at.opened, at.installed())
	}
	if last := at.reports[len(at.reports)-1]; last != "failed:not_writable" {
		t.Errorf("the worker heard %v", at.reports)
	}
}

// An app still open when the install stops short of the swap never quit,
// and isn't opened again: neither when the download fails before the wait
// for plays, nor when the wait is stopped.
func TestAppOpensNothingThatNeverQuit(t *testing.T) {
	at := newAppTest(t)
	at.fs.add(release{version: "3.3.1", body: image("3.3.1"), sig: make([]byte, 64)})
	at.left, at.open = 1<<20, true
	if err := at.app.Install(context.Background(), "3.3.1"); CodeOf(err) != CodeSignature || at.opened != 0 {
		t.Errorf("a download that fails: %v; opened %d times", err, at.opened)
	}

	at = newAppTest(t)
	at.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	at.left, at.open = 1<<20, true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	running, looks := at.app.running, 0
	at.app.running = func(bundle string) (bool, bool, error) {
		if looks++; looks == 3 {
			cancel()
		}
		return running(bundle)
	}
	if err := at.app.Install(ctx, "3.3.1"); !errors.Is(err, context.Canceled) || at.opened != 0 || at.installed() != "3.3.0" {
		t.Errorf("a wait that is stopped: %v; opened %d times; installed %q", err, at.opened, at.installed())
	}
}

// The installer tells what runs from the bundle by the processes' own
// programs: the app's, and anything else in it, such as the worker.
func TestBundleRunning(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "Test.app")
	start := func(dir string) *exec.Cmd {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(bundle, "Contents", dir), 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile("/bin/sleep")
		if err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(bundle, "Contents", dir, "sleepy")
		if err := os.WriteFile(exe, b, 0o755); err != nil { //nolint:gosec // G306: a program
			t.Fatal(err)
		}
		// A system program copied elsewhere runs only signed again.
		sh(t, "codesign", "--force", "--sign", "-", exe)
		cmd := exec.CommandContext(t.Context(), exe, "60")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd
	}
	real, err := filepath.EvalSymlinks(bundle[:len(bundle)-len("/Test.app")])
	if err != nil {
		t.Fatal(err)
	}
	bundle = filepath.Join(real, "Test.app")
	if busy, app, err := bundleRunning(bundle); err != nil || busy || app {
		t.Fatalf("nothing started: %v %v %v", busy, app, err)
	}
	worker := start("Helpers")
	if busy, app, err := bundleRunning(bundle); err != nil || !busy || app {
		t.Errorf("the worker alone: %v %v %v", busy, app, err)
	}
	app := start("MacOS")
	if busy, isApp, err := bundleRunning(bundle); err != nil || !busy || !isApp {
		t.Errorf("the app and its worker: %v %v %v", busy, isApp, err)
	}
	for _, c := range []*exec.Cmd{app, worker} {
		_ = c.Process.Kill()
		_ = c.Wait()
	}
	if busy, _, err := bundleRunning(bundle); err != nil || busy {
		t.Errorf("both stopped: %v %v", busy, err)
	}
	if busy, _, err := bundleRunning(filepath.Join(real, "Other.app")); err != nil || busy {
		t.Errorf("another app: %v %v", busy, err)
	}
	// Started through a link outside the bundle (as /usr/local/bin's
	// would be), or by a path relative to the bundle's folder, it is the
	// bundle's all the same: the kernel says where the program is.
	worker = start("Helpers")
	_ = worker.Process.Kill()
	_ = worker.Wait()
	exe := filepath.Join(bundle, "Contents", "Helpers", "sleepy")
	link := filepath.Join(real, "watchmymedia")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	for _, how := range []struct{ name, path, dir string }{
		{"through a link", link, ""},
		{"by a relative path", "./sleepy", filepath.Dir(exe)},
	} {
		cmd := exec.CommandContext(t.Context(), how.path, "60")
		cmd.Dir = how.dir
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if busy, _, err := bundleRunning(bundle); err != nil || !busy {
			t.Errorf("%s: %v %v", how.name, busy, err)
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	// The bundle named through a link is the same bundle.
	alias := filepath.Join(real, "Alias.app")
	if err := os.Symlink(bundle, alias); err != nil {
		t.Fatal(err)
	}
	worker = start("Helpers")
	if busy, _, err := bundleRunning(alias); err != nil || !busy {
		t.Errorf("the bundle by a link: %v %v", busy, err)
	}
	// A bundle whose name begins this one's isn't this one.
	prefix := bundle[:len(bundle)-len(".app")]
	if err := os.Mkdir(prefix, 0o755); err != nil {
		t.Fatal(err)
	}
	if busy, _, err := bundleRunning(prefix); err != nil || busy {
		t.Errorf("a folder whose name begins the bundle's: %v %v", busy, err)
	}
	_ = worker.Process.Kill()
	_ = worker.Wait()
	if busy, _, err := bundleRunning(filepath.Join(real, "Gone.app")); err != nil || busy {
		t.Errorf("a bundle that isn't there: %v %v", busy, err)
	}
}

// The installer doesn't count itself: worker-update runs from the bundle
// it replaces.
func TestBundleRunningLeavesItselfOut(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		t.Fatal(err)
	}
	if busy, _, err := bundleRunning(filepath.Dir(exe)); err != nil || busy {
		t.Errorf("this test, running from %s: %v %v", filepath.Dir(exe), busy, err)
	}
	if path, err := procPath(os.Getpid()); err != nil || path != exe {
		t.Errorf("procPath gives %q, %v; want %s", path, err, exe)
	}
}

// While the processes can't be listed, the app and its worker aren't taken
// to have stopped.
func TestAnErrorListingProcessesIsNoStop(t *testing.T) {
	a := &App{In: &Installer{App: "/Applications/WatchMyMedia.app"}, poll: time.Millisecond,
		running: func(string) (bool, bool, error) { return false, false, errors.New("can't list") }}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := a.quiesce(ctx); err == nil {
		t.Error("taken to have stopped")
	}
}

// What it tells the worker goes only to the worker's own loopback control
// address, with the token control.json gives.
func TestTheWorkerIsToldOnlyOnLoopback(t *testing.T) {
	heard := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		heard <- r.Header.Get("Authorization")
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	for _, tc := range []struct {
		address string
		ok      bool
	}{
		{"http://127.0.0.1:" + port, true},
		{"http://localhost:" + port, false},
		{"http://127.0.0.1.example:" + port, false},
		{"https://127.0.0.1:" + port, false},
		{"http://user@127.0.0.1:" + port, false},
		{"http://192.0.2.1:" + port, false},
	} {
		dir := t.TempDir()
		b, _ := json.Marshal(map[string]string{"address": tc.address, "token": "secret"})
		if err := os.WriteFile(filepath.Join(dir, "control.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		a := NewApp(&Installer{}, dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
		a.client.Timeout = time.Second
		err := a.post(Progress{Version: "3.3.1", State: StateDownloading})
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.address, err)
		}
		if tc.ok {
			if got := <-heard; got != "Bearer secret" {
				t.Errorf("sent %q", got)
			}
		}
	}
	// Nor https, though a server there answers and the client trusts it:
	// the worker's control address is plain http on loopback.
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		heard <- r.Header.Get("Authorization")
	}))
	defer tlsSrv.Close()
	dir := t.TempDir()
	b, _ := json.Marshal(map[string]string{"address": tlsSrv.URL, "token": "secret"})
	if err := os.WriteFile(filepath.Join(dir, "control.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	a := NewApp(&Installer{}, dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.client.Transport = tlsSrv.Client().Transport
	if err := a.post(Progress{Version: "3.3.1", State: StateDownloading}); err == nil {
		t.Errorf("%s: told", tlsSrv.URL)
	}
	select {
	case got := <-heard:
		t.Errorf("a refused address was sent to: %q", got)
	default:
	}
}

// The app's put back waits for the app to quit (nothing running from the
// installed app, the record's path, not the program's own in the kept
// folder), and opens the old app once it is back; one refused leaves the
// app closed, which would only refuse the same program again.
func TestAppPutBackOpensTheOldApp(t *testing.T) {
	at := newAppTest(t)
	dir := installKept(t, at.testInstall)
	installed := at.in.App
	running := at.app.running
	var asked []string
	at.app.running = func(bundle string) (bool, bool, error) {
		asked = append(asked, bundle)
		return running(bundle)
	}
	keptProgram(at.testInstall, dir)
	if err := at.app.PutBack(context.Background(), "3.3.2"); !errors.Is(err, ErrNothingToPutBack) || at.opened != 0 {
		t.Errorf("another version: %v; opened %d times", err, at.opened)
	}
	at.left = 2
	if err := at.app.PutBack(context.Background(), "3.3.1"); err != nil || at.opened != 1 || at.installed() != "3.3.0" {
		t.Errorf("%v; opened %d times; installed %q", err, at.opened, at.installed())
	}
	if len(asked) != 3 || slices.ContainsFunc(asked, func(b string) bool { return b != installed }) {
		t.Errorf("waited on %v, not %s", asked, installed)
	}
}
