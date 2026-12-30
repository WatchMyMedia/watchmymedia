package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/httpx"
	"watchmymedia/server/internal/integrations/apiclient"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/settings"
)

// outsideAddressUpdate reads the outside address an admin typed: the origin
// it means, and whether that differs from the one kept. One that names no
// server is refused before anything else in the request is saved.
func outsideAddressUpdate(ctx context.Context, deps Deps, typed *string) (address string, changed bool, err error) {
	if typed == nil {
		return "", false, nil
	}
	if deps.Settings == nil {
		return "", false, huma.Error503ServiceUnavailable("settings are not available")
	}
	address, err = settings.ParseAddress(*typed)
	if err != nil {
		return "", false, huma.Error422UnprocessableEntity(err.Error())
	}
	return address, address != deps.Settings.OutsideAddress(ctx), nil
}

// saveOutsideAddress keeps the address for people away from home, or
// forgets it when it is empty. The log says who changed where the links
// people are sent go.
func saveOutsideAddress(ctx context.Context, deps Deps, address string) error {
	if err := deps.Settings.Set(ctx, settings.KeyOutsideAddress, address); err != nil {
		return err
	}
	u, _ := auth.UserFrom(ctx)
	msg := "address for people away from home saved"
	if address == "" {
		msg = "address for people away from home removed"
	}
	logBy(ctx, deps.Log, slog.LevelInfo, msg, u, "address", address, "operation", "updateSettings")
	return nil
}

// CheckOutsideAddressInput is an address an admin typed, to see whether it
// reaches this server before it is saved.
type CheckOutsideAddressInput struct {
	Body struct {
		Address string `json:"address" maxLength:"2048" doc:"The address as typed, read as updateSettings' outsideAddress reads it."`
	}
}

// OutsideAddressCheck is what was found at the address. Nothing of what
// answered there is in it but whether it was this server.
type OutsideAddressCheck struct {
	OK      bool   `json:"ok" doc:"This server answered at the address."`
	Address string `json:"address" doc:"The address as the server reads it, an origin such as https://tv.example.net, which updateSettings saves as outsideAddress; empty when it doesn't read as one."`
	Reason  string `json:"reason,omitempty" required:"false" enum:"invalid,unreachable,not_this_server" doc:"Why it isn't ok: invalid, the address doesn't read as a server's; unreachable, nothing answered there within a few seconds, or what answered couldn't be trusted to be anything; not_this_server, something else answered. Absent when ok."`
	Message string `json:"message" doc:"What happened and what to do, in a sentence or two for the admin."`
}

type OutsideAddressCheckOutput struct{ Body OutsideAddressCheck }

// Asking the address: a few seconds, a reply of a page's size, and no
// redirect to another host.
const (
	outsideCheckTimeout = 5 * time.Second
	outsideCheckLimit   = 64 << 10
)

// errElsewhere is a redirect to another host, or from https to http, which
// the check doesn't follow.
var errElsewhere = errors.New("the address redirects elsewhere")

// outsideCheckClient asks an address for no longer than timeout, and follows
// a redirect only on its own host, as the integrations' checks do.
func outsideCheckClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if apiclient.SameHost(req, via) != nil {
			return errElsewhere
		}
		return nil
	}}
}

func registerOutsideAddressCheck(h huma.API, deps Deps) {
	client := outsideCheckClient(outsideCheckTimeout)
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "checkOutsideAddress",
		Method:      http.MethodPost,
		Path:        Prefix + "/settings/outside-address/check",
		Summary:     "Check that an address reaches this server (admin)",
		Description: "Reads the address as updateSettings' outsideAddress does, asks it for the server's identity (getServer) and compares it with this server's. Saves nothing: save the address with updateSettings once ok is true. It asks from the server itself, so a router that doesn't let a machine at home reach the home's own outside address makes a working address unreachable here.",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *CheckOutsideAddressInput) (*OutsideAddressCheckOutput, error) {
		if deps.Settings == nil {
			return nil, huma.Error503ServiceUnavailable("settings are not available")
		}
		id, err := deps.Settings.ServerID(ctx)
		if err != nil {
			return nil, err
		}
		return &OutsideAddressCheckOutput{Body: checkOutsideAddress(ctx, client, deps.Version, id, in.Body.Address)}, nil
	})
}

