package main

import (
	"testing"
	"time"
)

// closer stands in for the workers server or the database, noting when
// it is closed and holding Close until hold is closed.
type closer struct {
	name  string
	hold  chan struct{}
	order chan string
}

func (c closer) Close() {
	c.order <- c.name + " closing"
	if c.hold != nil {
		<-c.hold
	}
	c.order <- c.name + " closed"
}

type database struct{ closer }

func (d database) Close() error {
	d.closer.Close()
	return nil
}

// serve closes the database only once the workers server's Close has
// returned: it waits for what it still writes, a left worker's record,
// which a closed database would refuse. The kept log stops in between, so
// it has that worker's line. And with neither made (serve returned
// before), the database still closes.
func TestDatabaseClosesAfterTheWorkersServer(t *testing.T) {
	order := make(chan string, 8)
	hold := make(chan struct{})
	last := &lastToClose{workers: closer{name: "workers", hold: hold, order: order}, log: closer{name: "log", order: order}.Close, database: database{closer{name: "database", order: order}}}
	closed := make(chan struct{})
	go func() {
		last.close()
		close(closed)
	}()
	if got := <-order; got != "workers closing" {
		t.Fatalf("first: %s", got)
	}
	select {
	case got := <-order:
		t.Fatalf("while the workers server was closing: %s", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(hold)
	<-closed
	for _, want := range []string{"workers closed", "log closing", "log closed", "database closing", "database closed"} {
		if got := <-order; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	alone := &lastToClose{database: database{closer{name: "database", order: order}}}
	alone.close()
	if got := <-order; got != "database closing" {
		t.Errorf("with no workers server: %s", got)
	}
}
