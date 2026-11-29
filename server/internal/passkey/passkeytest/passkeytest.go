// Package passkeytest is a software authenticator for tests: it answers the
// options the server gives a browser with the replies a browser would send,
// signed with keys of its own, so tests sign in by passkey end to end.
package passkeytest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/fxamacker/cbor/v2"
)

// Authenticator holds passkeys, as a password manager or security key does.
// Origin and RPID are where the browser is: change them to answer as a
// browser on another address would.
type Authenticator struct {
	Origin string // https://media.example.com
	RPID   string // media.example.com
	// Unverified leaves out the fingerprint, face or PIN (the UV flag).
	Unverified bool
	// Synced marks its passkeys as synced (backup eligible and backed up),
	// with a counter that stays at 0.
	Synced bool
	keys   []*key
}

type key struct {
	id, handle []byte
	rpID       string
	priv       *ecdsa.PrivateKey
	count      uint32
}

// ErrExcluded is options that exclude a passkey this authenticator holds,
// which a browser reports as InvalidStateError.
var ErrExcluded = errors.New("this authenticator already has a passkey for you here")

var b64 = base64.RawURLEncoding

// Create answers creation options (the publicKey the server gave) with a
// new passkey, and returns the reply as the browser's toJSON() gives it.
func (a *Authenticator) Create(options map[string]any) (map[string]any, error) {
	rp, _ := options["rp"].(map[string]any)
	if id, _ := rp["id"].(string); id != a.RPID {
		return nil, fmt.Errorf("options for %q at %q", id, a.RPID)
	}
	user, _ := options["user"].(map[string]any)
	handle, err := decode(user["id"])
	if err != nil {
		return nil, err
	}
	excluded, _ := options["excludeCredentials"].([]any)
	for _, e := range excluded {
		d, _ := e.(map[string]any)
		id, _ := decode(d["id"])
		for _, k := range a.keys {
			if bytes.Equal(k.id, id) {
				return nil, ErrExcluded
			}
		}
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	k := &key{id: id, handle: handle, rpID: a.RPID, priv: priv}
	a.keys = append(a.keys, k)
	pub, err := priv.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		return nil, err
	}
	enc, err := cbor.CTAP2EncOptions().EncMode()
	if err != nil {
		return nil, err
	}
	cose, err := enc.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pub[1:33], -3: pub[33:65]})
	if err != nil {
		return nil, err
	}
	auth := a.authData(0x40)
	auth = append(auth, make([]byte, 16)...) // AAGUID: none
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(id)))
	auth = append(auth, id...)
	auth = append(auth, cose...)
	att, err := enc.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	if err != nil {
		return nil, err
	}
	client, err := a.clientData("webauthn.create", options["challenge"])
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": b64.EncodeToString(id), "rawId": b64.EncodeToString(id), "type": "public-key", "authenticatorAttachment": "platform",
		"clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON": b64.EncodeToString(client), "attestationObject": b64.EncodeToString(att), "transports": []string{"internal", "hybrid"},
		},
	}, nil
}

// Get answers request options with one of its passkeys for the site: the
// first one allowCredentials names, or, when the options name none, the
// newest. It returns the reply as the browser's toJSON() gives it.
func (a *Authenticator) Get(options map[string]any) (map[string]any, error) {
	if id, _ := options["rpId"].(string); id != "" && id != a.RPID {
		return nil, fmt.Errorf("options for %q at %q", id, a.RPID)
	}
	k := a.pick(options)
	if k == nil {
		return nil, errors.New("no passkey here")
	}
	return a.sign(k, options["challenge"])
}

// GetWith answers with a particular passkey, made at any site: the newest
// made at madeAt. Tests use it to offer a passkey somewhere it doesn't
// belong.
func (a *Authenticator) GetWith(madeAt string, options map[string]any) (map[string]any, error) {
	for _, k := range slices.Backward(a.keys) {
		if k.rpID == madeAt {
			return a.sign(k, options["challenge"])
		}
	}
	return nil, errors.New("no passkey made there")
}

func (a *Authenticator) pick(options map[string]any) *key {
	allowed, _ := options["allowCredentials"].([]any)
	for _, e := range allowed {
		d, _ := e.(map[string]any)
		id, _ := decode(d["id"])
		for _, k := range a.keys {
			if bytes.Equal(k.id, id) && k.rpID == a.RPID {
				return k
			}
		}
	}
	if len(allowed) > 0 {
		return nil
	}
	for _, k := range slices.Backward(a.keys) {
		if k.rpID == a.RPID {
			return k
		}
	}
	return nil
}

func (a *Authenticator) sign(k *key, challenge any) (map[string]any, error) {
	if !a.Synced {
		k.count++
	}
	auth := binary.BigEndian.AppendUint32(a.authData(0), k.count)
	client, err := a.clientData("webauthn.get", challenge)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(client)
	digest := sha256.Sum256(append(bytes.Clone(auth), sum[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, digest[:])
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key", "authenticatorAttachment": "platform",
		"clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON": b64.EncodeToString(client), "authenticatorData": b64.EncodeToString(auth),
			"signature": b64.EncodeToString(sig), "userHandle": b64.EncodeToString(k.handle),
		},
	}, nil
}

// authData is the authenticator data's start: the site's hash and the
// flags, plus more (0x40, a new passkey follows). A new passkey's counter
// is 0 and goes after the flags with the rest.
func (a *Authenticator) authData(more byte) []byte {
	h := sha256.Sum256([]byte(a.RPID))
	flags := byte(0x01) | more // user present
	if !a.Unverified {
		flags |= 0x04
	}
	if a.Synced {
		flags |= 0x08 | 0x10
	}
	out := append(h[:], flags)
	if more != 0 {
		out = binary.BigEndian.AppendUint32(out, 0)
	}
	return out
}

func (a *Authenticator) clientData(typ string, challenge any) ([]byte, error) {
	c, ok := challenge.(string)
	if !ok || c == "" {
		return nil, errors.New("options have no challenge")
	}
	return json.Marshal(map[string]any{"type": typ, "challenge": c, "origin": a.Origin, "crossOrigin": false})
}

func decode(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, errors.New("not a base64url string")
	}
	return b64.DecodeString(s)
}
