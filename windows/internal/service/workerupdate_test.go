package service

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"watchmymedia/windows/internal/release"
	"watchmymedia/windows/internal/worker"
)

// memory keeps the last Attempt, as the registry does on Windows.
type memory struct{ a Attempt }

func (m *memory) Load() Attempt        { return m.a }
func (m *memory) Save(a Attempt) error { m.a = a; return nil }

// updateBench is the task's folder and a download site whose release list
// has 3.3.1, signed for its installer.
type updateBench struct {
	u         Updater
	installer []byte
	signer    string // who signed what the download site serves
	code      int    // what the installer exits with
	ran       []string
	during    Attempt // the record while the installer ran
	said      string  // why the installer says it stopped
	logged    []string
	fetched   int  // installers downloaded
	listed    int  // release lists read
	missing   bool // 3.3.1 is out of the release list
	now       time.Time
	rec       *memory
	srv       *httptest.Server
}

func newUpdateBench(t *testing.T) *updateBench {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &updateBench{installer: []byte("WatchMyMedia 3.3.1's installer"), signer: release.Signer.Publisher,
		now: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC), rec: &memory{}}
	b.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases.json":
			b.listed++
			if b.missing {
				_, _ = fmt.Fprint(w, `{"schema": 1, "releases": []}`)
				return
			}
			signed := []byte("WatchMyMedia 3.3.1's installer")
			sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, signed))
			_, _ = fmt.Fprintf(w, `{"schema": 1, "releases": [{"version": "3.3.1", "channel": "stable", "assets": {"windows-app-amd64":
{"url": "https://%s/windows/WatchMyMedia-3.3.1-x64-setup.exe", "size": %d, "edSignature": %q}}}]}`, r.Host, len(signed), sig)
		case "/windows/WatchMyMedia-3.3.1-x64-setup.exe":
			b.fetched++
			_, _ = w.Write(b.installer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(b.srv.Close)
	f := release.Fetcher{List: b.srv.URL + "/releases.json", Key: base64.StdEncoding.EncodeToString(pub), Client: b.srv.Client(),
		// Stand in for Windows' Authenticode check and version resource.
		Signed: func(string) error {
			if b.signer != release.Signer.Publisher {
				return errors.New("its signature isn't WatchMyMedia's: subject is CN=" + b.signer)
			}
			return nil
		},
		Version: func(file string) (string, error) {
			got, err := os.ReadFile(file)
			v, _, _ := strings.Cut(strings.TrimPrefix(string(got), "WatchMyMedia "), "'s")
			return v, err
		}}
	b.u = Updater{Installed: "3.3.0", Work: t.TempDir(), Get: f.Get, Records: b.rec,
		Run: func(file, args string) (int, error) {
			got, _ := os.ReadFile(file)
			// A silent installer that stops says why in the file it's given.
			args, said, _ := strings.Cut(args, " /REASON=")
			if b.said != "" {
				_ = os.WriteFile(said, append([]byte{0xff, 0xfe}, utf16le(b.said)...), 0o600)
			}
			b.ran = append(b.ran, filepath.Base(file)+" "+args+" "+string(got))
			b.during = b.rec.a
			if said != filepath.Join(b.u.Work, InstallerSaid) {
				b.ran = append(b.ran, "no reason file: "+said)
			}
			return b.code, nil
		},
		Now: func() time.Time { return b.now }, Log: func(line string) { b.logged = append(b.logged, line) }}
	return b
}

func (b *updateBench) left(t *testing.T) []string {
	t.Helper()
	got, _ := filepath.Glob(filepath.Join(b.u.Work, "*.exe"))
	return got
}

