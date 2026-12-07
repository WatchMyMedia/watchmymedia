// Package mdblist is a client for MDBList's API (https://api.mdblist.com)
// with the admin's own key, one for the server. Lists and review scores
// share it: one key, one pace, and one reading of the requests MDBList
// still allows today, which both spend.
package mdblist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"watchmymedia/server/internal/httpx"
	"watchmymedia/server/internal/integrations/apiclient"
)

// DefaultURL is MDBList's API, the only host the client asks.
const DefaultURL = "https://api.mdblist.com"

// Client asks MDBList with the admin's key. The key goes in the apikey
// parameter, so errors are redacted, and redirects to another host are
// refused. Free accounts get 1,000 requests a day, counted per account
// across its keys and apps.
type Client struct {
	mu  sync.RWMutex
	key string
	// refused is the key MDBList last turned down, as /user confirmed;
	// "" when it hasn't.
	refused string
	quota   Quota
	// perDay is the account's requests a day, as MDBList last said.
	perDay  int64
	base    string
	http    *http.Client
	limiter *rate.Limiter
	now     func() time.Time
}

// Options tune a client; the zero value is what the server runs with.
type Options struct {
	// BaseURL is the API's address; empty means DefaultURL.
	BaseURL string
	// HTTP sends the requests; nil means a 20 s timeout and no redirects
	// to another host.
	HTTP *http.Client
	// Limiter paces requests; nil means 2 a second in bursts of 4.
	Limiter *rate.Limiter
	// Now is the clock the quota is read by; nil is the wall clock.
	Now func() time.Time
}

// New returns a client with key ("" until an admin enters one).
func New(key string, opts Options) *Client {
	if opts.BaseURL == "" {
		opts.BaseURL = DefaultURL
	}
	if opts.HTTP == nil {
		opts.HTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: apiclient.SameHost}
	}
	if opts.Limiter == nil {
		opts.Limiter = rate.NewLimiter(2, 4)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Client{key: strings.TrimSpace(key), base: strings.TrimRight(opts.BaseURL, "/"), http: opts.HTTP, limiter: opts.Limiter, now: opts.Now}
}

// Configured reports whether a key is set.
func (c *Client) Configured() bool { return c != nil && c.Key() != "" }

// Key is the key in use.
func (c *Client) Key() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.key
}

// SetKey replaces the key. The new key was checked with MDBList before
// it was kept, so a refusal is forgotten, and so is the quota, which may
// be another account's.
func (c *Client) SetKey(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if key = strings.TrimSpace(key); key != c.key {
		c.quota, c.perDay = Quota{}, 0
	}
	c.key = key
	c.refused = ""
}

// Refused reports whether MDBList turned down the key in use the last
// time it was used. It is false again once MDBList answers with that key
// or another key is set. It is kept in memory only: after a restart it
// waits for the next request.
func (c *Client) Refused() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.key != "" && c.refused == c.key
}

// noteKey keeps MDBList's verdict on key while it is the key in use.
func (c *Client) noteKey(key string, refused bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case key != c.key:
	case refused:
		c.refused = key
	default:
		c.refused = ""
	}
}

// What MDBList answers other than what was asked for. Callers word them
// for the page that shows them.
var (
	// ErrNoKey is a request with no key stored.
	ErrNoKey = errors.New("mdblist: no key")
	// ErrKey is the key turned down: MDBList's /user refuses it too.
	ErrKey = errors.New("mdblist: the key was refused")
	// ErrDenied is a request turned down while /user accepts the key, as
	// for a private list.
	ErrDenied = errors.New("mdblist: refused with a key it accepts")
	// ErrNotFound is MDBList having no such thing.
	ErrNotFound = errors.New("mdblist: not found")
	// ErrBadReply is a reply MDBList sent that couldn't be read.
	ErrBadReply = errors.New("mdblist: a reply that couldn't be read")
)

// LimitError is MDBList turning requests away: for the rest of the day
// (Daily), or for a while.
type LimitError struct {
	RetryAfter time.Duration
	Daily      bool
}

func (e *LimitError) Error() string {
	if e.Daily {
		return "MDBList's daily request limit is used up"
	}
	return "MDBList is turning requests away for a while"
}

