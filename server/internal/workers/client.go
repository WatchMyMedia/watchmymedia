package workers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/workers/floor"
)

// ClientConfig is how a worker runs.
type ClientConfig struct {
	// Server is the server's address, such as http://192.168.1.10:27587,
	// and ServerID its ID when given with it; "" looks for it on the local
	// network (Watch).
	Server, ServerID string
	// ServerKey is the server's public key, when its line gives one: it is
	// pinned before the worker first asks, so no other machine at the
	// server's address is taken for it.
	ServerKey string
	// Key is the key the worker joins with: a shared key, or its own
	// (OwnKeyPrefix); "" makes its own key, kept in KeyFile, readable only
	// by its user, and asks to join with it.
	Key     string
	KeyFile string
	Name    string
	Version string
	// Install is how the worker was installed (Installs), and System what
	// it runs on, which the admin sees when it asks to join.
	Install string
	System  System
	// Watch follows the servers announced on the local network until its
	// context ends, calling found with all of them whenever one comes or
	// goes (discovery.Watch).
	Watch func(ctx context.Context, found func([]ServerRef)) error
	// Dir is the worker's folder: each run converts in a folder of its own
	// there, deleted once the run ends.
	Dir    string
	FFmpeg string
	// Caps are what the worker converts with (playback.DetectMachine), or
	// Detect finds them as Run starts, while the worker finds its server
	// and asks to join; Max is how many plays it converts at once (0: what
	// its speed gives).
	Caps   playback.Capabilities
	Detect func(context.Context) playback.Capabilities
	Max    int
	// GPUName names the graphics card caps convert on (GPUName), "" for the
	// processor; nil names it by its kind.
	GPUName func(context.Context, playback.Capabilities) string
	// Blocks are how runs read their library files through the server (a
	// few MB at a time when zero).
	Blocks Blocks
	// Paths map the server's folders to where the worker has them; a file
	// under none is looked for at the server's own path. ThroughServer
	// reads every file through the server, even one the worker has.
	Paths         []config.PathMap
	ThroughServer bool
	// Retest tests what the worker converts with again, when the server
	// asks; nil sends Caps again.
	Retest func(context.Context) playback.Capabilities
	// WantUpdate is told the version the worker should update to whenever
	// it changes, "" for none, as updateFile says it: a Mac's launch
	// daemon hands it to the root process that installs it. It is called
	// with the status's lock held, so it must not call back into the
	// worker.
	WantUpdate func(version string)
	// KeepAwake holds off the machine's sleep while it is idle on power,
	// when the program does that itself (a Mac's launch daemon, before
	// anyone logs in); nil when its app or service host does. The setting
	// is kept in the worker's folder whichever it is, and this is called at
	// start and when it changes.
	KeepAwake func(bool)
	// Converting is told when the worker starts converting, having had no
	// run, and when its last run ends: a Mac worker that runs before
	// anyone logs in holds off sleep meanwhile. It is called with the
	// worker's lock held, so it returns at once.
	Converting func(bool)
	Log        *slog.Logger
}

