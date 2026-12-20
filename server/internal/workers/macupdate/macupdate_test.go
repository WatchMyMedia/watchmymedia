package macupdate

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
		// No release has a number with a leading zero.
		{"03.3.1", "3.3.0", ErrNotRelease},
		{"3.03.1", "3.3.0", ErrNotRelease},
		{"3.3.01", "3.3.0", ErrNotRelease},
		{"3.4.0-beta.01", "3.3.0", ErrNotRelease},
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
	if !r.NextTry("3.3.1", now).IsZero() {
		t.Fatal("a new record isn't due")
	}
	want := []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 16 * time.Hour, 24 * time.Hour, 24 * time.Hour}
	for i, wait := range want {
		r.Failed("3.3.1", CodeDownload, "", "x", now)
		if got := r.NextTry("3.3.1", now).Sub(now); got != wait {
			t.Errorf("after %d failures the next try is in %s, want %s", i+1, got, wait)
		}
		now = now.Add(wait)
	}
	p := r.Progress("3.3.1", now)
	if p.State != StateFailed || p.Error != CodeDownload || p.RetryAt == nil || !p.RetryAt.Equal(r.NextTry("3.3.1", now)) {
		t.Errorf("progress after failures: %+v", p)
	}
	if p := r.Progress("3.3.2", now); p.State != "" || p.Error != "" || p.RetryAt != nil {
		t.Errorf("another version is told 3.3.1's failure: %+v", p)
	}
	// An install that succeeds keeps the failures, which back off a
	// release whose program says another version; seen running, the
	// version has none.
	r.Succeeded("3.3.1", now)
	if tr := r.try("3.3.1"); tr == nil || tr.Tries != 7 {
		t.Errorf("an install forgot the failures: %+v", r)
	}
	if !r.Runs("3.3.1") || len(r.Tries) != 0 || !r.NextTry("3.3.1", now.Add(time.Hour)).IsZero() || r.Runs("3.3.1") {
		t.Errorf("running keeps the failures: %+v", r)
	}
}

// Each version backs off on its own, and only the newest few are kept.
func TestEachVersionBacksOffOnItsOwn(t *testing.T) {
	var r Record
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r.Failed("3.3.1", CodeDownload, "", "x", now)
	r.Failed("3.3.1", CodeDownload, "", "x", now.Add(time.Hour))
	r.Failed("3.3.2", CodeNotOut, DetailTooOld, "y", now.Add(time.Hour))
	if got := r.NextTry("3.3.1", now); !got.Equal(now.Add(3 * time.Hour)) {
		t.Errorf("3.3.1 at %s", got)
	}
	if got := r.NextTry("3.3.2", now); !got.Equal(now.Add(2 * time.Hour)) {
		t.Errorf("3.3.2 at %s", got)
	}
	if p := r.Progress("3.3.2", now); p.Error != CodeNotOut || p.Detail != DetailTooOld {
		t.Errorf("3.3.2 told %+v", p)
	}
	for i := range 6 {
		r.Failed(fmt.Sprintf("3.4.%d", i), CodeFailed, "", "z", now.Add(time.Duration(2+i)*time.Hour))
	}
	if len(r.Tries) != keepTries || r.try("3.4.5") == nil || r.try("3.3.1") != nil {
		t.Errorf("kept %+v", r.Tries)
	}
}

// A time to try again more than a day ahead, written while the clock was
// wrong, holds nothing up.
func TestAFarNextTryIsNoWait(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r := Record{Tries: []Try{{Version: "3.3.1", Tries: 1, Code: CodeDownload, NextTry: now.Add(mostWait + time.Second)}}}
	if got := r.NextTry("3.3.1", now); !got.IsZero() {
		t.Errorf("a day and a second ahead waits until %s", got)
	}
	r.Tries[0].NextTry = now.Add(mostWait)
	if got := r.NextTry("3.3.1", now); !got.Equal(now.Add(mostWait)) {
		t.Errorf("a day ahead waits until %s", got)
	}
	if p := (&Record{Tries: []Try{{Version: "3.3.1", Code: CodeDownload, NextTry: now.Add(10 * 365 * mostWait)}}}).Progress("3.3.1", now); p.RetryAt == nil || !p.RetryAt.Equal(now) {
		t.Errorf("told %+v", p)
	}
}

