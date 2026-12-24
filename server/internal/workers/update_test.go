package workers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

// updateIn is the version update.json in dir names, "" when there is none.
func updateIn(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, updateFile)) //nolint:gosec // G304: the test's own file
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	var u Update
	if err != nil || json.Unmarshal(b, &u) != nil || u.Version == "" {
		t.Fatalf("update.json: %s %v", b, err)
	}
	return u.Version
}

// statusUpdate is the version the status says to update to, "" for none.
func statusUpdate(c *Client) string {
	if u := c.Status().Update; u != nil {
		return u.Version
	}
	return ""
}

// A worker never moves to a version before the floor, the first whose
// workers join by approval: one before it has no worker to run, so an app
// that installed it would be left with a service that never starts again.
// Below the floor, whether announced, said in refusing an ask or signed by
// the server the worker pinned, it writes no update.json, says nothing to
// install, and says the server needs updating (ErrVersion). From the floor
// on it follows its server's exact version, older or newer.
func TestUpdateFloor(t *testing.T) {
	t.Parallel()
	_, real := NewOwnKey()
	answer := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	hello := func(t *testing.T, worker, server string) (*Client, string) {
		t.Helper()
		addr := impostor(t, func(w http.ResponseWriter, req helloRequest) { answer(w, helloSigned(real, req, server, server)) })
		dir := t.TempDir()
		c := NewClient(ClientConfig{Server: addr, Name: "attic", Version: worker, Install: InstallMacApp, Dir: dir, Caps: nvenc})
		c.makeOwnKey()
		c.stMu.Lock()
		c.pin, c.approved = publicOf(real), true
		c.saveServerLocked()
		c.stMu.Unlock()
		if _, err := c.hello(context.Background()); err != nil {
			t.Fatal(err)
		}
		return c, dir
	}
	for _, tc := range []struct{ what, worker, server, want string }{
		{"a server below the floor, signed", "3.4.0", "3.2.2", ""},
		{"a server at the floor, older than the worker", "3.4.0", "3.3.0", "3.3.0"},
		{"a pre-release of the floor", "3.4.0", "3.3.0-beta.1", "3.3.0-beta.1"},
		{"a server above the worker", "3.3.0", "3.5.0", "3.5.0"},
		{"a server on the worker's version", "3.3.0", "3.3.0", ""},
		// A release build is stamped with its tag: compared and written
		// bare, whichever side is.
		{"both stamped", "v3.3.0", "v3.4.0", "3.4.0"},
		{"a stamped worker, a bare server", "v3.4.0", "3.3.0", "3.3.0"},
		{"a bare worker, a stamped server", "3.3.0", "v3.4.0", "3.4.0"},
		{"one version, stamped on one side", "3.4.0", "v3.4.0", ""},
		{"one version, stamped on the other", "v3.4.0", "3.4.0", ""},
		{"stamped below the floor", "v3.4.0", "v3.2.2", ""},
		{"a leading zero, signed", "3.4.0", "03.5.0", ""},
		{"a leading zero in the minor number", "3.4.0", "3.05.0", ""},
		{"a leading zero in the pre-release", "3.4.0", "3.5.0-beta.01", ""},
	} {
		t.Run(tc.what, func(t *testing.T) {
			t.Parallel()
			c, dir := hello(t, tc.worker, tc.server)
			if got := updateIn(t, dir); got != tc.want {
				t.Errorf("update.json names %q, want %q", got, tc.want)
			}
			if got := statusUpdate(c); got != tc.want {
				t.Errorf("the status's update is %q, want %q", got, tc.want)
			}
			// A version that is no release's (a development build's, or
			// one with a leading zero) is no error, and nothing to install.
			bare := floor.Bare(tc.server)
			below := floor.Release(bare) && !floor.Reached(bare)
			if st := c.Status(); (st.Error == ErrVersion) != below || st.Server == nil || st.Server.Version != floor.Bare(tc.server) {
				t.Errorf("the status: %+v", st)
			}
		})
	}

	// Announced below the floor, by the server the person chose: shown,
	// with the error, and nothing to install.
	dir := t.TempDir()
	c := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc})
	if _, err := c.Follow(ServerChoice{ID: serverID}); err != nil {
		t.Fatal(err)
	}
	c.follow(t.Context(), ServerRef{ID: serverID, Address: "http://192.0.2.17:27587", Version: "3.2.2"})
	if st := c.Status(); st.Error != ErrVersion || st.Update != nil || updateIn(t, dir) != "" {
		t.Errorf("announced below the floor: %+v", st)
	}
	c.follow(t.Context(), ServerRef{ID: serverID, Address: "http://192.0.2.17:27587", Version: "v3.2.1"})
	if st := c.Status(); st.Error != ErrVersion || st.Server == nil || st.Server.Version != "3.2.1" {
		t.Errorf("announced stamped: %+v", st)
	}

	// Said below the floor in refusing the ask of a machine in setup, to
	// the server the person chose: the same.
	f := newFakeServer(t, "old")
	f.refuse = &askRefusal{Error: refusedVersion, Message: "update", ServerVersion: "3.2.2", RetryAfter: 60}
	dir = t.TempDir()
	c = runWorker(t, ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc})
	if _, err := c.Follow(ServerChoice{Address: f.url}); err != nil {
		t.Fatal(err)
	}
	st := waitStatus(t, c, "refused for its version", func(st ControlStatus) bool { return st.Error == ErrVersion })
	if st.Update != nil || st.Server == nil || st.Server.Version != "3.2.2" || updateIn(t, dir) != "" {
		t.Errorf("refused by a server below the floor: %+v", st)
	}
}

