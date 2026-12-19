package workers

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/updates"
)

// The worker's side of joining: it finds its server (the address it was
// given, the one it followed last time, or the one announced on the local
// network), asks to join when it has no key and waits for an admin to
// approve it, keeps the key it is given, and joins with it. What it is
// doing is its status, which the control address serves to the app that
// started it.

// ErrRemoved is a worker whose own key an admin revoked by removing it:
// it asks to join again only when told to (AskAgain), or once it starts
// again with no key.
var ErrRemoved = errors.New("an admin removed this machine")

// serverFile is the file in the worker's folder that keeps the server it
// follows between runs, by its ID and its last address.
const serverFile = "server.json"

// Waits while joining.
const (
	// browseFor is how long the network is listened to for servers.
	browseFor = 3 * time.Second
	// askAgainIn is how long a worker refused for its version, or for
	// being off the server's network, waits before asking again.
	askAgainIn = 5 * time.Minute
)

// Run finds the server, asks to join when the worker has no key, joins,
// and runs what the server orders until ctx ends. It returns when ctx
// ends, when the server refuses the worker's key, and once Drain has
// finished the runs (nil).
func (c *Client) Run(ctx context.Context) error {
	served := ctx
	ctx, stopServing := context.WithCancel(ctx)
	defer stopServing()
	c.stopServing.Store(&stopServing)
	c.runCtx.Store(&ctx)
	if c.cfg.Detect != nil {
		go c.detect(ctx)
	}
	for {
		if c.draining.Load() {
			return nil
		}
		attempt, restart := context.WithCancel(ctx)
		c.restart.Store(&restart)
		err := c.attempt(attempt)
		restart()
		switch {
		case served.Err() != nil:
			c.set(func(st *ControlStatus) { st.State = Stopping })
			return served.Err()
		case ctx.Err() != nil || c.draining.Load():
			return nil // drained
		case errors.Is(err, ErrRefused), errors.Is(err, ErrNoEncoder):
			return err
		}
		// Asked to ask again, or to follow another server.
	}
}

// attempt finds the server, asks to join it when there is no key, and
// joins and serves until ctx ends or the server refuses the key.
func (c *Client) attempt(ctx context.Context) error {
	if !c.find(ctx) {
		return ctx.Err()
	}
	if c.currentKey() == "" && !c.ask(ctx) {
		return ctx.Err()
	}
	if err := c.detected(ctx); err != nil {
		return err
	}
	err := c.joinAndServe(ctx)
	if errors.Is(err, ErrRemoved) {
		c.removed()
		<-ctx.Done() // until it is told to ask again
		return ctx.Err()
	}
	return err
}

// ErrNoEncoder is a machine whose ffmpeg has no H.264 encoder it can use.
var ErrNoEncoder = errors.New("this machine's ffmpeg has no usable H.264 encoder; `watchmymedia probe-transcoder` says why")

// detect finds what the worker converts with, in the background while it
// finds the server and asks to join.
func (c *Client) detect(ctx context.Context) {
	defer close(c.detectDone)
	caps := c.cfg.Detect(ctx)
	if ctx.Err() != nil {
		return
	}
	c.found(ctx, caps)
}

// found keeps what tests found the worker converts with, and the name of
// the graphics card it converts on.
func (c *Client) found(ctx context.Context, caps playback.Capabilities) {
	gpu := gpuOf(caps)
	if c.cfg.GPUName != nil {
		gpu = c.cfg.GPUName(ctx, caps)
	}
	c.gpu.Store(&gpu)
	c.caps.Store(&caps)
	c.touch()
}

