package workers

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/replace"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/workers/floor"
)

// Options are a Server's.
type Options struct {
	// Keys are the keys workers join with, and Queries where the server
	// keeps the workers that joined and what an admin set for each. Its
	// Placement is kept in Settings.
	Keys     *Keyring
	Queries  *db.Queries
	Settings *settings.Store
	Version  string
	Log      *slog.Logger
	// Local reports whether a request comes from the local network: by
	// default netguard.OnLocalNetwork, which needs the guard's middleware
	// in front of the server.
	Local func(*http.Request) bool
	// LostAfter is how long a worker may go without asking for orders
	// before it is taken as gone (lostAfter when 0).
	LostAfter time.Duration
	// Folders are the libraries' folders, which a worker proves it has
	// before reading their files itself; nil takes each file's own folder.
	// It is read at most once a minute, while workers start runs.
	Folders func(context.Context) ([]string, error)
	// Subtitles extract a text track burned in on a worker from the file,
	// for it to read that rather than the whole file a second time; nil
	// has the worker read the track from the file.
	Subtitles *playback.Subtitles
	// Placement, when set, is the configuration's (workers.placement): it
	// wins over the admin's, which SetPlacement then refuses to change.
	Placement Placement
	// Bus, when set, has ChangedEvent published on it when the machines
	// asking to join change, or a worker joins or leaves.
	Bus *events.Bus
}

// Server is the server's side of its workers: the workers that joined,
// the runs they have, and the routes under Prefix. It places plays
// (Place) on the workers that take them, and on this server when none
// does. Until a worker joins it runs nothing: no goroutine, no timer.
type Server struct {
	keys      *Keyring
	q         *db.Queries
	settings  *settings.Store
	placement atomic.Pointer[Placement]
	// configured is set when the placement is the configuration's.
	configured bool
	// id is the server's ID (settings.ServerID), which workers follow it
	// by; "" without Settings.
	id      string
	version string
	log     *slog.Logger
	// outside is for what a machine nobody approved can have logged as often
	// as it asks (logline.Scope).
	outside   *slog.Logger
	local     func(*http.Request) bool
	lostAfter time.Duration
	mux       *http.ServeMux
	now       func() time.Time
	wrong     perAddress
	// asked counts asks to join from each address (asksPerAddress in
	// askWindow).
	asked     perAddress
	folders   func(context.Context) ([]string, error)
	subtitles *playback.Subtitles
	bus       *events.Bus
	// bg is what the server does in the background, which Close waits
	// for.
	bg background
	// asks are the machines asking to join, in memory only, and the
	// holds on those turned away, kept in the settings too (saveHolds,
	// one save at a time); hellos the joins begun, joinHellosPerAddress
	// an address group at most.
	asks       asks
	holdsSaved sync.Mutex
	// changing is held for each change to a worker's own settings, so the
	// machine's doesn't undo an admin's made at the same time
	// (takeChange). Taken before asks.names.
	changing sync.Mutex
	hellos   hellos
	// asking are the hellos of machines the server doesn't know, which
	// the asks that follow name: each ask is taken once, from the address
	// that said the hello, within helloFor, so no one who saw it can send
	// it again (askMessage).
	asking hellos
	// ident is the server's own key pair (identity), name its name as
	// workers are told it (noteName).
	ident   atomic.Pointer[ed25519.PrivateKey]
	identMu sync.Mutex
	name    atomic.Pointer[string]

	// roots are the libraries' folders, read at rootsAt.
	rootsMu sync.Mutex
	roots   []string
	rootsAt time.Time

	mu      sync.Mutex
	workers map[string]*worker // by connection token
	jobs    map[string]*job    // by ID
}

