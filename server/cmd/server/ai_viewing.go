package main

import (
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/api"
)

// startAIViewing builds what viewers' AI routes read: recaps, Ask the
// library, Tonight and questions while watching. The channel closes when
// its background work has ended; nil when it has none.
func startAIViewing(_ aiInputs, _ ai.Gateway) (api.AIViewingDeps, <-chan struct{}, error) {
	return api.AIViewingDeps{}, nil, nil
}
