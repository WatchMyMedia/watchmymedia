package startup

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/netguard"
)

// Lookup finds a host name's addresses: net.DefaultResolver's LookupNetIP
// with "ip", or a stand-in in tests.
type Lookup func(ctx context.Context, host string) ([]netip.Addr, error)

// LookupWait is how long CheckServer waits for a host name's addresses.
const LookupWait = 3 * time.Second

// localSuffixes end the names of a home or cluster network, which a server
// outside it may not find, and that are never on the internet.
var localSuffixes = []string{".local", ".lan", ".home", ".home.arpa", ".internal", ".localdomain", ".svc", ".cluster.local"}

// CheckServer checks the address a worker is to reach the server at, and
// returns it as the worker takes it (WATCHMYMEDIA_WORKER_SERVER):
// http:// or https://, a host and maybe a port, nothing after. Workers join
// from the local network only, so the address must be on it: an address
// there, or a name whose addresses are all there. A name this server
// can't find is taken when it is one a home or cluster network gives (one
// word, or one ending in .local, .lan, .svc and the like).
func CheckServer(ctx context.Context, raw string, lookup Lookup) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", refuse("give the address workers reach this server at, such as http://192.168.1.10:27587")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", refuse("%q is not an address such as http://192.168.1.10:27587: a scheme, a host and a port, nothing after", raw)
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return "", refuse("%q is not a port", port)
		}
	}
	addr := u.Scheme + "://" + u.Host
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if a, err := netip.ParseAddr(host); err == nil {
		return addr, onNetwork(a, host)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return addr, nil
	}
	ctx, cancel := context.WithTimeout(ctx, LookupWait)
	defer cancel()
	addrs, err := lookup(ctx, host)
	if err != nil || len(addrs) == 0 {
		if !strings.Contains(host, ".") || hasLocalSuffix(host) {
			return addr, nil
		}
		return "", refuse("this server can't find %s; give an address on your network, such as http://192.168.1.10:27587", host)
	}
	for _, a := range addrs {
		if err := onNetwork(a, host); err != nil {
			return "", err
		}
	}
	return addr, nil
}

// onNetwork refuses an address that isn't on the local network: workers
// join from there only, and not over a tailnet.
func onNetwork(a netip.Addr, host string) error {
	switch netguard.Classify(a) {
	case netguard.NetLocal:
		return nil
	case netguard.NetTailnet:
		return refuse("%s is a Tailscale address: workers join over the local network only, so give the server's address there", describe(a, host))
	}
	return refuse("%s isn't on your network: workers join over the local network only, so give the server's address there", describe(a, host))
}

func describe(a netip.Addr, host string) string {
	if a.String() == host {
		return host
	}
	return host + " (" + a.String() + ")"
}

func hasLocalSuffix(host string) bool {
	for _, s := range localSuffixes {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

// SystemLookup finds a name's addresses with the system's resolver.
func SystemLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}
