package worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/windows/internal/server"
)

// KeyStore keeps the key the server made for this PC, when the program runs
// in someone's own account: the Credential Manager on Windows. A service
// keeps its key in its file instead.
type KeyStore interface {
	Load() (string, error) // "", nil when there is none
	Save(key string) error
	Delete() error
}

// Config is how the controller runs the worker program.
type Config struct {
	// Executable is watchmymedia-server.exe. Empty, the controller only
	// watches a program something else runs: the Windows service.
	Executable string
	Args       []string // ["worker"], or a test helper's
	Env        []string // the base environment; nil is the tray's own
	Dir        string   // the program's working folder
	Install    string   // windows-app or windows-service
	// KeyFile is where a service's program keeps its key; Keys is where the
	// app keeps it instead, moving it there from the file the program writes
	// when it's approved.
	KeyFile     string
	Keys        KeyStore
	StopTimeout time.Duration
	// OnChange is called, from any goroutine, after the view changes.
	OnChange func()
	// Restart restarts a program the controller only watches.
	Restart func() error
	// Server is the address of the server setup chose, read as the
	// program starts; the program follows it by its id from then on.
	Server func() string
}

// Phase is where the program itself is.
type Phase string

const (
	PhaseIdle     Phase = "idle"     // not started: setup hasn't chosen a server
	PhaseStarting Phase = "starting" // started, no status yet
	PhaseRunning  Phase = "running"  // answering on its control address
	PhaseFailed   Phase = "failed"   // stopped by itself; starting again soon
)

// View is what the tray shows.
type View struct {
	Phase  Phase
	Status Status
	// Have: Status is from the program now running, not an earlier one.
	Have  bool
	Error string
	// Reached is when it last talked with its server.
	Reached time.Time
}

// Controller runs the worker program, or watches the service's, and keeps
// its status: one goroutine long-polls the control address, holding each
// request until the status changes, and stops when its context ends.
type Controller struct {
	cfg     Config
	mu      sync.Mutex
	view    View
	client  *Client
	started atomic.Bool
	wake    chan struct{}
	restart chan struct{}
}

// New is a controller that hasn't started the program; Start does.
func New(cfg Config) *Controller {
	if cfg.Args == nil {
		cfg.Args = []string{"worker"}
	}
	if cfg.StopTimeout == 0 {
		// It hands its plays back to the server before it stops.
		cfg.StopTimeout = 15 * time.Second
	}
	return &Controller{cfg: cfg, view: View{Phase: PhaseIdle}, wake: make(chan struct{}, 1), restart: make(chan struct{}, 1)}
}

// Dir is the program's working folder.
func (c *Controller) Dir() string { return c.cfg.Dir }

// LogPath is the program's log.
func (c *Controller) LogPath() string { return filepath.Join(c.cfg.Dir, "Logs", "worker.log") }

// Watching: the controller watches a program the service runs.
func (c *Controller) Watching() bool { return c.cfg.Executable == "" }

// View is the latest view.
func (c *Controller) View() View { c.mu.Lock(); defer c.mu.Unlock(); return c.view }

// Start starts the program, if it isn't running.
func (c *Controller) Start() {
	c.started.Store(true)
	poke(c.wake)
}

// Hold stops the program and keeps it stopped until Start.
func (c *Controller) Hold() {
	c.started.Store(false)
	poke(c.restart)
}

// Restart starts the program again, as Try now does when it can't reach
// its server: a new run tries at once.
func (c *Controller) Restart() {
	if c.Watching() {
		if c.cfg.Restart != nil {
			go func() {
				if err := c.cfg.Restart(); err != nil {
					c.setPhase(PhaseFailed, err.Error())
				}
			}()
		}
		return
	}
	poke(c.restart)
}

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// errRestart: the run ended because it was asked to.
var errRestart = errors.New("restart")

