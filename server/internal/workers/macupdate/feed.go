package macupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

// sparkleNS is the feed's namespace for Sparkle's own elements.
const sparkleNS = "http://www.andymatuschak.org/xml-namespaces/sparkle"

// Limits on what is fetched.
const (
	maxFeed     = 4 << 20
	maxDownload = 2 << 30
	feedTime    = time.Minute
	// downloadTime is the most a download may take: 166 MB at 1 Mbit/s
	// takes 22 minutes.
	downloadTime = time.Hour
)

// Item is a release's entry in the feed.
type Item struct {
	Version string
	URL     string
	Length  int64
	// Signature is the feed's Ed25519 signature over the whole file.
	Signature []byte
	// MinimumSystem is the oldest macOS the release runs on, "" when the
	// feed doesn't say.
	MinimumSystem string
}

type feedXML struct {
	Items []itemXML `xml:"channel>item"`
}

type itemXML struct {
	// Channel is the item's Sparkle channel: "" for stable, beta for
	// pre-releases.
	Channel       string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle channel"`
	ShortVersion  string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString"`
	MinimumSystem string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle minimumSystemVersion"`
	Enclosure     struct {
		URL          string `xml:"url,attr"`
		Length       string `xml:"length,attr"`
		Signature    string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle edSignature,attr"`
		ShortVersion string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString,attr"`
	} `xml:"enclosure"`
}

// FindItem is version's item in feed, in the version's own channel (beta
// for a pre-release, stable for the rest), older or newer than the one
// running: a stable version in the beta channel is never taken. Its
// download must be https on host, as must anything it redirects to
// (Fetcher). An item that names another version is never taken
// for it: the version is compared exactly, betas too. A version the feed
// doesn't list is CodeNotOut, with DetailTooOld when it is older than every
// release the feed lists in its channel (pre-releases are beta's, the rest
// stable's): the feed keeps the newest ten of each.
func FindItem(feed []byte, version, host string) (Item, error) {
	var f feedXML
	if err := xml.Unmarshal(feed, &f); err != nil {
		return Item{}, fail(CodeDownload, "the feed can't be read: %w", err)
	}
	oldest := ""
	for _, it := range f.Items {
		v := it.ShortVersion
		if v == "" {
			// Older Sparkle feeds put it on the enclosure.
			v = it.Enclosure.ShortVersion
		}
		if floor.Release(v) && channelOf(v) == it.Channel && (oldest == "" || order(v, oldest) < 0) && channelOf(v) == channelOf(version) {
			oldest = v
		}
		if v != version || it.Channel != channelOf(version) {
			continue
		}
		item := Item{Version: v, URL: it.Enclosure.URL, MinimumSystem: it.MinimumSystem}
		if err := onHost(item.URL, host); err != nil {
			return Item{}, fail(CodeDownload, "the feed's download for %s: %w", version, err)
		}
		n, err := strconv.ParseInt(it.Enclosure.Length, 10, 64)
		if err != nil || n <= 0 || n > maxDownload {
			return Item{}, fail(CodeDownload, "the feed's length for %s: %q", version, it.Enclosure.Length)
		}
		item.Length = n
		sig, err := base64.StdEncoding.DecodeString(it.Enclosure.Signature)
		if err != nil || len(sig) != ed25519.SignatureSize {
			return Item{}, fail(CodeSignature, "the feed has no signature for %s", version)
		}
		item.Signature = sig
		return item, nil
	}
	if oldest != "" && floor.Release(version) && order(version, oldest) < 0 {
		return Item{}, &Error{Code: CodeNotOut, Detail: DetailTooOld,
			Err: fmt.Errorf("%s is older than %s, the oldest release of its channel the Mac feed keeps", version, oldest)}
	}
	return Item{}, fail(CodeNotOut, "the feed has no release %s for the Mac", version)
}

// channelOf is the feed's channel for a release version: beta for a
// pre-release, "" (stable) for the rest.
func channelOf(v string) string {
	if strings.Contains(v, "-") {
		return "beta"
	}
	return ""
}

// preKinds orders the kinds of pre-release.
var preKinds = []string{"alpha", "beta", "rc"}

// order compares the release versions a and b (floor.Release): by major,
// minor and patch, then a pre-release before its release, then by the
// pre-release's kind and number.
func order(a, b string) int {
	parse := func(v string) []int {
		core, pre, isPre := strings.Cut(v, "-")
		var n []int
		for part := range strings.SplitSeq(core, ".") {
			i, _ := strconv.Atoi(part)
			n = append(n, i)
		}
		if !isPre {
			return append(n, len(preKinds), 0)
		}
		kind, num, _ := strings.Cut(pre, ".")
		i, _ := strconv.Atoi(num)
		return append(n, slices.Index(preKinds, kind), i)
	}
	return slices.Compare(parse(a), parse(b))
}