// NewServer makes the server's side. It answers the worker routes only
// behind Front, while the server has a key. It reads the admin's
// Placement once, here.
func NewServer(ctx context.Context, o Options) (*Server, error) {
	s := &Server{asked: perAddress{limit: asksPerAddress, window: askWindow}, asking: hellos{perGroup: asksPerAddress}, hellos: hellos{perGroup: joinHellosPerAddress}, keys: o.Keys, q: o.Queries, settings: o.Settings, version: o.Version, log: o.Log, local: o.Local, lostAfter: cmp.Or(o.LostAfter, lostAfter),
		folders: o.Folders, subtitles: o.Subtitles, bus: o.Bus, mux: http.NewServeMux(), now: time.Now, workers: map[string]*worker{}, jobs: map[string]*job{}}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.outside = logline.In(s.log, logline.Scope{Part: logline.Workers, Outside: true})
	if s.keys == nil {
		s.keys = noKeys()
	}
	how := WorkersFirst
	if o.Placement != "" {
		if err := o.Placement.Valid(); err != nil {
			return nil, err
		}
		how, s.configured = o.Placement, true
	} else if s.settings != nil {
		v, err := s.settings.Get(ctx, settings.KeyWorkersPlacement, string(WorkersFirst))
		if err != nil {
			return nil, err
		}
		if p := Placement(v); p.Valid() == nil {
			how = p
		}
	}
	s.placement.Store(&how)
	if s.settings != nil {
		id, err := s.settings.ServerID(ctx)
		if err != nil {
			return nil, err
		}
		s.id = id
		if err := s.loadHolds(ctx); err != nil {
			return nil, err
		}
	}
	// Its key pair, made the first time, as its ID is: the lines that
	// start a worker give its public half, and nothing reads it again.
	if _, err := s.identity(ctx); err != nil {
		return nil, err
	}
	if s.local == nil {
		s.local = func(r *http.Request) bool { return netguard.OnLocalNetwork(r.Context()) }
	}
	s.mux.HandleFunc("POST "+askPath, s.ask)
	s.mux.HandleFunc("GET "+askPath+"/{id}", s.answer)
	s.mux.HandleFunc("DELETE "+askPath+"/{id}", s.withdraw)
	s.mux.HandleFunc("POST "+askPath+"/{id}/redeem", s.redeem)
	s.mux.HandleFunc("POST "+helloPath, s.sayHello)
	s.mux.HandleFunc("POST "+Prefix+"/settings", s.workerSettings)
	s.mux.HandleFunc("POST "+Prefix+"/join", s.join)
	s.mux.HandleFunc("GET "+Prefix+"/orders", s.orders)
	s.mux.HandleFunc("POST "+Prefix+"/drain", s.drain)
	s.mux.HandleFunc("POST "+Prefix+"/leave", s.leave)
	s.mux.HandleFunc("POST "+Prefix+"/remove", s.remove)
	s.mux.HandleFunc("POST "+Prefix+"/capabilities", s.tested)
	s.mux.HandleFunc("GET "+Prefix+"/jobs/{id}/source", s.input(func(_ context.Context, j *job) (string, error) { return j.source, nil }))
	s.mux.HandleFunc("GET "+Prefix+"/jobs/{id}/sidecar", s.input(func(_ context.Context, j *job) (string, error) { return j.sidecar, nil }))
	s.mux.HandleFunc("GET "+Prefix+"/jobs/{id}/subtitles", s.input(s.burnIn))
	s.mux.HandleFunc("POST "+Prefix+"/jobs/{id}/direct", s.direct)
	s.mux.HandleFunc("PUT "+Prefix+"/jobs/{id}/files/{name}", s.putFile)
	s.mux.HandleFunc("POST "+Prefix+"/jobs/{id}/progress", s.progress)
	s.mux.HandleFunc("POST "+Prefix+"/jobs/{id}/log", s.runLog)
	s.mux.HandleFunc("POST "+Prefix+"/jobs/{id}/done", s.done)
	return s, nil
}

// Front sends requests under Prefix to workers while the server has a
// workers key (on), and every other request, and those while it has none,
// to rest: a server without a key answers none of the workers' routes but
// asking to join and saying hello (always), which is how a server gets its
// first and a removed machine is told. on is read from memory
// (Keyring.Any), never the database.
func Front(rest, workers http.Handler, on func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path; strings.HasPrefix(p, Prefix+"/") && (on() || always(p)) {
			workers.ServeHTTP(w, r)
			return
		}
		rest.ServeHTTP(w, r)
	})
}

// always reports whether path is a route a machine with no key uses, which
// a server answers with no key of its own.
func always(path string) bool {
	return path == askPath || strings.HasPrefix(path, askPath+"/") || path == helloPath
}

// ServeHTTP answers the worker routes, from the local network only, and
// never to a web page: no worker sends an Origin, and a browser always
// does on the requests a page could make here.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" {
		http.Error(w, "workers' routes are not for web pages", http.StatusForbidden)
		return
	}
	if !s.local(r) {
		why := askRefusal{Error: refusedNotLocal, Message: "workers join from the local network only"}
		if info, ok := netguard.From(r.Context()); ok && info.Relay().IsValid() {
			why = askRefusal{Error: refusedProxied, Message: "this address reaches the server through a proxy, which hides where a worker is: choose the server's own address on the local network"}
		}
		if always(r.URL.Path) {
			refuseAsk(w, http.StatusForbidden, why)
			return
		}
		http.Error(w, why.Message, http.StatusForbidden)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// Close forgets every worker, ending their runs, and returns once what
// the server does in the background has ended (each worker's record
// saying when it left, a request's sign-ins told how it ended), so
// nothing it does touches the database after; it starts no more of it.
func (s *Server) Close() {
	s.mu.Lock()
	for _, wk := range s.workers {
		s.dropLocked(wk, leftStopping)
	}
	s.mu.Unlock()
	s.bg.close()
}

// background is what a server does off its requests' paths, which Close
// waits for.
type background struct {
	mu     sync.Mutex
	closed bool
	runs   sync.WaitGroup
}

// do runs f in a goroutine of its own, unless the server is closed, and
// says whether it did.
func (b *background) do(f func()) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	b.runs.Go(f)
	return true
}

