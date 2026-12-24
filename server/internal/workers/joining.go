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
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/replace"
	"watchmymedia/server/internal/workers/floor"
)

// The worker's side of joining: it finds its server (the address it was
// given, the one it followed last time, or the one announced on the local
// network), makes a key pair of its own and asks to join with it when it
// has no key, waits for an admin to approve it, and joins, proving itself
// with the key (proving.go). What it is doing is its status, which the
// control address serves to the app that started it.

// ErrRemoved is a worker whose own key an admin revoked by removing it, or
// that left: it asks to join again only when told to (AskAgain), or once
// it starts again with no key.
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
			c.stMu.Lock()
			c.st.State = Stopping
			c.bumpLocked()
			c.stMu.Unlock()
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
	if !c.hasKey() {
		c.makeOwnKey()
	}
	if !c.isApproved() {
		if err := c.ask(ctx); err != nil {
			return c.gone(ctx, err)
		}
	}
	if err := c.detected(ctx); err != nil {
		return err
	}
	err := c.joinAndServe(ctx)
	if errors.Is(err, ErrServerChanged) && c.dropUnproven() {
		c.log.Info("the server doesn't know the key this machine was given: it asks to join")
		return err // asked at once, by the next attempt
	}
	return c.gone(ctx, err)
}

// dropUnproven reports whether the worker's key was one it was given with
// no server, which the server its app named doesn't know: it then asks
// that server with the key, as a machine not yet approved.
func (c *Client) dropUnproven() bool {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if !c.unproven {
		return false
	}
	c.unproven, c.approved = false, false
	return true
}

