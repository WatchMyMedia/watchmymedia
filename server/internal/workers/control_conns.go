package workers

import (
	"context"
	"net"
	"slices"
	"sync"
)

// The control address's connections. Any account on the machine can
// connect to a loopback port, and nothing in a TCP connection says whose
// it is: the account behind a source port takes a search of the kernel's
// table of connections, done differently on each system, which Windows
// answers with a process and macOS through no public call. So they are
// told apart by what they send. One whose request carried the full token
// is the admin's app's, or an updater's, and is never closed to make
// room. The others (no request yet, or only the users' token or none)
// hold controlShared of the controlConns places at most, and past that
// the oldest of them is closed to take the next: connections held open
// without the token keep neither the app's open connections out nor its
// next one.

// controlShared is how many of the control address's connections those
// that haven't shown the full token hold at most.
const controlShared = controlConns / 2

// controlListener takes the control address's connections, controlConns
// at once, of which controlShared that haven't shown the full token.
type controlListener struct {
	net.Listener
	places chan struct{}
	done   chan struct{}
	closed sync.Once
	mu     sync.Mutex
	// shared are the connections that haven't shown the full token, the
	// oldest first.
	shared []*controlConn
}

func newControlListener(ln net.Listener) *controlListener {
	return &controlListener{Listener: ln, places: make(chan struct{}, controlConns), done: make(chan struct{})}
}

// Accept waits for a place, takes the next connection, and closes the
// oldest that hasn't shown the full token when they hold their share.
func (l *controlListener) Accept() (net.Conn, error) {
	select {
	case l.places <- struct{}{}:
	case <-l.done:
		return nil, net.ErrClosed
	}
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.places
		return nil, err
	}
	cc := &controlConn{Conn: c, l: l}
	l.mu.Lock()
	var oldest *controlConn
	if len(l.shared) >= controlShared {
		oldest = l.shared[0]
		l.shared = l.shared[1:]
	}
	l.shared = append(l.shared, cc)
	l.mu.Unlock()
	if oldest != nil {
		_ = oldest.Close()
	}
	return cc, nil
}

func (l *controlListener) Close() error {
	l.closed.Do(func() { close(l.done) })
	return l.Listener.Close()
}

// controlConn is a connection to the control address.
type controlConn struct {
	net.Conn
	l      *controlListener
	closed sync.Once
}

// unshare takes c out of the connections that haven't shown the full
// token.
func (c *controlConn) unshare() {
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	c.l.shared = slices.DeleteFunc(c.l.shared, func(s *controlConn) bool { return s == c })
}

func (c *controlConn) Close() error {
	err := c.Conn.Close()
	c.closed.Do(func() {
		c.unshare()
		<-c.l.places
	})
	return err
}

// controlConnKey is the context key of a request's connection.
type controlConnKey struct{}

// withControlConn is a connection's context, with the connection.
func withControlConn(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, controlConnKey{}, c)
}

// showedToken marks the connection of a request that carried the full
// token as one never closed to make room.
func showedToken(ctx context.Context) {
	if c, ok := ctx.Value(controlConnKey{}).(*controlConn); ok {
		c.unshare()
	}
}
