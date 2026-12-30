package activity

import (
	"context"

	"watchmymedia/server/internal/netguard"
)

// outsideSQL is whether a play came from the internet, as Activity names a
// network (not at home, not on the tailnet), from an address the server
// knows, on one of the days from the one given or now. A play through a
// proxy that names no client is kept as remote with no address: that says
// nothing of where it came from, so it doesn't count.
//
// The daily totals say which days had plays from the internet, and only
// those days' plays are read for one with an address (plays_day_idx), so a
// server whose plays are all at home reads none; few plays are open. A day
// whose plays the history no longer keeps isn't counted.
const outsideSQL = `
	SELECT EXISTS (
	        SELECT 1 FROM plays INDEXED BY plays_day_idx
	        WHERE local_day IN (SELECT local_day FROM activity_daily WHERE local_day >= ? AND network = '` + netguard.NetRemote + `')
	          AND network = '` + netguard.NetRemote + `' AND ip != '')
	    OR EXISTS (SELECT 1 FROM plays INDEXED BY plays_open_idx WHERE stopped_at IS NULL AND network = '` + netguard.NetRemote + `' AND ip != '')`

// PlayedFromOutside reports whether a play in the last days, today among
// them, came from the internet, from an address the server knows.
func (t *Tracker) PlayedFromOutside(ctx context.Context, days int) (bool, error) {
	var found bool
	err := t.db.QueryRowContext(ctx, outsideSQL, t.firstDay(days)).Scan(&found)
	return found, err
}