// detected waits for detection, and fails when it found nothing to
// convert with.
func (c *Client) detected(ctx context.Context) error {
	select {
	case <-c.detectDone:
	default:
		c.set(func(st *ControlStatus) { st.State = Testing })
		select {
		case <-c.detectDone:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if caps := c.caps.Load(); c.cfg.Detect != nil && !slices.Contains(caps.Encoders, caps.Encoder) {
		return ErrNoEncoder
	}
	return nil
}

// find settles on the server: the one given outright, or followed last
// time (by its last address, else by its ID on the local network), or with
// none chosen the only one announced on the local network. An app install
// waits for the app to choose (Follow), however many there are. It
// reports false when ctx ended first.
func (c *Client) find(ctx context.Context) bool {
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	lists := make(chan []ServerRef, 1)
	watching := false
	var found []ServerRef
	var retry, settle <-chan time.Time
	wait := 5 * time.Second
	for {
		ref := c.serverRef()
		if ref.Address != "" && retry == nil {
			if c.answers(ctx, ref) {
				return true
			}
			if ctx.Err() != nil {
				return false
			}
			c.unreachable()
			retry = time.After(wait)
			wait = min(2*wait, time.Minute)
		}
		if ref.Address == "" {
			c.set(func(st *ControlStatus) { st.State, st.Error = Finding, "" })
		}
		if !watching && !c.given() && c.cfg.Watch != nil {
			watching = true
			go c.watch(watchCtx, lists)
		}
		select {
		case <-ctx.Done():
			return false
		case <-retry:
			retry = nil
		case found = <-lists:
			c.set(func(st *ControlStatus) { st.Servers = found })
			switch {
			case ref.ID != "":
				for _, f := range found {
					if f.ID == ref.ID && f.Address != ref.Address && c.answers(ctx, f) {
						c.log.Info("worker found its server at another address", "server", f.Name, "address", f.Address)
						return true
					}
				}
			case ref.Address == "" && !c.attended():
				// Wait for the announcements to settle before choosing.
				settle = time.After(browseFor)
			}
		case <-settle:
			settle = nil
			switch {
			case len(found) == 1 && c.answers(ctx, found[0]):
				return true
			case len(found) > 1:
				names := make([]string, len(found))
				for i, f := range found {
					names[i] = f.Name + " (" + f.Address + ")"
				}
				c.log.Warn("several servers announce themselves on the local network: choose one with "+config.EnvPrefix+"WORKER_SERVER",
					"servers", strings.Join(names, ", "))
			}
		}
	}
}

// watch sends the servers announced on the local network to lists, the
// latest only, until ctx ends.
func (c *Client) watch(ctx context.Context, lists chan []ServerRef) {
	err := c.cfg.Watch(ctx, func(found []ServerRef) {
		select {
		case <-lists:
		default:
		}
		lists <- found
	})
	if err != nil {
		c.log.Warn("worker can't look for servers on the local network", "err", err)
	}
}

// refind looks for the server on the local network by its ID, when it
// wasn't given outright: the router may have given it another address.
func (c *Client) refind(ctx context.Context) {
	ref := c.serverRef()
	if c.given() || ref.ID == "" || c.cfg.Watch == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, browseFor)
	defer cancel()
	lists := make(chan []ServerRef, 1)
	go c.watch(ctx, lists)
	for {
		select {
		case <-ctx.Done():
			return
		case found := <-lists:
			for _, f := range found {
				if f.ID == ref.ID && f.Address != ref.Address && c.answers(ctx, f) {
					c.log.Info("worker found its server at another address", "server", f.Name, "address", f.Address)
					return
				}
			}
		}
	}
}

// attended reports whether an app started the worker: it chooses the
// server, and asks again when told to, not by itself.
func (c *Client) attended() bool {
	switch c.cfg.Install {
	case InstallMacApp, InstallWindowsApp, InstallWindowsService:
		return true
	}
	return false
}

// answers asks the server at ref for its ID, name and version, and follows
// it when it answers.
func (c *Client) answers(ctx context.Context, ref ServerRef) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref.Address+"/api/server", nil)
	if err != nil {
		return false
	}
	res, err := c.http.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	// Any answer will do: what it says of itself is for the status.
	var info struct{ ID, Name, Version string }
	if res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(&info) == nil {
		if ref.ID != "" && info.ID != "" && info.ID != ref.ID {
			return false // another server has the address now
		}
		ref.ID, ref.Name, ref.Version = cmp.Or(info.ID, ref.ID), cmp.Or(info.Name, ref.Name), info.Version
	}
	c.follow(ref)
	return true
}

