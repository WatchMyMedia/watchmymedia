// Package restorekey checks what an Android app's restore key signs.
//
// A restore key is a key Android's Credential Manager keeps for an app in
// the phone's backups, so that it comes back on a new phone the person
// moves to. The app makes one key for the install and enrols it with every
// server it is signed in to; on the new phone it signs the server's
// challenge with it and is signed in again without a password.
//
// Its replies are WebAuthn assertions, but a restore key is not a passkey
// and the passkey package doesn't take them: their origin is the app's
// (android:apk-key-hash: and the SHA-256 of its signing certificate), not a
// web address, the key signs for whatever relying-party ID it is asked to,
// which may be an address by number or a single name, and it never says the
// person was verified. So the binding that matters is the origin, which
// only an app signed with that certificate gets, and this package checks
// the rest itself with the standard library.
package restorekey

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The algorithms a key may use, by their COSE numbers, as WebAuthn's
// getPublicKeyAlgorithm() gives them.
const (
	ES256 = -7
	EdDSA = -8
	RS256 = -257
)

// AndroidOriginPrefix starts the origin of every Android app's replies.
const AndroidOriginPrefix = "android:apk-key-hash:"

var (
	// ErrKey is a public key the server can't check signatures with.
	ErrKey = errors.New("the restore key's public key isn't one this server can use")
	// ErrOrigin is a reply from something other than an Android app.
	ErrOrigin = errors.New("the reply didn't come from an Android app")
	// ErrRejected is a reply that doesn't sign in: a bad signature, another
	// challenge, origin or label. The reasons are wrapped for the log.
	ErrRejected = errors.New("that restore key didn't work here")
)

// Key is a restore key's public key.
type Key struct {
	alg int
	pub crypto.PublicKey
}

// ParseKey reads a public key as WebAuthn's getPublicKey() gives it
// (SubjectPublicKeyInfo, DER) with its COSE algorithm: ES256 on P-256,
// EdDSA on Ed25519, or RS256 with at least 2048 bits.
func ParseKey(spki []byte, alg int) (Key, error) {
	pub, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return Key{}, fmt.Errorf("%w: %w", ErrKey, err)
	}
	ok := false
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		ok = alg == ES256 && k.Curve == elliptic.P256()
	case ed25519.PublicKey:
		ok = alg == EdDSA
	case *rsa.PublicKey:
		ok = alg == RS256 && k.N.BitLen() >= 2048
	}
	if !ok {
		return Key{}, fmt.Errorf("%w: algorithm %d with a %T", ErrKey, alg, pub)
	}
	return Key{alg: alg, pub: pub}, nil
}

// verify checks sig over msg.
func (k Key) verify(msg, sig []byte) bool {
	switch pub := k.pub.(type) {
	case *ecdsa.PublicKey:
		sum := sha256.Sum256(msg)
		return ecdsa.VerifyASN1(pub, sum[:], sig)
	case ed25519.PublicKey:
		return ed25519.Verify(pub, msg, sig)
	case *rsa.PublicKey:
		sum := sha256.Sum256(msg)
		return rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) == nil
	}
	return false
}

// AndroidOrigin reports whether origin is an Android app's: the prefix and
// the base64url SHA-256 of its signing certificate.
func AndroidOrigin(origin string) bool {
	h, ok := strings.CutPrefix(origin, AndroidOriginPrefix)
	if !ok {
		return false
	}
	b, err := decode(h)
	return err == nil && len(b) == sha256.Size
}

// Assertion is a reply to a sign-in's options, read from the JSON the app
// gets from Credential Manager (WebAuthn's toJSON() form).
type Assertion struct {
	// CredentialID names the key.
	CredentialID []byte
	clientData   []byte
	authData     []byte
	signature    []byte
}

