package webpush

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"watchmymedia/server/internal/httpx"
	"watchmymedia/server/internal/netguard"
)

// Subject is the contact VAPID's token names for whoever runs the sender
// (RFC 8292 section 2.1). A self-hosted server has no contact of its own
// to give, and its own address would tell the push service where it is,
// so every server names the software's site.
const Subject = "https://watchmy.media"

// maxRetryAfter is the longest wait a push service's Retry-After is taken
// at.
const maxRetryAfter = 6 * time.Hour

// tokenLife is how long a request's VAPID token holds: RFC 8292 allows up
// to 24 hours.
const tokenLife = 12 * time.Hour

// Urgency is RFC 8030's Urgency header: when the push service wakes a
// device for the message.
type Urgency string

const (
	// UrgencyVeryLow delivers on power and Wi-Fi.
	UrgencyVeryLow Urgency = "very-low"
	// UrgencyLow delivers on power or Wi-Fi.
	UrgencyLow Urgency = "low"
	// UrgencyNormal delivers at once, unless the battery is low.
	UrgencyNormal Urgency = "normal"
	// UrgencyHigh delivers at once.
	UrgencyHigh Urgency = "high"
)

// Message is one push.
type Message struct {
	// Body is the plaintext, which Send encrypts; at most MaxPlaintext
	// bytes.
	Body []byte
	// TTL is how long the push service keeps the message for a browser
	// that is offline, at most 28 days; 0 delivers it only to one online
	// now.
	TTL     time.Duration
	Urgency Urgency
}

// Outcome is what the push service said of a push.
type Outcome int

const (
	// Delivered: the push service took the message (201).
	Delivered Outcome = iota
	// Gone: the subscription has expired or been withdrawn (404, 410);
	// remove it, and don't send to it again.
	Gone
	// Busy: the push service asked for less (429) or failed (5xx), or
	// couldn't be reached; wait RetryAfter, or a while, before sending
	// through it again.
	Busy
	// Refused: the push service refused this message (another 4xx: a
	// token it doesn't accept, a body too large).
	Refused
)

// Result is a push's outcome, with the push service's status and, for
// Busy, how long it asked the sender to wait (0 when it didn't say).
type Result struct {
	Outcome    Outcome
	Status     int
	RetryAfter time.Duration
}

// Client sends pushes with the server's keys.
type Client struct {
	keys *Keys
	http *http.Client
	now  func() time.Time
}

// NewClient sends with keys through the guarded HTTP client
// (NewHTTPClient).
func NewClient(keys *Keys, hc *http.Client) *Client {
	return &Client{keys: keys, http: hc, now: time.Now}
}

// NewHTTPClient is the HTTP client pushes go through: every connection is
// checked by allow, on the address the push service's name resolved to,
// and refused unless it passes (netguard.Public, as the server ships). No
// proxy is used, since the check must see where the request goes;
// redirects aren't followed; each push has 30 seconds. tlsConfig is for
// tests, which trust their own push service; nil uses the system's roots.
func NewHTTPClient(allow func(netip.Addr) bool, tlsConfig *tls.Config) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return netguard.ErrNotPublic
		}
		if a, err := netip.ParseAddr(host); err != nil || !allow(a) {
			return netguard.ErrNotPublic
		}
		return nil
	}}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			TLSClientConfig:       tlsConfig,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			MaxIdleConnsPerHost:   2,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Send encrypts m to the subscription's browser and posts it to its push
// service. An error is a push that wasn't sent: the address refused by
// the guard, the push service unreachable, the message too long; the
// first two come with a Busy result, the last with Refused.
func (c *Client) Send(ctx context.Context, sub Subscription, m Message) (Result, error) {
	endpoint, err := CheckEndpoint(sub.Endpoint)
	if err != nil {
		return Result{Outcome: Refused}, err
	}
	body, err := Encrypt(m.Body, sub.P256DH, sub.Auth)
	if err != nil {
		return Result{Outcome: Refused}, err
	}
	auth, err := c.authorization(endpoint)
	if err != nil {
		return Result{Outcome: Refused}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), strings.NewReader(string(body)))
	if err != nil {
		return Result{Outcome: Refused}, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.FormatInt(int64(min(m.TTL, 28*24*time.Hour)/time.Second), 10))
	if m.Urgency != "" {
		req.Header.Set("Urgency", string(m.Urgency))
	}
	res, err := c.http.Do(req)
	if err != nil {
		// The error names the endpoint, which is a capability: say only
		// which host failed.
		return Result{Outcome: Busy}, fmt.Errorf("push to %s: %w", endpoint.Host, unwrapURL(err))
	}
	// A push service answers with a short body, or none; read a little so
	// the connection can be used again.
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	_ = res.Body.Close()
	r := Result{Status: res.StatusCode}
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		r.Outcome = Delivered
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		r.Outcome = Gone
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		r.Outcome = Busy
		r.RetryAfter, _ = httpx.RetryAfter(res.Header.Get("Retry-After"), c.now(), maxRetryAfter)
	default:
		r.Outcome = Refused
	}
	return r, nil
}

// unwrapURL leaves the *url.Error's address out of err.
func unwrapURL(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return ue.Err
	}
	return err
}

// MaxEndpoint is the longest push service address the server keeps. The
// ones browsers give are a few hundred characters.
const MaxEndpoint = 2048

// CheckEndpoint reads a subscription's address: https, a host, no
// credentials or fragment, at most MaxEndpoint characters. Where the host
// leads is checked apart (by the address guard), since that needs DNS.
func CheckEndpoint(endpoint string) (*url.URL, error) {
	if len(endpoint) > MaxEndpoint {
		return nil, errors.New("the push service's address is too long")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("the push service's address must be an https address")
	}
	return u, nil
}

// authorization is the request's VAPID header (RFC 8292): a token for the
// push service's origin, signed with the server's key, and the public key.
func (c *Client) authorization(endpoint *url.URL) (string, error) {
	header := encode([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}{Aud: endpoint.Scheme + "://" + endpoint.Host, Exp: c.now().Add(tokenLife).Unix(), Sub: Subject})
	if err != nil {
		return "", err
	}
	signed := header + "." + encode(claims)
	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, c.keys.priv, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signed + "." + encode(sig) + ", k=" + c.keys.public, nil
}
