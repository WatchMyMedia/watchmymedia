package workers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db"
)

// What the server keeps for a worker that the machine shows and changes
// too: its name, Take new plays and Plays at once. An admin's change
// reaches a joined worker with its next request for orders, which is
// answered at once; the machine's own change comes in POST
// /api/worker/settings. When both change one at the same time (before
// the worker was sent the admin's), the admin's stays.

// MaxPlaysSetting is the most plays at once an admin or the machine sets,
// as every app offers it: Automatic, then 1 to 16. A worker's own speed
// test may give it more (Automatic); a number is set for fewer.
const MaxPlaysSetting = 16

// unsent are the settings an admin changed that a joined worker hasn't
// been sent yet.
type unsent struct{ paused, maxPlays, name bool }

func (u unsent) or(v unsent) unsent {
	return unsent{paused: u.paused || v.paused, maxPlays: u.maxPlays || v.maxPlays, name: u.name || v.name}
}

// sentLocked are the settings as a worker is sent them.
func (wk *worker) sentLocked() Settings {
	set := Settings{Paused: wk.settings.paused, Name: wk.Name()}
	if wk.settings.maxPlays != nil {
		set.MaxPlays = *wk.settings.maxPlays
	}
	return set
}

// tellLocked sends the worker what changed with its next request for
// orders, at once.
func (wk *worker) tellLocked(u unsent) {
	wk.told = wk.told.or(u)
	wk.queueLocked(orders{changed: true})
}

// ErrNameTaken refuses a name another worker has.
var ErrNameTaken = errors.New("another worker has that name")

// ErrSetting refuses a setting out of its range: the error says why.
var ErrSetting = errors.New("not a setting a worker takes")

// workerSettings takes the machine's own change to its settings, and
// answers them as the server keeps them.
func (s *Server) workerSettings(w http.ResponseWriter, r *http.Request) {
	wk := s.workerFor(r)
	if wk == nil {
		http.Error(w, "join first", http.StatusUnauthorized)
		return
	}
	var ch SettingsChange
	if !readJSON(w, r, maxReport, &ch) {
		return
	}
	name, err := s.takeChange(r.Context(), wk, ch)
	switch {
	case errors.Is(err, ErrNameTaken):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	case errors.Is(err, ErrSetting):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	case err != nil:
		s.log.Warn("worker's settings not kept", "worker", name, "err", err)
		http.Error(w, "the server could not keep the settings", http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	set := wk.sentLocked()
	s.mu.Unlock()
	s.log.Info("worker changed its settings", "worker", set.Name, "paused", set.Paused, "max_plays", set.MaxPlays)
	_ = writeJSON(w, set)
}

// takeChange makes the machine's own change ch, but for what an admin
// changed that the worker hasn't been sent yet, and returns the name the
// worker had. An admin's change made at the same time is either before it,
// and seen in told, or after it, and replaces it.
func (s *Server) takeChange(ctx context.Context, wk *worker, ch SettingsChange) (name string, err error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	s.mu.Lock()
	told, name := wk.told, wk.Name()
	s.mu.Unlock()
	if ch.Paused != nil && !told.paused {
		err = s.setPaused(ctx, name, *ch.Paused, false)
	}
	if ch.MaxPlays != nil && !told.maxPlays && err == nil {
		err = s.setLimit(ctx, name, limitSetting(*ch.MaxPlays), false)
	}
	if ch.Name != nil && !told.name && err == nil {
		err = s.rename(ctx, name, statedText(*ch.Name), false)
	}
	return name, err
}

// limitSetting is a limit of plays as a setting: nil for 0, automatic.
func limitSetting(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// SetPaused sets whether a worker takes new plays ("Take new plays" off is
// paused). A paused worker finishes the runs it has; the plays on it move
// their next runs to another machine where one can take them.
func (s *Server) SetPaused(ctx context.Context, name string, paused bool) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	return s.setPaused(ctx, name, paused, true)
}

// setPaused is SetPaused under changing; tell has the worker told.
func (s *Server) setPaused(ctx context.Context, name string, paused, tell bool) error {
	if err := settingChanged(s.q.SetWorkerPaused(ctx, db.SetWorkerPausedParams{Paused: boolInt(paused), Name: name})); err != nil {
		return err
	}
	s.change(name, func(wk *worker) {
		wk.settings.paused = paused
		if tell {
			wk.tellLocked(unsent{paused: true})
		}
	})
	return nil
}

// SetLimit sets how many plays a worker converts at once: nil for what
// its own setting or speed gives.
func (s *Server) SetLimit(ctx context.Context, name string, plays *int) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	return s.setLimit(ctx, name, plays, true)
}

// setLimit is SetLimit under changing; tell has the worker told.
func (s *Server) setLimit(ctx context.Context, name string, plays *int, tell bool) error {
	var n *int64
	if plays != nil {
		if *plays < 0 || *plays > MaxPlaysSetting {
			return fmt.Errorf("%w: plays at once is 0 (automatic) to %d", ErrSetting, MaxPlaysSetting)
		}
		v := int64(*plays)
		n = &v
	}
	if err := settingChanged(s.q.SetWorkerMaxPlays(ctx, db.SetWorkerMaxPlaysParams{MaxPlays: n, Name: name})); err != nil {
		return err
	}
	s.change(name, func(wk *worker) {
		wk.settings.maxPlays = plays
		wk.limit = limitFor(wk.caps, wk.ownMax, plays)
		if tell {
			wk.tellLocked(unsent{maxPlays: true})
		}
	})
	return nil
}

// Rename gives the worker called name another, with what is set for it
// and its own key. A joined worker goes by it at once here, and is told
// with its next request for orders.
func (s *Server) Rename(ctx context.Context, name, to string) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	return s.rename(ctx, name, to, true)
}

func (s *Server) rename(ctx context.Context, name, to string, tell bool) error {
	to = strings.TrimSpace(to)
	if err := config.CheckWorkerName(to); err != nil {
		return fmt.Errorf("%w: %w", ErrSetting, err)
	}
	if to == name {
		return nil
	}
	s.asks.names.Lock()
	defer s.asks.names.Unlock()
	// A worker that joins with a shared key is named by its configuration,
	// which would name it back.
	if !s.keys.Owned(name) {
		if _, err := s.q.GetWorker(ctx, name); errors.Is(err, sql.ErrNoRows) {
			return ErrNoSuchWorker
		}
		return fmt.Errorf("%w: a worker that joins with a shared key takes its name from its configuration", ErrSetting)
	}
	// Two names that differ only in case would be one worker's page.
	if !strings.EqualFold(to, name) {
		taken, err := s.takenNames(ctx, nil)
		if err != nil {
			return err
		}
		if taken[strings.ToLower(to)] {
			return ErrNameTaken
		}
	}
	if err := s.keys.RenameMachine(ctx, name, to, func(q *db.Queries) error {
		return settingChanged(q.RenameWorker(ctx, db.RenameWorkerParams{NewName: to, OldName: name}))
	}); err != nil {
		return err
	}
	s.change(name, func(wk *worker) {
		wk.name.Store(&to)
		if tell {
			wk.tellLocked(unsent{name: true})
		}
	})
	s.log.Info("worker renamed", "worker", name, "new_worker", to)
	s.changed()
	return nil
}
