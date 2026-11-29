// Package turnstile checks Cloudflare Turnstile tokens, one of the checks
// sign-in protection can use (challenge.Provider). It holds no keys:
// challenge.Gate does, and says whether it is on.
package turnstile

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"watchmymedia/server/internal/challenge"
)

const (
	// Name is the check's name in config, Settings and the API.
	Name = "turnstile"
	// VerifyURL is Cloudflare's siteverify endpoint.
	VerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	// Origin serves the widget's script and frame. The web UI's
	// Content-Security-Policy allows it only while Turnstile is on.
	Origin = "https://challenges.cloudflare.com"
	// DummyToken is what Cloudflare's test site keys produce. Real secret
	// keys reject it, which is how a secret is checked without a widget.
	DummyToken = "XXXX.DUMMY.TOKEN.XXXX"

	maxTokenLen = 2048
)

var (
	// ErrRejected means the token was missing, expired, used already or
	// not from a person: the visitor should try the check again.
	ErrRejected = challenge.NewFailure(challenge.ErrRejected, "the check that you are not a bot did not pass; try it again")
	// ErrUnavailable means the token could not be checked: Cloudflare was
	// unreachable, failed, or refused the secret key. Sign-ins are refused
	// until it can be checked again.
	ErrUnavailable = challenge.NewFailure(challenge.ErrUnavailable, "could not reach Cloudflare to check that you are not a bot; try again in a minute")
	// ErrBadSecret means Cloudflare does not know the secret key.
	ErrBadSecret = challenge.NewFailure(challenge.ErrBadSecret, "the secret key was refused by Cloudflare; copy it again from the Turnstile widget's settings")
)

// keyPattern is what Cloudflare's site and secret keys look like
// ("0x4AAAA…", or "1x00…" for the test keys).
var keyPattern = regexp.MustCompile(`^[0-9A-Za-z_-]{10,100}$`)

// ownPattern is the start only Cloudflare's keys have: a digit and an x.
var ownPattern = regexp.MustCompile(`^[0-9]x`)

// ValidKey reports whether s looks like a Turnstile site or secret key.
func ValidKey(s string) bool { return keyPattern.MatchString(s) }

// Verifier checks tokens against Cloudflare.
type Verifier struct {
	URL    string
	Client *http.Client
}

// New returns a verifier for Cloudflare's siteverify.
func New() *Verifier {
	return &Verifier{URL: VerifyURL, Client: &http.Client{Timeout: 8 * time.Second}}
}

func (v *Verifier) Name() string { return Name }

func (v *Verifier) Words() challenge.Words {
	return challenge.Words{Product: "Turnstile", Company: "Cloudflare", KeysFrom: "the widget in Cloudflare's dashboard"}
}

func (v *Verifier) ValidKey(s string) bool { return ValidKey(s) }

func (v *Verifier) Recognizes(key string) bool { return ValidKey(key) && ownPattern.MatchString(key) }

func (v *Verifier) Sources() challenge.Sources {
	return challenge.Sources{Script: []string{Origin}, Frame: []string{Origin}}
}

// Meter is nil: Turnstile has no monthly limit.
func (v *Verifier) Meter() *challenge.Meter { return nil }

// VerifyWith checks a token with the given secret. It returns an error
// wrapping ErrRejected for a bad token and one wrapping ErrUnavailable when
// the token could not be checked.
func (v *Verifier) VerifyWith(ctx context.Context, secret, token, ip string) error {
	token, ok := challenge.Sendable(token, maxTokenLen)
	if !ok {
		return ErrRejected // no need to ask Cloudflare
	}
	res, err := v.siteverify(ctx, secret, token, ip)
	if err != nil {
		return err
	}
	switch {
	case res.Success:
		return nil
	case res.Has("invalid-input-secret", "missing-input-secret"):
		return fmt.Errorf("%w (the secret key was refused: %s)", ErrUnavailable, res.Codes())
	case res.Has("internal-error"):
		return fmt.Errorf("%w (%s)", ErrUnavailable, res.Codes())
	}
	return fmt.Errorf("%w (%s)", ErrRejected, res.Codes())
}

// CheckSecret asks Cloudflare whether it knows a secret key, by verifying
// the dummy token with it: a known secret only rejects the token.
func (v *Verifier) CheckSecret(ctx context.Context, secret string) error {
	res, err := v.siteverify(ctx, secret, DummyToken, "")
	if err != nil {
		return err
	}
	if res.Has("invalid-input-secret", "missing-input-secret") {
		return ErrBadSecret
	}
	if res.Has("internal-error") {
		return fmt.Errorf("%w (%s)", ErrUnavailable, res.Codes())
	}
	return nil
}

// siteverify posts a token to Cloudflare. A retry after a network error or
// a 5xx carries the same idempotency key, so a token Cloudflare already saw
// is not reported as a duplicate.
func (v *Verifier) siteverify(ctx context.Context, secret, token, ip string) (challenge.Reply, error) {
	form := url.Values{"secret": {secret}, "response": {token}, "idempotency_key": {newUUID()}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	res, _, err := challenge.Siteverify(ctx, v.Client, v.URL, form)
	if err != nil {
		return challenge.Reply{}, fmt.Errorf("%w (%w)", ErrUnavailable, err)
	}
	return res, nil
}

// newUUID makes a random (version 4) UUID for the idempotency key.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