// Run runs the program while it is started, starting it again with a
// growing delay when it stops by itself, until ctx ends. It returns once
// the program has stopped.
func (c *Controller) Run(ctx context.Context) {
	if c.Watching() {
		c.setPhase(PhaseStarting, "")
		c.poll(ctx)
		return
	}
	delay := time.Second
	for {
		for !c.started.Load() {
			c.setPhase(PhaseIdle, "")
			select {
			case <-ctx.Done():
				return
			case <-c.wake:
			}
		}
		err := c.once(ctx)
		if ctx.Err() != nil {
			c.setPhase(PhaseIdle, "")
			return
		}
		if errors.Is(err, errRestart) {
			delay = time.Second
			continue
		}
		c.setPhase(PhaseFailed, err.Error())
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
		case <-c.wake:
		case <-c.restart:
		case <-t.C:
		}
		t.Stop()
		delay = min(delay*2, time.Minute)
	}
}

// once runs the program until it stops.
func (c *Controller) once(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(c.LogPath()), 0o700); err != nil {
		return err
	}
	if err := c.adoptKey(); err != nil {
		return fmt.Errorf("keep the key in the Credential Manager: %w", err)
	}
	key := ""
	if c.cfg.Keys != nil {
		var err error
		if key, err = c.cfg.Keys.Load(); err != nil {
			return fmt.Errorf("read the key from the Credential Manager: %w", err)
		}
	}
	// The program writes a new one with a new token as it starts.
	if err := os.Remove(filepath.Join(c.cfg.Dir, ControlFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	log, err := server.OpenLog(c.LogPath(), 20*1024*1024)
	if err != nil {
		return err
	}
	defer log.Close()
	child, err := server.Start(c.cfg.Executable, c.cfg.Args, c.environment(key), c.cfg.Dir, log)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.view.Phase, c.view.Have, c.view.Error = PhaseStarting, false, ""
	c.mu.Unlock()
	c.changed()
	pctx, cancel := context.WithCancel(ctx)
	polled := make(chan struct{})
	go func() { c.poll(pctx); close(polled) }()
	defer func() { cancel(); <-polled }()
	select {
	case <-ctx.Done():
		child.Stop(c.cfg.StopTimeout)
		child.Close()
		return nil
	case <-c.restart:
		child.Stop(c.cfg.StopTimeout)
		child.Close()
		return errRestart
	case err := <-child.Done():
		child.Close()
		if err == nil {
			return errors.New("the worker stopped")
		}
		return fmt.Errorf("the worker stopped: %w", err)
	}
}

// environment is the program's: what it does and where, its key when the
// app keeps it, and to stop when the app does (its standard input closes).
func (c *Controller) environment(key string) []string {
	bin := filepath.Dir(c.cfg.Executable)
	address := ""
	if c.cfg.Server != nil {
		address = c.cfg.Server()
	}
	return server.Env(c.cfg.Env, map[string]string{
		"WATCHMYMEDIA_WORKER_INSTALL":  c.cfg.Install,
		"WATCHMYMEDIA_WORKER_DIR":      c.cfg.Dir,
		"WATCHMYMEDIA_WORKER_KEY":      key,
		"WATCHMYMEDIA_WORKER_KEY_FILE": c.cfg.KeyFile,
		"WATCHMYMEDIA_WORKER_SERVER":   address,
		// The app reads the control address; a server on this PC may
		// have the health check's port.
		"WATCHMYMEDIA_WORKER_HEALTH":     "off",
		"WATCHMYMEDIA_EXIT_ON_STDIN_EOF": "1",
		"WATCHMYMEDIA_FFMPEG_PATH":       filepath.Join(bin, "ffmpeg.exe"),
		"WATCHMYMEDIA_FFPROBE_PATH":      filepath.Join(bin, "ffprobe.exe"),
	})
}

// KeyFileName is the key file the program writes in its working folder
// when an admin approves it and it was given no other.
const KeyFileName = "key"

// adoptKey moves the key the program wrote on approval into the key store
// and deletes the file, so the key lives only in the Credential Manager.
func (c *Controller) adoptKey() error {
	if c.cfg.Keys == nil {
		return nil
	}
	path := filepath.Join(c.cfg.Dir, KeyFileName)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if key := strings.TrimSpace(string(b)); key != "" {
		if err = c.cfg.Keys.Save(key); err != nil {
			return err
		}
	}
	return os.Remove(path)
}

// poll reads the control address and long-polls the status until ctx ends,
// reading control.json again whenever the program stops answering.
func (c *Controller) poll(ctx context.Context) {
	delay := 100 * time.Millisecond
	for ctx.Err() == nil {
		if waitFile(ctx, c.cfg.Dir, ControlFile) != nil {
			return
		}
		ctl, err := ReadControl(c.cfg.Dir)
		var client *Client
		if err == nil {
			client, err = NewClient(ctl)
		}
		if err == nil {
			c.setClient(client)
			var rev Rev
			for {
				s, err := client.Status(ctx, rev)
				if err != nil {
					break
				}
				delay = 100 * time.Millisecond
				c.setStatus(s)
				rev = s.Rev
			}
			c.setClient(nil)
			client.Close()
		}
		if c.Watching() && ctx.Err() == nil {
			// Windows starts the service again; until then it's down.
			c.setPhase(PhaseFailed, "the worker service isn't answering")
		}
		if !sleep(ctx, delay) {
			return
		}
		delay = min(delay*2, 5*time.Second)
	}
}

// sleep waits d, or until ctx ends: false then.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (c *Controller) setClient(cl *Client) { c.mu.Lock(); c.client = cl; c.mu.Unlock() }

func (c *Controller) setPhase(p Phase, err string) {
	c.mu.Lock()
	changed := c.view.Phase != p || c.view.Error != err
	c.view.Phase, c.view.Error = p, err
	if p != PhaseRunning {
		c.view.Have = false
	}
	c.mu.Unlock()
	if changed {
		c.changed()
	}
}

func (c *Controller) setStatus(s Status) {
	c.mu.Lock()
	changed := !c.view.Have || c.view.Phase != PhaseRunning || !reflect.DeepEqual(c.view.Status, s)
	c.view.Phase, c.view.Status, c.view.Have, c.view.Error = PhaseRunning, s, true, ""
	switch s.State {
	case StateTesting, StateJoined, StatePaused, StateNeedsUpdate:
		c.view.Reached = time.Now()
	}
	c.mu.Unlock()
	switch {
	case s.Joined():
		_ = c.adoptKey()
	case s.State == StateRemoved && c.cfg.Keys != nil:
		// The server revoked it; joining again makes another.
		_ = c.cfg.Keys.Delete()
	}
	if changed {
		c.changed()
	}
}

func (c *Controller) changed() {
	if c.cfg.OnChange != nil {
		c.cfg.OnChange()
	}
}

// ErrNotRunning: the program isn't answering yet.
var ErrNotRunning = errors.New("the worker isn't running yet")

func (c *Controller) current() (*Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil, ErrNotRunning
	}
	return c.client, nil
}