// gone shows a worker removed from its server, or whose server changed,
// and waits until it is told to ask again; it returns any other err as it
// is.
func (c *Client) gone(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, ErrRemoved):
		c.log.Warn("this machine was removed from the server: it asks to join again when told to, or when it starts again")
		c.set(ctx, func(st *ControlStatus) {
			c.forgetKeyLocked()
			st.State, st.Error, st.Code, st.ExpiresAt = Removed, "", "", nil
		})
	case errors.Is(err, ErrServerChanged):
		c.log.Warn("the server no longer knows this machine, or isn't the one it joined: it asks to join again when told to, and `watchmymedia worker leave` forgets the server it followed")
		c.set(ctx, func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Removed, ErrChanged, "", nil })
	default:
		return err
	}
	<-ctx.Done() // until it is told to ask again
	return ctx.Err()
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
		c.set(ctx, func(st *ControlStatus) { st.State = Testing })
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
			c.unreachable(ctx)
			retry = time.After(wait)
			wait = min(2*wait, time.Minute)
		}
		if ref.Address == "" {
			c.set(ctx, func(st *ControlStatus) { st.State, st.Error = Finding, "" })
		}
		if !watching && (!c.given() || ref.ID != "") && c.cfg.Watch != nil {
			watching = true
			go c.watch(watchCtx, lists)
		}
		select {
		case <-ctx.Done():
			return false
		case <-retry:
			retry = nil
		case found = <-lists:
			c.set(ctx, func(st *ControlStatus) { st.Servers = found })
			switch {
			case ref.ID != "":
				if f, ok := c.onlyOne(found, ref); ok && f.Address != ref.Address && c.answers(ctx, f) {
					c.log.Info("worker found its server at another address", "server", f.Name, "address", f.Address)
					return true
				}
			case ref.Address == "" && !c.attended() && !c.hasLeft():
				// Wait for the announcements to settle before choosing.
				settle = time.After(browseFor)
			}
		case <-settle:
			settle = nil
			switch {
			case len(found) == 1 && !c.hasLeft() && c.answers(ctx, found[0]):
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

// onlyOne is the one server announced with ref's ID; false when none is,
// or two are (another machine posing as the server, which isn't chosen
// between: the worker waits, and the app lists both).
func (c *Client) onlyOne(found []ServerRef, ref ServerRef) (ServerRef, bool) {
	var match []ServerRef
	for _, f := range found {
		if f.ID == ref.ID {
			match = append(match, f)
		}
	}
	switch len(match) {
	case 0:
		return ServerRef{}, false
	case 1:
		return match[0], true
	}
	c.log.Warn("two machines announce themselves as the worker's server: it follows neither", "server", ref.Name, "addresses", match[0].Address+", "+match[1].Address)
	return ServerRef{}, false
}

// refind looks for the server on the local network by its ID: the router
// may have given it another address.
func (c *Client) refind(ctx context.Context) {
	ref := c.serverRef()
	if ref.ID == "" || c.cfg.Watch == nil {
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
			c.set(ctx, func(st *ControlStatus) { st.Servers = found })
			if f, ok := c.onlyOne(found, ref); ok && f.Address != ref.Address && c.answers(ctx, f) {
				c.log.Info("worker found its server at another address", "server", f.Name, "address", f.Address)
				return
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
	return c.follow(ctx, ref)
}

// follow makes ref the server the worker joins, kept for its next run with
// the key pinned for it, which a server of another ID doesn't keep. It
// reports false, and follows nothing, when ctx ended first (set).
func (c *Client) follow(ctx context.Context, ref ServerRef) bool {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	if ref.ID != c.server.ID && c.server.ID != "" {
		c.pin, c.approved = nil, false
	}
	version := ref.Version
	ref.Version = c.server.Version
	if ref != c.server {
		trial := c.pin != nil && ref.ID != "" && ref.ID == c.server.ID && ref.Address != c.server.Address
		switch {
		case trial && c.trying == nil:
			old := c.server
			c.trying = &old
		case !trial:
			c.trying = nil
		}
		c.server = ref
		if !trial {
			c.saveServerLocked()
		}
	}
	c.noteVersionLocked(version)
	c.bumpLocked()
	return true
}

// settleAddressLocked ends the trial of the pinned server's new address
// (follow): kept once a hello there proved it is that server, else the
// address the worker had is taken back, so a machine announcing the
// server's ID while the server can't be reached is never kept as it. It
// reports whether an address was on trial. Under stMu.
func (c *Client) settleAddressLocked(proved bool) bool {
	if c.trying == nil {
		return false
	}
	if proved {
		c.log.Info("worker's server proved itself at its new address", "server", c.server.Name, "address", c.server.Address)
		c.saveServerLocked()
	} else {
		c.log.Warn("a machine announcing the worker's server didn't prove it is: back to the address it had",
			"address", c.server.Address, "back_to", c.trying.Address)
		c.server = *c.trying
	}
	c.trying = nil
	c.bumpLocked()
	return true
}

// ask asks the server to let the machine join with its own key, and waits
// for an admin to approve it. It returns nil once the machine is approved,
// ctx's error when ctx ended first, and ErrRemoved or ErrServerChanged
// when the machine can't ask this server. One turned away or left
// unanswered asks again by itself, unless an app shows its status and asks
// again when told (AskAgain).
func (c *Client) ask(ctx context.Context) error {
	for ctx.Err() == nil {
		// A machine approved while it wasn't listening (it started again,
		// its request lapsed, or the answer was lost) finds out by saying
		// hello with its key.
		_, err := c.hello(ctx)
		var refused *setupRefusal
		var wait time.Duration
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil:
			c.approvedNow(ctx, "")
			return nil
		case errors.Is(err, ErrRemoved):
			// Its key was revoked: it asks with a new one.
			if !c.set(ctx, func(*ControlStatus) { c.forgetKeyLocked() }) {
				return ctx.Err()
			}
			c.makeOwnKey()
			continue
		case errors.Is(err, ErrServerChanged):
			return err
		case errors.As(err, &refused):
			wait = c.refused(ctx, refused.why)
		case errors.Is(err, errUnknown):
			// The ask names the hello just said: none when the machine has
			// no key to say one with.
			var fresh *unknownHere
			errors.As(err, &fresh)
			wait, err = c.askOnce(ctx, fresh)
			if err != nil {
				return err
			}
			if wait == 0 {
				return nil
			}
		default:
			c.unreachable(ctx)
			c.log.Warn("worker can't reach the server to ask to join; trying again", "server", c.serverRef().Address, "err", err)
			c.refind(ctx)
			wait = 10 * time.Second
		}
		if !sleep(ctx, wait) {
			return ctx.Err()
		}
	}
	return ctx.Err()
}

// askOnce makes a request to join, naming the hello fresh, and waits for
// its answer: 0 once the machine is approved, else how long to wait
// before asking again.
func (c *Client) askOnce(ctx context.Context, fresh *unknownHere) (time.Duration, error) {
	c.set(ctx, func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Asking, "", "", nil })
	made, why, err := c.request(ctx, fresh)
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case err != nil:
		if errors.Is(err, ErrServerChanged) {
			return 0, err
		}
		c.unreachable(ctx)
		c.log.Warn("worker can't reach the server to ask to join; trying again", "server", c.serverRef().Address, "err", err)
		c.refind(ctx)
		return 10 * time.Second, nil
	case why != nil:
		return c.refused(ctx, *why), nil
	}
	approved, again := c.await(ctx, made)
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case approved:
		return 0, nil
	case c.attended() && again > time.Second:
		<-ctx.Done() // turned away: until it is told to ask again
		return 0, ctx.Err()
	}
	return again, nil
}

