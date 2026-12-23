package main

import (
	"context"
	"database/sql"
	"log/slog"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/api"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/lists"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/playlog"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/serverlog"
	"watchmymedia/server/internal/settings"
	onlinesubs "watchmymedia/server/internal/subtitles"
	"watchmymedia/server/internal/tmdb"
	"watchmymedia/server/internal/watchstate"
)

// The AI features' services are built here, each area's in a file of its
// own, so the areas are changed apart: the keys and the core that asks
// models (ai_core.go), matching and a play's log (ai_matching.go), and
// what viewers see (ai_viewing.go). This file is what they share; change
// it only by adding to it.

// aiInputs are the parts of the server the AI features are built from.
type aiInputs struct {
	// ctx ends when the server shuts down: background work runs under it,
	// and the wait a builder returns ends once that work has.
	ctx     context.Context
	cfg     config.Config
	version string
	log     *slog.Logger

	conn     *sql.DB
	queries  *db.Queries
	settings *settings.Store
	bus      *events.Bus
	auth     *auth.Service
	access   *access.Service

	tmdb         *tmdb.Client
	matcher      *metadata.Matcher
	scanner      *scanner.Scanner
	watch        *watchstate.Service
	activity     *activity.Tracker
	lists        *lists.Service
	integrations *integrations.Service

	playback  *playback.Manager
	prober    *probe.Prober
	subtitles *playback.Subtitles
	online    *onlinesubs.Service

	// playLines keeps each play's lines for its page in Activity; nil
	// keeps none. playOf finds a session's play, and keptLog is given the
	// lines a play's log has that nothing logged.
	playLines *playlog.Keeper
	playOf    func(session string) string
	keptLog   *serverlog.Log
}

// startAI builds the AI features' services and starts their background
// work. The second value waits for that work to end, until ctx does, and
// says what did not stop in time.
func startAI(in aiInputs) (api.AIDeps, func(ctx context.Context), error) {
	gateway, keys, coreDone, err := startAICore(in)
	if err != nil {
		return api.AIDeps{}, nil, err
	}
	matching, matchingDone, err := startAIMatching(in, gateway)
	if err != nil {
		return api.AIDeps{}, nil, err
	}
	viewing, viewingDone, err := startAIViewing(in, gateway)
	if err != nil {
		return api.AIDeps{}, nil, err
	}
	wait := func(ctx context.Context) {
		for _, w := range []struct {
			done <-chan struct{}
			what string
		}{
			{coreDone, "the AI keys and use counts"},
			{matchingDone, "Find matches"},
			{viewingDone, "recaps and Tonight"},
		} {
			if w.done == nil {
				continue
			}
			select {
			case <-w.done:
			case <-ctx.Done():
				in.log.Warn(w.what + " did not stop in time")
			}
		}
	}
	return api.AIDeps{Gateway: gateway, Keys: keys, Matching: matching, Viewing: viewing}, wait, nil
}

// The compiler holds each builder to the Gateway: every feature asks a
// model through the one the core returns, and through nothing else.
var _ ai.Gateway = ai.Off{}
