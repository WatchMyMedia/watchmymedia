package macupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// release is a release a test's feed lists.
type release struct {
	version string
	path    string // where it is served
	body    []byte // what is served
	length  int64  // what the feed says (len(body) when 0)
	sig     []byte // what the feed says (the key's signature over body when nil)
	host    string // the download's host (the feed's when "")
	minOS   string // the macOS it needs (14.0 when "")
}

// feedServer is downloads.watchmy.media for a test, over TLS.
type feedServer struct {
	*httptest.Server
	key      ed25519.PrivateKey
	mu       sync.Mutex
	releases []release
	gets     map[string]int
	handler  map[string]http.HandlerFunc
}

func newFeedServer(t *testing.T) *feedServer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	fs := &feedServer{key: key, gets: map[string]int{}, handler: map[string]http.HandlerFunc{}}
	fs.Server = httptest.NewTLSServer(http.HandlerFunc(fs.serve))
	t.Cleanup(fs.Close)
	return fs
}

func (fs *feedServer) host() string { u, _ := url.Parse(fs.URL); return u.Host }

func (fs *feedServer) public() ed25519.PublicKey { return fs.key.Public().(ed25519.PublicKey) }

// fetcher is the installer's fetcher, trusting only this server.
func (fs *feedServer) fetcher() *Fetcher {
	pool := x509.NewCertPool()
	pool.AddCert(fs.Certificate())
	return newFetcher(fs.URL+"/mac/appcast.xml", fs.host(), &tls.Config{RootCAs: pool})
}

func (fs *feedServer) add(r release) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if r.path == "" {
		r.path = "/mac/WatchMyMedia-" + r.version + ".dmg"
	}
	fs.releases = append(fs.releases, r)
}

func (fs *feedServer) count(path string) int {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.gets[path]
}

func (fs *feedServer) serve(w http.ResponseWriter, r *http.Request) {
	fs.mu.Lock()
	fs.gets[r.URL.Path]++
	h := fs.handler[r.URL.Path]
	rels := append([]release(nil), fs.releases...)
	fs.mu.Unlock()
	if h != nil {
		h(w, r)
		return
	}
	if r.URL.Path == "/mac/appcast.xml" {
		_, _ = fmt.Fprint(w, fs.feed(rels))
		return
	}
	for _, rel := range rels {
		if rel.path == r.URL.Path {
			_, _ = w.Write(rel.body)
			return
		}
	}
	http.NotFound(w, r)
}

// feed is the appcast, as Sparkle's generate_appcast writes it.
func (fs *feedServer) feed(rels []release) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" standalone="yes"?>
<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle" version="2.0"><channel><title>WatchMyMedia</title>`)
	for _, r := range rels {
		length := r.length
		if length == 0 {
			length = int64(len(r.body))
		}
		sig := r.sig
		if sig == nil {
			sig = ed25519.Sign(fs.key, r.body)
		}
		host := r.host
		if host == "" {
			host = fs.host()
		}
		minOS := r.minOS
		if minOS == "" {
			minOS = "14.0"
		}
		channel := ""
		if strings.Contains(r.version, "-") {
			channel = "<sparkle:channel>beta</sparkle:channel>"
		}
		fmt.Fprintf(&b, `<item><title>%[1]s</title>%[2]s<sparkle:version>1</sparkle:version><sparkle:shortVersionString>%[1]s</sparkle:shortVersionString><sparkle:minimumSystemVersion>%[7]s</sparkle:minimumSystemVersion><enclosure url="https://%[3]s%[4]s" length="%[5]d" type="application/octet-stream" sparkle:edSignature="%[6]s"/></item>`,
			r.version, channel, host, r.path, length, base64.StdEncoding.EncodeToString(sig), minOS)
	}
	b.WriteString(`</channel></rss>`)
	return b.String()
}

