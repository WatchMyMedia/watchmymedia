package api

import (
	"context"
	"crypto/sha256"
	"net/http"
	"reflect"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/workers"
)

// withApprovalEnded documents, on op, a route the page approving a
// machine's request reads, the 401 its browser gets once a sign-in made
// for that approval ends (ApprovalEnded), beside the usual problem for
// every other error (which huma leaves out once an operation names one).
func withApprovalEnded(h huma.API, op huma.Operation) huma.Operation {
	op.Responses = map[string]*huma.Response{
		"401":     {Description: "Not signed in. For the cookie of a sign-in made to approve a machine's request that has ended, the approval-ended problem, with how the request ended.", Content: problemContent(h, reflect.TypeFor[ApprovalEnded](), "ApprovalEnded")},
		"default": {Description: "Error", Content: problemContent(h, reflect.TypeFor[huma.ErrorModel](), "ErrorModel")},
	}
	return op
}

// ApprovalEnded is the 401 a browser is given, on any route that needs a
// sign-in, for the cookie of a sign-in made to approve a machine's request
// (forApproval) once that sign-in has ended. Only the cookie's holder is
// told how the request ended; any other cookie that signs nobody in gets
// the plain 401, with no type.
type ApprovalEnded struct {
	Type    string           `json:"type" doc:"Always the approval-ended problem type."`
	Title   string           `json:"title"`
	Status  int              `json:"status"`
	Detail  string           `json:"detail"`
	Outcome *ApprovalOutcome `json:"outcome,omitempty" required:"false" doc:"How the request this sign-in was made to approve ended. Absent while the server can't yet say (the request was being approved as the sign-in ended), and on servers that don't tell."`
}

// ApprovalOutcome is how a machine's request ended, for the browser whose
// sign-in was made to approve it.
type ApprovalOutcome struct {
	State   string `json:"state" enum:"approved,turned-away,gone,waiting" doc:"approved: by anyone; turned-away; gone: withdrawn or replaced by its machine, or run out; waiting: the request still waits and only the sign-in ended (its grant was cancelled as the page was left, or it was signed out), so the page may sign in for it again."`
	Request string `json:"request" doc:"The ID of the request the sign-in was made to approve."`
	Worker  string `json:"worker,omitempty" required:"false" doc:"approved: the worker it made, by name, as getWorker takes it; getWorkers names its request too."`
	KeyID   int64  `json:"keyId,omitempty" required:"false" doc:"approved: the ID of the worker's own key, its keyId on getWorkers."`
}

// approvalSignIns are the sign-ins made to approve a machine's request,
// by their token's SHA-256, kept until the request's ten minutes would
// have run out and workers.EndedKept after, with how the request ended
// once it has. In memory: the server's start signs those sign-ins out.
type approvalSignIns struct {
	mu    sync.Mutex
	byKey map[[sha256.Size]byte]*approvalSignIn
	now   func() time.Time
}

type approvalSignIn struct {
	request string
	until   time.Time
	// ended is how the request ended, nil while nothing has said.
	ended *workers.Ended
}

// maxApprovalSignIns bounds the record. Each takes an admin's password,
// and lasts ten minutes at most.
const maxApprovalSignIns = 256

func newApprovalSignIns() *approvalSignIns {
	return &approvalSignIns{byKey: map[[sha256.Size]byte]*approvalSignIn{}, now: time.Now}
}

// add keeps the sign-in of token, made to approve request until until,
// and forgets those past their time, and the oldest beyond the bound.
func (a *approvalSignIns) add(token, request string, until time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for k, r := range a.byKey {
		if !now.Before(r.until) {
			delete(a.byKey, k)
		}
	}
	for len(a.byKey) >= maxApprovalSignIns {
		var oldest [sha256.Size]byte
		var first time.Time
		for k, r := range a.byKey {
			if first.IsZero() || r.until.Before(first) {
				oldest, first = k, r.until
			}
		}
		delete(a.byKey, oldest)
	}
	a.byKey[sha256.Sum256([]byte(token))] = &approvalSignIn{request: request, until: until.Add(workers.EndedKept)}
}

// end keeps how the request of token's sign-in ended, in place of what
// was said before: a request whose sign-ins ended while it waits ends
// later.
func (a *approvalSignIns) end(token string, how workers.Ended) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.byKey[sha256.Sum256([]byte(token))]; r != nil {
		r.ended = &how
	}
}

// forget drops token's sign-in.
func (a *approvalSignIns) forget(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.byKey, sha256.Sum256([]byte(token)))
}

// of is token's sign-in, while it is kept.
func (a *approvalSignIns) of(token string) (approvalSignIn, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.byKey[sha256.Sum256([]byte(token))]
	if r == nil || !a.now().Before(r.until) {
		return approvalSignIn{}, false
	}
	return *r, true
}

// refused is the 401 for token when it was a sign-in made to approve a
// machine's request, which has ended: approval-ended, with how the
// request ended. nil for any other token, which gets the plain 401.
func (a *approvalSignIns) refused(deps Deps) func(context.Context, string) any {
	return func(_ context.Context, token string) any {
		r, ok := a.of(token)
		if !ok {
			return nil
		}
		p := ApprovalEnded{Type: approvalEndedType, Title: http.StatusText(http.StatusUnauthorized), Status: http.StatusUnauthorized,
			Detail: "the sign-in made to approve the machine's request has ended"}
		how := r.ended
		if how == nil || how.How == workers.EndedWaiting {
			// Signed out, or its grant cancelled: it still waits, or it
			// ended a moment ago and the record will say how.
			how = nil
			if _, err := deps.Workers.WaitingUntil(r.request); err == nil {
				how = &workers.Ended{How: workers.EndedWaiting}
			}
		}
		if how != nil {
			p.Outcome = &ApprovalOutcome{State: how.How, Request: r.request, Worker: how.Worker, KeyID: how.KeyID}
		}
		return p
	}
}
