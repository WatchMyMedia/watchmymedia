// Package discovery announces the server on the local network with
// multicast DNS (DNS-SD), so TV and phone apps can list servers at home
// without anyone typing an address. The service is
// "<server name>._watchmymedia._tcp.local." with TXT records:
//
//	id       the server's stable random ID (GET /api/server returns the same)
//	version  the server version
//	api      the API level clients check against
//	path     "/" (the API lives under <path>api/)
//	model    what the machine is, as its system names it ("Mac Studio"),
//	         left out when it names none; at most 64 bytes
//
// It only works where the server shares the LAN's multicast domain: a native
// install, or Docker with network_mode: host.
package discovery

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/brutella/dnssd"
	dnslog "github.com/brutella/dnssd/log"

	"watchmymedia/server/internal/logline"
)

const ServiceType = "_watchmymedia._tcp"

// Info is what is announced.
type Info struct {
	ID       string
	Name     string
	Version  string
	APILevel int
	Port     int
	// Model asks what the machine is (workers.ThisSystem), for apps to
	// show beside the address; nil, or "", for none. Run asks it, never
	// New: on a Mac it runs system_profiler, which can take seconds, and
	// the server's start doesn't wait for it.
	Model func(context.Context) string
}

// maxModel is the most of a model announced, in bytes: a TXT string holds
// 255 with its key.
const maxModel = 64

// Advertiser keeps the service announced until its context ends.
type Advertiser struct {
	mu sync.Mutex
	rp dnssd.Responder
	// hdl is the service announced, nil until Run announces it; model what
	// Info.Model said.
	hdl   dnssd.ServiceHandle
	info  Info
	model string
	log   *slog.Logger
	done  chan struct{}
}

// New prepares the announcement, and checks it; Run sends it.
func New(info Info, log *slog.Logger) (*Advertiser, error) {
	// The library logs to stdout by default; send it to our log instead.
	// What others on the network announce is theirs: the kept log has none.
	dnslog.Info.SetOutput(logWriter{logline.Alone(log)})
	rp, err := dnssd.NewResponder()
	if err != nil {
		return nil, err
	}
	return newWith(rp, info, log)
}

func newWith(rp dnssd.Responder, info Info, log *slog.Logger) (*Advertiser, error) {
	a := &Advertiser{rp: rp, info: info, log: log, done: make(chan struct{})}
	if _, err := dnssd.NewService(a.config()); err != nil {
		return nil, err
	}
	return a, nil
}

// config is the service announced.
func (a *Advertiser) config() dnssd.Config {
	return dnssd.Config{
		Name: instanceName(a.info.Name),
		Type: ServiceType,
		// Our own host name, so the operating system's record for its name
		// (which mDNSResponder or Avahi already answers) is left alone.
		Host: "watchmymedia-" + shortID(a.info.ID),
		Port: a.info.Port,
		Text: a.text(),
	}
}

// add announces the service. Under mu.
func (a *Advertiser) add() error {
	sv, err := dnssd.NewService(a.config())
	if err != nil {
		return err
	}
	a.hdl, err = a.rp.Add(sv)
	return err
}

// text is the announcement's TXT records.
func (a *Advertiser) text() map[string]string {
	text := map[string]string{
		"id":      a.info.ID,
		"version": a.info.Version,
		"api":     fmt.Sprint(a.info.APILevel),
		"path":    "/",
	}
	model := strings.TrimSpace(strings.ToValidUTF8(a.model, ""))
	for len(model) > maxModel {
		_, size := utf8.DecodeLastRuneInString(model)
		model = model[:len(model)-size]
	}
	if model = strings.TrimSpace(model); model != "" {
		text["model"] = model
	}
	return text
}

// Run asks what the machine is, announces the service with it and answers
// queries until ctx ends, then says goodbye so browsers drop it at once.
// The model is asked before the first announcement, in Run's goroutine
// rather than the server's start, not filled in after it: the responder
// copies a service while it probes, so a TXT record changed in its first
// second is lost, and announcing the service again has browsers see the
// server leave.
func (a *Advertiser) Run(ctx context.Context) {
	defer close(a.done)
	var model string
	if a.info.Model != nil {
		model = a.info.Model(ctx)
	}
	if ctx.Err() != nil {
		return
	}
	a.mu.Lock()
	a.model = model
	err := a.add()
	service := instanceName(a.info.Name) + "." + ServiceType + ".local"
	a.mu.Unlock()
	if err != nil {
		a.log.Warn("local network announcement unavailable", "err", err)
		return
	}
	a.log.Info("announcing on the local network", "service", service, "port", a.info.Port)
	if err := a.rp.Respond(ctx); err != nil && ctx.Err() == nil {
		a.log.Warn("local network announcement stopped", "err", err)
	}
}

