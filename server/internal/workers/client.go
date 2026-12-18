package workers

import (
	"bytes"
	"context"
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

	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/playback"
)

// ClientConfig is how a worker runs.
type ClientConfig struct {
	// Server is the server's address, such as http://192.168.1.10:27587.
	Server  string
	Key     string
	Name    string
	Version string
	// Dir is the worker's folder: each run converts in a folder of its own
	// there, deleted once the run ends.
	Dir    string
	FFmpeg string
	// Caps are what the worker converts with (playback.DetectMachine), and
	// Max how many plays it converts at once (0: what its speed gives).
	Caps playback.Capabilities
	Max  int
	// Blocks are how runs read their library files (a few MB at a time
	// when zero).
	Blocks Blocks
	Log    *slog.Logger
}

// Client is a worker: it joins the server, and runs the runs it is ordered
// to until Run's context ends.
type Client struct {
	cfg    ClientConfig
	http   *http.Client
	log    *slog.Logger
	joined atomic.Bool

	mu   sync.Mutex
	jobs map[string]context.CancelFunc
	runs sync.WaitGroup

	// onSource, in tests, sees each run's source once the run is over.
	onSource func(*source)
}

// sendEvery is how often a run's new files are looked for and sent.
const sendEvery = 50 * time.Millisecond

// NewClient makes a worker.
func NewClient(cfg ClientConfig) *Client {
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
	return &Client{cfg: cfg, http: &http.Client{Transport: t}, log: log, jobs: map[string]context.CancelFunc{}}
}

// Joined reports whether the worker is joined to its server now.
func (c *Client) Joined() bool { return c.joined.Load() }

// Run joins the server and runs what it orders until ctx ends, joining
// again whenever the server forgets the worker. It returns when ctx ends,
// or when the server refuses the worker's key.
func (c *Client) Run(ctx context.Context) error {
	defer c.stopAll()
	wait := time.Second
	for {
		token, err := c.join(ctx)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errRefused):
			return err
		case err != nil:
			c.log.Warn("worker can't reach the server; trying again", "server", c.cfg.Server, "err", err, "in", wait)
			if !sleep(ctx, wait) {
				return ctx.Err()
			}
			wait = min(2*wait, 30*time.Second)
			continue
		}
		wait = time.Second
		c.joined.Store(true)
		c.log.Info("worker joined", "server", c.cfg.Server, "name", c.cfg.Name, "encoder", c.cfg.Caps.Encoder, "hwaccel", c.cfg.Caps.HWAccel)
		err = c.serve(ctx, token)
		c.joined.Store(false)
		// The server no longer knows this connection's runs.
		c.stopAll()
		if ctx.Err() != nil {
			return ctx.Err()
		}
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

func (c *Client) join(ctx context.Context) (string, error) {
	caps, err := playback.MarshalCapabilities(c.cfg.Caps)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(joinRequest{Key: c.cfg.Key, Name: c.cfg.Name, Version: c.cfg.Version, Capabilities: caps, Max: c.cfg.Max})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Server+Prefix+"/join", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", fmt.Errorf("%w (%s)", errRefused, replyText(res))
	case http.StatusNotFound:
		return "", errors.New("the server takes no workers: give it a workers key")
	default:
		return "", replyError(res)
	}
	var reply joinReply
	if err := json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(&reply); err != nil || reply.Token == "" {
		return "", fmt.Errorf("the server's answer to joining: %w", orElse(err, errors.New("no token")))
	}
	return reply.Token, nil
}

// orElse is err, or otherwise when err is nil.
func orElse(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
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
		case errors.Is(err, errForgotten), errors.Is(err, errRefused):
			return err
		case err != nil:
			if failures++; failures == 3 {
				return err
			}
			sleep(ctx, time.Second)
			continue
		}
		failures = 0
		for _, st := range o.Start {
			c.start(ctx, st)
		}
		for _, id := range o.Stop {
			c.stop(id)
		}
	}
	return ctx.Err()
}

func (c *Client) poll(ctx context.Context, token string) (orders, error) {
	ctx, cancel := context.WithTimeout(ctx, pollWait+15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.Server+Prefix+"/orders", nil)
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
	ctx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	if _, ok := c.jobs[o.Job]; ok {
		c.mu.Unlock()
		cancel()
		return
	}
	c.jobs[o.Job] = cancel
	c.runs.Add(1)
	c.mu.Unlock()
	go func() {
		defer c.runs.Done()
		defer func() {
			c.mu.Lock()
			delete(c.jobs, o.Job)
			c.mu.Unlock()
			cancel()
		}()
		tail, err := c.convert(ctx, o)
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
	defer cancel() // first, so that a report on its way stops
	sourceExt, sidecarExt := job.Inputs()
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
	// ffmpeg reads the picture subtitles and text subtitles in the file
	// from the same source.
	files := playback.Files{Source: src.URL, PictureSubtitles: src.URL, TextSubtitles: src.URL, Out: dir}
	if sidecarExt != "" {
		files.Sidecar = filepath.Join(dir, "sidecar"+sidecarExt)
		if err := c.download(ctx, o, "sidecar", files.Sidecar); err != nil {
			return "", err
		}
	}
	cmd := ffexec.Command(ctx, c.cfg.FFmpeg, job.Args(c.cfg.Caps, files)...)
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

// jobURL is one of a run's routes.
func (c *Client) jobURL(o startOrder, route string) string {
	return c.cfg.Server + Prefix + "/jobs/" + o.Job + "/" + route
}

// send sends size bytes of body to one of a run's routes.
func (c *Client) send(ctx context.Context, o startOrder, method, route string, body io.Reader, size int64) error {
	req, err := http.NewRequestWithContext(ctx, method, c.jobURL(o, route), body)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+o.Token)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return replyError(res)
	}
	return nil
}

// download copies one of a run's inputs to path.
func (c *Client) download(ctx context.Context, o startOrder, route, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.jobURL(o, route), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+o.Token)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the run's %s: %w", route, replyError(res))
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, maxSidecar))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// progress hands each of ffmpeg's -progress blocks to send, the latest
// only when send is behind.
type progress struct {
	buf    []byte
	blocks chan []byte
	done   chan struct{}
}

func newProgress(send func([]byte)) *progress {
	p := &progress{blocks: make(chan []byte, 1), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		for b := range p.blocks {
			send(b)
		}
	}()
	return p
}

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
		block := bytes.Clone(p.buf[:i+end+1])
		p.buf = p.buf[i+end+1:]
		select {
		case p.blocks <- block:
		default: // send is behind: the latest replaces the one waiting
			select {
			case <-p.blocks:
			default:
			}
			p.blocks <- block
		}
	}
	if len(p.buf) > maxReport {
		p.buf = p.buf[:0]
	}
	return len(b), nil
}

// close stops sending once ffmpeg has written its last.
func (p *progress) close() {
	close(p.blocks)
	<-p.done
}
