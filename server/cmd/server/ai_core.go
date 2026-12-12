package main

import (
	"fmt"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/core"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/ai/provider"
	"watchmymedia/server/internal/api"
)

// startAICore builds the Gateway every feature asks a model through, and
// what the key and settings routes read: the key store, the switches,
// each person's access, the limit and the use counts. The channel closes
// when its background work has ended; nil when it has none.
//
// The keys are files in a folder of the data folder that backups leave
// out, never rows in the database. Nothing is sent anywhere by building
// this: a provider is called only when a key is checked or a feature asks.
func startAICore(in aiInputs) (ai.Gateway, api.AIKeysDeps, <-chan struct{}, error) {
	keys, err := keystore.Open(in.cfg.DataDir)
	if err != nil {
		return nil, api.AIKeysDeps{}, nil, fmt.Errorf("open the AI key store: %w", err)
	}
	svc := core.New(core.Options{
		DB: in.conn, Queries: in.queries, Keys: keys, Provider: provider.New(), Log: in.log,
		Changed: api.PublishAIChanged(in.bus),
	})
	// The sweep of key files no record names, and of old counts, runs at
	// start and once a day, until the server stops.
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(in.ctx)
	}()
	return svc, api.AIKeysDeps{Core: svc}, done, nil
}
