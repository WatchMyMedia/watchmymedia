// Package turnstile checks Cloudflare Turnstile tokens, one of the checks
// sign-in protection can use (challenge.Provider). It holds no keys:
// challenge.Gate does, and says whether it is on.
package turnstile

import (
	"regexp"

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

	// The shortest token Cloudflare gives is its test keys' DummyToken;
	// real ones run to hundreds of characters.
	minTokenLen = len(DummyToken)
	maxTokenLen = 2048
)

var (
	// ErrRejected means the token was missing, expired, used already or
	// not from a person: the visitor should try the check again.
	ErrRejected = challenge.ErrRejected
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

// Verifier checks tokens against Cloudflare. A retry after a network error
// or a 5xx carries the same idempotency key, so a token Cloudflare already
// saw is not reported as a duplicate. Turnstile has no monthly limit, so it
// counts nothing.
type Verifier struct {
	challenge.Verifier
}

// New returns a verifier for Cloudflare's siteverify.
func New() *Verifier {
	v := &Verifier{challenge.NewVerifier(VerifyURL)}
	v.Errors = challenge.Errors{Rejected: ErrRejected, Unavailable: ErrUnavailable, BadSecret: ErrBadSecret}
	v.MinToken, v.MaxToken, v.Probe, v.Idempotent = minTokenLen, maxTokenLen, DummyToken, true
	v.Broken = []string{"internal-error"}
	return v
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