// close starts nothing more and waits for what runs.
func (b *background) close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	b.runs.Wait()
}

// Place holds a place for a play where the admin's Placement puts it: on
// this server (nil) or on a worker that takes plays. Among workers, one
// whose kind gives the device more of what it asked for (Play.Rank) comes
// first, then the one with the most of its limit free. With workers only
// and no worker to take the play, it is refused as a full server refuses
// one (playback.ErrTooManySessions). Without a key, or with no worker
// joined while workers may not be the only ones, it answers at once.
func (s *Server) Place(_ context.Context, play playback.Play) (*playback.Placement, error) {
	how := s.Placement()
	if !s.keys.Any() {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.workers) == 0 && how != WorkersOnly {
		return nil, nil
	}
	if how == ServerFirst && play.From == nil && play.Here != nil && play.Here() {
		return nil, nil
	}
	if wk := s.bestLocked(play, false); wk != nil {
		return s.holdLocked(wk), nil
	}
	if how == WorkersOnly {
		// One whose GPU rests may still take it, which a refusal can't.
		if wk := s.bestLocked(play, true); wk != nil {
			return s.holdLocked(wk), nil
		}
		return nil, fmt.Errorf("%w: no worker can take the play", playback.ErrTooManySessions)
	}
	return nil, nil
}

// bestLocked is the worker that takes play best, nil when none can. Each
// kind of worker is ranked once. One whose GPU rests counts only with
// resting set.
func (s *Server) bestLocked(play playback.Play, resting bool) *worker {
	ranks := map[playback.Kind]int{}
	rank := func(wk *worker) int {
		if play.Rank == nil {
			return 0
		}
		k := wk.caps.Kind()
		r, ok := ranks[k]
		if !ok {
			r = play.Rank(wk.caps)
			ranks[k] = r
		}
		return r
	}
	var best *worker
	bestRank := 0
	for _, wk := range s.workers {
		if wk == play.From || slices.Contains(play.Avoid, playback.Machine(wk)) || !wk.takesPlaysLocked() || (!resting && wk.rest.Resting()) {
			continue
		}
		r := rank(wk)
		if r < 0 {
			continue
		}
		if best == nil || r > bestRank || (r == bestRank && freerThan(wk, best)) {
			best, bestRank = wk, r
		}
	}
	return best
}

// freerThan reports whether a has more of its limit free than b, or as
// much and more places free, or as many and comes first by name.
func freerThan(a, b *worker) bool {
	x, y := a.free()*b.limit, b.free()*a.limit // a.free/a.limit against b's
	switch {
	case x != y:
		return x > y
	case a.free() != b.free():
		return a.free() > b.free()
	}
	return a.Name() < b.Name()
}

// holdLocked holds a place on wk for a play.
func (s *Server) holdLocked(wk *worker) *playback.Placement {
	wk.used++
	return playback.NewPlacement(wk, wk.caps, func() {
		s.mu.Lock()
		wk.used--
		s.mu.Unlock()
	})
}

