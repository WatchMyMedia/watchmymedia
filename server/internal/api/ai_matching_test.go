package api

import "testing"

// The operations of matching and of a play's log that are declared and
// not built yet, asked as an admin. Take one off as it is built.
func TestAIMatchingNotBuiltYet(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	checkNotBuilt(t, srv, srv.client, []aiCall{
		// The record of match changes.
		{id: "listMatchChanges"},
		{id: "undoMatchChange"},
		{id: "undoMatchRun"},
		// The server's checks of matched files.
		{id: "listMatchChecks"},
		{id: "runMatchChecks"},
		{id: "acceptFileMatch"},
		// The evidence.
		{id: "getMatchEvidence"},
		{id: "getTMDBShowEpisodes"},
		// Find matches.
		{id: "estimateFindMatches", body: `{"scope":"unmatched"}`},
		{id: "startFindMatches", body: `{"scope":"unmatched"}`},
		{id: "getFindMatches"},
		{id: "stopFindMatches"},
		{id: "applyMatchProposal", body: `{}`},
		{id: "applyReadyMatchProposals"},
		{id: "dismissMatchProposal"},
		{id: "discardMatchProposals"},
		// A play's log.
		{id: "getPlayLog"},
		{id: "explainPlay"},
	})
}
