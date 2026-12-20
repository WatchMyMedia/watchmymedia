// Package release finds, downloads and checks WatchMyMedia's Windows
// installers: for WinSparkle's feed, for a worker that installs exactly its
// server's version from the tray, and for the scheduled task that does it
// as SYSTEM for the worker's service.
package release

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"watchmymedia/windows/internal/files"
)

// The update feed and its Ed25519 public key (base64), which release builds
// set (build.sh); a development build has neither and updates nothing.
// ciSigner is an Identity, as base64 JSON, that only CI-only builds set
// (build.sh refuses it otherwise): the update test signs its installers
// with a certificate made for the run, since CI never signs as
// WatchMyMedia.
var feedURL, publicKey, ciSigner string

// signer is who must have signed an installer: Signer, or in a CI-only
// build the run's own.
func signer() Identity {
	var id Identity
	if b, err := base64.StdEncoding.DecodeString(ciSigner); ciSigner != "" && err == nil && json.Unmarshal(b, &id) == nil && id.Publisher != "" {
		return id
	}
	return Signer
}

// Feed is the update feed's address and public key, or "" in a
// development build.
func Feed() (address, key string) { return feedURL, publicKey }

// Release is a Windows installer in the release list.
type Release struct {
	Version   string // as the server says its version
	Channel   string // stable or beta, as the list says
	URL       string
	Signature string // the installer's Ed25519 signature, base64
	Length    int64
	SHA256    string // hex
	Arguments string // what the installer runs silently with
}

