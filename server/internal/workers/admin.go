package workers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/settings"
)

// State is what a worker is doing, as an admin sees it.
type State string

const (
	// StateReady takes plays.
	StateReady State = "ready"
	// StateTesting is testing what it converts with again; it takes no
	// plays meanwhile.
	StateTesting State = "testing"
	// StateNeedsUpdate is of another version than the server's: it is
	// listed, and takes no plays.
	StateNeedsUpdate State = "needs_update"
	// StateNoGPU would convert on its processor, and takes no plays until
	// an admin allows it to (AllowSoftware).
	StateNoGPU State = "no_gpu"
	// StatePaused takes no new plays, as an admin set (SetPaused); the
	// plays on it move their next runs elsewhere where they can.
	StatePaused State = "paused"
	// StateDraining is stopping: it takes no new runs, and finishes those
	// it has.
	StateDraining State = "draining"
	// StateNotAnswering is not joined: it stopped, or the server lost it.
	StateNotAnswering State = "not_answering"
)

// Placement is which machine takes a play that converts its video, as
// the admin set it.
type Placement string

const (
	// WorkersFirst places a play on a worker that can take it, and on this
	// server when none can: the default.
	WorkersFirst Placement = "workers_first"
	// ServerFirst keeps a play on this server while its conversion limit
	// has room, and places it on a worker once it is full.
	ServerFirst Placement = "server_first"
	// WorkersOnly places a play on a worker, and refuses it as busy when
	// none can take it.
	WorkersOnly Placement = "workers_only"
)

// ErrPlacement refuses a Placement that is none of the three.
var ErrPlacement = errors.New("placement is workers_first, server_first or workers_only")

// Valid reports whether p is one of the three.
func (p Placement) Valid() error {
	switch p {
	case WorkersFirst, ServerFirst, WorkersOnly:
		return nil
	}
	return ErrPlacement
}

// Placement is the admin's placement, kept in memory: reading it costs a
// play nothing.
func (s *Server) Placement() Placement { return *s.placement.Load() }

// PlacementConfigured reports whether the placement is the
// configuration's, which SetPlacement doesn't change.
func (s *Server) PlacementConfigured() bool { return s.configured }

// ErrPlacementConfigured refuses to change a placement the configuration
// sets.
var ErrPlacementConfigured = errors.New("the configuration sets which machine takes a play (workers.placement); change it there")

// SetPlacement sets the admin's placement, for the plays that start from
// now on.
func (s *Server) SetPlacement(ctx context.Context, p Placement) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if s.configured {
		return ErrPlacementConfigured
	}
	if err := s.settings.Set(ctx, settings.KeyWorkersPlacement, string(p)); err != nil {
		return err
	}
	s.placement.Store(&p)
	return nil
}

// workerSettings are what an admin set for a worker, kept by its name.
type workerSettings struct {
	paused, allowSoftware bool
	// maxPlays is the admin's limit of plays at once, nil for what the
	// worker's speed gives.
	maxPlays *int
}

func settingsOf(w db.Worker) workerSettings {
	s := workerSettings{paused: w.Paused != 0, allowSoftware: w.AllowSoftware != 0}
	if w.MaxPlays != nil {
		// An earlier server took up to 64; migration 00068 lowered what
		// it kept, and a row written since by such a server reads as the
		// most an app offers too.
		n := min(int(*w.MaxPlays), MaxPlaysSetting)
		s.maxPlays = &n
	}
	return s
}

// record notes that name joined, and returns its record with what the
// admin set for it. Workers not seen for goneFor leave the list here, and
// when it is read: nothing runs in the background for it.
func (s *Server) record(ctx context.Context, name string, keyID int64, machineID string, req joinRequest, now time.Time) (db.Worker, error) {
	if err := s.keys.Used(ctx, keyID); err != nil {
		return db.Worker{}, err
	}
	if _, err := s.q.DeleteWorkersSeenBefore(ctx, db.FormatTime(now.Add(-goneFor))); err != nil {
		return db.Worker{}, err
	}
	var key *int64
	if keyID != ConfigKeyID {
		key = &keyID
	}
	var system []byte
	if req.System != nil {
		system, _ = json.Marshal(req.System.clean())
	}
	install := ""
	if req.Install != "" {
		install = installKind(req.Install)
	}
	return s.q.RecordWorkerJoin(ctx, db.RecordWorkerJoinParams{Name: name, KeyID: key, Now: db.FormatTime(now), Version: req.Version, Capabilities: string(req.Capabilities),
		Install: install, System: string(system), MachineID: machineID})
}

