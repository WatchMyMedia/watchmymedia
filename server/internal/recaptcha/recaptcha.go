// Package recaptcha checks Google reCAPTCHA tokens from the v2 "I'm not a
// robot" checkbox, one of the checks sign-in protection can use
// (challenge.Provider). Google's siteverify takes the key's legacy secret
// key. Its free tier is 10,000 checks a calendar month, shared by every site
// in the Google organisation, and over that limit, without billing, it
// answers that every token passed: such a reply is refused (ErrOverQuota).
package recaptcha

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"watchmymedia/server/internal/challenge"
)

const (
	// Name is the check's name in config, Settings and the API.
	Name = "recaptcha"
	// VerifyURL is Google's siteverify endpoint.
	VerifyURL = "https://www.google.com/recaptcha/api/siteverify"
	// FreeChecks is how many checks a calendar month Google gives free.
	FreeChecks = 10000

	// Google states no limit; real tokens run longer than Cloudflare's.
	maxTokenLen = 4096
	// probeToken checks a secret without a widget: a secret Google knows
	// rejects it as a bad response, one it doesn't as a bad secret.
	probeToken = "watchmymedia-secret-check"
)

var (
	// ErrRejected means the token was missing, expired, used already or
	// not from a person: the visitor should try the check again.
	ErrRejected = challenge.NewFailure(challenge.ErrRejected, "the check that you are not a bot did not pass; try it again")
	// ErrUnavailable means the token could not be checked: Google was
	// unreachable, failed, or refused the secret key.
	ErrUnavailable = challenge.NewFailure(challenge.ErrUnavailable, "could not reach Google to check that you are not a bot; try again in a minute")
	// ErrOverQuota means Google's free checks for the month are used up.
	ErrOverQuota = challenge.NewFailure(challenge.ErrOverQuota, "Google's free checks for this month are used up; an admin can link billing in Google Cloud, or switch the check")
	// ErrBadSecret means Google does not know the secret key.
	ErrBadSecret = challenge.NewFailure(challenge.ErrBadSecret, "the secret key was refused by Google; copy the legacy secret key again from the key's Integration tab in Google Cloud")
)

// keyPattern is what Google's site keys and legacy secret keys look like,
// its published test keys included: 40 characters starting 6L.
var keyPattern = regexp.MustCompile(`^6L[0-9A-Za-z_-]{38}$`)

// ValidKey reports whether s looks like a reCAPTCHA site or secret key.
func ValidKey(s string) bool { return keyPattern.MatchString(s) }

// Verifier checks tokens against Google.
type Verifier struct {
	URL    string
	Client *http.Client
	// Checks counts the tokens Google answered for, and whether its last
	// answer said the month's free checks are used up. Nil counts nothing.
	Checks *challenge.Meter
}

// New returns a verifier for Google's siteverify, counting into checks.
func New(checks *challenge.Meter) *Verifier {
	return &Verifier{URL: VerifyURL, Client: &http.Client{Timeout: 8 * time.Second}, Checks: checks}
}

func (v *Verifier) Name() string { return Name }

func (v *Verifier) Words() challenge.Words {
	return challenge.Words{Product: "reCAPTCHA", Company: "Google", KeysFrom: "the key's Integration tab in Google Cloud (Use legacy key)"}
}

func (v *Verifier) ValidKey(s string) bool { return ValidKey(s) }

func (v *Verifier) Recognizes(key string) bool { return ValidKey(key) }

// Sources are the script, frame and connect origins Google lists for
// reCAPTCHA under a Content-Security-Policy.
func (v *Verifier) Sources() challenge.Sources {
	return challenge.Sources{
		Script:  []string{"https://www.google.com/recaptcha/", "https://www.gstatic.com/recaptcha/"},
		Frame:   []string{"https://www.google.com/recaptcha/", "https://recaptcha.google.com/recaptcha/"},
		Connect: []string{"https://www.google.com/recaptcha/"},
	}
}

func (v *Verifier) Meter() *challenge.Meter { return v.Checks }

// VerifyWith checks a token with the given secret. A reply that says the
// free checks are used up is ErrOverQuota whatever else it says.
func (v *Verifier) VerifyWith(ctx context.Context, secret, token, ip string) error {
	token, ok := challenge.Sendable(token, maxTokenLen)
	if !ok {
		return ErrRejected // no need to ask Google
	}
	res, tries, err := v.siteverify(ctx, secret, token, ip)
	if err != nil {
		return err
	}
	switch {
	case overQuota(res):
		v.Checks.SetOverQuota(true)
		return fmt.Errorf("%w (%s)", ErrOverQuota, res.Codes())
	case res.Success:
		v.Checks.SetOverQuota(false)
		return nil
	case res.Has("invalid-input-secret", "missing-input-secret"):
		return fmt.Errorf("%w (the secret key was refused: %s)", ErrUnavailable, res.Codes())
	case res.Has("bad-request"):
		return fmt.Errorf("%w (%s)", ErrUnavailable, res.Codes())
	case tries > 1 && res.Has("timeout-or-duplicate"):
		// The first try may have reached Google and used the token up before
		// its answer was lost: not the visitor's fault.
		return fmt.Errorf("%w (%s after a retry)", ErrUnavailable, res.Codes())
	}
	return fmt.Errorf("%w (%s)", ErrRejected, res.Codes())
}

// CheckSecret asks Google whether it knows a secret key, by verifying a
// made-up token with it: a known secret only rejects the token (and Google's
// test secret passes it).
func (v *Verifier) CheckSecret(ctx context.Context, secret string) error {
	res, _, err := v.siteverify(ctx, secret, probeToken, "")
	if err != nil {
		return err
	}
	if res.Has("invalid-input-secret", "missing-input-secret") {
		return ErrBadSecret
	}
	if res.Has("bad-request") {
		return fmt.Errorf("%w (%s)", ErrUnavailable, res.Codes())
	}
	return nil
}

// overQuota reports whether Google said the free checks are used up. It
// says so in error-codes ("Over free quota"), beside a success.
func overQuota(r challenge.Reply) bool {
	for _, c := range r.ErrorCodes {
		if strings.Contains(strings.ToLower(c), "quota") {
			return true
		}
	}
	return false
}

// siteverify posts a token to Google and counts the answer.
func (v *Verifier) siteverify(ctx context.Context, secret, token, ip string) (challenge.Reply, int, error) {
	form := url.Values{"secret": {secret}, "response": {token}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	res, tries, err := challenge.Siteverify(ctx, v.Client, v.URL, form)
	if err != nil {
		return challenge.Reply{}, tries, fmt.Errorf("%w (%w)", ErrUnavailable, err)
	}
	v.Checks.Add(ctx)
	return res, tries, nil
}
