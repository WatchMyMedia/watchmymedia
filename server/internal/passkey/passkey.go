// Package passkey wraps the WebAuthn library the server signs people in
// with by passkey, so that nothing else imports it: which site a passkey
// belongs to, the options a browser is given and the checks on its reply.
//
// A passkey belongs to a site: the host name in the browser's address bar
// when it was made (WebAuthn's relying party ID). The server has no address
// of its own to give, so the site of a ceremony is read from the Origin the
// browser sent. That is safe because a reply is accepted only for a passkey
// made at that same site, and a browser signs only for the site it is on.
package passkey

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"watchmymedia/server/internal/db"
)

// Timeout is how long a browser has to answer a ceremony, and how long the
// server keeps it waiting.
const Timeout = 5 * time.Minute

// ErrSite is a page the browser can't use passkeys on: not https, or an
// address by number. http://localhost counts, as browsers allow it.
var ErrSite = errors.New("passkeys need an https:// address by name")

// ErrRejected is a reply that doesn't sign in: a passkey this server doesn't
// know at this site, a bad signature, an old challenge. The reasons stay in
// the log at debug; people get one answer for all of them.
var ErrRejected = errors.New("that passkey didn't work here")

// ErrNotVerified is a passkey that didn't ask for a fingerprint, face or PIN
// where the step needs one.
var ErrNotVerified = errors.New("that passkey didn't ask for your fingerprint, face or PIN")

// Site is where a passkey belongs: ID is the host name, Origin the address
// the browser was on, port included.
type Site struct {
	ID     string
	Origin string
}

// SiteFromOrigin reads the site of a browser's request from its Origin
// header: https with a host name, or http on localhost.
func SiteFromOrigin(origin string) (Site, error) {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return Site{}, ErrSite
	}
	host := HostName(u.Host)
	if host == "" {
		return Site{}, ErrSite
	}
	// The library takes as a site only what WebAuthn calls a valid domain:
	// localhost, or a name of two labels or more in ASCII. A name it would
	// refuse, such as https://nas, is a page where passkeys can't be used,
	// not the server's error (it was a 500).
	if protocol.ValidateRPID(host) != nil {
		return Site{}, ErrSite
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLocalhost(host) {
			return Site{}, ErrSite
		}
	default:
		return Site{}, ErrSite
	}
	return Site{ID: host, Origin: u.Scheme + "://" + strings.ToLower(u.Host)}, nil
}

// HostName is the site a request's Host header names: the host without its
// port, lower case, or "" for an address by number, where no passkey can
// belong.
func HostName(hostport string) string {
	h := strings.ToLower(strings.TrimSpace(hostport))
	if i := strings.LastIndexByte(h, ':'); i >= 0 && !strings.HasSuffix(h, "]") {
		h = h[:i]
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	if h == "" || strings.ContainsAny(h, "/ @") {
		return ""
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return ""
	}
	return h
}

// Localhost reports whether the site is localhost, which names whichever
// machine the browser is on.
func (s Site) Localhost() bool { return isLocalhost(s.ID) }

func isLocalhost(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// Account is a person as the library needs them: the handle their
// authenticators keep, their name, and their passkeys at one site.
type Account struct {
	Handle   []byte
	Name     string
	Passkeys []db.Passkey
}

func (a Account) WebAuthnID() []byte          { return a.Handle }
func (a Account) WebAuthnName() string        { return a.Name }
func (a Account) WebAuthnDisplayName() string { return a.Name }

func (a Account) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(a.Passkeys))
	for _, p := range a.Passkeys {
		out = append(out, credential(p))
	}
	return out
}

func credential(p db.Passkey) webauthn.Credential {
	var tr []protocol.AuthenticatorTransport
	for t := range strings.SplitSeq(p.Transports, ",") {
		if t != "" {
			tr = append(tr, protocol.AuthenticatorTransport(t))
		}
	}
	return webauthn.Credential{
		ID: p.CredentialID, PublicKey: p.PublicKey, AttestationType: p.AttestationType, Transport: tr,
		Flags: webauthn.CredentialFlags{
			UserPresent: true, UserVerified: p.UserVerified == 1, BackupEligible: p.BackupEligible == 1, BackupState: p.BackupState == 1,
		},
		Authenticator: webauthn.Authenticator{AAGUID: p.Aaguid, SignCount: uint32(max(0, min(p.SignCount, 1<<32-1)))}, //nolint:gosec // G115: clamped to uint32's range.
	}
}

// Made is a passkey the browser just made, as the server keeps it.
type Made struct {
	CredentialID, PublicKey, AAGUID []byte
	AttestationType, Transports     string
	SignCount                       int64
	BackupEligible, BackupState     bool
	UserVerified                    bool
}

// Used is what a sign-in with a passkey changes on it.
type Used struct {
	CredentialID []byte
	SignCount    int64
	BackupState  bool
	UserVerified bool
	// CounterWentBack is a counter lower than the last one, which can mean
	// a copied authenticator. It is logged, not refused: synced passkeys
	// keep it at 0, and refusing would lock people out on a hint.
	CounterWentBack bool
}

// Ceremony is what the server keeps between giving a browser its options
// and checking the reply.
type Ceremony = webauthn.SessionData

// RP makes and checks ceremonies. Its zero value is ready to use.
type RP struct{}