// follow makes ref the server the worker joins, kept for its next run.
func (c *Client) follow(ref ServerRef) {
	c.stMu.Lock()
	changed := c.server != ref
	c.server = ref
	c.stMu.Unlock()
	if changed {
		c.saveServer(ref)
	}
	c.touch()
}

// ask asks the server to let the machine join, and waits for an admin to
// approve it, keeping the key it is given. It reports false when ctx ended
// first; one turned away or left unanswered asks again by itself, unless
// an app shows its status and asks again when told (AskAgain).
func (c *Client) ask(ctx context.Context) bool {
	for ctx.Err() == nil {
		c.set(func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Asking, "", "", nil })
		made, why, err := c.request(ctx)
		var wait time.Duration
		switch {
		case ctx.Err() != nil:
			return false
		case err != nil:
			c.unreachable()
			c.log.Warn("worker can't reach the server to ask to join; trying again", "server", c.serverRef().Address, "err", err)
			c.refind(ctx)
			wait = 10 * time.Second
		case why != nil:
			wait = c.refused(*why)
		default:
			key, name, again, ok := c.await(ctx, made)
			switch {
			case !ok:
				return false
			case key != "":
				c.approved(key, name)
				return true
			case c.attended():
				<-ctx.Done() // until it is told to ask again
				return false
			}
			wait = again
		}
		if !sleep(ctx, wait) {
			return false
		}
	}
	return false
}

// request makes a request to join: what the server made, or why it
// refused.
func (c *Client) request(ctx context.Context) (askReply, *askRefusal, error) {
	body, _ := json.Marshal(askRequest{Name: c.Name(), Version: c.cfg.Version, Install: c.cfg.Install, System: c.system()})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.serverRef().Address+askPath, bytes.NewReader(body))
	if err != nil {
		return askReply{}, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return askReply{}, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusOK {
		var made askReply
		if err := json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(&made); err != nil || made.ID == "" {
			return askReply{}, nil, fmt.Errorf("the server's answer to asking: %w", orElse(err, errors.New("no request")))
		}
		return made, nil, nil
	}
	var why askRefusal
	if err := json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(&why); err != nil || why.Error == "" {
		// A server from before asking to join answers 404 or a plain error.
		return askReply{}, nil, fmt.Errorf("the server can't be asked to join: %s", res.Status)
	}
	return askReply{}, &why, nil
}

// refused shows why a request was refused, and returns how long to wait
// before asking again.
func (c *Client) refused(why askRefusal) time.Duration {
	wait := time.Duration(why.RetryAfter) * time.Second
	var setup SetupError
	state := Asking
	switch why.Error {
	case refusedNotLocal:
		setup = ErrNotLocal
	case refusedVersion:
		setup = ErrVersion
		c.stMu.Lock()
		c.server.Version = why.ServerVersion
		c.stMu.Unlock()
	case refusedBusy:
		setup = ErrBusy
	case refusedTurnedAway:
		state = TurnedAway
	default:
		setup = SetupError("")
	}
	if wait <= 0 {
		wait = askAgainIn
	}
	c.log.Warn("worker can't ask to join yet", "why", why.Error, "detail", why.Message, "asks_again_in", wait.Round(time.Second))
	c.set(func(st *ControlStatus) { st.State, st.Error = state, setup })
	return wait
}