func TestTheVersionTheWorkerAsksForIsInstalledAndWaitedFor(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	if err := b.u.Install(ctx, "v3.3.0", ByService); err != nil || len(b.ran)+len(b.logged) != 0 {
		t.Fatalf("the version installed: %v %v %v", err, b.ran, b.logged)
	}

	// The right version, signed by WatchMyMedia and the feed, saying it is
	// 3.3.1: the installer runs, silently, and opens the trays after.
	if err := b.u.Install(ctx, "3.3.1", ByService); err != nil {
		t.Fatal(err, b.logged)
	}
	if len(b.ran) != 1 || b.ran[0] != "WatchMyMedia-3.3.1-x64-setup.exe /S /START WatchMyMedia 3.3.1's installer" {
		t.Errorf("ran %q", b.ran)
	}
	if a := b.rec.a; a.Version != "3.3.1" || a.Running || a.Installing || a.Problem != "" || a.Service.Failures != 0 {
		t.Errorf("kept %+v", a)
	}
	// While the installer ran, the tray read that it was installing, not
	// still getting it: setup's second page.
	if a := b.during; a.Version != "3.3.1" || !a.Running || !a.Installing {
		t.Errorf("while it ran: %+v", a)
	}
	if len(b.left(t)) != 0 {
		t.Errorf("left %v", b.left(t))
	}

	// Another try while one is installing starts nothing, asked or not.
	b.rec.a = Attempt{Version: "3.3.1", At: b.now, Running: true}
	b.now = b.now.Add(10 * time.Minute)
	if err := b.u.Install(ctx, "3.3.1", ByAdmin); err != nil || len(b.ran) != 1 {
		t.Errorf("ran it twice: %v %v", err, b.ran)
	}
}

const blocking = `C:\ProgramData\WatchMyMedia Worker Update`

func TestNothingIsInstalledThatCantBeTrusted(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name     string
		setup    func(*updateBench)
		ask      string
		says     string
		released bool
	}{
		{"wrong signer", func(b *updateBench) { b.signer = "Someone Else LLC" }, "3.3.1", "isn't WatchMyMedia's", true},
		{"another installer", func(b *updateBench) { b.installer = []byte("WatchMyMedia 3.2.0's installer") }, "3.3.1", "signature doesn't match", true},
		{"not out for Windows", func(*updateBench) {}, "3.3.2", "not released for Windows yet", false},
		{"no network", func(b *updateBench) { b.srv.Close() }, "3.3.1", "the release list", true},
		{"not a version", func(*updateBench) {}, `..\\..\\Windows\\x`, "isn't a version", true},
		{"older than the first release with a worker", func(*updateBench) {}, "3.2.3", "never installed", true},
		{"the folder it updates from isn't its own", func(b *updateBench) {
			b.u.Ready = func() error {
				return &NotOursError{Dir: blocking, Why: "was made by another account", Fix: "Delete it as an administrator, then try again."}
			}
		}, "3.3.1", "made by another account", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newUpdateBench(t)
			c.setup(b)
			_ = b.u.Install(ctx, c.ask, ByService)
			if len(b.ran) != 0 || len(b.left(t)) != 0 {
				t.Fatalf("installed %v, left %v", b.ran, b.left(t))
			}
			if len(b.logged) != 1 || !strings.Contains(b.logged[0], c.says) {
				t.Errorf("logged %q, not why: %q", b.logged, c.says)
			}
			// The tray says why.
			if a := b.rec.a; !strings.Contains(a.Problem, c.says) || a.NotReleased == c.released {
				t.Errorf("kept %+v", a)
			}
			// And which folder is in the way, when one is, in the
			// refusal's own words: trying again from the menu won't help
			// until it goes.
			if a := b.rec.a; (a.Blocked == blocking) != strings.Contains(c.name, "folder") || (a.Refused != "") != (a.Blocked != "") ||
				a.Blocked != "" && !strings.HasPrefix(a.Refused, blocking+" was made by another account, so WatchMyMedia won't keep its files there.") {
				t.Errorf("in the way: %q %q", a.Blocked, a.Refused)
			}
			// A download that didn't check out has a card of its own.
			if a := b.rec.a; a.Unsigned != (c.name == "wrong signer" || c.name == "another installer") {
				t.Errorf("unsigned: %v", a.Unsigned)
			}
		})
	}
}

// An installer of another version, left from an earlier try, goes before
// the next is fetched; nothing else in the folder does.
func TestOlderInstallersAreClearedAway(t *testing.T) {
	b := newUpdateBench(t)
	old := filepath.Join(b.u.Work, "WatchMyMedia-3.3.0-rc.1-x64-setup.exe")
	other := filepath.Join(b.u.Work, "update.log")
	for _, f := range []string{old, other} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.u.Install(context.Background(), "3.3.1", ByService); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the older installer stayed: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("took away the log: %v", err)
	}
}

