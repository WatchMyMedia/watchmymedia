package activity

import (
	"context"

	"watchmymedia/server/internal/netguard"
)

// outsideSQL is whether a play came from the internet, as Activity names a
// network (not at home, not on the tailnet), on one of the days from the
// one given or now: the daily totals hold each ended play's network, and
// few plays are open. Both are read by their own keys and indexes, so the
// question costs a few rows however long the history is.
const outsideSQL = `
	SELECT EXISTS (SELECT 1 FROM activity_daily WHERE local_day >= ? AND network = '` + netguard.NetRemote + `')
	    OR EXISTS (SELECT 1 FROM plays INDEXED BY plays_open_idx WHERE stopped_at IS NULL AND network = '` + netguard.NetRemote + `')`

// PlayedFromOutside reports whether a play in the last days, today among
// them, came from the internet. A play with no address, as one through a
// proxy that names no client, counts: Activity keeps it as remote.
func (t *Tracker) PlayedFromOutside(ctx context.Context, days int) (bool, error) {
	var found bool
	err := t.db.QueryRowContext(ctx, outsideSQL, t.firstDay(days)).Scan(&found)
	return found, err
}
