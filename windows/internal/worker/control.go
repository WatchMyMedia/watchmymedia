package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ControlFile is where the worker program writes its control address and
// token, in its working folder, each time it starts. The service's program
// lets the PC's users read it, and its token takes the status, settings and
// a new test only; AdminFile's, for Administrators, takes everything.
const (
	ControlFile = "control.json"
	AdminFile   = "control-admin.json"
)

// Control is control.json: the loopback address the program answers on,
// and the token it wants.
type Control struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

// ReadControl reads a working folder's control.json.
func ReadControl(dir string) (Control, error) { return readControl(dir, ControlFile) }

// ReadAdminControl reads control-admin.json, which on Windows holds the
// token for every change and which only Administrators and the program's
// own account read, or control.json from a program that writes only one.
func ReadAdminControl(dir string) (Control, error) {
	c, err := readControl(dir, AdminFile)
	if errors.Is(err, os.ErrNotExist) {
		return ReadControl(dir)
	}
	return c, err
}

func readControl(dir, name string) (Control, error) {
	var c Control
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", name, err)
	}
	if c.Token == "" {
		return c, fmt.Errorf("%s has no token", name)
	}
	if _, err = controlURL(c.Address); err != nil {
		return c, err
	}
	return c, nil
}

// controlURL is the control address as a URL. Only the loopback interface
// is accepted: the token goes with every request.
func controlURL(address string) (string, error) {
	a := strings.TrimRight(strings.TrimSpace(address), "/")
	if !strings.Contains(a, "://") {
		a = "http://" + a
	}
	u, err := url.Parse(a)
	if err != nil || u.Scheme != "http" || u.Host == "" || u.Path != "" {
		return "", fmt.Errorf("control address %q is not host:port", address)
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil {
		return "", fmt.Errorf("control address %q has no port", address)
	}
	if ip, err := netip.ParseAddr(host); (err != nil || !ip.IsLoopback()) && !strings.EqualFold(host, "localhost") {
		return "", fmt.Errorf("control address %q is not on this PC's loopback interface", address)
	}
	return a, nil
}

// hold is how long the program holds a status request; the client waits
// a little longer before it gives up on one.
const hold = 25 * time.Second

// Client talks to one run of the worker program.
type Client struct {
	base, token string
	http        *http.Client
}

// NewClient is a client for the address and token in c.
func NewClient(c Control) (*Client, error) {
	base, err := controlURL(c.Address)
	if err != nil {
		return nil, err
	}
	// No proxy, no redirects: the address is this PC's own.
	h := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Client{base: base, token: c.Token, http: h}, nil
}

// Close lets go of the client's connections.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// HTTPError is a reply the program refused, with its error, such as
// not_local.
type HTTPError struct {
	Status int
	Code   string
}

func (e *HTTPError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("the worker answered %d: %s", e.Status, e.Code)
	}
	return fmt.Sprintf("the worker answered %d", e.Status)
}

// ErrToken: the program no longer takes this token; it has started again
// with another, so read control.json again.
var ErrToken = errors.New("the worker's control token changed")

// Status returns the program's status once it is no longer after, or at
// once when after is empty; the program holds the request up to 25 seconds
// and then answers with the same status.
func (c *Client) Status(ctx context.Context, after Rev) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, hold+15*time.Second)
	defer cancel()
	path := "/api/control/status"
	if after != "" {
		path += "?after=" + url.QueryEscape(string(after))
	}
	var s Status
	return s, c.do(ctx, http.MethodGet, path, nil, &s)
}

// Settings changes what the server keeps for this PC; nil fields stay.
type Settings struct {
	Paused   *bool   `json:"paused,omitempty"`
	MaxPlays *int    `json:"maxPlays,omitempty"` // 0: as many as it measured
	Name     *string `json:"name,omitempty"`
	// AutoUpdate: Update automatically.
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
}

// Change sends new settings and returns the status with them.
func (c *Client) Change(ctx context.Context, s Settings) (Status, error) {
	var out Status
	return out, c.do(ctx, http.MethodPost, "/api/control/settings", s, &out)
}

// The routes that change what the program does; each answers the status.
const (
	DoAskAgain = "ask-again" // a new request, with a new code
	DoServer   = "server"    // follow another server, leaving the old one
	DoLeave    = "leave"     // the server forgets this PC; it looks for one again
	DoRetest   = "retest"    // test what it converts with again
	// DoJoinNew asks again as a new machine, with a new key and machine id:
	// ask-again with {"newMachine": true}.
	DoJoinNew = "join-new"
	// DoRedeem finishes an approval made on the page this PC opened, with
	// the grant the page handed back (Choice.Grant).
	DoRedeem = "redeem"
)

// What the program answers a redeem it doesn't take: a grant for a request
// this PC isn't waiting on, which it sends nowhere, and one the server
// refused (wrong, spent, replaced or lapsed).
const (
	ErrNotMine      = "not_mine"
	ErrGrantRefused = "grant_refused"
)

// ErrNameTaken is the program's refusal of a name another machine on the
// server has.
const ErrNameTaken = "name_taken"

// ErrUnreachable: the program couldn't reach the server with a change
// that must reach it, a redeem.
const ErrUnreachable = "unreachable"

// redeemAgain is how long a redeem waits to ask again when the server
// didn't answer.
var redeemAgain = 5 * time.Second

// Choice is the server to follow, by the id it announces or its address.
type Choice struct {
	ID      string `json:"id,omitempty"`
	Address string `json:"address,omitempty"`
	// Grant goes with DoRedeem, never with a server.
	Grant *Grant `json:"-"`
}

// Do asks for one of the changes above; choice goes with DoServer.
func (c *Client) Do(ctx context.Context, do string, choice Choice) (Status, error) {
	var body any = struct{}{}
	route := do
	switch do {
	case DoServer:
		body = choice
	case DoJoinNew:
		route, body = DoAskAgain, struct {
			NewMachine bool `json:"newMachine"`
		}{true}
	case DoRedeem:
		if choice.Grant == nil || !choice.Grant.Valid() {
			return Status{}, errors.New("not an approval this PC can finish")
		}
		body = *choice.Grant
	}
	var out Status
	return out, c.do(ctx, http.MethodPost, "/api/control/"+route, body, &out)
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	// Only status requests are held; any other answers at once.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusUnauthorized {
		return ErrToken
	}
	if res.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		return &HTTPError{Status: res.StatusCode, Code: e.Error}
	}
	if out == nil || len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}
