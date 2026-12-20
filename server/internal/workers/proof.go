package workers

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
)

// Joining proves both ways, and nothing secret crosses the network. The
// server makes an Ed25519 key pair once and keeps it; a machine that asks
// to join makes its own and keeps the private half (its own key), and the
// admin's approval stores the public half. To join, the worker says hello
// with a nonce of its own, and the server answers with its nonce and its
// signature over both, which the worker checks against the server's
// public key, pinned when it first asked; then the worker signs both and
// the server checks that against the key it approved. A shared key (the
// configuration's, or one an admin made for start-up files) stands for a
// key pair of its own, drawn from the key (sharedPair): the worker signs
// with it in the same way, and the server keeps only its public key, so
// nothing it keeps can prove a join. The key is never sent, and a worker
// given none for the server pins the server's public key on its first
// join. A key made before keys stood for key pairs is kept as its SHA-256
// until it is bound to its public key: by a worker of an older version,
// which sends the key itself, or by a hello in which the worker also
// proves it knows that SHA-256 (bindProof), over the public key it binds,
// before the key's bindBy. A server that fails its proof is not followed.

// OwnKeyPrefix starts the text of a machine's own key, as its key file and
// WATCHMYMEDIA_WORKER_KEY hold it: the Ed25519 seed, base64url. A key
// without it is a shared key.
const OwnKeyPrefix = "wmo_"

// nonceSize is the size of each side's nonce, in bytes.
const nonceSize = 32

// NewOwnKey makes a machine's own key: its text, to keep, and the key.
func NewOwnKey() (string, ed25519.PrivateKey) {
	seed := make([]byte, ed25519.SeedSize)
	_, _ = rand.Read(seed)
	return OwnKeyPrefix + base64.RawURLEncoding.EncodeToString(seed), ed25519.NewKeyFromSeed(seed)
}

// ParseOwnKey reads a machine's own key from its text; false for a shared
// key, or text that isn't a key.
func ParseOwnKey(text string) (ed25519.PrivateKey, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), OwnKeyPrefix)
	if !ok {
		return nil, false
	}
	seed, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, false
	}
	return ed25519.NewKeyFromSeed(seed), true
}

// IsOwnKey reports whether text is a machine's own key, well formed.
func IsOwnKey(text string) bool {
	_, ok := ParseOwnKey(text)
	return ok
}

// sharedKeyInfo labels the key pair a shared key stands for.
const sharedKeyInfo = "watchmymedia worker shared key v1"

// sharedPair is the Ed25519 key pair the shared key key stands for: its
// seed drawn from the key's text with HKDF-SHA-256. A worker signs its
// joins with it, and the server keeps only the public half.
func sharedPair(key string) ed25519.PrivateKey {
	seed, err := hkdf.Key(sha256.New, []byte(key), nil, sharedKeyInfo, ed25519.SeedSize)
	if err != nil {
		panic(err) // only for a length HKDF can't give
	}
	return ed25519.NewKeyFromSeed(seed)
}

// encodeKey is a public key as the wire carries it: base64url.
func encodeKey(pub ed25519.PublicKey) string { return base64.RawURLEncoding.EncodeToString(pub) }

// errKey is a public key, nonce or proof that isn't one.
var errKey = errors.New("not a key, nonce or proof of the right size")

// decodeKey reads a public key from the wire.
func decodeKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errKey
	}
	return ed25519.PublicKey(b), nil
}

// decodeBytes reads n bytes from the wire (a nonce), or any number when n
// is 0 (a proof).
func decodeBytes(s string, n int) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || (n > 0 && len(b) != n) || len(b) > 128 {
		return nil, errKey
	}
	return b, nil
}

func encodeBytes(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// newNonce is nonceSize random bytes.
func newNonce() []byte {
	b := make([]byte, nonceSize)
	_, _ = rand.Read(b)
	return b
}

// sharedKeyID is what a worker with a shared key names it by when it says
// hello, so the server knows which key to prove itself with: made one way
// from the key's SHA-256 with a label of its own, so it gives away neither
// the key nor the hash the proofs are keyed with.
func sharedKeyID(hash [sha256.Size]byte) string {
	id := sha256.Sum256(append([]byte("watchmymedia worker key id\x00"), hash[:]...))
	return base64.RawURLEncoding.EncodeToString(id[:12])
}

// transcript is what a side signs, or makes its HMAC of, to prove itself:
// which side it is, both nonces, the server's public key and the
// machine's (absent for a shared key), each with its length, and what the
// side says with it. The server says what it makes of the machine
// (outcome), its ID and its version: a worker acts on a removal, an
// unknown machine or a version to update to only when the server signed
// it, over the worker's own nonce.
func transcript(side string, nonceW, nonceS []byte, server, machine ed25519.PublicKey, said ...string) []byte {
	var b bytes.Buffer
	b.WriteString("watchmymedia worker join 1\x00")
	b.WriteString(side)
	for _, part := range [][]byte{nonceW, nonceS, server, machine} {
		b.WriteByte(byte(len(part)))
		b.Write(part)
	}
	for _, s := range said {
		b.Write(binary.BigEndian.AppendUint16(nil, uint16(min(len(s), 0xffff)))) //nolint:gosec // G115: capped
		b.WriteString(s[:min(len(s), 0xffff)])
	}
	return b.Bytes()
}

// What the server says of the machine in a hello it signs.
const (
	outcomeHello   = "hello"
	outcomeRemoved = refusedRemoved
	outcomeUnknown = refusedUnknown
)

// serverSays is the server's side of a hello's transcript: outcome, and
// the server's ID and version.
func serverSays(nonceW, nonceS []byte, server, machine ed25519.PublicKey, outcome string, info serverInfo) []byte {
	return transcript(sideServer, nonceW, nonceS, server, machine, outcome, info.ID, info.Version)
}

// The sides of a transcript. sideBind is the worker's proof that it knows
// a shared key's SHA-256, which binds a key made before keys stood for key
// pairs to the public key in the transcript.
const (
	sideServer = "server"
	sideWorker = "worker"
	sideBind   = "bind"
	// sideAsk is a machine's ask to join, signed with its own key.
	sideAsk = "ask"
)

// bindProof is a worker's proof, over a hello, that it knows the SHA-256
// of the shared key whose key pair's public half is public: an HMAC keyed
// with the SHA-256, over both nonces, the server's public key and public,
// so that public can't be swapped for another in transit.
func bindProof(hash [sha256.Size]byte, nonceW, nonceS []byte, server, public ed25519.PublicKey) []byte {
	m := hmac.New(sha256.New, hash[:])
	m.Write(transcript(sideBind, nonceW, nonceS, server, public))
	return m.Sum(nil)
}
