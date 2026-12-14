package restorekey_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"watchmymedia/server/internal/restorekey"
	"watchmymedia/server/internal/restorekey/restorekeytest"
)

func parse(t *testing.T, k *restorekeytest.Key) restorekey.Key {
	t.Helper()
	spki, alg := k.PublicKey(t)
	der, err := base64.RawURLEncoding.DecodeString(spki)
	if err != nil {
		t.Fatal(err)
	}
	key, err := restorekey.ParseKey(der, alg)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func assertion(t *testing.T, reply map[string]any) restorekey.Assertion {
	t.Helper()
	b, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	a, err := restorekey.ParseAssertion(b)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestParseKey(t *testing.T) {
	der := func(pub any) []byte {
		b, err := x509.MarshalPKIXPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	ed, _, _ := ed25519.GenerateKey(rand.Reader)
	rsa1024, _ := rsa.GenerateKey(rand.Reader, 1024) //nolint:gosec // G403: the short key is what the test refuses.
	rsa2048, _ := rsa.GenerateKey(rand.Reader, 2048)
	for _, c := range []struct {
		name string
		der  []byte
		alg  int
		ok   bool
	}{
		{"P-256 ES256", der(&p256.PublicKey), restorekey.ES256, true},
		{"P-256 named EdDSA", der(&p256.PublicKey), restorekey.EdDSA, false},
		{"P-384", der(&p384.PublicKey), restorekey.ES256, false},
		{"Ed25519", der(ed), restorekey.EdDSA, true},
		{"RSA 2048", der(&rsa2048.PublicKey), restorekey.RS256, true},
		{"RSA 1024", der(&rsa1024.PublicKey), restorekey.RS256, false},
		{"not a key", []byte("not a key"), restorekey.ES256, false},
	} {
		_, err := restorekey.ParseKey(c.der, c.alg)
		if (err == nil) != c.ok {
			t.Errorf("%s: err %v, want ok %v", c.name, err, c.ok)
		}
		if err != nil && !errors.Is(err, restorekey.ErrKey) {
			t.Errorf("%s: %v is not ErrKey", c.name, err)
		}
	}
}

func TestAndroidOrigin(t *testing.T) {
	for origin, want := range map[string]bool{
		restorekeytest.AppOrigin:            true,
		restorekeytest.AppOrigin + "=":      true,
		"android:apk-key-hash:short":        false,
		"https://media.example.com":         false,
		"ios:bundle-id:media.watchmy.app":   false,
		restorekeytest.AppOrigin[1:]:        false,
		restorekey.AndroidOriginPrefix + "": false,
	} {
		if got := restorekey.AndroidOrigin(origin); got != want {
			t.Errorf("AndroidOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}

func TestVerify(t *testing.T) {
	k := restorekeytest.New(t)
	key := parse(t, k)
	challenge := []byte("a challenge of thirty-two bytes!")
	const rp = "4f1c2a9e0b7d4c3a"

	signed, err := assertion(t, k.Sign(t, challenge, rp)).Verify(key, restorekey.Expect{Challenge: challenge, RPID: rp})
	if err != nil {
		t.Fatalf("enrolment: %v", err)
	}
	if signed.Origin != restorekeytest.AppOrigin || signed.SignCount != 0 {
		t.Fatalf("signed %+v", signed)
	}
	if _, err := assertion(t, k.Sign(t, challenge, rp)).Verify(key, restorekey.Expect{Challenge: challenge, RPID: rp, Origin: restorekeytest.AppOrigin}); err != nil {
		t.Fatalf("sign-in: %v", err)
	}

	k.Counter, k.Step = 7, 1
	if s, err := assertion(t, k.Sign(t, challenge, rp)).Verify(key, restorekey.Expect{Challenge: challenge, RPID: rp}); err != nil || s.SignCount != 7 {
		t.Fatalf("counter: %+v %v", s, err)
	}

	other := restorekeytest.New(t)
	browser := restorekeytest.New(t)
	browser.Origin = "https://media.example.com"
	debug := restorekeytest.New(t)
	debug.Origin = restorekeytest.Origin("another certificate")

	refuse := []struct {
		name  string
		reply map[string]any
		key   restorekey.Key
		want  restorekey.Expect
	}{
		{"another challenge", k.Sign(t, []byte("another challenge"), rp), key, restorekey.Expect{Challenge: challenge, RPID: rp}},
		{"no challenge expected", k.Sign(t, challenge, rp), key, restorekey.Expect{RPID: rp}},
		{"another relying party", k.Sign(t, challenge, "media.example.com"), key, restorekey.Expect{Challenge: challenge, RPID: rp}},
		{"another key's signature", other.Sign(t, challenge, rp), key, restorekey.Expect{Challenge: challenge, RPID: rp}},
		{"a browser's origin at enrolment", browser.Sign(t, challenge, rp), parse(t, browser), restorekey.Expect{Challenge: challenge, RPID: rp}},
		{"another app's origin at sign-in", debug.Sign(t, challenge, rp), parse(t, debug), restorekey.Expect{Challenge: challenge, RPID: rp, Origin: restorekeytest.AppOrigin}},
	}
	for _, c := range refuse {
		_, err := assertion(t, c.reply).Verify(c.key, c.want)
		if !errors.Is(err, restorekey.ErrRejected) {
			t.Errorf("%s: %v, want ErrRejected", c.name, err)
		}
	}

	tampered := k.Sign(t, challenge, rp)
	resp := tampered["response"].(map[string]any)
	cd, _ := base64.RawURLEncoding.DecodeString(resp["clientDataJSON"].(string))
	var m map[string]any
	_ = json.Unmarshal(cd, &m)
	m["crossOrigin"] = true
	cd, _ = json.Marshal(m)
	resp["clientDataJSON"] = base64.RawURLEncoding.EncodeToString(cd)
	if _, err := assertion(t, tampered).Verify(key, restorekey.Expect{Challenge: challenge, RPID: rp}); !errors.Is(err, restorekey.ErrRejected) {
		t.Errorf("cross-origin: %v", err)
	}

	for _, bad := range []string{`{}`, `{"type":"public-key","rawId":"AA","response":{}}`, `not json`} {
		if _, err := restorekey.ParseAssertion([]byte(bad)); !errors.Is(err, restorekey.ErrRejected) {
			t.Errorf("ParseAssertion(%s): %v", bad, err)
		}
	}
}
