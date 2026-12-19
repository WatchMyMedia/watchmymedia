package discovery

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/brutella/dnssd"
)

func TestInstanceName(t *testing.T) {
	cases := map[string]string{
		"":                      "WatchMyMedia",
		"  Mac mini  ":          "Mac mini",
		"nas.local":             "nas local",
		strings.Repeat("é", 40): strings.Repeat("é", 31),
	}
	for in, want := range cases {
		if got := instanceName(in); got != want {
			t.Errorf("instanceName(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeResponder keeps the services added to it, without a network.
type fakeResponder struct {
	live map[dnssd.ServiceHandle]dnssd.Service
}

type fakeHandle struct{ s dnssd.Service }

func (h *fakeHandle) UpdateText(map[string]string, dnssd.Responder) {}
func (h *fakeHandle) Service() dnssd.Service                        { return h.s }

func (r *fakeResponder) Add(s dnssd.Service) (dnssd.ServiceHandle, error) {
	h := &fakeHandle{s}
	r.live[h] = s
	return h, nil
}
func (r *fakeResponder) Remove(h dnssd.ServiceHandle)          { delete(r.live, h) }
func (r *fakeResponder) Respond(ctx context.Context) error     { <-ctx.Done(); return nil }
func (r *fakeResponder) Debug(context.Context, dnssd.ReadFunc) {}

// Renaming the server announces it under the new name alone.
func TestRename(t *testing.T) {
	rp := &fakeResponder{live: map[dnssd.ServiceHandle]dnssd.Service{}}
	a := &Advertiser{rp: rp, info: Info{ID: "0123456789abcdef", Name: "Mac mini", Version: "1.0", APILevel: 9, Port: 27587},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)), done: make(chan struct{})}
	if err := a.add(); err != nil {
		t.Fatal(err)
	}
	names := func() []string {
		var out []string
		for _, s := range rp.live {
			out = append(out, s.Name)
		}
		return out
	}
	only := func(want string) {
		t.Helper()
		if got := names(); len(got) != 1 || got[0] != want {
			t.Errorf("announced %v, want [%s]", got, want)
		}
	}
	only("Mac mini")
	first := a.hdl
	if s := first.Service(); s.Host != "watchmymedia-01234567" || s.Port != 27587 || s.Text["id"] != "0123456789abcdef" || s.Text["api"] != "9" || s.Text["path"] != "/" {
		t.Errorf("service %+v", s)
	}
	a.Rename(" Mac mini ") // the same instance name: nothing to do
	if a.hdl != first {
		t.Error("announced again under the same name")
	}
	a.Rename("Den.local")
	only("Den local")
	if a.info.Name != "Den.local" {
		t.Errorf("info name %q", a.info.Name)
	}
}

// The machine's model is announced for apps to show beside the address:
// left out when the system names none, and cut short, whole characters
// only, to fit a TXT string.
func TestModel(t *testing.T) {
	for _, c := range []struct{ model, want string }{
		{"Mac Studio", "Mac Studio"},
		{"  ", ""},
		{"", ""},
		{strings.Repeat("é", 40), strings.Repeat("é", 32)},
		{strings.Repeat("a", 63) + "é", strings.Repeat("a", 63)},
	} {
		a := &Advertiser{info: Info{ID: "0123456789abcdef", Model: c.model}}
		got, ok := a.text()["model"]
		if got != c.want || ok != (c.want != "") || !utf8.ValidString(got) || len(got) > maxModel {
			t.Errorf("model %q announced as %q (%v), want %q", c.model, got, ok, c.want)
		}
	}
}

// A server announced with several addresses is reached at its IPv4 one,
// else at a unique local IPv6 one, else a link-local one: never one on the
// internet.
func TestPickIP(t *testing.T) {
	v4, global, ula, link := net.ParseIP("192.0.2.17"), net.ParseIP("2001:db8::17"), net.ParseIP("fd12:3456::17"), net.ParseIP("fe80::1")
	for _, c := range []struct {
		ips  []net.IP
		want net.IP
	}{
		{[]net.IP{link, global, v4}, v4},
		{[]net.IP{link, global, ula}, ula},
		{[]net.IP{global, link}, link},
		{[]net.IP{global}, nil},
		{nil, nil},
	} {
		if got := pickIP(c.ips); !got.Equal(c.want) {
			t.Errorf("%v: %v, want %v", c.ips, got, c.want)
		}
	}
}
