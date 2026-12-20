package release

import (
	"crypto/sha1" //nolint:gosec // a certificate's thumbprint, as Windows names it
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// An Identity is who signs WatchMyMedia's releases, as signing-identity.json
// gives it to sign.ps1 and verify-installer.ps1: the publisher's name, the
// EKU Microsoft issues for its identity validation, and the root its
// certificates chain to. Artifact Signing issues a new leaf certificate
// every day, so no leaf is pinned.
type Identity struct {
	Publisher      string `json:"publisher"`
	IdentityEKU    string `json:"identityEku"`
	RootThumbprint string `json:"rootThumbprint"`
	// Untimestamped lets a signature without a timestamp through: only a
	// CI-only build's signer, made for the run, has it.
	Untimestamped bool `json:"untimestamped,omitempty"`
}

// Signer is the identity releases are signed with. A test keeps it the
// same as signing-identity.json.
var Signer = Identity{
	Publisher:      "Eldwick Software LLC",
	IdentityEKU:    "1.3.6.1.4.1.311.97.773772906.205399042.816807627.102895049",
	RootThumbprint: "F40042E2E5F7E8EF8189FED15519AECE42C3BFA2",
}

// A Signature is what Windows found in a file's Authenticode signature.
type Signature struct {
	// Signer's certificate, and Root, the top of the chain Windows built.
	Signer, Root *x509.Certificate
	Timestamped  bool
	// Revocation is whether Windows learned that no certificate in the
	// chain was revoked; false when it couldn't ask (see Verify).
	Revocation bool
}

// Check says why the signature isn't the identity's, or nil, as
// verify-installer.ps1's Assert-WMMSignature does, once Windows has found
// the signature valid.
func (id Identity) Check(s Signature) error {
	reason := id.mismatch(s.Signer)
	switch {
	case reason != "":
	case s.Root == nil || !strings.EqualFold(Thumbprint(s.Root), id.RootThumbprint):
		reason = "not issued under the pinned Microsoft root"
	case !s.Timestamped && !id.Untimestamped:
		reason = "not timestamped"
	default:
		return nil
	}
	return errors.New("its signature isn't WatchMyMedia's: " + reason)
}

// mismatch is why the certificate isn't the identity's code signing
// certificate, or "", as signing-lib.ps1's Get-WMMSignerMismatch says.
func (id Identity) mismatch(c *x509.Certificate) string {
	if c == nil {
		return "no signer certificate"
	}
	var rdns pkix.RDNSequence
	if rest, err := asn1.Unmarshal(c.RawSubject, &rdns); err != nil || len(rest) > 0 {
		return "subject is " + c.Subject.String()
	}
	names := map[string][]string{}
	for _, rdn := range rdns {
		if len(rdn) != 1 {
			return "subject is " + c.Subject.String()
		}
		v, _ := rdn[0].Value.(string)
		names[rdn[0].Type.String()] = append(names[rdn[0].Type.String()], v)
	}
	for _, oid := range []string{"2.5.4.3", "2.5.4.10"} { // CN and O
		if v := names[oid]; len(v) != 1 || v[0] != id.Publisher {
			return "subject is " + c.Subject.String()
		}
	}
	signs := false
	for _, u := range c.ExtKeyUsage {
		signs = signs || u == x509.ExtKeyUsageCodeSigning
	}
	if !signs {
		return "certificate is not for code signing"
	}
	for _, u := range c.UnknownExtKeyUsage {
		if u.String() == id.IdentityEKU {
			return ""
		}
	}
	return "certificate is not from this identity validation"
}

// Thumbprint is a certificate's SHA-1 thumbprint, as Windows shows it.
func Thumbprint(c *x509.Certificate) string {
	sum := sha1.Sum(c.Raw) //nolint:gosec // see the import
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// String names the signer, for a log.
func (s Signature) String() string {
	if s.Signer == nil {
		return "unsigned"
	}
	return fmt.Sprintf("signed by %s", s.Signer.Subject)
}