// worker is a worker that joined: a playback.Machine.
type worker struct {
	s       *Server
	token   string
	name    atomic.Pointer[string] // what it goes by: an admin may rename it while it is joined
	version string
	key     int64  // the key it joined with (ConfigKeyID: the configuration's)
	addr    string // the address it joined from, for the admin
	// ownKey is set when it joined with a key of its own, made when an
	// admin approved it. duplicateFrom is the address of another copy of
	// that key the server refused while this one was joined, at
	// duplicateAt (under s.mu).
	ownKey        bool
	duplicateFrom string
	duplicateAt   time.Time
	// contestFrom is an address the key joined from while this copy held
	// a request for orders, first at contestAt; polledAt is when this copy
	// last asked for orders (under s.mu). Together they tell a copy still
	// there from a request left over from before the machine's address
	// changed (duplicate).
	contestFrom         string
	contestAt, polledAt time.Time
	// The rest is under s.mu: what it converts with and how many plays at
	// once (its own Max, else what its speed gives, unless the admin set a
	// limit), what the admin set for it, the places held on it and the runs
	// it has, the orders it has not fetched, what is closed when there are
	// some, its requests for orders being held, the timer that takes it as
	// gone, and what is closed then.
	caps     playback.Capabilities
	rest     playback.Rest // its GPU's failures, under a lock of its own
	ownMax   int
	limit    int
	settings workerSettings
	// told are the settings an admin changed that the worker hasn't been
	// sent yet: its own change to one of them, made at the same time, is
	// not taken.
	told unsent
	// draining is set once it said it is stopping, testing while it tests
	// what it converts with again.
	draining, testing bool
	used, runs        int
	seen              time.Time // when its record last said it was seen
	pending           orders
	wake              chan struct{}
	polls             int
	lost              *time.Timer
	gone              chan struct{}
	dropped           bool
	// reads are how it reads each library folder's files, by folder, as
	// this connection found. folders are the library folder of each
	// playback session's file it was offered, by session, so how it reads
	// a play's file is known between its runs; at most maxFolders.
	reads   map[string]FolderRead
	folders map[string]string
}

// maxFolders is the most sessions a worker's folders remembers: past it,
// they are forgotten and learnt again from the next runs.
const maxFolders = 256

func (wk *worker) Name() string { return *wk.name.Load() }

// Leaving reports whether the plays on wk should move their next runs to
// another machine, and whether they must: it is gone or stopping. One that
// is paused, testing, or no longer of a state to take plays keeps them when
// no other machine can.
func (wk *worker) Leaving() (leave, must bool) {
	wk.s.mu.Lock()
	defer wk.s.mu.Unlock()
	if wk.dropped || wk.draining {
		return true, true
	}
	return wk.state() != StateReady, false
}

// Rest is the record of its GPU's failures: while it rests, no new play is
// placed on it.
func (wk *worker) Rest() *playback.Rest { return &wk.rest }

// free is how many more plays it may take.
func (wk *worker) free() int { return wk.limit - wk.used }

// software reports whether caps convert on the processor: no GPU.
func software(caps playback.Capabilities) bool {
	return caps.HWAccel == "" || caps.HWAccel == "software"
}

// takesPlaysLocked reports whether wk takes a new play now: it is of the
// server's version, not testing, stopping or paused, converts on a GPU
// unless the admin allowed it not to, and has room.
func (wk *worker) takesPlaysLocked() bool {
	return wk.state() == StateReady && wk.free() > 0
}

// state is what wk is doing, as the admin sees it.
func (wk *worker) state() State {
	switch {
	case wk.dropped:
		return StateNotAnswering
	case wk.draining:
		return StateDraining
	case !floor.Same(wk.version, wk.s.version):
		return StateNeedsUpdate
	case wk.testing:
		return StateTesting
	case wk.settings.paused:
		return StatePaused
	case software(wk.caps) && !wk.settings.allowSoftware:
		return StateNoGPU
	}
	return StateReady
}

// limitFor is how many plays at once a worker converts: the admin's limit
// for it, else its own Max, else what its speed gives.
func limitFor(caps playback.Capabilities, ownMax int, set *int) int {
	switch {
	case set != nil:
		return max(*set, 0)
	case ownMax > 0:
		return ownMax
	}
	return playback.ConversionLimit(caps)
}

// queueLocked gives the worker orders, waking a request that waits for some.
func (wk *worker) queueLocked(o orders) {
	wk.pending.Start = append(wk.pending.Start, o.Start...)
	wk.pending.Stop = append(wk.pending.Stop, o.Stop...)
	wk.pending.Test = wk.pending.Test || o.Test
	wk.pending.changed = wk.pending.changed || o.changed
	close(wk.wake)
	wk.wake = make(chan struct{})
}

// Why a worker leaves when this server or its admin has it go.
const (
	leftStopping = "the server is stopping"
	leftToRejoin = "it joined again"
	leftRemoved  = "an admin removed it"
	leftRevoked  = "its key was revoked"
)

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
	line := []any{"worker", wk.Name(), "reason", why}
	switch why {
	case leftStopping, leftToRejoin, leftRemoved, leftRevoked:
	default:
		line = append(line, logline.CodeKey, logline.CodeWorkerLeft)
	}
	s.log.Info("worker left", line...)
	s.changed()
	// Its record notes it was seen only every few minutes while joined; it
	// says when it left, for the admin's "last heard".
	name, at := wk.Name(), s.now()
	s.bg.do(func() { s.seen(context.Background(), name, at) })
}

