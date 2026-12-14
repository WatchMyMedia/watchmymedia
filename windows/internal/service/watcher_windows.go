package service

import (
	"context"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"watchmymedia/windows/internal/server"
)

// Watcher is the tray's view of the service, in place of the controller
// that runs a person's own server: it reads the service's state and its
// status every few seconds and starts, stops and restarts it on request.
// Closing the tray leaves the service running.
type Watcher struct {
	mu      sync.RWMutex
	state   server.Snapshot
	actions chan func() error
	poll    time.Duration
}

// NewWatcher watches the installed service.
func NewWatcher() *Watcher {
	return &Watcher{state: server.Snapshot{Service: true, State: "starting"}, actions: make(chan func() error, 1), poll: 3 * time.Second}
}

func (w *Watcher) Snapshot() server.Snapshot {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.state
}

func (w *Watcher) set(s server.Snapshot) { w.mu.Lock(); w.state = s; w.mu.Unlock() }

// LogPath is the service's log, in a folder the PC's users may read.
func (w *Watcher) LogPath() string {
	dir, err := DefaultDataDir()
	if err != nil {
		return ""
	}
	if st, err := Query(); err == nil && st.DataDir != "" {
		dir = st.DataDir
	}
	return filepath.Join(dir, "Logs", "server.log")
}

// Restart restarts the service; with newPort, a service waiting for a port
// another app has takes a free one instead.
func (w *Watcher) Restart(newPort bool) {
	if newPort {
		w.do(UseOtherPort)
		return
	}
	w.do(Restart)
}

// Stop and Start act on the service without a prompt.
func (w *Watcher) Stop()  { w.do(Stop) }
func (w *Watcher) Start() { w.do(Start) }

func (w *Watcher) do(f func() error) {
	select {
	case w.actions <- f:
	default:
	}
}

// Run polls until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	t := time.NewTicker(w.poll)
	defer t.Stop()
	for {
		w.refresh(ctx, client)
		select {
		case <-ctx.Done():
			return
		case f := <-w.actions:
			s := w.Snapshot()
			s.State, s.Error = "starting", ""
			w.set(s)
			if err := f(); err != nil {
				s.Error = err.Error()
				w.set(s)
			}
		case <-t.C:
		}
	}
}

func (w *Watcher) refresh(ctx context.Context, client *http.Client) {
	st, err := Query()
	s := server.Snapshot{Service: true, State: "starting", Port: st.Port}
	switch {
	case err != nil:
		s.State, s.Error = "failed", err.Error()
	case !st.Installed:
		s.State, s.Error = "failed", "The WatchMyMedia service isn't installed."
	case st.Failed:
		s.State, s.FailedAt = "failed", st.FailedAt
	case st.State == "stopped":
		s.State = "stopped"
	case st.Conflict:
		s.State = "conflict"
	case st.Listening:
		status, err := server.FetchStatus(ctx, client, server.URL(st.Port, "api/playback/local"))
		if err == nil {
			s.State, s.Status = "running", status
		}
	}
	w.set(s)
}
