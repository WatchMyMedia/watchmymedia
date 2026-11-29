// Package challenge is sign-in protection: the check that the person
// signing in with a password, or finishing first-run setup, is not a bot.
// Each company's check is a Provider in a package of its own (turnstile,
// recaptcha). At most one is on at a time, and Gate is the one place that
// knows which, with its keys.
package challenge

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// The kinds of failure. Every provider's errors are one of these, for
// errors.Is, with the provider's own words (Failure).
var (
	// ErrRejected means the token was missing, expired, used already or not
	// from a person: the visitor should try the check again.
	ErrRejected = errors.New("the check that you are not a bot did not pass; try it again")
	// ErrUnavailable means the token could not be checked: the provider was
	// unreachable, failed, or refused the secret key. Sign-ins are refused
	// until it can be checked again, so the check fails closed.
	ErrUnavailable = errors.New("could not check that you are not a bot; try again in a minute")
	// ErrOverQuota is ErrUnavailable from a provider whose free checks for
	// the month are used up. Its reply may still say the token passed, which
	// would let every sign-in through just when someone is using the checks
	// up, so it is refused like an outage.
	ErrOverQuota = fmt.Errorf("the free checks for this month are used up: %w", ErrUnavailable)
	// ErrBadSecret means the provider does not know the secret key.
	ErrBadSecret = errors.New("the secret key was refused")
	// ErrNotSent marks an ErrRejected for a token refused without asking
	// the provider (Sendable): it cost none of a provider's free checks.
	ErrNotSent = errors.New("not shaped like a token, so not sent")
)

// Failure is one kind of failure in a provider's words, which visitors and
// admins are shown. Wrap it with detail for the log.
type Failure struct {
	Kind error
	Text string
}

// NewFailure makes a provider's error of a kind.
func NewFailure(kind error, text string) *Failure { return &Failure{Kind: kind, Text: text} }

func (f *Failure) Error() string { return f.Text }
func (f *Failure) Unwrap() error { return f.Kind }

// Public is what visitors and admins are told about err: the provider's
// words without the detail wrapped around them.
func Public(err error) string {
	if f, ok := errors.AsType[*Failure](err); ok {
		return f.Text
	}
	for _, kind := range []error{ErrOverQuota, ErrRejected, ErrUnavailable, ErrBadSecret} {
		if errors.Is(err, kind) {
			return kind.Error()
		}
	}
	return err.Error()
}

// Provider is one company's check: its siteverify client, its key shapes
// and what the sign-in page's Content-Security-Policy must allow for its
// widget.
type Provider interface {
	// Name is how config, Settings and the API name it: "turnstile" or
	// "recaptcha". Its keys are auth.<name>.site_key and .secret_key.
	Name() string
	// Words name it in messages.
	Words() Words
	// ValidKey reports whether s could be one of its site or secret keys.
	ValidKey(s string) bool
	// Recognizes reports whether key has the shape only this provider's
	// keys have, so keys pasted for the wrong check can be named as such.
	Recognizes(key string) bool
	// VerifyWith checks a token from the client at ip (which may be empty)
	// with secret. A failure is one of ErrRejected, ErrUnavailable or
	// ErrOverQuota, in the provider's words.
	VerifyWith(ctx context.Context, secret, token, ip string) error
	// CheckSecret asks the provider whether it knows secret, without a
	// widget: nil, ErrBadSecret, or ErrUnavailable when it can't tell.
	CheckSecret(ctx context.Context, secret string) error
	// Sources are what the web app's Content-Security-Policy adds while it
	// is on.
	Sources() Sources
	// Meter counts its checks, for a provider with a free monthly limit;
	// nil for one without.
	Meter() *Meter
}

// Words name a provider in messages.
type Words struct {
	// Product is what admins call it: "Turnstile", "reCAPTCHA".
	Product string
	// Company runs it: "Cloudflare", "Google".
	Company string
	// KeysFrom is where its two keys are copied from.
	KeysFrom string
}

// Title is the check's full name, such as "Cloudflare Turnstile".
func (w Words) Title() string { return w.Company + " " + w.Product }

// Sources are origins (scheme, host and path) for the Content-Security-
// Policy's script-src, frame-src and connect-src.
type Sources struct {
	Script, Frame, Connect []string
}

// tokenChars are the characters Cloudflare's and Google's tokens are made
// of: base64url, and Turnstile's dots.
var tokenChars = regexp.MustCompile(`^[A-Za-z0-9_.-]*$`)

// Sendable trims a token and says whether it is worth asking the provider
// about: one shorter than minLen or longer than maxLen, or with a
// character no token has, is refused without a call. Each call costs a
// check, and for Google one of the month's free ones, so junk sent as a
// token must not reach it.
func Sendable(token string, minLen, maxLen int) (string, bool) {
	token = strings.TrimSpace(token)
	return token, len(token) >= max(minLen, 1) && len(token) <= maxLen && tokenChars.MatchString(token)
}
