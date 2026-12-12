package main

import (
	"log/slog"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/api"
	"watchmymedia/server/internal/config"
)

// startAIMatching builds what the matching routes and a play's log read:
// the record of match changes, the server's checks of matched files, Find
// matches and its proposals, and the explanation of a play. The channel
// closes when its background work has ended; nil when it has none.
func startAIMatching(_ aiInputs, _ ai.Gateway) (api.AIMatchingDeps, <-chan struct{}, error) {
	return api.AIMatchingDeps{}, nil, nil
}

// withPlayLog returns the logger the server logs through from here on,
// which may also keep each play's lines for its page in Activity. It is
// called once, before anything logs.
func withPlayLog(_ config.Config, log *slog.Logger) *slog.Logger {
	return log
}
