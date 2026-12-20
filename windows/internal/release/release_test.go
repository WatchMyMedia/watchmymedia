package release

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// list is a release list, as releases.json has it, with a Windows
// installer for each version given, at base, signed for installer.
func list(base string, priv ed25519.PrivateKey, installer []byte, versions ...string) string {
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, installer))
	sum := sha256.Sum256(installer)
	type asset struct {
		URL       string `json:"url"`
		Size      int    `json:"size"`
		SHA256    string `json:"sha256"`
		Signature string `json:"edSignature,omitempty"`
	}
	type rel struct {
		Version string           `json:"version"`
		Channel string           `json:"channel"`
		Assets  map[string]asset `json:"assets"`
	}
	m := struct {
		Schema   int   `json:"schema"`
		Releases []rel `json:"releases"`
	}{Schema: 1}
	for _, v := range versions {
		channel := "stable"
		if strings.Contains(v, "-") {
			channel = "beta"
		}
		m.Releases = append(m.Releases, rel{v, channel, map[string]asset{
			"windows-app-amd64": {base + "/windows/WatchMyMedia-" + v + "-x64-setup.exe", len(installer), hex.EncodeToString(sum[:]), sig},
			"macos":             {URL: base + "/WatchMyMedia-" + v + ".dmg", Size: 1},
		}})
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func TestTheListGivesExactlyTheVersionAsked(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(pub)
	installer := []byte("an installer")
	l := []byte(list("https://downloads.example.com", priv, installer, "3.4.0", "3.3.1-beta.1", "3.3.1"))
	// A beta; not the newest, nor the release after it.
	r, ok, err := Find(l, "3.3.1-beta.1")
	if err != nil || !ok || r.URL != "https://downloads.example.com/windows/WatchMyMedia-3.3.1-beta.1-x64-setup.exe" || r.Arguments != "/S" || r.Length != 12 || r.SHA256 == "" {
		t.Fatalf("%+v %v %v", r, ok, err)
	}
	if err := r.Check(installer, key); err != nil {
		t.Errorf("a signed installer: %v", err)
	}
	if r.Check([]byte("another one!"), key) == nil || r.Check(installer[:5], key) == nil {
		t.Error("took an installer its signature isn't for")
	}
	if other, _, _ := ed25519.GenerateKey(nil); r.Check(installer, base64.StdEncoding.EncodeToString(other)) == nil {
		t.Error("took a signature by another key")
	}
	if r, ok, _ := Find(l, "v3.3.1"); !ok || r.Version != "3.3.1" {
		t.Errorf("%+v %v", r, ok)
	}
	// Nothing for Windows, a beta that isn't its release, nothing newer or
	// older.
	l2 := strings.Replace(string(l), `"windows-app-amd64"`, `"windows-portable"`, 1)
	if _, ok, _ := Find([]byte(l2), "3.4.0"); ok {
		t.Error("took another asset")
	}
	for _, v := range []string{"3.3.0", "3.4.0-beta.1", "3.3.1-beta", "", "development"} {
		if r, ok, err := Find(l, v); ok || err != nil {
			t.Errorf("%q: %+v %v", v, r, err)
		}
	}
	// One its publisher withdrew stays in the list, marked, and is never
	// installed.
	yanked := strings.Replace(string(l), `"version":"3.3.1","channel":"stable"`, `"version":"3.3.1","channel":"stable","yanked":true`, 1)
	if yanked == string(l) {
		t.Fatal("the test list isn't written as expected")
	}
	if r, ok, err := Find([]byte(yanked), "3.3.1"); ok || err != nil {
		t.Errorf("found a withdrawn release: %+v %v", r, err)
	}
	if r, _, _ := Find(l, "3.3.1"); r.Channel != "stable" {
		t.Errorf("channel %q", r.Channel)
	}
	// The list's size and hash are checked too, apart from the signature.
	if r, _, _ := Find(l, "3.3.1"); r.Check(installer, key) != nil {
		t.Fatal("the release itself")
	} else {
		longer, other := r, r
		longer.Length++
		sum := sha256.Sum256([]byte("another installer"))
		other.SHA256 = hex.EncodeToString(sum[:])
		if longer.Check(installer, key) == nil || other.Check(installer, key) == nil {
			t.Error("took an installer of another size or hash than the list's")
		}
	}
	// An entry with no address or no signature is none.
	for _, field := range []string{"url", "edSignature"} {
		var m map[string]any
		if err := json.Unmarshal(l, &m); err != nil {
			t.Fatal(err)
		}
		for _, r := range m["releases"].([]any) {
			if r := r.(map[string]any); r["version"] == "3.3.1" {
				r["assets"].(map[string]any)["windows-app-amd64"].(map[string]any)[field] = ""
			}
		}
		broken, _ := json.Marshal(m)
		if r, ok, err := Find(broken, "3.3.1"); ok || err != nil {
			t.Errorf("found one with no %s: %+v %v", field, r, err)
		}
	}
	if _, _, err := Find([]byte("not a list"), "3.3.0"); err == nil {
		t.Error("read a list from nothing")
	}
	if got := ListURL("https://downloads.watchmy.media/windows/appcast.xml"); got != "https://downloads.watchmy.media/releases.json" {
		t.Errorf("the list beside the feed: %q", got)
	}
}

func TestOnlyAVersionMakesAFileName(t *testing.T) {
	for v, want := range map[string]bool{"3.3.0": true, "v3.3.0": true, "3.3.0-beta.1": true, "10.0.12-rc.2": true, "3.4.0-alpha.0": true, "0.5.9": true,
		"": false, "3.3": false, "development": false, "3.3.0/../../x": false, "3.3.0-": false, "3.3.0-beta..1": false, "3.3.0 ": false,
		// As the worker program holds a server's version, and the tag script a release's.
		"03.3.0": false, "3.03.0": false, "3.3.00": false, "10.0.12-rc2": false, "3.3.0-dev.1": false, "3.3.0-beta.01": false, "3.3.0-beta": false} {
		if Valid(v) != want {
			t.Errorf("%q: %v", v, !want)
		}
	}
}

// served is a release list and an installer signed for it, over HTTPS.
type served struct {
	fetcher   Fetcher
	installer []byte
	key       ed25519.PrivateKey
	list      string
	srv       *httptest.Server
	// fetched counts the installer's downloads; also serves the beta's
	// installer as 3.3.1's, as a feed could.
	fetched int
	also    bool
}

func serve(t *testing.T) *served {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &served{installer: []byte("WatchMyMedia 3.3.1-beta.1's installer"), key: priv}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases.json":
			_, _ = w.Write([]byte(s.list))
		case "/windows/WatchMyMedia-3.3.1-beta.1-x64-setup.exe":
			s.fetched++
			_, _ = w.Write(s.installer)
		case "/windows/WatchMyMedia-3.3.1-x64-setup.exe":
			if !s.also {
				http.NotFound(w, r)
				return
			}
			s.fetched++
			_, _ = w.Write(s.installer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	s.list = list(s.srv.URL, priv, s.installer, "3.3.1", "3.3.1-beta.1")
	s.fetcher = Fetcher{List: s.srv.URL + "/releases.json", Key: base64.StdEncoding.EncodeToString(pub), Client: s.srv.Client(),
		Signed: func(file string) error {
			if b, _ := os.ReadFile(file); string(b) != string(s.installer) {
				return errors.New("checked another file")
			}
			return nil
		},
		// The installer says its version as "WatchMyMedia <v>'s installer".
		Version: func(file string) (string, error) {
			b, err := os.ReadFile(file)
			v, _, _ := strings.Cut(strings.TrimPrefix(string(b), "WatchMyMedia "), "'s")
			return v, err
		}}
	return s
}

// Neither signature says which version an installer is: one signed for a
// version served as another's passes both, and only what the installer
// says of itself refuses it.
func TestAnInstallerMustSayItIsTheVersionAsked(t *testing.T) {
	s := serve(t)
	s.also = true
	dir := t.TempDir()
	_, _, err := s.fetcher.Get(context.Background(), "3.3.1", dir)
	if err == nil || !strings.Contains(err.Error(), "is WatchMyMedia 3.3.1-beta.1, not 3.3.1") {
		t.Errorf("took 3.3.1-beta.1's installer as 3.3.1's: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	s.fetcher.Version = nil
	if _, _, err := s.fetcher.Get(context.Background(), "3.3.1-beta.1", t.TempDir()); err == nil {
		t.Error("fetched with nothing to read the installer's version")
	}
}

// An installer already checked is used again, never fetched again; one
// that no longer passes is fetched afresh.
func TestACheckedInstallerIsNeverFetchedAgain(t *testing.T) {
	ctx := context.Background()
	s := serve(t)
	dir := t.TempDir()
	_, file, err := s.fetcher.Get(ctx, "3.3.1-beta.1", dir)
	if err != nil || s.fetched != 1 {
		t.Fatalf("%v, fetched %d", err, s.fetched)
	}
	if _, again, err := s.fetcher.Get(ctx, "3.3.1-beta.1", dir); err != nil || again != file || s.fetched != 1 {
		t.Errorf("fetched it again: %d times, %v", s.fetched, err)
	}
	if err := os.WriteFile(file, []byte("changed since"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.fetcher.Get(ctx, "3.3.1-beta.1", dir); err != nil || s.fetched != 2 {
		t.Errorf("a changed installer wasn't fetched afresh: %d times, %v", s.fetched, err)
	}
	if b, _ := os.ReadFile(file); string(b) != string(s.installer) {
		t.Errorf("kept %q", b)
	}
}

func TestAnInstallerIsFetchedOnlyWhenBothSignaturesAreRight(t *testing.T) {
	ctx := context.Background()
	s := serve(t)

	// The right version, signed by the feed and by WatchMyMedia.
	dir := t.TempDir()
	r, file, err := s.fetcher.Get(ctx, "v3.3.1-beta.1", dir)
	if err != nil || r.Version != "3.3.1-beta.1" || file != filepath.Join(dir, "WatchMyMedia-3.3.1-beta.1-x64-setup.exe") {
		t.Fatalf("%+v %q %v", r, file, err)
	}
	if b, _ := os.ReadFile(file); string(b) != string(s.installer) {
		t.Errorf("kept %q", b)
	}

	empty := func(t *testing.T, dir string) {
		t.Helper()
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("left %v", left)
		}
	}
	// Signed by someone else: Authenticode refuses it, and nothing stays.
	wrong := s.fetcher
	wrong.Signed = func(string) error {
		return errors.New("its signature isn't WatchMyMedia's: subject is CN=Someone Else")
	}
	dir = t.TempDir()
	if _, _, err := wrong.Get(ctx, "3.3.1-beta.1", dir); !errors.Is(err, ErrUnsigned) || !strings.Contains(err.Error(), "Someone Else") {
		t.Errorf("took another signer's installer: %v", err)
	}
	empty(t, dir)

	// Another file where the version's installer should be: the list's
	// signature for that version refuses it before anything is written.
	s.installer = []byte("WatchMyMedia 3.2.0's installer")
	dir = t.TempDir()
	if _, _, err := s.fetcher.Get(ctx, "3.3.1-beta.1", dir); !errors.Is(err, ErrUnsigned) {
		t.Errorf("took an installer the feed didn't sign for that version: %v", err)
	}
	empty(t, dir)
	s.installer = []byte("WatchMyMedia 3.3.1-beta.1's installer")

	// A version the list doesn't have yet, and one whose installer isn't
	// where it says.
	if _, _, err := s.fetcher.Get(ctx, "3.3.2", t.TempDir()); !errors.Is(err, ErrNotReleased) {
		t.Errorf("a version not out: %v", err)
	}
	if _, _, err := s.fetcher.Get(ctx, "3.3.1", t.TempDir()); err == nil || errors.Is(err, ErrUnsigned) {
		t.Errorf("took an installer that isn't there, or called it unsigned: %v", err)
	}

	// Not HTTPS, and nothing that names a release.
	s.list = strings.ReplaceAll(s.list, "https://", "http://")
	if _, _, err := s.fetcher.Get(ctx, "3.3.1-beta.1", t.TempDir()); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Errorf("fetched over HTTP: %v", err)
	}
	if _, _, err := s.fetcher.Get(ctx, `..\..\Windows`, t.TempDir()); err == nil {
		t.Error("took a path for a version")
	}
	if _, _, err := (Fetcher{}).Get(ctx, "3.3.1", t.TempDir()); err == nil {
		t.Error("a development build fetched")
	}

	// No network.
	s.srv.Close()
	if _, _, err := s.fetcher.Get(ctx, "3.3.1-beta.1", t.TempDir()); err == nil || errors.Is(err, ErrNotReleased) {
		t.Errorf("with no network: %v", err)
	}
}

func TestTheSignerIsTheOneSigningIdentityNames(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "signing-identity.json"))
	if err != nil {
		t.Fatal(err)
	}
	var id Identity
	if err := json.Unmarshal(b, &id); err != nil || id != Signer {
		t.Errorf("signing-identity.json says %+v, this %+v: %v", id, Signer, err)
	}
}

// certificate makes a certificate with the subject's names, in order, one
// set of them per name, and these extended key usages.
func certificate(t *testing.T, subject [][]pkix.AttributeTypeAndValue, usages ...string) *x509.Certificate {
	t.Helper()
	var rdns pkix.RDNSequence
	for _, set := range subject {
		rdns = append(rdns, pkix.RelativeDistinguishedNameSET(set))
	}
	raw, err := asn1.Marshal(rdns)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), RawSubject: raw, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour)}
	for _, u := range usages {
		if u == "1.3.6.1.5.5.7.3.3" {
			tmpl.ExtKeyUsage = append(tmpl.ExtKeyUsage, x509.ExtKeyUsageCodeSigning)
			continue
		}
		var oid asn1.ObjectIdentifier
		for _, part := range strings.Split(u, ".") {
			n := 0
			for _, c := range part {
				n = n*10 + int(c-'0')
			}
			oid = append(oid, n)
		}
		tmpl.UnknownExtKeyUsage = append(tmpl.UnknownExtKeyUsage, oid)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The same cases as signing-test.ps1's, for the same checks.
func TestOnlyThePublishersCodeSigningCertificateIsTheSigner(t *testing.T) {
	cn := func(v string) pkix.AttributeTypeAndValue {
		return pkix.AttributeTypeAndValue{Type: asn1.ObjectIdentifier{2, 5, 4, 3}, Value: v}
	}
	o := func(v string) pkix.AttributeTypeAndValue {
		return pkix.AttributeTypeAndValue{Type: asn1.ObjectIdentifier{2, 5, 4, 10}, Value: v}
	}
	c := func(v string) pkix.AttributeTypeAndValue {
		return pkix.AttributeTypeAndValue{Type: asn1.ObjectIdentifier{2, 5, 4, 6}, Value: v}
	}
	one := func(names ...pkix.AttributeTypeAndValue) [][]pkix.AttributeTypeAndValue {
		var s [][]pkix.AttributeTypeAndValue
		for _, n := range names {
			s = append(s, []pkix.AttributeTypeAndValue{n})
		}
		return s
	}
	pub, eku, signing := Signer.Publisher, Signer.IdentityEKU, "1.3.6.1.5.5.7.3.3"
	for i, k := range []struct {
		subject [][]pkix.AttributeTypeAndValue
		usages  []string
		want    string
	}{
		{one(cn(pub), o(pub), c("US")), []string{signing, eku}, ""},
		{one(o(pub), cn(pub)), []string{eku, signing}, ""},
		{one(cn(pub), o("Someone Else LLC"), c("US")), []string{signing, eku}, "subject is"},
		{one(cn("Someone Else LLC"), o(pub), c("US")), []string{signing, eku}, "subject is"},
		{one(cn(pub), c("US")), []string{signing, eku}, "subject is"},
		{one(cn(strings.ToLower(pub)), o(strings.ToLower(pub))), []string{signing, eku}, "subject is"},
		{one(cn(pub), cn(pub), o(pub)), []string{signing, eku}, "subject is"},
		{[][]pkix.AttributeTypeAndValue{{cn(pub), o(pub)}}, []string{signing, eku}, "subject is"},
		{one(cn(pub), o(pub)), []string{signing}, "certificate is not from this identity validation"},
		{one(cn(pub), o(pub)), []string{signing, "1.3.6.1.4.1.311.97.1.0"}, "certificate is not from this identity validation"},
		{one(cn(pub), o(pub)), []string{signing, eku + ".1"}, "certificate is not from this identity validation"},
		{one(cn(pub), o(pub)), []string{eku}, "certificate is not for code signing"},
		{one(cn(pub), o(pub)), nil, "certificate is not for code signing"},
	} {
		got := Signer.mismatch(certificate(t, k.subject, k.usages...))
		if k.want == "" && got != "" || !strings.HasPrefix(got, k.want) {
			t.Errorf("case %d: %q, not %q", i, got, k.want)
		}
	}
	if Signer.mismatch(nil) != "no signer certificate" {
		t.Error("a signature with no certificate")
	}
}

func TestASignatureIsWatchMyMediasOnlyUnderItsRootAndTimestamped(t *testing.T) {
	pub := Signer.Publisher
	leaf := certificate(t, [][]pkix.AttributeTypeAndValue{{{Type: asn1.ObjectIdentifier{2, 5, 4, 3}, Value: pub}}, {{Type: asn1.ObjectIdentifier{2, 5, 4, 10}, Value: pub}}},
		"1.3.6.1.5.5.7.3.3", Signer.IdentityEKU)
	root := certificate(t, [][]pkix.AttributeTypeAndValue{{{Type: asn1.ObjectIdentifier{2, 5, 4, 3}, Value: "A root"}}})
	id := Signer
	id.RootThumbprint = strings.ToLower(Thumbprint(root))
	if err := id.Check(Signature{Signer: leaf, Root: root, Timestamped: true}); err != nil {
		t.Errorf("the publisher's: %v", err)
	}
	for want, s := range map[string]Signature{
		"pinned Microsoft root": {Signer: leaf, Root: leaf, Timestamped: true},
		"not timestamped":       {Signer: leaf, Root: root},
		"no signer":             {Root: root, Timestamped: true},
	} {
		if err := id.Check(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if err := Signer.Check(Signature{Signer: leaf, Root: root, Timestamped: true}); err == nil {
		t.Error("took a root that isn't Microsoft's")
	}
}
