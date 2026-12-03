package hdhomerun

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
)

func TestLineupHostnameIsResolvedOncePerSnapshot(t *testing.T) {
	fake := hdhrtest.New(nil)
	fake.Channels = nil
	for i := range 1000 {
		fake.Channels = append(fake.Channels, hdhrtest.Channel{GuideNumber: fmt.Sprint(i), GuideName: "Meadow", URL: fmt.Sprintf("http://192.168.10.20:5004/auto/v%d", i)})
	}
	server := httptest.NewServer(fake)
	defer server.Close()
	c, _ := New("tuner.test", hdhrtest.Transport(server.URL))
	lookups := 0
	c.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
		lookups++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 3*time.Second || host != "tuner.test" {
			t.Fatal("unbounded or unexpected hostname lookup")
		}
		return []netip.Addr{netip.MustParseAddr("192.168.10.20")}, nil
	}
	for want := 1; want <= 2; want++ {
		channels, err := c.Lineup(t.Context())
		if err != nil || len(channels) != 1000 || lookups != want {
			t.Fatalf("channels=%d lookups=%d want=%d err=%v", len(channels), lookups, want, err)
		}
	}
	// A new snapshot must recheck DNS, including mixed safe/unsafe answers.
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.168.10.20"), netip.MustParseAddr("127.0.0.1")}, nil
	}
	if _, err := c.Lineup(t.Context()); !errors.Is(err, ErrLineup) {
		t.Fatalf("accepted mixed DNS answer: %v", err)
	}
}

func TestAddressContainment(t *testing.T) {
	for _, s := range []string{"http://127.0.0.1", "http://[::1]", "http://169.254.169.254", "http://0.0.0.0", "http://224.0.0.1", "http://8.8.8.8", "https://tuner.test", "http://user:secret@tuner.test", "http://tuner.test:5004", "http://tuner.test/path", "http://tuner.test?secret=x", "http://tuner.test#x"} {
		if _, err := New(s, nil); !errors.Is(err, ErrAddress) {
			t.Errorf("accepted %q: %v", s, err)
		}
	}
	for _, s := range []string{"192.168.10.20", "tuner.local", "http://[fd00::10]"} {
		if _, err := New(s, nil); err != nil {
			t.Errorf("refused %q: %v", s, err)
		}
	}
	for _, s := range []string{"127.0.0.1", "::ffff:127.0.0.1", "169.254.169.254", "fe80::1", "0.0.0.0", "::", "224.0.0.1", "8.8.8.8"} {
		if deviceAddress(netip.MustParseAddr(s)) {
			t.Errorf("unsafe dial address %s", s)
		}
	}
}

