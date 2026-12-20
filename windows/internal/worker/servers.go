package worker

import (
	"cmp"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"watchmymedia/windows/internal/release"
)

// ServiceType is what servers announce themselves as on the network.
const ServiceType = "_watchmymedia._tcp.local"

// Server is a server found on the network, or entered by its address.
type Server struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Address string `json:"address"` // http://host:port
	Version string `json:"version,omitempty"`
	// Model is the machine it runs on, such as Mac Studio, when its
	// announcement says.
	Model string `json:"model,omitempty"`
}

// Merge is the servers in lists, each address once: setup's own browse and
// those the program found. Two servers that announce one id at different
// addresses are both listed, as the program lists them.
func Merge(lists ...[]Server) []Server {
	var out []Server
	at := map[string]int{}
	for _, list := range lists {
		for _, s := range list {
			key := strings.ToLower(s.Address)
			i, ok := at[key]
			if !ok {
				at[key] = len(out)
				out = append(out, s)
				continue
			}
			o := &out[i]
			o.ID, o.Name, o.Version, o.Model = cmp.Or(o.ID, s.ID), cmp.Or(o.Name, s.Name), cmp.Or(o.Version, s.Version), cmp.Or(o.Model, s.Model)
		}
	}
	return out
}

// Label is how the server list shows it: its name, or its address.
func (s Server) Label() string {
	if n := Shown(s.Name); n != "" {
		return n
	}
	return s.Host()
}

// shownMost is how many characters of a name a server announces, or its
// status gives, are shown: the rest becomes "…", so that a long one stays
// on its line in setup's list, a heading or a question.
const shownMost = 32

// Shown is a name a server gave, as WatchMyMedia shows it: only what
// prints, so that no control character or direction mark turns around
// the words beside it, every kind of space a plain one and runs of them
// one, and at most shownMost characters.
func Shown(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) <= shownMost {
		return name
	}
	r := []rune(name)[:shownMost-1]
	return strings.TrimRight(string(r), " ") + "…"
}

// Entry is the server's row in setup's list: its name, the line under
// it, and why it can't be chosen, for a server below the floor.
func (s Server) Entry() (name, detail, note string) {
	if s.Behind() {
		note = "Needs an update first"
	}
	return s.Label(), s.Detail(), note
}

// Detail is the line under its name in the list: the machine and its
// address, or the address alone.
func (s Server) Detail() string {
	if m := Shown(s.Model); m != "" {
		return m + " · " + s.Host()
	}
	return s.Host()
}

// WebAddress is the server's address to open in the browser: only a web
// address, never another kind Windows would open some other way.
func WebAddress(address string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	return u.String(), true
}

// Host is the address without its scheme and the usual port.
func (s Server) Host() string {
	u, err := url.Parse(s.Address)
	if err != nil || u.Host == "" {
		return s.Address
	}
	if u.Port() == "27587" {
		return u.Hostname()
	}
	return u.Host
}

// Floor is the first release with a worker. Nothing older is ever
// installed: it has no worker, so the service and the update task would
// break for good. From the floor up, a worker runs its server's exact
// version, older or newer than its own. The server keeps the same number
// in a file its tests share with these.
const Floor = "3.3.0"

// Behind: the server runs a release older than the floor, so it must be
// updated before this PC can help it. Any other version is one this PC
// moves to by itself.
func (s Server) Behind() bool {
	return s.Version != "" && Older(s.Version, Floor)
}

// Record is one DNS record of a server's announcement, in the parts the
// list needs. Windows' DNS-SD browse hands them over a few at a time.
type Record struct {
	Name   string   // the owner's name
	Type   uint16   // the record type
	Target string   // PTR: the instance; SRV: the host
	Port   uint16   // SRV
	Text   []string // TXT, key=value
	Addr   netip.Addr
}

// Record types.
const (
	TypeA    = 1
	TypePTR  = 12
	TypeTXT  = 16
	TypeAAAA = 28
	TypeSRV  = 33
)

// Found gathers records into servers as they come.
type Found struct {
	instances map[string]*instance // by instance name, lower case
	hosts     map[string][]netip.Addr
	order     []string
}

type instance struct {
	name, host string
	port       uint16
	text       map[string]string
}

