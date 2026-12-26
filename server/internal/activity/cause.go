package activity

import (
	"fmt"
	"time"
)

// What a wait was down to, told from what the server holds of the play when
// it waits. It is a guess from two measurements, kept with them, so that it
// can be read against what the play's log says before anyone is shown it.
// Where neither measurement says, the cause is not known: a wait is never
// put down to something for want of another answer.

// The causes of a wait. Not known is "".
const (
	// CauseServer is the stream this server, or a worker of its, was making
	// not being ahead of the viewer.
	CauseServer = "server"
	// CauseConnection is the link being slower than the stream needs.
	CauseConnection = "connection"
)

const (
	// behindLead is how little of the stream may be made past what the
	// player has asked for, for the making to be what the player waits for:
	// under a segment of it.
	behindLead = 3 * time.Second
	// linkFresh is how old a player's estimate of its link may be and still
	// say how fast the link is now.
	linkFresh = 30 * time.Second
	// linkMost is the fastest link an estimate is taken to mean: players
	// send what they like.
	linkMost = int64(100e9)
)

// conditions are what the server holds of a running play at one report.
type conditions struct {
	// making is set while a session makes the play's stream and has not
	// made all of it.
	making bool
	// speed is that session's, as a multiple of real time; 0 is not known.
	speed float64
	// lead is how much of the stream is made past what the player has asked
	// for; nil is not known.
	lead *int64
	// linkBps is the link's speed, by the player's own fresh estimate; it
	// has none while the server's upload limit holds the play back, since
	// the player measures that limit then. needsBps is what the stream
	// needs. 0 is not known.
	linkBps, needsBps int64
	// late is set once a wait has seen the stream behind, at any report.
	late bool
}

// behind says the stream was not made ahead of the viewer: the player had
// asked for all there was, or with that not known, the making ran slower
// than the title plays.
func (c conditions) behind() bool {
	switch {
	case c.late:
		return true
	case !c.making:
		return false
	case c.lead != nil:
		return *c.lead < behindLead.Milliseconds()
	}
	return c.speed > 0 && c.speed < 1
}

// slow says the link was slower than the stream needs.
func (c conditions) slow() bool {
	return c.linkBps > 0 && c.needsBps > 0 && c.linkBps < c.needsBps
}

// measured says both rates are known.
func (c conditions) measured() bool { return c.linkBps > 0 && c.needsBps > 0 }

// during folds a later report's conditions into those a wait has seen: it
// was behind if it ever was, and its link is the slowest seen against what
// the stream needed then.
func (c conditions) during(next conditions) conditions {
	out := c
	out.late = c.behind() || next.behind()
	// next is slower when its link carries less of its stream.
	if next.measured() && (!c.measured() || float64(next.linkBps)*float64(c.needsBps) < float64(c.linkBps)*float64(next.needsBps)) {
		out.linkBps, out.needsBps = next.linkBps, next.needsBps
	}
	return out
}

// cause is what a wait under these conditions was down to. The server's own
// lateness is asked first: a player that waits for a segment still being
// made measures a slow link too.
func (c conditions) cause() string {
	switch {
	case c.behind():
		return CauseServer
	case c.slow():
		return CauseConnection
	}
	return ""
}

// mostly is the cause most of some counted waiting had, of what was the
// server's, the connection's and in all: the one with more than the other
// and no less than what has no known cause.
func mostly(serverMs, connectionMs, waitedMs int64) string {
	unknown := waitedMs - serverMs - connectionMs
	switch {
	case serverMs > connectionMs && serverMs >= unknown:
		return CauseServer
	case connectionMs > serverMs && connectionMs >= unknown:
		return CauseConnection
	}
	return ""
}

// mostlySQL is mostly as a condition's value in a query, of the three
// columns or sums given.
func mostlySQL(serverMs, connectionMs, waitedMs string) string {
	return fmt.Sprintf(`CASE
		WHEN %[1]s > %[2]s AND %[1]s >= COALESCE(%[3]s, 0) - %[1]s - %[2]s THEN '%[4]s'
		WHEN %[2]s > %[1]s AND %[2]s >= COALESCE(%[3]s, 0) - %[1]s - %[2]s THEN '%[5]s'
		ELSE '' END`, serverMs, connectionMs, waitedMs, CauseServer, CauseConnection)
}
