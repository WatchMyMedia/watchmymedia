package challenge

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/httpx"
)

// Reply is what Cloudflare's and Google's siteverify answer alike.
type Reply struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
	// quota is whether the reply says "quota" anywhere (mentionsQuota).
	quota bool
}

// siteNamed are the reply's fields whose values the site chose itself (its
// host name, Android package and action): a name such as
// quota.example.com there says nothing about the provider's quota.
var siteNamed = []string{"hostname", "apk_package_name", "action"}

// mentionsQuota reports whether any key or string in v, at any depth, says
// "quota", leaving out the values of siteNamed at the top. Google puts
// "Over free quota" in error-codes; a reply that says it anywhere else must
// not pass every token either.
func mentionsQuota(v any, top bool) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			siteChose := top && slices.Contains(siteNamed, k)
			if mentionsQuota(k, false) || !siteChose && mentionsQuota(e, false) {
				return true
			}
		}
	case string:
		return strings.Contains(strings.ToLower(x), "quota")
	case []any:
		return slices.ContainsFunc(x, func(e any) bool { return mentionsQuota(e, false) })
	}
	return false
}

// Has reports whether the reply carries any of codes.
func (r Reply) Has(codes ...string) bool {
	for _, c := range codes {
		if slices.Contains(r.ErrorCodes, c) {
			return true
		}
	}
	return false
}

// Codes lists the reply's error codes, for the log.
func (r Reply) Codes() string {
	if len(r.ErrorCodes) == 0 {
		return "no error code"
	}
	return strings.Join(r.ErrorCodes, ", ")
}

// errNoResult is a siteverify reply that wasn't one.
var errNoResult = errors.New("siteverify replied with no result")

