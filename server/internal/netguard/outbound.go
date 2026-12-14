package netguard

import (
	"errors"
	"net"
	"net/netip"
	"syscall"
)

// ErrNotPublic refuses a connection to an address that isn't on the
// internet (Public).
var ErrNotPublic = errors.New("address not allowed: not on the internet")

// notRouted are ranges that are not this machine, the home network or a
// tailnet, and still never reach a host on the internet: this network,
// IETF protocol assignments, documentation, benchmarking, reserved, and
// IPv6's discard-only and Teredo ranges. NAT64 and 6to4 are checked by the
// IPv4 address inside them (embedded).
var notRouted = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
}

var (
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour = netip.MustParsePrefix("2002::/16")
)

// Public reports whether an address is on the internet: not this machine,
// the home network, a tailnet, or any other range that is not routed
// globally. What the server connects to because someone gave it an
// address (a picture's link, a browser's push service) has to be, so that
// nobody can point it at a device at home.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() ||
		Classify(a) != NetRemote || contains(notRouted, a) {
		return false
	}
	if inner, ok := embedded(a); ok {
		return Public(inner)
	}
	return true
}

// embedded is the IPv4 address inside a NAT64 (64:ff9b::/96) or 6to4
// (2002::/16) address, which is where a connection to it ends up.
func embedded(a netip.Addr) (netip.Addr, bool) {
	b := a.As16()
	switch {
	case nat64.Contains(a):
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	case sixToFour.Contains(a):
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

// PublicAddress is Public for a dialled address ("ip:port").
func PublicAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	a, err := netip.ParseAddr(host)
	return err == nil && Public(a)
}

// DialPublic is a net.Dialer's Control that refuses every connection to an
// address that isn't Public. It sees the address a name resolved to, so a
// name that resolves into the home network, and a redirect to one, are
// refused too.
func DialPublic(_, address string, _ syscall.RawConn) error {
	if !PublicAddress(address) {
		return ErrNotPublic
	}
	return nil
}
