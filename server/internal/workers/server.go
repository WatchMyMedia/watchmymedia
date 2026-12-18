package workers

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
)

// Options are a Server's.
type Options struct {
	Keys    Keys
	Version string
	Log     *slog.Logger
	// Local reports whether a request comes from the local network: by
	// default netguard.OnLocalNetwork, which needs the guard's middleware
	// in front of the server.
	Local func(*http.Request) bool
	// LostAfter is how long a worker may go without asking for orders
	// before it is taken as gone (lostAfter when 0).
	LostAfter time.Duration
}

// Server is the server's side of its workers: the workers that joined,
// the runs they have, and the routes under Prefix. It places plays
// (Place) on the worker with the most free places, and on this server when
// none has one.
type Server struct {
	keys      Keys
	version   string
	log       *slog.Logger
	local     func(*http.Request) bool
	lostAfter time.Duration
	mux       *http.ServeMux

	mu      sync.Mutex
	workers map[string]*worker // by connection token
	jobs    map[string]*job    // by ID
}

// NewServer makes the server's side. Construct it only when workers may
// join: a server without one answers none of their routes.
func NewServer(o Options) *Server {
	s := &Server{keys: o.Keys, version: o.Version, log: o.Log, local: o.Local, lostAfter: cmp.Or(o.LostAfter, lostAfter),
		mux: http.NewServeMux(), workers: map[string]*worker{}, jobs: map[string]*job{}}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.local == nil {
		s.local = func(r *http.Request) bool { return netguard.OnLocalNetwork(r.Context()) }
	}
	s.mux.HandleFunc("POST "+Prefix+"/join", s.join)
	s.mux.HandleFunc("GET "+Prefix+"/orders", s.orders)
	s.mux.HandleFunc("GET "+Prefix+"/jobs/{id}/source", func(w http.ResponseWriter, r *http.Request) { s.input(w, r, false) })
	s.mux.HandleFunc("GET "+Prefix+"/jobs/{id}/sidecar", func(w http.ResponseWriter, r *http.Request) { s.input(w, r, true) })
	s.mux.HandleFunc("PUT "+Prefix+"/jobs/{id}/files/{name}", s.putFile)
	s.mux.HandleFunc("POST "+Prefix+"/jobs/{id}/progress", s.progress)
	s.mux.HandleFunc("POST "+Prefix+"/jobs/{id}/done", s.done)
	return s
}

// Front sends requests under Prefix to workers while the server has a
// workers key (on), and every other request, and those while it has none,
// to rest: a server without a key answers none of the workers' routes. on
// is read from memory (Keys.Any), never the database.
func Front(rest, workers http.Handler, on func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, Prefix+"/") && on() {
			workers.ServeHTTP(w, r)
			return
		}
		rest.ServeHTTP(w, r)
	})
}

// ServeHTTP answers the worker routes, from the local network only.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.local(r) {
		http.Error(w, "workers join from the local network only", http.StatusForbidden)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// Close forgets every worker, ending their runs.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, wk := range s.workers {
		s.dropLocked(wk, "the server is stopping")
	}
}

// WorkerInfo is a worker as the server knows it.
type WorkerInfo struct {
	Name, Version string
	Capabilities  playback.Capabilities
	// Limit is how many plays it converts at once, and Used how many
	// places on it are held.
	Limit, Used int
}

