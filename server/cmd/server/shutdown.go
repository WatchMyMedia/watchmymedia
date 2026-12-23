package main

import "io"

// lastToClose is what serve closes after everything else, in this order:
// the workers server, once there is one, which returns only when what it
// still writes (each worker's record saying when it left) is written,
// the kept log, so it has the lines of all that stopping, and then the
// database.
type lastToClose struct {
	workers  interface{ Close() }
	log      func() // stops it and waits; nil before it starts
	database io.Closer
}

// close closes them in that order.
func (l *lastToClose) close() {
	if l.workers != nil {
		l.workers.Close()
	}
	if l.log != nil {
		l.log()
	}
	_ = l.database.Close()
}