// What an install that finished says it left, such as an old folder it
// kept aside, is in the task's log, not dropped with the file it wrote.
func TestWhatAFinishedInstallLeftIsLogged(t *testing.T) {
	b := newUpdateBench(t)
	b.said = `C:\WatchMyMedia (old), which an earlier WatchMyMedia was installed in, is kept: notes.txt stayed in it. Delete it when you like.`
	if err := b.u.Install(context.Background(), "3.3.1", ByService); err != nil {
		t.Fatal(err)
	}
	want := "The installer for WatchMyMedia 3.3.1 said: " + b.said
	if !slices.Contains(b.logged, want) {
		t.Errorf("logged %q, want %q", b.logged, want)
	}
	if _, err := os.Stat(filepath.Join(b.u.Work, InstallerSaid)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the installer's words were kept on disk: %v", err)
	}
}

// What is never installed is said once, not at every look; a person who
// asks for it hears why.
func TestARefusalIsLoggedOnce(t *testing.T) {
	b := newUpdateBench(t)
	for range 3 {
		b.now = b.now.Add(24 * time.Hour)
		_ = b.u.Install(context.Background(), "3.2.3", ByService)
	}
	if len(b.logged) != 1 {
		t.Errorf("logged %q", b.logged)
	}
	if err := b.u.Install(context.Background(), "3.2.3", ByAdmin); err == nil || !strings.Contains(err.Error(), "older than 3.3.0") {
		t.Errorf("asked for, it says %v", err)
	}
}

// The task follows the worker this PC runs: the service's ask while the
// service is installed, signed-in people's while it isn't, and none when
// Windows can't say. With the service installed and a person's update.json
// left from their own worker asking for a newer release than the service's
// server is on, nothing is installed: before, the task installed the
// person's, then the service's again as soon as its worker restarted.
func TestOnlyTheWorkerThePCRunsIsFollowed(t *testing.T) {
	service, people := []Ask{{"3.3.0", ByService}}, []Ask{{"3.3.1", ByWorker}}
	var read []string
	from := func(who string, asks []Ask) func() []Ask {
		return func() []Ask { read = append(read, who); return asks }
	}
	for _, c := range []struct {
		installed bool
		err       error
		want      []Ask
		read      string
	}{
		{true, nil, service, "service"},
		{false, nil, people, "people"},
		{true, errors.New("Access is denied."), nil, ""},
	} {
		read = nil
		var logged []string
		got := whoseAsks(func() (bool, error) { return c.installed, c.err }, from("service", service), from("people", people),
			func(line string) { logged = append(logged, line) })
		if !slices.Equal(got, c.want) || strings.Join(read, " ") != c.read || (len(logged) == 1) != (c.err != nil) {
			t.Errorf("installed %v, %v: got %v, read %q, logged %q", c.installed, c.err, got, read, logged)
		}
	}
	b := newUpdateBench(t)
	installed := func() (bool, error) { return true, nil }
	for range 2 {
		b.now = b.now.Add(25 * time.Hour)
		if err := b.u.First(context.Background(), whoseAsks(installed, from("service", service), from("people", people), b.u.Log)); err != nil || len(b.ran) != 0 {
			t.Fatalf("%v: ran %q", err, b.ran)
		}
	}
}

// Each refusal is said once, however many asks come between: the task
// looks at every ask each time, and two refused asks looked at again and
// again are two lines. An install makes what is refused worth saying again.
func TestEachRefusalIsSaidOnceWhateverComesBetween(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	asks := []Ask{{"3.4.0-beta.1", ByWorker}, {"3.2.3", ByWorker}}
	for range 3 {
		b.now = b.now.Add(time.Hour)
		_ = b.u.First(ctx, asks)
	}
	if len(b.logged) != 2 || len(b.rec.a.Said) != 2 {
		t.Errorf("logged %q, kept %q", b.logged, b.rec.a.Said)
	}
	if err := b.u.First(ctx, []Ask{{"3.3.1", ByService}}); err != nil || b.rec.a.Said != nil {
		t.Errorf("%v: kept %q after installing", err, b.rec.a.Said)
	}
}

