// Package webpush sends a notification to a browser through its maker's
// push service: the Web Push protocol (RFC 8030), with the message
// encrypted to the browser (RFC 8291) and each request signed with the
// server's own key (VAPID, RFC 8292). No service of ours stands between:
// the push service carries a message it cannot read, and sees only its
// size and when it was sent.
//
// It uses the standard library only (crypto/ecdh, crypto/ecdsa,
// crypto/hkdf and AES-GCM): the protocol is three short RFCs with a test
// vector, and a library for it would bring a JWT package and its own HTTP
// client, which the address guard has to own.
package webpush

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// Keys are the server's VAPID key pair (an ECDSA key on P-256). The public
// key is what a browser subscribes with (applicationServerKey); the
// private key signs every request and is kept with the server's other
// secrets. Printing or logging Keys shows the public key only.
type Keys struct {
	priv   *ecdsa.PrivateKey
	public string
}

// NewKeys makes a key pair.
func NewKeys() (*Keys, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return keysOf(priv)
}

// ParseKeys reads a key pair stored by Stored.
func ParseKeys(stored string) (*Keys, error) {
	raw, err := decode(stored)
	if err != nil {
		return nil, errors.New("webpush: the stored key is not base64url")
	}
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, errors.New("webpush: the stored key is not a P-256 key")
	}
	return keysOf(priv)
}

func keysOf(priv *ecdsa.PrivateKey) (*Keys, error) {
	pub, err := priv.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &Keys{priv: priv, public: encode(pub)}, nil
}

// Stored is the private key as the server keeps it: its 32 bytes in
// base64url. It is the one way to read the private key; never log it.
func (k *Keys) Stored() string {
	raw, err := k.priv.Bytes()
	if err != nil {
		return ""
	}
	return encode(raw)
}

// Public is the public key in base64url, the uncompressed point of 65
// bytes a browser's pushManager.subscribe takes as applicationServerKey.
func (k *Keys) Public() string { return k.public }

// String, GoString and LogValue show the public key only.
func (k *Keys) String() string             { return "webpush.Keys(" + k.public + ")" }
func (k *Keys) GoString() string           { return k.String() }
func (k *Keys) LogValue() slog.Value       { return slog.StringValue(k.String()) }
func (k *Keys) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(k.String())) }

// Subscription is what a browser's PushSubscription gives the server: the
// push service's address for it, and the keys its messages are encrypted
// to.
type Subscription struct {
	// Endpoint is the push service's https address for this browser. It
	// is a capability: whoever has it (and the key) can send to the
	// browser, so it is never logged.
	Endpoint string
	// P256DH is the browser's public key, 65 bytes; Auth its
	// authentication secret, 16 bytes.
	P256DH []byte
	Auth   []byte
}

// ParseKey reads a subscription's p256dh and auth keys as a browser gives
// them (base64url, with or without padding) and checks them: a P-256
// public key in uncompressed form, and a 16-byte secret.
func ParseKey(p256dh, auth string) (pub, secret []byte, err error) {
	if pub, err = decode(p256dh); err != nil || len(pub) != 65 {
		return nil, nil, errors.New("p256dh is not a P-256 public key in base64url")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return nil, nil, errors.New("p256dh is not a P-256 public key in base64url")
	}
	if secret, err = decode(auth); err != nil || len(secret) != 16 {
		return nil, nil, errors.New("auth is not a 16-byte secret in base64url")
	}
	return pub, secret, nil
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// decode reads base64url with or without padding.
func decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(s), "="))
}