// seen notes that a joined worker is still there.
func (s *Server) seen(ctx context.Context, name string, now time.Time) {
	if err := s.q.SeenWorker(ctx, db.SeenWorkerParams{LastSeen: db.FormatTime(now), Name: name}); err != nil {
		s.log.Warn("worker's record not kept", "worker", name, "err", err)
	}
}

// WorkerInfo is a worker as an admin sees it: one that is joined, or one
// seen in the last week.
type WorkerInfo struct {
	Name    string
	Version string
	State   State
	// Joined is set while it is connected. SafeToStop is set for one that
	// is stopping with no runs left, or paused with no plays left (a paused
	// worker finishes the plays no machine of its kind can carry on):
	// stopping it now stops no play.
	Joined, SafeToStop bool
	// KeyID is the key it last joined with, nil for the configuration's.
	KeyID *int64
	// Address is the address it joined from, while it is joined.
	Address string
	// Capabilities are what it converts with, as it last tested them, with
	// the test's diagnostics.
	Capabilities playback.Capabilities
	// Software is set when it converts on its processor, and AllowSoftware
	// when an admin let it take plays all the same.
	Software, AllowSoftware, Paused bool
	// MaxPlays is the admin's limit, nil for what its speed gives; Limit is
	// how many plays it converts at once, Used how many places are held on
	// it, and Runs how many runs it has now. Automatic is the limit with no
	// admin's: the worker's own (WATCHMYMEDIA_WORKER_MAX), else what its
	// speed gives.
	MaxPlays                     *int
	Limit, Used, Runs, Automatic int
	Sessions                     []string // the playback sessions with a run on it now
	// Folders are how it reads each library folder's files it was offered
	// while joined: itself, or through the server and why.
	Folders             []FolderRead
	FirstSeen, LastSeen time.Time
	// Install and System are how it was installed and what it runs on,
	// as it last said ("" and nil when it didn't), and OwnKey is set when
	// it joins with a key of its own, made when an admin approved it.
	Install string
	System  *System
	OwnKey  bool
	// ApprovedBy is the admin who approved the machine when it asked, by
	// the name they had then, and ApprovedAt when: "" and zero for a
	// worker that joined with a shared key.
	ApprovedBy string
	ApprovedAt time.Time
	// Request is the ID of the request it was approved from, kept in
	// memory as long as how that request ended (EndedKept): "" after, after
	// a restart and for a worker that joined with a shared key.
	Request string
	// DuplicateFrom is the address of another copy of its own key that
	// the server refused while it was joined, in the last duplicateFor.
	DuplicateFrom string
}

// duplicateFor is how long a worker's page says another copy of its key
// tried to join.
const duplicateFor = 10 * time.Minute

