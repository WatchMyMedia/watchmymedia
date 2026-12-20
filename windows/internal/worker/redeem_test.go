package worker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The page hands the browser back with a grant, which the program redeems:
// on its own token when it takes it, through an administrator when the
// service's program takes it only from one. A grant for another request,
// or one the server refused, is no error and changes nothing, and one for
// a request this PC isn't waiting on asks no administrator.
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
		request    string // the grant's, when not the status's
	}{
		{name: "taken", state: StateTesting, redeemed: true},
		{name: "another request's", code: http.StatusConflict, why: ErrNotMine, state: StateWaiting, redeemed: true},
		{name: "refused", code: http.StatusForbidden, why: ErrGrantRefused, state: StateWaiting, redeemed: true},
		{name: "only an administrator's", code: http.StatusForbidden, why: "forbidden", admin: true, state: StateTesting, redeemed: true, adminTakes: true},
		{name: "an administrator's, another request's", code: http.StatusForbidden, why: "forbidden", state: StateWaiting, request: "fedcba9876543210"},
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
			g := g
			if c.request != "" {
				g.Request = c.request
			}
			ctl.Approving(testRequest)
			if err := ctl.Redeem(wait, g); err != nil {
				t.Fatalf("redeem: %v", err)
			}
			f.mu.Lock()
			body, sent := f.bodies["/api/control/redeem"]
			f.mu.Unlock()
			var got Grant
			if strings.Contains(body, "address") || strings.Contains(body, `"id"`) {
				t.Errorf("a redeem carried a server: %s", body)
			}
			if c.request != "" {
				if sent || len(asked) != 0 {
					t.Errorf("a grant for another request was sent %q, and asked an administrator %+v", body, asked)
				}
			} else if err := json.Unmarshal([]byte(body), &got); sent != c.redeemed || err != nil || got != g {
				t.Errorf("the program was sent %q (%v)", body, err)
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

// Two machines announce one id: the program keeps the id and follows
// neither, and the one picked in setup is told by its address. The
// service's program is told by an administrator (-service worker-control
// -do server), with the id and address picked.
func TestPickingOneOfTwoMachinesWithOneIDTellsTheProgramWhich(t *testing.T) {
	f := newFake(t)
	f.set(func(s *Status) {
		s.Servers = []Server{{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587"}, {ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.11:27587"}}
	})
	var told []Choice
	dir := t.TempDir()
	changed := make(chan struct{}, 1)
	c := New(Config{Dir: dir, OnChange: func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, Admin: func(_ context.Context, do string, choice Choice) (Status, error) {
		if do != DoServer {
			t.Errorf("asked an administrator to %s", do)
		}
		told = append(told, choice)
		f.set(func(s *Status) { s.Server.ID, s.Server.Address = choice.ID, choice.Address })
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.status, nil
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	b, _ := json.Marshal(f.control())
	if err := os.WriteFile(filepath.Join(dir, ControlFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	waitView(t, c, changed, "two machines", func(v View) bool { return len(v.Status.Servers) == 2 })
	second := Choice{ID: "srv-1", Address: "http://192.0.2.11:27587"}
	if err := c.Follow(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	if len(told) != 1 || told[0] != second {
		t.Fatalf("the program was told %+v", told)
	}
	waitView(t, c, changed, "the one picked", func(v View) bool { return v.Status.Server.Address == second.Address })
	// Picked again where it now is, it isn't told twice.
	if err := c.Follow(context.Background(), second); err != nil || len(told) != 1 {
		t.Errorf("told the program again: %v %+v", err, told)
	}
}

// While two machines announce the server it follows, setup, Settings and
// the menu say so and name both, with the way to choose; once it has
// joined one, it proved which has its key.
func TestTwoMachinesAnsweringAsTheServerAreBothNamed(t *testing.T) {
	robin := &Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}
	copied := *robin
	copied.Address = "http://192.0.2.11:27587"
	cellar := Server{ID: "cellar", Name: "Cellar", Address: "http://192.0.2.40:27587"}
	s := Status{Rev: "1", State: StateFinding, Server: *robin, Servers: []Server{*robin, cellar}}
	v := View{Have: true, Phase: PhaseRunning, Status: s}
	u := Setup{Role: RoleWorker, Server: robin}
	if s.Twins() != nil || u.Page(v, time.Now()).Fault != "" {
		t.Errorf("one announcement: %+v", u.Page(v, time.Now()))
	}
	v.Status.Servers = append(v.Status.Servers, copied)
	if got := v.Status.Twins(); len(got) != 2 || got[1] != copied {
		t.Fatalf("twins %+v", got)
	}
	p := u.Page(v, time.Now())
	if p.Fault != FaultTwins {
		t.Fatalf("page %+v", p)
	}
	sc := u.Screen(p, v, Details{Service: true})
	const body = "Machines at 192.0.2.10 and 192.0.2.11 both announce Robin's server, so this PC joins neither. One may be a copy of the server. Choose the one that's yours."
	if sc.Heading != "Two machines answer as Robin's server" || sc.Body != body || !slices.Equal(sc.Acts, []Button{{Act: ActChoose, Text: "Choose server…"}}) || sc.Primary.Act != ActNone {
		t.Errorf("setup says %+v", sc)
	}
	n, ok := u.Notice(v, Details{})
	if !ok || n.Heading != sc.Heading || n.Body != body || !slices.Equal(n.Acts, sc.Acts) {
		t.Errorf("Settings says %+v %v", n, ok)
	}
	if head, sub := lines(Describe(v, Install{}, nil)); head != sc.Heading || sub != "Choose yours in Settings" {
		t.Errorf("the menu says %q, %q", head, sub)
	}
	if got := listed([]string{"a", "b", "c"}); got != "a, b and c" {
		t.Errorf("listed %q", got)
	}
	v.Status.State = StateJoined
	if v.Status.Twins() != nil {
		t.Error("joined, it still follows neither")
	}
	if _, ok := u.Notice(v, Details{}); ok {
		t.Error("joined, Settings has a notice")
	}
}

// A change that didn't happen is said in words: the program's refusal of a
// name, any other refusal as the caller words it, and a program that never
// got it; an administrator's step already says why.
func TestAFailedChangeIsSaidInWords(t *testing.T) {
	f := newFake(t)
	f.refuse["/api/control/settings"], f.why["/api/control/settings"] = http.StatusConflict, ErrNameTaken
	cl, err := NewClient(f.control())
	if err != nil {
		t.Fatal(err)
	}
	name := "Den PC"
	_, taken := cl.Change(context.Background(), Settings{Name: &name})
	f.why["/api/control/settings"] = "invalid"
	f.refuse["/api/control/settings"] = http.StatusUnprocessableEntity
	_, invalid := cl.Change(context.Background(), Settings{Name: &name})
	f.srv.Close()
	_, gone := cl.Change(context.Background(), Settings{Name: &name})
	const otherwise = "Couldn't save that. Try again in a moment."
	for _, c := range []struct {
		err  error
		want string
	}{
		{taken, "Another machine on Robin's server has that name. Choose another."},
		{invalid, otherwise},
		{gone, "This PC's worker isn't answering. Try again in a moment."},
		{ErrNotRunning, "This PC's worker isn't answering. Try again in a moment."},
		{context.DeadlineExceeded, "This PC's worker isn't answering. Try again in a moment."},
		{errors.New("Windows didn't make the WatchMyMedia worker service."), "Windows didn't make the WatchMyMedia worker service."},
	} {
		if c.err == nil {
			t.Fatalf("no error for %q", c.want)
		}
		if got := Failed(c.err, "Robin's server", otherwise); got != c.want {
			t.Errorf("%v says %q, not %q", c.err, got, c.want)
		}
	}
}

// A server the program couldn't reach with the grant is asked again while
// the grant lasts; an administrator's step is asked once.
func TestARedeemTheServerDidntAnswerIsAskedAgain(t *testing.T) {
	was := redeemAgain
	redeemAgain = 10 * time.Millisecond
	defer func() { redeemAgain = was }()
	g := Grant{Request: testRequest, Grant: testGrant}
	start := func(t *testing.T, f *fake, admin func(context.Context, string, Choice) (Status, error)) (*Controller, chan struct{}) {
		dir := t.TempDir()
		changed := make(chan struct{}, 1)
		c := New(Config{Dir: dir, Admin: admin, OnChange: func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		}})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { c.Run(ctx); close(done) }()
		t.Cleanup(func() { cancel(); <-done })
		b, _ := json.Marshal(f.control())
		if err := os.WriteFile(filepath.Join(dir, ControlFile), b, 0o600); err != nil {
			t.Fatal(err)
		}
		waitView(t, c, changed, "the code", func(v View) bool { return v.Have && v.Status.Code == "M3TA" })
		c.Approving(testRequest)
		return c, changed
	}
	redeems := func(f *fake) int {
		f.mu.Lock()
		defer f.mu.Unlock()
		n := 0
		for _, call := range f.calls {
			if call == "POST /api/control/redeem" {
				n++
			}
		}
		return n
	}
	t.Run("once", func(t *testing.T) {
		f := newFake(t)
		f.refuse["/api/control/redeem"], f.why["/api/control/redeem"], f.once["/api/control/redeem"] = http.StatusBadGateway, ErrUnreachable, true
		c, changed := start(t, f, nil)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.Redeem(ctx, g); err != nil || redeems(f) != 2 {
			t.Fatalf("redeemed %d times: %v", redeems(f), err)
		}
		waitView(t, c, changed, "testing", func(v View) bool { return v.Status.State == StateTesting })
	})
	t.Run("until the grant lapses", func(t *testing.T) {
		f := newFake(t)
		f.refuse["/api/control/redeem"], f.why["/api/control/redeem"] = http.StatusBadGateway, ErrUnreachable
		c, _ := start(t, f, nil)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		var h *HTTPError
		if err := c.Redeem(ctx, g); !errors.As(err, &h) || h.Code != ErrUnreachable || redeems(f) < 2 {
			t.Errorf("redeemed %d times: %v", redeems(f), err)
		}
	})
	t.Run("an administrator's", func(t *testing.T) {
		f := newFake(t)
		f.refuse["/api/control/redeem"], f.why["/api/control/redeem"] = http.StatusForbidden, "forbidden"
		asked := 0
		c, _ := start(t, f, func(context.Context, string, Choice) (Status, error) {
			asked++
			return Status{}, errors.New("The server didn't answer.")
		})
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := c.Redeem(ctx, g); err == nil || asked != 1 {
			t.Errorf("asked an administrator %d times: %v", asked, err)
		}
	})
}

// Any page can hand the app a link with a grant. One is redeemed, and an
// administrator's step (a UAC prompt) brought, only while this PC waits,
// for the request it waits on, and soon after setup opened that request's
// approval page; otherwise nothing is sent anywhere.
func TestALinkRedeemsOnlyWhatThisPCAwaits(t *testing.T) {
	const other = "fedcba9876543210"
	for _, c := range []struct {
		name    string
		state   string
		request string // the grant's
		opened  string // the request whose page setup opened, if any
		lapsed  bool   // that was longer ago than a request waits
		taken   bool
		// meanwhile opens another request's page while the program is
		// asked, before an administrator's step would be.
		meanwhile bool
	}{
		{"the request it waits on", StateWaiting, testRequest, testRequest, false, true, false},
		{"the request it waits on, after another's page was opened", StateWaiting, testRequest, other, false, false, false},
		{"another's page opened while the program was asked", StateWaiting, testRequest, testRequest, false, false, true},
		{"another request, while waiting", StateWaiting, other, testRequest, false, false, false},
		{"another request whose page it opened", StateWaiting, other, other, false, false, false},
		{"joined, not waiting", StateJoined, testRequest, testRequest, false, false, false},
		{"no page opened here", StateWaiting, testRequest, "", false, false, false},
		{"opened longer ago than a request waits", StateWaiting, testRequest, testRequest, true, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.lapsed {
				was := approveFor
				approveFor = 0
				defer func() { approveFor = was }()
			}
			f := newFake(t)
			f.set(func(s *Status) {
				s.State = c.state
				if c.state != StateWaiting {
					s.Code = ""
				}
			})
			f.refuse["/api/control/redeem"], f.why["/api/control/redeem"] = http.StatusForbidden, "forbidden"
			dir := t.TempDir()
			changed := make(chan struct{}, 1)
			admin := 0
			ctl := New(Config{Dir: dir, OnChange: func() {
				select {
				case changed <- struct{}{}:
				default:
				}
			}, Admin: func(context.Context, string, Choice) (Status, error) {
				admin++
				return Status{Rev: "9", State: StateTesting}, nil
			}})
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { ctl.Run(ctx); close(done) }()
			defer func() { cancel(); <-done }()
			b, _ := json.Marshal(f.control())
			if err := os.WriteFile(filepath.Join(dir, ControlFile), b, 0o600); err != nil {
				t.Fatal(err)
			}
			waitView(t, ctl, changed, "the status", func(v View) bool { return v.Have && v.Status.State == c.state })
			if c.opened != "" {
				ctl.Approving(c.opened)
			}
			if c.meanwhile {
				f.mu.Lock()
				f.during = map[string]func(){"/api/control/redeem": func() { ctl.Approving(other) }}
				f.mu.Unlock()
			}
			w, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			if err := ctl.Redeem(w, Grant{Request: c.request, Grant: testGrant}); err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			_, sent := f.bodies["/api/control/redeem"]
			f.mu.Unlock()
			if sent != (c.taken || c.meanwhile) || (admin == 1) != c.taken || admin > 1 {
				t.Errorf("sent to the program: %v; administrator's steps: %d", sent, admin)
			}
		})
	}
}