// Client is a worker: it joins the server, and runs the runs it is ordered
// to until Run's context ends.
type Client struct {
	cfg    ClientConfig
	http   *http.Client
	log    *slog.Logger
	joined atomic.Bool
	// caps are what it converts with (ClientConfig.Caps until it tests
	// again), and token its connection's while it is joined.
	caps  atomic.Pointer[playback.Capabilities]
	gpu   atomic.Pointer[string]
	token atomic.Pointer[string]
	// provenFolders are the server's folders the worker proved it has
	// since it joined with provenFor, the token (readDirect).
	provenMu      sync.Mutex
	provenFor     string
	provenFolders map[string]bool
	// draining is set by Drain, and stopServing ends Run once the runs are
	// over.
	draining    atomic.Bool
	drainOnce   sync.Once
	stopServing atomic.Pointer[context.CancelFunc]

	mu   sync.Mutex
	jobs map[string]context.CancelFunc
	runs sync.WaitGroup

	// restart ends what Run is doing for it to start again: asking again,
	// or following another server. detectDone is closed once Detect is done.
	restart    atomic.Pointer[context.CancelFunc]
	runCtx     atomic.Pointer[context.Context]
	detectDone chan struct{}

	// Under stMu: the status the control address serves, with stChanged
	// closed and made again at each change; the server the worker follows
	// (fixed when given outright, so never chosen from those announced),
	// its pinned public key and whether it approved this machine; the key
	// (its text, and the machine's own key or a shared one); the settings
	// the server keeps for the worker (known) and the machine's own changes
	// not yet sent (pending); and how the server sees the worker (its state
	// there). left is set once the worker left its server, until it is
	// told to follow one. unproven is a key the worker was given with no
	// server, tried on the one its app names. machine is the machine's ID (identity.go);
	// retryAt when a refusal lets it ask again, and duplicateFrom where the
	// server sees another copy of its key; keepAwake its setting.
	stMu      sync.Mutex
	st        ControlStatus
	stChanged chan struct{}
	server    ServerRef
	fixed     bool
	pin       ed25519.PublicKey
	// candidate is the key of the server a worker told to ask again after
	// its server changed (askingAnew) is asking: pinned in place of pin
	// once it approves the machine, and until then pin stays.
	candidate  ed25519.PublicKey
	askingAnew bool
	// trying is the server as kept before follow took its pinned server
	// at a new address, on the word of whatever answered there: the new
	// address is kept once a hello there proves it is that server
	// (settleAddressLocked), and trying is taken back otherwise.
	trying *ServerRef
	// proven is the server's version as a verified hello last signed it,
	// which decides the version the worker updates to (updateToLocked);
	// offered the version the server said in refusing to let the machine
	// ask, which decides it in setup, for a server chosen on the control
	// address (chosen). wrote is the version updateFile names, and
	// autoUpdate whether it is written at all.
	proven     string
	offered    string
	chosen     bool
	wrote      string
	autoUpdate bool
	// updating is how installing version goes, as what installs it last
	// said (SetUpdateState).
	updating struct {
		version string
		state   UpdateState
		err     string
		detail  string
		retryAt *time.Time
	}
	// held has the status show updating whatever version the worker
	// updates to (Hold).
	held     bool
	approved bool
	keyText  string
	own      ed25519.PrivateKey
	shared   string
	known    Settings
	knownSet bool
	// pending are the machine's own changes the server hasn't answered
	// yet; sending is held, and taken before stMu, from noting one to the
	// server's answer, so that each is sent once and none is cleared by
	// another's answer.
	pending       SettingsChange
	sending       sync.Mutex
	retesting     bool
	serverState   State
	allowSoftware bool
	left          bool
	machine       string
	unproven      bool
	retryAt       time.Time
	duplicateFrom string
	keepAwake     bool
	// asking is the request it waits for an answer to now, nil for none.
	asking *askReply

	// onSource, in tests, sees each run's source once the run is over.
	onSource func(*source)
}

// sendEvery is how often a run's new files are looked for and sent.
const sendEvery = 50 * time.Millisecond