// request makes a request to join, with the machine's ID and the public
// half of its key, signed over fresh, the hello the server just answered:
// what the server made, or why it refused. The server's public key, in the
// reply, is pinned the first time.
func (c *Client) request(ctx context.Context, fresh *unknownHere) (askReply, *askRefusal, error) {
	c.stMu.Lock()
	own := c.own
	c.stMu.Unlock()
	if own == nil || fresh == nil {
		return askReply{}, nil, errUnknown
	}
	var made askReply
	ask := askRequest{MachineID: c.askingMachine(), PublicKey: encodeKey(publicOf(own)), Name: c.Name(), Version: c.cfg.Version,
		Install: c.cfg.Install, System: c.system()}
	ask.sign(own, fresh.nonceW, fresh.nonceS)
	status, why, err := c.post(ctx, askPath, ask, &made)
	switch {
	case err != nil:
		return askReply{}, nil, err
	case why != nil && why.Error == "":
		// A server from before asking to join answers 404 or a plain error.
		return askReply{}, nil, fmt.Errorf("the server can't be asked to join: %d %s", status, why.Message)
	case why != nil:
		return askReply{}, why, nil
	case !requestID(made.ID):
		return askReply{}, nil, errors.New("the server's answer to asking has no request")
	}
	// Counted on this machine's clock, which may differ from the server's.
	made.until = time.Now().Add(time.Duration(cmp.Or(made.ExpiresIn, seconds(askFor))) * time.Second)
	server, err := decodeKey(made.Server.PublicKey)
	if err != nil {
		return askReply{}, nil, errors.New("the server's answer to asking has no key")
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if c.askingAnew && c.pin != nil && !bytes.Equal(c.pin, server) {
		// Told to ask again after its server changed: the server it asks
		// is pinned once it approves the machine, and the old one until.
		c.candidate = server
	} else if err := c.pinLocked(server); err != nil {
		return askReply{}, nil, err
	}
	if c.server.ID == "" && made.Server.ID != "" {
		c.server.ID = made.Server.ID
		c.saveServerLocked()
	}
	if made.Name != "" {
		// The name it will join as: another machine may have the one it
		// asked with.
		c.known.Name = made.Name
	}
	return made, nil, nil
}

// refused shows why a request was refused, and returns how long to wait
// before asking again.
func (c *Client) refused(ctx context.Context, why askRefusal) time.Duration {
	wait := time.Duration(why.RetryAfter) * time.Second
	var setup SetupError
	state := Asking
	switch why.Error {
	case refusedNotLocal:
		setup = ErrNotLocal
	case refusedProxied:
		setup = ErrProxied
	case refusedVersion:
		setup = ErrVersion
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
	c.set(ctx, func(st *ControlStatus) {
		if why.Error == refusedVersion {
			c.offeredVersionLocked(why.ServerVersion)
		}
		st.State, st.Error = state, setup
		c.retryAt = time.Now().Add(wait)
	})
	return wait
}

// askingLines are the three lines a machine asking to join logs, which
// are what its terminal and Docker's log show: the server it found and
// where, the name it asks as and its code, and where an admin approves it
// (TestAskingLines). The address is without its scheme; a server that
// hasn't said its name is "the server".
func askingLines(server ServerRef, name, code string) [3]string {
	where := server.Address
	if u, err := url.Parse(server.Address); err == nil && u.Host != "" {
		where = u.Host
	}
	called := server.Name
	if called == "" {
		called = "the server"
	}
	return [3]string{
		"Found " + called + " at " + where,
		"Asking to join as " + name + ". Code: " + code,
		"Approve it on " + called + ", in Settings > Transcoding",
	}
}

// await holds requests for the answer to made: approved, or how long to
// wait before asking again (again) once turned away or left unanswered. A
// request still waiting when ctx ends (the program stops, or is told to ask
// again or follow another server) is withdrawn.
func (c *Client) await(ctx context.Context, made askReply) (approved bool, again time.Duration) {
	answered := false
	if made.until.IsZero() {
		made.until = time.Now().Add(askFor)
	}
	c.stMu.Lock()
	c.asking = &made
	c.stMu.Unlock()
	defer func() {
		// However the wait ends (stopping, told to ask again or to follow
		// another server), the status names the request no more.
		c.stMu.Lock()
		c.asking = nil
		if c.st.Request == made.ID {
			c.st.Code, c.st.Request, c.st.ExpiresAt = "", "", nil
			c.bumpLocked()
		}
		c.stMu.Unlock()
		if !answered {
			c.withdraw(made)
		}
	}()
	name := made.Name
	if name == "" {
		name = c.Name()
	}
	for _, line := range askingLines(c.serverRef(), name, made.Code) {
		c.log.Info(line)
	}
	c.set(ctx, func(st *ControlStatus) {
		st.State, st.Error, st.Code, st.Request = Waiting, "", made.Code, made.ID
		// The machine's apps read it on the machine's clock.
		exp := made.until
		st.ExpiresAt = &exp
	})
	for ctx.Err() == nil {
		// Held no later than the request's time is up.
		held, cancel := context.WithDeadline(ctx, made.until)
		a, status, err := c.answer(held, made)
		cancel()
		switch {
		case ctx.Err() != nil:
			return false, 0
		case err != nil && !time.Now().Before(made.until):
			// Its time is up: the server has forgotten it, whether or not
			// it can say so.
			answered = true
			c.log.Info("this machine's request is no longer waiting")
			c.set(ctx, func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Asking, ErrExpired, "", nil })
			return false, time.Second
		case status == http.StatusForbidden:
			// Answered only to the address it asked from: this machine's
			// address changed. A hello finds whether it was approved, or it
			// asks again, which moves its request to where it is now.
			answered = true
			c.log.Info("this machine's address changed while it waited; asking again")
			// Not waiting with a code until it asks again, for a second.
			c.set(ctx, func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Asking, "", "", nil })
			return false, time.Second
		case err != nil:
			c.log.Warn("worker can't hear whether it was approved; asking again", "err", err)
			if !sleep(ctx, min(5*time.Second, time.Until(made.until))) {
				return false, 0
			}
		case status == http.StatusNotFound:
			// Lapsed, or the server started again: a join finds out
			// whether it was approved, before it asks again.
			answered = true
			c.log.Info("this machine's request is no longer waiting")
			c.set(ctx, func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Asking, ErrExpired, "", nil })
			return false, time.Second
		case a.State == answerApproved:
			answered = true
			c.approvedNow(ctx, a.Name)
			return true, 0
		case a.State == answerTurnedAway:
			answered = true
			wait := max(time.Duration(a.RetryAfter)*time.Second, time.Second)
			c.log.Info("an admin turned this machine away", "asks_again_in", wait)
			c.set(ctx, func(st *ControlStatus) {
				st.State, st.Code, st.ExpiresAt = TurnedAway, "", nil
				c.retryAt = time.Now().Add(wait)
			})
			return false, wait
		}
	}
	return false, 0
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