// What the worker updates to comes from two places only: a verified hello
// from the server it pinned, or, in setup with no key yet, the answer of
// the server the person chose on the control address, as a new app has to
// match its server before it can ask. An announcement alone, a server the
// worker was configured with, and anything unsigned once there is a key
// say nothing to install, in any state: the Mac app acts on the status's
// update whatever the state.
func TestUpdateOnlyFromTheServersWord(t *testing.T) {
	t.Parallel()
	// Setup, for the server the person chose.
	f := newFakeServer(t, "s")
	f.refuse = &askRefusal{Error: refusedVersion, Message: "update", ServerVersion: "3.3.1", RetryAfter: 60}
	dir := t.TempDir()
	c := runWorker(t, ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc})
	if _, err := c.Follow(ServerChoice{Address: f.url}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, c, "refused for its version", func(st ControlStatus) bool { return st.Error == ErrVersion })
	if got, file := statusUpdate(c), updateIn(t, dir); got != "3.3.1" || file != "3.3.1" {
		t.Errorf("setup for the server chosen: status %q, update.json %q", got, file)
	}

	// The same refusal from the server the worker was configured with:
	// nobody chose it on the control address.
	dir = t.TempDir()
	c = runWorker(t, ClientConfig{Server: f.url, Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc})
	waitStatus(t, c, "refused for its version", func(st ControlStatus) bool { return st.Error == ErrVersion })
	if got, file := statusUpdate(c), updateIn(t, dir); got != "" || file != "" {
		t.Errorf("a configured server's refusal: status %q, update.json %q", got, file)
	}

	// A joined worker, with its key: unsigned answers say other versions
	// (the join's reply, orders, a refusal to ask, an announcement), and
	// none is a version to install, whatever the state.
	dir = t.TempDir()
	c = NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc})
	c.makeOwnKey()
	if _, err := c.Follow(ServerChoice{ID: serverID, Address: "http://192.0.2.17:27587"}); err != nil {
		t.Fatal(err)
	}
	c.stMu.Lock()
	c.approved = true
	c.offeredVersionLocked("3.3.1")
	c.noteVersionLocked("3.3.2")
	c.stMu.Unlock()
	c.follow(t.Context(), ServerRef{ID: serverID, Address: "http://192.0.2.17:27587", Version: "3.3.3"})
	for _, state := range WorkerStates {
		c.set(t.Context(), func(st *ControlStatus) { st.State = state })
		if got := statusUpdate(c); got != "" {
			t.Errorf("%s, after unsigned answers: update %q", state, got)
		}
	}
	if file := updateIn(t, dir); file != "" {
		t.Errorf("update.json from unsigned answers: %q", file)
	}
	signed(c, "3.3.4")
	if got, file := statusUpdate(c), updateIn(t, dir); got != "3.3.4" || file != "3.3.4" {
		t.Errorf("once signed: status %q, update.json %q", got, file)
	}
}