// await holds requests for the answer to made: the key and name once
// approved, or how long to wait before asking again (again) once turned
// away or left unanswered. ok is false when ctx ended first.
func (c *Client) await(ctx context.Context, made askReply) (key, name string, again time.Duration, ok bool) {
	server := c.serverRef()
	where := server.Address
	if server.Name != "" {
		where = server.Name + " (" + server.Address + ")"
	}
	c.log.Info(fmt.Sprintf("To let this machine convert video, approve the code %s in Settings › Transcoding on %s within ten minutes.", made.Code, where),
		"code", made.Code, "name", c.Name())
	c.set(func(st *ControlStatus) {
		st.State, st.Error, st.Code = Waiting, "", made.Code
		exp := made.ExpiresAt
		st.ExpiresAt = &exp
	})
	for ctx.Err() == nil {
		a, status, err := c.answer(ctx, made)
		switch {
		case ctx.Err() != nil:
			return "", "", 0, false
		case err != nil:
			c.log.Warn("worker can't hear whether it was approved; asking again", "err", err)
			if !sleep(ctx, 5*time.Second) {
				return "", "", 0, false
			}
		case status == http.StatusNotFound:
			c.log.Info("nobody approved this machine within ten minutes")
			c.set(func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Asking, ErrExpired, "", nil })
			return "", "", time.Second, true
		case a.State == answerApproved && a.Key != "":
			return a.Key, a.Name, 0, true
		case a.State == answerTurnedAway:
			wait := max(time.Duration(a.RetryAfter)*time.Second, time.Second)
			c.log.Info("an admin turned this machine away", "asks_again_in", wait)
			c.set(func(st *ControlStatus) { st.State, st.Code, st.ExpiresAt = TurnedAway, "", nil })
			return "", "", wait, true
		}
	}
	return "", "", 0, false
}

// answer holds a request for the answer to made.
func (c *Client) answer(ctx context.Context, made askReply) (askAnswer, int, error) {
	ctx, cancel := context.WithTimeout(ctx, pollWait+15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.serverRef().Address+askPath+"/"+made.ID, nil)
	if err != nil {
		return askAnswer{}, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+made.Secret)
	res, err := c.http.Do(req)
	if err != nil {
		return askAnswer{}, 0, err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return askAnswer{}, res.StatusCode, nil
	default:
		return askAnswer{}, res.StatusCode, errors.New(replyText(res))
	}
	var a askAnswer
	err = json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(&a)
	return a, res.StatusCode, err
}

// approved keeps the key an admin's approval gave, and the name the
// worker joins as.
func (c *Client) approved(key, name string) {
	c.stMu.Lock()
	c.key = key
	if name != "" {
		c.known.Name = name
	}
	c.stMu.Unlock()
	if c.cfg.KeyFile != "" {
		if err := writeSecret(c.cfg.KeyFile, key); err != nil {
			c.log.Error("worker's key not kept: it asks again when it starts again", "file", c.cfg.KeyFile, "err", err)
		}
	}
	c.log.Info("this machine was approved: joining", "name", c.Name())
	c.set(func(st *ControlStatus) { st.State, st.Code, st.ExpiresAt, st.Error = Testing, "", nil, "" })
}

// removed forgets the key an admin revoked by removing the machine.
func (c *Client) removed() {
	c.log.Warn("an admin removed this machine from the server: it asks to join again when it starts again")
	c.forgetKey()
	c.set(func(st *ControlStatus) { st.State = Removed })
}

// forgetKey forgets the worker's key, and the file it wrote it to.
func (c *Client) forgetKey() {
	c.stMu.Lock()
	key := c.key
	c.key = ""
	c.stMu.Unlock()
	if c.cfg.KeyFile == "" || key == "" {
		return
	}
	if b, err := os.ReadFile(c.cfg.KeyFile); err == nil && strings.TrimSpace(string(b)) == key {
		_ = os.Remove(c.cfg.KeyFile)
	}
}

