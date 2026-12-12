package main

import (
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/api"
)

// startAICore builds the Gateway every feature asks a model through, and
// what the key and settings routes read: the key store, the switches,
// each person's access, the limit and the use counts. The channel closes
// when its background work has ended; nil when it has none.
func startAICore(_ aiInputs) (ai.Gateway, api.AIKeysDeps, <-chan struct{}, error) {
	// Until the core is built, AI is off: no key is stored, and no
	// feature can ask.
	return ai.Off{}, api.AIKeysDeps{}, nil, nil
}
