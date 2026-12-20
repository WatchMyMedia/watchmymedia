package workers

import (
	"context"
	"net"
	"slices"
	"sync"
)

// The control address's connections. Any account on the machine can
// connect to a loopback port, and connections are told apart by what they
// send. One whose request carried the full token is the admin's app's, or
// an updater's, and is never closed to make room. The others hold
// controlShared of the controlConns places at most, and past that one of
// them is closed to take the next: the oldest that has sent nothing, or
// only a refused request, and only when every one has shown the users'
// token, one of those. So connections held open without a token close
// neither the app's open connections nor a held status of the users'
// token (the tray of a Windows PC's worker service, which reads no other).
//
// The users' token every account of such a PC may read, so on Windows
// those are told apart by the session of the process at their other end
// (connSessions): the one closed is the oldest of the session holding the
// most, and one session's connections close another's only once none
// holds more than it does. The session is read only then, so no request
// waits for it. The TCP table names a connection's process and the list
// of processes its session; the worker service's account may not open
// another account's process, nor its token, but needs neither. Linux
// would say whose a connection is (sock_diag, /proc/net/tcp), and macOS
// through no public call; the apps that use the address are on Macs and
// PCs, and a Mac's worker runs as the account that uses it.
//
// A new connection has shown nothing yet: the app's next one gets a
// place, but a flood of thousands a second can close it before its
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
	// sessions is the session at the other end of each connection
	// (connSessions), or nil where they aren't told apart.
	sessions func([]net.Conn) []int64
}

// noSession is a connection whose session isn't known.
const noSession = -1

func newControlListener(ln net.Listener) *controlListener {
	return &controlListener{Listener: ln, places: make(chan struct{}, controlConns), done: make(chan struct{}), sessions: controlSessions}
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
	cc := &controlConn{Conn: c, l: l, session: noSession}
	out := l.makeRoom()
	l.mu.Lock()
	l.shared = append(l.shared, cc)
	l.mu.Unlock()
	if out != nil {
		_ = out.Close()
	}
	return cc, nil
}

// makeRoom takes out of the shared connections, when they hold their
// share, the one to close for the next: the oldest that has shown no
// token, or when every one has shown the users' token, the oldest of the
// session holding the most. Accept alone calls it.
func (l *controlListener) makeRoom() *controlConn {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.shared) < controlShared {
		return nil
	}
	i := slices.IndexFunc(l.shared, func(s *controlConn) bool { return !s.users })
	if i < 0 {
		if l.readSessionsLocked(); len(l.shared) < controlShared {
			return nil
		}
		count := map[int64]int{}
		most := 0
		for _, s := range l.shared {
			count[s.session]++
			most = max(most, count[s.session])
		}
		i = slices.IndexFunc(l.shared, func(s *controlConn) bool { return count[s.session] == most })
	}
	out := l.shared[i]
	l.shared = slices.Delete(l.shared, i, i+1)
	return out
}

// readSessionsLocked reads the session of each shared connection not read
// yet, once, without l.mu: a connection's session doesn't change.
func (l *controlListener) readSessionsLocked() {
	if l.sessions == nil {
		return
	}
	var unread []*controlConn
	var conns []net.Conn
	for _, s := range l.shared {
		if !s.sessionRead {
			unread = append(unread, s)
			conns = append(conns, s.Conn)
		}
	}
	if len(unread) == 0 {
		return
	}
	l.mu.Unlock()
	sessions := l.sessions(conns)
	l.mu.Lock()
	for i, s := range unread {
		s.session, s.sessionRead = sessions[i], true
	}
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
	// users is that a request on it carried the users' token, and session
	// the session at its other end once read (sessionRead). Under l.mu.
	users       bool
	session     int64
	sessionRead bool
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