// writeSecret writes s to path, readable only by this user, whole.
func writeSecret(path, s string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(s+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// saveServer keeps the server the worker follows in serverFile, by its
// ID, name and address, for its next start.
func (c *Client) saveServer(ref ServerRef) {
	if c.cfg.Dir == "" {
		return
	}
	ref.Version = ""
	b, _ := json.Marshal(ref)
	if err := writeSecret(filepath.Join(c.cfg.Dir, serverFile), string(b)); err != nil {
		c.log.Warn("worker can't keep which server it follows", "err", err)
	}
}

// loadServer is the server the worker followed last time.
func loadServer(dir string) ServerRef {
	b, err := os.ReadFile(filepath.Join(dir, serverFile)) //nolint:gosec // G304: the worker's own folder
	if err != nil {
		return ServerRef{}
	}
	var ref ServerRef
	if json.Unmarshal(b, &ref) != nil || config.CheckWorkerServer(ref.Address) != nil {
		return ServerRef{}
	}
	ref.Version = ""
	return ref
}

// currentKey is the key the worker joins with, "" while it has none.
func (c *Client) currentKey() string {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.key
}

// given reports whether the server was given outright, so is never looked
// for on the network.
func (c *Client) given() bool {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.fixed
}

// serverRef is the server the worker joins or asks.
func (c *Client) serverRef() ServerRef {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.server
}

// Name is what the worker goes by: the server's name for it once it has
// said, else its own.
func (c *Client) Name() string {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.nameLocked()
}

func (c *Client) nameLocked() string {
	switch {
	case c.pending.Name != nil:
		return *c.pending.Name
	case c.known.Name != "":
		return c.known.Name
	}
	return c.cfg.Name
}

// system is what the worker runs on, with the GPU it converts on.
func (c *Client) system() System {
	sys := c.cfg.System
	if gpu := c.gpu.Load(); gpu != nil {
		sys.GPU = *gpu
	} else if sys.GPU == "" {
		sys.GPU = gpuOf(*c.caps.Load())
	}
	return sys
}

// gpuOf names what caps convert on, "" for the processor.
func gpuOf(caps playback.Capabilities) string {
	switch caps.HWAccel {
	case "nvenc":
		return "NVIDIA"
	case "qsv":
		return "Intel"
	case "amf":
		return "AMD"
	case "vaapi":
		return "VA-API"
	case "rkmpp":
		return "Rockchip"
	case "videotoolbox":
		return "VideoToolbox"
	}
	return ""
}

// Status is the worker's status now.
func (c *Client) Status() ControlStatus {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.statusLocked()
}

// StatusAfter is the worker's status once its rev is past after, waiting
// up to wait; the status as it is when the wait is up, or ctx ends.
func (c *Client) StatusAfter(ctx context.Context, after uint64, wait time.Duration) ControlStatus {
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		c.stMu.Lock()
		if c.st.Rev != after {
			st := c.statusLocked()
			c.stMu.Unlock()
			return st
		}
		changed := c.stChanged
		c.stMu.Unlock()
		select {
		case <-changed:
		case <-t.C:
			return c.Status()
		case <-ctx.Done():
			return c.Status()
		}
	}
}

// statusLocked fills in the status from what changes without set: the
// plays, the settings, what it converts with and the server.
func (c *Client) statusLocked() ControlStatus {
	st := c.st
	if c.server.Address != "" {
		ref := c.server
		st.Server = &ref
		if updates.Newer(ref.Version, c.cfg.Version) {
			st.Update = &Update{Version: ref.Version}
		}
	}
	caps := *c.caps.Load()
	st.Encoder = caps.Encoder
	if !software(caps) {
		st.GPU = c.system().GPU
	}
	if caps.Encoder != "" {
		st.MeasuredPlays = limitFor(caps, c.cfg.Max, nil)
	}
	set := c.settingsLocked()
	st.Name, st.Paused, st.MaxPlays = set.Name, set.Paused, set.MaxPlays
	st.Plays = c.active()
	if st.State == Joined {
		switch {
		case c.retesting:
			st.State = Testing
		case c.server.Version != "" && c.server.Version != c.cfg.Version:
			st.State = NeedsUpdate
		case set.Paused:
			st.State = Paused
		}
	}
	if st.State == Joined && st.Error == "" && caps.Encoder != "" && software(caps) {
		// It takes plays only once an admin lets it convert on its
		// processor, which the server doesn't say.
		st.Error = ErrNoGPU
	}
	return st
}

// settingsLocked are the settings as the worker has them: the server's,
// with the machine's own changes not yet sent.
func (c *Client) settingsLocked() Settings {
	set := c.known
	set.Name = c.nameLocked()
	if c.pending.Paused != nil {
		set.Paused = *c.pending.Paused
	}
	if c.pending.MaxPlays != nil {
		set.MaxPlays = *c.pending.MaxPlays
	}
	return set
}

// set changes the status, and tells those waiting for a change.
func (c *Client) set(change func(*ControlStatus)) {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	change(&c.st)
	c.bumpLocked()
}

// touch tells those waiting that what the status is filled in from
// changed.
func (c *Client) touch() {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	c.bumpLocked()
}

func (c *Client) bumpLocked() {
	c.st.Rev++
	close(c.stChanged)
	c.stChanged = make(chan struct{})
}

// joinedNow notes that the worker joined.
func (c *Client) joinedNow() {
	c.set(func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Joined, "", "", nil })
}