// Workers lists the workers: those joined, and those seen in the last week
// that aren't, by name. A server that never had a key reads nothing: no
// worker can have joined it.
func (s *Server) Workers(ctx context.Context) ([]WorkerInfo, error) {
	if !s.keys.Ever() {
		return []WorkerInfo{}, nil
	}
	now := s.now()
	if _, err := s.q.DeleteWorkersSeenBefore(ctx, db.FormatTime(now.Add(-goneFor))); err != nil {
		return nil, err
	}
	rows, err := s.q.ListWorkers(ctx)
	if err != nil {
		return nil, err
	}
	from := s.asks.requestsOf(now)
	s.mu.Lock()
	joined := map[string]*worker{}
	for _, wk := range s.workers {
		joined[wk.Name()] = wk
	}
	sessions := map[*worker][]string{}
	for _, j := range s.jobs {
		if !slices.Contains(sessions[j.w], j.session) {
			sessions[j.w] = append(sessions[j.w], j.session)
		}
	}
	out := make([]WorkerInfo, 0, len(rows))
	for _, r := range rows {
		info := WorkerInfo{Name: r.Name, Version: r.Version, State: StateNotAnswering, KeyID: r.KeyID,
			FirstSeen: db.ParseTime(r.FirstSeen), LastSeen: db.ParseTime(r.LastSeen), Install: r.Install, ApprovedBy: r.ApprovedBy}
		if r.ApprovedAt != "" {
			info.ApprovedAt = db.ParseTime(r.ApprovedAt)
		}
		if r.KeyID != nil {
			info.Request = from[*r.KeyID]
		}
		if r.System != "" {
			var sys System
			if json.Unmarshal([]byte(r.System), &sys) == nil {
				info.System = &sys
			}
		}
		if r.KeyID != nil {
			info.OwnKey = s.keys.Machine(*r.KeyID) == r.Name
		}
		set := settingsOf(r)
		info.Paused, info.AllowSoftware, info.MaxPlays = set.paused, set.allowSoftware, set.maxPlays
		if wk := joined[r.Name]; wk != nil {
			info.Joined, info.State = true, wk.state()
			info.Version, info.Capabilities, info.Address = wk.version, wk.caps, wk.addr
			info.Limit, info.Used, info.Runs = wk.limit, wk.used, wk.runs
			info.Automatic = limitFor(wk.caps, wk.ownMax, nil)
			info.Sessions = sessions[wk]
			slices.Sort(info.Sessions)
			info.Folders = folderReads(wk)
			info.SafeToStop = wk.runs == 0 && (wk.draining || wk.settings.paused && wk.used == 0)
			if wk.duplicateFrom != "" && now.Sub(wk.duplicateAt) < duplicateFor {
				info.DuplicateFrom = wk.duplicateFrom
			}
			info.LastSeen = now
		} else if caps, err := playback.UnmarshalCapabilities([]byte(r.Capabilities)); err == nil {
			info.Capabilities = caps
			info.Limit = limitFor(caps, 0, set.maxPlays)
			info.Automatic = limitFor(caps, 0, nil)
		}
		// One approved that hasn't joined yet hasn't tested what it has.
		info.Software = info.Capabilities.Encoder != "" && software(info.Capabilities)
		out = append(out, info)
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b WorkerInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Worker is the worker called name, as Workers lists it.
func (s *Server) Worker(ctx context.Context, name string) (WorkerInfo, error) {
	list, err := s.Workers(ctx)
	if err != nil {
		return WorkerInfo{}, err
	}
	for _, w := range list {
		if w.Name == name {
			return w, nil
		}
	}
	return WorkerInfo{}, ErrNoSuchWorker
}

// MachineLoad is a joined worker's share in use, as Activity shows it.
type MachineLoad struct {
	Name  string
	State State
	// Encoder and HWAccel are what it converts with.
	Encoder, HWAccel string
	// Limit is how many plays it converts at once, and Used how many
	// places are held on it.
	Limit, Used int
}

// Machines are the joined workers' shares in use, by name, from memory
// alone; nil while none is joined.
func (s *Server) Machines() []MachineLoad {
	s.mu.Lock()
	if len(s.workers) == 0 {
		s.mu.Unlock()
		return nil
	}
	out := make([]MachineLoad, 0, len(s.workers))
	for _, wk := range s.workers {
		out = append(out, MachineLoad{Name: wk.Name(), State: wk.state(), Encoder: wk.caps.Encoder, HWAccel: wk.caps.HWAccel, Limit: wk.limit, Used: wk.used})
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b MachineLoad) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Reads says how the worker converting each playback session reads its
// library file, by session: true itself, false through this server. A
// session whose worker hasn't been offered the file is not in it. From
// memory alone; nil while no worker is joined.
func (s *Server) Reads() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.workers) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, wk := range s.workers {
		for session, folder := range wk.folders {
			if read, known := wk.reads[folder]; known {
				out[session] = read.Direct
			}
		}
	}
	return out
}

// ErrNoSuchWorker is a worker name the server has no record of.
var ErrNoSuchWorker = errors.New("no worker by that name")

// ErrWorkerJoined refuses to forget a worker that is joined.
var ErrWorkerJoined = errors.New("the worker is joined: stop it first")

// settingChanged checks an update of a worker's record found it.
func settingChanged(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrNoSuchWorker
	}
	return err
}

// AllowSoftware sets whether a worker that would convert on its processor
// takes plays.
func (s *Server) AllowSoftware(ctx context.Context, name string, allow bool) error {
	if err := settingChanged(s.q.SetWorkerAllowSoftware(ctx, db.SetWorkerAllowSoftwareParams{AllowSoftware: boolInt(allow), Name: name})); err != nil {
		return err
	}
	s.change(name, func(wk *worker) { wk.settings.allowSoftware = allow })
	return nil
}

// change applies a setting to the worker joined as name, if it is.
func (s *Server) change(name string, apply func(*worker)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, wk := range s.workers {
		if wk.Name() == name {
			apply(wk)
		}
	}
}

// Retest asks a joined worker to test what it converts with again. It
// takes no plays until it has said what it found.
func (s *Server) Retest(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, wk := range s.workers {
		if wk.Name() == name {
			wk.testing = true
			wk.queueLocked(orders{Test: true})
			return nil
		}
	}
	return ErrNoSuchWorker
}

