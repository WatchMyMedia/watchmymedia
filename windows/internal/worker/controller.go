package worker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"watchmymedia/windows/internal/server"
)

// KeyStore keeps the key the program made for this PC once an admin has
// approved it: the Credential Manager in someone's own account, a file
// sealed with DPAPI for the service. The program writes it to the file
// KeyFileName in its folder; the controller moves it into the store and
// hands it back at each start.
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
	Keys       KeyStore
	// StopTimeout is how long it has to hand its plays back and stop.
	StopTimeout time.Duration
	// OnChange is called, from any goroutine, after the view changes.
	OnChange func()
	// Restart restarts a program the controller only watches.
	Restart func() error
	// Admin asks the service's program, as an administrator, for what its
	// users may not ask: another server, a new request, leaving. It answers
	// with the program's status.
	Admin func(ctx context.Context, do string, choice Choice) (Status, error)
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
	cfg    Config
	mu     sync.Mutex
	view   View
	client *Client
	// ready closes when the program next answers.
	ready chan struct{}
	// chosen is the id of the server chosen here, as far as it is known;
	// else the one in the program's server.json. The key is kept once the
	// program joins that one with it.
	chosen string
	jobs   chan job
	// busy asks again once a server with too many machines waiting may
	// take this one, at busyAt.
	busy    *time.Timer
	busyAt  time.Time
	started atomic.Bool
	wake    chan struct{}
	restart chan struct{}
	// opened is the request whose approval page setup opened here, at
	// openedAt (Approving): a page's grant is redeemed for it alone.
	opened   string
	openedAt time.Time
}

// approveFor is how long after setup opens the approval page a grant for
// it is taken: as long as the server keeps a request waiting.
var approveFor = 10 * time.Minute

// Approving notes that setup opened the approval page for request, the
// status's, as Sign in and approve does: only then does a link the page
// hands back redeem anything.
func (c *Controller) Approving(request string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opened, c.openedAt = request, time.Now()
}

// awaited: g is for the request this PC waits on, whose page setup opened
// here less than approveFor ago.
func (c *Controller) awaited(g Grant) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.view.Status
	return c.view.Have && s.State == StateWaiting && g.Request != "" && g.Request == s.Request &&
		g.Request == c.opened && time.Since(c.openedAt) < approveFor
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
	return &Controller{cfg: cfg, view: View{Phase: PhaseIdle}, ready: make(chan struct{}),
		jobs: make(chan job, 1), wake: make(chan struct{}, 1), restart: make(chan struct{}, 1)}
}

// FollowedID is the id of the server the program in dir follows, from its
// server.json, or "".
func FollowedID(dir string) string { return Followed(dir).ID }

// Followed is the server the program in dir follows, from its
// server.json: none when it follows none.
func Followed(dir string) Server {
	var s Server
	if b, err := os.ReadFile(filepath.Join(dir, FollowedFile)); err == nil && len(b) < 64<<10 && json.Unmarshal(b, &s) == nil {
		return s
	}
	return Server{}
}

// A job runs while the program is stopped.
type job struct {
	fn   func() error
	done chan error
}