// A version not out for Windows yet is looked for again only after an
// hour, and said once, whichever other ask comes between; someone at the
// tray looks at once.
func TestAVersionNotOutForWindowsIsLookedForHourlyAndSaidOnce(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	asks := []Ask{{"3.3.2", ByService}, {"3.3.5", ByWorker}}
	for range 3 {
		b.now = b.now.Add(10 * time.Minute)
		_ = b.u.First(ctx, asks)
	}
	if b.listed != 2 || len(b.logged) != 2 {
		t.Errorf("read the list %d times, logged %q", b.listed, b.logged)
	}
	b.now = b.now.Add(time.Hour)
	_ = b.u.First(ctx, asks)
	if b.listed != 4 || len(b.logged) != 2 || !b.rec.a.NotReleased {
		t.Errorf("after an hour: read the list %d times, logged %q, kept %+v", b.listed, b.logged, b.rec.a)
	}
	if err := b.u.Install(ctx, "3.3.2", ByAdmin); err == nil || b.listed != 5 {
		t.Errorf("asked at the tray: %v, read the list %d times", err, b.listed)
	}
	// Forgotten after a week, as a version that never comes out is.
	b.now = b.now.Add(8 * 24 * time.Hour)
	_ = b.u.First(ctx, []Ask{{"3.3.1", ByService}})
	if _, kept := b.rec.a.NotOut["3.3.2"]; kept || len(b.rec.a.NotOut) != 0 {
		t.Errorf("kept %v", b.rec.a.NotOut)
	}
}

// A version installed is no longer one not out for Windows: if it goes
// missing from the release list again, that is said again, and looked for
// at once.
func TestAVersionInstalledIsNoLongerNotOut(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	b.missing = true
	_ = b.u.First(ctx, []Ask{{"3.3.1", ByService}})
	if _, ok := b.rec.a.NotOut["3.3.1"]; !ok || len(b.logged) != 1 {
		t.Fatalf("not out: kept %v, logged %q", b.rec.a.NotOut, b.logged)
	}
	b.missing = false
	b.now = b.now.Add(time.Hour)
	if err := b.u.Install(ctx, "3.3.1", ByService); err != nil {
		t.Fatal(err)
	}
	if _, kept := b.rec.a.NotOut["3.3.1"]; kept {
		t.Errorf("still not out once installed: %v", b.rec.a.NotOut)
	}
	b.missing = true
	b.now = b.now.Add(time.Minute)
	logged, listed := len(b.logged), b.listed
	_ = b.u.First(ctx, []Ask{{"3.3.1", ByService}})
	if b.listed != listed+1 || len(b.logged) != logged+1 {
		t.Errorf("missing again: read the list %d more times, logged %q", b.listed-listed, b.logged[logged:])
	}
}

// A failed install keeps its exit code and waits longer after each failure
// in a row: an hour, then two, a day at most. A person who asks tries at
// once. The installer checked the first time is never fetched again.
func TestAFailedInstallWaitsLongerEachTime(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	b.code = 1
	// What the installer said is kept with its code, for the tray and the
	// log, and the file goes.
	b.said = "C:\\Program Files\\WatchMyMedia\\x was made by another account,\r\nso WatchMyMedia won't keep its files there."
	err := b.u.Install(ctx, "3.3.1", ByService)
	if want := "the installer for WatchMyMedia 3.3.1 stopped with code 1, and changed nothing: C:\\Program Files\\WatchMyMedia\\x was made by another account, so WatchMyMedia won't keep its files there."; err == nil || err.Error() != want {
		t.Fatalf("a failed install: %v", err)
	}
	if a := b.rec.a; a.Service.Failures != 1 || a.Code != 1 || a.Running || !strings.HasSuffix(a.Problem, "won't keep its files there.") {
		t.Errorf("kept %+v", a)
	}
	if _, err := os.Stat(filepath.Join(b.u.Work, InstallerSaid)); !os.IsNotExist(err) {
		t.Errorf("left what it said: %v", err)
	}
	b.said = ""
	b.now = b.now.Add(59 * time.Minute)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 1 {
		t.Fatalf("tried again within the hour: %v", b.ran)
	}
	b.now = b.now.Add(2 * time.Minute)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 2 || b.rec.a.Service.Failures != 2 {
		t.Fatalf("didn't try after the hour: %v %+v", b.ran, b.rec.a)
	}
	b.now = b.now.Add(90 * time.Minute)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 2 {
		t.Errorf("tried again within two hours of a second failure: %v", b.ran)
	}
	if b.fetched != 1 {
		t.Errorf("fetched the checked installer %d times", b.fetched)
	}
	b.code = 0
	if err := b.u.Install(ctx, "3.3.1", ByAdmin); err != nil || len(b.ran) != 3 {
		t.Errorf("a person's ask waited: %v %v", err, b.ran)
	}
	for n, want := range map[int]time.Duration{1: time.Hour, 2: 2 * time.Hour, 5: 16 * time.Hour, 6: 24 * time.Hour, 40: 24 * time.Hour} {
		if got := Retry(n); got != want {
			t.Errorf("after %d failures, waits %v, not %v", n, got, want)
		}
	}
}