// Siteverify posts a token's form to a siteverify endpoint, as Cloudflare
// and Google both take it, and decodes the reply. A network error or a 5xx
// is tried once more with the same form. tries is how many requests were
// sent; an error means no answer came, and the provider reports it as
// ErrUnavailable in its own words.
func Siteverify(ctx context.Context, client *http.Client, endpoint string, form url.Values) (res Reply, tries int, err error) {
	body := form.Encode()
	var last error
	for range 2 {
		tries++
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
		if err != nil {
			return Reply{}, tries, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r, err := noRedirects(client).Do(req)
		if err != nil {
			last = err
			if ctx.Err() != nil {
				break
			}
			continue
		}
		b, err := httpx.ReadLimited(r.Body, 64<<10)
		_ = r.Body.Close()
		if err != nil {
			last = fmt.Errorf("siteverify: status %d: %w", r.StatusCode, err)
			continue
		}
		if r.StatusCode >= 500 {
			last = fmt.Errorf("siteverify: status %d", r.StatusCode)
			continue
		}
		// Only a 200 with a result is an answer about the token. Anything
		// else (a 4xx, a proxy's page, an empty object) says nothing about
		// the visitor, so it must not count against them as a rejection.
		if r.StatusCode != http.StatusOK {
			return Reply{}, tries, fmt.Errorf("%w (status %d)", errNoResult, r.StatusCode)
		}
		var all map[string]any
		if json.Unmarshal(b, &res) != nil || json.Unmarshal(b, &all) != nil || !answers(all) {
			return Reply{}, tries, fmt.Errorf("%w (status %d)", errNoResult, r.StatusCode)
		}
		res.quota = mentionsQuota(all, true)
		return res, tries, nil
	}
	return Reply{}, tries, last
}

// answers reports whether a decoded reply is siteverify's answer: it says
// whether the token passed, or why it didn't.
func answers(reply map[string]any) bool {
	if _, ok := reply["success"].(bool); ok {
		return true
	}
	codes, _ := reply["error-codes"].([]any)
	return len(codes) > 0
}

// noRedirects is client, refusing redirects: the form carries the secret
// key, and siteverify answers where it was asked, so a redirect is no
// answer.
func noRedirects(client *http.Client) *http.Client {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// Errors are a provider's failures, in its own words: each is, or wraps, one
// of the kinds (ErrRejected, ErrUnavailable, ErrOverQuota, ErrBadSecret).
type Errors struct {
	Rejected, Unavailable, BadSecret error
	// OverQuota is for a provider with a free monthly limit; nil for one
	// without.
	OverQuota error
}

// Verifier is the siteverify client Cloudflare's and Google's checks share:
// what they send, how a reply decides a token, and how a secret is checked.
// A provider sets it up with what differs (VerifyURL, its words, the codes
// that mean it failed, its monthly count) and embeds it.
type Verifier struct {
	URL    string
	Client *http.Client
	Errors Errors
	// MinToken and MaxToken are the shortest and longest tokens worth
	// sending (Sendable).
	MinToken, MaxToken int
	// Broken are error codes that mean the provider failed rather than the
	// visitor: the token could not be checked.
	Broken []string
	// Idempotent sends Cloudflare's idempotency_key, the same on the retry,
	// so a token the first try used up is not reported as a duplicate.
	// Without it, a duplicate after a retry may be the first try's doing and
	// is not counted against the visitor.
	Idempotent bool
	// Probe is the made-up token CheckSecret verifies: a secret the
	// provider knows only rejects it (or, a test secret, passes it).
	Probe string
	// Checks counts the tokens the provider answered for, and whether its
	// last answer said the month's free checks are used up, for a provider
	// with a free monthly limit; nil counts nothing.
	Checks *Meter
}

// NewVerifier returns a verifier for endpoint, with siteverify's usual
// timeout.
func NewVerifier(endpoint string) Verifier {
	return Verifier{URL: endpoint, Client: &http.Client{Timeout: 8 * time.Second}}
}

// Meter is the provider's monthly count, or nil.
func (v *Verifier) Meter() *Meter { return v.Checks }

// VerifyWith checks a token from the client at ip (which may be empty)
// with secret. A failure is one of ErrRejected, ErrUnavailable or
// ErrOverQuota, in the provider's words.
func (v *Verifier) VerifyWith(ctx context.Context, secret, token, ip string) error {
	token, ok := Sendable(token, v.MinToken, v.MaxToken)
	if !ok {
		return fmt.Errorf("%w (%w)", v.Errors.Rejected, ErrNotSent)
	}
	res, tries, err := v.siteverify(ctx, secret, token, ip)
	if err != nil {
		return err
	}
	switch {
	case v.Errors.OverQuota != nil && overQuota(res):
		v.Checks.SetOverQuota(true)
		return fmt.Errorf("%w (%s)", v.Errors.OverQuota, res.Codes())
	case res.Success:
		v.Checks.SetOverQuota(false)
		return nil
	case res.Has("invalid-input-secret", "missing-input-secret"):
		return fmt.Errorf("%w (the secret key was refused: %s)", v.Errors.Unavailable, res.Codes())
	case res.Has(v.Broken...):
		return fmt.Errorf("%w (%s)", v.Errors.Unavailable, res.Codes())
	case !v.Idempotent && tries > 1 && res.Has("timeout-or-duplicate"):
		// The first try may have reached the provider and used the token up
		// before its answer was lost: not the visitor's fault.
		return fmt.Errorf("%w (%s after a retry)", v.Errors.Unavailable, res.Codes())
	}
	return fmt.Errorf("%w (%s)", v.Errors.Rejected, res.Codes())
}

// CheckSecret asks the provider whether it knows a secret key, by verifying
// the made-up Probe token with it, without a widget: nil, the provider's
// ErrBadSecret, or ErrUnavailable when it can't tell.
func (v *Verifier) CheckSecret(ctx context.Context, secret string) error {
	res, _, err := v.siteverify(ctx, secret, v.Probe, "")
	if err != nil {
		return err
	}
	if res.Has("invalid-input-secret", "missing-input-secret") {
		return v.Errors.BadSecret
	}
	if res.Has(v.Broken...) {
		return fmt.Errorf("%w (%s)", v.Errors.Unavailable, res.Codes())
	}
	return nil
}

// overQuota reports whether the reply says the free checks are used up.
// Google says so in error-codes ("Over free quota"), beside a success; any
// other place in the reply counts too (mentionsQuota).
func overQuota(r Reply) bool { return r.quota }

// siteverify posts a token to the provider and counts the answer.
func (v *Verifier) siteverify(ctx context.Context, secret, token, ip string) (Reply, int, error) {
	form := url.Values{"secret": {secret}, "response": {token}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	if v.Idempotent {
		form.Set("idempotency_key", newUUID())
	}
	res, tries, err := Siteverify(ctx, v.Client, v.URL, form)
	if err != nil {
		return Reply{}, tries, fmt.Errorf("%w (%w)", v.Errors.Unavailable, err)
	}
	v.Checks.Add(ctx)
	return res, tries, nil
}

// newUUID makes a random (version 4) UUID for the idempotency key.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