// Add takes records in; it says whether the list may have changed.
func (f *Found) Add(records []Record) bool {
	if f.instances == nil {
		f.instances, f.hosts = map[string]*instance{}, map[string][]netip.Addr{}
	}
	changed := false
	get := func(name string) *instance {
		k := strings.ToLower(strings.TrimSuffix(name, "."))
		in := f.instances[k]
		if in == nil {
			in = &instance{name: strings.TrimSuffix(name, ".")}
			f.instances[k] = in
			f.order = append(f.order, k)
		}
		return in
	}
	for _, r := range records {
		switch r.Type {
		case TypePTR:
			if strings.EqualFold(strings.TrimSuffix(r.Name, "."), ServiceType) && r.Target != "" {
				get(r.Target)
				changed = true
			}
		case TypeSRV:
			in := get(r.Name)
			in.host, in.port = strings.ToLower(strings.TrimSuffix(r.Target, ".")), r.Port
			changed = true
		case TypeTXT:
			in := get(r.Name)
			in.text = map[string]string{}
			for _, t := range r.Text {
				k, v, _ := strings.Cut(t, "=")
				in.text[strings.ToLower(k)] = v
			}
			changed = true
		case TypeA, TypeAAAA:
			h := strings.ToLower(strings.TrimSuffix(r.Name, "."))
			if r.Addr.IsValid() && !slices.Contains(f.hosts[h], r.Addr) {
				f.hosts[h] = append(f.hosts[h], r.Addr)
				changed = true
			}
		}
	}
	return changed
}

// Unresolved are the instances still missing their host or address.
func (f *Found) Unresolved() []string {
	var out []string
	for _, k := range f.order {
		in := f.instances[k]
		if strings.HasSuffix(strings.ToLower(in.name), "."+ServiceType) && (in.port == 0 || len(f.hosts[in.host]) == 0) {
			out = append(out, in.name)
		}
	}
	return out
}

// Servers are the servers whose address is known, in the order found,
// once each: one server announced on two interfaces is one, but two at
// different addresses that give one id (a copy of a server's data, say)
// are both listed, for the person to tell apart.
func (f *Found) Servers() []Server {
	var out []Server
	for _, k := range f.order {
		in := f.instances[k]
		name, ok := instanceLabel(in.name)
		addrs := f.hosts[in.host]
		if !ok || in.port == 0 || len(addrs) == 0 {
			continue
		}
		// IPv4 first: it's what the server's other clients use at home.
		addr := addrs[0]
		for _, a := range addrs {
			if a.Is4() {
				addr = a
				break
			}
		}
		s := Server{ID: in.text["id"], Name: name, Version: release.Bare(in.text["version"]), Model: in.text["model"],
			Address: "http://" + net.JoinHostPort(addr.String(), strconv.Itoa(int(in.port)))}
		if slices.ContainsFunc(out, func(o Server) bool { return o.ID == s.ID && strings.EqualFold(o.Address, s.Address) }) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// instanceLabel is an instance's name without the service: "Robin's
// server" from "Robin's server._watchmymedia._tcp.local", with DNS-SD's
// escapes undone.
func instanceLabel(name string) (string, bool) {
	suffix := "." + ServiceType
	if len(name) <= len(suffix) || !strings.EqualFold(name[len(name)-len(suffix):], suffix) {
		return "", false
	}
	return unescape(name[:len(name)-len(suffix)]), true
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			if i+3 < len(s) && isDigits(s[i+1:i+4]) {
				n, _ := strconv.Atoi(s[i+1 : i+4])
				b = append(b, byte(n))
				i += 3
				continue
			}
			i++
			c = s[i]
		}
		b = append(b, c)
	}
	return string(b)
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// ParseAddress is a server's address as someone types it: 192.168.1.10,
// nas-box:27587 or http://192.168.1.10:27587. The port is the server's
// usual one when none is given.
func ParseAddress(typed string) (string, bool) {
	a := strings.TrimRight(strings.TrimSpace(typed), "/")
	if a == "" {
		return "", false
	}
	if !strings.Contains(a, "://") {
		a = "http://" + a
	}
	u, err := url.Parse(a)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
		return "", false
	}
	host := u.Host
	if u.Port() == "" {
		port := "27587"
		if u.Scheme == "https" {
			port = "443"
		}
		host = net.JoinHostPort(u.Hostname(), port)
	}
	return u.Scheme + "://" + host, true
}

// Older: version a comes before b. Versions are major.minor.patch, with an
// optional -alpha.N, -beta.N or -rc.N; one that isn't a version is never
// older or newer.
func Older(a, b string) bool {
	x, okA := parseVersion(a)
	y, okB := parseVersion(b)
	if !okA || !okB {
		return false
	}
	return slices.Compare(x, y) < 0
}

func parseVersion(v string) ([]int, bool) {
	v = release.Bare(v)
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return nil, false
	}
	out := make([]int, 0, 5)
	for _, p := range parts {
		n, ok := number(p)
		if !ok {
			return nil, false
		}
		out = append(out, n)
	}
	// A release comes after its pre-releases.
	if !hasPre {
		return append(out, 3, 0), true
	}
	kind, num, _ := strings.Cut(pre, ".")
	rank := map[string]int{"alpha": 0, "beta": 1, "rc": 2}
	r, ok := rank[kind]
	n, isNumber := number(num)
	if !ok || !isNumber {
		return nil, false
	}
	return append(out, r, n), true
}

// number is a version's part, digits alone: strconv takes "+3" and "-0"
// too, which no version is written with.
func number(p string) (int, bool) {
	if p == "" || strings.Trim(p, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(p)
	return n, err == nil
}
