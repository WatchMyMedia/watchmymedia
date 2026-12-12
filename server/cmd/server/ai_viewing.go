package main

import (
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/api"
)

// startAIViewing builds what viewers' AI routes read: recaps, Ask the
// library, Tonight and questions while watching. Each asks the Gateway the
// API is given, so the gateway here is not kept. The channel closes when
// its background work (a recap someone left the page for, a day's Tonight
// picks) has ended after the server's context did.
func startAIViewing(in aiInputs, _ ai.Gateway) (api.AIViewingDeps, <-chan struct{}, error) {
	viewing, done := api.NewAIViewing(in.ctx, in.cfg.FFmpeg.FFmpeg)
	return viewing, done, nil
}
