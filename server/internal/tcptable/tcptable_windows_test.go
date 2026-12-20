//go:build windows

package tcptable

import (
	"net"
	"net/netip"
	"os"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

// A listener and both ends of a connection to it are listed with this
// process, on IPv4 and IPv6, each end from its own side.
func TestRead(t *testing.T) {
	self := uint32(os.Getpid()) //nolint:gosec // G115: process IDs are DWORDs
	for _, c := range []struct {
		network, addr string
		family        uint16
	}{{"tcp4", "127.0.0.1:0", windows.AF_INET}, {"tcp6", "[::1]:0", windows.AF_INET6}} {
		t.Run(c.network, func(t *testing.T) {
			ln, err := net.Listen(c.network, c.addr)
			if err != nil {
				t.Skipf("no %s loopback: %v", c.network, err)
			}
			defer ln.Close()
			at := endOf(ln.Addr())
			listeners, err := Read(c.family, Listeners)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(listeners, func(r Row) bool { return r.Local == at && r.PID == self }) {
				t.Errorf("%s isn't listed as this process's listener", at)
			}
			dialed, err := net.Dial(c.network, at.String())
			if err != nil {
				t.Fatal(err)
			}
			defer dialed.Close()
			from := endOf(dialed.LocalAddr())
			conns, err := Read(c.family, Connections)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []Row{{from, at, self}, {at, from, self}} {
				if !slices.Contains(conns, want) {
					t.Errorf("no row %+v", want)
				}
			}
		})
	}
}

func endOf(a net.Addr) netip.AddrPort {
	ap := a.(*net.TCPAddr).AddrPort() //nolint:forcetypeassert // a TCP socket's
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
}