func TestFindItemTakesThatVersionAlone(t *testing.T) {
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.10", body: []byte("ten")})
	fs.add(release{version: "3.3.1-beta.1", body: []byte("beta")})
	fs.add(release{version: "3.3.2", body: []byte("two")})
	feed := []byte(fs.feed(fs.releases))
	// Another version's item is never taken for the one asked: not a
	// newer one, not its beta, not one it is a prefix of.
	if _, err := FindItem(feed, "3.3.1", fs.host()); CodeOf(err) != CodeNotOut {
		t.Errorf("3.3.1 from a feed without it: %v", err)
	}
	it, err := FindItem(feed, "3.3.1-beta.1", fs.host())
	if err != nil {
		t.Fatal(err)
	}
	if it.Version != "3.3.1-beta.1" || it.Length != 4 || !ed25519.Verify(fs.public(), []byte("beta"), it.Signature) || it.MinimumSystem != "14.0" {
		t.Errorf("the beta's item: %+v", it)
	}
	if !strings.HasSuffix(it.URL, "/mac/WatchMyMedia-3.3.1-beta.1.dmg") {
		t.Errorf("the beta's address: %s", it.URL)
	}
}

func TestFindItemRefusesADownloadOffTheHost(t *testing.T) {
	host := "downloads.watchmy.media"
	item := func(u, length, sig string) []byte {
		return fmt.Appendf(nil, `<rss xmlns:sparkle="%s"><channel><item><sparkle:shortVersionString>3.3.1</sparkle:shortVersionString><enclosure url="%s" length="%s" sparkle:edSignature="%s"/></item></channel></rss>`, sparkleNS, u, length, sig)
	}
	sig := base64.StdEncoding.EncodeToString(make([]byte, 64))
	for _, u := range []string{
		"http://downloads.watchmy.media/mac/WatchMyMedia-3.3.1.dmg",
		"https://downloads.watchmy.media.example.com/mac/x.dmg",
		"https://example.com/mac/WatchMyMedia-3.3.1.dmg",
		"https://downloads.watchmy.media:8443/mac/WatchMyMedia-3.3.1.dmg",
		"https://user:pw@downloads.watchmy.media/mac/WatchMyMedia-3.3.1.dmg",
		"file:///etc/passwd",
		"https://downloads.watchmy.media",
		"//downloads.watchmy.media/mac/x.dmg",
	} {
		if _, err := FindItem(item(u, "10", sig), "3.3.1", host); CodeOf(err) != CodeDownload {
			t.Errorf("download %s: %v", u, err)
		}
	}
	ok := "https://downloads.watchmy.media/mac/WatchMyMedia-3.3.1.dmg"
	for _, length := range []string{"0", "-1", "", "x", "99999999999999"} {
		if _, err := FindItem(item(ok, length, sig), "3.3.1", host); CodeOf(err) != CodeDownload {
			t.Errorf("length %q: %v", length, err)
		}
	}
	for _, s := range []string{"", "AAAA", "not base64"} {
		if _, err := FindItem(item(ok, "10", s), "3.3.1", host); CodeOf(err) != CodeSignature {
			t.Errorf("signature %q: %v", s, err)
		}
	}
	if _, err := FindItem(item(ok, "10", sig), "3.3.1", host); err != nil {
		t.Errorf("a good item: %v", err)
	}
}