// NewClient makes a worker.
func NewClient(cfg ClientConfig) *Client {
	// A release build is stamped with its tag (v3.3.0): the worker says,
	// compares and writes versions bare.
	cfg.Version = floor.Bare(cfg.Version)
	if cfg.Blocks == (Blocks{}) {
		cfg.Blocks = defaultBlocks
	}
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	// The server is on the local network: no proxy. Each run reads its
	// file a few blocks at a time and sends its files one at a time, so a
	// few connections a run are kept. No timeout of the client's own: a
	// request for orders is held, and a file is sent as fast as the
	// network goes; each request has a context.
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.MaxIdleConnsPerHost = 16
	c := &Client{cfg: cfg, http: &http.Client{Transport: t}, log: log, jobs: map[string]context.CancelFunc{},
		detectDone: make(chan struct{}), stChanged: make(chan struct{}), machine: readMachineID(cfg.Dir)}
	c.takeKeyLocked(cfg.Key)
	c.caps.Store(&cfg.Caps)
	c.st.State = Finding
	saved := loadServer(cfg.Dir)
	c.server = saved.ServerRef
	if cfg.Server != "" {
		c.server, c.fixed = ServerRef{ID: cfg.ServerID, Address: strings.TrimRight(cfg.Server, "/")}, true
	}
	// The key pinned for the server, and whether it approved this machine,
	// hold for the server they were kept for.
	if saved.Address != "" && ((c.server.ID != "" && saved.ID == c.server.ID) || saved.Address == c.server.Address) {
		c.pin, _ = decodeKey(saved.PublicKey)
		c.approved = saved.Approved
		c.server.ID, c.server.Name = cmp.Or(c.server.ID, saved.ID), cmp.Or(c.server.Name, saved.Name)
	}
	// A key the server's line gives is the server's: pinned now, before
	// the first ask, and in place of one kept for another key, whose
	// approval was that server's.
	if given, err := decodeKey(cfg.ServerKey); err == nil && cfg.Server != "" && !given.Equal(c.pin) {
		c.pin, c.approved = given, false
	}
	if cfg.Detect == nil {
		close(c.detectDone)
	}
	c.keepAwake = loadKeepAwake(cfg.Dir)
	if cfg.KeepAwake != nil {
		cfg.KeepAwake(c.keepAwake)
	}
	c.wrote, c.autoUpdate = loadUpdate(cfg.Dir), loadAutoUpdate(cfg.Dir)
	// With updating automatically off, a file left from before goes.
	c.syncUpdateLocked()
	return c
}

// machineNow is the machine's ID.
func (c *Client) machineNow() string {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.machine
}

// Joined reports whether the worker is joined to its server now.
func (c *Client) Joined() bool { return c.joined.Load() }

// joinAndServe joins the server with the key and runs what it orders
// until ctx ends, joining again whenever the server forgets the worker. It
// returns when ctx ends, when the server refuses the key, or when an
// admin removed the machine (ErrRemoved).
func (c *Client) joinAndServe(ctx context.Context) error {
	defer c.stopAll()
	wait, failures := time.Second, 0
	for {
		if c.draining.Load() || ctx.Err() != nil {
			return ctx.Err()
		}
		token, err := c.join(ctx)
		var refused *setupRefusal
		var later *waitRefusal
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrRefused), errors.Is(err, ErrRemoved), errors.Is(err, ErrServerChanged):
			return err
		case errors.As(err, &refused):
			if !sleep(ctx, c.refused(ctx, refused.why)) {
				return ctx.Err()
			}
			continue
		case errors.As(err, &later):
			c.log.Info("worker joins again in a moment", "why", later.why, "in", later.after)
			if !sleep(ctx, later.after) {
				return ctx.Err()
			}
			continue
		case errors.Is(err, errDuplicate):
			c.log.Warn("worker refused: another copy of this machine is joined to the server; trying again", "err", err)
			c.set(ctx, func(st *ControlStatus) { st.State, st.Error = Unreachable, ErrDuplicate })
			if !sleep(ctx, 30*time.Second) {
				return ctx.Err()
			}
			continue
		case err != nil:
			c.unreachable(ctx)
			c.log.Warn("worker can't reach the server; trying again", "server", c.serverRef().Address, "err", err, "in", wait)
			if failures++; failures%3 == 0 {
				// The router may have given the server another address.
				c.refind(ctx)
			}
			if !sleep(ctx, wait) {
				continue
			}
			wait = min(2*wait, 30*time.Second)
			continue
		}
		wait, failures = time.Second, 0
		c.token.Store(&token)
		c.joined.Store(true)
		c.joinedNow(ctx)
		caps := c.caps.Load()
		c.log.Info("worker joined", "server", c.serverRef().Address, "name", c.Name(), "encoder", caps.Encoder, "hwaccel", caps.HWAccel)
		if c.draining.Load() {
			c.say(ctx, "drain", nil)
		}
		if err := c.sendNoted(ctx); err != nil {
			c.log.Warn("the server didn't take the worker's settings", "err", err)
		}
		err = c.serve(ctx, token)
		if ctx.Err() != nil && !c.draining.Load() {
			// Stopped at once, or off to ask again or another server: the
			// server moves the plays on it now, rather than once it misses
			// the worker.
			c.say(context.Background(), "leave", nil)
		}
		c.joined.Store(false)
		// The server no longer knows this connection's runs.
		c.stopAll()
		if ctx.Err() != nil || c.draining.Load() {
			return ctx.Err()
		}
		c.unreachable(ctx)
		c.log.Warn("worker lost the server; joining again", "err", err)
		if !sleep(ctx, time.Second) {
			return ctx.Err()
		}
	}
}

