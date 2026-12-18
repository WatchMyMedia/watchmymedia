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

// SetPlacement sets the admin's placement, for the plays that start from
// now on.
func (s *Server) SetPlacement(ctx context.Context, p Placement) error {
	if err := p.Valid(); err != nil {
		return err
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
		n := int(*w.MaxPlays)
		s.maxPlays = &n
	}
	return s
}

// record notes that name joined, and returns its record with what the
// admin set for it. Workers not seen for goneFor leave the list here, and
// when it is read: nothing runs in the background for it.
func (s *Server) record(ctx context.Context, name string, keyID int64, version string, caps json.RawMessage, now time.Time) (db.Worker, error) {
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
	return s.q.RecordWorkerJoin(ctx, db.RecordWorkerJoinParams{Name: name, KeyID: key, Now: db.FormatTime(now), Version: version, Capabilities: string(caps)})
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
	// is draining or paused with no runs left: stopping it now stops no
	// play.
	Joined, SafeToStop bool
	// KeyID is the key it last joined with, nil for the configuration's.
	KeyID        *int64
	Capabilities playback.Capabilities
	// Software is set when it converts on its processor, and AllowSoftware
	// when an admin let it take plays all the same.
	Software, AllowSoftware, Paused bool
	// MaxPlays is the admin's limit, nil for what its speed gives; Limit is
	// how many plays it converts at once, Used how many places are held on
	// it, and Runs how many runs it has now.
	MaxPlays          *int
	Limit, Used, Runs int
	Sessions          []string // the playback sessions with a run on it now
	// Folders are how it reads each library folder's files it was offered
	// while joined: itself, or through the server and why.
	Folders             []FolderRead
	FirstSeen, LastSeen time.Time
}

// Workers lists the workers: those joined, and those seen in the last week
// that aren't, by name.
func (s *Server) Workers(ctx context.Context) ([]WorkerInfo, error) {
	now := s.now()
	if _, err := s.q.DeleteWorkersSeenBefore(ctx, db.FormatTime(now.Add(-goneFor))); err != nil {
		return nil, err
	}
	rows, err := s.q.ListWorkers(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	joined := map[string]*worker{}
	for _, wk := range s.workers {
		joined[wk.name] = wk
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
			FirstSeen: db.ParseTime(r.FirstSeen), LastSeen: db.ParseTime(r.LastSeen)}
		set := settingsOf(r)
		info.Paused, info.AllowSoftware, info.MaxPlays = set.paused, set.allowSoftware, set.maxPlays
		if wk := joined[r.Name]; wk != nil {
			info.Joined, info.State = true, wk.state()
			info.Version, info.Capabilities = wk.version, wk.caps
			info.Limit, info.Used, info.Runs = wk.limit, wk.used, wk.runs
			info.Sessions = sessions[wk]
			slices.Sort(info.Sessions)
			info.Folders = folderReads(wk)
			info.SafeToStop = (wk.draining || wk.settings.paused) && wk.runs == 0
			info.LastSeen = now
		} else if caps, err := playback.UnmarshalCapabilities([]byte(r.Capabilities)); err == nil {
			info.Capabilities = caps
			info.Limit = limitFor(caps, 0, set.maxPlays)
		}
		info.Software = software(info.Capabilities)
		out = append(out, info)
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b WorkerInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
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

// SetPaused sets whether a worker takes new plays ("Take new plays" off is
// paused). A paused worker finishes the runs it has; the plays on it move
// their next runs to another machine where one can take them.
func (s *Server) SetPaused(ctx context.Context, name string, paused bool) error {
	if err := settingChanged(s.q.SetWorkerPaused(ctx, db.SetWorkerPausedParams{Paused: boolInt(paused), Name: name})); err != nil {
		return err
	}
	s.change(name, func(wk *worker) { wk.settings.paused = paused })
	return nil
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

// SetLimit sets how many plays a worker converts at once: nil for what
// its own setting or speed gives.
func (s *Server) SetLimit(ctx context.Context, name string, plays *int) error {
	var n *int64
	if plays != nil {
		v := int64(max(*plays, 0))
		n = &v
	}
	if err := settingChanged(s.q.SetWorkerMaxPlays(ctx, db.SetWorkerMaxPlaysParams{MaxPlays: n, Name: name})); err != nil {
		return err
	}
	s.change(name, func(wk *worker) {
		wk.settings.maxPlays = plays
		wk.limit = limitFor(wk.caps, wk.ownMax, plays)
	})
	return nil
}

// change applies a setting to the worker joined as name, if it is.
func (s *Server) change(name string, apply func(*worker)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, wk := range s.workers {
		if wk.name == name {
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
		if wk.name == name {
			wk.testing = true
			wk.queueLocked(orders{Test: true})
			return nil
		}
	}
	return ErrNoSuchWorker
}

// Forget removes a worker that isn't joined from the list, with what the
// admin set for it.
func (s *Server) Forget(ctx context.Context, name string) error {
	s.mu.Lock()
	for _, wk := range s.workers {
		if wk.name == name {
			s.mu.Unlock()
			return ErrWorkerJoined
		}
	}
	s.mu.Unlock()
	return settingChanged(s.q.DeleteWorker(ctx, name))
}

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

// wrongKeys counts the wrong keys each address tried, in memory.
type wrongKeys struct {
	mu sync.Mutex
	by map[string]*wrongTries
}

type wrongTries struct {
	since time.Time
	n     int
}

// wait is how long joins from addr are refused, 0 when they aren't.
func (w *wrongKeys) wait(addr string, now time.Time) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.by[addr]
	if t == nil || t.n < maxWrongKeys {
		return 0
	}
	if left := t.since.Add(wrongKeyWindow).Sub(now); left > 0 {
		return max(left, time.Second)
	}
	delete(w.by, addr)
	return 0
}

// add counts a wrong key from addr.
func (w *wrongKeys) add(addr string, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t := w.by[addr]; t != nil && now.Sub(t.since) < wrongKeyWindow {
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
			if now.Sub(t.since) >= wrongKeyWindow {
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
func (w *wrongKeys) forget(addr string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.by, addr)
}
