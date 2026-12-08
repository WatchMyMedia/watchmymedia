// Package stallreset resets the connection of a response whose bytes have
// stopped reaching the client, so the client asks again at once on a new
// connection instead of waiting out its own read timeout.
//
// A response can stall part way while every other connection between the
// same two machines is fine: the rest of the body sits in the server's send
// queue, the client hears nothing, and players wait 30 to 45 s before they
// give up on the read. On 2026-12-07 a Google TV Streamer on wired Ethernet
// got about a second of a six-second segment that was already made, waited
// its 45 s read timeout as its buffer ran down, and Automatic quality
// stepped down for a network that had nothing wrong with it. Asked again
// over a new connection, the same segment came at once.
//
// The watch reads the kernel's counters for the connection, not what the
// handler wrote: a body smaller than the socket's send buffer is handed to
// the kernel at once, the handler returns, and the stall happens after. So
// a watched response also waits, after its handler, until the client has
// acknowledged everything (Watch.Finish).
//
// Watch only responses that clients read to the end as fast as they
// arrive, such as HLS playlists and segments. A player whose buffer is full
// stops reading a progressive download on purpose, sometimes for minutes,
// and its connection would look stalled.
package stallreset

import (
	"context"
	"net"
	"syscall"
	"time"
)

type connKey struct{}

// WithConn is an http.Server ConnContext: it keeps each connection in the
// context of the requests that arrive on it, where Start finds it.
func WithConn(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, c)
}

// Stall describes a connection a watch reset.
type Stall struct {
	// Queued is how many bytes, sent or still to send, the client had not
	// acknowledged.
	Queued uint64
	// Idle is how long they had not moved.
	Idle time.Duration
	// Detail is what the kernel said about the connection, as slog
	// key-value pairs: the retransmission timeout, the client's receive
	// window where the kernel says it, and the like.
	Detail []any
}

// minMove is how many bytes must move for a connection to count as
// moving. macOS counts its zero-window probes, a byte each, as data sent.
const minMove = 4 << 10

// maxDrainPoll is the longest Finish waits between looks at the queue,
// and so the most it can delay the next request on the connection once
// the client has everything.
const maxDrainPoll = 20 * time.Millisecond

// Watch is one response's watch on its connection. Start it before the
// handler writes and Finish it once, after the response is flushed.
type Watch struct {
	conn   *net.TCPConn
	raw    syscall.RawConn
	after  time.Duration
	report func(Stall)
	finish chan struct{}
	done   chan struct{}
}

// Start watches the connection ctx's request arrived on (WithConn). Once
// bytes are queued on it and less than 4 KiB has moved for after, it
// resets the connection, which fails the client's read at once and the
// handler's write, and calls report from its own goroutine.
//
// It returns nil, which Finish accepts, when ctx has no TCP connection or
// this platform's kernel doesn't say what has moved (Windows).
func Start(ctx context.Context, after time.Duration, report func(Stall)) *Watch {
	c, ok := ctx.Value(connKey{}).(*net.TCPConn)
	if !ok {
		return nil
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return nil
	}
	if _, err := read(raw); err != nil {
		return nil
	}
	w := &Watch{conn: c, raw: raw, after: after, report: report, finish: make(chan struct{}), done: make(chan struct{})}
	go w.run(ctx)
	return w
}

// Finish waits until the client has acknowledged every byte queued on the
// connection, the watch has reset it, the connection has closed or the
// request has ended, and then stops the watch. Flush the response first,
// so that all of it is in the queue.
func (w *Watch) Finish() {
	if w == nil {
		return
	}
	close(w.finish)
	<-w.done
}

func (w *Watch) run(ctx context.Context) {
	defer close(w.done)
	poll := max(w.after/20, time.Millisecond)
	t := tracker{after: w.after}
	timer := time.NewTimer(poll)
	defer timer.Stop()
	finish := w.finish
	var drain time.Duration
	for {
		s, err := read(w.raw)
		if err != nil {
			return // closed
		}
		now := time.Now()
		if t.observe(now, s) {
			_ = w.conn.SetLinger(0) // close with a reset, not a FIN queued behind the stuck bytes
			_ = w.conn.Close()
			if w.report != nil {
				w.report(Stall{Queued: s.queued, Idle: now.Sub(t.since), Detail: s.kernel.attrs()})
			}
			return
		}
		wait := poll
		if finish == nil {
			if s.queued == 0 {
				return
			}
			drain = min(max(2*drain, time.Millisecond), maxDrainPoll)
			wait = drain
		}
		timer.Reset(wait)
		select {
		case <-ctx.Done():
			return
		case <-finish:
			finish = nil // look again at once
		case <-timer.C:
		}
	}
}

// sample is what the kernel says about a connection at one moment.
type sample struct {
	// queued is how many bytes in the send queue, sent or not, the client
	// has not acknowledged.
	queued uint64
	// progress grows as data moves: the bytes the client has acknowledged
	// on Linux, the new bytes sent on macOS.
	progress uint64
	// known is false where progress means nothing: Linux before 4.1
	// reports no acknowledged bytes.
	known  bool
	kernel kernelInfo
}

// tracker decides from a connection's samples whether it has stalled.
type tracker struct {
	after time.Duration
	since time.Time // when bytes last moved, or the queue was last empty
	prev  sample
	moved uint64 // bytes moved since since
	seen  bool
}

// observe takes the sample made at now and reports whether bytes have been
// queued for after with less than minMove of them moving.
func (t *tracker) observe(now time.Time, s sample) bool {
	if !t.seen || s.queued == 0 || !s.known {
		t.seen, t.since, t.moved, t.prev = true, now, 0, s
		return false
	}
	if s.progress > t.prev.progress {
		t.moved += s.progress - t.prev.progress
	}
	if s.queued < t.prev.queued {
		t.moved += t.prev.queued - s.queued
	}
	t.prev = s
	if t.moved >= minMove {
		t.since, t.moved = now, 0
		return false
	}
	return now.Sub(t.since) >= t.after
}
