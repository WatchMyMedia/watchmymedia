package workers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// A worker told to leave, to ask again or to follow another server ends
// what it was doing. What that was doing may still be writing the status
// at that moment, as when the server just dropped the worker: nothing it
// writes shows once the worker was told.
func TestToldWhileAnAttemptWrites(t *testing.T) {
	t.Parallel()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	for name, told := range map[string]struct {
		do    func(*Client) ControlStatus
		state WorkerState
		err   SetupError
	}{
		"leave":     {func(c *Client) ControlStatus { return c.Leave(t.Context()) }, Finding, ErrLeftOffline},
		"ask again": {func(c *Client) ControlStatus { return c.AskAgain(false) }, Asking, ""},
		"follow": {func(c *Client) ControlStatus {
			st, err := c.Follow(ServerChoice{Address: "http://127.0.0.1:2"})
			if err != nil {
				t.Error(err)
			}
			return st
		}, Finding, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for range 100 {
				c := NewClient(ClientConfig{Server: gone.URL, Name: "attic", Version: "test", Dir: t.TempDir(), Log: testLog})
				attempt, end := context.WithCancel(t.Context())
				c.restart.Store(&end)
				var writing sync.WaitGroup
				for range 4 {
					writing.Go(func() {
						for attempt.Err() == nil {
							c.unreachable(attempt)
						}
						c.unreachable(attempt)
					})
				}
				st := told.do(c)
				writing.Wait()
				if st.State != told.state || st.Error != told.err {
					t.Fatalf("answered: %s %q", st.State, st.Error)
				}
				if st = c.Status(); st.State != told.state || st.Error != told.err {
					t.Fatalf("afterwards: %s %q", st.State, st.Error)
				}
			}
		})
	}
}

// An answer that comes once the worker has left changes nothing: it
// follows no server, and is approved by none.
func TestLateAnswersAfterLeaving(t *testing.T) {
	t.Parallel()
	c := NewClient(ClientConfig{Server: "http://127.0.0.1:1", Name: "attic", Version: "test", Dir: t.TempDir(), Log: testLog})
	attempt, end := context.WithCancel(t.Context())
	c.restart.Store(&end)
	c.Leave(t.Context())
	if c.follow(attempt, ServerRef{ID: "a", Name: "Robin's Server", Address: "http://127.0.0.1:1"}) {
		t.Error("followed the server it left")
	}
	c.approvedNow(attempt, "Den mini")
	c.refused(attempt, askRefusal{Error: refusedBusy, RetryAfter: 60})
	if st := c.Status(); st.Server != nil || st.State != Finding || st.RetryAt != nil || st.Name != "attic" || c.isApproved() {
		t.Errorf("after late answers: %+v, approved %v", st, c.isApproved())
	}
}
