package api

import "context"

// What viewers see of AI: Recap (ai_recap.go), Ask the library (ai_ask.go)
// and the library filters it reads with (library_filters.go), Tonight
// (ai_tonight.go) and questions while watching (ai_scene.go). Together
// they are the viewers' area's part of the API; this file holds what the
// five share.
//
// Every one of them is built as the person who asks, from what they can
// see: a title outside someone's limits is refused before any call, and is
// never in a list, a shortlist or an answer. What comes back from a model
// is a form the server checks against what it sent, or text shown as plain
// text. Each answer says it was made by AI and what from.

// AIViewingDeps are the services behind Recap, Ask, Tonight and questions
// while watching.
type AIViewingDeps struct{}

// recapsKept counts the recaps kept on this server, for what turning AI off
// leaves stored (ServerAI.kept).
func recapsKept(_ context.Context, _ Deps) (int64, error) {
	// None is kept until Recap is built.
	return 0, nil
}