// Workers are the workers that joined, by name.
func (s *Server) Workers() []WorkerInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]WorkerInfo, 0, len(s.workers))
	for _, wk := range s.workers {
		out = append(out, WorkerInfo{Name: wk.name, Version: wk.version, Capabilities: wk.caps, Limit: wk.limit, Used: wk.used})
	}
	slices.SortFunc(out, func(a, b WorkerInfo) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Place holds a place for a play on the joined worker with the most free
// places, and nil, this server, when none has one.
func (s *Server) Place(context.Context) (*playback.Placement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *worker
	for _, wk := range s.workers {
		free := wk.limit - wk.used
		if free <= 0 {
			continue
		}
		if best == nil || free > best.limit-best.used || (free == best.limit-best.used && wk.name < best.name) {
			best = wk
		}
	}
	if best == nil {
		return nil, nil
	}
	best.used++
	return playback.NewPlacement(best, best.caps, func() {
		s.mu.Lock()
		best.used--
		s.mu.Unlock()
	}), nil
}

// worker is a worker that joined: a playback.Machine.
type worker struct {
	s             *Server
	token         string
	name, version string
	key           int64 // the key it joined with (ConfigKeyID: the configuration's)
	caps          playback.Capabilities
	limit         int
	// The rest is under s.mu: the places held on it, the orders it has not
	// fetched, what is closed when there are some, its requests for orders
	// being held, the timer that takes it as gone, and what is closed then.
	used    int
	pending orders
	wake    chan struct{}
	polls   int
	lost    *time.Timer
	gone    chan struct{}
	dropped bool
}

func (wk *worker) Name() string { return wk.name }

// queueLocked gives the worker orders, waking a request that waits for some.
func (wk *worker) queueLocked(o orders) {
	wk.pending.Start = append(wk.pending.Start, o.Start...)
	wk.pending.Stop = append(wk.pending.Stop, o.Stop...)
	close(wk.wake)
	wk.wake = make(chan struct{})
}

// dropLocked forgets wk: its runs end, and its places are given back as
// their sessions end.
func (s *Server) dropLocked(wk *worker, why string) {
	if wk.dropped {
		return
	}
	wk.dropped = true
	wk.lost.Stop()
	close(wk.gone)
	delete(s.workers, wk.token)
	s.log.Info("worker left", "worker", wk.name, "reason", why)
}

func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	var req joinRequest
	if !readJSON(w, r, maxJoin, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	keyID, ok := s.keys.Admit(req.Key)
	if !ok {
		s.log.Warn("worker refused: not a key this server takes", "worker", name, "from", netguard.ClientIP(r.Context()))
		http.Error(w, "not a key this server takes", http.StatusUnauthorized)
		return
	}
	if err := config.CheckWorkerName(name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	caps, err := playback.UnmarshalCapabilities(req.Capabilities)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	limit := req.Max
	if limit <= 0 {
		limit = playback.ConversionLimit(caps)
	}
	wk := &worker{s: s, token: newToken(), name: name, key: keyID, version: req.Version, caps: caps, limit: limit,
		wake: make(chan struct{}), gone: make(chan struct{})}
	s.mu.Lock()
	for _, old := range s.workers {
		if old.name == name {
			s.dropLocked(old, "it joined again")
		}
	}
	s.workers[wk.token] = wk
	wk.lost = time.AfterFunc(s.lostAfter, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if wk.polls == 0 {
			s.dropLocked(wk, "it stopped asking for orders")
		}
	})
	s.mu.Unlock()
	// A worker of another version joins too for now: a run it can't read
	// whole it refuses (playback.UnmarshalJob).
	if err := s.keys.Used(r.Context(), keyID); err != nil {
		s.log.Warn("could not note when a workers key was last used", "err", err)
	}
	s.log.Info("worker joined", "worker", name, "version", req.Version, "server_version", s.version, "encoder", caps.Encoder, "hwaccel", caps.HWAccel,
		"plays", limit, "from", netguard.ClientIP(r.Context()))
	_ = writeJSON(w, joinReply{Token: wk.token})
}

// workerFor is the worker whose connection token r carries, or nil.
func (s *Server) workerFor(r *http.Request) *worker {
	token := bearer(r)
	if token == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.workers[token]
}

func (s *Server) orders(w http.ResponseWriter, r *http.Request) {
	wk := s.workerFor(r)
	if wk == nil {
		http.Error(w, "join first", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	wk.polls++
	wk.lost.Stop()
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if wk.polls--; wk.polls == 0 && !wk.dropped {
			wk.lost.Reset(s.lostAfter)
		}
		s.mu.Unlock()
	}()
	held := time.NewTimer(pollWait)
	defer held.Stop()
	for {
		s.mu.Lock()
		o, wake := wk.pending, wk.wake
		wk.pending = orders{}
		s.mu.Unlock()
		if !o.empty() {
			if err := writeJSON(w, o); err != nil {
				s.mu.Lock()
				wk.queueLocked(o) // for its next request
				s.mu.Unlock()
			}
			return
		}
		select {
		case <-wake:
		case <-wk.gone:
			http.Error(w, "join again", http.StatusUnauthorized)
			return
		case <-held.C:
			_ = writeJSON(w, orders{})
			return
		case <-r.Context().Done():
			return
		}
	}
}

// Run starts a run on the worker: it is ordered to, and its files arrive
// through the job routes until the Process's Wait returns.
func (wk *worker) Run(ctx context.Context, pj playback.Job) (playback.Process, error) {
	run, err := playback.MarshalJob(pj)
	if err != nil {
		return nil, err
	}
	files := pj.Files()
	j := &job{s: wk.s, w: wk, id: newToken()[:jobIDLength], token: newToken(), name: pj.Name(), dir: pj.Dir, source: files.Source, sidecar: files.Sidecar,
		progress: pj.Progress, runCtx: ctx, finished: make(chan struct{})}
	j.ctx, j.cancel = context.WithCancel(context.Background())
	s := wk.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if wk.dropped {
		j.cancel()
		return nil, fmt.Errorf("worker %s is gone", wk.name)
	}
	s.jobs[j.id] = j
	wk.queueLocked(orders{Start: []startOrder{{Job: j.id, Token: j.token, Run: run}}})
	return j, nil
}

// job is a run on a worker, as the server sees it: a playback.Process.
type job struct {
	s               *Server
	w               *worker
	id, token, name string
	dir             string
	source, sidecar string // the files it reads, on this server
	runCtx          context.Context
	ctx             context.Context // ends with the job: its requests in flight stop
	cancel          context.CancelFunc
	finished        chan struct{} // closed by the worker's done report
	once            sync.Once
	report          doneReport
	mu              sync.Mutex // the rest
	progress        io.Writer
	closed          bool
	requests        sync.WaitGroup // job requests in flight, which Wait waits for
}

func (j *job) Wait() error {
	var err error
	select {
	case <-j.finished:
		if j.report.Error != "" {
			err = fmt.Errorf("on %s: %s", j.w.name, j.report.Error)
		}
	case <-j.w.gone:
		err = fmt.Errorf("worker %s is gone", j.w.name)
	case <-j.runCtx.Done():
		if j.stop() {
			t := time.NewTimer(stopWait)
			select {
			case <-j.finished:
			case <-j.w.gone:
			case <-t.C:
			}
			t.Stop()
		}
		err = j.runCtx.Err()
	}
	j.close()
	return err
}

func (j *job) Tail() string {
	select {
	case <-j.finished:
		return j.report.Tail
	default:
		return ""
	}
}

// stop orders the worker to stop the run, and reports whether it may have
// started it: a start it hasn't fetched is taken back.
func (j *job) stop() bool {
	s := j.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.w.dropped {
		return false
	}
	if i := slices.IndexFunc(j.w.pending.Start, func(o startOrder) bool { return o.Job == j.id }); i >= 0 {
		j.w.pending.Start = slices.Delete(j.w.pending.Start, i, i+1)
		return false
	}
	j.w.queueLocked(orders{Stop: []string{j.id}})
	return true
}

// close ends the job: its routes refuse it from now on, and once the
// requests in flight are over nothing more is written to its folder.
func (j *job) close() {
	j.s.mu.Lock()
	delete(j.s.jobs, j.id)
	j.s.mu.Unlock()
	j.mu.Lock()
	j.closed = true
	j.mu.Unlock()
	j.cancel()
	j.requests.Wait()
}

// begin counts a request for the job in, false once it is closed; end it
// with requests.Done.
func (j *job) begin() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return false
	}
	j.requests.Add(1)
	return true
}

