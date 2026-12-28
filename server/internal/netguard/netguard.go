// Package netguard works out the real client address behind trusted
// reverse proxies and decides whether that address may use admin features.
package netguard

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Local is the keyword for loopback, private LAN, link-local and Tailscale
// addresses. It is the default for admin networks.
const Local = "local"

// Any is the keyword for every address.
const Any = "any"

var localPrefixes = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"), // Tailscale (and carrier-grade NAT)
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"), // unique local, includes Tailscale's fd7a:115c:a1e0::/48
	netip.MustParsePrefix("fe80::/10"),
}

var tailnetPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
}

// Network classes for activity: the home network, a Tailscale tailnet, or
// the internet.
const (
	NetLocal   = "local"
	NetTailnet = "tailnet"
	NetRemote  = "remote"
)

// Classify says which kind of network an address is on. Tailscale's ranges
// win over the wider local ones that contain them.
func Classify(a netip.Addr) string {
	a = a.Unmap()
	switch {
	case !a.IsValid():
		return NetRemote
	case contains(tailnetPrefixes, a):
		return NetTailnet
	case contains(localPrefixes, a):
		return NetLocal
	}
	return NetRemote
}

// ParseRules splits a list into allowed and excluded prefixes. Entries
// starting with "!" are exclusions, which win over any allowed range: for
// example "local,!192.168.65.0/24" allows local networks except Docker
// Desktop's gateway range.
func ParseRules(list []string) (allow, deny []netip.Prefix, err error) {
	var in, out []string
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if rest, ok := strings.CutPrefix(s, "!"); ok {
			out = append(out, rest)
		} else {
			in = append(in, s)
		}
	}
	if allow, err = Parse(in); err != nil {
		return nil, nil, err
	}
	if deny, err = Parse(out); err != nil {
		return nil, nil, err
	}
	return allow, deny, nil
}

