// Package recaptcha checks Google reCAPTCHA tokens from the v2 "I'm not a
// robot" checkbox, one of the checks sign-in protection can use
// (challenge.Provider). Google's siteverify takes the key's legacy secret
// key. Its free tier is 10,000 checks a calendar month, shared by every site
// in the Google organisation, and over that limit, without billing, it
// answers that every token passed: such a reply is refused (ErrOverQuota).
package recaptcha

import (
	"regexp"

	"watchmymedia/server/internal/challenge"
)

const (
	// Name is the check's name in config, Settings and the API.
	Name = "recaptcha"
	// VerifyURL is Google's siteverify endpoint.
	VerifyURL = "https://www.google.com/recaptcha/api/siteverify"
	// FreeChecks is how many checks a calendar month Google gives free.
	FreeChecks = 10000

	// Google states no limit; real tokens run longer than Cloudflare's, to
	// hundreds of characters. The shortest sent is short enough not to turn
	// a real one away, long enough to refuse junk.
	minTokenLen = 20
	maxTokenLen = 4096
	// probeToken checks a secret without a widget: a secret Google knows
	// rejects it as a bad response, one it doesn't as a bad secret.
	probeToken = "watchmymedia-secret-check"
)

var (
	// ErrRejected means the token was missing, expired, used already or
	// not from a person: the visitor should try the check again.
	ErrRejected = challenge.ErrRejected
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

// Verifier checks tokens against Google. A reply that says the free checks
// are used up is ErrOverQuota whatever else it says.
type Verifier struct {
	challenge.Verifier
}

// New returns a verifier for Google's siteverify, counting into checks.
func New(checks *challenge.Meter) *Verifier {
	v := &Verifier{challenge.NewVerifier(VerifyURL)}
	v.Errors = challenge.Errors{Rejected: ErrRejected, Unavailable: ErrUnavailable, OverQuota: ErrOverQuota, BadSecret: ErrBadSecret}
	v.MinToken, v.MaxToken, v.Probe, v.Checks = minTokenLen, maxTokenLen, probeToken, checks
	v.Broken = []string{"bad-request"}
	return v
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
