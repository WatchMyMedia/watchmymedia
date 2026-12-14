package webpush

import (
	"bytes"
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/webpush/webpushtest"
)

func b64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// RFC 8291 section 5 and appendix A: the same keys, salt and secret give
// the same body, byte for byte.
func TestEncryptRFC8291Example(t *testing.T) {
	t.Parallel()
	plaintext := b64(t, "V2hlbiBJIGdyb3cgdXAsIEkgd2FudCB0byBiZSBhIHdhdGVybWVsb24")
	if string(plaintext) != "When I grow up, I want to be a watermelon" {
		t.Fatalf("plaintext = %q", plaintext)
	}
	as, err := ecdh.P256().NewPrivateKey(b64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := as.PublicKey().Bytes(), b64(t, "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIg Dll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"); !bytes.Equal(got, want) {
		t.Fatalf("as_public = %x", got)
	}
	uaPublic := b64(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcx aOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	salt := b64(t, "DGv6ra1nlYgDCS1FRnbzlw")
	authSecret := b64(t, "BTBZMqHH6r4Tts7J_aSIgg")
	got, err := encrypt(plaintext, uaPublic, authSecret, salt, as, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := b64(t, `DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml
		mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT
		pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN`)
	if !bytes.Equal(got, want) {
		t.Errorf("body\n got %s\nwant %s", base64.RawURLEncoding.EncodeToString(got), base64.RawURLEncoding.EncodeToString(want))
	}
	// The example's receiver reads it.
	ua, err := ecdh.P256().NewPrivateKey(b64(t, "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	if err != nil {
		t.Fatal(err)
	}
	if read, err := webpushtest.BrowserWith(ua, authSecret).Decrypt(got); err != nil || !bytes.Equal(read, plaintext) {
		t.Errorf("decrypted %q, %v", read, err)
	}
}

// A message is padded to the next 256 bytes, so a push service sees one
// of a few sizes, never a title's length; the browser reads it back.
func TestEncryptPadsAndRoundTrips(t *testing.T) {
	t.Parallel()
	b := webpushtest.NewBrowser()
	pub, auth, err := ParseKey(b.P256DH(), b.Auth())
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[int]bool{}
	for _, n := range []int{0, 1, 40, 254, 255, 256, 1000, MaxPlaintext} {
		msg := bytes.Repeat([]byte("x"), n)
		body, err := Encrypt(msg, pub, auth)
		if err != nil {
			t.Fatalf("%d bytes: %v", n, err)
		}
		if len(body) > 4096 {
			t.Errorf("%d bytes made a body of %d", n, len(body))
		}
		if record := len(body) - headerSize - 16; record%padTo != 0 && n != MaxPlaintext {
			t.Errorf("%d bytes made a record of %d", n, record)
		}
		sizes[len(body)] = true
		got, err := b.Decrypt(body)
		if err != nil || !bytes.Equal(got, msg) {
			t.Errorf("%d bytes came back as %d, %v", n, len(got), err)
		}
	}
	if len(sizes) > 6 {
		t.Errorf("%d sizes of body: %v", len(sizes), sizes)
	}
	if _, err := Encrypt(make([]byte, MaxPlaintext+1), pub, auth); !errors.Is(err, ErrTooLong) {
		t.Errorf("a message past the limit: %v", err)
	}
	// Two pushes of one message share nothing a push service could match.
	one, _ := Encrypt([]byte("same"), pub, auth)
	two, _ := Encrypt([]byte("same"), pub, auth)
	if bytes.Equal(one[:16], two[:16]) || bytes.Equal(one[21:86], two[21:86]) || bytes.Equal(one[86:], two[86:]) {
		t.Error("two pushes reused a salt, a key or a ciphertext")
	}
}

func TestParseKey(t *testing.T) {
	t.Parallel()
	b := webpushtest.NewBrowser()
	if _, _, err := ParseKey(b.P256DH()+"=", b.Auth()+"=="); err != nil {
		t.Errorf("padded keys: %v", err)
	}
	notOnCurve := base64.RawURLEncoding.EncodeToString(append([]byte{4}, bytes.Repeat([]byte{1}, 64)...))
	for _, c := range [][2]string{
		{"", b.Auth()}, {"not base64!", b.Auth()}, {b.Auth(), b.Auth()}, {notOnCurve, b.Auth()},
		{b.P256DH(), ""}, {b.P256DH(), b.P256DH()}, {b.P256DH(), "c2hvcnQ"},
	} {
		if _, _, err := ParseKey(c[0], c[1]); err == nil {
			t.Errorf("ParseKey(%q, %q) took them", c[0], c[1])
		}
	}
}

func TestKeysStoreAndNeverPrint(t *testing.T) {
	t.Parallel()
	k, err := NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseKeys(k.Stored())
	if err != nil || again.Public() != k.Public() || again.Stored() != k.Stored() {
		t.Fatalf("stored keys read back as %v, %v", again, err)
	}
	if pub := b64(t, k.Public()); len(pub) != 65 || pub[0] != 4 {
		t.Errorf("public key of %d bytes", len(pub))
	}
	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Info("keys", "keys", k)
	for _, s := range []string{fmt.Sprint(k), fmt.Sprintf("%v %+v %#v %s", k, k, k, k), fmt.Sprintf("%+v", *k), logged.String()} {
		if strings.Contains(s, k.Stored()) || !strings.Contains(s, k.Public()) {
			t.Errorf("printed as %q", s)
		}
	}
	for _, bad := range []string{"", "!!", base64.RawURLEncoding.EncodeToString(make([]byte, 32))} {
		if _, err := ParseKeys(bad); err == nil {
			t.Errorf("ParseKeys(%q) took it", bad)
		}
	}
}

func TestCheckEndpoint(t *testing.T) {
	t.Parallel()
	for _, e := range []string{"https://fcm.googleapis.com/fcm/send/abc:def", "https://updates.push.services.mozilla.com/wpush/v2/gAAA", "https://web.push.apple.com/QGx"} {
		if _, err := CheckEndpoint(e); err != nil {
			t.Errorf("%s: %v", e, err)
		}
	}
	for _, e := range []string{"http://push.example.com/a", "https:///a", "https://user:pw@push.example.com/a", "push.example.com/a",
		"https://push.example.com/a#x", "ftp://push.example.com/a", "https://push.example.com/" + strings.Repeat("a", MaxEndpoint), "https:opaque"} {
		if _, err := CheckEndpoint(e); err == nil {
			t.Errorf("%s was taken", e)
		}
	}
}

// Each answer a push service gives is read as what it means for the
// subscription, and every push carries a token the service can check.
func TestSendOutcomes(t *testing.T) {
	t.Parallel()
	k, err := NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	svc := webpushtest.NewPushService()
	defer svc.Close()
	svc.PublicKey = k.Public()
	svc.Answer = func(path string) (int, http.Header) {
		switch path {
		case "/push/gone":
			return http.StatusGone, nil
		case "/push/missing":
			return http.StatusNotFound, nil
		case "/push/busy":
			return http.StatusTooManyRequests, http.Header{"Retry-After": {"120"}}
		case "/push/failing":
			return http.StatusServiceUnavailable, nil
		case "/push/refused":
			return http.StatusForbidden, nil
		}
		return http.StatusCreated, nil
	}
	allowAll := func(netip.Addr) bool { return true }
	c := NewClient(k, NewHTTPClient(allowAll, svc.Client().Transport.(*http.Transport).TLSClientConfig))
	b := webpushtest.NewBrowser()
	pub, auth, _ := ParseKey(b.P256DH(), b.Auth())
	msg := Message{Body: []byte(`{"title":"New episode"}`), TTL: 24 * time.Hour, Urgency: UrgencyLow}
	for _, want := range []struct {
		name    string
		outcome Outcome
		status  int
		retry   time.Duration
	}{
		{"ok", Delivered, 201, 0}, {"gone", Gone, 410, 0}, {"missing", Gone, 404, 0}, {"busy", Busy, 429, 2 * time.Minute},
		{"failing", Busy, 503, 0}, {"refused", Refused, 403, 0},
	} {
		r, err := c.Send(t.Context(), Subscription{Endpoint: svc.Endpoint(want.name), P256DH: pub, Auth: auth}, msg)
		if err != nil || r.Outcome != want.outcome || r.Status != want.status || r.RetryAfter != want.retry {
			t.Errorf("%s: %+v, %v; want %+v", want.name, r, err, want)
		}
	}
	if errs := svc.Errors(); len(errs) > 0 {
		t.Fatalf("the push service refused pushes: %v", errs)
	}
	pushes := svc.Pushes()
	if len(pushes) != 6 {
		t.Fatalf("%d pushes", len(pushes))
	}
	p := pushes[0]
	if p.Header.Get("TTL") != "86400" || p.Header.Get("Urgency") != "low" || p.Claims.Sub != Subject {
		t.Errorf("push headers %v, claims %+v", p.Header, p.Claims)
	}
	if got, err := b.Decrypt(p.Body); err != nil || string(got) != string(msg.Body) {
		t.Errorf("the browser read %q, %v", got, err)
	}

	// As the server ships, a push service on this machine is refused before
	// anything is sent, and the error doesn't carry the endpoint's path.
	guarded := NewClient(k, NewHTTPClient(netguard.Public, nil))
	r, err := guarded.Send(t.Context(), Subscription{Endpoint: svc.Endpoint("secret-capability"), P256DH: pub, Auth: auth}, msg)
	if !errors.Is(err, netguard.ErrNotPublic) || r.Outcome != Busy || strings.Contains(err.Error(), "secret-capability") {
		t.Errorf("a push to this machine: %+v, %v", r, err)
	}
	if len(svc.Pushes()) != 6 {
		t.Error("the guarded client reached the push service")
	}
}