func TestDownloadStopsAtTheFeedsLength(t *testing.T) {
	fs := newFeedServer(t)
	body := []byte("the whole image")
	fs.add(release{version: "3.3.1", body: body})
	f := fs.fetcher()
	path := filepath.Join(t.TempDir(), "x.dmg")
	ctx := context.Background()
	full := Item{Version: "3.3.1", URL: fs.URL + "/mac/WatchMyMedia-3.3.1.dmg", Length: int64(len(body))}
	for _, tc := range []struct {
		name   string
		length int64
		chunk  bool // no Content-Length: the copy's limit is what stops it
	}{
		{"longer than the feed says", int64(len(body)) - 3, false},
		{"shorter than the feed says", int64(len(body)) + 3, false},
		{"longer, sent without a length", int64(len(body)) - 3, true},
		{"shorter, sent without a length", int64(len(body)) + 3, true},
	} {
		fs.mu.Lock()
		if tc.chunk {
			fs.handler["/mac/WatchMyMedia-3.3.1.dmg"] = func(w http.ResponseWriter, _ *http.Request) {
				w.(http.Flusher).Flush()
				_, _ = w.Write(body)
			}
		} else {
			delete(fs.handler, "/mac/WatchMyMedia-3.3.1.dmg")
		}
		fs.mu.Unlock()
		it := full
		it.Length = tc.length
		if err := f.Download(ctx, it, path); CodeOf(err) != CodeDownload {
			t.Errorf("%s: %v", tc.name, err)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s: the file stays: %v", tc.name, err)
		}
	}
	if err := f.Download(ctx, full, path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != string(body) {
		t.Errorf("downloaded %q", b)
	}
}

func TestNoRedirectOffTheHost(t *testing.T) {
	fs := newFeedServer(t)
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer elsewhere.Close()
	fs.mu.Lock()
	fs.handler["/mac/appcast.xml"] = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/mac/appcast.xml", http.StatusFound)
	}
	fs.handler["/mac/plain.dmg"] = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+fs.host()+"/mac/x.dmg", http.StatusFound)
	}
	fs.handler["/mac/moved.dmg"] = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mac/x.dmg", http.StatusMovedPermanently)
	}
	fs.handler["/mac/x.dmg"] = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }
	fs.mu.Unlock()
	f := fs.fetcher()
	ctx := context.Background()
	if _, err := f.Feed(ctx); CodeOf(err) != CodeDownload || !strings.Contains(err.Error(), "isn't on") {
		t.Errorf("a feed redirected to another host: %v", err)
	}
	dir := t.TempDir()
	if err := f.Download(ctx, Item{URL: fs.URL + "/mac/plain.dmg", Length: 1}, filepath.Join(dir, "a")); CodeOf(err) != CodeDownload || !strings.Contains(err.Error(), "isn't https") {
		t.Errorf("a download redirected to http: %v", err)
	}
	if err := f.Download(ctx, Item{URL: fs.URL + "/mac/moved.dmg", Length: 1}, filepath.Join(dir, "b")); err != nil {
		t.Errorf("a redirect on the host: %v", err)
	}
	if err := f.Download(ctx, Item{URL: elsewhere.URL + "/mac/x.dmg", Length: 1}, filepath.Join(dir, "c")); CodeOf(err) != CodeDownload {
		t.Errorf("a download from another host: %v", err)
	}
	if fs.count("/mac/x.dmg") != 1 {
		t.Errorf("x.dmg fetched %d times", fs.count("/mac/x.dmg"))
	}
}

