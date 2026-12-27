package geoiptest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Seen is a request one of the servers here got.
type Seen struct {
	Host, Method, Path, Query string
	Header                    http.Header
}

func (s Seen) String() string { return s.Method + " " + s.Path }

// log keeps the requests to one server or two.
type log struct {
	mu   sync.Mutex
	seen []Seen
	// overrides is what a test has a path answered with instead.
	overrides map[string]http.HandlerFunc
}

// Seen is every request so far.
func (l *log) Seen() []Seen {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.seen)
}

// Forget starts the requests over.
func (l *log) Forget() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen = nil
}

// Answer has a path answered by h from now on; nil has it answered as before.
func (l *log) Answer(path string, h http.HandlerFunc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.overrides == nil {
		l.overrides = map[string]http.HandlerFunc{}
	}
	l.overrides[path] = h
}

func (l *log) wrap(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		l.seen = append(l.seen, Seen{Host: r.Host, Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone()})
		h := l.overrides[r.URL.Path]
		l.mu.Unlock()
		if h == nil {
			h = next
		}
		h(w, r)
	})
}

// Status answers with a status and nothing else.
func Status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

// Bytes answers with b.
func Bytes(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(b) }
}

// CutShort answers with half of b under a header that promises all of it.
func CutShort(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = w.Write(b[:len(b)/2])
	}
}

// Sum is b's SHA-256 checksum as the lists write it.
func Sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Pack is b as a .gz file.
func Pack(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

// Mirror stands in for the folder DB-IP's databases are fetched from. Its
// address has a path, as the real one's does.
type Mirror struct {
	log
	URL   string
	mu    sync.Mutex
	files map[string][]byte
}

// List is the mirror's list as it is published, with the files it names.
type List struct {
	Version     int    `json:"version"`
	Month       string `json:"month"`
	Source      string `json:"source"`
	License     string `json:"license"`
	Attribution string `json:"attribution"`
	Files       []File `json:"files"`
}

// File is one of the files a List names.
type File struct {
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Size           int    `json:"size"`
	SHA256         string `json:"sha256"`
	UnpackedSize   int    `json:"unpackedSize"`
	UnpackedSHA256 string `json:"unpackedSha256"`
}

// NewMirror starts a mirror with nothing in it.
func NewMirror(t testing.TB) *Mirror {
	m := &Mirror{files: map[string][]byte{}}
	srv := httptest.NewServer(m.wrap(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		b, ok := m.files[r.URL.Path]
		m.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	m.URL = srv.URL + "/geo"
	return m
}

// Publish puts a month's databases on the mirror in place of the last, and
// returns the list as published. change, when not nil, changes the list
// before it is.
func (m *Mirror) Publish(month string, town, provider Database, change func(*List)) List {
	l := List{Version: 1, Month: month, Source: "dbip", License: "CC-BY-4.0", Attribution: "IP Geolocation by DB-IP"}
	files := map[string][]byte{}
	for _, d := range []struct {
		kind string
		Database
	}{{"city", town}, {"asn", provider}} {
		b := d.Bytes()
		gz := Pack(b)
		f := File{Kind: d.kind, Name: fmt.Sprintf("dbip-%s-lite-%s.mmdb.gz", d.kind, month), Size: len(gz), SHA256: Sum(gz), UnpackedSize: len(b), UnpackedSHA256: Sum(b)}
		l.Files = append(l.Files, f)
		files["/geo/"+f.Name] = gz
	}
	if change != nil {
		change(&l)
	}
	files["/geo/index.json"], _ = json.Marshal(l)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files = files
	return l
}

// File is what the mirror has at a name.
func (m *Mirror) File(name string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.files["/geo/"+name]
}

// The sign-in the stand-in for MaxMind takes.
const (
	AccountID  = "123456"
	LicenseKey = "example-license-key"
)

// MaxMind stands in for MaxMind, which sends whoever signs in to another
// host for the file itself.
type MaxMind struct {
	log
	URL string
	// Store is the other host's address.
	Store    string
	mu       sync.Mutex
	modified time.Time
	files    map[string][]byte // by edition and suffix
}

// NewMaxMind starts one with nothing to download.
func NewMaxMind(t testing.TB) *MaxMind {
	m := &MaxMind{}
	store := httptest.NewServer(m.wrap(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		b, at := m.files[r.URL.Path[len("/stored/"):]], m.modified
		m.mu.Unlock()
		if b == nil || r.URL.Query().Get("signature") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Last-Modified", at.Format(http.TimeFormat))
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(b)
		}
	}))
	t.Cleanup(store.Close)
	srv := httptest.NewServer(m.wrap(func(w http.ResponseWriter, r *http.Request) {
		if id, key, ok := r.BasicAuth(); !ok || id != AccountID || key != LicenseKey {
			http.Error(w, "Invalid license key", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, store.URL+"/stored"+r.URL.Path+"/"+r.URL.Query().Get("suffix")+"?signature=signed-for-now", http.StatusFound) //nolint:gosec // G710: to the test's own server
	}))
	t.Cleanup(srv.Close)
	m.URL, m.Store = srv.URL, store.URL
	return m
}

// Publish puts databases there, changed at a time.
func (m *MaxMind) Publish(modified time.Time, town, provider Database) {
	files := map[string][]byte{}
	for edition, d := range map[string]Database{"GeoLite2-City": town, "GeoLite2-ASN": provider} {
		packed := Tarball(edition+"_20260102/", map[string][]byte{"COPYRIGHT.txt": []byte("Made up"), edition + ".mmdb": d.Bytes(), "README.txt": []byte("Made up")})
		files[edition+"/download/tar.gz"] = packed
		files[edition+"/download/tar.gz.sha256"] = []byte(Sum(packed) + "  " + edition + "_20260102.tar.gz\n")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.modified, m.files = modified, files
}

// Tarball is a .tar.gz of files in a folder.
func Tarball(folder string, files map[string][]byte) []byte {
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	_ = w.WriteHeader(&tar.Header{Name: folder, Typeflag: tar.TypeDir, Mode: 0o755})
	for _, name := range slices.Sorted(maps.Keys(files)) {
		_ = w.WriteHeader(&tar.Header{Name: folder + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(files[name]))})
		_, _ = w.Write(files[name])
	}
	_ = w.Close()
	return Pack(out.Bytes())
}
