package main

import "io"

// lastToClose is what serve closes after everything else, in this order:
// the workers server, once there is one, which returns only when what it
// still writes (each worker's record saying when it left) is written,
// and then the database.
type lastToClose struct {
	workers  interface{ Close() }
	database io.Closer
}

// close closes the workers server and then the database.
func (l *lastToClose) close() {
	if l.workers != nil {
		l.workers.Close()
	}
	_ = l.database.Close()
}
