//go:build unix

package macupdate

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// The daemon's loop: it takes only versions it would install, tries a
// failure again only when the record lets it, an hour and then two on,
// forgets a version the worker no longer asks for, and returns once one is
// in place.
func TestRootTriesAgainOnlyWhenTheRecordLets(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1"), sig: make([]byte, 64)})
	// The test's clock moves only once every goroutine waits on it, and a
	// connection kept for later waits on the network.
	ti.in.Fetch.Client.Transport.(*http.Transport).DisableKeepAlives = true
	feeds := func() int { return ti.fs.count("/mac/appcast.xml") }
	synctest.Test(t, func(t *testing.T) {
		ti.in.Now = nil
		var mu sync.Mutex
		var told []string
		tell := func(version, state, code string, at time.Time) error {
			mu.Lock()
			line := strings.TrimSpace(version + " " + state + " " + code)
			if !at.IsZero() {
				line += " " + at.Format(time.RFC3339)
			}
			told = append(told, line)
			mu.Unlock()
			return nil
		}
		last := func() string {
			mu.Lock()
			defer mu.Unlock()
			if len(told) == 0 {
				return ""
			}
			return told[len(told)-1]
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := NewRoot(ti.in, ti.in.Log, tell, ti.quiesce)
		done := make(chan error, 1)
		go func() { done <- r.Run(ctx) }()

		// What the daemon's pipe lets through is checked again.
		for _, v := range []string{"3.2.9", "v3.2.9", "3.3.0", "v3.3.0", "vv3.3.1", "latest", "3.3.1 now"} {
			r.Want(v)
			synctest.Wait()
		}
		if n := feeds(); n != 0 {
			t.Fatalf("the feed was read %d times for versions it won't install", n)
		}

		r.Want("v3.3.1") // as a release's tag names it: told bare
		synctest.Wait()
		if n := feeds(); n != 1 || !strings.HasPrefix(last(), "3.3.1 failed signature 2000-01-01T01:00:00Z") {
			t.Fatalf("first try: %d reads, told %s", n, last())
		}
		// Asked again, in the other form, it tries no sooner.
		r.Want("3.3.1")
		synctest.Wait()
		time.Sleep(59 * time.Minute)
		synctest.Wait()
		if n := feeds(); n != 1 {
			t.Fatalf("read the feed %d times within the hour", n)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if n := feeds(); n != 2 {
			t.Fatalf("an hour on: read the feed %d times", n)
		}
		time.Sleep(118 * time.Minute) // the second try was at 60 minutes
		synctest.Wait()
		if n := feeds(); n != 2 {
			t.Fatalf("within two hours of the second try: read the feed %d times", n)
		}

		// The worker's server no longer runs another version.
		r.Want("")
		synctest.Wait()
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if n := feeds(); n != 2 {
			t.Fatalf("read the feed %d times for a version nobody asks for", n)
		}

		ti.fs.mu.Lock()
		ti.fs.releases = nil
		ti.fs.mu.Unlock()
		ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
		r.Want("3.3.1")
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("once installed: %v", err)
			}
		default:
			t.Fatal("still running once installed")
		}
		if ti.installed() != "3.3.1" {
			t.Errorf("installed %q", ti.installed())
		}
	})
}
