package logline

import (
	"context"
	"sync/atomic"
)

// Request is what is learned of a request while the server answers it, for
// the lines about it.
type Request struct {
	known atomic.Bool
	// Code and Why say what became of it, for its own line, where the
	// status alone doesn't. The goroutine that answers it sets them.
	Code, Why string
}

// Known reports whether somebody or something the server knows made it: a
// signed-in person, an app the server is connected to, or the log's key.
// What is logged for any other is a stranger's doing, who can have as much
// logged as they like (Line.Outside).
func (r *Request) Known() bool { return r.known.Load() }

type requestKey struct{}

// ForRequest returns ctx for a request, with what is learned of it.
func ForRequest(ctx context.Context) (context.Context, *Request) {
	r := &Request{}
	return context.WithValue(ctx, requestKey{}, r), r
}

// RequestOf is what is known of the request ctx belongs to; nil for none.
func RequestOf(ctx context.Context) *Request {
	r, _ := ctx.Value(requestKey{}).(*Request)
	return r
}

// Known notes that the server knows who made the request of ctx.
func Known(ctx context.Context) {
	if r := RequestOf(ctx); r != nil {
		r.known.Store(true)
	}
}

// BecauseOf notes why the request of ctx ends as it does.
func BecauseOf(ctx context.Context, code, why string) {
	if r := RequestOf(ctx); r != nil {
		r.Code, r.Why = code, why
	}
}