// onHost refuses an address that isn't https on host, with no user or
// password in it.
func onHost(raw, host string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return err
	case u.Scheme != "https":
		return fmt.Errorf("%q isn't https", raw)
	case u.Host != host || u.User != nil:
		return fmt.Errorf("%q isn't on %s", raw, host)
	case u.Path == "" || u.Path == "/":
		return fmt.Errorf("%q names no file", raw)
	}
	return nil
}

// Fetcher fetches the feed and downloads from Host alone.
type Fetcher struct {
	FeedURL, Host string
	Client        *http.Client
}

// maxRedirects is the most redirects a fetch follows, all on Host.
const maxRedirects = 5

// NewFetcher is the release build's fetcher: FeedURL, Host and the
// system's trusted certificates, with no proxy from the environment.
func NewFetcher() *Fetcher {
	return newFetcher(FeedURL, Host, nil)
}

// newFetcher fetches from host, trusting roots (nil: the system's).
// Redirects are followed only on host and only over https.
func newFetcher(feed, host string, roots *tls.Config) *Fetcher {
	tlsConf := &tls.Config{MinVersion: tls.VersionTLS12}
	if roots != nil {
		tlsConf = roots.Clone()
		tlsConf.MinVersion = tls.VersionTLS12
	}
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		// No proxy: nothing in the environment routes the installer's
		// requests.
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSClientConfig:       tlsConf,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: time.Minute,
		ForceAttemptHTTP2:     true,
	}
	client := &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		// via holds the requests made: the first and each redirect so far.
		if len(via) > maxRedirects {
			return errors.New("too many redirects")
		}
		return onHost(req.URL.String(), host)
	}}
	return &Fetcher{FeedURL: feed, Host: host, Client: client}
}

// Feed fetches the feed.
func (f *Fetcher) Feed(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, feedTime)
	defer cancel()
	res, err := f.get(ctx, f.FeedURL)
	if err != nil {
		return nil, fail(CodeDownload, "the feed: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxFeed+1))
	switch {
	case err != nil:
		return nil, fail(CodeDownload, "the feed: %w", err)
	case len(b) > maxFeed:
		return nil, fail(CodeDownload, "the feed is longer than %d bytes", maxFeed)
	}
	return b, nil
}

func (f *Fetcher) get(ctx context.Context, raw string) (*http.Response, error) {
	if err := onHost(raw, f.Host); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	res, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("%s answered %s", raw, res.Status)
	}
	return res, nil
}

// Download fetches item into path, made new (anything already at path, a
// link included, is removed, never followed), and stops at item.Length: a
// file longer or shorter than the feed says is removed and refused. Its
// signature is not checked here (Verify).
func (f *Fetcher) Download(ctx context.Context, item Item, path string) error {
	ctx, cancel := context.WithTimeout(ctx, downloadTime)
	defer cancel()
	if err := removeFile(path); err != nil {
		return fail(CodeFailed, "the download's file: %w", err)
	}
	out, err := createNew(path)
	if err != nil {
		return fail(CodeFailed, "the download's file: %w", err)
	}
	ok := false
	defer func() {
		_ = out.Close()
		if !ok {
			_ = os.Remove(path)
		}
	}()
	res, err := f.get(ctx, item.URL)
	if err != nil {
		return fail(CodeDownload, "%s: %w", filepath.Base(path), err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.ContentLength >= 0 && res.ContentLength != item.Length {
		return fail(CodeDownload, "%s is %d bytes, not the %d the feed says", item.URL, res.ContentLength, item.Length)
	}
	n, err := io.Copy(out, io.LimitReader(res.Body, item.Length+1))
	switch {
	case err != nil:
		return fail(CodeDownload, "%s: %w", item.URL, err)
	case n > item.Length:
		return fail(CodeDownload, "%s is longer than the %d bytes the feed says", item.URL, item.Length)
	case n < item.Length:
		return fail(CodeDownload, "%s gave %d bytes, not the %d the feed says", item.URL, n, item.Length)
	}
	if err := errors.Join(out.Sync(), out.Close()); err != nil {
		return fail(CodeFailed, "the download's file: %w", err)
	}
	ok = true
	return nil
}

// Verify checks that the file at path, of length bytes, is the one key
// signed with sig: Ed25519 over the whole file, as the feed signs it.
func Verify(path string, length int64, sig []byte, key ed25519.PublicKey) error {
	if len(key) != ed25519.PublicKeySize {
		return ErrNoInstaller
	}
	b, release, err := mapFile(path, length)
	if err != nil {
		return fail(CodeSignature, "%s: %w", filepath.Base(path), err)
	}
	defer release()
	if !ed25519.Verify(key, b, sig) {
		return fail(CodeSignature, "%s isn't the file the feed's key signed", filepath.Base(path))
	}
	return nil
}