// withdraw takes back a request still waiting, so it leaves the admin's
// list at once.
func (c *Client) withdraw(made askReply) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.serverRef().Address+askPath+"/"+made.ID, nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+made.Secret)
	if res, err := c.http.Do(req); err == nil {
		_ = res.Body.Close()
	}
}

// ErrNotMine is the refusal to redeem a grant for a request that isn't the
// one this machine waits for an answer to.
var ErrNotMine = errors.New("this machine isn't waiting for an answer to that request")

// ErrGrantRefused is the server's refusal to approve with a grant: wrong,
// spent, replaced or lapsed, which it doesn't tell apart.
var ErrGrantRefused = errors.New("the server refused the grant")

// Redeem finishes an approval an admin made on a page on this machine: it
// signs the grant the page was given for request, which must be the one
// this machine waits for an answer to, with that request's key, and sends
// it to the server. The machine hears it is approved as it would from a
// typed code. It sends nothing for another request (ErrNotMine).
func (c *Client) Redeem(ctx context.Context, request, grant string) error {
	c.stMu.Lock()
	asking, own := c.asking, c.own
	c.stMu.Unlock()
	if asking == nil || own == nil || request == "" || asking.ID != request {
		return ErrNotMine
	}
	sig := ed25519.Sign(own, grantMessage(asking.ID, grant))
	status, why, err := c.post(ctx, askPath+"/"+asking.ID+"/redeem", redeemRequest{Grant: grant, Signature: encodeBytes(sig)}, nil)
	switch {
	case err != nil:
		return err
	case why != nil && why.Error == refusedGrant:
		return ErrGrantRefused
	case why != nil:
		return fmt.Errorf("the server refused the grant: %d %s %s", status, why.Error, why.Message)
	}
	c.log.Info("this machine finished an approval made on its own page", "request", asking.ID)
	return nil
}

