package worker

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A release is stamped with its tag, v3.3.0. Whichever form the program or
// a server's announcement gives, the app shows 3.3.0 and compares it with
// what the update task recorded, which is bare.
func TestTheProgramsVersionsAreShownAndComparedBare(t *testing.T) {
	f := newFake(t)
	f.set(func(s *Status) {
		s.State, s.Code, s.Error = StateNeedsUpdate, "", ErrVersion
		s.Server.Version = "v3.3.1"
		s.Servers = []Server{{ID: "srv-1", Name: "Robin's server", Version: "v3.3.1"}, {ID: "srv-2", Version: "3.2.3"}}
		s.Update = &Update{Version: "v3.3.1"}
	})
	dir := t.TempDir()
	changed := make(chan struct{}, 1)
	c := New(Config{Dir: dir, OnChange: func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	b, _ := json.Marshal(f.control())
	if err := os.WriteFile(filepath.Join(dir, ControlFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	v := waitView(t, c, changed, "the status", func(v View) bool { return v.Have && v.Status.Update != nil })
	s := v.Status
	if s.Server.Version != "3.3.1" || s.Update.Version != "3.3.1" || s.Servers[0].Version != "3.3.1" || s.Servers[1].Version != "3.2.3" {
		t.Errorf("kept %+v %+v", s, *s.Update)
	}
	f.mu.Lock()
	if f.status.Update.Version != "v3.3.1" || f.status.Servers[0].Version != "v3.3.1" {
		t.Error("changed the program's own status")
	}
	f.mu.Unlock()
	// The update task records 3.3.1 as it installs it.
	if head, sub := lines(Describe(v, Install{Missing: "3.3.1"}, nil)); head != "Robin's server is on 3.3.1" || sub != "3.3.1 isn't out for Windows yet · looking again" {
		t.Errorf("not out for Windows: %q, %q", head, sub)
	}
	if head, _ := lines(Describe(v, Install{Running: "3.3.1"}, nil)); head != "Installing 3.3.1" {
		t.Errorf("installing: %q", head)
	}
	items := Menu(v, Install{Problem: "it stopped with code 1"}, nil)
	if items[2].ID != MenuUpdate || items[2].Text != "Install WatchMyMedia 3.3.1…" {
		t.Errorf("the menu has %+v", items[2])
	}
	for _, it := range items {
		if strings.Contains(it.Text, "v3.") {
			t.Errorf("the menu shows %q", it.Text)
		}
	}
	// What the network announces.
	var found Found
	found.Add([]Record{
		{Name: "_watchmymedia._tcp.local", Type: TypePTR, Target: `Robin\'s server._watchmymedia._tcp.local`},
		{Name: `Robin\'s server._watchmymedia._tcp.local`, Type: TypeSRV, Target: "watchmymedia-ab12.local", Port: 27587},
		{Name: `Robin\'s server._watchmymedia._tcp.local`, Type: TypeTXT, Text: []string{"id=srv-1", "version=v3.3.0"}},
		{Name: "watchmymedia-ab12.local", Type: TypeA, Addr: netip.MustParseAddr("192.0.2.10")},
	})
	if got := found.Servers(); len(got) != 1 || got[0].Version != "3.3.0" {
		t.Errorf("announced %+v", got)
	}
	for _, c := range []struct {
		a, b  string
		older bool
	}{{"v3.2.3", "3.3.0", true}, {"3.2.3", "v3.3.0", true}, {"v3.3.0", "3.3.0", false}, {"3.3.0", "v3.3.0", false}, {"v3.3.0-rc.1", "3.3.0", true}} {
		if Older(c.a, c.b) != c.older {
			t.Errorf("Older(%s, %s) isn't %v", c.a, c.b, c.older)
		}
	}
}
