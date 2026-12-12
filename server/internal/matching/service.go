package matching

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/watchstate"
)

// Options are what the service works with.
type Options struct {
	Conn     *sql.DB
	Queries  *db.Queries
	Matcher  *metadata.Matcher
	Watch    *watchstate.Service
	Settings *settings.Store
	Bus      *events.Bus
	// Gateway is how Find matches asks a model; ai.Off without one.
	Gateway ai.Gateway
	// RunChanged tells admins a Find matches run moved on
	// (match.run.changed); the API owns the event's type.
	RunChanged func(libraryID, runID int64)
	Log        *slog.Logger
	// Now is the clock; time.Now without one.
	Now func() time.Time
}

// Service keeps the record of match changes, runs the checks and Find
// matches. Give it to the matcher with Matcher.SetChanges.
type Service struct {
	o   Options
	q   *db.Queries
	log *slog.Logger

	// ctx is the server's: background work runs under it, and ends with it.
	ctx context.Context
	wg  sync.WaitGroup

	mu sync.Mutex
	// pending holds the watched marks a file's change moved, until its
	// transaction commits.
	pending map[pendingKey]pendingMarks

	checks checkRunner
	runs   runRegistry
}

// New makes the service. Background work (the checks, Find matches runs)
// runs under ctx; Wait waits for it once ctx ends.
func New(ctx context.Context, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Gateway == nil {
		o.Gateway = ai.Off{}
	}
	s := &Service{o: o, q: o.Queries, log: o.Log, ctx: ctx, pending: map[pendingKey]pendingMarks{}}
	s.checks.init()
	s.runs.init()
	return s
}

// Wait waits for the background work to end, after the server's context
// has.
func (s *Service) Wait() { s.wg.Wait() }

// go runs f in the background under the server's context.
func (s *Service) goBackground(f func(ctx context.Context)) {
	s.wg.Go(func() { f(s.ctx) })
}

func (s *Service) stamp() string { return db.FormatTime(s.o.Now()) }

// libraryChanged tells clients a library's matches or checks changed.
func (s *Service) libraryChanged(libraryID int64) {
	if s.o.Bus != nil {
		s.o.Bus.Publish(events.Event{Type: "library.changed", Data: scanner.LibraryChanged{LibraryID: libraryID}})
	}
}

func (s *Service) runChanged(libraryID, runID int64) {
	if s.o.RunChanged != nil {
		s.o.RunChanged(libraryID, runID)
	}
}

// ErrNotFound is no such change, run, proposal, file or library.
var ErrNotFound = errors.New("not found")

// Conflict is a request refused as things are, with the reason in words
// for the person.
type Conflict struct{ Words string }

func (c *Conflict) Error() string { return c.Words }

func conflict(words string) error { return &Conflict{Words: words} }