// A signed-in worker's update.json is its person's to write, so SYSTEM
// takes from it only a newer release of the kind installed; anything else
// waits for an administrator at the tray, who may install it. The
// service's own folder, which only SYSTEM, Administrators and the service
// write, is followed exactly, down too, as a worker runs its server's
// release.
func TestOnlyTheServiceMovesSYSTEMToAnyVersion(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		v, installed string
		byHand       string // "" when a signed-in worker's ask is installed
	}{
		{"3.3.1", "3.3.0", ""},
		{"3.4.0", "3.3.1", ""},
		{"3.4.0-beta.2", "3.4.0-beta.1", ""},
		{"3.4.0", "3.4.0-beta.2", ""},
		{"3.3.0", "3.3.1", "it's older than 3.3.1, the version on this PC"},
		{"3.4.0-beta.1", "3.3.1", "it's a beta, and this PC runs releases"},
		{"3.4.0-beta.1", "3.4.0-beta.2", "it's older than 3.4.0-beta.2, the version on this PC"},
		{"3.3.1", "development", "this PC can't tell it's newer than its own development"},
	} {
		try, why, byHand := Decide(c.v, c.installed, Attempt{}, now, ByWorker)
		if try != (c.byHand == "") || byHand != c.byHand || (why == "") != (c.byHand == "") {
			t.Errorf("%s over %s, asked by a signed-in worker: %v %q %q", c.v, c.installed, try, why, byHand)
		}
		for _, by := range []Asker{ByService, ByAdmin} {
			if try, why, byHand := Decide(c.v, c.installed, Attempt{}, now, by); !try || why != "" || byHand != "" {
				t.Errorf("%s over %s, asked by %d: %v %q %q", c.v, c.installed, by, try, why, byHand)
			}
		}
	}

	// Through the task: nothing runs, the tray learns an administrator
	// installs it, and it is logged once.
	b := newUpdateBench(t)
	b.u.Installed = "3.3.2"
	for range 3 {
		b.now = b.now.Add(24 * time.Hour)
		if err := b.u.Install(context.Background(), "3.3.1", ByWorker); err != nil {
			t.Fatal(err)
		}
	}
	if len(b.ran) != 0 || len(b.logged) != 1 || !strings.Contains(b.logged[0], "left to an administrator: it's older than 3.3.2") {
		t.Fatalf("ran %q, logged %q", b.ran, b.logged)
	}
	if in := b.rec.a.Install("3.3.1", "3.3.2", false); in.ByHand != "it's older than 3.3.2, the version on this PC" {
		t.Errorf("the tray reads %+v", in)
	}
	if worker.UpdateHold(worker.Status{Error: worker.ErrVersion, Update: &worker.Update{Version: "3.3.1"}}, b.rec.a.Install("3.3.1", "3.3.2", false)) != worker.HoldByHand {
		t.Error("the tray doesn't offer the administrator's install")
	}
	if err := b.u.Install(context.Background(), "3.3.1", ByService); err != nil || len(b.ran) != 1 {
		t.Errorf("the service's worker wasn't followed down: %v %q", err, b.ran)
	}
}

