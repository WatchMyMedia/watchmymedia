package workers

import (
	"context"
	"net"
	"slices"
	"sync"
)

// The control address's connections. Any account on the machine can
// connect to a loopback port. Linux would say whose a connection is in
// one call (sock_diag, or /proc/net/tcp), but the apps that use the
// address are on Macs and Windows PCs: macOS says it through no public
// call, and Windows names only the process, which the worker service's
// own account (NT SERVICE\...) may not open when it is another account's,
// nor its token, nor list other sessions' processes with their users. So
// connections are told apart by what they send. One whose request
// carried the full token is the admin's app's, or an updater's, and is
// never closed to make room. The others hold controlShared of the
// controlConns places at most, and past that one of them is closed to
// take the next: the oldest that has sent nothing, or only a refused
// request, and only when every one has shown the users' token, the oldest
// of those. So connections held open without a token close neither the
// app's open connections nor a held status of the users' token (the tray
// of a Windows PC's worker service, which reads no other); connections
// that show the users' token, which every account of such a PC may read,
// still can. A new connection has shown nothing yet: the app's next one
// gets a place, but a flood of thousands a second can close it before its
// request is read (2 of 3000 requests, with 32 threads opening 23,000
// connections a second), and the apps then read the status again.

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
	var out *controlConn
	if len(l.shared) >= controlShared {
		i := max(slices.IndexFunc(l.shared, func(s *controlConn) bool { return !s.users }), 0)
		out = l.shared[i]
		l.shared = slices.Delete(l.shared, i, i+1)
	}
	l.shared = append(l.shared, cc)
	l.mu.Unlock()
	if out != nil {
		_ = out.Close()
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
	// users is that a request on it carried the users' token. Under l.mu.
	users bool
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

// showedUsersToken marks the connection of a request that carried the
// users' token as one closed to make room only after those that showed
// nothing.
func showedUsersToken(ctx context.Context) {
	if c, ok := ctx.Value(controlConnKey{}).(*controlConn); ok {
		c.l.mu.Lock()
		c.users = true
		c.l.mu.Unlock()
	}
}