// Installs that succeed: three in an hour, six in a day.
func TestInstallsAreLimited(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 19, h, m, 0, 0, time.UTC) }
	var r Record
	for _, m := range []int{0, 10, 20} {
		if got := r.NextTry("3.3.1", at(10, m)); !got.IsZero() {
			t.Fatalf("an install at 10:%02d waits until %s", m, got)
		}
		r.Succeeded("3.3.1", at(10, m))
	}
	if got := r.NextTry("3.3.2", at(10, 20)); !got.Equal(at(11, 0)) {
		t.Errorf("a fourth within the hour waits until %s", got)
	}
	if p := r.Progress("3.3.2", at(10, 20)); p.State != StateFailed || p.Error != CodeLimit || p.RetryAt == nil || !p.RetryAt.Equal(at(11, 0)) {
		t.Errorf("told %+v", p)
	}
	for _, m := range []int{0, 10, 20} {
		if got := r.NextTry("3.3.2", at(11, m)); !got.IsZero() {
			t.Fatalf("an install at 11:%02d waits until %s", m, got)
		}
		r.Succeeded("3.3.2", at(11, m))
	}
	// Six since 10:00: the seventh waits a day from the first.
	if got := r.NextTry("3.3.3", at(13, 0)); !got.Equal(at(10, 0).Add(mostWait)) {
		t.Errorf("a seventh within the day waits until %s", got)
	}
	// An install dated more than a day ahead counts for nothing.
	ahead := at(10, 0).Add(48 * time.Hour)
	far := Record{Installed: []Install{{Version: "3.3.1", At: ahead}, {Version: "3.3.1", At: ahead}, {Version: "3.3.1", At: ahead}}}
	if got := far.NextTry("3.3.1", at(10, 0)); !got.IsZero() {
		t.Errorf("installs dated ahead wait until %s", got)
	}
}

