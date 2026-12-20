package worker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The statuses the server's repository keeps for the Go, Swift and Windows
// sides to decode: one with every field, and one with only those every
// status has, so the app takes every other field as optional.
const (
	golden        = "../../../server/internal/workers/testdata/control-status.json"
	goldenMinimal = "../../../server/internal/workers/testdata/control-status-minimal.json"
)

// decodeGolden decodes one of them, refusing a field the app doesn't know:
// that is drift. Without the file the test fails: the two sides must not
// part.
func decodeGolden(t *testing.T, path string) Status {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the server's control status: %v", err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var s Status
	if err := d.Decode(&s); err != nil {
		t.Fatalf("the Windows app can't read the server's status: %v", err)
	}
	return s
}

func TestTheServersStatusWithOnlyWhatEveryStatusHas(t *testing.T) {
	s := decodeGolden(t, goldenMinimal)
	if s.Rev == "" || s.State == "" || s.Name == "" || s.Server.Address != "" || s.Servers != nil || s.Update != nil {
		t.Errorf("%+v", s)
	}
	// Nothing optional is there, and every screen still has words.
	v := View{Phase: PhaseRunning, Status: s, Have: true}
	if head, sub := lines(Describe(v, Install{}, nil)); head == "" || sub == "" {
		t.Errorf("%q %q", head, sub)
	}
	if p := (Setup{Role: RoleWorker}).Page(v, time.Now()); p.Step != StepServer {
		t.Errorf("%+v", p)
	}
	if !s.RetryAt.IsZero() || s.DuplicateFrom != "" || s.KeepAwake != nil || s.Code != "" || s.Request != "" {
		t.Errorf("an optional field is there: %+v", s)
	}
	if u, ok := ApproveLink(v, nil); ok || u != "" {
		t.Errorf("an approval link with no request: %q", u)
	}
	if s.Limit() != 0 || s.ConvertsWith() != "The processor" || s.ServerName() != "your server" {
		t.Errorf("%d %q %q", s.Limit(), s.ConvertsWith(), s.ServerName())
	}
}

func TestTheServersStatusDecodesInEveryField(t *testing.T) {
	s := decodeGolden(t, golden)
	// Every field is set in it, so each must have come through.
	if s.Rev == "" || s.State == "" || s.Server.ID == "" || s.Server.Name == "" || s.Server.Address == "" || s.Server.Version == "" ||
		len(s.Servers) == 0 || s.Servers[0].Address == "" || s.Code == "" || s.ExpiresAt.IsZero() || s.MaxPlays == 0 || s.MeasuredPlays == 0 ||
		s.Name == "" || s.Encoder == "" || s.GPU == "" || s.Error == "" || s.Update == nil || s.Update.Version == "" || s.Update.State == "" || s.Update.Error == "" || s.Update.Detail == "" || s.Update.RetryAt.IsZero() ||
		s.RetryAt.IsZero() || s.DuplicateFrom == "" || s.KeepAwake == nil || s.Request == "" {
		t.Errorf("a field didn't decode: %+v", s)
	}
	// The request the server names, in the form the link takes, and the
	// link names it and not the code.
	u, ok := ApproveLink(View{Have: true, Status: s}, nil)
	if !ok || !strings.HasSuffix(u, "/settings/transcoding/approve?request="+s.Request+"&from=app") || strings.Contains(u, s.Code) {
		t.Errorf("the approval link for request %q, code %q: %q %v", s.Request, s.Code, u, ok)
	}
	known := map[string]bool{StateFinding: true, StateAsking: true, StateWaiting: true, StateTurnedAway: true, StateTesting: true,
		StateJoined: true, StatePaused: true, StateNeedsUpdate: true, StateUnreachable: true, StateRemoved: true, StateStopping: true}
	if !known[s.State] {
		t.Errorf("state %q isn't one the app knows", s.State)
	}
	if e := map[string]bool{ErrNotLocal: true, ErrNoAnswer: true, ErrBusy: true, ErrVersion: true, ErrNoGPU: true, ErrExpired: true, ErrDuplicate: true}; !e[s.Error] {
		t.Errorf("error %q isn't one the app knows", s.Error)
	}
}