func (RP) lib(site Site) (*webauthn.WebAuthn, error) {
	t := webauthn.TimeoutConfig{Enforce: true, Timeout: Timeout, TimeoutUVD: Timeout}
	return webauthn.New(&webauthn.Config{
		RPID: site.ID, RPDisplayName: "WatchMyMedia", RPOrigins: []string{site.Origin},
		AttestationPreference: protocol.PreferNoAttestation,
		Timeouts:              webauthn.TimeoutsConfig{Login: t, Registration: t},
	})
}

// BeginAdd gives the options for making a passkey for acc at site. Its
// passkeys there are excluded, so one authenticator doesn't hold two.
func (rp RP) BeginAdd(site Site, acc Account) (json.RawMessage, Ceremony, error) {
	w, err := rp.lib(site)
	if err != nil {
		return nil, Ceremony{}, err
	}
	creation, s, err := w.BeginRegistration(acc,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification: protocol.VerificationPreferred,
		}),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
		webauthn.WithExclusions(webauthn.Credentials(acc.WebAuthnCredentials()).CredentialDescriptors()),
	)
	if err != nil {
		return nil, Ceremony{}, err
	}
	b, err := json.Marshal(creation.Response)
	return b, *s, err
}

// FinishAdd checks the browser's reply to BeginAdd.
func (rp RP) FinishAdd(site Site, acc Account, c Ceremony, reply []byte) (Made, error) {
	w, err := rp.lib(site)
	if err != nil {
		return Made{}, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(reply)
	if err != nil {
		return Made{}, fmt.Errorf("%w: %w", ErrRejected, err)
	}
	cred, err := w.CreateCredential(acc, c, parsed)
	if err != nil {
		return Made{}, fmt.Errorf("%w: %w", ErrRejected, err)
	}
	tr := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		tr = append(tr, string(t))
	}
	return Made{
		CredentialID: cred.ID, PublicKey: cred.PublicKey, AAGUID: cred.Authenticator.AAGUID,
		AttestationType: cred.AttestationType, Transports: strings.Join(tr, ","), SignCount: int64(cred.Authenticator.SignCount),
		BackupEligible: cred.Flags.BackupEligible, BackupState: cred.Flags.BackupState, UserVerified: cred.Flags.UserVerified,
	}, nil
}

// BeginSignIn gives the options for signing in with any passkey made at
// site. They name no passkey and no person, so every visitor gets the same.
func (rp RP) BeginSignIn(site Site) (json.RawMessage, Ceremony, error) {
	w, err := rp.lib(site)
	if err != nil {
		return nil, Ceremony{}, err
	}
	a, s, err := w.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return nil, Ceremony{}, err
	}
	b, err := json.Marshal(a.Response)
	return b, *s, err
}

// Lookup finds the account a sign-in reply names, by its passkey's ID and
// the handle the authenticator kept, at the ceremony's site.
type Lookup func(credentialID, handle []byte) (Account, error)

// FinishSignIn checks the browser's reply to BeginSignIn.
func (rp RP) FinishSignIn(site Site, c Ceremony, reply []byte, lookup Lookup) (Account, Used, error) {
	w, err := rp.lib(site)
	if err != nil {
		return Account{}, Used{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(reply)
	if err != nil {
		return Account{}, Used{}, fmt.Errorf("%w: %w", ErrRejected, err)
	}
	var acc Account
	_, cred, err := w.ValidatePasskeyLogin(func(id, handle []byte) (webauthn.User, error) {
		a, err := lookup(id, handle)
		if err != nil {
			return nil, err
		}
		acc = a
		return a, nil
	}, c, parsed)
	if err != nil {
		return Account{}, Used{}, fmt.Errorf("%w: %w", ErrRejected, err)
	}
	return acc, used(cred), nil
}

// BeginConfirm gives the options for confirming who acc is with one of its
// passkeys at site, with a fingerprint, face or PIN.
func (rp RP) BeginConfirm(site Site, acc Account) (json.RawMessage, Ceremony, error) {
	w, err := rp.lib(site)
	if err != nil {
		return nil, Ceremony{}, err
	}
	a, s, err := w.BeginLogin(acc, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, Ceremony{}, err
	}
	b, err := json.Marshal(a.Response)
	return b, *s, err
}

// CredentialID is the ID of the passkey a sign-in or confirmation reply
// names, and whether the reply could be read.
func CredentialID(reply []byte) ([]byte, bool) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(reply)
	if err != nil || len(parsed.RawID) == 0 {
		return nil, false
	}
	return parsed.RawID, true
}

// FinishConfirm checks the browser's reply to BeginConfirm.
func (rp RP) FinishConfirm(site Site, acc Account, c Ceremony, reply []byte) (Used, error) {
	w, err := rp.lib(site)
	if err != nil {
		return Used{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(reply)
	if err != nil {
		return Used{}, fmt.Errorf("%w: %w", ErrRejected, err)
	}
	if !parsed.Response.AuthenticatorData.Flags.UserVerified() {
		return Used{}, ErrNotVerified
	}
	cred, err := w.ValidateLogin(acc, c, parsed)
	if err != nil {
		return Used{}, fmt.Errorf("%w: %w", ErrRejected, err)
	}
	return used(cred), nil
}

func used(c *webauthn.Credential) Used {
	return Used{
		CredentialID: bytes.Clone(c.ID), SignCount: int64(c.Authenticator.SignCount), BackupState: c.Flags.BackupState,
		UserVerified: c.Flags.UserVerified, CounterWentBack: c.Authenticator.CloneWarning,
	}
}