// sleep waits for d or ctx, reporting false when ctx ended.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Drain stops the worker once its runs are over: it tells the server,
// which places no more on it and moves the plays on it elsewhere for their
// next runs, finishes each run (a run ends at its next pause anyway), says
// it is leaving, and Run returns nil. Cancelling Run's context still stops
// it at once.
func (c *Client) Drain() {
	c.drainOnce.Do(func() {
		c.draining.Store(true)
		go func() {
			ctx := context.Background()
			c.say(ctx, "drain", nil)
			c.log.Info("worker stopping once its runs are over", "runs", c.active())
			for c.active() > 0 {
				time.Sleep(100 * time.Millisecond)
			}
			c.say(ctx, "leave", nil)
			c.log.Info("worker's runs are over: stopping")
			if stop := c.stopServing.Load(); stop != nil {
				(*stop)()
			}
		}()
	})
}

// active is how many runs the worker has.
func (c *Client) active() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.jobs)
}

// say posts body to one of the connection's routes (drain, leave,
// capabilities), while the worker is joined.
func (c *Client) say(ctx context.Context, route string, body []byte) {
	token := c.token.Load()
	if token == nil || !c.joined.Load() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.serverRef().Address+Prefix+"/"+route, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+*token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		c.log.Warn("worker could not tell the server", "route", route, "err", err)
		return
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		c.log.Warn("worker could not tell the server", "route", route, "err", replyError(res))
	}
}

// retest tests what the worker converts with again, and tells the server.
func (c *Client) retest(ctx context.Context) {
	caps := *c.caps.Load()
	if c.cfg.Retest != nil {
		c.log.Info("worker testing what it converts with again")
		c.testing(true)
		caps = c.cfg.Retest(ctx)
		c.testing(false)
	}
	if ctx.Err() != nil {
		return
	}
	b, err := playback.MarshalCapabilities(caps)
	if err != nil {
		c.log.Warn("worker's tests can't be sent", "err", err)
		return
	}
	c.found(ctx, caps)
	c.say(ctx, "capabilities", b)
}

func (c *Client) join(ctx context.Context) (string, error) {
	caps, err := playback.MarshalCapabilities(*c.caps.Load())
	if err != nil {
		return "", err
	}
	sys := c.system()
	jr := joinRequest{MachineID: c.machineNow(), Name: c.Name(), Version: c.cfg.Version, Capabilities: caps, Max: c.cfg.Max, Install: c.cfg.Install, System: &sys}
	var reply joinReply
	status, err := c.proved(ctx, Prefix+"/join", jr, &reply)
	switch {
	case errors.Is(err, errUnknown):
		return "", ErrServerChanged
	case err != nil:
		return "", err
	case status != http.StatusOK:
		return "", fmt.Errorf("the server's answer to joining: %d", status)
	case reply.Token == "":
		return "", errors.New("the server's answer to joining has no token")
	}
	c.stMu.Lock()
	c.noteVersionLocked(reply.Version)
	c.noteServerLocked(reply.Server, reply.State, reply.AllowSoftware)
	if c.own != nil && (!c.approved || c.unproven) {
		c.approved, c.unproven = true, false
		c.saveServerLocked()
	}
	c.stMu.Unlock()
	if reply.Settings != nil {
		c.adopt(*reply.Settings)
	}
	return reply.Token, nil
}

