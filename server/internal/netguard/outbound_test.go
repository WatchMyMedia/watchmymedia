package netguard

import (
	"errors"
	"net/netip"
	"testing"
)

func TestPublic(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"127.0.0.1", "::1", "10.0.0.5", "192.168.1.20", "172.16.4.4", "169.254.169.254", "100.100.1.1", "fe80::1", "fd00::1",
		"fd7a:115c:a1e0::1", "::ffff:192.168.1.20", "0.0.0.0", "0.1.2.3", "224.0.0.1", "255.255.255.255", "192.0.2.10", "198.18.0.1",
		"203.0.113.5", "240.0.0.1", "2001:db8::1", "2001::1", "100::1", "ff02::1", "::",
		// A home address behind NAT64 and 6to4 is still at home.
		"64:ff9b::c0a8:114", "2002:c0a8:0114::1", "64:ff9b::7f00:1",
	} {
		if Public(netip.MustParseAddr(s)) {
			t.Errorf("%s counts as the internet", s)
		}
	}
	for _, s := range []string{"93.184.216.34", "8.8.8.8", "2606:2800:220:1:248:1893:25c8:1946", "64:ff9b::808:808", "::ffff:8.8.8.8"} {
		if !Public(netip.MustParseAddr(s)) {
			t.Errorf("%s does not count as the internet", s)
		}
	}
	if Public(netip.Addr{}) {
		t.Error("the zero address counts as the internet")
	}
}

func TestDialPublic(t *testing.T) {
	t.Parallel()
	for _, a := range []string{"127.0.0.1:443", "[::1]:443", "192.168.1.20:443", "nonsense", "example.com:443"} {
		if err := DialPublic("tcp", a, nil); !errors.Is(err, ErrNotPublic) {
			t.Errorf("dial %s: %v, want it refused", a, err)
		}
	}
	if err := DialPublic("tcp", "93.184.216.34:443", nil); err != nil {
		t.Errorf("dial a public address: %v", err)
	}
}
