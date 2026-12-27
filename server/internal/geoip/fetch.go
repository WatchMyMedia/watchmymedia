package geoip

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/httpx"
	"watchmymedia/server/internal/integrations/apiclient"
	"watchmymedia/server/internal/replace"
)

const (
	// checkEvery is how often a newer database is asked for. DB-IP's
	// change once a month and MaxMind's a few times a week.
	checkEvery = 24 * time.Hour
	// lookEvery is how often the job looks whether that is due: a timer
	// stops while the computer sleeps, so one of a day could ring days late.
	lookEvery = time.Hour
	// answerWithin is how long a small request may take.
	answerWithin = 30 * time.Second
	// listMost bounds DB-IP's list and a checksum, and databaseMost a
	// database, packed or not: the largest today is 125 MB.
	listMost     = 1 << 20
	databaseMost = 1 << 30
	// spare is what a new database must leave free on the disk, which is
	// often the one that plays are converted on.
	spare = 500 * megabyte
	// megabyte is a million bytes, as disks and downloads are sold and as
	// the documentation counts these.
	megabyte = 1_000_000
	// slowest is the slowest connection a download is waited for on, in
	// bytes a second.
	slowest = 16 << 10
)

// Failure is why a check or a fetch failed. Error is in words for the person
// reading Settings, and Unwrap its cause, for the log.
type Failure struct {
	words string
	cause error
}

func (f *Failure) Error() string { return f.words }
func (f *Failure) Unwrap() error { return f.cause }

func failed(cause error, format string, args ...any) error {
	return &Failure{words: fmt.Sprintf(format, args...), cause: cause}
}

// What more than one thing can go wrong with: each is worded once.
func unreached(err error, who string) error { return failed(err, "could not reach %s", who) }
func oversized(err error, who string) error {
	return failed(err, "the download from %s is larger than it should be", who)
}
func wrongSum(who string) error {
	return failed(nil, "the download from %s is not the file it should be: its checksum is wrong", who)
}
func notOne(err error, who string) error {
	return failed(err, "the download from %s is not a database this server can read", who)
}
func badList(err error, who string) error {
	return failed(err, "the list of databases at %s could not be read", who)
}

// Run keeps the databases new until ctx ends: it asks for newer ones as soon
// as there are none, once a day, and when it is told to (FetchNow and the
// settings).
func (s *Service) Run(ctx context.Context) {
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	for {
		if s.due() {
			s.check(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-look.C:
		}
	}
}

func (s *Service) due() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.on && (s.asked || s.dueLocked())
}

// dueLocked is whether a day has passed since the last check, or there was
// none, or what it left in place is gone, or has reached its time: the check
// then renews it, or deletes it. mu is held.
func (s *Service) dueLocked() bool {
	since := s.now().Sub(s.CheckedAt)
	return since < 0 || since >= checkEvery || s.Error == "" && (s.using == nil || s.using.provider == nil) || slices.ContainsFunc(s.Files, s.expired)
}

// check asks the source for newer databases and fetches them. Whatever goes
// wrong, the ones in place stay.
func (s *Service) check(ctx context.Context) {
	s.work.Lock()
	defer s.work.Unlock()
	during, stop := context.WithCancel(ctx)
	defer stop()
	s.mu.Lock()
	if !s.on || s.changing {
		s.mu.Unlock()
		return
	}
	s.asked, s.stop = true, stop
	source, a := s.sourceLocked(), s.account
	s.mu.Unlock()

	err := os.MkdirAll(s.opts.Dir, 0o755)
	switch {
	case err != nil:
		err = unsaved(err)
	case source == SourceMaxMind:
		err = s.fetchMaxMind(during, a)
		// DB-IP's answer until a whole set of MaxMind's is in, however long
		// that takes, and are kept new for as long.
		if err != nil && s.Lookup().Source == SourceDBIP {
			if stale := s.fetchDBIP(during); stale != nil && during.Err() == nil {
				s.logFailure(SourceDBIP, stale)
			}
		}
	default:
		err = s.fetchDBIP(during)
	}
	ended := during.Err() != nil

	s.mu.Lock()
	s.stop = nil
	if ended { // the server is stopping, or the settings changed
		s.mu.Unlock()
		return
	}
	s.asked, s.CheckedAt, s.Error = false, s.now(), ""
	if err != nil {
		s.Error = err.Error()
	}
	s.mu.Unlock()
	if err != nil {
		s.logFailure(source, err)
	}
	if err := s.settle(ctx); err != nil && ctx.Err() == nil {
		s.opts.Log.Warn("could not put the databases of where addresses are in order", "err", err)
	}
}

func (s *Service) logFailure(source string, err error) {
	s.opts.Log.Warn("could not fetch the databases of where addresses are", "source", source, "err", err, "cause", errors.Unwrap(err))
}