// noteServerLocked keeps how the server sees the worker, as a join or
// orders reply says: its name and ID, the worker's state there, and
// whether it may convert on its processor. Under stMu.
func (c *Client) noteServerLocked(server serverInfo, state State, allowSoftware bool) {
	changed := state != c.serverState || allowSoftware != c.allowSoftware || (server.Name != "" && server.Name != c.server.Name)
	c.serverState, c.allowSoftware = state, allowSoftware
	if server.Name != "" && server.Name != c.server.Name {
		c.server.Name = server.Name
		c.saveServerLocked()
	}
	if changed {
		c.bumpLocked()
	}
}

// serve asks for orders and carries them out until the server forgets the
// connection, it can't be reached three times running, or ctx ends.
func (c *Client) serve(ctx context.Context, token string) error {
	failures := 0
	for ctx.Err() == nil {
		o, err := c.poll(ctx, token)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errForgotten), errors.Is(err, ErrRefused):
			return err
		case err != nil:
			if failures++; failures == 3 {
				return err
			}
			sleep(ctx, time.Second)
			continue
		}
		failures = 0
		if o.Settings != nil {
			c.adopt(*o.Settings)
		}
		if o.Server != nil {
			c.stMu.Lock()
			c.noteVersionLocked(o.Server.Version)
			c.noteServerLocked(*o.Server, o.State, o.AllowSoftware)
			c.stMu.Unlock()
		}
		for _, st := range o.Start {
			c.start(ctx, st)
		}
		for _, id := range o.Stop {
			c.stop(id)
		}
		if o.Test {
			go c.retest(ctx)
		}
	}
	return ctx.Err()
}