// Change changes the settings the server keeps for this PC.
func (c *Controller) Change(ctx context.Context, s Settings) error {
	cl, err := c.current()
	if err != nil {
		return err
	}
	st, err := cl.Change(ctx, s)
	if err == nil && st.State != "" {
		c.setStatus(st)
	}
	return err
}

// AskAgain asks to join again, with a new code.
func (c *Controller) AskAgain(ctx context.Context) error {
	cl, err := c.current()
	if err != nil {
		return err
	}
	return cl.AskAgain(ctx)
}

// Follow points the program at a server.
func (c *Controller) Follow(ctx context.Context, id, address string) error {
	cl, err := c.current()
	if err != nil {
		return err
	}
	return cl.Follow(ctx, id, address)
}

// Retest tests the graphics card again.
func (c *Controller) Retest(ctx context.Context) error {
	cl, err := c.current()
	if err != nil {
		return err
	}
	return cl.Retest(ctx)
}

// Leave has the server forget this PC, and forgets its key.
func (c *Controller) Leave(ctx context.Context) error {
	cl, err := c.current()
	if err != nil {
		return err
	}
	if err = cl.Leave(ctx); err != nil {
		return err
	}
	if c.cfg.Keys != nil {
		return c.cfg.Keys.Delete()
	}
	return nil
}