// The wait after a failure is for every version: asking for one and
// another in turn doesn't start an installer at each look, and one try
// runs at a time, whatever its version.
func TestFailuresWaitWhicheverVersionIsAsked(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	b.code = 1
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 1 {
		t.Fatalf("ran %q", b.ran)
	}
	for i, v := range []string{"3.3.2", "3.3.1", "3.3.3", "3.3.1"} {
		b.now = b.now.Add(10 * time.Minute)
		_ = b.u.Install(ctx, v, ByService)
		if len(b.ran) != 1 || b.fetched != 1 {
			t.Fatalf("look %d, for %s, ran %q (fetched %d) within the hour of a failure", i, v, b.ran, b.fetched)
		}
	}
	if a := b.rec.a; a.Service.Failures != 1 {
		t.Errorf("kept %+v", a)
	}
	b.now = b.now.Add(30 * time.Minute)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 2 || b.rec.a.Service.Failures != 2 {
		t.Fatalf("after the hour: ran %q, kept %+v", b.ran, b.rec.a)
	}
	// One try at a time, of any version.
	b.rec.a = Attempt{Version: "3.3.1", At: b.now, Running: true}
	if try, _, _ := Decide("3.3.2", "3.3.0", b.rec.a, b.now.Add(time.Minute), ByAdmin); try {
		t.Error("started 3.3.2 while 3.3.1 installs")
	}
}

// The service's asks and signed-in workers' wait apart: a person, who may
// write their own ask, can't make the service's wait by failing, and the
// service's failures don't hold back a worker's.
func TestEachAskerWaitsOnlyAfterItsOwnFailures(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	b.code = 1
	_ = b.u.Install(ctx, "3.3.1", ByWorker)
	b.now = b.now.Add(10 * time.Minute)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 2 {
		t.Fatalf("a worker's failure made the service wait: ran %q", b.ran)
	}
	if a := b.rec.a; a.Worker.Failures != 1 || a.Service.Failures != 1 || !a.Service.FailedAt.Equal(b.now) {
		t.Errorf("kept %+v", a)
	}
	b.now = b.now.Add(10 * time.Minute)
	_ = b.u.Install(ctx, "3.3.1", ByWorker)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 2 {
		t.Errorf("tried again within each one's hour: ran %q", b.ran)
	}
	// Someone at the tray waits for neither and adds to neither.
	_ = b.u.Install(ctx, "3.3.1", ByAdmin)
	if a := b.rec.a; len(b.ran) != 3 || a.Worker.Failures != 1 || a.Service.Failures != 1 {
		t.Errorf("at the tray: ran %q, kept %+v", b.ran, a)
	}
	// A success clears only the asker's own failures.
	b.code = 0
	b.now = b.now.Add(time.Hour)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if a := b.rec.a; len(b.ran) != 4 || a.Service.Failures != 0 || a.Worker.Failures != 1 {
		t.Errorf("after the service's success: ran %q, kept %+v", b.ran, a)
	}
}

// An ask refused before any install (not out for Windows, left to an
// administrator, never installed) is no failure: nobody waits after it,
// and it keeps the failures before it, in its record and in the record
// while an installer runs.
func TestAnAskRefusedBeforeAnyInstallCountsForNothing(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	for _, v := range []string{"99.0.0", "3.3.2"} {
		_ = b.u.Install(ctx, v, ByWorker)
	}
	if a := b.rec.a; len(b.ran) != 0 || !a.NotReleased || a.Worker.Failures != 0 || a.Service.Failures != 0 {
		t.Fatalf("ran %q, kept %+v", b.ran, a)
	}
	if err := b.u.Install(ctx, "3.3.1", ByWorker); err != nil || len(b.ran) != 1 {
		t.Fatalf("waited after a version not out for Windows: %v %q", err, b.ran)
	}

	b = newUpdateBench(t)
	b.code = 1
	_ = b.u.Install(ctx, "3.3.1", ByService)
	_ = b.u.Install(ctx, "3.3.1", ByWorker)
	for _, ask := range []Ask{{"3.4.0-beta.1", ByWorker}, {"3.2.3", ByWorker}, {"3.3.9", ByService}, {"x", ByService}} {
		b.now = b.now.Add(5 * time.Minute)
		_ = b.u.Install(ctx, ask.Version, ask.By)
		if a := b.rec.a; a.Service.Failures != 1 || a.Worker.Failures != 1 || a.Problem == "" {
			t.Fatalf("after %+v, kept %+v", ask, a)
		}
	}
	_ = b.u.Install(ctx, "3.3.1", ByService)
	_ = b.u.Install(ctx, "3.3.1", ByWorker)
	if len(b.ran) != 2 {
		t.Fatalf("a refusal ended the wait: ran %q", b.ran)
	}
	b.now = b.now.Add(time.Hour)
	_ = b.u.Install(ctx, "3.3.1", ByService)
	if len(b.ran) != 3 || b.during.Service.Failures != 1 || b.during.Worker.Failures != 1 || !b.during.Running {
		t.Errorf("while installing, kept %+v", b.during)
	}
	if a := b.rec.a; a.Service.Failures != 2 || a.Worker.Failures != 1 {
		t.Errorf("kept %+v", a)
	}
}

