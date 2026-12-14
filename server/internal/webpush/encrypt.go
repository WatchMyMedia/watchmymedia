package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// recordSize is the aes128gcm record size the header states. A message is
// one record: push services take 4096 bytes of body at least (RFC 8030),
// which the header and the tag come out of.
const recordSize = 4096

// headerSize is the aes128gcm header with a P-256 key as its key id: the
// salt (16), the record size (4), the key id's length (1) and the key (65).
const headerSize = 16 + 4 + 1 + 65

// MaxPlaintext is the longest message that fits one record in the 4096
// bytes every push service accepts: the header, the AES-GCM tag (16) and
// the padding delimiter (1) come out of it.
const MaxPlaintext = recordSize - headerSize - 16 - 1

// padTo is the step messages are padded up to, so the push service, which
// sees each message's size, can't tell one title's length from another's.
const padTo = 256

// ErrTooLong refuses a message longer than MaxPlaintext.
var ErrTooLong = errors.New("webpush: message too long for one push")

// Encrypt encrypts plaintext to a browser (RFC 8291's aes128gcm), with a
// key pair and salt of its own, made for this message alone. The result
// is a push request's whole body.
func Encrypt(plaintext, uaPublic, authSecret []byte) ([]byte, error) {
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	pad := 0
	if n := len(plaintext) + 1; n%padTo != 0 {
		pad = padTo - n%padTo
	}
	pad = min(pad, MaxPlaintext-len(plaintext))
	return encrypt(plaintext, uaPublic, authSecret, salt, as, pad)
}

// encrypt is Encrypt with the server's ephemeral key, the salt and the
// padding given, as RFC 8291's example is.
func encrypt(plaintext, uaPublic, authSecret, salt []byte, as *ecdh.PrivateKey, pad int) ([]byte, error) {
	if len(plaintext) > MaxPlaintext || pad < 0 || len(plaintext)+pad > MaxPlaintext {
		return nil, ErrTooLong
	}
	ua, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, errors.New("webpush: the browser's key is not a P-256 public key")
	}
	if len(authSecret) != 16 || len(salt) != 16 {
		return nil, errors.New("webpush: the auth secret and the salt are 16 bytes")
	}
	shared, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := as.PublicKey().Bytes()

	// The key and nonce, as RFC 8291 section 3.4 sums them up.
	prkKey, err := hkdf.Extract(sha256.New, shared, authSecret)
	if err != nil {
		return nil, err
	}
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPublic...), asPublic...)
	ikm, err := hkdf.Expand(sha256.New, prkKey, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// The only record is the last: the message, the delimiter 2, and
	// zeros as padding (RFC 8188).
	record := make([]byte, len(plaintext)+1+pad)
	copy(record, plaintext)
	record[len(plaintext)] = 2

	out := make([]byte, headerSize, headerSize+len(record)+gcm.Overhead())
	copy(out, salt)
	binary.BigEndian.PutUint32(out[16:20], recordSize)
	out[20] = byte(len(asPublic))
	copy(out[21:], asPublic)
	return gcm.Seal(out, nonce, record, nil), nil
}
