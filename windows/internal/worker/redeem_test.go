package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The page hands the browser back with a grant, which the program redeems:
// on its own token when it takes it, through an administrator when the
// service's program takes it only from one. A grant for another request,
// or one the server refused, is no error and changes nothing.
func TestAnApprovalMadeOnThePageIsFinishedByTheProgram(t *testing.T) {
	g := Grant{Request: testRequest, Grant: testGrant}
	for _, c := range []struct {
		name       string
		code       int
		why        string
		admin      bool   // asked through an administrator
		state      string // the state after
		redeemed   bool   // the program was sent the grant
		adminTakes bool
	}{
		{name: "taken", state: StateTesting, redeemed: true},
		{name: "another request's", code: http.StatusConflict, why: ErrNotMine, state: StateWaiting, redeemed: true},
		{name: "refused", code: http.StatusForbidden, why: ErrGrantRefused, state: StateWaiting, redeemed: true},
		{name: "only an administrator's", code: http.StatusForbidden, why: "forbidden", admin: true, state: StateTesting, redeemed: true, adminTakes: true},
		{name: "an administrator's, another request's", code: http.StatusForbidden, why: "forbidden", admin: true, state: StateWaiting, redeemed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.refuse["/api/control/redeem"], f.why["/api/control/redeem"] = c.code, c.why
			dir := t.TempDir()
			changed := make(chan struct{}, 1)
			var asked []Grant
			ctl := New(Config{Dir: dir, OnChange: func() {
				select {
				case changed <- struct{}{}:
				default:
				}
			}, Admin: func(_ context.Context, do string, choice Choice) (Status, error) {
				if do != DoRedeem || choice.Grant == nil {
					t.Errorf("asked an administrator for %s %+v", do, choice)
					return Status{}, nil
				}
				asked = append(asked, *choice.Grant)
				if !c.adminTakes {
					return Status{}, &HTTPError{Status: http.StatusConflict, Code: ErrNotMine}
				}
				return Status{Rev: "9", State: StateTesting, Server: Server{ID: "srv-1", Name: "Robin's server"}}, nil
			}})
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { ctl.Run(ctx); close(done) }()
			defer func() { cancel(); <-done }()
			b, _ := json.Marshal(f.control())
			if err := os.WriteFile(filepath.Join(dir, ControlFile), b, 0o600); err != nil {
				t.Fatal(err)
			}
			waitView(t, ctl, changed, "the code", func(v View) bool { return v.Have && v.Status.Code == "M3TA" })
			wait, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			if err := ctl.Redeem(wait, g); err != nil {
				t.Fatalf("redeem: %v", err)
			}
			f.mu.Lock()
			body, sent := f.bodies["/api/control/redeem"]
			f.mu.Unlock()
			var got Grant
			if err := json.Unmarshal([]byte(body), &got); sent != c.redeemed || err != nil || got != g {
				t.Errorf("the program was sent %q (%v)", body, err)
			}
			if strings.Contains(body, "address") || strings.Contains(body, `"id"`) {
				t.Errorf("a redeem carried a server: %s", body)
			}
			if (len(asked) == 1 && asked[0] == g) != c.admin || len(asked) > 1 {
				t.Errorf("asked an administrator %+v", asked)
			}
			v := waitView(t, ctl, changed, c.state, func(v View) bool { return v.Status.State == c.state })
			if c.state == StateWaiting && v.Status.Code != "M3TA" {
				t.Errorf("a grant not taken lost the code: %+v", v.Status)
			}
		})
	}
	// A grant not in the server's own form is sent nowhere.
	if _, err := (&Client{}).Do(context.Background(), DoRedeem, Choice{Grant: &Grant{Request: testRequest, Grant: "short"}}); err == nil {
		t.Error("a malformed grant was sent")
	}
}
