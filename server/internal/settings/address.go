package settings

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

// KeyOutsideAddress is the address that reaches this server from anywhere,
// as an origin ("https://tv.example.net"), typed by an admin; unset while
// nobody watches from outside. The links people are sent to sign in with
// use it. The server connects to it only when an admin asks it to check an
// address (checkOutsideAddress), and even then can tell only that the
// address leads to this server, not that it works from outside the home.
const KeyOutsideAddress = "server.outside_address"

// DefaultPort is the port an address on the home network means when it is
// typed without one.
const DefaultPort = 27587

// MaxAddressLength is the longest address read: a pasted page's address can
// carry a long path, which is dropped.
const MaxAddressLength = 2048

// ErrAddress is an address that names no server. Its words are for the
// person who typed it.
var ErrAddress = errors.New("that doesn’t look like a server address; try one like tv.example.net or https://tv.example.net:8443")

// typedAddress is an address in parts: http or https if typed, the host and
// port, and whatever follows them.
var typedAddress = regexp.MustCompile(`(?i)^(?:(https?)://)?([^/\\?#]+)(.*)$`)

// addressNames turns an international name into the letters DNS and
// browsers' addresses use, in lower case, and lets through what browsers do:
// a hyphen at a label's ends or in its third and fourth letters.
var addressNames = idna.New(idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false), idna.CheckHyphens(false))

// addressNumber is a last label browsers read as a number, so as an IPv4
// address's end and never a name's.
var addressNumber = regexp.MustCompile(`^(?:[0-9]+|0x[0-9a-f]*)$`)

// ParseAddress reads a server's address as people type or paste it, by the
// rules the apps read one with, and returns the origin it means; empty for
// nothing typed. A typed scheme or port is kept. Without either, a name
// with dots means https (a reverse proxy's, or Tailscale Serve's), and an
// IP address, a .local name or a name without dots means http at the
// server's own port. A path, a query, a fragment and the dot that can end a
// name are dropped: the server is never served under a path. A space
// inside, a user name or password, any other scheme, "https:/host" and a
// scheme typed twice are refused.
//
// testdata/addresses.json has the cases, which the web app's own copy of
// these rules (web/src/lib/serverAddress.ts) is held to as well.
func ParseAddress(typed string) (string, error) {
	text := strings.TrimSpace(typed)
	if text == "" {
		return "", nil
	}
	if len(text) > MaxAddressLength || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", ErrAddress
	}
	parts := typedAddress.FindStringSubmatch(text)
	if parts == nil {
		return "", ErrAddress
	}
	scheme, authority := strings.ToLower(parts[1]), parts[2]
	// "https:/tv.example.net" and "https://https://…" leave a scheme, and
	// so a colon with no port, where the host goes.
	if strings.Contains(authority, "@") || strings.HasSuffix(authority, ":") {
		return "", ErrAddress
	}
	host, port, err := splitPort(authority)
	if err != nil {
		return "", err
	}
	host, isName, err := addressHost(host)
	if err != nil {
		return "", err
	}
	if scheme == "" {
		scheme = "http"
		if port == 0 {
			if isName {
				scheme = "https"
			} else {
				port = DefaultPort
			}
		}
	}
	if port == 0 || (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		return scheme + "://" + host, nil
	}
	return scheme + "://" + host + ":" + strconv.Itoa(port), nil
}

// splitPort takes the port off a typed host; 0 when none was typed.
func splitPort(authority string) (string, int, error) {
	i := strings.LastIndexByte(authority, ':')
	if i < 0 || strings.HasSuffix(authority, "]") {
		return authority, 0, nil
	}
	port, err := strconv.ParseUint(authority[i+1:], 10, 16)
	if err != nil || port == 0 || len(authority[i+1:]) > 5 {
		return "", 0, ErrAddress
	}
	return authority[:i], int(port), nil
}

// addressHost is a typed host as an origin writes it, and whether it is a
// name the internet's DNS could answer: one with dots, and not .local.
func addressHost(typed string) (host string, isName bool, err error) {
	if inside, ok := strings.CutPrefix(typed, "["); ok {
		inside, ok = strings.CutSuffix(inside, "]")
		ip, err := netip.ParseAddr(inside)
		if !ok || err != nil || !ip.Is6() || ip.Is4In6() || ip.Zone() != "" {
			return "", false, ErrAddress
		}
		return "[" + ip.String() + "]", false, nil
	}
	host, err = addressNames.ToASCII(typed)
	if err != nil {
		return "", false, ErrAddress
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || len(host) > 253 {
		return "", false, ErrAddress
	}
	labels := strings.Split(host, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || strings.ContainsFunc(l, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_'
		}) {
			return "", false, ErrAddress
		}
	}
	// A name can't end in a number, so this is an IPv4 address or a slip in
	// one ("192.168.1", "192.168.1.300").
	if addressNumber.MatchString(labels[len(labels)-1]) {
		ip := net.ParseIP(host)
		if ip == nil {
			return "", false, ErrAddress
		}
		return ip.String(), false, nil
	}
	return host, len(labels) > 1 && labels[len(labels)-1] != "local", nil
}

// OutsideAddress returns the address kept for people away from home, or ""
// when none is.
func (s *Store) OutsideAddress(ctx context.Context) string {
	v, _ := s.Get(ctx, KeyOutsideAddress, "")
	return v
}