// ParseAssertion reads a reply. It checks only that the parts are there.
func ParseAssertion(reply []byte) (Assertion, error) {
	var in struct {
		ID       string `json:"id"`
		RawID    string `json:"rawId"`
		Type     string `json:"type"`
		Response struct {
			ClientDataJSON    string `json:"clientDataJSON"`
			AuthenticatorData string `json:"authenticatorData"`
			Signature         string `json:"signature"`
		} `json:"response"`
	}
	if err := json.Unmarshal(reply, &in); err != nil {
		return Assertion{}, fmt.Errorf("%w: %w", ErrRejected, err)
	}
	if in.Type != "public-key" {
		return Assertion{}, fmt.Errorf("%w: type %q", ErrRejected, in.Type)
	}
	raw := in.RawID
	if raw == "" {
		raw = in.ID
	}
	var a Assertion
	for _, f := range []struct {
		name string
		in   string
		out  *[]byte
	}{
		{"rawId", raw, &a.CredentialID},
		{"clientDataJSON", in.Response.ClientDataJSON, &a.clientData},
		{"authenticatorData", in.Response.AuthenticatorData, &a.authData},
		{"signature", in.Response.Signature, &a.signature},
	} {
		b, err := decode(f.in)
		if err != nil || len(b) == 0 {
			return Assertion{}, fmt.Errorf("%w: %s missing or not base64url", ErrRejected, f.name)
		}
		*f.out = b
	}
	if in.ID != "" && in.RawID != "" && strings.TrimRight(in.ID, "=") != strings.TrimRight(in.RawID, "=") {
		return Assertion{}, fmt.Errorf("%w: id and rawId differ", ErrRejected)
	}
	return a, nil
}

// decode reads base64url with or without padding, as clients vary.
func decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// Decode reads a base64url field of a request, with or without padding.
func Decode(s string) ([]byte, error) { return decode(s) }

// Signed is what a checked reply says.
type Signed struct {
	// Origin is the app's origin, android:apk-key-hash:...
	Origin string
	// SignCount is the key's counter: 0 for a key that keeps none.
	SignCount uint32
}

// Expect is what a reply must say to be accepted.
type Expect struct {
	// Challenge is the one the server gave.
	Challenge []byte
	// RPID is the label the server named in its options: the reply's
	// rpIdHash must be its SHA-256.
	RPID string
	// Origin is the origin recorded when the key was enrolled; empty, at
	// enrolment, takes any Android app's.
	Origin string
}

// Verify checks a reply against the key and what the server expects. It
// doesn't need the person to have been verified, or present: a restore
// key signs in without asking anything of them, which is its point, and
// the replies Android gives don't say they were verified.
func (a Assertion) Verify(k Key, want Expect) (Signed, error) {
	var cd struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
		TopOrigin   string `json:"topOrigin"`
	}
	if err := json.Unmarshal(a.clientData, &cd); err != nil {
		return Signed{}, fmt.Errorf("%w: client data: %w", ErrRejected, err)
	}
	if cd.Type != "webauthn.get" {
		return Signed{}, fmt.Errorf("%w: client data type %q", ErrRejected, cd.Type)
	}
	got, err := decode(cd.Challenge)
	if err != nil || len(want.Challenge) == 0 || subtle.ConstantTimeCompare(got, want.Challenge) != 1 {
		return Signed{}, fmt.Errorf("%w: another challenge", ErrRejected)
	}
	if cd.CrossOrigin || cd.TopOrigin != "" {
		return Signed{}, fmt.Errorf("%w: made inside another page", ErrRejected)
	}
	switch {
	case want.Origin == "" && !AndroidOrigin(cd.Origin):
		return Signed{}, fmt.Errorf("%w: %w", ErrRejected, ErrOrigin)
	case want.Origin != "" && cd.Origin != want.Origin:
		return Signed{}, fmt.Errorf("%w: another origin", ErrRejected)
	}
	// rpIdHash (32), flags (1), counter (4), then extensions, which a
	// restore key's assertions don't carry and aren't read.
	if len(a.authData) < 37 {
		return Signed{}, fmt.Errorf("%w: authenticator data too short", ErrRejected)
	}
	rp := sha256.Sum256([]byte(want.RPID))
	if want.RPID == "" || !bytes.Equal(a.authData[:32], rp[:]) {
		return Signed{}, fmt.Errorf("%w: another relying party", ErrRejected)
	}
	cdHash := sha256.Sum256(a.clientData)
	msg := append(bytes.Clone(a.authData), cdHash[:]...)
	if !k.verify(msg, a.signature) {
		return Signed{}, fmt.Errorf("%w: bad signature", ErrRejected)
	}
	return Signed{Origin: cd.Origin, SignCount: binary.BigEndian.Uint32(a.authData[33:37])}, nil
}
