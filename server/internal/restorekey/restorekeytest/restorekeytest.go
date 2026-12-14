// Package restorekeytest is a software restore key for tests: it signs a
// server's options as Android's Credential Manager does for an app's
// restore key, with flags 0x09 (present, backup eligible, not verified)
// and the app's android:apk-key-hash: origin.
package restorekeytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"watchmymedia/server/internal/restorekey"
)

// AppOrigin is the origin of a made-up app's replies.
var AppOrigin = Origin("a made-up app signing certificate")

// Origin is the origin of an app signed with a certificate whose bytes
// are cert.
func Origin(cert string) string {
	sum := sha256.Sum256([]byte(cert))
	return restorekey.AndroidOriginPrefix + base64.RawURLEncoding.EncodeToString(sum[:])
}

// Key is an app install's restore key.
type Key struct {
	ID     []byte
	Origin string
	// Counter is put in each reply, then increased by Step.
	Counter, Step uint32
	priv          *ecdsa.PrivateKey
}

// New makes a key with AppOrigin that keeps no counter, as Android's do.
func New(t testing.TB) *Key {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &Key{ID: id, Origin: AppOrigin, priv: priv}
}

// PublicKey is the key as an enrolment sends it: SubjectPublicKeyInfo in
// base64url and its COSE algorithm.
func (k *Key) PublicKey(t testing.TB) (string, int) {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&k.priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(der), restorekey.ES256
}

// Challenge reads the challenge and relying-party ID out of a server's
// options (their publicKey part).
func Challenge(t testing.TB, publicKey map[string]any) ([]byte, string) {
	t.Helper()
	c, _ := publicKey["challenge"].(string)
	rp, _ := publicKey["rpId"].(string)
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || len(b) == 0 || rp == "" {
		t.Fatalf("options without a challenge and rpId: %v", publicKey)
	}
	return b, rp
}

// Sign answers options with challenge for rpID, as the app sends it.
func (k *Key) Sign(t testing.TB, challenge []byte, rpID string) map[string]any {
	t.Helper()
	cd, err := json.Marshal(map[string]any{
		"type": "webauthn.get", "challenge": base64.RawURLEncoding.EncodeToString(challenge), "origin": k.Origin,
	})
	if err != nil {
		t.Fatal(err)
	}
	rp := sha256.Sum256([]byte(rpID))
	ad := append(rp[:], 0x09, 0, 0, 0, 0)
	binary.BigEndian.PutUint32(ad[33:], k.Counter)
	k.Counter += k.Step
	cdHash := sha256.Sum256(cd)
	sum := sha256.Sum256(append(append([]byte{}, ad...), cdHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	return map[string]any{
		"id": b64(k.ID), "rawId": b64(k.ID), "type": "public-key", "authenticatorAttachment": "platform",
		"clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON": b64(cd), "authenticatorData": b64(ad), "signature": b64(sig), "userHandle": b64([]byte("an install")),
		},
	}
}

// Answer signs the options a server gave.
func (k *Key) Answer(t testing.TB, publicKey map[string]any) map[string]any {
	t.Helper()
	c, rp := Challenge(t, publicKey)
	return k.Sign(t, c, rp)
}
