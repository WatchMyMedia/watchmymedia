// Command updatefeed is the update test's release list, in CI only: it
// makes an Ed25519 key and a TLS certificate for 127.0.0.1 (init), then
// serves releases.json, listing and signing every installer in a folder,
// and the installers, over HTTPS (serve). Builds for the test take the key
// and the address init prints; the runner trusts the certificate for the
// run. Nothing here is WatchMyMedia's own feed or key.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

func main() {
	if len(os.Args) < 3 {
		log.Fatal("usage: updatefeed init <dir> | serve <dir> <installers>")
	}
	var err error
	switch os.Args[1] {
	case "init":
		var f Feed
		if f, err = initFeed(os.Args[2]); err == nil {
			err = json.NewEncoder(os.Stdout).Encode(f)
		}
	case "serve":
		if len(os.Args) < 4 {
			log.Fatal("usage: updatefeed serve <dir> <installers>")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		err = serve(ctx, os.Args[2], os.Args[3])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}

// Feed is what a build for the test takes: SPARKLE_PUBLIC_KEY and
// WINDOWS_UPDATE_FEED_URL.
type Feed struct {
	PublicKey string `json:"publicKey"`
	FeedURL   string `json:"feedURL"`
	Port      int    `json:"port"`
}

func initFeed(dir string) (Feed, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Feed{}, err
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Feed{}, err
	}
	// A port free now, for the address the builds compile in.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Feed{}, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	f := Feed{PublicKey: base64.StdEncoding.EncodeToString(pub), FeedURL: "https://127.0.0.1:" + strconv.Itoa(port) + "/appcast.xml", Port: port}
	tlsKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Feed{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "WatchMyMedia update test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &tlsKey.PublicKey, tlsKey)
	if err != nil {
		return Feed{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(tlsKey)
	if err != nil {
		return Feed{}, err
	}
	b, _ := json.Marshal(f)
	for name, data := range map[string][]byte{
		"feed.key":    []byte(base64.StdEncoding.EncodeToString(key.Seed())),
		"feed.json":   b,
		"tls.cer":     der,
		"tls.pem":     pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		"tls-key.pem": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return Feed{}, err
		}
	}
	return f, nil
}

var installerName = regexp.MustCompile(`^WatchMyMedia-([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.]+)?)-x64-setup\.exe$`)

// list is releases.json for every installer in dir, as the download site
// writes it, each signed with key.
func list(dir, base string, key ed25519.PrivateKey) ([]byte, error) {
	type asset struct {
		URL       string `json:"url"`
		Size      int64  `json:"size"`
		SHA256    string `json:"sha256"`
		Signature string `json:"edSignature"`
	}
	type entry struct {
		Version string           `json:"version"`
		Assets  map[string]asset `json:"assets"`
	}
	var m struct {
		Releases []entry `json:"releases"`
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		v := installerName.FindStringSubmatch(n.Name())
		if v == nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n.Name()))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		m.Releases = append(m.Releases, entry{Version: v[1], Assets: map[string]asset{"windows-app-amd64": {
			URL: base + "/files/" + n.Name(), Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]),
			Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, b)),
		}}})
	}
	if len(m.Releases) == 0 {
		return nil, errors.New("no installers in " + dir)
	}
	return json.MarshalIndent(m, "", "  ")
}

func serve(ctx context.Context, dir, installers string) error {
	var f Feed
	b, err := os.ReadFile(filepath.Join(dir, "feed.json"))
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		return err
	}
	seed, err := os.ReadFile(filepath.Join(dir, "feed.key"))
	if err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(string(seed))
	if err != nil || len(raw) != ed25519.SeedSize {
		return errors.New("feed.key isn't an Ed25519 seed")
	}
	key := ed25519.NewKeyFromSeed(raw)
	base := "https://127.0.0.1:" + strconv.Itoa(f.Port)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /releases.json", func(w http.ResponseWriter, r *http.Request) {
		// Read anew each time: the test changes the folder between runs.
		b, err := list(installers, base, key)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	})
	// The feed WinSparkle reads in a tray the test opens: no release in it,
	// as the worker's updates come from the list alone.
	mux.HandleFunc("GET /appcast.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel><title>WatchMyMedia</title></channel></rss>`))
	})
	mux.HandleFunc("GET /files/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !installerName.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(installers, name))
	})
	srv := &http.Server{Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(f.Port)), ReadHeaderTimeout: 10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.Printf("%s %s", r.Method, r.URL.Path)
			mux.ServeHTTP(w, r)
		})}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	log.Printf("serving %s from %s", base, installers)
	err = srv.ListenAndServeTLS(filepath.Join(dir, "tls.pem"), filepath.Join(dir, "tls-key.pem"))
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