// unreachable notes that the server didn't answer.
func (c *Client) unreachable() {
	c.set(func(st *ControlStatus) { st.State, st.Error = Unreachable, ErrNoAnswer })
}

// testing notes that the worker tests what it converts with again.
func (c *Client) testing(on bool) {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	c.retesting = on
	c.bumpLocked()
}

// adopt takes the settings the server keeps for the worker. A change of
// the machine's own not yet sent is dropped when the server's value
// changed meanwhile: the server's wins.
func (c *Client) adopt(set Settings) {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if c.knownSet {
		if set.Paused != c.known.Paused {
			c.pending.Paused = nil
		}
		if set.MaxPlays != c.known.MaxPlays {
			c.pending.MaxPlays = nil
		}
		if set.Name != c.known.Name {
			c.pending.Name = nil
		}
	}
	if set != c.known || !c.knownSet {
		c.known, c.knownSet = set, true
		c.bumpLocked()
	}
}


// ChangeSettings changes what the server keeps for the worker: at once
// while it is joined, else when it next joins.
func (c *Client) ChangeSettings(ctx context.Context, ch SettingsChange) (ControlStatus, error) {
	if ch.MaxPlays != nil && (*ch.MaxPlays < 0 || *ch.MaxPlays > MaxPlaysSetting) {
		return c.Status(), fmt.Errorf("%w: plays at once is 0 (automatic) to %d", ErrSetting, MaxPlaysSetting)
	}
	if ch.Name != nil {
		name := strings.TrimSpace(*ch.Name)
		if err := config.CheckWorkerName(name); err != nil {
			return c.Status(), fmt.Errorf("%w: %w", ErrSetting, err)
		}
		ch.Name = &name
	}
	c.stMu.Lock()
	if ch.Paused != nil {
		c.pending.Paused = ch.Paused
	}
	if ch.MaxPlays != nil {
		c.pending.MaxPlays = ch.MaxPlays
	}
	if ch.Name != nil {
		c.pending.Name = ch.Name
	}
	c.bumpLocked()
	c.stMu.Unlock()
	if !c.joined.Load() {
		return c.Status(), nil
	}
	return c.Status(), c.sendPending(ctx)
}

// sendPending sends the machine's own changes not yet sent, and takes what
// the server keeps.
func (c *Client) sendPending(ctx context.Context) error {
	c.stMu.Lock()
	ch := c.pending
	c.stMu.Unlock()
	if ch == (SettingsChange{}) {
		return nil
	}
	token := c.token.Load()
	if token == nil {
		return nil
	}
	body, _ := json.Marshal(ch)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.serverRef().Address+Prefix+"/settings", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+*token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return nil // sent when it joins again
	}
	defer func() { _ = res.Body.Close() }()
	var refused error
	switch res.StatusCode {
	case http.StatusOK:
		var set Settings
		if err := json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(&set); err != nil {
			return err
		}
		c.stMu.Lock()
		c.pending = SettingsChange{}
		c.stMu.Unlock()
		c.adopt(set)
		return nil
	case http.StatusConflict:
		refused = ErrNameTaken
	case http.StatusUnprocessableEntity:
		refused = fmt.Errorf("%w: %s", ErrSetting, replyText(res))
	default:
		return replyError(res)
	}
	// The server keeps what it had: the change is dropped.
	c.stMu.Lock()
	c.pending = SettingsChange{}
	c.bumpLocked()
	c.stMu.Unlock()
	return refused
}