// The task tries each worker's ask in turn, the service's first, and
// installs the first worth a try: one person's ask that is refused, not
// out for Windows, or waiting doesn't hold back the next.
func TestTheFirstAskWorthATryIsInstalled(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	err := b.u.First(ctx, []Ask{{"3.4.0-beta.1", ByWorker}, {"3.3.2", ByWorker}, {"3.2.3", ByService}, {"3.3.1", ByWorker}, {"3.3.1", ByService}})
	if err != nil || len(b.ran) != 1 || b.rec.a.Version != "3.3.1" {
		t.Fatalf("%v: ran %q, kept %+v", err, b.ran, b.rec.a)
	}
	// One install a look: a try that fails ends it.
	b = newUpdateBench(t)
	b.code = 1
	if err := b.u.First(ctx, []Ask{{"3.3.1", ByService}, {"3.3.1", ByWorker}}); err == nil || len(b.ran) != 1 {
		t.Fatalf("%v: ran %q", err, b.ran)
	}
	// The service waits after it; a signed-in worker's ask doesn't.
	b.now = b.now.Add(10 * time.Minute)
	_ = b.u.First(ctx, []Ask{{"3.3.1", ByService}, {"3.3.1", ByWorker}})
	if len(b.ran) != 2 || b.rec.a.Worker.Failures != 1 {
		t.Errorf("ran %q, kept %+v", b.ran, b.rec.a)
	}
	if err := b.u.First(ctx, nil); err != nil {
		t.Error(err)
	}
}

func TestAnUpdateFileIsReadOnlyAsFarAsAVersion(t *testing.T) {
	if v, err := ReadAsked(strings.NewReader(`{"version": "3.3.1"}`)); v != "3.3.1" || err != nil {
		t.Errorf("%q %v", v, err)
	}
	if _, err := ReadAsked(strings.NewReader(`{"version": "` + strings.Repeat("9", 8<<10) + `"}`)); err == nil {
		t.Error("read a file larger than a version")
	}
	// Refused for its size alone: what fits is a whole, valid file.
	padded := `{"version": "3.3.1"}` + strings.Repeat(" ", maxAsked)
	if v, err := ReadAsked(strings.NewReader(padded[:maxAsked])); v != "3.3.1" || err != nil {
		t.Errorf("a file of %d bytes: %q %v", maxAsked, v, err)
	}
	if v, err := ReadAsked(strings.NewReader(padded)); err == nil {
		t.Errorf("read %q from a file of %d bytes", v, len(padded))
	}
}

