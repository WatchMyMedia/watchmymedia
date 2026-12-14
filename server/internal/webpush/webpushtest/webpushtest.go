// Package webpushtest stands in for a browser and its maker's push service,
// for tests of the server's Web Push: a Browser decrypts what it is sent,
// as a browser does, and a PushService takes pushes over TLS, checks their
// VAPID token and keeps them.
package webpushtest

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// Browser is a browser's side of a subscription: its key pair and
// authentication secret.
type Browser struct {
	priv *ecdh.PrivateKey
	auth []byte
}

// NewBrowser makes a browser with new keys.
func NewBrowser() *Browser {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return &Browser{priv: priv, auth: auth}
}

// BrowserWith is a browser with the given private key and secret, as RFC
// 8291's example has.
func BrowserWith(priv *ecdh.PrivateKey, auth []byte) *Browser {
	return &Browser{priv: priv, auth: auth}
}

// P256DH and Auth are the subscription's keys as a browser gives them
// (PushSubscription.toJSON(): base64url without padding).
func (b *Browser) P256DH() string {
	return base64.RawURLEncoding.EncodeToString(b.priv.PublicKey().Bytes())
}

func (b *Browser) Auth() string { return base64.RawURLEncoding.EncodeToString(b.auth) }

// Decrypt reads an aes128gcm push body sent to this browser and returns
// the message, checking the padding as RFC 8291 requires.
func (b *Browser) Decrypt(body []byte) ([]byte, error) {
	if len(body) < 21 {
		return nil, errors.New("short header")
	}
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if idlen != 65 || len(body) < 21+idlen {
		return nil, fmt.Errorf("key id of %d bytes", idlen)
	}
	asPublic := body[21 : 21+idlen]
	ciphertext := body[21+idlen:]
	if rs < 18 || len(ciphertext) > int(rs) {
		return nil, fmt.Errorf("one record of %d bytes in a record size of %d", len(ciphertext), rs)
	}
	as, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		return nil, err
	}
	shared, err := b.priv.ECDH(as)
	if err != nil {
		return nil, err
	}
	prkKey, _ := hkdf.Extract(sha256.New, shared, b.auth)
	info := append(append([]byte("WebPush: info\x00"), b.priv.PublicKey().Bytes()...), asPublic...)
	ikm, _ := hkdf.Expand(sha256.New, prkKey, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}
	end := bytes.LastIndexFunc(plain, func(r rune) bool { return r != 0 })
	if end < 0 || plain[end] != 2 {
		return nil, errors.New("no padding delimiter 2 in the last record")
	}
	return plain[:end], nil
}

// Push is a push the PushService took.
type Push struct {
	// Path is the endpoint's path the push was posted to.
	Path string
	// Header holds TTL, Urgency, Content-Encoding and Authorization.
	Header http.Header
	Body   []byte
	// Claims are the VAPID token's, once checked.
	Claims Claims
}

// Claims are a VAPID token's claims.
type Claims struct {
	Aud string `json:"aud"`
	Exp int64  `json:"exp"`
	Sub string `json:"sub"`
}

// PushService is a push service on this machine over TLS: it checks each
// push's VAPID token against the server's public key and answers with the
// status Answer gives for its path (201 when Answer is nil).
type PushService struct {
	*httptest.Server
	// PublicKey is the server's VAPID public key, which tokens are checked
	// against; leave it empty to accept any key.
	PublicKey string
	// Answer gives the status and headers for a push to path.
	Answer func(path string) (int, http.Header)

	mu     sync.Mutex
	pushes []Push
	errs   []error
}

// NewPushService starts a push service; Close it when done.
func NewPushService() *PushService {
	p := &PushService{}
	p.Server = httptest.NewTLSServer(http.HandlerFunc(p.serve))
	return p
}

// Endpoint is a subscription's address at this push service.
func (p *PushService) Endpoint(name string) string { return p.URL + "/push/" + name }

// Pushes are the pushes taken so far that passed the checks.
func (p *PushService) Pushes() []Push {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Push(nil), p.pushes...)
}

// Errors are what was wrong with the pushes refused.
func (p *PushService) Errors() []error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]error(nil), p.errs...)
}

func (p *PushService) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	push := Push{Path: r.URL.Path, Header: r.Header.Clone(), Body: body}
	var err error
	push.Claims, err = p.check(r, len(body))
	p.mu.Lock()
	if err != nil {
		p.errs = append(p.errs, err)
	} else {
		p.pushes = append(p.pushes, push)
	}
	answer := p.Answer
	p.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	status := http.StatusCreated
	if answer != nil {
		var h http.Header
		status, h = answer(r.URL.Path)
		maps.Copy(w.Header(), h)
	}
	w.WriteHeader(status)
}

// check holds a push to what RFC 8030 and RFC 8292 ask of a sender.
func (p *PushService) check(r *http.Request, size int) (Claims, error) {
	var c Claims
	switch {
	case r.Method != http.MethodPost:
		return c, fmt.Errorf("method %s", r.Method)
	case r.Header.Get("TTL") == "":
		return c, errors.New("no TTL")
	case r.Header.Get("Content-Encoding") != "aes128gcm":
		return c, fmt.Errorf("content encoding %q", r.Header.Get("Content-Encoding"))
	case size > 4096:
		return c, fmt.Errorf("body of %d bytes", size)
	}
	t, k, ok := parseVapid(r.Header.Get("Authorization"))
	if !ok {
		return c, fmt.Errorf("authorization %q", r.Header.Get("Authorization"))
	}
	if p.PublicKey != "" && k != p.PublicKey {
		return c, errors.New("the token's key is not the server's")
	}
	parts := strings.Split(t, ".")
	if len(parts) != 3 {
		return c, errors.New("the token is not a JWT")
	}
	keyBytes, err1 := base64.RawURLEncoding.DecodeString(k)
	sig, err2 := base64.RawURLEncoding.DecodeString(parts[2])
	claims, err3 := base64.RawURLEncoding.DecodeString(parts[1])
	head, err4 := base64.RawURLEncoding.DecodeString(parts[0])
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return c, fmt.Errorf("token encoding: %w", err)
	}
	if len(sig) != 64 {
		return c, fmt.Errorf("token signature of %d bytes, not 64", len(sig))
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), keyBytes)
	if err != nil {
		return c, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return c, errors.New("the token's signature doesn't verify")
	}
	var h struct{ Typ, Alg string }
	if err := json.Unmarshal(head, &h); err != nil || h.Alg != "ES256" {
		return c, fmt.Errorf("token header %s", head)
	}
	if err := json.Unmarshal(claims, &c); err != nil {
		return c, err
	}
	if c.Aud != "https://"+r.Host {
		return c, fmt.Errorf("aud %q for host %q", c.Aud, r.Host)
	}
	if exp := time.Unix(c.Exp, 0); exp.Before(time.Now()) || exp.After(time.Now().Add(24*time.Hour)) {
		return c, fmt.Errorf("exp %v", exp)
	}
	if !strings.HasPrefix(c.Sub, "https:") && !strings.HasPrefix(c.Sub, "mailto:") {
		return c, fmt.Errorf("sub %q", c.Sub)
	}
	return c, nil
}

// parseVapid reads "vapid t=<token>, k=<key>".
func parseVapid(h string) (t, k string, ok bool) {
	rest, ok := strings.CutPrefix(h, "vapid ")
	if !ok {
		return "", "", false
	}
	for part := range strings.SplitSeq(rest, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch name {
		case "t":
			t = value
		case "k":
			k = value
		}
	}
	return t, k, t != "" && k != ""
}