// AskAgain forgets the request the worker made, or the key an admin
// revoked, and asks to join again with a new code. A worker joined with a
// key that works is left as it is.
func (c *Client) AskAgain() ControlStatus {
	st := c.Status()
	if c.currentKey() != "" && st.State != Removed {
		return st
	}
	c.forgetKey()
	c.set(func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Asking, "", "", nil })
	c.restartAttempt()
	return c.Status()
}

// Follow follows another server, by its ID as announced on the network or
// by its address, and asks to join it: a key is for one server.
func (c *Client) Follow(choice ServerChoice) (ControlStatus, error) {
	choice.Address = strings.TrimRight(strings.TrimSpace(choice.Address), "/")
	if choice.ID == "" && choice.Address == "" {
		return c.Status(), fmt.Errorf("%w: a server's id or address", ErrSetting)
	}
	if choice.Address != "" {
		if err := config.CheckWorkerServer(choice.Address); err != nil {
			return c.Status(), fmt.Errorf("%w: %w", ErrSetting, err)
		}
	}
	now := c.serverRef()
	if (choice.ID != "" && choice.ID == now.ID) || (choice.ID == "" && choice.Address == now.Address) {
		return c.Status(), nil
	}
	c.forgetKey()
	c.stMu.Lock()
	for _, f := range c.st.Servers {
		if choice.ID != "" && f.ID == choice.ID && choice.Address == "" {
			choice.Address = f.Address
		}
	}
	c.server, c.fixed = ServerRef{ID: choice.ID, Address: choice.Address}, false
	c.known, c.knownSet, c.pending = Settings{}, false, SettingsChange{}
	c.st.Error, c.st.Code, c.st.ExpiresAt = "", "", nil
	c.st.State = Finding
	c.bumpLocked()
	c.stMu.Unlock()
	c.restartAttempt()
	return c.Status(), nil
}

// Leave takes the worker off its server: the server removes it, and
// revokes its key when the key is its own. The worker forgets the key and
// the server, and looks for a server again without stopping, so that
// whatever started it doesn't start it again into the server it left.
func (c *Client) Leave(ctx context.Context) ControlStatus {
	if token := c.token.Load(); token != nil && c.joined.Load() {
		c.tellRemove(ctx, *token)
	}
	c.log.Info("worker left its server", "server", c.serverRef().Address)
	c.forgetKey()
	if c.cfg.Dir != "" {
		_ = os.Remove(filepath.Join(c.cfg.Dir, serverFile))
	}
	c.stMu.Lock()
	c.server, c.fixed = ServerRef{}, false
	c.known, c.knownSet, c.pending = Settings{}, false, SettingsChange{}
	c.st.State, c.st.Error, c.st.Code, c.st.ExpiresAt = Finding, "", "", nil
	c.bumpLocked()
	c.stMu.Unlock()
	c.restartAttempt()
	return c.Status()
}

// tellRemove asks the server to remove the worker.
func (c *Client) tellRemove(ctx context.Context, token string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.serverRef().Address+Prefix+"/remove", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.http.Do(req)
	if err != nil {
		c.log.Warn("worker could not tell the server it leaves", "err", err)
		return
	}
	_ = res.Body.Close()
	if res.StatusCode/100 == 2 {
		// The server dropped the connection: there is none to leave.
		c.joined.Store(false)
	}
}

// Retest tests what the worker converts with again, as the server's
// admin can ask, and tells the server when it is joined.
func (c *Client) Retest() ControlStatus {
	ctx := c.runCtx.Load()
	if ctx == nil || c.cfg.Retest == nil {
		return c.Status()
	}
	select {
	case <-c.detectDone:
	default:
		return c.Status() // testing already
	}
	c.stMu.Lock()
	busy := c.retesting
	c.retesting = true
	c.bumpLocked()
	c.stMu.Unlock()
	if !busy {
		go c.retest(*ctx)
	}
	return c.Status()
}

// restartAttempt ends what the worker is doing, for Run to start again.
func (c *Client) restartAttempt() {
	if restart := c.restart.Load(); restart != nil {
		(*restart)()
	}
}