// approvedNow notes that an admin approved this machine, and the name it
// joins as ("" for the one it has).
func (c *Client) approvedNow(ctx context.Context, name string) {
	if c.set(ctx, func(st *ControlStatus) {
		c.approved = true
		if name != "" {
			c.known.Name = name
		}
		c.saveServerLocked()
		st.State, st.Code, st.ExpiresAt, st.Error = Testing, "", nil, ""
	}) {
		c.log.Info("this machine was approved: joining", "name", c.Name())
	}
}

// writeSecret writes s to path, readable only by this user, whole.
func writeSecret(path, s string) error { return writeFile(path, s, false) }

// writeFile writes s to path whole, readable by this user, and on Windows
// by Administrators and SYSTEM, and with readers by every user of the PC
// (createFile).
func writeFile(path, s string, readers bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	_ = os.Remove(tmp) // one an earlier run left part written
	f, err := createFile(tmp, readers)
	if err != nil {
		return err
	}
	_, err = f.WriteString(s + "\n")
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// The app may be reading it.
	if err := replace.File(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// hasLeft reports whether the worker left its server, and waits to be
// told which to follow.
func (c *Client) hasLeft() bool {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	return c.left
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
	}
	// The version to update to, as updateFile says it, whether or not
	// it is written: an app may install it, or offer to. A held program
	// says how installing goes whatever it names (Hold).
	v, _ := c.updateToLocked()
	if c.held && c.updating.version != "" {
		v = c.updating.version
	}
	if v != "" {
		st.Update = &Update{Version: v}
		if c.updating.version == v {
			st.Update.State, st.Update.Error, st.Update.Detail, st.Update.RetryAt = c.updating.state, c.updating.err, c.updating.detail, c.updating.retryAt
		}
	}
	if !c.autoUpdate {
		off := false
		st.AutoUpdate = &off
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
		// How the server sees it, as its last join or orders said, with
		// the machine's own changes not yet sent.
		switch {
		case c.retesting || c.serverState == StateTesting:
			st.State = Testing
		case c.serverState == StateNeedsUpdate, c.server.Version != "" && c.server.Version != c.cfg.Version:
			st.State = NeedsUpdate
		case set.Paused, c.serverState == StatePaused:
			st.State = Paused
		}
	}
	// A server older than the floor can't take this worker, and the worker
	// won't move to its version: the server needs updating first.
	if v := c.server.Version; st.Error == "" && floor.Release(v) && !floor.Reached(v) {
		st.Error = ErrVersion
	}
	if (st.State == TurnedAway || st.Error == ErrBusy) && time.Now().Before(c.retryAt) {
		at := c.retryAt.UTC().Truncate(time.Second)
		st.RetryAt = &at
	}
	if st.Error == ErrDuplicate {
		st.DuplicateFrom = c.duplicateFrom
	}
	if c.keepAwake {
		st.KeepAwake = &c.keepAwake
	}
	noGPU := c.serverState == StateNoGPU || (c.serverState == "" && caps.Encoder != "" && software(caps) && !c.allowSoftware)
	if st.State == Joined && st.Error == "" && noGPU {
		// It takes plays only once an admin lets it convert on its
		// processor.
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

// set changes the status for the attempt ctx is of, and tells those
// waiting for a change. It changes nothing, and reports false, once ctx
// ended: the worker was told to leave, to ask again or to follow another
// server (restartLocked), and what the attempt still hears is of before.
// change runs under stMu.
func (c *Client) set(ctx context.Context, change func(*ControlStatus)) bool {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	change(&c.st)
	c.bumpLocked()
	return true
}

// touch tells those waiting that what the status is filled in from
// changed.
func (c *Client) touch() {
	c.stMu.Lock()
	defer c.stMu.Unlock()
	c.bumpLocked()
}

func (c *Client) bumpLocked() {
	// The request's ID goes with its code: every change that ends the
	// wait clears the code, and so the ID too.
	if c.st.Code == "" {
		c.st.Request = ""
	}
	c.st.Rev++
	close(c.stChanged)
	c.stChanged = make(chan struct{})
}

// joinedNow notes that the worker joined.
func (c *Client) joinedNow(ctx context.Context) {
	c.set(ctx, func(st *ControlStatus) { st.State, st.Error, st.Code, st.ExpiresAt = Joined, "", "", nil })
}

// unreachable notes that the server didn't answer.
func (c *Client) unreachable(ctx context.Context) {
	c.set(ctx, func(st *ControlStatus) { st.State, st.Error = Unreachable, ErrNoAnswer })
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
	if ch.AutoUpdate != nil {
		// The machine's own, never sent to the server.
		on := *ch.AutoUpdate
		ch.AutoUpdate = nil
		c.stMu.Lock()
		c.autoUpdate = on
		saveAutoUpdate(c.cfg.Dir, on, c.log)
		if on {
			c.syncUpdateLocked()
		} else {
			c.writeUpdateLocked("")
		}
		c.bumpLocked()
		c.stMu.Unlock()
		if ch == (SettingsChange{}) {
			return c.Status(), nil
		}
	}
	if ch.KeepAwake != nil {
		// The machine's own: never sent to the server, and acted on only
		// where the program keeps the machine awake itself.
		on := *ch.KeepAwake
		ch.KeepAwake = nil
		c.stMu.Lock()
		c.keepAwake = on
		saveKeepAwake(c.cfg.Dir, on, c.log)
		if c.cfg.KeepAwake != nil {
			c.cfg.KeepAwake(on)
		}
		c.bumpLocked()
		c.stMu.Unlock()
		if ch == (SettingsChange{}) {
			return c.Status(), nil
		}
	}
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
	c.sending.Lock()
	defer c.sending.Unlock()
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

// sendNoted sends the changes noted while the worker wasn't joined, once
// any being sent now are answered.
func (c *Client) sendNoted(ctx context.Context) error {
	c.sending.Lock()
	defer c.sending.Unlock()
	return c.sendPending(ctx)
}

// sendPending sends the machine's own changes not yet sent, and takes what
// the server keeps. Under sending.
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

// AskAgain asks to join again with a new code: it withdraws the request
// waiting, or after the machine was removed makes a new key, or after its
// server changed forgets the key pinned for it. A worker the server
// approved is left as it is, unless newMachine: then it makes a new key
// and machine ID first, as a machine new to the server (one whose key has
// a copy joined elsewhere).
func (c *Client) AskAgain(newMachine bool) ControlStatus {
	st := c.Status()
	if newMachine {
		c.forgetKey()
		c.stMu.Lock()
		c.pin, c.approved = nil, false
		c.machine = newMachineID(c.cfg.Dir)
		c.saveServerLocked()
		c.stMu.Unlock()
		c.log.Info("worker asks to join as a new machine", "machine_id", c.machineNow())
	} else if c.isApproved() && st.State != Removed {
		return st
	}
	switch {
	case st.State == Removed && st.Error == ErrChanged:
		// The server no longer knows the machine, or another has its
		// address: it asks with its key, and keeps the server it pinned
		// until one approves it (pinLocked), so nobody at the address can
		// unpin it.
		c.stMu.Lock()
		c.askingAnew, c.candidate, c.approved = true, nil, false
		c.stMu.Unlock()
	case st.State == Removed:
		c.forgetKey()
	}
	c.stMu.Lock()
	c.left = false
	c.st.State, c.st.Error, c.st.Code, c.st.ExpiresAt = Asking, "", "", nil
	c.bumpLocked()
	c.restartLocked()
	st = c.statusLocked()
	c.stMu.Unlock()
	return st
}

// Follow follows a server, by its ID as announced on the network or by its
// address. The server the worker follows already keeps its key, read again
// from the worker's folder (the Mac app hands its worker over by writing
// it there); another server is asked anew, after the worker leaves the one
// it had: a key is for one server.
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
	if !c.joined.Load() {
		c.reload()
	}
	now := c.serverRef()
	if (choice.ID != "" && choice.ID == now.ID) || (choice.ID == "" && choice.Address == now.Address) {
		c.stMu.Lock()
		defer c.stMu.Unlock()
		left := c.left
		c.left, c.chosen = false, true
		if choice.Address != "" && choice.Address != c.server.Address {
			c.server.Address = choice.Address
			c.saveServerLocked()
		}
		if left || !c.joined.Load() {
			c.restartLocked()
		}
		return c.statusLocked(), nil
	}
	c.stMu.Lock()
	// A key the app handed over with no server it was approved by (the Mac
	// app's worker moving to the one that runs before login): tried on the
	// server named, and asked with only when that server doesn't know it.
	handed := now == (ServerRef{}) && c.own != nil
	c.stMu.Unlock()
	if !handed {
		if c.isApproved() && c.sharedKey() == "" {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			if !c.tellLeave(ctx) {
				c.log.Warn("worker could not tell the server it left: remove it on the server's Transcoding page", "server", now.Address)
			}
			cancel()
		}
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if handed {
		c.approved, c.unproven = true, true
	} else {
		c.forgetKeyLocked()
		c.forgetServerLocked()
	}
	for _, f := range c.st.Servers {
		if choice.ID != "" && f.ID == choice.ID && choice.Address == "" {
			choice.Address = f.Address
		}
	}
	// Chosen by the person, whose answer in setup says which version the
	// worker moves to (offeredVersionLocked).
	c.server, c.left, c.chosen = ServerRef{ID: choice.ID, Address: choice.Address}, false, true
	c.known, c.knownSet, c.pending = Settings{}, false, SettingsChange{}
	c.serverState, c.allowSoftware = "", false
	c.st.Error, c.st.Code, c.st.ExpiresAt = "", "", nil
	c.st.State = Finding
	c.bumpLocked()
	c.restartLocked()
	return c.statusLocked(), nil
}

// Leave takes the worker off its server: the server removes it, and
// revokes its key when the key is its own. The worker forgets the key and
// the server, also when the server can't be told (left_offline), and waits
// to be told which server to follow, without stopping, so that whatever
// started it doesn't start it again into the server it left.
func (c *Client) Leave(ctx context.Context) ControlStatus {
	told := c.tellLeave(ctx)
	if told {
		c.log.Info("worker left its server", "server", c.serverRef().Address)
	} else {
		c.log.Warn("worker left its server, which could not be told: remove it on the server's Transcoding page", "server", c.serverRef().Address)
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	c.forgetKeyLocked()
	c.forgetServerLocked()
	c.left = true
	c.known, c.knownSet, c.pending = Settings{}, false, SettingsChange{}
	c.serverState, c.allowSoftware = "", false
	c.st.State, c.st.Error, c.st.Code, c.st.ExpiresAt = Finding, "", "", nil
	if !told {
		c.st.Error = ErrLeftOffline
	}
	c.bumpLocked()
	c.restartLocked()
	// Read before the next attempt starts, which clears left_offline.
	return c.statusLocked()
}

// tellLeave asks the server to remove the worker: on its connection while
// it is joined, else proving itself with its own key. It reports whether
// the server took it, or has no such worker already; a worker with a
// shared key that isn't joined has nothing to tell.
func (c *Client) tellLeave(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if token := c.token.Load(); token != nil && c.joined.Load() {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.serverRef().Address+Prefix+"/remove", nil)
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+*token)
		res, err := c.http.Do(req)
		if err != nil {
			c.log.Warn("worker could not tell the server it leaves", "err", err)
			return false
		}
		_ = res.Body.Close()
		if res.StatusCode/100 == 2 {
			// The server dropped the connection: there is none to leave.
			c.joined.Store(false)
			return true
		}
	}
	c.stMu.Lock()
	own, server := c.own, c.server.Address
	c.stMu.Unlock()
	if own == nil {
		return c.sharedKey() != ""
	}
	if server == "" {
		return false
	}
	_, err := c.proved(ctx, Prefix+"/remove", joinRequest{MachineID: c.machineNow(), Name: c.Name(), Version: c.cfg.Version}, nil)
	switch {
	case err == nil, errors.Is(err, ErrRemoved), errors.Is(err, errUnknown):
		return true
	case errors.Is(err, ErrServerChanged):
		// Another server's key: nothing of this machine's to remove there.
		return true
	}
	c.log.Warn("worker could not tell the server it leaves", "err", err)
	return false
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

// restartLocked ends what the worker is doing, for Run to start again.
// Under stMu, with the change it is for, so that what is ending can't
// change the status, the server or the key after it (set).
func (c *Client) restartLocked() {
	if restart := c.restart.Load(); restart != nil {
		(*restart)()
	}
}