func TestDeviceAndLineup(t *testing.T) {
	fake := hdhrtest.New(nil)
	server := httptest.NewServer(fake)
	defer server.Close()
	client, err := New("tuner.test", hdhrtest.Transport(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	device, err := client.Discover(t.Context())
	if err != nil || device.Tuners != 2 || device.Model != "HDHR4-2US" {
		t.Fatalf("device=%+v err=%v", device, err)
	}
	channels, err := client.Lineup(t.Context())
	if err != nil || len(channels) != 2 {
		t.Fatalf("channels=%v err=%v", channels, err)
	}
	for _, bad := range []string{"http://evil.test:5004/auto/v7.1", "http://tuner.test/auto/v7.1", "file:///auto/v7.1", "http://u:p@tuner.test:5004/auto/v7.1", "http://tuner.test:5004/auto/v7.1?secret=x", "http://tuner.test:5004/auto/v7.2", "http://tuner.test:5004/auto/%767.1"} {
		fake.Channels[0].URL = bad
		if _, err := client.Lineup(t.Context()); !errors.Is(err, ErrLineup) {
			t.Errorf("accepted hostile URL %q: %v", bad, err)
		}
	}
	if active, _, opens := fake.Counts(); active != 0 || opens != 0 {
		t.Fatal("inspect/lineup tuned a channel")
	}
}

// Every SiliconDust tuner family is an HDHomeRun, not just the CONNECT's
// HDHR. A FLEX 4K was turned away as "not a tuner" while Channels DVR used it.
func TestEveryTunerFamily(t *testing.T) {
	fake := hdhrtest.New(nil)
	server := httptest.NewServer(fake)
	defer server.Close()
	client, err := New("tuner.test", hdhrtest.Transport(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"HDHR4-2US", "HDHR5-4K", "HDHR3-CC", "HDFX-4K", "HDFX-2US", "HDFX-4DT", "HDVR-4K-1TB", "HDVR-2US-1TB", "HDTC-2US", "HDTC-2US-M"} {
		fake.Model = model
		if device, err := client.Discover(t.Context()); err != nil || device.Model != model {
			t.Errorf("%s: device=%+v err=%v", model, device, err)
		}
	}
	// A SERVIO has storage but no tuners; the rest aren't SiliconDust's.
	for _, model := range []string{"HHDD-2TB", "", "hdhr4-2us", "VBOX-XTI-3442"} {
		fake.Model = model
		if _, err := client.Discover(t.Context()); !errors.Is(err, ErrDevice) {
			t.Errorf("accepted model %q: %v", model, err)
		}
	}
}

func TestRedirectAndUnboundedReply(t *testing.T) {
	for _, handler := range []http.HandlerFunc{
		func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://evil.test/discover.json", http.StatusFound)
		},
		func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, (2<<20)+1)) },
	} {
		server := httptest.NewServer(handler)
		c, _ := New("tuner.test", hdhrtest.Transport(server.URL))
		if _, err := c.Discover(t.Context()); err == nil {
			t.Error("accepted redirect/oversized response")
		}
		server.Close()
	}
}

// A tuner answers "807 No Video Data" only after trying a channel for about
// 10 s. The production transport has to wait for that reply, and still give
// up on a tuner that never answers.
func TestLateNoSignalReply(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		delay time.Duration
		want  error
		took  time.Duration
	}{
		{"no signal after 10 s", 10 * time.Second, NoSignal, 10 * time.Second},
		{"no reply", time.Hour, Unavailable, TuneReplyWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				fake := hdhrtest.New(nil)
				fake.Error = "807 No Video Data"
				server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					select {
					case <-time.After(tc.delay):
						fake.ServeHTTP(w, r)
					case <-r.Context().Done():
					}
				}))
				t.Cleanup(server.Close)
				transport := deviceTransport.Clone()
				transport.DialContext = server.Client().Transport.(*http.Transport).DialContext
				t.Cleanup(transport.CloseIdleConnections)
				c, err := New("tuner.test", transport)
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				body, err := c.Open(t.Context(), "/auto/v7.1")
				if body != nil {
					_ = body.Close()
				}
				if !errors.Is(err, tc.want) {
					t.Errorf("err = %v, want %v", err, tc.want)
				}
				if took := time.Since(start); took != tc.took {
					t.Errorf("took %v, want %v", took, tc.took)
				}
			})
		})
	}
}

func TestVendorErrors(t *testing.T) {
	for _, tc := range []struct {
		header string
		want   error
	}{
		{"803 System Busy", Busy}, {"804 Tuner In Use", Busy}, {"805 All Tuners In Use", Busy},
		{"806 Tune Failed", Unavailable}, {"807 No Video Data", NoSignal}, {"811 Content Protection Required", Protected},
		{"807", NoSignal}, {"811", Protected}, {"No Signal", NoSignal}, {"DRM", Protected},
		{"unknown private details", Unavailable},
	} {
		fake := hdhrtest.New(nil)
		fake.Error = tc.header
		server := httptest.NewServer(fake)
		c, _ := New("tuner.test", hdhrtest.Transport(server.URL))
		body, err := c.Open(t.Context(), "/auto/v7.1")
		if body != nil {
			_ = body.Close()
		}
		if !errors.Is(err, tc.want) {
			t.Errorf("%q: %v", tc.header, err)
		}
		server.Close()
	}
}