// stopped stops the program, runs fn, and starts it again if it was
// started, as leaving does to take its files away.
func (c *Controller) stopped(ctx context.Context, fn func() error) error {
	j := job{fn: fn, done: make(chan error, 1)}
	select {
	case c.jobs <- j:
	case <-ctx.Done():
		return ctx.Err()
	}
	poke(c.restart)
	select {
	case err := <-j.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Controller) runJobs() {
	for {
		select {
		case j := <-c.jobs:
			j.done <- j.fn()
		default:
			return
		}
	}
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
		c.runJobs()
		for !c.started.Load() {
			c.setPhase(PhaseIdle, "")
			select {
			case <-ctx.Done():
				return
			case <-c.wake:
			case j := <-c.jobs:
				j.done <- j.fn()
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
	// The key it was approved with; without one it reads the file it
	// wrote as it asked, or asks.
	key := ""
	if c.cfg.Keys != nil {
		var err error
		if key, err = c.cfg.Keys.Load(); err != nil {
			return fmt.Errorf("read the worker's key: %w", err)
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
	child, err := startProgram(c.cfg.Executable, c.cfg.Args, c.cfg.Env, c.cfg.Dir, c.cfg.Install, key, log)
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

// startProgram starts the program with its environment, and with the key,
// when the app keeps one, as the first line of its standard input: never
// in its environment, which other programs of the same account can read.
func startProgram(exe string, args, base []string, dir, install, key string, log io.Writer) (*server.Child, error) {
	child, err := server.Start(exe, args, Environment(base, exe, dir, install, key != ""), dir, log)
	if err != nil || key == "" {
		return child, err
	}
	if err = child.Send([]byte(key + "\n")); err != nil {
		child.Stop(time.Second)
		child.Close()
		return nil, fmt.Errorf("handing the worker its key: %w", err)
	}
	return child, nil
}

// Environment is the program's, added to base (nil: the tray's own): what
// it does and where, to read its key from its standard input when the app
// keeps one, and to stop when the app does (its standard input closes). No
// key or server of the tray's own environment passes through: it follows
// the server in its folder's server.json, and the app chooses one through
// its control address.
func Environment(base []string, exe, dir, install string, key bool) []string {
	bin := filepath.Dir(exe)
	stdin := ""
	if key {
		stdin = "1"
	}
	return server.Env(base, map[string]string{
		"WATCHMYMEDIA_WORKER_INSTALL":   install,
		"WATCHMYMEDIA_WORKER_DIR":       dir,
		"WATCHMYMEDIA_WORKER_KEY":       "",
		"WATCHMYMEDIA_WORKER_KEY_FD":    "",
		"WATCHMYMEDIA_WORKER_KEY_STDIN": stdin,
		"WATCHMYMEDIA_WORKER_KEY_FILE":  filepath.Join(dir, KeyFileName),
		"WATCHMYMEDIA_WORKER_SERVER":    "",
		// The app reads the control address; a server on this PC may
		// have the health check's port.
		"WATCHMYMEDIA_WORKER_HEALTH":     "off",
		"WATCHMYMEDIA_EXIT_ON_STDIN_EOF": "1",
		"WATCHMYMEDIA_FFMPEG_PATH":       filepath.Join(bin, "ffmpeg.exe"),
		"WATCHMYMEDIA_FFPROBE_PATH":      filepath.Join(bin, "ffprobe.exe"),
	})
}

// leaveArgs run the program once to leave; the tests' stand-in takes more.
var leaveArgs = []string{"worker", "leave"}

// LeaveNow has the server forget this PC and revoke its key, with the
// program run once for it (`watchmymedia worker leave`), as WatchMyMedia is
// uninstalled. The program forgets the key and the server either way, but
// not the machine's id; offline says the server couldn't be told, so it
// still lists this PC (the program printed left_offline, not left).
func LeaveNow(ctx context.Context, exe, dir, install, key string, log io.Writer) (offline bool, err error) {
	out := &leaveOutput{log: log}
	child, err := startProgram(exe, leaveArgs, nil, dir, install, key, out)
	if err != nil {
		return false, err
	}
	defer child.Close()
	select {
	case err = <-child.Done():
		return out.said(ErrLeftOffline), err
	case <-ctx.Done():
		child.Stop(time.Second)
		return false, ctx.Err()
	}
}

// leaveOutput passes the program's output to its log, keeping the start of
// it to read its answer: a line of its own on standard output. Standard
// error, the same writer, gets a sentence.
type leaveOutput struct {
	log  io.Writer
	kept []byte
}

func (o *leaveOutput) Write(p []byte) (int, error) {
	if room := 64<<10 - len(o.kept); room > 0 {
		o.kept = append(o.kept, p[:min(len(p), room)]...)
	}
	if o.log == nil {
		return len(p), nil
	}
	return o.log.Write(p)
}

func (o *leaveOutput) said(answer string) bool {
	for line := range strings.Lines(string(o.kept)) {
		if strings.TrimSpace(line) == answer {
			return true
		}
	}
	return false
}

// KeyFileName is the key file the program writes in its working folder as
// it asks to join, when it was given no key. The app names it
// (WATCHMYMEDIA_WORKER_KEY_FILE) rather than take the program's own name,
// key: in the service's folder that is the folder its sealed key is kept
// in, Key, which Windows doesn't tell apart, so the program read the
// folder as its key and stopped, and kept stopping until it had a key.
const KeyFileName = "joining-key"

// FollowedFile is where the program keeps the server it follows, in its
// working folder: {id, name, address}.
const FollowedFile = "server.json"

// MachineIDFile is the machine's id, which the program keeps beside it. It
// outlives Leave and other servers; only joining as a new machine makes
// another, so the app never removes it, and carries it in switches.
const MachineIDFile = "machine-id"

// MachineID is the machine's id in dir, as the program wrote it, or ""
// when there is none the program would take.
func MachineID(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, MachineIDFile))
	if id := strings.TrimSpace(string(b)); err == nil && len(b) <= 1024 && ValidMachineID(id) {
		return id
	}
	return ""
}

// ValidMachineID reports whether id is a machine's id as the worker
// program reads one: 32 bytes, each character printable and none a space.
// The program makes them 32 hexadecimal digits.
func ValidMachineID(id string) bool {
	return len(id) == 32 && utf8.ValidString(id) && !strings.ContainsFunc(id, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) })
}

// adoptKey moves the key the program wrote into the key store once an admin
// has approved it, and deletes the file, so the key lives only there.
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

// poll reads the control address and long-polls the status until ctx ends.
// When the program stops answering it waits for the control file to be
// written again, as a program that starts writes it, and tries what's
// there after a wait that grows to a minute while nothing answers.
func (c *Controller) poll(ctx context.Context) {
	delay := 100 * time.Millisecond
	var tried time.Time // when the control file it last tried was written
	for ctx.Err() == nil {
		if waitFile(ctx, c.cfg.Dir, ControlFile, tried, delay) != nil {
			return
		}
		tried = written(filepath.Join(c.cfg.Dir, ControlFile))
		// The program it runs is this account's, which may read the token
		// for everything; one it only watches gives it the status's.
		read := ReadAdminControl
		if c.Watching() {
			read = ReadControl
		}
		ctl, err := read(c.cfg.Dir)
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
		delay = min(delay*2, retryWait)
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

func (c *Controller) setClient(cl *Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.client = cl
	if cl != nil {
		close(c.ready)
	} else {
		c.ready = make(chan struct{})
	}
}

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
	s = s.bare()
	c.mu.Lock()
	chosen := c.chosen
	c.mu.Unlock()
	if chosen == "" {
		chosen = FollowedID(c.cfg.Dir)
	}
	// The key is where the status says before anyone sees the status.
	switch {
	case s.Proves(chosen):
		_ = c.adoptKey()
	case s.State == StateRemoved && s.Error == "":
		// An admin removed it, revoking its key; joining again makes
		// another. Another reason to be removed is no revoking.
		_ = c.forgetKey()
	}
	c.mu.Lock()
	changed := !c.view.Have || c.view.Phase != PhaseRunning || !reflect.DeepEqual(c.view.Status, s)
	c.view.Phase, c.view.Status, c.view.Have, c.view.Error = PhaseRunning, s, true, ""
	switch s.State {
	case StateTesting, StateJoined, StatePaused, StateNeedsUpdate:
		c.view.Reached = time.Now()
	}
	c.mu.Unlock()
	// The program it runs asks again by itself once the server may take
	// it; a tray that only watches leaves that to the service.
	if s.Error == ErrBusy && !c.Watching() {
		c.askWhenFree(s.RetryAt)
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

// ErrNotRunning: the program didn't answer in time.
var ErrNotRunning = errors.New("the worker isn't running yet")

// current is the program's client, waiting for it to answer until ctx
// ends: it may be starting.
func (c *Controller) current(ctx context.Context) (*Client, error) {
	for {
		c.mu.Lock()
		cl, ready := c.client, c.ready
		c.mu.Unlock()
		if cl != nil {
			return cl, nil
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ErrNotRunning
		}
	}
}

// Change changes the settings the server keeps for this PC.
func (c *Controller) Change(ctx context.Context, s Settings) error {
	cl, err := c.current(ctx)
	if err != nil {
		return err
	}
	st, err := cl.Change(ctx, s)
	c.answered(st, err)
	return err
}

func (c *Controller) answered(st Status, err error) {
	if err == nil && st.State != "" {
		c.setStatus(st)
	}
}

// do asks the program for one of the changes Do names: the service's
// program, through Admin, for all but a new test.
func (c *Controller) do(ctx context.Context, do string, choice Choice) (Status, error) {
	if c.Watching() && do != DoRetest {
		if c.cfg.Admin == nil {
			return Status{}, errors.New("only an administrator may change the worker service")
		}
		st, err := c.cfg.Admin(ctx, do, choice)
		c.answered(st, err)
		return st, err
	}
	cl, err := c.current(ctx)
	if err != nil {
		return Status{}, err
	}
	st, err := cl.Do(ctx, do, choice)
	c.answered(st, err)
	return st, err
}

// Redeem finishes an approval an admin made on the page this PC opened:
// the program signs the page's grant with its request's key and sends it to
// the server, and setup moves on from the status, as for a typed code. It
// waits for the program, as the browser may come back while it starts. The
// service's program takes it from whoever may ask to join: the account's
// own token if it allows, else an administrator (Admin). Any page can hand
// the app a link, so a grant is taken only while this PC waits, for the
// request it waits on, and within approveFor of setup opening that
// request's page (awaited); anything else is ignored, sent nowhere and
// above all brings no administrator's step. A grant the server refuses
// leaves the PC waiting with its code. Neither is an error.
func (c *Controller) Redeem(ctx context.Context, g Grant) error {
	if !c.awaited(g) {
		return nil
	}
	choice := Choice{Grant: &g}
	var st Status
	var err error
	var h *HTTPError
	// The server didn't answer the program: the grant lasts two minutes,
	// so the program is asked again until ctx ends. An administrator's
	// step is never asked twice, as Windows would ask twice too.
	var unreachable error
	for {
		var cl *Client
		if cl, err = c.current(ctx); err == nil {
			st, err = cl.Do(ctx, DoRedeem, choice)
		}
		if !errors.As(err, &h) || h.Code != ErrUnreachable {
			break
		}
		unreachable = err
		select {
		case <-ctx.Done():
			return err
		case <-time.After(redeemAgain):
		}
	}
	if unreachable != nil && ctx.Err() != nil {
		// The time ran out while asking again: why it never went through.
		return unreachable
	}
	if c.Watching() && errors.As(err, &h) && h.Status == http.StatusForbidden && h.Code != ErrGrantRefused {
		if !c.awaited(g) {
			return nil // it stopped waiting while the program was asked
		}
		if c.cfg.Admin == nil {
			return errors.New("only an administrator may change the worker service")
		}
		st, err = c.cfg.Admin(ctx, DoRedeem, choice)
	}
	if errors.As(err, &h) && (h.Code == ErrNotMine || h.Code == ErrGrantRefused) {
		return nil
	}
	c.answered(st, err)
	return err
}

// AskAgain asks to join again, with a new code. Asked when the server no
// longer knows this PC, it asks afresh: the key the app kept goes.
func (c *Controller) AskAgain(ctx context.Context) error {
	changed := c.View().Status.Error == ErrServerChanged
	if _, err := c.do(ctx, DoAskAgain, Choice{}); err != nil {
		return err
	}
	if changed {
		return c.forgetKey()
	}
	return nil
}

// busyWait is how long a busy server's refusal waits when it says nothing.
const busyWait = 2 * time.Minute

// askWhenFree asks again at the time a busy server gave, once.
func (c *Controller) askWhenFree(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy != nil && (at.IsZero() || c.busyAt.Equal(at)) {
		return
	}
	if c.busy != nil {
		c.busy.Stop()
	}
	if at.IsZero() {
		at = time.Now().Add(busyWait)
	}
	var t *time.Timer
	t = time.AfterFunc(time.Until(at), func() {
		c.mu.Lock()
		if c.busy == t {
			c.busy = nil
		}
		c.mu.Unlock()
		if c.View().Status.Error != ErrBusy {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = c.AskAgain(ctx)
	})
	c.busy, c.busyAt = t, at
}

// JoinAsNew asks again as a new machine, with a new key and machine id,
// when another machine has this PC's approval: the key the app kept goes.
func (c *Controller) JoinAsNew(ctx context.Context) error {
	if _, err := c.do(ctx, DoJoinNew, Choice{}); err != nil {
		return err
	}
	return c.forgetKey()
}

// Retest tests what it converts with again.
func (c *Controller) Retest(ctx context.Context) error {
	_, err := c.do(ctx, DoRetest, Choice{})
	return err
}

// Follow points the program at a server, unless it follows that one
// already. The key stays: it is this PC's own, which another server
// approves too.
func (c *Controller) Follow(ctx context.Context, choice Choice) error {
	if v := c.View(); v.Have && Follows(v.Status.Server, choice) {
		return nil
	}
	c.mu.Lock()
	c.chosen = choice.ID
	c.mu.Unlock()
	_, err := c.do(ctx, DoServer, choice)
	return err
}

// Follows: the program follows the server chosen, where it was chosen.
// Servers are the same by their ids: one typed in by its address may be
// another at it. Two machines may announce one id, and the program then
// follows neither until told which, so a choice at another address is
// told; the program keeps its key for the same id.
func Follows(s Server, choice Choice) bool {
	return choice.ID != "" && s.ID == choice.ID &&
		(choice.Address == "" || strings.EqualFold(strings.TrimRight(choice.Address, "/"), strings.TrimRight(s.Address, "/")))
}

// leaveWait is how long Leave waits for the program to answer before it
// leaves without telling the server.
const leaveWait = 10 * time.Second

// Leave has the server forget this PC, and forgets its key. Offline: the
// server couldn't be told, and still lists the PC: the program said so,
// couldn't leave yet, or didn't answer. The app's program then stops, loses
// its key and server, and starts again, looking for the next server.
func (c *Controller) Leave(ctx context.Context) (offline bool, err error) {
	ask, cancel := context.WithTimeout(ctx, leaveWait)
	st, err := c.do(ask, DoLeave, Choice{})
	cancel()
	var h *HTTPError
	answered := errors.As(err, &h)
	switch {
	case err == nil:
		offline = st.Error == ErrLeftOffline
	case c.Watching() || answered && h.Status != 404:
		return false, err
	default:
		// Its key goes before it starts again, or it would start with it.
		return true, c.stopped(ctx, c.left)
	}
	return offline, c.left()
}

// left forgets the server and the key after leaving it.
func (c *Controller) left() error {
	c.mu.Lock()
	c.chosen = ""
	c.mu.Unlock()
	return Forget(c.cfg.Dir, c.cfg.Keys)
}

// Forget is what leaving a server leaves behind: the server the program
// followed, its key file, and the key in keys (nil for none), but not the
// machine's id, which the next server sees. Every way of leaving ends
// here: the app's, the service's, and uninstalling.
func Forget(dir string, keys KeyStore) error {
	var err error
	for _, name := range []string{FollowedFile, KeyFileName} {
		if e := os.Remove(filepath.Join(dir, name)); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = cmp.Or(err, e)
		}
	}
	if keys != nil {
		if e := keys.Delete(); e != nil {
			err = cmp.Or(err, e)
		}
	}
	return err
}

func (c *Controller) forgetKey() error {
	if c.cfg.Keys == nil {
		return nil
	}
	return c.cfg.Keys.Delete()
}
