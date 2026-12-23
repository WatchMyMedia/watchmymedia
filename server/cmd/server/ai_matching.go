package main

import (
	"sync"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/api"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/matching"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/playlog"
)

// startAIMatching builds what the matching routes and a play's log read:
// the record of match changes, the server's checks of matched files, Find
// matches and its proposals, and the explanation of a play. The channel
// closes when its background work has ended; nil when it has none.
func startAIMatching(in aiInputs, gateway ai.Gateway) (api.AIMatchingDeps, <-chan struct{}, error) {
	svc := matching.New(in.ctx, matching.Options{
		Conn: in.conn, Queries: in.queries, Matcher: in.matcher, Watch: in.watch, Settings: in.settings, Bus: in.bus,
		Gateway: gateway, RunChanged: api.MatchRunPublisher(in.bus), Log: logline.In(in.log, logline.Scope{Part: logline.Library}),
	})
	// A run the server stopped in the middle of, by shutting down, ends
	// as stopped with the proposals it made.
	if err := svc.StopLeft(in.ctx); err != nil {
		in.log.Warn("could not end Find matches runs left running", "err", err)
	}
	if in.matcher != nil {
		in.matcher.SetChanges(svc)
	}

	var wg sync.WaitGroup
	if in.bus != nil {
		// The checks run again after a match run, which follows every scan
		// that found a change.
		ch, cancel := in.bus.Subscribe()
		wg.Go(func() {
			defer cancel()
			for {
				select {
				case <-in.ctx.Done():
					return
				case e, ok := <-ch:
					if !ok {
						return
					}
					if f, ok := e.Data.(metadata.MatchFinished); ok && e.Type == "match.finished" {
						svc.RunChecks(f.LibraryID)
					}
				}
			}
		})
	}

	var keeperDone <-chan struct{}
	if in.playLines != nil {
		o := playlog.Options{Conn: in.conn, Queries: in.queries, Resolve: in.playOf, Bus: in.bus, Gateway: gateway, Log: logline.In(in.log, logline.Scope{Part: logline.Playback})}
		if in.keptLog != nil {
			// What Activity saw of a play, which nothing logs.
			o.Also = in.keptLog.Take
		}
		keeperDone = in.playLines.Start(in.ctx, o)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		svc.Wait()
		if keeperDone != nil {
			<-keeperDone
		}
		close(done)
	}()
	return api.AIMatchingDeps{Matching: svc, PlayLog: in.playLines}, done, nil
}