// With updating automatically off, the worker writes no update.json and
// takes back one it wrote, so nothing installs by itself, while the status
// still says which version the server needs, for the app to offer. The
// setting is kept in the worker's folder, the limited token may change
// it, and a root process told through WantUpdate hears each change.
func TestAutoUpdate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var mu sync.Mutex
	var told []string
	want := func(v string) { mu.Lock(); told = append(told, v); mu.Unlock() }
	c := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc, WantUpdate: want})
	signed(c, "3.3.1")
	if updateIn(t, dir) != "3.3.1" || c.Status().AutoUpdate != nil {
		t.Fatalf("on: %+v", c.Status())
	}
	off, on := false, true
	if _, err := c.ChangeSettings(context.Background(), SettingsChange{AutoUpdate: &off}); err != nil {
		t.Fatal(err)
	}
	st := c.Status()
	if file := updateIn(t, dir); file != "" || st.AutoUpdate == nil || *st.AutoUpdate || statusUpdate(c) != "3.3.1" {
		t.Errorf("turned off: update.json %q, %+v", file, st)
	}
	if _, err := os.Stat(filepath.Join(dir, noAutoUpdateFile)); err != nil {
		t.Errorf("the setting isn't kept: %v", err)
	}
	signed(c, "3.3.2")
	if file := updateIn(t, dir); file != "" || statusUpdate(c) != "3.3.2" {
		t.Errorf("off, with another version signed: update.json %q", file)
	}
	if _, err := c.ChangeSettings(context.Background(), SettingsChange{AutoUpdate: &on}); err != nil {
		t.Fatal(err)
	}
	if file := updateIn(t, dir); file != "3.3.2" || c.Status().AutoUpdate != nil {
		t.Errorf("back on: update.json %q, %+v", file, c.Status())
	}
	mu.Lock()
	if !slices.Equal(told, []string{"3.3.1", "", "3.3.2"}) {
		t.Errorf("told %q", told)
	}
	mu.Unlock()

	// Kept: a worker started with it off takes back an update.json left
	// from before.
	if _, err := c.ChangeSettings(context.Background(), SettingsChange{AutoUpdate: &off}); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, updateFile), `{"version":"3.3.2"}`, true); err != nil {
		t.Fatal(err)
	}
	again := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc})
	if st := again.Status(); st.AutoUpdate == nil || *st.AutoUpdate || updateIn(t, dir) != "" {
		t.Errorf("started with it off: %+v, update.json %q", st, updateIn(t, dir))
	}

	// The token every user may read changes it.
	h := controlHandler(again, "admin", "user")
	req := httptest.NewRequest(http.MethodPost, ControlPrefix+"/settings", strings.NewReader(`{"autoUpdate":true}`))
	req.Header.Set("Authorization", "Bearer user")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || again.Status().AutoUpdate != nil {
		t.Errorf("turned on with the users' token: %d %s", rec.Code, rec.Body)
	}
}

