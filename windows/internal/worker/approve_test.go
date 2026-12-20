package worker

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The link the app opens to approve this PC names its request by id, and
// says it comes from the app: nothing else, whatever the server's address
// holds.
func TestTheApprovalLinkNamesTheRequestAndNothingElse(t *testing.T) {
	const want = "http://192.0.2.10:27587/settings/transcoding/approve?request=" + testRequest + "&from=app"
	for _, server := range []string{"http://192.0.2.10:27587", "http://192.0.2.10:27587/", " http://192.0.2.10:27587 ", "http://192.0.2.10:27587/web?code=M3TA#M3TA",
		// What would read as another host after the server's goes nowhere.
		"http://192.0.2.10:27587#@evil.example", "http://192.0.2.10:27587/@evil.example", "http://192.0.2.10:27587?@evil.example"} {
		got, ok := ApproveURL(server, testRequest)
		if !ok || got != want {
			t.Errorf("%q: %q %v", server, got, ok)
			continue
		}
		u, err := url.Parse(got)
		q := u.Query()
		if err != nil || u.User != nil || u.Fragment != "" || len(q) != 2 || len(q["request"]) != 1 || len(q["from"]) != 1 || q.Get("request") != testRequest || q.Get("from") != "app" {
			t.Errorf("%q: %q", server, got)
		}
	}
	if got, ok := ApproveURL("https://media.example.com", testRequest); !ok || got != "https://media.example.com/settings/transcoding/approve?request="+testRequest+"&from=app" {
		t.Errorf("https: %q %v", got, ok)
	}
	for _, c := range []struct{ server, request string }{
		{"http://192.0.2.10:27587@evil.example", testRequest},
		{"http://192.0.2.10:27587", ""},
		{"http://192.0.2.10:27587", "M3TA"}, // a code is no request's id
		{"http://192.0.2.10:27587", strings.ToUpper(testRequest)},
		{"http://192.0.2.10:27587", testRequest + "0"},
		{"http://192.0.2.10:27587", testRequest + "&code=M3TA"},
		{"", testRequest},
		{"ftp://192.0.2.10", testRequest},
		{"http://u:p@192.0.2.10", testRequest},
		{"javascript:alert(1)", testRequest},
	} {
		if got, ok := ApproveURL(c.server, c.request); ok || got != "" {
			t.Errorf("%q, %q: %q", c.server, c.request, got)
		}
	}
}

// The code is for this PC's window alone. No address the app builds holds
// it: not the approval link, from the server it asks or the one chosen,
// and not one request to the worker program, nor what any of them sends.
func TestNoAddressTheAppBuildsHoldsTheCode(t *testing.T) {
	const code = "M3TA"
	asks := Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587"}
	for _, v := range []View{
		{Have: true, Status: Status{State: StateWaiting, Code: code, Request: testRequest, Server: asks}},
		{Have: true, Status: Status{State: StateWaiting, Code: code, Request: testRequest}},
	} {
		u, ok := ApproveLink(v, &asks)
		if !ok || strings.Contains(u, code) || !strings.Contains(u, testRequest) {
			t.Errorf("the approval link: %q %v", u, ok)
		}
	}
	if u, ok := ApproveLink(View{Have: true, Status: Status{State: StateWaiting, Code: code, Server: asks}}, &asks); ok || u != "" {
		t.Errorf("a link with no request named: %q", u)
	}

	f := newFake(t)
	f.status.Request = testRequest
	cl, err := NewClient(f.control())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := cl.Status(ctx, "")
	if err != nil || st.Code != code || st.Request != testRequest {
		t.Fatalf("status: %+v %v", st, err)
	}
	name, paused := "Den PC", true
	cl.Change(ctx, Settings{Name: &name, Paused: &paused})
	for do, choice := range map[string]Choice{
		DoRedeem: {Grant: &Grant{Request: testRequest, Grant: testGrant}}, DoRetest: {}, DoServer: {ID: asks.ID, Address: asks.Address},
		DoAskAgain: {}, DoJoinNew: {}, DoLeave: {},
	} {
		cl.Do(ctx, do, choice)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) < 8 {
		t.Errorf("sent only %v", f.sent)
	}
	for _, s := range f.sent {
		if strings.Contains(s, code) {
			t.Errorf("the code went to the program: %s", s)
		}
	}
}