// IsLimit reports whether err is MDBList turning requests away.
func IsLimit(err error) bool {
	_, ok := errors.AsType[*LimitError](err)
	return ok
}

// Quota is what MDBList last said about the requests its account has left
// today, counted down for each request sent since.
type Quota struct {
	// Remaining is the requests left until Reset.
	Remaining int64
	// Reset is when the count starts again.
	Reset time.Time
	// At is when MDBList last said.
	At time.Time
}

// Quota is the day's requests left, and false when MDBList hasn't said
// since the count last started again.
func (c *Client) Quota() (Quota, bool) {
	if c == nil {
		return Quota{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	q := c.quota
	return q, !q.At.IsZero() && c.now().Before(q.Reset)
}

// PerDay is the key's account's requests a day, as MDBList last said
// (X-RateLimit-Limit, or /user); 0 until it has.
func (c *Client) PerDay() int64 {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.perDay
}

// nextMidnightUTC is when MDBList's daily count starts again, unless a
// reply says otherwise.
func nextMidnightUTC(now time.Time) time.Time {
	return now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
}

// spend counts a request MDBList answered against the quota.
func (c *Client) spend() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.quota.Remaining > 0 {
		c.quota.Remaining--
	}
}

// noteHeaders reads the quota from a reply's X-RateLimit-Remaining and
// X-RateLimit-Reset. MDBList's documents don't say whether they count the
// day or a shorter window, so the lower count of the day so far wins and
// /user (Usage), which counts the day, sets it outright.
func (c *Client) noteHeaders(h http.Header) {
	left, err := strconv.ParseInt(strings.TrimSpace(h.Get("X-RateLimit-Remaining")), 10, 64)
	if err != nil || left < 0 {
		return
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit, err := strconv.ParseInt(strings.TrimSpace(h.Get("X-RateLimit-Limit")), 10, 64); err == nil && limit > 0 {
		c.perDay = limit
	}
	q := c.quota
	known := !q.At.IsZero() && now.Before(q.Reset)
	if known {
		q.Remaining = min(q.Remaining, left)
	} else {
		q = Quota{Remaining: left, Reset: nextMidnightUTC(now)}
	}
	if reset, ok := parseReset(h.Get("X-RateLimit-Reset"), now); ok && (!known || reset.After(q.Reset)) {
		q.Reset = reset
	}
	q.At = now
	c.quota = q
}

// noteUsed sets the quota from /user's limit and count.
func (c *Client) noteUsed(key string, limit, used int64) {
	if limit <= 0 {
		return
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if key != c.key {
		return
	}
	c.quota = Quota{Remaining: max(0, limit-used), Reset: nextMidnightUTC(now), At: now}
	c.perDay = limit
}

// noteExhausted records no requests left until until.
func (c *Client) noteExhausted(until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quota = Quota{Remaining: 0, Reset: until, At: c.now()}
}

// parseReset reads X-RateLimit-Reset: a Unix time, or seconds from now.
func parseReset(v string, now time.Time) (time.Time, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	switch {
	case err != nil || n <= 0:
		return time.Time{}, false
	case n > 1_000_000_000:
		return time.Unix(n, 0), true
	}
	return now.Add(time.Duration(n) * time.Second), true
}

// user is /user's reply.
type user struct {
	UserID        json.RawMessage `json:"user_id"`
	APIRequests   int64           `json:"api_requests"`
	APIRequestsDo int64           `json:"api_requests_count"`
}

// Verify checks key with MDBList's cheapest call, /user, without keeping
// it.
func (c *Client) Verify(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	var out user
	if err := c.send(ctx, key, http.MethodGet, "/user", nil, nil, &out); err != nil {
		return err
	}
	c.noteUsed(key, out.APIRequests, out.APIRequestsDo)
	return nil
}

// Usage asks /user how many requests the key's account has left today,
// and keeps the answer as the quota.
func (c *Client) Usage(ctx context.Context) (Quota, error) {
	key := c.Key()
	if err := c.Verify(ctx, key); err != nil {
		if errors.Is(err, ErrKey) {
			c.noteKey(key, true)
		}
		return Quota{}, err
	}
	c.noteKey(key, false)
	q, _ := c.Quota()
	return q, nil
}

// Get asks path with the key in use and decodes the reply into out.
func (c *Client) Get(ctx context.Context, path string, q url.Values, out any) error {
	return c.call(ctx, http.MethodGet, path, q, nil, out)
}

// Post sends body as JSON to path with the key in use and decodes the
// reply into out.
func (c *Client) Post(ctx context.Context, path string, q url.Values, body, out any) error {
	return c.call(ctx, http.MethodPost, path, q, body, out)
}

// call is send with the key in use. MDBList turns down a key it doesn't
// know with 401 on a list and 403 on /user, both "Invalid API key" (seen
// 2026-12-06), and its documents don't say how it turns down a list it
// won't share. So a 401 or 403 counts against the key only once /user
// refuses the key too; when /user accepts it, the request was the one
// refused (ErrDenied).
func (c *Client) call(ctx context.Context, method, path string, q url.Values, body, out any) error {
	key := c.Key()
	err := c.send(ctx, key, method, path, q, body, out)
	if err == nil {
		c.noteKey(key, false)
		return nil
	}
	if !errors.Is(err, ErrKey) {
		return err
	}
	c.mu.RLock()
	known := c.refused == key
	c.mu.RUnlock()
	if known {
		return err
	}
	switch verr := c.Verify(ctx, key); {
	case verr == nil:
		c.noteKey(key, false)
		return ErrDenied
	case errors.Is(verr, ErrKey):
		c.noteKey(key, true)
	}
	return err
}

// send makes one request with key.
func (c *Client) send(ctx context.Context, key, method, path string, q url.Values, body, out any) error {
	if key == "" {
		return ErrNoKey
	}
	v := maps.Clone(q)
	if v == nil {
		v = url.Values{}
	}
	v.Set("apikey", key)
	var payload io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("mdblist: encode %s: %w", path, err)
		}
		payload = bytes.NewReader(b)
	}
	if err := c.limiter.Wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path+"?"+v.Encode(), payload)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		// The URL carries the key: keep it out of the error. A request
		// MDBList never answered isn't counted against the quota.
		return fmt.Errorf("mdblist: %w", httpx.Redact(err))
	}
	defer func() { _ = res.Body.Close() }()
	c.spend()
	c.noteHeaders(res.Header)
	data, err := httpx.ReadLimited(res.Body, 8<<20)
	if err != nil {
		return fmt.Errorf("mdblist: read %s: %w", path, err)
	}
	var e struct {
		Response *bool  `json:"response"`
		Error    string `json:"error"`
		Detail   string `json:"detail"`
	}
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		_ = json.Unmarshal(data, &e)
	}
	switch res.StatusCode {
	case http.StatusOK:
		// MDBList has also answered a used-up limit with a 200 and
		// {"response": false, "error": "API Limit Reached!"}.
		if e.Response != nil && !*e.Response {
			if strings.Contains(strings.ToLower(e.Error), "limit") {
				return c.limited(res.Header, e.Error)
			}
			return fmt.Errorf("mdblist: %s: %s", path, strings.TrimSpace(e.Error))
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("%w: decode %s: %w", ErrBadReply, path, err)
		}
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrKey
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusTooManyRequests:
		return c.limited(res.Header, e.Error)
	}
	return fmt.Errorf("mdblist: %s returned %d: %s", path, res.StatusCode, strings.TrimSpace(e.Error+" "+e.Detail))
}

// limited is a reply turning requests away. "Daily API limit exceeded!"
// and "API Limit Reached!" are the day's limit, which lasts its
// Retry-After, or until the count starts again; anything else lasts its
// Retry-After, or a minute.
func (c *Client) limited(h http.Header, msg string) *LimitError {
	now := c.now()
	wait, _ := httpx.RetryAfter(h.Get("Retry-After"), now, 24*time.Hour)
	m := strings.ToLower(msg)
	if !strings.Contains(m, "daily") && (!strings.Contains(m, "limit reached") || strings.Contains(m, "rate")) {
		if wait <= 0 {
			wait = time.Minute
		}
		return &LimitError{RetryAfter: wait}
	}
	if wait <= 0 {
		reset := nextMidnightUTC(now)
		if q, ok := c.Quota(); ok {
			reset = q.Reset
		}
		wait = reset.Sub(now)
	}
	c.noteExhausted(now.Add(wait))
	return &LimitError{RetryAfter: wait, Daily: true}
}