// What installs an update (the Mac's launch daemon over its pipe, or the
// updater an app starts, on the control address with the full token) says
// how it goes, and the status's update shows it while it names that
// version: a state the worker knows, and an error code, its detail and a
// time to try again with failed alone.
func TestUpdateState(t *testing.T) {
	t.Parallel()
	c := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: t.TempDir(), Caps: nvenc})
	signed(c, "3.3.1")
	rev := c.Status().Rev
	if err := c.SetUpdateState("3.3.1", UpdateDownloading, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if u := c.Status().Update; u == nil || u.State != UpdateDownloading || c.Status().Rev == rev {
		t.Errorf("downloading: %+v", u)
	}
	at := time.Date(2026, 12, 19, 21, 20, 0, 0, time.UTC)
	if err := c.SetUpdateState("3.3.1", UpdateFailed, "signature", "", &at); err != nil {
		t.Fatal(err)
	}
	if u := c.Status().Update; u.State != UpdateFailed || u.Error != "signature" || u.RetryAt == nil || !u.RetryAt.Equal(at) {
		t.Errorf("failed: %+v", u)
	}
	for _, bad := range []UpdateReport{
		{Version: "3.3.1", State: "rebooting"},
		{Version: "3.3.1", State: "Failed"},
		{Version: "3.3.1", State: UpdateFailed, Error: "Not A Code"},
		{Version: "3.3.1", State: UpdateDownloading, Error: "download"},
		{Version: "3.3.1", State: UpdateInstalling, RetryAt: &at},
		{Version: "vv3.3.1", State: UpdateInstalling},
		{Version: "3.3", State: UpdateInstalling},
		{Version: "3.3.1", State: UpdateFailed, Detail: "too_old"},
		{Version: "3.3.1", State: UpdateFailed, Error: "not_out", Detail: "Too Old"},
		{Version: "3.3.1", State: UpdateWaiting, Detail: "too_old"},
		{Version: "03.3.1", State: UpdateInstalling},
	} {
		if err := c.SetUpdateState(bad.Version, bad.State, bad.Error, bad.Detail, bad.RetryAt); !errors.Is(err, ErrSetting) {
			t.Errorf("%+v taken: %v", bad, err)
		}
	}
	if u := c.Status().Update; u.State != UpdateFailed || u.Error != "signature" || u.Detail != "" {
		t.Errorf("after refusals: %+v", u)
	}
	// A detail says more of the error: an older version than the feed
	// keeps never comes.
	if err := c.SetUpdateState("3.3.1", UpdateFailed, "not_out", "too_old", &at); err != nil {
		t.Fatal(err)
	}
	rev = c.Status().Rev
	if u := c.Status().Update; u.Error != "not_out" || u.Detail != "too_old" || u.RetryAt == nil {
		t.Errorf("with a detail: %+v", u)
	}
	if err := c.SetUpdateState("3.3.1", UpdateFailed, "not_out", "", &at); err != nil || c.Status().Update.Detail != "" || c.Status().Rev == rev {
		t.Errorf("without it again: %v %+v", err, c.Status().Update)
	}
	if err := c.SetUpdateState("3.3.1", UpdateFailed, "limit", "", &at); err != nil || c.Status().Update.Error != "limit" {
		t.Errorf("as many installs as allowed: %v %+v", err, c.Status().Update)
	}
	// The version a release build is stamped with is the same one.
	if err := c.SetUpdateState("v3.3.1", UpdateInstalling, "", "", nil); err != nil || c.Status().Update.State != UpdateInstalling {
		t.Errorf("stamped: %v %+v", err, c.Status().Update)
	}
	// About another version than the one the status names: not shown.
	_ = c.SetUpdateState("3.3.2", UpdateInstalling, "", "", nil)
	if u := c.Status().Update; u.Version != "3.3.1" || u.State != "" || u.RetryAt != nil {
		t.Errorf("another version's state: %+v", u)
	}
	_ = c.SetUpdateState("3.3.1", UpdateWaiting, "", "", nil)
	_ = c.SetUpdateState("3.3.1", UpdateFailed, "not_out", "too_old", nil)
	_ = c.SetUpdateState("", "", "", "", nil)
	if u := c.Status().Update; u.State != "" || u.Error != "" || u.Detail != "" {
		t.Errorf("cleared: %+v", u)
	}

	// A held program says how installing goes whatever update.json names,
	// none included, and only while held.
	held := NewClient(ClientConfig{Name: "attic", Version: "3.3.1", Install: InstallMacApp, Dir: t.TempDir(), Caps: nvenc})
	back := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	if err := held.SetUpdateState("3.3.2", UpdateFailed, "not_signed", "put_back", &back); err != nil {
		t.Fatal(err)
	}
	if u := held.Status().Update; u != nil {
		t.Errorf("not held, nothing to update to: %+v", u)
	}
	rev = held.Status().Rev
	held.Hold(true)
	if u := held.Status().Update; u == nil || u.Version != "3.3.2" || u.State != UpdateFailed || u.Error != "not_signed" || u.Detail != "put_back" ||
		u.RetryAt == nil || !u.RetryAt.Equal(back) || held.Status().Rev == rev {
		t.Errorf("held: %+v", u)
	}
	signed(held, "3.3.3")
	if u := held.Status().Update; u == nil || u.Version != "3.3.2" || u.Detail != "put_back" {
		t.Errorf("held, with another version to update to: %+v", u)
	}
	held.Hold(false)
	if u := held.Status().Update; u == nil || u.Version != "3.3.3" || u.State != "" {
		t.Errorf("no longer held: %+v", u)
	}

	// On the control address, with the full token.
	h := controlHandler(c, "admin", "user")
	post := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, ControlPrefix+"/update", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := post(`{"version":"3.3.1","state":"waiting_for_plays"}`); code != http.StatusOK || c.Status().Update.State != UpdateWaiting {
		t.Errorf("reported: %d %+v", code, c.Status().Update)
	}
	if code := post(`{"version":"3.3.1","state":"waiting"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("a state it doesn't know: %d", code)
	}
	if code := post(`{"version":"3.3.1","state":"failed","error":"not_out","detail":"too_old","retryAt":"2026-12-19T21:20:00Z"}`); code != http.StatusOK ||
		c.Status().Update.Detail != "too_old" || c.Status().Update.Error != "not_out" {
		t.Errorf("reported with a detail: %d %+v", code, c.Status().Update)
	}
	if code := post(`{"version":"3.3.1","state":"failed","detail":"too_old"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("a detail with no error: %d", code)
	}
}
