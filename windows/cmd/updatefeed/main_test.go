package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"watchmymedia/windows/internal/release"
)

// The update test's list is the one the app reads: each installer found by
// its exact version and passing the feed key's check, as the real list's
// do.
func TestTheTestsListIsOneTheAppReads(t *testing.T) {
	dir, installers := t.TempDir(), t.TempDir()
	f, err := initFeed(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"3.3.0", "3.3.1"} {
		if err := os.WriteFile(filepath.Join(installers, "WatchMyMedia-"+v+"-x64-setup.exe"), []byte("installer "+v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(installers, "notes.txt"), []byte("x"), 0o600)
	seed, _ := os.ReadFile(filepath.Join(dir, "feed.key"))
	raw, _ := base64.StdEncoding.DecodeString(string(seed))
	b, err := list(installers, "https://127.0.0.1:1", ed25519.NewKeyFromSeed(raw))
	if err != nil {
		t.Fatal(err)
	}
	r, ok, err := release.Find(b, "3.3.1")
	if err != nil || !ok {
		t.Fatalf("%v %v: %s", ok, err, b)
	}
	if r.URL != "https://127.0.0.1:1/files/WatchMyMedia-3.3.1-x64-setup.exe" {
		t.Errorf("at %s", r.URL)
	}
	if err := r.Check([]byte("installer 3.3.1"), f.PublicKey); err != nil {
		t.Error(err)
	}
	if r.Check([]byte("installer 3.3.0"), f.PublicKey) == nil {
		t.Error("3.3.0's installer passed as 3.3.1's")
	}
	if release.ListURL(f.FeedURL) != "https://127.0.0.1:"+strconv.Itoa(f.Port)+"/releases.json" {
		t.Errorf("the feed %s", f.FeedURL)
	}
}
