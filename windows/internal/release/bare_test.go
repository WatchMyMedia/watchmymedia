package release

import (
	"crypto/ed25519"
	"errors"
	"testing"
)

// A release's tag is v3.3.0, and the feed, the installer and the server may
// write either form: each is compared bare.
func TestBothFormsOfAVersionAreOne(t *testing.T) {
	for v, want := range map[string]string{"v3.3.0": "3.3.0", "3.3.0": "3.3.0", " v3.4.0-beta.1\n": "3.4.0-beta.1", "development": "development", "": ""} {
		if got := Bare(v); got != want {
			t.Errorf("Bare(%q) = %q, not %q", v, got, want)
		}
	}
	_, priv, _ := ed25519.GenerateKey(nil)
	l := []byte(list("https://downloads.example.com", priv, []byte("an installer"), "v3.3.1", "3.3.0"))
	for _, c := range []struct{ asked, found string }{{"3.3.1", "3.3.1"}, {"v3.3.1", "3.3.1"}, {"v3.3.0", "3.3.0"}, {"3.3.0", "3.3.0"}} {
		if r, ok, err := Find(l, c.asked); err != nil || !ok || r.Version != c.found {
			t.Errorf("asked for %s, found %+v %v %v", c.asked, r, ok, err)
		}
	}
	says := func(v string) func(string) (string, error) { return func(string) (string, error) { return v, nil } }
	for _, c := range [][2]string{{"3.3.1", "v3.3.1"}, {"v3.3.1", "3.3.1"}, {"v3.3.1", "v3.3.1"}} {
		if err := SaysVersion("setup.exe", c[1], says(c[0])); err != nil {
			t.Errorf("an installer saying %s refused as %s: %v", c[0], c[1], err)
		}
	}
	if err := SaysVersion("setup.exe", "v3.3.1", says("3.3.10")); err == nil {
		t.Error("took 3.3.10 as 3.3.1")
	}
	if err := SaysVersion("setup.exe", "3.3.1", func(string) (string, error) { return "", errors.New("no resource") }); err == nil {
		t.Error("took an installer that says nothing")
	}
}
