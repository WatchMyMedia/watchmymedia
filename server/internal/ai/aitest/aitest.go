// Package aitest is a stand-in ai.Gateway for tests: no provider, no key,
// scripted replies and errors, and a record of every call. Features test
// what they send and what they do with an answer through it; the real
// Gateway's own tests stand in for the providers instead.
package aitest

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"watchmymedia/server/internal/ai"
)

// Call is one call the Gateway was asked to make.
type Call struct {
	Person  ai.Person
	Feature ai.Feature
	Request ai.Request
}

// Gateway is a stand-in ai.Gateway. The zero value is not ready; New makes
// one with every feature on, on the server's key of a model that reads
// pictures and fills forms.
type Gateway struct {
	mu sync.Mutex
	// key is what Ready reports and replies carry.
	key ai.Key
	// errs is returned by Ready and Ask, for a feature or, under "", for
	// every feature without one of its own.
	errs map[ai.Feature]error
	// replies are each feature's scripted answers, in order; the last one
	// repeats.
	replies map[ai.Feature][]ai.Reply
	// respond, when set, answers in place of the scripts.
	respond func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error)
	// status, when set, is what Status says; else every feature is
	// available on key.
	status func(ai.Person) (ai.Status, error)
	calls  []Call
}

var _ ai.Gateway = (*Gateway)(nil)

// New is a Gateway with every feature on for everyone, on the server's key
// of a model that reads pictures and fills forms, answering empty replies
// until scripted.
func New() *Gateway {
	return &Gateway{
		key: ai.Key{Whose: ai.Server, Provider: ai.Anthropic, Model: "test-model", ModelName: "Test Model", Pictures: true, Forms: true,
			Price: &ai.Price{InputPerMillion: 5, OutputPerMillion: 25, CacheReadPerMillion: 0.5, CacheWritePerMillion: 6.25}},
		errs:    map[ai.Feature]error{},
		replies: map[ai.Feature][]ai.Reply{},
	}
}

// SetKey changes the key Ready reports and replies carry.
func (g *Gateway) SetKey(k ai.Key) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.key = k
}

// Key is the key Ready reports and replies carry.
func (g *Gateway) Key() ai.Key {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.key
}

// Script queues answers for f, in order; the last one repeats.
func (g *Gateway) Script(f ai.Feature, replies ...ai.Reply) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.replies[f] = append(g.replies[f], replies...)
}

// Fail makes Ready and Ask fail with err for f, or for every feature when f
// is ""; a nil err clears it.
func (g *Gateway) Fail(f ai.Feature, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		delete(g.errs, f)
		return
	}
	g.errs[f] = err
}

// Respond answers every call with fn, in place of the scripts: for a slow
// reply (block on the context), or an answer that depends on the request.
func (g *Gateway) Respond(fn func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.respond = fn
}

// SetStatus makes Status answer with fn; nil goes back to every feature
// being available on the key.
func (g *Gateway) SetStatus(fn func(ai.Person) (ai.Status, error)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.status = fn
}

// Calls is every call asked for so far, in order.
func (g *Gateway) Calls() []Call {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.calls)
}

// CallsFor is the calls asked for f.
func (g *Gateway) CallsFor(f ai.Feature) []Call {
	var out []Call
	for _, c := range g.Calls() {
		if c.Feature == f {
			out = append(out, c)
		}
	}
	return out
}

func (g *Gateway) errFor(f ai.Feature) error {
	if err, ok := g.errs[f]; ok {
		return err
	}
	return g.errs[""]
}

// Ask records the call, then fails as set by Fail, answers with Respond or
// gives the next scripted reply for f, with the Gateway's key on it. A
// picture or a schema the key's model can't take fails as the real one
// does.
func (g *Gateway) Ask(ctx context.Context, p ai.Person, f ai.Feature, r ai.Request) (ai.Reply, error) {
	g.mu.Lock()
	g.calls = append(g.calls, Call{Person: p, Feature: f, Request: r})
	if err := g.errFor(f); err != nil {
		g.mu.Unlock()
		return ai.Reply{}, err
	}
	key := g.key
	if (len(r.Picture) > 0 && !key.Pictures) || (len(r.Schema) > 0 && !key.Forms) {
		g.mu.Unlock()
		return ai.Reply{}, &ai.Error{Reason: ai.ReasonUnsupported, Key: &key}
	}
	if len(r.Schema) > 0 {
		// As the real Gateway does: a schema outside what every provider
		// takes fails here, not with the first person on another provider.
		if err := ai.CheckSchema(r.Schema); err != nil {
			g.mu.Unlock()
			return ai.Reply{}, err
		}
	}
	respond := g.respond
	var reply ai.Reply
	if q := g.replies[f]; len(q) > 0 {
		reply = q[0]
		if len(q) > 1 {
			g.replies[f] = q[1:]
		}
	}
	g.mu.Unlock()
	if respond != nil {
		var err error
		if reply, err = respond(ctx, p, f, r); err != nil {
			return ai.Reply{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return ai.Reply{}, &ai.Error{Reason: ai.ReasonProvider, Key: &key, Detail: "The request was cancelled.", Err: err}
	}
	reply.Key = key
	if reply.Stop == "" {
		reply.Stop = ai.StopEnd
	}
	return reply, nil
}

// Ready reports the Gateway's key, or the error set by Fail.
func (g *Gateway) Ready(_ context.Context, _ ai.Person, f ai.Feature) (ai.Key, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.errFor(f); err != nil {
		return ai.Key{}, err
	}
	return g.key, nil
}

// Status is what SetStatus set; else every feature that Fail hasn't made
// unavailable is available, on the Gateway's key, admin features to admins
// only.
func (g *Gateway) Status(_ context.Context, p ai.Person) (ai.Status, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.status != nil {
		return g.status(p)
	}
	s := ai.Status{State: ai.StateServer, Features: make([]ai.FeatureStatus, 0, len(ai.Features)),
		Key: &ai.StatusKey{Whose: string(g.key.Whose), Provider: string(g.key.Provider), ProviderName: g.key.Provider.Name(),
			Model: g.key.Model, ModelName: g.key.ModelName, Pictures: g.key.Pictures}}
	if g.key.Whose == ai.Own {
		s.State = ai.StateOwn
	}
	for _, f := range ai.Features {
		fs := ai.FeatureStatus{Feature: string(f), Available: true}
		if f.AdminOnly() && !p.Admin {
			fs.Available, fs.Reason = false, string(ai.ReasonAdminOnly)
		} else if r, ok := ai.ReasonOf(g.errFor(f)); ok && r.Unavailable() {
			fs.Available, fs.Reason = false, string(r)
		}
		s.Features = append(s.Features, fs)
	}
	return s, nil
}

// Form is a reply that fills a form with v, as a model's would.
func Form(v any) ai.Reply {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return ai.Reply{Form: b, Stop: ai.StopEnd, Usage: ai.Usage{InputTokens: 1000, OutputTokens: 200}}
}

// Text is a reply of plain text.
func Text(s string) ai.Reply {
	return ai.Reply{Text: s, Stop: ai.StopEnd, Usage: ai.Usage{InputTokens: 1000, OutputTokens: 200}}
}
