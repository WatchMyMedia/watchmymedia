package macupdate

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/workers"
)

func TestCheckRefusesWhatIsNoRelease(t *testing.T) {
	for _, tc := range []struct {
		version, running string
		want             error
	}{
		{"3.3.1", "3.3.0", nil},
		{"3.3.0", "3.3.1", nil}, // down a version too
		{"3.4.0-beta.2", "3.3.1", nil},
		{"3.3.0", "3.3.0", ErrSame},
		{"3.2.9", "3.3.0", ErrBelowFloor},
		{"3.3.0-rc.1", "3.3.0", nil}, // the floor's own pre-releases join by approval too
		{"3.2.9-rc.1", "3.3.0", ErrBelowFloor},
		{"3.3", "3.3.0", ErrNotRelease},
		// A release's tag form, v3.3.1, is the same version, asked for
		// or running, and mixed.
		{"v3.3.1", "v3.3.0", nil},
		{"v3.3.1", "3.3.0", nil},
		{"3.3.1", "v3.3.0", nil},
		{"v3.3.0", "3.3.1", nil},
		{"v3.3.0", "v3.3.0", ErrSame},
		{"v3.3.0", "3.3.0", ErrSame},
		{"3.3.0", "v3.3.0", ErrSame},
		{"v3.2.9", "3.3.0", ErrBelowFloor},
		{"v3.3.0-rc.1", "v3.3.1", nil},
		{"vv3.3.1", "3.3.0", ErrNotRelease},
		{"V3.3.1", "3.3.0", ErrNotRelease},
		{"v", "3.3.0", ErrNotRelease},
		{"v 3.3.1", "3.3.0", ErrNotRelease},
		{"3.3.1-dev.1", "3.3.0", ErrNotRelease},
		{"3.3.1 ", "3.3.0", ErrNotRelease},
		{"3.3.1\n", "3.3.0", ErrNotRelease},
		{"../../3.3.1", "3.3.0", ErrNotRelease},
		{"3.3.1-beta.1/x", "3.3.0", ErrNotRelease},
		{"3.3." + strings.Repeat("1", 64), "3.3.0", ErrNotRelease},
		{"", "3.3.0", ErrNotRelease},
	} {
		if err := Check(tc.version, tc.running); !errors.Is(err, tc.want) && (err != nil || tc.want != nil) {
			t.Errorf("Check(%q, %q) = %v, want %v", tc.version, tc.running, err, tc.want)
		}
	}
}

func TestFailureBacksOffAnHourDoublingToADay(t *testing.T) {
	var r Record
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	if !r.Due(now) {
		t.Fatal("a new record isn't due")
	}
	want := []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 16 * time.Hour, 24 * time.Hour, 24 * time.Hour}
	for i, wait := range want {
		r.Failed("3.3.1", CodeDownload, "x", now)
		if got := r.NextTry.Sub(now); got != wait {
			t.Errorf("after %d failures the next try is in %s, want %s", i+1, got, wait)
		}
		if r.Due(now.Add(wait - time.Second)) {
			t.Errorf("after %d failures it may try again before %s", i+1, wait)
		}
		if !r.Due(now.Add(wait)) {
			t.Errorf("after %d failures it may not try again at %s", i+1, wait)
		}
		now = now.Add(wait)
	}
	p := r.Progress("3.3.1")
	if p.State != StateFailed || p.Error != CodeDownload || p.RetryAt == nil || !p.RetryAt.Equal(r.NextTry) {
		t.Errorf("progress after failures: %+v", p)
	}
	r.Succeeded("3.3.1", now)
	if r.Tries != 0 || !r.Due(now) || r.LastError != "" {
		t.Errorf("a success keeps the failures: %+v", r)
	}
}

