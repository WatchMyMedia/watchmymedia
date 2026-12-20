package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHelperWorker stands in for `watchmymedia worker`: it writes
// control.json and answers the control routes as the program does, with
// two of its own for the tests, /approve and /remove. Without a key it
// follows the server in server.json and asks it, writing the key it makes
// to its folder; with no server it waits to be told one. It records the
// environment it was given and how often it was told a server, and stops
// when its standard input closes. Mode "old" has no leave route; "offline"
// leaves without reaching the server; "deaf" drops the connection when
// asked to leave.
func TestHelperWorker(t *testing.T) {
	mode := os.Getenv("WMM_WORKER_TEST_HELPER")
	if mode == "" {
		return
	}
	dir := os.Getenv("WATCHMYMEDIA_WORKER_DIR")
	env := map[string]string{}
	for _, k := range []string{"WATCHMYMEDIA_WORKER_INSTALL", "WATCHMYMEDIA_WORKER_DIR", "WATCHMYMEDIA_WORKER_KEY", "WATCHMYMEDIA_WORKER_KEY_FD",
		"WATCHMYMEDIA_WORKER_KEY_STDIN", "WATCHMYMEDIA_WORKER_KEY_FILE", "WATCHMYMEDIA_WORKER_SERVER", "WATCHMYMEDIA_WORKER_HEALTH",
		"WATCHMYMEDIA_EXIT_ON_STDIN_EOF", "WATCHMYMEDIA_FFMPEG_PATH"} {
		if v, ok := os.LookupEnv(k); ok {
			env[k] = v
		}
	}
	// As the program does: the key is the first line of standard input,
	// read a byte at a time so the rest stays for the app's stop.
	key := ""
	if env["WATCHMYMEDIA_WORKER_KEY_STDIN"] == "1" {
		var line []byte
		b := make([]byte, 1)
		for n, err := os.Stdin.Read(b); err == nil && n == 1 && b[0] != '\n'; n, err = os.Stdin.Read(b) {
			line = append(line, b[0])
		}
		key = strings.TrimSpace(string(line))
		env[stdinKey] = key
	}
	b, _ := json.Marshal(env)
	_ = os.WriteFile(filepath.Join(dir, "env.json"), b, 0o600)
	if mode == "exit" {
		os.Exit(3)
	}
	// `worker leave`, run once as WatchMyMedia is uninstalled: it forgets
	// the key and the server, never the machine's id, says which on
	// standard output and why on standard error, and exits 0 either way.
	if os.Args[len(os.Args)-1] == "leave" {
		_ = os.Remove(filepath.Join(dir, KeyFileName))
		_ = os.Remove(filepath.Join(dir, FollowedFile))
		if mode == "offline" {
			fmt.Fprintln(os.Stderr, "Forgot Robin's server, which couldn't be told: remove this machine on its Transcoding page.")
			fmt.Println(ErrLeftOffline)
		} else {
			fmt.Fprintln(os.Stderr, "Left Robin's server.")
			fmt.Println("left")
		}
		os.Exit(0)
	}
	var mu sync.Mutex
	rev, changed, posts := 1, make(chan struct{}), 0
	s := Status{State: StateFinding, MeasuredPlays: 6, Name: "Jo's PC"}
	ask := func() {
		s.State, s.Code = StateWaiting, "K"+strconv.Itoa(os.Getpid())
		if _, err := os.Stat(filepath.Join(dir, KeyFileName)); err != nil {
			_ = os.WriteFile(filepath.Join(dir, KeyFileName), []byte("machine-key\n"), 0o600)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, FollowedFile)); err == nil {
		_ = json.Unmarshal(b, &s.Server)
		if key != "" {
			s.State = StateJoined
		} else {
			ask()
		}
	}
	set := func(f func()) {
		mu.Lock()
		f()
		rev++
		close(changed)
		changed = make(chan struct{})
		mu.Unlock()
	}
	answer := func(w http.ResponseWriter) {
		mu.Lock()
		cur := s
		cur.Rev = Rev(strconv.Itoa(rev))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(cur)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(4)
	}
	// As on Windows: control.json's token reads the status, changes the
	// settings and retests; control-admin.json's does everything.
	token, limited := "token-"+strconv.Itoa(os.Getpid()), "limited-"+strconv.Itoa(os.Getpid())
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer " + token:
		case "Bearer " + limited:
			switch r.URL.Path {
			case "/api/control/status", "/api/control/settings", "/api/control/retest":
			default:
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"forbidden"}`))
				return
			}
		default:
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/control/status":
			for {
				mu.Lock()
				cur, ch, n := s, changed, rev
				mu.Unlock()
				cur.Rev = Rev(strconv.Itoa(n))
				if r.URL.Query().Get("after") != string(cur.Rev) {
					_ = json.NewEncoder(w).Encode(cur)
					return
				}
				select {
				case <-ch:
				case <-r.Context().Done():
					return
				}
			}
		case "/api/control/settings":
			var in Settings
			_ = json.NewDecoder(r.Body).Decode(&in)
			set(func() {
				if in.Paused != nil {
					s.Paused = *in.Paused
					if s.Paused {
						s.State = StatePaused
					}
				}
			})
			w.WriteHeader(http.StatusNoContent) // an answer with no status
		case "/api/control/server":
			var in Choice
			_ = json.NewDecoder(r.Body).Decode(&in)
			set(func() {
				posts++
				_ = os.WriteFile(filepath.Join(dir, "posts"), []byte(strconv.Itoa(posts)), 0o600)
				// It leaves the old server first, forgetting its key.
				_ = os.Remove(filepath.Join(dir, KeyFileName))
				s.Server = Server{ID: in.ID, Name: "Robin's server", Address: in.Address}
				b, _ := json.Marshal(s.Server)
				_ = os.WriteFile(filepath.Join(dir, FollowedFile), b, 0o600)
				ask()
			})
			answer(w)
		case "/api/control/leave":
			switch mode {
			case "old":
				w.WriteHeader(http.StatusNotFound)
				return
			case "deaf":
				if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
					c.Close()
				}
				return
			}
			set(func() {
				_ = os.Remove(filepath.Join(dir, KeyFileName))
				_ = os.Remove(filepath.Join(dir, FollowedFile))
				s.State, s.Code, s.Server, s.Error = StateFinding, "", Server{}, ""
				if mode == "offline" {
					s.Error = ErrLeftOffline
				}
			})
			answer(w)
		case "/api/control/ask-again":
			var fresh struct {
				NewMachine bool `json:"newMachine"`
			}
			_ = json.NewDecoder(r.Body).Decode(&fresh)
			set(func() {
				// Asked afresh, it makes a new key.
				if s.Error == ErrServerChanged || fresh.NewMachine {
					_ = os.WriteFile(filepath.Join(dir, KeyFileName), []byte("machine-key-2\n"), 0o600)
				}
				s.State, s.Code, s.Error = StateWaiting, "K2", ""
			})
			answer(w)
		case "/busy":
			set(func() { s.State, s.Error, s.RetryAt = StateAsking, ErrBusy, time.Now().Add(500*time.Millisecond) })
		case "/testing":
			set(func() { s.State, s.Code = StateTesting, "" })
		case "/approve":
			set(func() { s.State, s.Code = StateJoined, "" })
		case "/remove":
			set(func() { s.State, s.Error = StateRemoved, r.URL.Query().Get("error") })
		}
	}))
	for _, f := range []struct{ name, token string }{{AdminFile, token}, {ControlFile, limited}} {
		ctl, _ := json.Marshal(Control{Address: l.Addr().String(), Token: f.token})
		_ = os.WriteFile(filepath.Join(dir, f.name+".tmp"), ctl, 0o600)
		_ = os.Rename(filepath.Join(dir, f.name+".tmp"), filepath.Join(dir, f.name))
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

type memKeys struct {
	mu  sync.Mutex
	key string
}

func (m *memKeys) Load() (string, error) { m.mu.Lock(); defer m.mu.Unlock(); return m.key, nil }
func (m *memKeys) Save(k string) error   { m.mu.Lock(); defer m.mu.Unlock(); m.key = k; return nil }
func (m *memKeys) Delete() error         { m.mu.Lock(); defer m.mu.Unlock(); m.key = ""; return nil }

func helperConfig(t *testing.T, mode string, changed chan struct{}) Config {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Config{Executable: exe, Args: []string{"-test.run=^TestHelperWorker$"}, Env: append(os.Environ(), "WMM_WORKER_TEST_HELPER="+mode),
		Dir: t.TempDir(), Install: "windows-app", Keys: &memKeys{}, StopTimeout: 5 * time.Second,
		OnChange: func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		}}
}

// waitView waits for the view to satisfy ok, woken by OnChange.
func waitView(t *testing.T, c *Controller, changed chan struct{}, what string, ok func(View) bool) View {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		v := c.View()
		if ok(v) {
			return v
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("waiting for %s, the view is %+v", what, v)
		}
	}
}

// stdinKey is where the helper notes the key it read from standard input.
const stdinKey = "key on standard input"

func helperEnv(t *testing.T, dir string) map[string]string {
	t.Helper()
	var env map[string]string
	b, err := os.ReadFile(filepath.Join(dir, "env.json"))
	if err == nil {
		err = json.Unmarshal(b, &env)
	}
	if err != nil {
		t.Fatal(err)
	}
	return env
}

var robinChoice = Choice{ID: "srv-1", Address: "http://192.0.2.10:27587"}

// run runs a controller until the test ends.
func run(t *testing.T, cfg Config) *Controller {
	t.Helper()
	c := New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return c
}

func posts(t *testing.T, dir string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "posts"))
	return string(b)
}

func TestTheControllerRunsTheWorkerAndKeepsItsKey(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := helperConfig(t, "worker", changed)
	keys := cfg.Keys.(*memKeys)
	c := run(t, cfg)
	ctx := context.Background()

	// Nothing runs until the PC is a worker.
	time.Sleep(50 * time.Millisecond)
	if v := c.View(); v.Phase != PhaseIdle {
		t.Fatalf("started by itself: %+v", v)
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, "env.json")); err == nil {
		t.Fatal("the program ran before Start")
	}
	c.Start()
	// It runs with no server, and waits to be told one.
	v := waitView(t, c, changed, "finding", func(v View) bool { return v.Have && v.Status.State == StateFinding })
	if head, _ := lines(Describe(v, Install{}, nil)); head != "Not set up yet" {
		t.Errorf("finding with no server: %q", head)
	}
	exe, _ := os.Executable()
	env := helperEnv(t, cfg.Dir)
	want := map[string]string{"WATCHMYMEDIA_WORKER_INSTALL": "windows-app", "WATCHMYMEDIA_WORKER_DIR": cfg.Dir, "WATCHMYMEDIA_EXIT_ON_STDIN_EOF": "1",
		"WATCHMYMEDIA_FFMPEG_PATH": filepath.Join(filepath.Dir(exe), "ffmpeg.exe"), "WATCHMYMEDIA_WORKER_HEALTH": "off",
		"WATCHMYMEDIA_WORKER_KEY_FILE": filepath.Join(cfg.Dir, KeyFileName)}
	if fmt.Sprint(env) != fmt.Sprint(want) {
		t.Errorf("the program's environment before approval:\n got %v\nwant %v", env, want)
	}

	// Setup chooses the server; the program asks it, with a key of its
	// own that the app doesn't keep until it is approved.
	if err := c.Follow(ctx, robinChoice); err != nil {
		t.Fatal(err)
	}
	v = waitView(t, c, changed, "the code", func(v View) bool { return v.Status.State == StateWaiting })
	if v.Status.Code == "" || v.Status.Server.ID != "srv-1" || posts(t, cfg.Dir) != "1" {
		t.Fatalf("%+v, told %s times", v, posts(t, cfg.Dir))
	}
	// Choosing it again asks nothing: that would ask to join again.
	if err := c.Follow(ctx, robinChoice); err != nil || posts(t, cfg.Dir) != "1" {
		t.Errorf("told the server again: %s %v", posts(t, cfg.Dir), err)
	}
	if k, _ := keys.Load(); k != "" {
		t.Errorf("kept a key nobody approved: %q", k)
	}
	// A new run while it waits asks with the key it made, from its file.
	code := v.Status.Code
	c.Restart()
	v = waitView(t, c, changed, "waiting again", func(v View) bool { return v.Have && v.Status.State == StateWaiting && v.Status.Code != code })
	if env := helperEnv(t, cfg.Dir); env[stdinKey] != "" {
		t.Errorf("a key nobody approved went in: %v", env)
	}

	// Approved and testing, it hasn't joined with its key yet: the app
	// keeps it out of the store.
	call(t, cfg.Dir, "/testing")
	waitView(t, c, changed, "testing", func(v View) bool { return v.Status.State == StateTesting })
	if k, _ := keys.Load(); k != "" {
		t.Errorf("kept a key it hadn't joined with: %q", k)
	}
	// Joined, the app moves its key into the store.
	call(t, cfg.Dir, "/approve")
	waitView(t, c, changed, "joined", func(v View) bool { return v.Status.State == StateJoined })
	if k, _ := keys.Load(); k != "machine-key" {
		t.Errorf("key kept as %q", k)
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, KeyFileName)); !os.IsNotExist(err) {
		t.Errorf("the key file is still there: %v", err)
	}
	if v := c.View(); v.Reached.IsZero() {
		t.Error("joined, but not reached")
	}

	paused := true
	if err := c.Change(ctx, Settings{Paused: &paused}); err != nil {
		t.Fatal(err)
	}
	waitView(t, c, changed, "paused", func(v View) bool { return v.Status.Paused })

	// A new run is given the key from the store, and joins.
	c.Restart()
	waitView(t, c, changed, "a new run", func(v View) bool { return v.Have && v.Status.State == StateJoined && !v.Status.Paused })
	if env := helperEnv(t, cfg.Dir); env[stdinKey] != "machine-key" || env["WATCHMYMEDIA_WORKER_KEY_STDIN"] != "1" ||
		env["WATCHMYMEDIA_WORKER_KEY"] != "" || env["WATCHMYMEDIA_WORKER_KEY_FILE"] != filepath.Join(cfg.Dir, KeyFileName) {
		t.Errorf("the second run's environment: %v", env)
	}

	// Removed from the server, its key is revoked: forget it.
	call(t, cfg.Dir, "/remove")
	waitView(t, c, changed, "removed", func(v View) bool { return v.Status.State == StateRemoved })
	if k, _ := keys.Load(); k != "" {
		t.Errorf("kept a revoked key %q", k)
	}

	c.Hold()
	waitView(t, c, changed, "held", func(v View) bool { return v.Phase == PhaseIdle && !v.Have })
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := c.Change(short, Settings{Paused: &paused}); err != ErrNotRunning {
		t.Errorf("a held worker took a change: %v", err)
	}
}

func TestAWorkerThatStopsIsStartedAgain(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := helperConfig(t, "exit", changed)
	c := New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	c.Start()
	v := waitView(t, c, changed, "failed", func(v View) bool { return v.Phase == PhaseFailed })
	if v.Error == "" {
		t.Error("failed with no reason")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't return once cancelled")
	}
}

// joinedConfig is a worker approved by Robin's server before.
func joinedConfig(t *testing.T, mode string, changed chan struct{}) Config {
	t.Helper()
	cfg := helperConfig(t, mode, changed)
	b, _ := json.Marshal(Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587"})
	if err := os.WriteFile(filepath.Join(cfg.Dir, FollowedFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = cfg.Keys.Save("machine-key")
	return cfg
}

func TestLeavingForgetsTheKeyAndLooksForAServerAgain(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := joinedConfig(t, "worker", changed)
	c := run(t, cfg)
	c.Start()
	waitView(t, c, changed, "joined", func(v View) bool { return v.Have && v.Status.State == StateJoined })
	if offline, err := c.Leave(context.Background()); err != nil || offline {
		t.Fatal(offline, err)
	}
	// The answer is the status: no wait for the next one.
	if v := c.View(); v.Status.State != StateFinding || v.Status.Server.Address != "" {
		t.Errorf("after leaving: %+v", v.Status)
	}
	if k, _ := cfg.Keys.Load(); k != "" {
		t.Errorf("kept the key: %q", k)
	}
}

func TestLeavingAServerThatCantBeToldSaysSo(t *testing.T) {
	for _, mode := range []string{"offline", "deaf"} {
		t.Run(mode, func(t *testing.T) {
			changed := make(chan struct{}, 1)
			cfg := joinedConfig(t, mode, changed)
			c := run(t, cfg)
			c.Start()
			waitView(t, c, changed, "joined", func(v View) bool { return v.Have && v.Status.State == StateJoined })
			if err := os.WriteFile(filepath.Join(cfg.Dir, MachineIDFile), []byte(testMachineID+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			offline, err := c.Leave(context.Background())
			if err != nil || !offline {
				t.Fatal(offline, err)
			}
			if k, _ := cfg.Keys.Load(); k != "" {
				t.Errorf("kept the key: %q", k)
			}
			// A program that didn't answer was stopped before its files
			// went, and started again with none.
			waitView(t, c, changed, "finding", func(v View) bool { return v.Have && v.Status.State == StateFinding })
			if _, err := os.Stat(filepath.Join(cfg.Dir, FollowedFile)); !os.IsNotExist(err) {
				t.Errorf("kept the server: %v", err)
			}
			// The machine stays the same machine.
			if id := MachineID(cfg.Dir); id != testMachineID {
				t.Errorf("the machine's id: %q", id)
			}
			if env := helperEnv(t, cfg.Dir); mode == "deaf" && env[stdinKey] != "" {
				t.Errorf("started again with the key: %v", env)
			}
		})
	}
}

func TestLeavingOnUninstallSaysWhetherTheServerWasTold(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := leaveArgs
	leaveArgs = []string{"-test.run=^TestHelperWorker$", "worker", "leave"}
	t.Cleanup(func() { leaveArgs = old })
	for mode, wantOffline := range map[string]bool{"worker": false, "offline": true} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("WMM_WORKER_TEST_HELPER", mode)
			dir := t.TempDir()
			for name, text := range map[string]string{FollowedFile: `{"id":"srv-1"}`, KeyFileName: "machine-key\n", MachineIDFile: testMachineID + "\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var log strings.Builder
			offline, err := LeaveNow(context.Background(), exe, dir, "windows-app", "machine-key", &log)
			if err != nil || offline != wantOffline {
				t.Fatalf("offline %v, %v; it said %q", offline, err, log.String())
			}
			if env := helperEnv(t, dir); env[stdinKey] != "machine-key" || env["WATCHMYMEDIA_WORKER_KEY"] != "" || env["WATCHMYMEDIA_WORKER_DIR"] != dir {
				t.Errorf("left with %v", env)
			}
			if !strings.Contains(log.String(), "Robin's server") {
				t.Errorf("the log: %q", log.String())
			}
			if MachineID(dir) != testMachineID {
				t.Error("forgot the machine's id")
			}
		})
	}
}

func TestTheKeyIsForgottenOnlyWhenTheServerRevokedIt(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := joinedConfig(t, "worker", changed)
	c := run(t, cfg)
	c.Start()
	waitView(t, c, changed, "joined", func(v View) bool { return v.Have && v.Status.State == StateJoined })
	// Removed for a reason this app doesn't know: no revoking.
	call(t, cfg.Dir, "/remove?error=something_new")
	waitView(t, c, changed, "removed", func(v View) bool { return v.Status.State == StateRemoved })
	if k, _ := cfg.Keys.Load(); k != "machine-key" {
		t.Errorf("forgot the key for an unknown reason: %q", k)
	}
	// The server doesn't know this PC: the key stays until the person asks
	// again, which asks afresh.
	call(t, cfg.Dir, "/remove?error="+ErrServerChanged)
	waitView(t, c, changed, "changed", func(v View) bool { return v.Status.Error == ErrServerChanged })
	if k, _ := cfg.Keys.Load(); k != "machine-key" {
		t.Errorf("forgot the key before Ask again: %q", k)
	}
	if err := c.AskAgain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if k, _ := cfg.Keys.Load(); k != "" {
		t.Errorf("kept the key the server no longer knows: %q", k)
	}
	// The new key it made is kept once it joins.
	call(t, cfg.Dir, "/approve")
	waitView(t, c, changed, "joined again", func(v View) bool { return v.Status.State == StateJoined })
	if k, _ := cfg.Keys.Load(); k != "machine-key-2" {
		t.Errorf("kept %q", k)
	}
}

func TestAPCWhoseApprovalIsInUseElsewhereJoinsAsANewMachine(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := joinedConfig(t, "worker", changed)
	c := run(t, cfg)
	c.Start()
	waitView(t, c, changed, "joined", func(v View) bool { return v.Have && v.Status.State == StateJoined })
	call(t, cfg.Dir, "/remove?error="+ErrDuplicate)
	waitView(t, c, changed, "a duplicate", func(v View) bool { return v.Status.Error == ErrDuplicate })
	if k, _ := cfg.Keys.Load(); k != "machine-key" {
		t.Errorf("forgot the key before it was asked to: %q", k)
	}
	if err := c.JoinAsNew(context.Background()); err != nil {
		t.Fatal(err)
	}
	if k, _ := cfg.Keys.Load(); k != "" {
		t.Errorf("kept the key another machine has: %q", k)
	}
	call(t, cfg.Dir, "/approve")
	waitView(t, c, changed, "joined again", func(v View) bool { return v.Status.State == StateJoined })
	if k, _ := cfg.Keys.Load(); k != "machine-key-2" {
		t.Errorf("kept %q", k)
	}
}

func TestABusyServerIsAskedAgainWhenItSaysItMayTakeThePC(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := joinedConfig(t, "worker", changed)
	c := run(t, cfg)
	c.Start()
	waitView(t, c, changed, "joined", func(v View) bool { return v.Have && v.Status.State == StateJoined })
	call(t, cfg.Dir, "/busy")
	waitView(t, c, changed, "busy", func(v View) bool { return v.Status.Error == ErrBusy })
	// Its retryAt is a moment away; then it asks by itself.
	v := waitView(t, c, changed, "asking again", func(v View) bool { return v.Status.State == StateWaiting })
	if v.Status.Code != "K2" {
		t.Errorf("%+v", v.Status)
	}
}

func TestTheKeyIsKeptForTheServerChosenOnly(t *testing.T) {
	robin := Status{State: StateJoined, Server: Server{ID: "srv-1"}}
	for _, c := range []struct {
		s    Status
		id   string
		want bool
	}{
		{robin, "srv-1", true},
		{robin, "", true},
		{robin, "srv-2", false},
		{Status{State: StatePaused, Server: Server{ID: "srv-1"}}, "srv-1", true},
		{Status{State: StateNeedsUpdate, Server: Server{ID: "srv-1"}}, "srv-1", true},
		{Status{State: StateTesting, Server: Server{ID: "srv-1"}}, "srv-1", false},
		{Status{State: StateJoined, Server: Server{Address: "http://192.0.2.10:27587"}}, "", false},
		{Status{State: StateWaiting, Server: Server{ID: "srv-1"}}, "srv-1", false},
	} {
		if got := c.s.Proves(c.id); got != c.want {
			t.Errorf("%s at %+v for %q: %v", c.s.State, c.s.Server, c.id, got)
		}
	}
}

func TestAProgramThatCantLeaveStartsAgainWithNoServer(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := joinedConfig(t, "old", changed)
	c := run(t, cfg)
	c.Start()
	waitView(t, c, changed, "joined", func(v View) bool { return v.Have && v.Status.State == StateJoined })
	if offline, err := c.Leave(context.Background()); err != nil || !offline {
		t.Fatal(offline, err)
	}
	waitView(t, c, changed, "finding", func(v View) bool { return v.Have && v.Status.State == StateFinding })
	if k, _ := cfg.Keys.Load(); k != "" {
		t.Errorf("kept the key: %q", k)
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, FollowedFile)); !os.IsNotExist(err) {
		t.Errorf("kept the server: %v", err)
	}
}

func TestAnotherServerKeepsThePCsKey(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := joinedConfig(t, "worker", changed)
	c := run(t, cfg)
	c.Start()
	waitView(t, c, changed, "joined", func(v View) bool { return v.Have && v.Status.State == StateJoined })
	if err := c.Follow(context.Background(), Choice{Address: "http://192.0.2.40:27587"}); err != nil {
		t.Fatal(err)
	}
	if v := c.View(); v.Status.State != StateWaiting || v.Status.Server.Address != "http://192.0.2.40:27587" {
		t.Errorf("%+v", v.Status)
	}
	// The key is this PC's own; the new server approves it too.
	if k, _ := cfg.Keys.Load(); k != "machine-key" {
		t.Errorf("forgot the PC's key: %q", k)
	}
}

func TestWatchingTheServiceReadsItsControlFile(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	changed := make(chan struct{}, 1)
	restarted := make(chan struct{}, 1)
	var asked []string
	c := New(Config{Dir: dir, OnChange: func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, Restart: func() error { restarted <- struct{}{}; return nil },
		Admin: func(_ context.Context, do string, choice Choice) (Status, error) {
			asked = append(asked, do+" "+choice.ID)
			if do == DoLeave {
				return Status{Rev: "9", State: StateFinding, Error: ErrLeftOffline}, nil
			}
			return Status{}, nil
		}})
	if !c.Watching() {
		t.Fatal("a controller with no program to run should watch")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	// The service writes control.json when it starts, after the tray.
	time.Sleep(30 * time.Millisecond)
	b, _ := json.Marshal(f.control())
	if err := os.WriteFile(filepath.Join(dir, ControlFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	waitView(t, c, changed, "the service's code", func(v View) bool { return v.Have && v.Status.Code == "M3TA" })
	f.set(func(s *Status) { s.State, s.Code, s.Plays = StateJoined, "", 2 })
	waitView(t, c, changed, "two plays", func(v View) bool { return v.Status.Plays == 2 })
	// What only an administrator may ask goes through Admin; a new test
	// goes to the program, as its users may ask.
	ctx2 := context.Background()
	if c.AskAgain(ctx2) != nil || c.Follow(ctx2, Choice{ID: "srv-2"}) != nil || c.Follow(ctx2, Choice{ID: "srv-1"}) != nil || c.Retest(ctx2) != nil {
		t.Fatal("a change failed")
	}
	if offline, err := c.Leave(ctx2); err != nil || !offline {
		t.Errorf("the service's leaving said %v %v", offline, err)
	}
	if strings.Join(asked, ",") != "ask-again ,server srv-2,leave " {
		t.Errorf("asked as an administrator: %q", asked)
	}
	// The status may be asked for again after the test (a long-poll the
	// test's change ended), so only what changes anything is compared.
	f.mu.Lock()
	var posts []string
	for _, call := range f.calls {
		if !strings.HasPrefix(call, "GET ") {
			posts = append(posts, call)
		}
	}
	f.mu.Unlock()
	if strings.Join(posts, ",") != "POST /api/control/retest" {
		t.Errorf("the program was asked %v", posts)
	}
	c.Restart()
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("Try now didn't restart the service")
	}
}

// call sends one of the helper's own routes.
func call(t *testing.T, dir, path string) {
	t.Helper()
	ctl, err := ReadAdminControl(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := http.NewRequest(http.MethodPost, "http://"+ctl.Address+path, nil)
	r.Header.Set("Authorization", "Bearer "+ctl.Token)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

// Leaving forgets the server and the key, in the file and in the store,
// and keeps the machine's id; nothing there to forget is no failure.
func TestLeavingForgetsTheServerAndTheKeyButNotTheMachine(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{FollowedFile, KeyFileName, "machine-id"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keys := &memKeys{key: "wmo_k"}
	if err := Forget(dir, keys); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{FollowedFile, KeyFileName} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there", name)
		}
	}
	if k, _ := keys.Load(); k != "" {
		t.Error("the key is still kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "machine-id")); err != nil {
		t.Error("forgot the machine")
	}
	if err := Forget(dir, nil); err != nil {
		t.Errorf("forgetting again: %v", err)
	}
}

// testMachineID is a machine's id as the worker program makes one.
const testMachineID = "0123456789abcdef0123456789abcdef"

// The app carries the machine's id into a switch only in the form the
// program reads, so the service never writes anything else as it.
func TestAMachinesIDIsTakenOnlyInTheProgramsForm(t *testing.T) {
	for text, want := range map[string]string{
		testMachineID:                   testMachineID,
		testMachineID + "\r\n":          testMachineID,
		"  " + testMachineID + "\n":     testMachineID,
		"machine-1":                     "",
		testMachineID + "0":             "",
		testMachineID[:31] + " ":        "",
		testMachineID[:31] + "\x00":     "",
		testMachineID[:30] + "\u202e":   "",
		testMachineID[:30] + "\xff\xfe": "",
		"":                              "",
		strings.Repeat(" ", 2000) + testMachineID: "",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, MachineIDFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := MachineID(dir); got != want {
			t.Errorf("%q was read as %q", text, got)
		}
	}
	if MachineID(t.TempDir()) != "" {
		t.Error("a folder with no id")
	}
}