// Forget removes a worker from the list, with what the admin set for it.
// One with a key of its own has the key revoked, and is cut off at once if
// it is joined: it is told it was removed, and asks again to come back.
// Another that is joined is refused, since it would join again with its
// key.
func (s *Server) Forget(ctx context.Context, name string) error {
	revoked, err := s.keys.RevokeMachine(ctx, name)
	if err != nil {
		return err
	}
	s.mu.Lock()
	for _, wk := range s.workers {
		switch {
		case slices.Contains(revoked, wk.key):
			s.dropLocked(wk, "an admin removed it")
		case wk.Name() == name:
			s.mu.Unlock()
			return ErrWorkerJoined
		}
	}
	s.mu.Unlock()
	if len(revoked) > 0 {
		s.log.Info("worker removed, and its key revoked", "worker", name)
	}
	if err := settingChanged(s.q.DeleteWorker(ctx, name)); err != nil {
		return err
	}
	s.changed()
	return nil
}

// HasKey reports whether there is a key a worker may join with: without
// one, every play stays on this server whatever the placement.
func (s *Server) HasKey() bool { return s.keys.Any() }

// Ever reports whether the server has ever had a workers key: without one,
// it has no workers or keys to list, and reading them reads nothing.
func (s *Server) Ever() bool { return s.keys.Ever() }

// Admits reports whether key is one a worker may join with now.
func (s *Server) Admits(key string) bool {
	_, _, ok := s.keys.Admit(key)
	return ok
}

// Version is the server's version, which a worker must run to take plays.
// ID is the server's ID, as workers follow it, from memory; "" when the
// server was made without settings.
func (s *Server) ID() string { return s.id }

func (s *Server) Version() string { return s.version }

// Keys lists the workers keys, the configuration's first.
func (s *Server) Keys(ctx context.Context) ([]KeyInfo, error) { return s.keys.List(ctx) }

// MakeKey makes a workers key called name, returned this once.
func (s *Server) MakeKey(ctx context.Context, name string) (string, KeyInfo, error) {
	return s.keys.Make(ctx, name)
}

// RevokeKey revokes a workers key, cutting off at once every worker joined
// with it: their runs end as a lost worker's do (the plays on them move),
// their next request is refused, and they can't join with it again.
func (s *Server) RevokeKey(ctx context.Context, id int64) error {
	if _, err := s.keys.Revoke(ctx, id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, wk := range s.workers {
		if wk.key == id {
			s.dropLocked(wk, "its key was revoked")
		}
	}
	return nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// The wrong keys an address may try (maxWrongKeys in wrongKeyWindow)
// before its joins are refused until the window has passed, and how many
// addresses are counted at once.
const (
	maxWrongKeys   = 10
	wrongKeyWindow = 5 * time.Minute
	maxWrongAddrs  = 1024
)

// perAddress counts what each address group did in memory, up to
// maxWrongAddrs groups: the wrong keys it tried, or as limit and window
// say, its asks to join.
type perAddress struct {
	// limit in window, and the address is refused until window has
	// passed; zero for wrong keys' (maxWrongKeys in wrongKeyWindow).
	limit  int
	window time.Duration
	mu     sync.Mutex
	by     map[string]*wrongTries
}

// bounds are how many an address may do in how long.
func (w *perAddress) bounds() (int, time.Duration) {
	if w.limit == 0 {
		return maxWrongKeys, wrongKeyWindow
	}
	return w.limit, w.window
}

type wrongTries struct {
	since time.Time
	n     int
}

// wait is how long joins from addr are refused, 0 when they aren't.
func (w *perAddress) wait(addr string, now time.Time) time.Duration {
	limit, window := w.bounds()
	addr = addrGroup(addr)
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.by[addr]
	if t == nil || t.n < limit {
		return 0
	}
	if left := t.since.Add(window).Sub(now); left > 0 {
		return max(left, time.Second)
	}
	delete(w.by, addr)
	return 0
}

// add counts one from addr: a wrong key, or an ask.
func (w *perAddress) add(addr string, now time.Time) {
	_, window := w.bounds()
	addr = addrGroup(addr)
	w.mu.Lock()
	defer w.mu.Unlock()
	if t := w.by[addr]; t != nil && now.Sub(t.since) < window {
		t.n++
		return
	}
	if w.by == nil {
		w.by = map[string]*wrongTries{}
	}
	if len(w.by) >= maxWrongAddrs {
		// Make room: the windows that have passed, else the oldest.
		var oldest string
		for a, t := range w.by {
			if now.Sub(t.since) >= window {
				delete(w.by, a)
			} else if oldest == "" || t.since.Before(w.by[oldest].since) {
				oldest = a
			}
		}
		if len(w.by) >= maxWrongAddrs {
			delete(w.by, oldest)
		}
	}
	w.by[addr] = &wrongTries{since: now, n: 1}
}

// forget clears addr's count: it gave a right key.
func (w *perAddress) forget(addr string) {
	addr = addrGroup(addr)
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.by, addr)
}