func (c *Client) poll(ctx context.Context, token string) (orders, error) {
	ctx, cancel := context.WithTimeout(ctx, pollWait+15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.serverRef().Address+Prefix+"/orders", nil)
	if err != nil {
		return orders{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.http.Do(req)
	if err != nil {
		return orders{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return orders{}, replyError(res)
	}
	var o orders
	if err := json.NewDecoder(io.LimitReader(res.Body, maxJoin)).Decode(&o); err != nil {
		return orders{}, err
	}
	return o, nil
}

// start starts a run the server ordered.
func (c *Client) start(ctx context.Context, o startOrder) {
	if !validJob(o.Job) {
		c.log.Warn("worker ignored a run with an odd ID", "job", o.Job)
		return
	}
	serving := ctx
	ctx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	if _, ok := c.jobs[o.Job]; ok {
		c.mu.Unlock()
		cancel()
		return
	}
	c.jobs[o.Job] = cancel
	if len(c.jobs) == 1 && c.cfg.Converting != nil {
		c.cfg.Converting(true)
	}
	c.runs.Add(1)
	c.mu.Unlock()
	c.touch()
	go func() {
		defer c.runs.Done()
		defer func() {
			c.mu.Lock()
			delete(c.jobs, o.Job)
			if len(c.jobs) == 0 && c.cfg.Converting != nil {
				c.cfg.Converting(false)
			}
			c.mu.Unlock()
			c.touch()
			cancel()
		}()
		tail, err := c.convert(ctx, o)
		if serving.Err() != nil {
			// The worker is stopping, and has told the server it left: the
			// run didn't end, it was cut off with the worker.
			return
		}
		rep := doneReport{Tail: tail}
		if err != nil {
			rep.Error = err.Error()
			if ctx.Err() == nil {
				c.log.Warn("worker's run failed", "job", o.Job, "err", err)
			}
		}
		// The server waits for this, a stopped run's too.
		dctx, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer done()
		body, _ := json.Marshal(rep)
		if err := c.send(dctx, o, http.MethodPost, "done", bytes.NewReader(body), int64(len(body))); err != nil && !errors.Is(err, errForgotten) {
			c.log.Warn("worker can't say a run ended", "job", o.Job, "err", err)
		}
	}()
}

// validJob reports whether id is a run's ID as the server makes them,
// which names the run's folder and its routes.
func validJob(id string) bool {
	return len(id) == jobIDLength && strings.Trim(id, "0123456789abcdef") == ""
}

// stop stops a run.
func (c *Client) stop(id string) {
	c.mu.Lock()
	cancel := c.jobs[id]
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// stopAll stops every run and waits for them to end.
func (c *Client) stopAll() {
	c.mu.Lock()
	for _, cancel := range c.jobs {
		cancel()
	}
	c.mu.Unlock()
	c.runs.Wait()
}

// convert runs the run's ffmpeg in a folder of its own, sending what it
// makes as it goes, and returns the end of its stderr and how it ended.
func (c *Client) convert(ctx context.Context, o startOrder) (string, error) {
	job, err := playback.UnmarshalJob(o.Run)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(c.cfg.Dir, "jobs", o.Job)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx, cancel := context.WithCancel(ctx)
	progress := newProgress(func(b []byte) {
		_ = c.send(ctx, o, http.MethodPost, "progress", bytes.NewReader(b), int64(len(b)))
	})
	defer progress.close()
	// What ffmpeg writes to stderr (errors only) goes to the server as it
	// grows, at most every tailEvery, for the play's log while it runs.
	tails := newLatest(func(b []byte) {
		_ = c.send(ctx, o, http.MethodPost, "log", bytes.NewReader(b), int64(len(b)))
	})
	defer tails.close()
	var sentTail string
	var sentAt time.Time
	defer cancel() // first, so that a report on its way stops
	sourceExt, sidecarExt := job.Inputs()
	files := playback.Files{Source: c.readDirect(ctx, o), Out: dir}
	if files.Source == "" {
		src, err := openSource(ctx, c.http, c.jobURL(o, "source"), o.Token, sourceExt, c.cfg.Blocks)
		if err != nil {
			return "", err
		}
		defer func() {
			src.Close()
			if c.onSource != nil {
				c.onSource(src)
			}
		}()
		files.Source = src.URL
	}
	// ffmpeg reads the picture subtitles and text subtitles in the file
	// from the same place.
	files.PictureSubtitles, files.TextSubtitles = files.Source, files.Source
	if sidecarExt != "" {
		files.Sidecar = filepath.Join(dir, "sidecar"+sidecarExt)
		if err := c.download(ctx, o, "sidecar", files.Sidecar, maxSidecar); err != nil {
			return "", err
		}
	}
	// A text track burned in from the file is drawn from a copy of the
	// track alone, which the server extracts, rather than by ffmpeg's
	// subtitles filter reading the whole file a second time. Without one
	// it reads the file.
	if _, _, ok := job.EmbeddedText(); ok && c.caps.Load().LibASS {
		track := filepath.Join(dir, "subtitles.mks")
		if err := c.download(ctx, o, "subtitles", track, maxTrack); err == nil {
			files.TextSubtitles, files.TextSubtitlesAlone = track, true
		} else if ctx.Err() == nil {
			c.note(ctx, o, slog.LevelInfo, "worker reads a burned-in track from the file", err)
		}
	}
	cmd := ffexec.Command(ctx, c.cfg.FFmpeg, job.Args(*c.caps.Load(), files)...)
	cmd.Dir = dir
	cmd.LowPriority, cmd.Awaited = job.LowPriority, job.Awaited
	cmd.Stdout = progress
	if err := cmd.Start(); err != nil {
		return "", err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	sender := playback.RunSender{Dir: dir, Name: job.Name(), Put: func(name string, body io.Reader, size int64) error {
		return c.send(ctx, o, http.MethodPut, "files/"+name, body, size)
	}}
	tick := time.NewTicker(sendEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-exited:
			switch {
			case ctx.Err() != nil:
				return cmd.Tail(), ctx.Err()
			case err != nil:
				return cmd.Tail(), err
			}
			return cmd.Tail(), sender.Finish()
		case <-tick.C:
			if tail := cmd.Tail(); tail != sentTail && time.Since(sentAt) >= tailEvery {
				sentTail, sentAt = tail, time.Now()
				body, _ := json.Marshal(logReport{Tail: tail})
				tails.put(body)
			}
			if err := sender.Send(); err != nil {
				cancel()
				if werr := <-exited; werr != nil {
					c.log.Debug("worker's ffmpeg stopped", "job", o.Job, "err", werr)
				}
				return cmd.Tail(), err
			}
		}
	}
}

// note logs a line of a run's log here and on the server, which keeps it
// with the play's lines.
func (c *Client) note(ctx context.Context, o startOrder, level slog.Level, msg string, err error) {
	rep := logReport{Level: level, Msg: msg}
	attrs := []any{"job", o.Job}
	if err != nil {
		rep.Err = err.Error()
		attrs = append(attrs, "err", err)
	}
	c.log.Log(ctx, level, msg, attrs...)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body, _ := json.Marshal(rep)
	_ = c.send(ctx, o, http.MethodPost, "log", bytes.NewReader(body), int64(len(body)))
}

// jobURL is one of a run's routes.
func (c *Client) jobURL(o startOrder, route string) string {
	return c.serverRef().Address + Prefix + "/jobs/" + o.Job + "/" + route
}

// call sends size bytes of body to one of a run's routes, and returns a
// reply of 2xx; the caller closes its body.
func (c *Client) call(ctx context.Context, o startOrder, method, route string, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.jobURL(o, route), body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+o.Token)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 != 2 {
		defer func() { _ = res.Body.Close() }()
		return nil, fmt.Errorf("the run's %s: %w", route, replyError(res))
	}
	return res, nil
}

// send sends size bytes of body to one of a run's routes.
func (c *Client) send(ctx context.Context, o startOrder, method, route string, body io.Reader, size int64) error {
	res, err := c.call(ctx, o, method, route, body, size)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

// download copies one of a run's inputs, of at most limit bytes, to path.
func (c *Client) download(ctx context.Context, o startOrder, route, path string, limit int64) error {
	res, err := c.call(ctx, o, http.MethodGet, route, http.NoBody, 0)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		err = fmt.Errorf("the run's %s is over %d bytes", route, limit)
	}
	return err
}

// latest hands each value put to send, the latest only when send is
// behind.
type latest struct {
	vals chan []byte
	done chan struct{}
}

func newLatest(send func([]byte)) *latest {
	l := &latest{vals: make(chan []byte, 1), done: make(chan struct{})}
	go func() {
		defer close(l.done)
		for b := range l.vals {
			send(b)
		}
	}()
	return l
}

// put hands b to send, replacing a value send has not taken yet.
func (l *latest) put(b []byte) {
	select {
	case l.vals <- b:
	default: // send is behind: the latest replaces the one waiting
		select {
		case <-l.vals:
		default:
		}
		l.vals <- b
	}
}

// close stops sending once the last value put is sent.
func (l *latest) close() {
	close(l.vals)
	<-l.done
}

// progress hands each of ffmpeg's -progress blocks to send, the latest
// only when send is behind.
type progress struct {
	*latest
	buf []byte
}

func newProgress(send func([]byte)) *progress { return &progress{latest: newLatest(send)} }

// Write takes ffmpeg's output: a block ends at its progress= line.
func (p *progress) Write(b []byte) (int, error) {
	p.buf = append(p.buf, b...)
	for {
		i := bytes.Index(p.buf, []byte("progress="))
		if i < 0 {
			break
		}
		end := bytes.IndexByte(p.buf[i:], '\n')
		if end < 0 {
			break
		}
		p.put(bytes.Clone(p.buf[:i+end+1]))
		p.buf = p.buf[i+end+1:]
	}
	if len(p.buf) > maxReport {
		p.buf = p.buf[:0]
	}
	return len(b), nil
}