func TestVerifyRefusesAnotherSignature(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	other, otherKey, _ := ed25519.GenerateKey(rand.Reader)
	body := []byte("an image")
	path := filepath.Join(t.TempDir(), "x.dmg")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(key, body)
	if err := Verify(path, int64(len(body)), sig, pub); err != nil {
		t.Fatalf("the right signature: %v", err)
	}
	bad := append([]byte(nil), sig...)
	bad[10] ^= 1
	for name, tc := range map[string]struct {
		sig    []byte
		key    ed25519.PublicKey
		length int64
	}{
		"a changed signature":          {bad, pub, int64(len(body))},
		"another key's signature":      {ed25519.Sign(otherKey, body), pub, int64(len(body))},
		"checked with another key":     {sig, other, int64(len(body))},
		"a length other than the file": {sig, pub, int64(len(body)) + 1},
	} {
		if err := Verify(path, tc.length, tc.sig, tc.key); CodeOf(err) != CodeSignature {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := os.WriteFile(path, append(body[:len(body)-1:len(body)-1], 'X'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Verify(path, int64(len(body)), sig, pub); CodeOf(err) != CodeSignature {
		t.Errorf("a changed file: %v", err)
	}
	if err := Verify(path, int64(len(body)), sig, nil); err == nil {
		t.Error("no key")
	}
}

// Redirects on the host are followed a few times, never without end.
func TestRedirectsAreFew(t *testing.T) {
	fs := newFeedServer(t)
	fs.mu.Lock()
	fs.handler["/mac/loop.dmg"] = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mac/loop.dmg?again", http.StatusFound)
	}
	fs.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := fs.fetcher().Download(ctx, Item{URL: fs.URL + "/mac/loop.dmg", Length: 1}, filepath.Join(t.TempDir(), "x"))
	if CodeOf(err) != CodeDownload || !strings.Contains(err.Error(), "too many redirects") {
		t.Errorf("%v", err)
	}
	// The first request and five redirects; the sixth isn't followed.
	if n := fs.count("/mac/loop.dmg"); n != 1+maxRedirects || maxRedirects != 5 {
		t.Errorf("asked %d times", n)
	}
}

// Nothing in the environment routes the installer's requests: no proxy.
func TestNoProxy(t *testing.T) {
	for _, f := range []*Fetcher{NewFetcher(), newFeedServer(t).fetcher()} {
		tr, ok := f.Client.Transport.(*http.Transport)
		if !ok || tr.Proxy != nil {
			t.Errorf("the transport %T takes a proxy", f.Client.Transport)
		}
	}
}

// Only a 200 is the feed or the image, whatever the body.
func TestOnlyAnOKIsTaken(t *testing.T) {
	fs := newFeedServer(t)
	body := []byte("an image")
	fs.add(release{version: "3.3.1", body: body})
	feed := fs.feed(fs.releases)
	fs.mu.Lock()
	fs.handler["/mac/appcast.xml"] = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(feed))
	}
	fs.handler["/mac/WatchMyMedia-3.3.1.dmg"] = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(body)
	}
	fs.mu.Unlock()
	f := fs.fetcher()
	ctx := context.Background()
	if _, err := f.Feed(ctx); CodeOf(err) != CodeDownload {
		t.Errorf("a feed answered 404: %v", err)
	}
	path := filepath.Join(t.TempDir(), "x.dmg")
	if err := f.Download(ctx, Item{URL: fs.URL + "/mac/WatchMyMedia-3.3.1.dmg", Length: int64(len(body))}, path); CodeOf(err) != CodeDownload {
		t.Errorf("an image answered 500: %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("the file stays: %v", err)
	}
}

// A download that goes on past the feed's length is stopped there, not
// read to its end.
func TestAnEndlessDownloadIsCut(t *testing.T) {
	fs := newFeedServer(t)
	var sent atomic.Int64
	chunk := make([]byte, 64<<10)
	fs.mu.Lock()
	fs.handler["/mac/endless.dmg"] = func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		for sent.Load() < 256<<20 {
			n, err := w.Write(chunk)
			sent.Add(int64(n))
			if err != nil {
				return
			}
		}
	}
	fs.mu.Unlock()
	path := filepath.Join(t.TempDir(), "x.dmg")
	err := fs.fetcher().Download(context.Background(), Item{URL: fs.URL + "/mac/endless.dmg", Length: 1 << 20}, path)
	if CodeOf(err) != CodeDownload || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("%v", err)
	}
	if n := sent.Load(); n > 64<<20 {
		t.Errorf("read %d bytes of a download the feed says is 1 MiB", n)
	}
}

// A version is taken only from its own channel: a stable one never from
// the beta channel, a beta never from the stable one, as Sparkle offers
// each to the apps that follow its channel.
func TestFindItemTakesAVersionFromItsOwnChannel(t *testing.T) {
	sig := base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	feed := func(version, channel string) []byte {
		if channel != "" {
			channel = "<sparkle:channel>" + channel + "</sparkle:channel>"
		}
		return fmt.Appendf(nil, `<?xml version="1.0"?><rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle" version="2.0"><channel>
<item>%s<sparkle:shortVersionString>%s</sparkle:shortVersionString>
<enclosure url="https://downloads.watchmy.media/mac/WatchMyMedia-%[2]s.dmg" length="10" sparkle:edSignature="%s"/></item>
</channel></rss>`, channel, version, sig)
	}
	for _, tc := range []struct {
		version, channel string
		ok               bool
	}{
		{"3.3.1", "", true},
		{"3.3.1", "beta", false},
		{"3.3.1", "nightly", false},
		{"3.3.1-beta.1", "beta", true},
		{"3.3.1-beta.1", "", false},
	} {
		_, err := FindItem(feed(tc.version, tc.channel), tc.version, Host)
		if ok := err == nil; ok != tc.ok || !ok && CodeOf(err) != CodeNotOut {
			t.Errorf("%s in channel %q: %v", tc.version, tc.channel, err)
		}
	}
}