func TestRevIsANumberOrAString(t *testing.T) {
	for in, want := range map[string]Rev{`{"rev":7}`: "7", `{"rev":"a1"}`: "a1", `{"rev":null}`: "", `{}`: ""} {
		var s Status
		if err := json.Unmarshal([]byte(in), &s); err != nil || s.Rev != want {
			t.Errorf("%s: %q %v", in, s.Rev, err)
		}
	}
	var s Status
	if err := json.Unmarshal([]byte(`{"rev":true}`), &s); err == nil {
		t.Error("took a rev that is neither")
	}
}

// fake is a control address with the routes the app calls.
type fake struct {
	t       *testing.T
	srv     *httptest.Server
	token   string
	mu      sync.Mutex
	status  Status
	changed chan struct{}
	calls   []string
	sent    []string // each request's address and body, in order
	bodies  map[string]string
	refuse  map[string]int    // path → status to answer with
	why     map[string]string // path → the refusal's code, not_local unless set
	once    map[string]bool   // path → refused the next time only
	during  map[string]func() // path → runs as it is asked, before the answer
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, token: "secret-token", changed: make(chan struct{}), bodies: map[string]string{}, refuse: map[string]int{}, why: map[string]string{}, once: map[string]bool{},
		status: Status{Rev: "1", State: StateWaiting, Code: "M3TA", Request: testRequest, Server: Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) control() Control {
	return Control{Address: strings.TrimPrefix(f.srv.URL, "http://"), Token: f.token}
}

// set changes the status, answering any request held for the old one.
func (f *fake) set(change func(*Status)) {
	f.mu.Lock()
	change(&f.status)
	f.status.Rev = Rev(string(f.status.Rev) + "+")
	close(f.changed)
	f.changed = make(chan struct{})
	f.mu.Unlock()
}

func (f *fake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.sent = append(f.sent, r.Method+" "+r.URL.RequestURI()+" "+string(b))
	f.bodies[r.URL.Path] = string(b)
	code, why := f.refuse[r.URL.Path], cmp.Or(f.why[r.URL.Path], "not_local")
	if f.once[r.URL.Path] {
		delete(f.refuse, r.URL.Path)
	}
	during := f.during[r.URL.Path]
	f.mu.Unlock()
	if during != nil {
		during()
	}
	if code != 0 {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": why})
		return
	}
	switch r.URL.Path {
	case "/api/control/status":
		for {
			f.mu.Lock()
			s, ch := f.status, f.changed
			f.mu.Unlock()
			if after := r.URL.Query().Get("after"); after == "" || Rev(after) != s.Rev {
				_ = json.NewEncoder(w).Encode(s)
				return
			}
			select {
			case <-ch:
			case <-r.Context().Done():
				return
			}
		}
	case "/api/control/settings":
		var in Settings
		_ = json.Unmarshal(b, &in)
		f.set(func(s *Status) {
			if in.Paused != nil {
				s.Paused = *in.Paused
			}
			if in.MaxPlays != nil {
				s.MaxPlays = *in.MaxPlays
			}
			if in.Name != nil {
				s.Name = *in.Name
			}
		})
		f.mu.Lock()
		_ = json.NewEncoder(w).Encode(f.status)
		f.mu.Unlock()
	case "/api/control/redeem":
		f.set(func(s *Status) { s.State, s.Code = StateTesting, "" })
		f.mu.Lock()
		_ = json.NewEncoder(w).Encode(f.status)
		f.mu.Unlock()
	case "/api/control/ask-again", "/api/control/server", "/api/control/retest", "/api/control/leave":
		var in Choice
		_ = json.Unmarshal(b, &in)
		f.set(func(s *Status) {
			switch r.URL.Path {
			case "/api/control/server":
				s.State, s.Code, s.Server = StateAsking, "", Server{ID: in.ID, Address: in.Address}
			case "/api/control/leave":
				s.State, s.Code, s.Server = StateFinding, "", Server{}
			}
		})
		f.mu.Lock()
		_ = json.NewEncoder(w).Encode(f.status)
		f.mu.Unlock()
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestTheClientLongPollsTheStatusUntilItChanges(t *testing.T) {
	f := newFake(t)
	c, err := NewClient(f.control())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	first, err := c.Status(ctx, "")
	if err != nil || first.Code != "M3TA" || first.Server.Name != "Robin's server" {
		t.Fatalf("%+v %v", first, err)
	}
	got := make(chan Status, 1)
	go func() {
		s, err := c.Status(ctx, first.Rev)
		if err != nil {
			t.Error(err)
		}
		got <- s
	}()
	select {
	case s := <-got:
		t.Fatalf("answered before the status changed: %+v", s)
	case <-time.After(100 * time.Millisecond):
	}
	f.set(func(s *Status) { s.State, s.Code = StateTesting, "" })
	select {
	case s := <-got:
		if s.State != StateTesting || s.Rev == first.Rev {
			t.Fatalf("%+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the held request never answered")
	}
}

func TestTheClientsRoutesAndRefusals(t *testing.T) {
	f := newFake(t)
	c, err := NewClient(f.control())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	paused, plays, name := true, 0, "Jo's PC"
	s, err := c.Change(ctx, Settings{Paused: &paused, MaxPlays: &plays, Name: &name})
	if err != nil || !s.Paused || s.Name != "Jo's PC" {
		t.Fatalf("%+v %v", s, err)
	}
	// Automatic is 0, and must be sent, not left out.
	if body := f.bodies["/api/control/settings"]; !strings.Contains(body, `"maxPlays":0`) || !strings.Contains(body, `"paused":true`) {
		t.Errorf("settings sent as %s", body)
	}
	if _, err := c.Change(ctx, Settings{Name: &name}); err != nil || strings.Contains(f.bodies["/api/control/settings"], "paused") {
		t.Errorf("unchanged settings sent: %s %v", f.bodies["/api/control/settings"], err)
	}
	if _, err := c.Do(ctx, DoServer, Choice{ID: "srv-2", Address: "http://192.0.2.31:27587"}); err != nil || f.bodies["/api/control/server"] != `{"id":"srv-2","address":"http://192.0.2.31:27587"}` {
		t.Errorf("follow sent %s: %v", f.bodies["/api/control/server"], err)
	}
	// Each answers the status.
	for _, do := range []string{DoAskAgain, DoLeave, DoRetest} {
		if s, err := c.Do(ctx, do, Choice{}); err != nil || s.State == "" {
			t.Errorf("%s: %+v %v", do, s, err)
		}
	}
	want := []string{"POST /api/control/settings", "POST /api/control/settings", "POST /api/control/server", "POST /api/control/ask-again", "POST /api/control/leave", "POST /api/control/retest"}
	if strings.Join(f.calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls %v", f.calls)
	}
	f.refuse["/api/control/ask-again"] = http.StatusForbidden
	var he *HTTPError
	if _, err := c.Do(ctx, DoAskAgain, Choice{}); !errors.As(err, &he) || he.Status != 403 || he.Code != "not_local" {
		t.Errorf("refusal: %v", err)
	}
	stale, _ := NewClient(Control{Address: f.control().Address, Token: "old"})
	defer stale.Close()
	if _, err := stale.Status(ctx, ""); !errors.Is(err, ErrToken) {
		t.Errorf("an old token: %v", err)
	}
}

func TestControlIsOnlyThisPCs(t *testing.T) {
	dir := t.TempDir()
	write := func(c Control) {
		b, _ := json.Marshal(c)
		if err := os.WriteFile(filepath.Join(dir, ControlFile), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, ok := range []string{"127.0.0.1:41000", "http://127.0.0.1:41000", "[::1]:41000", "localhost:41000"} {
		write(Control{Address: ok, Token: "t"})
		if _, err := ReadControl(dir); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []Control{{Address: "192.0.2.44:41000", Token: "t"}, {Address: "127.0.0.1", Token: "t"}, {Address: "127.0.0.1:41000"}, {Address: "http://127.0.0.1:41000/x", Token: "t"}} {
		write(bad)
		if _, err := ReadControl(dir); err == nil {
			t.Errorf("took %+v", bad)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ControlFile), []byte(`{"address":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadControl(dir); err == nil {
		t.Error("took a half-written file")
	}
	// The service's administrators read their own file, when there is one.
	write(Control{Address: "127.0.0.1:41000", Token: "users"})
	if c, err := ReadAdminControl(dir); err != nil || c.Token != "users" {
		t.Errorf("without an admin file: %+v %v", c, err)
	}
	b, _ := json.Marshal(Control{Address: "127.0.0.1:41001", Token: "admins"})
	if err := os.WriteFile(filepath.Join(dir, AdminFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := ReadAdminControl(dir); err != nil || c.Token != "admins" {
		t.Errorf("with one: %+v %v", c, err)
	}
}