func TestTheUpdateTaskRunsAsSystemWhenAskedAndOnceADay(t *testing.T) {
	raw := UpdateTaskXML(`C:\Program Files\WatchMyMedia\WatchMyMedia.exe`)
	if len(raw) < 2 || raw[0] != 0xff || raw[1] != 0xfe || len(raw)%2 != 0 {
		t.Fatal("not UTF-16 with a byte order mark")
	}
	units := make([]uint16, 0, len(raw)/2-1)
	for i := 2; i < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	text := string(utf16.Decode(units))
	if !strings.HasPrefix(text, `<?xml version="1.0" encoding="UTF-16"?>`) {
		t.Errorf("starts %q", text[:40])
	}
	var task struct {
		URI          string `xml:"RegistrationInfo>URI"`
		Subscription string `xml:"Triggers>EventTrigger>Subscription"`
		Days         int    `xml:"Triggers>CalendarTrigger>ScheduleByDay>DaysInterval"`
		Battery      bool   `xml:"Settings>DisallowStartIfOnBatteries"`
		Limit        string `xml:"Settings>ExecutionTimeLimit"`
		Principal    struct {
			ID   string `xml:"id,attr"`
			User string `xml:"UserId"`
		} `xml:"Principals>Principal"`
		Actions struct {
			Context   string `xml:",attr"`
			Command   string `xml:"Exec>Command"`
			Arguments string `xml:"Exec>Arguments"`
		}
		Instances string `xml:"Settings>MultipleInstancesPolicy"`
	}
	// encoding/xml reads no UTF-16 declaration: the text is already decoded.
	body := text[strings.Index(text, "?>")+2:]
	if err := xml.Unmarshal([]byte(body), &task); err != nil {
		t.Fatal(err)
	}
	if task.URI != UpdateTask || task.Principal.User != "S-1-5-18" || task.Days != 1 || task.Battery || task.Limit != "PT2H" || task.Instances != "IgnoreNew" ||
		task.Actions.Command != `C:\Program Files\WatchMyMedia\WatchMyMedia.exe` || task.Actions.Arguments != "-no-browser -service worker-update" {
		t.Errorf("%+v", task)
	}
	// The action runs as the principal: SYSTEM.
	if task.Principal.ID != "System" || task.Actions.Context != "System" {
		t.Errorf("runs as %q in %q", task.Principal.ID, task.Actions.Context)
	}
	if !strings.Contains(task.Subscription, `Provider[@Name='WatchMyMedia worker'] and EventID=100`) {
		t.Errorf("subscription %q", task.Subscription)
	}
}

// The tray reads each kind of try from the record as setup and the menu
// tell them apart: getting it, its installer running, not out, a download
// that didn't check out, the folder refused, and a try that failed.
func TestTheTrayTellsEachTryApart(t *testing.T) {
	refused := blocking + " was made by another account, so WatchMyMedia won't keep its files there. Delete it."
	for _, c := range []struct {
		name string
		a    Attempt
		want worker.Install
	}{
		{"nothing tried yet", Attempt{}, worker.Install{Installed: "3.3.0"}},
		{"another version tried", Attempt{Version: "3.3.2", Problem: "x"}, worker.Install{Installed: "3.3.0"}},
		{"getting it", Attempt{Version: "3.3.1", Running: true}, worker.Install{Getting: "3.3.1", Installed: "3.3.0"}},
		{"its installer runs", Attempt{Version: "3.3.1", Running: true, Installing: true}, worker.Install{Running: "3.3.1", Installed: "3.3.0"}},
		{"not out for Windows", Attempt{Version: "3.3.1", Problem: "not released", NotReleased: true}, worker.Install{Missing: "3.3.1", Installed: "3.3.0"}},
		{"not signed", Attempt{Version: "3.3.1", Problem: "x", Unsigned: true}, worker.Install{Problem: "x", Unsigned: true, Installed: "3.3.0"}},
		{"the folder refused", Attempt{Version: "3.3.1", Problem: "x", Blocked: blocking, Refused: refused}, worker.Install{Problem: "x", Blocked: blocking, Refused: refused, Installed: "3.3.0"}},
		{"failed", Attempt{Version: "3.3.1", Problem: "code 1603"}, worker.Install{Problem: "code 1603", Installed: "3.3.0"}},
		{"left to an administrator", Attempt{Version: "3.3.1", Problem: "x", ByHand: "it's a beta"}, worker.Install{ByHand: "it's a beta", Installed: "3.3.0"}},
	} {
		if got := c.a.Install("v3.3.1", "3.3.0", false); got != c.want {
			t.Errorf("%s: %+v, not %+v", c.name, got, c.want)
		}
	}
	if got := (Attempt{}).Install("3.3.1", "3.3.0", true); !got.NoTask {
		t.Errorf("no task: %+v", got)
	}
}

func utf16le(s string) []byte {
	var b []byte
	for _, r := range utf16.Encode([]rune(s)) {
		b = append(b, byte(r), byte(r>>8))
	}
	return b
}