// Parse turns addresses, CIDR ranges and the keywords "local" and "any"
// into prefixes.
func Parse(list []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if strings.HasPrefix(s, "!") {
			return nil, fmt.Errorf("%q: exclusions are not allowed here", s)
		}
		switch strings.ToLower(s) {
		case "":
			continue
		case Local:
			out = append(out, localPrefixes...)
			continue
		case Any:
			out = append(out, netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0"))
			continue
		}
		if strings.Contains(s, "/") {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, fmt.Errorf("%q is not an address or CIDR range", s)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("%q is not an address or CIDR range", s)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// SplitList splits a comma-separated env value.
func SplitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func contains(ps []netip.Prefix, a netip.Addr) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Guard holds the trusted proxies and admin networks.
type Guard struct {
	trusted     []netip.Prefix
	admin       []netip.Prefix
	adminDeny   []netip.Prefix
	remoteAdmin atomic.Bool
	adminAll    bool // admin networks take every address, as "any" does

	log    *slog.Logger // nil is slog.Default()
	mu     sync.Mutex
	warned map[netip.Addr]bool  // untrusted proxies already logged
	hides  map[netip.Addr]Hides // the relays that left a client unknown (Hiding)
}

// New builds a guard from parsed prefixes. adminExcluded wins over
// adminNetworks.
func New(trustedProxies, adminNetworks []netip.Prefix, adminExcluded ...netip.Prefix) *Guard {
	g := &Guard{trusted: trustedProxies, admin: adminNetworks, adminDeny: adminExcluded,
		adminAll: coversAll(adminNetworks, adminExcluded)}
	g.SetRemoteAdmin(true)
	return g
}

// SetRemoteAdmin changes whether HTTPS clients may administer away from trusted networks.
func (g *Guard) SetRemoteAdmin(enabled bool) { g.remoteAdmin.Store(enabled) }

func (g *Guard) RemoteAdmin() bool { return g.remoteAdmin.Load() }

// Allowed rechecks a request against the current switch, including long-lived streams.
func (g *Guard) Allowed(ctx context.Context) bool {
	i, ok := From(ctx)
	return ok && (i.Trusted || (g.RemoteAdmin() && i.HTTPS && !i.unnamed))
}

// Trusted reports whether setup and password-free admin work on this network.
func Trusted(ctx context.Context) bool { i, ok := From(ctx); return ok && i.Trusted }

// coversAll reports whether allow takes every IPv4 and IPv6 address and deny
// takes none back.
func coversAll(allow, deny []netip.Prefix) bool {
	var v4, v6 bool
	for _, p := range allow {
		if p.Bits() == 0 {
			v4, v6 = v4 || p.Addr().Is4(), v6 || p.Addr().Is6()
		}
	}
	return v4 && v6 && len(deny) == 0
}

// Default trusts no proxies and allows admin features from local networks.
func Default() *Guard { return New(nil, localPrefixes) }

// Info is what the middleware learned about a request's client.
type Info struct {
	IP netip.Addr
	// Proxied is true when the real client is unknown: a forwarding peer
	// that is not in trusted proxies forwarded the request (see
	// Guard.untrustedProxy), or a trusted proxy sent it without naming a
	// client in X-Forwarded-For. IP is then the proxy's address and the
	// real client could be anywhere, so it counts as remote: use Loopback
	// rather than IP.IsLoopback, and do not classify IP.
	Proxied bool
	// Forwarded is, behind an untrusted proxy, the client address the
	// proxy's headers name: the last X-Forwarded-For entry, else
	// X-Real-Ip, else the last Forwarded for=. It is not verified (anyone
	// who reaches the server can send the headers), so it only tells
	// clients of one proxy apart, for limits keyed on the client: it never
	// grants anything, and it is not shown or recorded as the client's
	// address. It is invalid when the client is not proxied or no header
	// names an address. Limits use it only behind a Relay.
	Forwarded   netip.Addr
	unnamed     bool // a trusted proxy named no client: no admin, even over HTTPS
	RemoteAdmin bool // snapshot of the switch for refusal wording
	Trusted     bool // setup and password-free admin work here
	// Home is Trusted on admin networks that leave some address out: the
	// client is known to be at home or on the tailnet, so limits meant
	// for strangers (an account's hourly lock, the server's ceiling on
	// failed sign-in checks) let it through. Admin networks that take
	// every address ("any") make everyone Trusted, and nobody Home.
	Home  bool
	Admin bool // the client may use admin features from here
	// HTTPS is true when the client connected over TLS: to this server, or
	// to a proxy that says so in X-Forwarded-Proto and is either trusted or
	// on a trusted network (see Guard.HTTPS).
	HTTPS bool
}

// Loopback reports whether the client is on this machine itself, not
// relayed by a proxy here.
func (i Info) Loopback() bool { return !i.Proxied && i.IP.IsLoopback() }

// Client is the client's own address, as it may be shown, recorded or sent
// on: invalid when the client is unknown (Proxied), since IP is then a
// proxy's, the same for everyone it serves.
func (i Info) Client() netip.Addr {
	if i.Proxied {
		return netip.Addr{}
	}
	return i.IP
}

// ClientIP is the request's Client as text: the address sessions record,
// history shows and the sign-in check's provider is told. It is "" when the
// client is unknown or the request did not pass through the middleware.
func ClientIP(ctx context.Context) string {
	i, _ := From(ctx)
	if a := i.Client(); a.IsValid() {
		return a.String()
	}
	return ""
}

// Relay is, for a request whose client is unknown (Proxied), the proxy that
// relayed it, when it is one this server's clients plausibly come through:
// a trusted proxy that named no client, or a forwarding peer on a local
// network (a reverse proxy on this machine or the LAN that nobody listed in
// trusted proxies). Limits keyed on the client count all of its clients
// together under it, as well as apart by Forwarded, so that neither naming
// a new client in each request nor naming none escapes them.
//
// It is invalid for every other request, including one from a peer on the
// internet that sends forwarding headers: nobody set that up as this
// server's proxy, so limits count it as the client it is, by IP, whatever
// its headers say.
func (i Info) Relay() netip.Addr {
	if i.Proxied && (i.unnamed || Classify(i.IP) != NetRemote) {
		return i.IP
	}
	return netip.Addr{}
}

type ctxKey struct{}

// NewContext stores info as the middleware would, for tests and internal
// callers.
func NewContext(ctx context.Context, info Info) context.Context {
	return context.WithValue(ctx, ctxKey{}, info)
}

// From returns the client info the middleware stored.
func From(ctx context.Context) (Info, bool) {
	i, ok := ctx.Value(ctxKey{}).(Info)
	return i, ok
}

// OnLocalNetwork reports whether the request comes from the home network
// itself: a client the server knows (not one a proxy relayed) at a
// loopback, private or link-local address, the tailnet left out. Requests
// that did not pass through the middleware are not.
func OnLocalNetwork(ctx context.Context) bool {
	i, ok := From(ctx)
	return ok && !i.Proxied && Classify(i.IP) == NetLocal
}

// AdminAllowed reports whether admin features work on this request.
// Requests that did not pass through the middleware are refused.
func AdminAllowed(ctx context.Context) bool {
	i, ok := From(ctx)
	return ok && i.Admin
}

// ClientIP returns the address of the client that made the request. The
// connection's address is used unless it is a trusted proxy; then
// X-Forwarded-For is read from the right, skipping trusted proxies, so a
// client cannot spoof its address by sending the header itself. When the
// header names no client, it is the last trusted hop's address, and the
// middleware counts the client as unknown (see clientIP).
func (g *Guard) ClientIP(r *http.Request) netip.Addr {
	a, _ := g.clientIP(r)
	return a
}

// clientIP is ClientIP, also reporting whether the address is the client's.
// It is not when a trusted proxy sent an X-Forwarded-For that ends in
// something other than an address: the request could have come from anyone
// the proxy serves, and taking the proxy's own address (loopback, for a
// proxy on this machine) would let every one of them in as local. A request
// from a trusted proxy's address that names no client at all is that
// machine's own, such as the menu bar app asking the server for its status;
// a proxy names the client it forwards (README: trusted proxies must send
// X-Forwarded-For).
func (g *Guard) clientIP(r *http.Request) (netip.Addr, bool) {
	remote := remoteAddr(r.RemoteAddr)
	if !remote.IsValid() || !contains(g.trusted, remote) {
		return remote, true
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for hop := range strings.SplitSeq(h, ",") {
			if strings.TrimSpace(hop) != "" {
				hops = append(hops, hop)
			}
		}
	}
	client := remote
	for _, hop := range slices.Backward(hops) {
		a := parseHop(hop)
		if !a.IsValid() {
			return client, false // garbage: whoever is behind the last trusted hop is unknown
		}
		client = a
		if !contains(g.trusted, a) {
			return client, true
		}
	}
	// No hop named, or every hop named is a trusted proxy: the first of them
	// (or the connection's own address) made the request itself, such as a
	// browser on the proxy's machine.
	return client, true
}

// HTTPS reports whether the client connected over TLS. Behind a proxy that
// is the proxy's X-Forwarded-Proto, believed from a trusted proxy and from
// a forwarding peer on a trusted network, such as a reverse proxy on this
// machine that nobody listed in trusted proxies. That peer's clients stay
// unknown (no setup, no password-free admin), but an admin among them, on
// the proxy's HTTPS address, is no worse placed than any admin away from
// home. Lying gains such a peer nothing: without forwarding headers it
// would be a trusted client itself, with more than HTTPS gives. A peer
// anywhere else cannot claim it.
func (g *Guard) HTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !g.believesForwarding(r) {
		return false
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// Host is the address the client asked for: the request's Host, or, from
// a peer whose X-Forwarded-Proto HTTPS believes, its X-Forwarded-Host, for
// proxies that rewrite Host to the server's own address.
func (g *Guard) Host(r *http.Request) string {
	if g != nil && g.believesForwarding(r) {
		if h, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ","); strings.TrimSpace(h) != "" {
			return strings.TrimSpace(h)
		}
	}
	return r.Host
}

// believesForwarding reports whether r's forwarding headers are believed:
// it came from a trusted proxy, or from a forwarding peer on an admin
// network (see HTTPS).
func (g *Guard) believesForwarding(r *http.Request) bool {
	remote := remoteAddr(r.RemoteAddr)
	if !remote.IsValid() {
		return false
	}
	return contains(g.trusted, remote) || (g.untrustedProxy(r) && g.onTrustedNetwork(remote))
}

// onTrustedNetwork reports whether a is on the admin networks.
func (g *Guard) onTrustedNetwork(a netip.Addr) bool {
	return a.IsValid() && contains(g.admin, a) && !contains(g.adminDeny, a)
}

// forwardHeaders name the client a proxy forwarded a request for.
var forwardHeaders = []string{"X-Forwarded-For", "Forwarded", "X-Real-Ip"}

// untrustedProxy refuses local privileges when an untrusted peer supplies
// forwarding headers. Native servers can see Docker proxies as RFC1918 or
// IPv6 peers as well as loopback. Never infer the original client's network
// from that peer; a direct client adding a header can only lose privileges.
func (g *Guard) untrustedProxy(r *http.Request) bool {
	remote := remoteAddr(r.RemoteAddr)
	if !remote.IsValid() || contains(g.trusted, remote) {
		return false
	}
	for _, h := range forwardHeaders {
		if len(r.Header.Values(h)) > 0 {
			return true
		}
	}
	return false
}

// forwardedClient is the client an untrusted proxy's headers name, as the
// proxy itself would have written it: a proxy appends its client to
// X-Forwarded-For, so the last entry is the one it added, and earlier ones
// came from the client. It is invalid when the header that names the
// client does not end in an address.
func forwardedClient(r *http.Request) netip.Addr {
	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		var last string
		for _, h := range xff {
			for hop := range strings.SplitSeq(h, ",") {
				if strings.TrimSpace(hop) != "" {
					last = hop
				}
			}
		}
		return parseHop(last)
	}
	if xri := r.Header.Values("X-Real-Ip"); len(xri) > 0 {
		return parseHop(xri[len(xri)-1])
	}
	fwd := r.Header.Values("Forwarded")
	if len(fwd) == 0 {
		return netip.Addr{}
	}
	elems := strings.Split(fwd[len(fwd)-1], ",")
	for pair := range strings.SplitSeq(elems[len(elems)-1], ";") {
		k, v, _ := strings.Cut(strings.TrimSpace(pair), "=")
		if strings.EqualFold(k, "for") {
			return parseHop(strings.Trim(v, `"`))
		}
	}
	return netip.Addr{}
}

// maxWarned bounds the untrusted proxies warned about, one line each, and
// the proxies Hiding lists.
const maxWarned = 8

// Warnings about proxies, logged once per proxy address (unknownThrough).
const (
	untrustedWarning = "a proxy on this machine forwarded a request but is not trusted, so its clients count as unknown internet clients: no first-run setup, admin as away from home (HTTPS, remote admin on, the password asked again), and no client address in history; " +
		"if it is your reverse proxy, add it to network.trusted_proxies (WATCHMYMEDIA_TRUSTED_PROXIES)"
	unnamedWarning = "a trusted proxy sent an X-Forwarded-For that does not end in a client address, so the client counts as an unknown internet client: no first-run setup, no admin settings, and no client address in history; " +
		"check the proxy's X-Forwarded-For setting"
)

// Hides is a proxy in front of the server whose clients it could not name.
// Each of them is an unknown internet client, so what they play is kept with
// no address.
type Hides struct {
	Proxy netip.Addr
	// Unnamed is true for a trusted proxy whose X-Forwarded-For named no
	// client. Otherwise the proxy is not in trusted proxies, and what it
	// says of its clients is not believed.
	Unnamed bool
	// NoForwardedFor is true for an untrusted proxy that has forwarded a
	// request with no client in X-Forwarded-For: it sent Forwarded or
	// X-Real-IP alone, or the header empty. Listing that proxy as trusted
	// would not name its clients. clientIP reads no other header, and counts
	// a trusted proxy's request without one as the proxy's own, so everyone
	// it forwards would be that machine: at home, and trusted if it is.
	NoForwardedFor bool
}

// Hiding lists the proxies that have left a client unknown since the guard
// was made, by address. Only a peer on this machine, a private network or
// the tailnet is listed (Info.Relay): one at a public address that sends
// forwarding headers is in the log alone, because anyone on the internet can
// send them. What is listed need not be a proxy of the admin's. Where
// something in front gives every client one private address, as Docker
// Desktop does for a published port, a stranger who sends such a header is
// listed under that address. It holds no more than maxWarned, the first to
// come. A proxy that stops, or one put right in the configuration, leaves
// the list when the server next starts.
func (g *Guard) Hiding() []Hides {
	g.mu.Lock()
	out := make([]Hides, 0, len(g.hides))
	for _, h := range g.hides {
		out = append(out, h)
	}
	g.mu.Unlock()
	slices.SortFunc(out, func(a, b Hides) int { return a.Proxy.Compare(b.Proxy) })
	return out
}

// namesAHop reports whether the request's X-Forwarded-For holds anything at
// all: what clientIP would read a client from, once the peer is trusted.
func namesAHop(r *http.Request) bool {
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for hop := range strings.SplitSeq(h, ",") {
			if strings.TrimSpace(hop) != "" {
				return true
			}
		}
	}
	return false
}

// unknownThrough notes a request whose client a proxy left unknown: the
// proxy is kept for Hiding when it is a relay, and the first request from
// each proxy is logged, saying what to do. bare is a request with no client
// in X-Forwarded-For. Every such request comes here, so all of it is settled
// under one lock.
func (g *Guard) unknownThrough(i Info, bare bool, msg string) {
	relay := i.Relay()
	g.mu.Lock()
	if relay.IsValid() {
		h, kept := g.hides[relay]
		switch {
		case kept && bare && !h.NoForwardedFor:
			// It sent the header before and not now: the worse of the two is told.
			h.NoForwardedFor = true
			g.hides[relay] = h
		case !kept && len(g.hides) < maxWarned:
			if g.hides == nil {
				g.hides = map[netip.Addr]Hides{}
			}
			g.hides[relay] = Hides{Proxy: relay, Unnamed: i.unnamed, NoForwardedFor: bare && !i.unnamed}
		}
	}
	warn := !g.warned[i.IP] && len(g.warned) < maxWarned
	if warn {
		if g.warned == nil {
			g.warned = map[netip.Addr]bool{}
		}
		g.warned[i.IP] = true
	}
	g.mu.Unlock()
	if !warn {
		return
	}
	log := g.log
	if log == nil {
		log = slog.Default()
	}
	log.Warn(msg, "proxy", i.IP.String())
}

// Middleware stores Info on every request's context.
func (g *Guard) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, named := g.clientIP(r)
		info := Info{IP: ip, Trusted: g.onTrustedNetwork(ip), HTTPS: g.HTTPS(r)}
		switch {
		case g.untrustedProxy(r):
			// The client is unknown: only admin networks that take
			// every address admit it.
			info.Proxied, info.Trusted = true, g.adminAll
			info.Forwarded = forwardedClient(r)
			g.unknownThrough(info, !namesAHop(r), untrustedWarning)
		case !named:
			info.Proxied, info.unnamed, info.Trusted = true, true, g.adminAll
			g.unknownThrough(info, false, unnamedWarning)
		}
		info.RemoteAdmin = g.RemoteAdmin()
		info.Home = info.Trusted && !g.adminAll
		// An untrusted proxy's client is an internet client: over HTTPS
		// it gets what any admin away from home gets, never what Trusted
		// gives. A trusted proxy that named no client is misconfigured,
		// and stays closed.
		info.Admin = info.Trusted || (g.RemoteAdmin() && info.HTTPS && !info.unnamed)
		next.ServeHTTP(w, r.WithContext(NewContext(r.Context(), info)))
	})
}

func remoteAddr(s string) netip.Addr {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap()
	}
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		host = s
	}
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

func parseHop(s string) netip.Addr {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap()
	}
	return remoteAddr(s) // "1.2.3.4:5678" or "[::1]:80"
}
