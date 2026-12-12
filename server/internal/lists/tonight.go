package lists

import "watchmymedia/server/internal/db"

// KindTonight is a person's Tonight row: titles from the library an AI
// model picked for them, each with a reason, at most once a day. No source
// fetches it and no list route changes it: the person turns it on and off
// with its own switch, and the server writes its entries (internal/api's
// ai_tonight.go).
const KindTonight = "tonight"

// IsTonight is whether l is a Tonight row's list.
func IsTonight(l db.MediaList) bool { return l.SourceKind == KindTonight }