// jobFor is the job r names when r carries its token; otherwise it
// answers r and returns nil.
func (s *Server) jobFor(w http.ResponseWriter, r *http.Request) *job {
	s.mu.Lock()
	j := s.jobs[r.PathValue("id")]
	s.mu.Unlock()
	if j == nil || subtle.ConstantTimeCompare([]byte(bearer(r)), []byte(j.token)) != 1 {
		http.Error(w, "not a run this token is for", http.StatusUnauthorized)
		return nil
	}
	if !j.begin() {
		http.Error(w, "the run is over", http.StatusGone)
		return nil
	}
	return j
}

// input serves the run's library file, or the subtitle file it burns in.
func (s *Server) input(w http.ResponseWriter, r *http.Request, sidecar bool) {
	j := s.jobFor(w, r)
	if j == nil {
		return
	}
	defer j.requests.Done()
	path := j.source
	if sidecar {
		path = j.sidecar
	}
	if path == "" {
		http.NotFound(w, r)
		return
	}
	// The path is the one this server's own ffmpeg would open.
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "the file can't be read", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "the file can't be read", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", info.ModTime(), &whileOpen{ctx: j.ctx, f: f})
}

// whileOpen reads f until ctx ends.
type whileOpen struct {
	ctx context.Context
	f   *os.File
}