// have is the file of a kind in place from a source; the zero file when
// there is none.
func (s *Service) have(source, kind string) file {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if f := s.find(source, kind); f != nil {
		return *f
	}
	return file{}
}

// confirm notes that a source says its file of a kind is still the newest.
func (s *Service) confirm(source, kind string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.find(source, kind); f != nil {
		f.Current = s.now()
	}
}

// DB-IP's databases, from the copy on downloads.watchmy.media: a list, and
// the files it names beside it.

// list is that list. What else is in it is for people.
type list struct {
	Version int      `json:"version"`
	Files   []listed `json:"files"`
}

type listed struct {
	Kind string `json:"kind"`
	// Name, Size and SHA256 are the packed file's.
	Name           string `json:"name"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	UnpackedSize   int64  `json:"unpackedSize"`
	UnpackedSHA256 string `json:"unpackedSha256"`
}

var (
	plainName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)
	checksum  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// usable reports whether what the list says of a file can be gone by.
func (l listed) usable() bool {
	return plainName.MatchString(l.Name) && !strings.Contains(l.Name, "..") &&
		l.Size > 0 && l.Size <= databaseMost && l.UnpackedSize > 0 && l.UnpackedSize <= databaseMost &&
		checksum.MatchString(l.SHA256) && checksum.MatchString(l.UnpackedSHA256)
}

func (s *Service) fetchDBIP(ctx context.Context) error {
	base := strings.TrimRight(s.opts.URL, "/")
	where := base
	if u, err := url.Parse(base); err == nil {
		where = u.Host
	}
	// Never another host than the one configured.
	client := &http.Client{CheckRedirect: apiclient.SameHost}
	ask := func(ctx context.Context, name string) (*http.Response, error) {
		req, err := s.request(ctx, http.MethodGet, base+"/"+name)
		if err != nil {
			return nil, err
		}
		res, err := client.Do(req)
		return answer(where, res, err)
	}

	var l list
	body, err := small(ctx, func(ctx context.Context) (*http.Response, error) { return ask(ctx, "index.json") })
	if err != nil {
		return said(err, where)
	}
	err = json.Unmarshal(body, &l)
	switch {
	case l.Version > 1: // whatever else in it has changed its kind
		return failed(err, "the list of databases at %s is a newer kind than this server can read: update the server", where)
	case err != nil, l.Version < 1:
		return badList(err, where)
	}
	for _, kind := range kinds {
		i := slices.IndexFunc(l.Files, func(f listed) bool { return f.Kind == kind })
		if i < 0 || !l.Files[i].usable() {
			return badList(nil, where)
		}
		f := l.Files[i]
		if s.have(SourceDBIP, kind).Packed == f.SHA256 {
			s.confirm(SourceDBIP, kind)
			continue
		}
		if err := s.room(f.UnpackedSize); err != nil {
			return err
		}
		d, err := s.download(ctx, where, f.Size, func(ctx context.Context) (*http.Response, error) { return ask(ctx, f.Name) })
		if err != nil {
			return said(err, where)
		}
		err = s.keep(ctx, d, file{Source: SourceDBIP, Kind: kind, Packed: f.SHA256}, f.SHA256, f.UnpackedSHA256,
			func(r io.Reader) (io.Reader, int64, error) { return r, f.UnpackedSize, nil })
		if err != nil {
			return err
		}
	}
	return nil
}

// MaxMind's databases, from MaxMind.

const maxMind = "MaxMind"

// maxMindEditions are MaxMind's names for the two.
var maxMindEditions = map[string]string{kindTown: "GeoLite2-City", kindProvider: "GeoLite2-ASN"}

// maxMindClient follows MaxMind to where it keeps its files, on another
// host, without taking the sign-in there.
var maxMindClient = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	first := via[0].URL
	switch {
	case len(via) >= 10:
		return errors.New("stopped after 10 redirects")
	case first.Scheme == "https" && req.URL.Scheme != "https":
		return errors.New("redirected from https to http")
	case req.Method == http.MethodHead && req.Response.Header.Get("Last-Modified") != "":
		return http.ErrUseLastResponse // it has said what was asked
	case req.URL.Host != first.Host:
		req.Header.Del("Authorization")
	}
	return nil
}}

func (s *Service) askMaxMind(ctx context.Context, a account, method, kind, suffix string) (*http.Response, error) {
	req, err := s.request(ctx, method, strings.TrimRight(s.opts.MaxMindURL, "/")+"/"+maxMindEditions[kind]+"/download?suffix="+suffix)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(a.id, a.key)
	res, err := maxMindClient.Do(req)
	if err == nil && res.Request.URL.Host == req.URL.Host {
		switch {
		case res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden:
			_ = res.Body.Close()
			return nil, ErrRefused
		case res.StatusCode/100 == 3: // the redirect there was no need to follow
			return res, nil
		}
	}
	return answer(maxMind, res, err)
}

// maxMindModified is when MaxMind last changed its database of a kind, which
// asking for doesn't count among an account's downloads. It is how a sign-in
// is tried too.
func (s *Service) maxMindModified(ctx context.Context, a account, kind string) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	res, err := s.askMaxMind(ctx, a, http.MethodHead, kind, "tar.gz")
	if err != nil {
		return time.Time{}, said(err, maxMind)
	}
	_ = res.Body.Close()
	at, err := http.ParseTime(res.Header.Get("Last-Modified"))
	if err != nil {
		return time.Time{}, failed(err, "MaxMind did not say how new its database is")
	}
	return at.UTC(), nil
}

func (s *Service) fetchMaxMind(ctx context.Context, a account) error {
	for _, kind := range kinds {
		modified, err := s.maxMindModified(ctx, a, kind)
		if err != nil {
			return err
		}
		if have := s.have(SourceMaxMind, kind); have.Name != "" && !modified.After(have.Modified) {
			s.confirm(SourceMaxMind, kind)
			continue
		}
		body, err := small(ctx, func(ctx context.Context) (*http.Response, error) {
			return s.askMaxMind(ctx, a, http.MethodGet, kind, "tar.gz.sha256")
		})
		if err != nil {
			return said(err, maxMind)
		}
		// As sha256sum writes it, the checksum and then the file's name.
		sum, _, _ := strings.Cut(strings.TrimSpace(string(body)), " ")
		if !checksum.MatchString(sum) {
			return failed(nil, "MaxMind's checksum for its database could not be read")
		}
		d, err := s.download(ctx, maxMind, databaseMost, func(ctx context.Context) (*http.Response, error) {
			return s.askMaxMind(ctx, a, http.MethodGet, kind, "tar.gz")
		})
		if err != nil {
			return said(err, maxMind)
		}
		err = s.keep(ctx, d, file{Source: SourceMaxMind, Kind: kind, Modified: modified}, sum, "", func(r io.Reader) (io.Reader, int64, error) {
			// One database in a folder named for its date.
			for t := tar.NewReader(r); ; {
				h, err := t.Next()
				if err != nil {
					return nil, 0, err
				}
				if h.Typeflag == tar.TypeReg && strings.HasSuffix(h.Name, ".mmdb") {
					return t, h.Size, s.room(h.Size)
				}
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// What fetching from either has in common.

func (s *Service) request(ctx context.Context, method, at string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, at, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WatchMyMedia/"+s.opts.Version)
	req.Header.Set("Accept-Encoding", "identity") // the file's own bytes, which its checksum is of
	return req, nil
}

// answer passes on a reply that is a success, and words any other.
func answer(who string, res *http.Response, err error) (*http.Response, error) {
	if err != nil {
		return nil, httpx.Redact(err) // MaxMind's files are at addresses signed for the moment
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	_ = res.Body.Close()
	status := strings.TrimSpace(fmt.Sprintf("%d %s", res.StatusCode, http.StatusText(res.StatusCode)))
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, failed(ErrWait, "%s allows no more downloads for now (%s)", who, status)
	}
	return nil, failed(nil, "%s answered %s", who, status)
}

// said is an error in words: as it is when it has them, and otherwise that
// who couldn't be reached.
func said(err error, who string) error {
	if _, ok := errors.AsType[*Failure](err); ok || errors.Is(err, ErrRefused) {
		return err
	}
	return unreached(err, who)
}

// small reads a small reply whole.
func small(ctx context.Context, ask func(context.Context) (*http.Response, error)) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	res, err := ask(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	return httpx.ReadLimited(res.Body, listMost)
}

// parcel is a download as it comes in, counted and summed. A slow one is
// waited for, but not one that goes silent, or that never gets done.
type parcel struct {
	who  string
	body io.ReadCloser
	end  context.CancelFunc
	// Each ends the download when it rings: quiet after silence, and late at
	// until, when all of it should have come.
	quiet, late *time.Timer
	silence     time.Duration
	until       time.Time
	sum         hash.Hash
	size, most  int64
}

// within is how long a download of size bytes may take.
func (s *Service) within(size int64) time.Duration {
	return s.least + time.Duration(size/slowest)*time.Second
}

func (s *Service) download(ctx context.Context, who string, most int64, ask func(context.Context) (*http.Response, error)) (*parcel, error) {
	ctx, end := context.WithCancel(ctx)
	quiet := time.AfterFunc(s.silence, end)
	res, err := ask(ctx) //nolint:bodyclose // The parcel's Close closes it.
	quiet.Stop()
	if err != nil {
		end()
		return nil, err
	}
	size := most
	if res.ContentLength > 0 {
		size = min(size, res.ContentLength)
	}
	within := s.within(size)
	until := time.Now().Add(within)
	return &parcel{who: who, body: res.Body, end: end, quiet: quiet, late: time.AfterFunc(within, end), silence: s.silence, until: until,
		sum: sha256.New(), most: most}, nil
}

func (p *parcel) Read(b []byte) (int, error) {
	p.quiet.Reset(p.silence)
	n, err := p.body.Read(b)
	p.quiet.Stop()
	p.sum.Write(b[:n])
	if p.size += int64(n); p.size > p.most {
		return 0, httpx.ErrTooLarge
	}
	return n, err
}

func (p *parcel) Close() {
	p.late.Stop()
	p.end()
	_ = p.body.Close()
}

// check reads what is left of the download and holds all of it to its
// checksum.
func (p *parcel) check(sum string) error {
	_, err := io.Copy(io.Discard, p)
	switch {
	case errors.Is(err, httpx.ErrTooLarge):
		return oversized(err, p.who)
	case err != nil && !time.Now().Before(p.until):
		return failed(err, "the download from %s took too long", p.who)
	case err != nil:
		return failed(err, "the download from %s was cut short", p.who)
	case hex.EncodeToString(p.sum.Sum(nil)) != sum:
		return wrongSum(p.who)
	}
	return nil
}

// room reports that there isn't room for a database of size bytes.
func (s *Service) room(size int64) error {
	free, err := s.opts.Free(s.opts.Dir)
	if err != nil {
		return nil //nolint:nilerr // A disk that doesn't say may have room: writing finds out.
	}
	if need := uint64(size) + spare; free < need { //nolint:gosec // G115: neither a list's sizes nor a tar's are negative
		return failed(nil, "not enough free space where the server keeps its data: %d MB needed, %d MB free", (need+megabyte-1)/megabyte, free/megabyte)
	}
	return nil
}

// unsaved words an error of the disk's, without the folder it names.
func unsaved(err error) error {
	why := err
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		why = pe.Err
	}
	return failed(err, "the database could not be saved: %v", why)
}

// keep unpacks a download into the folder and, once all of it is what it
// should be, puts it in place of the one of its kind. in finds the database
// in what was packed, and its size. packed is the download's checksum, and
// unpacked the database's, or "" when only that of the download is known.
func (s *Service) keep(ctx context.Context, d *parcel, f file, packed, unpacked string, in func(io.Reader) (io.Reader, int64, error)) error {
	defer d.Close()
	tmp, err := os.CreateTemp(s.opts.Dir, "*.tmp")
	if err != nil {
		return unsaved(err)
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	sum := sha256.New()
	err = func() error {
		gz, err := gzip.NewReader(d)
		if err != nil {
			return err
		}
		r, size, err := in(gz)
		if err != nil {
			return err
		}
		f.Size, err = httpx.CopyLimited(io.MultiWriter(tmp, sum), r, min(size, databaseMost))
		return err
	}()
	if full, ok := errors.AsType[*Failure](err); ok {
		return full
	}
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return unsaved(pe)
	}
	// What came is judged before what unpacking made of it, which fails
	// for whatever is wrong with that.
	bad, got := d.check(packed), hex.EncodeToString(sum.Sum(nil))
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case bad != nil:
		return bad
	case errors.Is(err, httpx.ErrTooLarge):
		return oversized(err, d.who)
	case err != nil:
		return notOne(err, d.who)
	case unpacked != "" && got != unpacked:
		return wrongSum(d.who)
	}
	// On the disk before it has its name, or a power cut could leave less of
	// it under a name that says it is whole.
	if err := errors.Join(s.flush(tmp), tmp.Close()); err != nil {
		return unsaved(err)
	}
	f.Name = f.Source + "-" + f.Kind + "-" + got + ".mmdb"
	return s.install(ctx, tmp.Name(), d.who, f)
}

// install puts a checked download in place of the one of its kind and
// source.
func (s *Service) install(ctx context.Context, tmp, who string, f file) error {
	db, src, err := openPath(tmp, f.Kind)
	if err != nil {
		return notOne(err, who)
	}
	_ = src.Close()
	path := filepath.Join(s.opts.Dir, f.Name)
	if _, err := os.Stat(path); err != nil { // else the one in place was published again
		if err := os.Rename(tmp, path); err != nil {
			return unsaved(err)
		}
		replace.SyncFolder(s.opts.Dir)
	}
	f.Current = s.now()
	s.mu.Lock()
	s.Files = append(slices.DeleteFunc(s.Files, func(o file) bool { return o.Source == f.Source && o.Kind == f.Kind }), f)
	s.Error = "" // what the check before failed for is over
	s.mu.Unlock()
	s.opts.Log.Info("fetched a database of where addresses are", "source", f.Source, "database", f.Kind, "built", db.built, "bytes", f.Size)
	if err := s.settle(ctx); err != nil {
		return unsaved(err)
	}
	return nil
}