// Done is closed once Run has returned and the goodbye has been sent.
func (a *Advertiser) Done() <-chan struct{} { return a.done }

// Rename announces the server under a new name.
func (a *Advertiser) Rename(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if instanceName(name) == instanceName(a.info.Name) {
		return
	}
	a.info.Name = name
	if a.hdl == nil {
		return // Run announces it under this name
	}
	a.rp.Remove(a.hdl)
	if err := a.add(); err != nil {
		a.log.Warn("re-announce under new name", "name", name, "err", err)
	}
}

// instanceName makes a DNS-SD instance name: at most 63 bytes, no dots
// (which would read as label separators in some browsers).
func instanceName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, ".", " "))
	if name == "" {
		name = "WatchMyMedia"
	}
	// Cut to 63 bytes without splitting a character, as auth's clip does.
	if n := 63; len(name) > n {
		for n > 0 && !utf8.RuneStart(name[n]) {
			n--
		}
		name = name[:n]
	}
	return name
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

type logWriter struct{ log *slog.Logger }

func (w logWriter) Write(p []byte) (int, error) {
	w.log.Debug("mdns", "msg", string(bytes.TrimSpace(p)))
	return len(p), nil
}

// Found is a server announced on the local network.
type Found struct {
	ID, Name, Version string
	// Address is where its API is, such as http://192.168.1.10:27587.
	Address string
}

// Watch follows the servers announced on the local network until ctx
// ends, calling found with all of them, by name, whenever one comes or
// goes. An IPv4 address is preferred to an IPv6 one (pickIP). Two
// announcements of one ID at different addresses are both listed: a
// machine may be posing as a server, and a worker doesn't choose between
// them.
func Watch(ctx context.Context, found func([]Found)) error {
	var mu sync.Mutex
	byInstance := map[string]Found{}
	tell := func() {
		seen := map[[2]string]bool{}
		list := make([]Found, 0, len(byInstance))
		for _, f := range byInstance {
			if key := [2]string{f.ID, f.Address}; !seen[key] {
				seen[key] = true
				list = append(list, f)
			}
		}
		slices.SortFunc(list, func(a, b Found) int {
			return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID), strings.Compare(a.Address, b.Address))
		})
		found(list)
	}
	add := func(e dnssd.BrowseEntry) {
		id, ip := e.Text["id"], pickIP(e.IPs)
		if id == "" || ip == nil || e.Port == 0 {
			return
		}
		host := ip.String()
		if ip.IsLinkLocalUnicast() && e.IfaceName != "" {
			host += "%" + e.IfaceName
		}
		addr := "http://" + net.JoinHostPort(host, strconv.Itoa(e.Port))
		if p := strings.Trim(e.Text["path"], "/"); p != "" {
			addr += "/" + p
		}
		f := Found{ID: id, Name: e.Name, Version: e.Text["version"], Address: addr}
		mu.Lock()
		defer mu.Unlock()
		if byInstance[e.EscapedServiceInstanceName()] != f {
			byInstance[e.EscapedServiceInstanceName()] = f
			tell()
		}
	}
	rmv := func(e dnssd.BrowseEntry) {
		mu.Lock()
		defer mu.Unlock()
		if _, ok := byInstance[e.EscapedServiceInstanceName()]; ok {
			delete(byInstance, e.EscapedServiceInstanceName())
			tell()
		}
	}
	if err := dnssd.LookupType(ctx, ServiceType+".local.", add, rmv); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// pickIP is the first IPv4 address of ips, else the first unique local
// IPv6 one (fc00::/7), else the first link-local one; nil for none. Never
// an IPv6 address on the internet: a server reached there would see its
// worker as away from home, and workers join from the local network only.
func pickIP(ips []net.IP) net.IP {
	var unique, link net.IP
	for _, ip := range ips {
		switch {
		case ip.To4() != nil:
			return ip
		case unique == nil && ip.IsPrivate():
			unique = ip
		case link == nil && ip.IsLinkLocalUnicast():
			link = ip
		}
	}
	if unique != nil {
		return unique
	}
	return link
}