func TestRecordIsKept(t *testing.T) {
	dir := t.TempDir()
	if r := loadRecord(dir); len(r.Tries) != 0 || r.Verified != nil {
		t.Fatalf("no record: %+v", r)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r := Record{Verified: &Verified{Version: "3.3.1", File: "WatchMyMedia-3.3.1.dmg", Length: 12, Signature: []byte{1, 2}}}
	r.Failed("3.3.1", CodePlays, "", "plays", now)
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	got := loadRecord(dir)
	if len(got.Tries) != 1 || got.Tries[0].Code != CodePlays || !got.NextTry("3.3.1", now).Equal(now.Add(time.Hour)) || got.Verified == nil || got.Verified.Length != 12 {
		t.Errorf("kept %+v", got)
	}
}

// A failure's words are kept short: the record is read to 64 KiB.
func TestAFailuresWordsAreKeptShort(t *testing.T) {
	var r Record
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	long := "the feed: https://downloads.watchmy.media/" + strings.Repeat("é", 70000)
	for i := range keepTries {
		r.Failed(fmt.Sprintf("3.3.%d", i+1), CodeDownload, "", long, now)
	}
	dir := t.TempDir()
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	got := loadRecord(dir)
	if len(got.Tries) != keepTries {
		t.Fatalf("the record wasn't read back: %+v", got.Tries)
	}
	if m := got.Tries[0].Message; len(m) > maxMessage+len("…") || !utf8.ValidString(m) {
		t.Errorf("kept %d bytes", len(m))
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

func TestBundleOf(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/WatchMyMedia.app/Contents/Helpers/watchmymedia":  "/Applications/WatchMyMedia.app",
		"/Users/robin/Applications/W.app/Contents/Helpers/watchmymedia": "/Users/robin/Applications/W.app",
		"/usr/local/bin/watchmymedia":                                   "",
		"/Applications/WatchMyMedia.app/Contents/MacOS/watchmymedia":    "",
		"/opt/x/Contents/Helpers/watchmymedia":                          "",
		"WatchMyMedia.app/Contents/Helpers/watchmymedia":                "",
		// Not a Mac's path, wherever the test runs.
		`C:\Program Files\W.app\Contents\Helpers\watchmymedia`: "",
		`\Applications\W.app\Contents\Helpers\watchmymedia`:    "",
	} {
		if got := BundleOf(exe); got != want {
			t.Errorf("BundleOf(%q) = %q, want %q", exe, got, want)
		}
	}
}

// The requirements are the team's Developer ID, for the app with its
// identifier, and for the helper the launch daemon runs as root too.
func TestTheRequirementsNameTheTeam(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	trust, err := trustFor(base64.StdEncoding.EncodeToString(pub), "6R8GZD78G3", "media.watchmy.WatchMyMedia")
	if err != nil {
		t.Fatal(err)
	}
	developerID := `anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] and certificate leaf[field.1.2.840.113635.100.6.1.13] and certificate leaf[subject.OU] = "6R8GZD78G3"`
	if trust.Helper != `identifier "media.watchmy.WatchMyMedia.watchmymedia" and `+developerID {
		t.Errorf("the helper's requirement is %q", trust.Helper)
	}
	if trust.App != `identifier "media.watchmy.WatchMyMedia" and `+developerID {
		t.Errorf("the app's requirement is %q", trust.App)
	}
	if !trust.Assess || trust.Identifier != "media.watchmy.WatchMyMedia" || !bytes.Equal(trust.Key, pub) {
		t.Errorf("%+v", trust)
	}
}

// The release's launch constraint, which the Mac app's service plist
// carries and its own tests hold to the same file
// (macos/Tests/WatchMyMediaTests/ServiceConstraintTests.swift).
//
//go:embed testdata/service-constraint.json
var releaseConstraint []byte

// The installer requires of a release the launch constraint the Mac app's
// service carries: its team and the helper's identifier, the one the
// helper's requirement names, in the plist the app registers.
func TestTheReleasesLaunchConstraintIsTheAppsOwn(t *testing.T) {
	var want map[string]string
	if err := json.Unmarshal(releaseConstraint, &want); err != nil {
		t.Fatal(err)
	}
	team, helper := want["team-identifier"], want["signing-identifier"]
	id, ok := strings.CutSuffix(helper, "."+HelperName)
	if len(want) != 2 || team == "" || !ok {
		t.Fatalf("testdata/service-constraint.json is %v", want)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	trust, err := trustFor(base64.StdEncoding.EncodeToString(pub), team, id)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(trust.Constraint, want) {
		t.Errorf("the installer requires %v, the app carries %v", trust.Constraint, want)
	}
	if !strings.HasPrefix(trust.Helper, `identifier "`+helper+`" and `) || !strings.HasSuffix(trust.Helper, `[subject.OU] = "`+team+`"`) {
		t.Errorf("the helper's requirement %q isn't the constraint's", trust.Helper)
	}
	if got := ServicePlist(id); got != "Contents/Library/LaunchDaemons/media.watchmy.WatchMyMedia.worker.plist" {
		t.Errorf("the service's plist is %s", got)
	}
}

// A record file longer than maxRecord is read as none: what is past it is
// never read, and the rest isn't whole.
func TestALongRecordIsReadAsNone(t *testing.T) {
	dir := t.TempDir()
	r := Record{Tries: []Try{{Version: "3.3.1", Tries: 3}}}
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	if got := loadRecord(dir); len(got.Tries) != 1 {
		t.Fatalf("the record as saved: %+v", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, recordName))
	if err != nil {
		t.Fatal(err)
	}
	// Spaces inside it, before its last brace: whole, it still reads.
	long := append(append(b[:len(b)-1:len(b)-1], bytes.Repeat([]byte(" "), maxRecord)...), '}')
	if err := os.WriteFile(filepath.Join(dir, recordName), long, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadRecord(dir); len(got.Tries) != 0 {
		t.Errorf("a record of %d bytes was read: %+v", len(long), got)
	}
}

// The installs a record keeps are those of the last day, and none dated
// more than a day ahead (a clock that was wrong): it never grows.
func TestTheRecordKeepsADaysInstalls(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	r := Record{Installed: []Install{
		{Version: "3.3.0", At: now.Add(-25 * time.Hour)},
		{Version: "3.3.1", At: now.Add(-24 * time.Hour)},
		{Version: "3.3.2", At: now.Add(-23 * time.Hour)},
		{Version: "3.3.3", At: now.Add(25 * time.Hour)},
	}}
	r.Succeeded("3.3.4", now)
	var got []string
	for _, i := range r.Installed {
		got = append(got, i.Version)
	}
	if !slices.Equal(got, []string{"3.3.2", "3.3.4"}) {
		t.Errorf("kept %v", got)
	}
}

// A worker's plays have half an hour to finish or move off before an
// update waits for another try.
func TestPlaysHaveHalfAnHour(t *testing.T) {
	if Ceiling != 30*time.Minute {
		t.Errorf("Ceiling is %s", Ceiling)
	}
}