// checkOutsideAddress asks the address typed which server it is, and says
// whether that is the one with this ID. What answered is read only for that:
// at most outsideCheckLimit of it, and nothing of it is said back.
func checkOutsideAddress(ctx context.Context, client *http.Client, version, id, typed string) OutsideAddressCheck {
	address, err := settings.ParseAddress(typed)
	if err != nil || address == "" {
		return OutsideAddressCheck{Reason: "invalid", Message: "That doesn't look like a server address. Type one like tv.example.net or https://tv.example.net:8443."}
	}
	out := OutsideAddressCheck{Address: address}
	notThis := func(msg string) OutsideAddressCheck {
		out.Reason, out.Message = "not_this_server", msg
		return out
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+Prefix+"/server", nil)
	if err != nil {
		out.Reason, out.Message = "invalid", "That doesn't look like a server address. Type one like tv.example.net or https://tv.example.net:8443."
		out.Address = ""
		return out
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "WatchMyMedia/"+version)
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errElsewhere) {
			return notThis(address + " sends visitors on to another address, so it isn't this server. Type the address it sends them to, or change where it points.")
		}
		out.Reason, out.Message = "unreachable", unreachableWords(address, err)
		return out
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout {
			return notThis("Something answers at " + address + ", but it can't reach this server: a proxy or tunnel there may not be passing requests on to it. Check where it sends them.")
		}
		return notThis("Something answers at " + address + ", but it isn't this server. Check that the address, and the port forwarded or the proxy in front, point to this server.")
	}
	body, err := httpx.ReadLimited(resp.Body, outsideCheckLimit)
	var there struct {
		ID       string `json:"id"`
		APILevel int    `json:"apiLevel"`
	}
	if err != nil || json.Unmarshal(body, &there) != nil || there.ID == "" {
		return notThis("Something answers at " + address + ", but it isn't this server. Check that the address, and the port forwarded or the proxy in front, point to this server.")
	}
	if there.ID != id {
		return notThis("Another WatchMyMedia server answers at " + address + ", not this one. Check that the address, and the port forwarded or the proxy in front, point to this server.")
	}
	out.OK = true
	out.Message = "This server answers at " + address + "."
	if atHome(address) {
		out.Message += " It's an address on the home network, so it works only at home: away from home, people need one that reaches the home from the internet."
	}
	return out
}

// unreachableWords says why nothing could be asked at the address.
func unreachableWords(address string, err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var hostname x509.HostnameError
	var authority x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var timeout interface{ Timeout() bool }
	routers := " Some routers don't let a machine at home reach the home's own address on the internet: if yours doesn't, try the address on a phone that isn't on the home Wi-Fi."
	switch {
	case errors.As(err, &cert), errors.As(err, &hostname), errors.As(err, &authority), errors.As(err, &invalid):
		return address + " answered, but its certificate isn't valid for that name, so browsers and apps would refuse it. Check the certificate of the proxy or service in front of this server."
	case errors.As(err, &dns) && dns.IsNotFound:
		return "No name " + strings.TrimPrefix(strings.TrimPrefix(address, "https://"), "http://") + " was found. Check how it's spelled, and that its name is set up with your DNS provider."
	case errors.As(err, &timeout) && timeout.Timeout():
		return "Nothing answered at " + address + " within a few seconds. Check the address, and that your router or proxy sends it on to this server." + routers
	}
	return "Nothing answered at " + address + ". Check the address, and that your router or proxy sends it on to this server." + routers
}

// atHome says whether an address reaches only the home network: an IP
// address at home, a .local name or a name without dots. A tailnet's
// address or name is not at home: it reaches the server from anywhere the
// tailnet does.
func atHome(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		return netguard.Classify(ip) == netguard.NetLocal
	}
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".local")
}