// Find is the release list's Windows installer of exactly version, stable
// or beta: a worker runs its server's version, betas included, and never
// another. The list is releases.json on the download site, beside the
// update feed: the feed WinSparkle reads holds stable releases only. False
// when the list has none, or only one its publisher withdrew (yanked: the
// list keeps it, and the server's own updates refuse it too).
func Find(list []byte, version string) (Release, bool, error) {
	var m struct {
		Releases []struct {
			Version string `json:"version"`
			Channel string `json:"channel"`
			Yanked  bool   `json:"yanked"`
			Assets  map[string]struct {
				URL       string `json:"url"`
				Size      int64  `json:"size"`
				SHA256    string `json:"sha256"`
				Signature string `json:"edSignature"`
			} `json:"assets"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(list, &m); err != nil {
		return Release{}, false, err
	}
	want := Bare(version)
	for _, r := range m.Releases {
		a, ok := r.Assets["windows-app-amd64"]
		if want == "" || Bare(r.Version) != want || r.Yanked || !ok || a.URL == "" || a.Signature == "" {
			continue
		}
		return Release{Version: want, Channel: r.Channel, URL: a.URL, Signature: a.Signature, Length: a.Size, SHA256: a.SHA256, Arguments: "/S"}, true, nil
	}
	return Release{}, false, nil
}

// ListURL is the release list beside the update feed: releases.json at the
// top of its site.
func ListURL(feed string) string {
	u, err := url.Parse(feed)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.ResolveReference(&url.URL{Path: "/releases.json"}).String()
}

// Check checks an installer downloaded for r against its size, its hash
// and its Ed25519 signature, with the update feed's public key (base64), as
// WinSparkle checks an update.
func (r Release) Check(installer []byte, publicKey string) error {
	key, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("the update feed's public key isn't an Ed25519 key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(r.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("the installer's signature isn't an Ed25519 signature")
	}
	if r.Length > 0 && int64(len(installer)) != r.Length {
		return fmt.Errorf("the installer is %d bytes, not the %d the release list says", len(installer), r.Length)
	}
	if sum := sha256.Sum256(installer); r.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(sum[:]), r.SHA256) {
		return errors.New("the installer isn't the one the release list names")
	}
	if !ed25519.Verify(key, installer, sig) {
		return errors.New("the installer's signature doesn't match it")
	}
	return nil
}

// version is a release's version as the feed and the file names write it,
// the form the release's tag takes and the worker program holds a server's
// version to: no leading zeros, and only alpha, beta and rc pre-releases.
var version = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$`)

// Valid: v names a release, as 3.3.0 or 3.3.0-beta.1 (a leading v aside),
// and nothing a file name or an address could be made to say more with.
func Valid(v string) bool { return version.MatchString(strings.TrimPrefix(v, "v")) }

// Bare is v as WatchMyMedia shows and compares it, 3.3.0, whether it came
// as the release's tag (v3.3.0) or not.
func Bare(v string) string { return strings.TrimPrefix(strings.TrimSpace(v), "v") }

// ErrNotReleased: the feed has no Windows installer of that version yet.
var ErrNotReleased = errors.New("not released for Windows yet")

// ErrUnsigned: what was downloaded didn't check out as WatchMyMedia's
// release, by the release list's signature, size and hash, its Windows
// signature or the version it says it installs. Get wraps it.
var ErrUnsigned = errors.New("what it downloaded wasn't signed by WatchMyMedia")

// A Fetcher gets the installer of exactly one version, as the release list
// gives it, and checks it twice: against the list's Ed25519 signature for
// that version, as WinSparkle checks an update, and by its own Authenticode
// signature, as the release's verify-installer.ps1 checks it.
type Fetcher struct {
	// List is the release list's address; Key, the update feed's public key,
	// which signs the installers.
	List, Key string
	// Client fetches; nil is http.DefaultClient.
	Client *http.Client
	// Signed checks the installer's Authenticode signature: Authenticode.
	Signed func(file string) error
	// Version reads the version the installer says it installs, from its
	// own version resource: FileVersion. Neither signature names the
	// version, so this is what ties the file to the version asked for.
	Version func(file string) (string, error)
}

// Default fetches from this build's feed.
func Default() Fetcher {
	return Fetcher{List: ListURL(feedURL), Key: publicKey, Signed: Authenticode, Version: FileVersion}
}

// Get puts version's installer in dir, checked, and returns where it is:
// one already there that passes every check is used as it is, and never
// fetched again; otherwise it is downloaded. Nothing is left in dir when a
// check fails.
func (f Fetcher) Get(ctx context.Context, v, dir string) (Release, string, error) {
	if f.Signed == nil || f.Version == nil {
		return Release{}, "", errors.New("nothing checks the installer's signature and version")
	}
	r, err := f.Listed(ctx, v)
	if err != nil {
		return r, "", err
	}
	file := filepath.Join(dir, "WatchMyMedia-"+r.Version+"-x64-setup.exe")
	if b, err := os.ReadFile(file); err == nil {
		if f.verify(r, file, b) == nil {
			return r, file, nil
		}
		_ = os.Remove(file)
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return r, "", errors.New("the release list's installer isn't on HTTPS")
	}
	limit := int64(1 << 30)
	if r.Length > 0 {
		limit = r.Length
	}
	b, err := f.get(ctx, r.URL, limit)
	if err != nil {
		return r, "", fmt.Errorf("the installer: %w", err)
	}
	if err = r.Check(b, f.Key); err != nil {
		return r, "", fmt.Errorf("%w: %w", ErrUnsigned, err)
	}
	if err = files.Replace(file, b); err == nil {
		if err = f.verify(r, file, b); err != nil {
			err = fmt.Errorf("%w: %w", ErrUnsigned, err)
		}
	}
	if err != nil {
		_ = os.Remove(file)
		return r, "", err
	}
	return r, file, nil
}

// verify checks an installer in file, b, as Get does: the release list's
// size, hash and Ed25519 signature, its Authenticode signature, and that
// it says it installs exactly r's version.
func (f Fetcher) verify(r Release, file string, b []byte) error {
	if err := r.Check(b, f.Key); err != nil {
		return err
	}
	if err := f.Signed(file); err != nil {
		return err
	}
	return SaysVersion(file, r.Version, f.Version)
}

// SaysVersion checks that the installer in file says it installs exactly
// version v, as read reads it.
func SaysVersion(file, v string, read func(string) (string, error)) error {
	got, err := read(file)
	if err != nil {
		return fmt.Errorf("the installer doesn't say which version it installs: %w", err)
	}
	if Bare(got) != Bare(v) {
		return fmt.Errorf("the installer is WatchMyMedia %s, not %s", got, v)
	}
	return nil
}

// Listed is version v's Windows installer in the release list, without
// fetching it; ErrNotReleased when the list has none.
func (f Fetcher) Listed(ctx context.Context, v string) (Release, error) {
	switch {
	case f.List == "" || f.Key == "":
		return Release{}, errors.New("a development build has no update feed")
	case !Valid(v):
		return Release{}, fmt.Errorf("%q isn't a version", v)
	}
	list, err := f.get(ctx, f.List, 4<<20)
	if err != nil {
		return Release{}, fmt.Errorf("the release list: %w", err)
	}
	r, ok, err := Find(list, v)
	switch {
	case err != nil:
		return r, fmt.Errorf("the release list: %w", err)
	case !ok:
		return r, ErrNotReleased
	}
	return r, nil
}

// get reads address, refusing more than limit bytes.
func (f Fetcher) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := cmp.Or(f.Client, http.DefaultClient).Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("it is larger than it should be")
	}
	return b, err
}
