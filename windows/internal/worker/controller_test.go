package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

// TestHelperWorker stands in for `watchmymedia worker`: it writes
// control.json and answers the control routes as the program does, with
// two of its own for the tests, /approve and /remove. It records the
// environment it was given, and stops when its standard input closes.
func TestHelperWorker(t *testing.T) {
	mode := os.Getenv("WMM_WORKER_TEST_HELPER")
	if mode == "" {
		return
	}
	dir := os.Getenv("WATCHMYMEDIA_WORKER_DIR")
	env := map[string]string{}
	for _, k := range []string{"WATCHMYMEDIA_WORKER_INSTALL", "WATCHMYMEDIA_WORKER_DIR", "WATCHMYMEDIA_WORKER_KEY", "WATCHMYMEDIA_WORKER_KEY_FILE",
		"WATCHMYMEDIA_WORKER_SERVER", "WATCHMYMEDIA_WORKER_HEALTH", "WATCHMYMEDIA_EXIT_ON_STDIN_EOF", "WATCHMYMEDIA_FFMPEG_PATH"} {
		if v, ok := os.LookupEnv(k); ok {
			env[k] = v
		}
	}
	b, _ := json.Marshal(env)
	_ = os.WriteFile(filepath.Join(dir, "env.json"), b, 0o600)
	if mode == "exit" {
		os.Exit(3)
	}
	var mu sync.Mutex
	rev, changed := 1, make(chan struct{})
	s := Status{State: StateWaiting, Code: "M3TA", MeasuredPlays: 6, Name: "Jo's PC", Server: ServerInfo{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587"}}
	if os.Getenv("WATCHMYMEDIA_WORKER_KEY") != "" {
		s.State, s.Code = StateJoined, ""
	}
	set := func(f func()) {
		mu.Lock()
		f()
		rev++
		close(changed)
		changed = make(chan struct{})
		mu.Unlock()
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(4)
	}
	token := "token-" + strconv.Itoa(os.Getpid())
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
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
			w.WriteHeader(http.StatusNoContent)
		case "/approve":
			_ = os.WriteFile(filepath.Join(dir, KeyFileName), []byte("machine-key\n"), 0o600)
			set(func() { s.State, s.Code = StateJoined, "" })
		case "/remove":
			set(func() { s.State = StateRemoved })
		}
	}))
	ctl, _ := json.Marshal(Control{Address: l.Addr().String(), Token: token})
	_ = os.WriteFile(filepath.Join(dir, ControlFile+".tmp"), ctl, 0o600)
	_ = os.Rename(filepath.Join(dir, ControlFile+".tmp"), filepath.Join(dir, ControlFile))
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
		Server: func() string { return "http://192.0.2.10:27587" },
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

func TestTheControllerRunsTheWorkerAndKeepsItsKey(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := helperConfig(t, "worker", changed)
	keys := cfg.Keys.(*memKeys)
	c := New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	// Nothing runs until setup has a server for it.
	time.Sleep(50 * time.Millisecond)
	if v := c.View(); v.Phase != PhaseIdle {
		t.Fatalf("started by itself: %+v", v)
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, "env.json")); err == nil {
		t.Fatal("the program ran before Start")
	}
	c.Start()
	v := waitView(t, c, changed, "the code", func(v View) bool { return v.Have && v.Status.Code == "M3TA" })
	if v.Phase != PhaseRunning || v.Status.Server.Name != "Robin's server" {
		t.Fatalf("%+v", v)
	}
	exe, _ := os.Executable()
	env := helperEnv(t, cfg.Dir)
	want := map[string]string{"WATCHMYMEDIA_WORKER_INSTALL": "windows-app", "WATCHMYMEDIA_WORKER_DIR": cfg.Dir, "WATCHMYMEDIA_EXIT_ON_STDIN_EOF": "1",
		"WATCHMYMEDIA_FFMPEG_PATH": filepath.Join(filepath.Dir(exe), "ffmpeg.exe"), "WATCHMYMEDIA_WORKER_SERVER": "http://192.0.2.10:27587",
		"WATCHMYMEDIA_WORKER_HEALTH": "off"}
	if fmt.Sprint(env) != fmt.Sprint(want) {
		t.Errorf("the program's environment before approval:\n got %v\nwant %v", env, want)
	}

	// Approved, the program writes its key; the app moves it to the store.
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

	// A new run is given the key from the store, not the file.
	c.Restart()
	waitView(t, c, changed, "a new run", func(v View) bool { return v.Have && v.Status.State == StateJoined && !v.Status.Paused })
	if env := helperEnv(t, cfg.Dir); env["WATCHMYMEDIA_WORKER_KEY"] != "machine-key" || env["WATCHMYMEDIA_WORKER_KEY_FILE"] != "" {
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
	if err := c.Change(ctx, Settings{Paused: &paused}); err != ErrNotRunning {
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

func TestAKeyLeftFromAnEarlierRunIsKeptBeforeStarting(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := helperConfig(t, "worker", changed)
	if err := os.WriteFile(filepath.Join(cfg.Dir, KeyFileName), []byte("left-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	c.Start()
	waitView(t, c, changed, "joined with it", func(v View) bool { return v.Have && v.Status.State == StateJoined })
	if env := helperEnv(t, cfg.Dir); env["WATCHMYMEDIA_WORKER_KEY"] != "left-key" {
		t.Errorf("started with %v", env)
	}
}

func TestAServiceKeepsItsKeyFile(t *testing.T) {
	changed := make(chan struct{}, 1)
	cfg := helperConfig(t, "worker", changed)
	cfg.Keys, cfg.Install, cfg.KeyFile = nil, "windows-service", filepath.Join(t.TempDir(), "Key", "key")
	c := New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	c.Start()
	waitView(t, c, changed, "the code", func(v View) bool { return v.Have })
	env := helperEnv(t, cfg.Dir)
	if env["WATCHMYMEDIA_WORKER_INSTALL"] != "windows-service" || env["WATCHMYMEDIA_WORKER_KEY_FILE"] != cfg.KeyFile || env["WATCHMYMEDIA_WORKER_KEY"] != "" {
		t.Errorf("the service's environment: %v", env)
	}
	call(t, cfg.Dir, "/approve")
	waitView(t, c, changed, "joined", func(v View) bool { return v.Status.State == StateJoined })
	if _, err := os.Stat(filepath.Join(cfg.Dir, KeyFileName)); err != nil {
		t.Errorf("a service's key file was taken: %v", err)
	}
}

func TestWatchingTheServiceReadsItsControlFile(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	changed := make(chan struct{}, 1)
	restarted := make(chan struct{}, 1)
	c := New(Config{Dir: dir, OnChange: func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, Restart: func() error { restarted <- struct{}{}; return nil }})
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
	ctl, err := ReadControl(dir)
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