func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	from := clientAddr(r)
	if wait := s.wrong.wait(from, s.now()); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Round(time.Second)/time.Second)))
		http.Error(w, "too many wrong keys from this address; try again later", http.StatusTooManyRequests)
		return
	}
	var req joinRequest
	if !readJSON(w, r, maxJoin, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	var keyID int64
	var h *hello
	machine, machineID := "", cleanMachineID(req.MachineID)
	switch {
	case req.Hello != "":
		if h = s.helloFrom(r.Context(), w, req, from, s.now()); h == nil {
			return
		}
		keyID = h.keyID
		if h.own {
			// An admin may rename or remove the machine between its hello
			// and its join: its name is read as it joins, with renaming
			// held off until it is listed under that name.
			s.asks.names.Lock()
			defer s.asks.names.Unlock()
			id, now, ok := s.keys.Own(h.public)
			if !ok || id != keyID {
				s.refuseRemoved(r.Context(), w, h)
				return
			}
			machine, machineID = now, s.keys.MachineID(keyID)
		}
	case req.Key != "" && !floor.Same(req.Version, s.version):
		// A worker from before joins proved both ways sends a shared key
		// itself. It is listed, so the admin sees it needs updating, but
		// as a worker of another version it takes no plays.
		id, bind, ok := s.keys.Admit(req.Key)
		if !ok {
			s.wrong.add(from, s.now())
			s.outside.Warn("worker refused: not a key this server takes", "worker", name, "from", from)
			http.Error(w, "not a key this server takes", http.StatusUnauthorized)
			return
		}
		// A key made before keys stood for key pairs is bound, by whoever
		// holds it, to the key pair it stands for, whenever it comes.
		if bind != nil && !s.bind(r.Context(), w, id, s.keys.Name(id), bind, from) {
			return
		}
		keyID = id
	default:
		http.Error(w, "say hello first", http.StatusBadRequest)
		return
	}
	s.wrong.forget(from)
	// A machine's own key joins as the worker it belongs to, which an
	// admin may have renamed while the machine was away: the server's name
	// wins, and the reply tells the machine. A shared key can't take that
	// name.
	if machine != "" {
		name = machine
	} else if s.keys.Owned(name) {
		refuseAsk(w, http.StatusConflict, askRefusal{Error: refusedNameTaken, Message: fmt.Sprintf("a machine with its own key is the worker called %s: give this one another name", name)})
		return
	}
	if err := config.CheckWorkerName(name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if machine != "" {
		other, wait := s.duplicate(keyID, from)
		switch {
		case other != "":
			s.outside.Warn("worker refused: its key is joined from another address", "worker", logline.Own(name), "from", from, "joined_from", other)
			refuseAsk(w, http.StatusConflict, askRefusal{Error: refusedDuplicate, DuplicateFrom: other,
				Message: fmt.Sprintf("another copy of this machine is joined as %s from %s: remove one of them on the server", name, other)})
			return
		case wait > 0:
			refuseAsk(w, http.StatusConflict, askRefusal{Error: refusedWait, RetryAfter: seconds(wait),
				Message: "this machine was joined from another address a moment ago: the server waits to see whether that copy is still there"})
			return
		}
	}
	s.noteName(r.Context())
	caps, err := playback.UnmarshalCapabilities(req.Capabilities)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// What the admin set for the worker is kept by its name, so a machine
	// taking its place under the name (a replaced pod) keeps it.
	now := s.now()
	rec, err := s.record(r.Context(), name, keyID, machineID, req, now)
	if err != nil {
		s.log.Error("worker's record not kept", "worker", name, "err", err)
		http.Error(w, "the server could not keep the worker's record", http.StatusInternalServerError)
		return
	}
	set := settingsOf(rec)
	wk := &worker{s: s, token: newToken(), key: keyID, ownKey: machine != "", addr: from, version: req.Version, caps: caps, ownMax: req.Max,
		limit: limitFor(caps, req.Max, set.maxPlays), settings: set, seen: now, wake: make(chan struct{}), gone: make(chan struct{}),
		reads: map[string]FolderRead{}, folders: map[string]string{}}
	wk.name.Store(&name)
	s.mu.Lock()
	// Revoking a key drops its workers under s.mu after it revokes it: a
	// key revoked while this join was under way is seen here, or its
	// worker is dropped once listed.
	if !s.keys.Live(keyID) {
		s.mu.Unlock()
		if h != nil && h.own {
			s.refuseRemoved(r.Context(), w, h)
		} else {
			http.Error(w, "not a key this server takes", http.StatusUnauthorized)
		}
		return
	}
	for _, old := range s.workers {
		if old.Name() == name {
			s.dropLocked(old, leftToRejoin)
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
	state, sent, allow := wk.state(), wk.sentLocked(), wk.settings.allowSoftware
	s.mu.Unlock()
	s.changed()
	// A worker of another version joins and is listed, so the admin sees it
	// needs updating, but takes no plays: a run's form may differ between
	// versions.
	s.log.Info("worker joined", "worker", name, "version", req.Version, "server_version", s.version, "encoder", caps.Encoder, "hwaccel", caps.HWAccel,
		"plays", wk.limit, "state", state, "from", from)
	_ = writeJSON(w, joinReply{Token: wk.token, Settings: &sent, Version: s.version, Server: s.info(nil), State: state, AllowSoftware: allow})
}

// contestFor is how long a join from another address waits to see whether
// the copy of its key joined before still asks for orders: one request's
// length, and a little.
const contestFor = pollWait + 5*time.Second

// duplicate reports whether the own key keyID is joined from another
// address than from and still asks for orders: a copy of the machine's
// key (a Keychain moved to a new Mac, a PC in app and service mode at
// once). The worker joined first keeps its place, and its page says where
// the copy is (duplicateFrom). It returns the joined one's address, ""
// when there is none.
//
// A machine whose address changed joins from the new one while its last
// request for orders, from the old, may still be held for up to pollWait.
// So the first join from another address waits (wait) to see whether the
// joined copy asks for orders again: one that does is a copy still there,
// and one that doesn't in contestFor was the machine itself, whose place
// the join then takes.
func (s *Server) duplicate(keyID int64, from string) (other string, wait time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, wk := range s.workers {
		if wk.key != keyID || !wk.ownKey || wk.dropped || wk.addr == from || wk.polls == 0 {
			continue
		}
		if wk.contestFrom != from {
			wk.contestFrom, wk.contestAt = from, now
		}
		switch {
		case wk.polledAt.After(wk.contestAt):
			wk.duplicateFrom, wk.duplicateAt = from, now
			return wk.addr, 0
		case now.Sub(wk.contestAt) < contestFor:
			return "", contestFor - now.Sub(wk.contestAt)
		}
	}
	return "", 0
}

// clientAddr is the address r came from, for counting wrong keys.
func clientAddr(r *http.Request) string {
	if ip := netguard.ClientIP(r.Context()); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// addrGroup is the addresses counted as one with addr, for limits and for
// turning away: the address itself for IPv4, and its /64 for IPv6, which a
// machine has whole and picks new addresses in as it likes.
func addrGroup(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil || ip.Unmap().Is4() {
		return addr
	}
	prefix, err := ip.WithZone("").Prefix(64)
	if err != nil {
		return addr
	}
	return prefix.String()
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
	wk.polledAt = s.now()
	wk.lost.Stop()
	seen := s.now()
	note := seen.Sub(wk.seen) >= seenEvery
	if note {
		wk.seen = seen
	}
	s.mu.Unlock()
	hungUp := false
	defer func() {
		s.mu.Lock()
		if wk.polls--; wk.polls == 0 && !wk.dropped {
			// A worker that hung up on a request for orders, rather than
			// being answered, has likely stopped: it is missed sooner.
			after := s.lostAfter
			if hungUp {
				after = min(after, hungUpAfter)
			}
			wk.lost.Reset(after)
		}
		s.mu.Unlock()
	}()
	if note {
		s.seen(r.Context(), wk.Name(), seen)
	}
	held := time.NewTimer(pollWait)
	defer held.Stop()
	for {
		s.mu.Lock()
		o, wake := wk.pending, wk.wake
		wk.pending = orders{}
		s.mu.Unlock()
		if !o.empty() {
			s.offerDirect(r.Context(), wk, &o)
			s.send(w, wk, o)
			return
		}
		select {
		case <-wake:
		case <-wk.gone:
			http.Error(w, "join again", http.StatusUnauthorized)
			return
		case <-held.C:
			s.send(w, wk, orders{})
			return
		case <-r.Context().Done():
			hungUp = true
			return
		}
	}
}

// send answers a request for orders with o and what the server keeps for
// the worker; orders the worker didn't get are kept for its next request.
func (s *Server) send(w http.ResponseWriter, wk *worker, o orders) {
	s.mu.Lock()
	set, told := wk.sentLocked(), wk.told
	wk.told = unsent{}
	s.mu.Unlock()
	o.Settings = &set
	s.mu.Lock()
	o.State, o.AllowSoftware = wk.state(), wk.settings.allowSoftware
	s.mu.Unlock()
	server := s.info(nil)
	o.Server = &server
	if err := writeJSON(w, o); err != nil {
		s.mu.Lock()
		o.changed = told != unsent{}
		wk.queueLocked(o)
		wk.told = wk.told.or(told)
		s.mu.Unlock()
	}
}

// drain takes a worker's word that it is stopping: it takes no new plays,
// and the plays on it move their next runs elsewhere, while it finishes the
// runs it has.
func (s *Server) drain(w http.ResponseWriter, r *http.Request) {
	wk := s.workerFor(r)
	if wk == nil {
		http.Error(w, "join first", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	wk.draining = true
	runs := wk.runs
	s.mu.Unlock()
	s.log.Info("worker stopping", "worker", wk.Name(), "runs", runs)
	w.WriteHeader(http.StatusNoContent)
}

// leave forgets a worker that stopped.
func (s *Server) leave(w http.ResponseWriter, r *http.Request) {
	wk := s.workerFor(r)
	if wk == nil {
		http.Error(w, "join first", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	s.dropLocked(wk, "it stopped")
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// remove takes a worker off the list at its own asking (Leave in the Mac
// and Windows apps, and `watchmymedia worker leave` when a package is
// removed): it is dropped, its key revoked when the key is its own, and
// what the admin set for it forgotten, as when an admin removes it. A
// worker that isn't joined proves itself with its own key, as a join does.
func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	name := ""
	if wk := s.workerFor(r); wk != nil {
		s.mu.Lock()
		s.dropLocked(wk, "it left")
		s.mu.Unlock()
		name = wk.Name()
	} else {
		var req joinRequest
		if r.ContentLength == 0 {
			http.Error(w, "join first, or say hello", http.StatusUnauthorized)
			return
		}
		if !readJSON(w, r, maxJoin, &req) {
			return
		}
		if req.Hello == "" {
			http.Error(w, "join first, or say hello", http.StatusUnauthorized)
			return
		}
		h := s.helloFrom(r.Context(), w, req, clientAddr(r), s.now())
		if h == nil {
			return
		}
		if !h.own {
			http.Error(w, "a worker with a shared key leaves by stopping", http.StatusConflict)
			return
		}
		name = h.machine
		s.mu.Lock()
		for _, wk := range s.workers {
			if wk.key == h.keyID {
				s.dropLocked(wk, "it left")
			}
		}
		s.mu.Unlock()
	}
	if err := s.Forget(r.Context(), name); err != nil {
		s.log.Warn("worker left, but isn't forgotten", "worker", name, "err", err)
		http.Error(w, "not removed", http.StatusInternalServerError)
		return
	}
	s.log.Info("worker left the server", "worker", name)
	w.WriteHeader(http.StatusNoContent)
}

// tested takes what a worker converts with after testing it again.
func (s *Server) tested(w http.ResponseWriter, r *http.Request) {
	wk := s.workerFor(r)
	if wk == nil {
		http.Error(w, "join first", http.StatusUnauthorized)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJoin))
	if err != nil {
		http.Error(w, "too big", http.StatusRequestEntityTooLarge)
		return
	}
	caps, err := playback.UnmarshalCapabilities(b)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	now := s.now()
	if err := s.q.SetWorkerCapabilities(r.Context(), db.SetWorkerCapabilitiesParams{Capabilities: string(b), LastSeen: db.FormatTime(now), Name: wk.Name()}); err != nil {
		s.log.Warn("worker's tests not kept", "worker", wk.Name(), "err", err)
	}
	s.mu.Lock()
	wk.caps, wk.testing = caps, false
	wk.limit = limitFor(caps, wk.ownMax, wk.settings.maxPlays)
	state := wk.state()
	s.mu.Unlock()
	s.log.Info("worker tested again", "worker", wk.Name(), "encoder", caps.Encoder, "hwaccel", caps.HWAccel, "plays", wk.limit, "state", state)
	w.WriteHeader(http.StatusNoContent)
}

// Run starts a run on the worker: it is ordered to, and its files arrive
// through the job routes until the Process's Wait returns.
func (wk *worker) Run(ctx context.Context, pj playback.Job) (playback.Process, error) {
	run, err := playback.MarshalJob(pj)
	if err != nil {
		return nil, err
	}
	files := pj.Files()
	j := &job{s: wk.s, w: wk, id: newToken()[:jobIDLength], token: newToken(), name: pj.Name(), session: pj.Session, dir: pj.Dir, source: files.Source, sidecar: files.Sidecar,
		progress: pj.Progress, runCtx: ctx, finished: make(chan struct{})}
	j.fileID, j.text, j.burnsText = pj.EmbeddedText()
	j.ctx, j.cancel = context.WithCancel(context.Background())
	s := wk.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if wk.dropped {
		j.cancel()
		return nil, fmt.Errorf("%w: worker %s", playback.ErrMachineGone, wk.Name())
	}
	s.jobs[j.id] = j
	wk.runs++
	wk.queueLocked(orders{Start: []startOrder{{Job: j.id, Token: j.token, Run: run}}})
	return j, nil
}

// job is a run on a worker, as the server sees it: a playback.Process.
type job struct {
	s               *Server
	w               *worker
	id, token, name string
	session         string
	dir             string
	source, sidecar string // the files it reads, on this server
	// burnsText is set when it burns in stream text of its library file,
	// whose ID is fileID.
	burnsText bool
	fileID    int64
	text      int
	runCtx    context.Context
	ctx       context.Context // ends with the job: its requests in flight stop
	cancel    context.CancelFunc
	finished  chan struct{} // closed by the worker's done report
	once      sync.Once
	report    doneReport
	mu        sync.Mutex   // the rest
	direct    *directOrder // the library file it was offered to read itself
	tail      string       // its ffmpeg's stderr, as the worker last sent it
	lines     int          // the lines of its log on the worker the server logged
	progress  io.Writer
	closed    bool
	requests  sync.WaitGroup // job requests in flight, which Wait waits for
}

func (j *job) Wait() error {
	var err error
	select {
	case <-j.finished:
		if j.report.Error != "" {
			err = fmt.Errorf("on %s: %s", j.w.Name(), j.report.Error)
		}
	case <-j.w.gone:
		err = fmt.Errorf("%w: worker %s", playback.ErrMachineGone, j.w.Name())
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
		j.mu.Lock()
		defer j.mu.Unlock()
		return j.tail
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
	if _, ok := j.s.jobs[j.id]; ok {
		delete(j.s.jobs, j.id)
		j.w.runs--
	}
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

// input serves one of the files a run reads: the one path names for it.
func (s *Server) input(path func(context.Context, *job) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		j := s.jobFor(w, r)
		if j == nil {
			return
		}
		defer j.requests.Done()
		p, err := path(r.Context(), j)
		switch {
		case err != nil:
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		case p == "":
			http.NotFound(w, r)
		default:
			serveFile(w, r, j, p)
		}
	}
}

// burnIn is the text track the run burns in, extracted from its library
// file; "" for a run that burns in none, or a server without Subtitles.
func (s *Server) burnIn(ctx context.Context, j *job) (string, error) {
	if !j.burnsText || s.subtitles == nil {
		return "", nil
	}
	path, err := s.subtitles.BurnIn(ctx, j.fileID, j.source, j.text)
	if err != nil {
		s.log.Info("worker reads a burned-in track from the file", "worker", j.w.Name(), "session", j.session, "err", err)
	}
	return path, err
}

// serveFile serves the file at path to a run, until the run ends.
func serveFile(w http.ResponseWriter, r *http.Request, j *job, path string) {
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
		s.log.Warn("worker's file not written", "worker", j.w.Name(), "file", name, "err", err)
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
		// The session may be claiming the run's playlist to read it.
		err = replace.File(tmp, path)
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

// runLog takes a line of a run's log on the worker, and logs it with the
// play's (the session's ID, as the play's own lines have), so a play's log
// reads the same whichever machine ran it; or the end of its ffmpeg's
// stderr, which the run's Tail gives while it runs.
func (s *Server) runLog(w http.ResponseWriter, r *http.Request) {
	j := s.jobFor(w, r)
	if j == nil {
		return
	}
	defer j.requests.Done()
	var rep logReport
	if !readJSON(w, r, maxReport, &rep) {
		return
	}
	j.mu.Lock()
	if rep.Tail != "" {
		j.tail = rep.Tail
	}
	log := rep.Msg != "" && j.lines < maxLogLines
	if log {
		j.lines++
	}
	j.mu.Unlock()
	if log {
		attrs := []any{"session", j.session, "worker", j.w.Name(), "run", j.name}
		if rep.Err != "" {
			attrs = append(attrs, "err", clipLine(rep.Err))
		}
		s.log.Log(r.Context(), min(max(rep.Level, slog.LevelInfo), slog.LevelError), clipLine(rep.Msg), attrs...)
	}
	w.WriteHeader(http.StatusNoContent)
}

// clipLine is at most maxLogLine bytes of s.
func clipLine(s string) string {
	if len(s) > maxLogLine {
		return strings.ToValidUTF8(s[:maxLogLine], "") + "…"
	}
	return s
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
