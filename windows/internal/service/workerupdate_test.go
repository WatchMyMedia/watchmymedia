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
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"watchmymedia/windows/internal/release"
)

// updateBench is a worker's folder, the task's folder, and a download site
// whose release list has 3.3.1, signed for its installer.
type updateBench struct {
	u         Updater
	installer []byte
	signer    string // who signed what the download site serves
	ran       []string
	logged    []string
	now       time.Time
	srv       *httptest.Server
}

func newUpdateBench(t *testing.T) *updateBench {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &updateBench{installer: []byte("WatchMyMedia 3.3.1's installer"), signer: release.Signer.Publisher,
		now: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)}
	b.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases.json":
			signed := []byte("WatchMyMedia 3.3.1's installer")
			sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, signed))
			_, _ = fmt.Fprintf(w, `{"schema": 1, "releases": [{"version": "3.3.1", "channel": "stable", "assets": {"windows-app-amd64":
{"url": "https://%s/windows/WatchMyMedia-3.3.1-x64-setup.exe", "size": %d, "edSignature": %q}}}]}`, r.Host, len(signed), sig)
		case "/windows/WatchMyMedia-3.3.1-x64-setup.exe":
			_, _ = w.Write(b.installer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(b.srv.Close)
	f := release.Fetcher{List: b.srv.URL + "/releases.json", Key: base64.StdEncoding.EncodeToString(pub), Client: b.srv.Client(),
		// Stands in for Windows' Authenticode check.
		Signed: func(string) error {
			if b.signer != release.Signer.Publisher {
				return errors.New("its signature isn't WatchMyMedia's: subject is CN=" + b.signer)
			}
			return nil
		}}
	dir := t.TempDir()
	b.u = Updater{Dir: dir, Installed: "3.3.0", Work: t.TempDir(), Get: f.Get,
		Run: func(file, args string) error {
			got, _ := os.ReadFile(file)
			b.ran = append(b.ran, filepath.Base(file)+" "+args+" "+string(got))
			return nil
		},
		Now: func() time.Time { return b.now }, Log: func(line string) { b.logged = append(b.logged, line) }}
	return b
}

func (b *updateBench) ask(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(b.u.Dir, UpdateFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (b *updateBench) left(t *testing.T) []string {
	t.Helper()
	got, _ := filepath.Glob(filepath.Join(b.u.Work, "*.exe"))
	return got
}

func TestTheUpdateTaskInstallsTheVersionTheWorkerAsksFor(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	// Nothing asked, or what is installed: nothing to do.
	if err := b.u.Once(ctx); err != nil || len(b.ran)+len(b.logged) != 0 {
		t.Fatalf("with nothing asked: %v %v %v", err, b.ran, b.logged)
	}
	b.ask(t, `{"version": "v3.3.0"}`)
	if err := b.u.Once(ctx); err != nil || len(b.ran) != 0 {
		t.Fatalf("the version installed: %v %v", err, b.ran)
	}

	// The right version, signed by WatchMyMedia and the feed.
	b.ask(t, `{"version": "3.3.1"}`)
	if err := b.u.Once(ctx); err != nil {
		t.Fatal(err, b.logged)
	}
	if len(b.ran) != 1 || b.ran[0] != "WatchMyMedia-3.3.1-x64-setup.exe /S WatchMyMedia 3.3.1's installer" {
		t.Errorf("ran %q", b.ran)
	}
	if len(b.logged) != 1 || !strings.Contains(b.logged[0], "Installing WatchMyMedia 3.3.1") {
		t.Errorf("logged %q", b.logged)
	}
	// Asked again within the hour, as the installer runs: nothing new.
	b.now = b.now.Add(10 * time.Minute)
	if err := b.u.Once(ctx); err != nil || len(b.ran) != 1 {
		t.Errorf("ran it twice: %v %v", err, b.ran)
	}
}

func TestTheUpdateTaskInstallsNothingItCantTrust(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		setup func(*updateBench)
		ask   string
		says  string
	}{
		{"wrong signer", func(b *updateBench) { b.signer = "Someone Else LLC" }, "3.3.1", "isn't WatchMyMedia's"},
		{"wrong version", func(b *updateBench) { b.installer = []byte("WatchMyMedia 3.2.0's installer") }, "3.3.1", "signature doesn't match"},
		{"not out for Windows", func(*updateBench) {}, "3.3.2", "not released for Windows yet"},
		{"no network", func(b *updateBench) { b.srv.Close() }, "3.3.1", "the release list"},
		{"not a version", func(*updateBench) {}, `..\\..\\Windows\\x`, "isn't a version"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newUpdateBench(t)
			c.setup(b)
			b.ask(t, `{"version": "`+c.ask+`"}`)
			err := b.u.Once(ctx)
			if err == nil || len(b.ran) != 0 || len(b.left(t)) != 0 {
				t.Fatalf("installed %v, left %v: %v", b.ran, b.left(t), err)
			}
			if len(b.logged) != 1 || !strings.Contains(b.logged[0], c.says) {
				t.Errorf("logged %q, not why: %q", b.logged, c.says)
			}
		})
	}
}

func TestTheUpdateTaskTriesAVersionAgainAfterAnHour(t *testing.T) {
	ctx := context.Background()
	b := newUpdateBench(t)
	b.signer = "Someone Else LLC"
	b.ask(t, `{"version": "3.3.1"}`)
	_ = b.u.Once(ctx)
	b.signer = release.Signer.Publisher
	b.now = b.now.Add(30 * time.Minute)
	if err := b.u.Once(ctx); err != nil || len(b.ran) != 0 {
		t.Fatalf("tried again at once: %v %v", err, b.ran)
	}
	b.now = b.now.Add(31 * time.Minute)
	if err := b.u.Once(ctx); err != nil || len(b.ran) != 1 {
		t.Errorf("didn't try again: %v %v %q", err, b.ran, b.logged)
	}
	// Another version is tried at once, and an older installer goes.
	if err := os.WriteFile(filepath.Join(b.u.Work, "WatchMyMedia-3.3.0-x64-setup.exe"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b.ask(t, `{"version": "3.3.2"}`)
	_ = b.u.Once(ctx)
	if got := b.left(t); len(got) != 0 {
		t.Errorf("left %v", got)
	}
}

func TestTheUpdateTaskRunsAsSystemWhenAskedAndEveryQuarterHour(t *testing.T) {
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
		Interval     string `xml:"Triggers>TimeTrigger>Repetition>Interval"`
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
	if task.URI != UpdateTask || task.Principal.User != "S-1-5-18" || task.Interval != "PT15M" || task.Instances != "IgnoreNew" ||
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