// The feed's server must show a certificate the system trusts (or, in
// tests, the one given): one it doesn't is refused before anything is read.
func TestTheFeedsCertificateIsChecked(t *testing.T) {
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: []byte("x")})
	// (Every httptest server shows the same certificate: none is trusted.)
	for name, roots := range map[string]*tls.Config{"the system's": nil, "no": {RootCAs: x509.NewCertPool()}} {
		f := newFetcher(fs.URL+"/mac/appcast.xml", fs.host(), roots)
		var unknown x509.UnknownAuthorityError
		var verify *tls.CertificateVerificationError
		if _, err := f.Feed(t.Context()); CodeOf(err) != CodeDownload || !errors.As(err, &unknown) && !errors.As(err, &verify) {
			t.Errorf("trusting %s certificates: %v", name, err)
		}
	}
	if n := fs.count("/mac/appcast.xml"); n != 0 {
		t.Errorf("the feed was served %d times", n)
	}
	if _, err := fs.fetcher().Feed(t.Context()); err != nil {
		t.Errorf("trusting its own: %v", err)
	}
}

// A feed longer than maxFeed is refused, not cut and read.
func TestALongFeedIsRefused(t *testing.T) {
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: []byte("x")})
	feed := fs.feed(fs.releases)
	for _, n := range []int{maxFeed, maxFeed + 1} {
		fs.mu.Lock()
		fs.handler["/mac/appcast.xml"] = func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, feed+strings.Repeat(" ", n-len(feed)))
		}
		fs.mu.Unlock()
		b, err := fs.fetcher().Feed(t.Context())
		switch {
		case n == maxFeed && (err != nil || len(b) != maxFeed):
			t.Errorf("a feed of %d bytes: %d, %v", n, len(b), err)
		case n > maxFeed && (CodeOf(err) != CodeDownload || !strings.Contains(err.Error(), "longer than")):
			t.Errorf("a feed of %d bytes: %v", n, err)
		}
	}
	// One that never ends is read no further than the limit.
	fs.mu.Lock()
	fs.handler["/mac/appcast.xml"] = func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat(" ", 64<<10))
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}
	fs.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := fs.fetcher().Feed(ctx); CodeOf(err) != CodeDownload || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("a feed that never ends: %v", err)
	}
}

// A version is too old only by the releases of its own channel: a stable
// version listed in another channel, which Sparkle offers no stable app,
// doesn't make an older stable one merely not out.
func TestTooOldCountsOnlyTheChannelsOwnReleases(t *testing.T) {
	sig := base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	item := func(version, channel string) string {
		if channel != "" {
			channel = "<sparkle:channel>" + channel + "</sparkle:channel>"
		}
		return fmt.Sprintf(`<item>%s<sparkle:shortVersionString>%s</sparkle:shortVersionString>
<enclosure url="https://downloads.watchmy.media/mac/WatchMyMedia-%[2]s.dmg" length="10" sparkle:edSignature="%s"/></item>`, channel, version, sig)
	}
	feed := `<?xml version="1.0"?><rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle" version="2.0"><channel>` +
		item("3.3.5", "") + item("3.3.6", "") + item("3.3.1", "beta") + `</channel></rss>`
	_, err := FindItem([]byte(feed), "3.3.2", Host)
	if CodeOf(err) != CodeNotOut || DetailOf(err) != DetailTooOld {
		t.Errorf("3.3.2, older than the stable channel's 3.3.5: %v (%s)", err, DetailOf(err))
	}
}