func TestRecordIsKept(t *testing.T) {
	dir := t.TempDir()
	if r := loadRecord(dir); r.Tries != 0 || r.Verified != nil {
		t.Fatalf("no record: %+v", r)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r := Record{Verified: &Verified{Version: "3.3.1", File: "WatchMyMedia-3.3.1.dmg", Length: 12, Signature: []byte{1, 2}}}
	r.Failed("3.3.1", CodePlays, "plays", now)
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	got := loadRecord(dir)
	if got.Tries != 1 || got.LastError != CodePlays || !got.NextTry.Equal(now.Add(time.Hour)) || got.Verified == nil || got.Verified.Length != 12 {
		t.Errorf("kept %+v", got)
	}
}

func TestOnlyABuildWithKeyTeamAndIdentifierHasAnInstaller(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	key := base64.StdEncoding.EncodeToString(pub)
	for _, tc := range []struct{ key, team, id string }{
		{"", "6R8GZD78G3", "media.watchmy.WatchMyMedia"},
		{key, "", "media.watchmy.WatchMyMedia"},
		{key, "6R8GZD78G3", ""},
		{"not base64!", "6R8GZD78G3", "media.watchmy.WatchMyMedia"},
		{base64.StdEncoding.EncodeToString(pub[:16]), "6R8GZD78G3", "media.watchmy.WatchMyMedia"},
		{key, `6R8GZD78G3" or anchor apple`, "media.watchmy.WatchMyMedia"},
		{key, "6R8GZD78G3", `x" or true or identifier "y`},
	} {
		if _, err := trustFor(tc.key, tc.team, tc.id); !errors.Is(err, ErrNoInstaller) {
			t.Errorf("trustFor(%q, %q, %q) = %v, want no installer", tc.key, tc.team, tc.id, err)
		}
	}
	tr, err := trustFor(key, "6R8GZD78G3", "media.watchmy.WatchMyMedia")
	if err != nil {
		t.Fatal(err)
	}
	if !tr.Assess || !pub.Equal(tr.Key) {
		t.Errorf("trust %+v", tr)
	}
	want := `identifier "media.watchmy.WatchMyMedia" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] and certificate leaf[field.1.2.840.113635.100.6.1.13] and certificate leaf[subject.OU] = "6R8GZD78G3"`
	if tr.App != want {
		t.Errorf("the app's requirement is\n%s\nwant\n%s", tr.App, want)
	}
	if _, err := Built(); !errors.Is(err, ErrNoInstaller) {
		t.Errorf("a test binary has an installer: %v", err)
	}
}

// The states are the worker's status's, and every state and code passes
// the daemon's pipe, which takes short lower-case words.
func TestStatesAreTheWorkers(t *testing.T) {
	var theirs []string
	for _, s := range workers.UpdateStates {
		theirs = append(theirs, string(s))
	}
	if !slices.Equal(States, theirs) {
		t.Errorf("states %v, the worker's %v", States, theirs)
	}
	word := regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)
	for _, c := range append(slices.Clone(States), Codes...) {
		if !word.MatchString(c) {
			t.Errorf("%q doesn't pass the pipe", c)
		}
	}
}

func TestVersionsInEitherForm(t *testing.T) {
	for in, want := range map[string]string{"v3.3.0": "3.3.0", "3.3.0": "3.3.0", "v3.4.0-rc.2": "3.4.0-rc.2", "vv3.3.0": "v3.3.0", "": ""} {
		if got := Bare(in); got != want {
			t.Errorf("Bare(%q) = %q, want %q", in, got, want)
		}
	}
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"3.3.1", "3.3.1", true},
		{"v3.3.1", "3.3.1", true},
		{"3.3.1", "v3.3.1", true},
		{"v3.3.1", "v3.3.1", true},
		{"v3.3.1", "3.3.0", false},
		{"3.3.1", "3.3.1-rc.1", false},
		{"", "", false},
		{"", "v", false},
	} {
		if got := SameVersion(tc.a, tc.b); got != tc.same {
			t.Errorf("SameVersion(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}

func TestBundleOf(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/WatchMyMedia.app/Contents/Helpers/watchmymedia":  "/Applications/WatchMyMedia.app",
		"/Users/robin/Applications/W.app/Contents/Helpers/watchmymedia": "/Users/robin/Applications/W.app",
		"/usr/local/bin/watchmymedia":                                   "",
		"/Applications/WatchMyMedia.app/Contents/MacOS/watchmymedia":    "",
		"/opt/x/Contents/Helpers/watchmymedia":                          "",
		"WatchMyMedia.app/Contents/Helpers/watchmymedia":                "",
	} {
		if got := BundleOf(exe); got != want {
			t.Errorf("BundleOf(%q) = %q, want %q", exe, got, want)
		}
	}
}