func (o *whileOpen) Read(p []byte) (int, error) {
	if err := o.ctx.Err(); err != nil {
		return 0, err
	}
	return o.f.Read(p)
}

func (o *whileOpen) Seek(offset int64, whence int) (int64, error) { return o.f.Seek(offset, whence) }

// fileLimit is the most a run's file called name may be, 0 when the run
// writes no such file: its init segment, its pieces (r3-00012.m4s) and its
// playlist.
func (j *job) fileLimit(name string) int64 {
	switch rest, ok := strings.CutPrefix(name, j.name); {
	case !ok:
		return 0
	case rest == "-init.mp4":
		return maxInit
	case rest == ".m3u8":
		return maxPlaylist
	default:
		digits, ok := strings.CutPrefix(rest, "-")
		if !ok {
			return 0
		}
		if digits, ok = strings.CutSuffix(digits, ".m4s"); !ok || len(digits) < 5 || strings.Trim(digits, "0123456789") != "" {
			return 0
		}
		return maxPiece
	}
}

func (s *Server) putFile(w http.ResponseWriter, r *http.Request) {
	j := s.jobFor(w, r)
	if j == nil {
		return
	}
	defer j.requests.Done()
	name := r.PathValue("name")
	limit := j.fileLimit(name)
	if limit == 0 {
		http.Error(w, "not one of the run's files", http.StatusForbidden)
		return
	}
	if r.ContentLength > limit {
		http.Error(w, "too big", http.StatusRequestEntityTooLarge)
		return
	}
	// A run that ends stops its uploads at once.
	stop := context.AfterFunc(j.ctx, func() { _ = http.NewResponseController(w).SetReadDeadline(time.Now()) })
	defer stop()
	err := writeWhole(filepath.Join(j.dir, name), http.MaxBytesReader(w, r.Body, limit))
	var tooBig *http.MaxBytesError
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case j.ctx.Err() != nil:
		http.Error(w, "the run is over", http.StatusGone)
	case errors.As(err, &tooBig):
		http.Error(w, "too big", http.StatusRequestEntityTooLarge)
	default:
		s.log.Warn("worker's file not written", "worker", j.w.name, "file", name, "err", err)
		http.Error(w, "not written", http.StatusInternalServerError)
	}
}

// writeWhole writes body to path whole: to a temporary file beside it,
// renamed to path once all of it is there, and removed otherwise. path is
// in a session's folder, named as one of its run's files (fileLimit).
func writeWhole(path string, body io.Reader) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // G703: one of the run's own names (fileLimit)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path) //nolint:gosec // G703: one of the run's own names (fileLimit)
	}
	if err != nil {
		_ = os.Remove(tmp) //nolint:gosec // G703: one of the run's own names (fileLimit)
	}
	return err
}

func (s *Server) progress(w http.ResponseWriter, r *http.Request) {
	j := s.jobFor(w, r)
	if j == nil {
		return
	}
	defer j.requests.Done()
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxReport))
	if err != nil {
		http.Error(w, "too big", http.StatusRequestEntityTooLarge)
		return
	}
	j.mu.Lock()
	if j.progress != nil {
		_, _ = j.progress.Write(b)
	}
	j.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) done(w http.ResponseWriter, r *http.Request) {
	j := s.jobFor(w, r)
	if j == nil {
		return
	}
	defer j.requests.Done()
	var rep doneReport
	if !readJSON(w, r, maxReport, &rep) {
		return
	}
	j.once.Do(func() {
		j.report = rep
		close(j.finished)
	})
	w.WriteHeader(http.StatusNoContent)
}

// newToken is 32 random bytes in hex.
func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
