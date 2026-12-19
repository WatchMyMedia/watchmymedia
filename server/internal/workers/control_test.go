package workers

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

//go:embed testdata/control-status.json
var goldenStatus []byte

//go:embed testdata/control-status-minimal.json
var minimalStatus []byte

//go:embed testdata/worker-floor.txt
var floorFile string

// The floor is one release version and a newline, in the file the Mac and
// Windows apps' tests and the release workflow read, and the program's
// constant is the same.
func TestUpdateFloorFile(t *testing.T) {
	if floorFile != UpdateFloor+"\n" || !floor.Release(UpdateFloor) || strings.Contains(UpdateFloor, "-") {
		t.Errorf("testdata/worker-floor.txt holds %q, the program %q: one release version, no pre-release, and a newline", floorFile, UpdateFloor)
	}
	for v, at := range map[string]bool{"3.3.0": true, "3.3.0-beta.1": true, "3.3.1": true, "3.10.0": true, "4.0.0": true, "10.0.0": true,
		"3.2.3": false, "3.2.99": false, "2.9.9": false, "3.2.3-rc.1": false, "v3.3.0": false, "3.3": false, "": false} {
		if floor.Reached(v) != at {
			t.Errorf("floor.Reached(%q) = %v", v, !at)
		}
	}
	// A release build is stamped with its tag: bare, it is the release's
	// version, and a v is dropped once only.
	for v, bare := range map[string]string{"v3.3.0": "3.3.0", "3.3.0": "3.3.0", "vv3.3.0": "v3.3.0", "": "", "v": ""} {
		if got := floor.Bare(v); got != bare {
			t.Errorf("floor.Bare(%q) = %q, want %q", v, got, bare)
		}
	}
	if !floor.Reached(floor.Bare("v3.3.0")) || floor.Reached(floor.Bare("vv3.3.0")) || !floor.Same("v3.4.0", "3.4.0") || floor.Same("v3.4.0", "3.4.1") {
		t.Error("stamped versions compare unlike bare ones")
	}
}

// TestControlStatusGolden decodes the status every field of which the
// golden file fills, as the Mac and Windows apps' tests decode the same
// file, and writes it back the same: the three sides can't drift.
func TestControlStatusGolden(t *testing.T) {
	dec := json.NewDecoder(bytes.NewReader(goldenStatus))
	dec.DisallowUnknownFields()
	var st ControlStatus
	if err := dec.Decode(&st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if empty := emptyFields(reflect.ValueOf(st), "status"); len(empty) > 0 {
		t.Errorf("the golden status leaves out %v: fill every field, so each side decodes it", empty)
	}
	if !slices.Contains(WorkerStates, st.State) || !slices.Contains(SetupErrors, st.Error) {
		t.Errorf("state %q or error %q is not one the apps know", st.State, st.Error)
	}
	out, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(out, '\n'), goldenStatus) {
		t.Errorf("the status doesn't encode as the golden file has it:\n%s", out)
	}
}

// TestControlStatusMinimal decodes the golden file's twin, which has only
// the fields every status has: every other field is optional on each side.
// A status with nothing optional set encodes as it.
func TestControlStatusMinimal(t *testing.T) {
	dec := json.NewDecoder(bytes.NewReader(minimalStatus))
	dec.DisallowUnknownFields()
	var st ControlStatus
	if err := dec.Decode(&st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := ControlStatus{Rev: 1, State: Finding, Name: "attic"}
	if !reflect.DeepEqual(st, want) {
		t.Errorf("decoded %+v", st)
	}
	out, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(out, '\n'), minimalStatus) {
		t.Errorf("a status with nothing optional encodes as:\n%s", out)
	}
}

// emptyFields names the fields of v left at their zero value, nested
// structs' too.
func emptyFields(v reflect.Value, path string) []string {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return []string{path}
		}
		if v = v.Elem(); v.Kind() == reflect.Bool {
			return nil // present, as false says something too (autoUpdate)
		}
	}
	if v.Kind() != reflect.Struct || v.Type().PkgPath() == "time" {
		if v.IsZero() {
			return []string{path}
		}
		return nil
	}
	var out []string
	for i := range v.NumField() {
		out = append(out, emptyFields(v.Field(i), path+"."+v.Type().Field(i).Name)...)
	}
	return out
}

// The control address answers only with its token, from control.json
// readable by the worker's user alone: the status, held until it changes,
// and each change an app makes, refused with a reason it can act on.
func TestControlAddress(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := NewClient(ClientConfig{Name: "attic", Version: "test", Dir: dir, Caps: nvenc})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop, err := ServeControl(ctx, c, dir, testLog)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	// Where there are two files, the full token is in the admins' file.
	file := filepath.Join(dir, ControlFile)
	if twoControlFiles {
		file = filepath.Join(dir, ControlAdminFile)
	}
	b, err := os.ReadFile(file) //nolint:gosec // G304: the test's own file
	var info ControlInfo
	if err != nil || json.Unmarshal(b, &info) != nil || !strings.HasPrefix(info.Address, "http://127.0.0.1:") || len(info.Token) < 32 {
		t.Fatalf("control.json: %s %v", b, err)
	}
	if fi, _ := os.Stat(file); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("control.json is %v", fi.Mode())
	}
	call := func(method, path, token, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, info.Address+ControlPrefix+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b
	}
	status := func(method, path, body string) ControlStatus {
		t.Helper()
		code, b := call(method, path, info.Token, body)
		var st ControlStatus
		if code != http.StatusOK || json.Unmarshal(b, &st) != nil {
			t.Fatalf("%s %s: %d %s", method, path, code, b)
		}
		return st
	}
	refused := func(method, path, body string, want int, why string) {
		t.Helper()
		code, b := call(method, path, info.Token, body)
		var r controlRefusal
		if code != want || json.Unmarshal(b, &r) != nil || r.Error != why || r.Message == "" {
			t.Errorf("%s %s %s: %d %s, want %d %s", method, path, body, code, b, want, why)
		}
	}

	for _, token := range []string{"", "wrong"} {
		if code, _ := call(http.MethodGet, "/status", token, ""); code != http.StatusUnauthorized {
			t.Errorf("token %q: %d", token, code)
		}
	}
	st := status(http.MethodGet, "/status", "")
	if st.State != Finding || st.Name != "attic" || st.Server != nil {
		t.Errorf("the status: %+v", st)
	}

	// A request for the status after its rev is held until it changes.
	held := make(chan ControlStatus)
	go func() { held <- status(http.MethodGet, "/status?after="+strconv.FormatUint(st.Rev, 10), "") }()
	changed := status(http.MethodPost, "/settings", `{"paused":true,"maxPlays":3,"name":"Cellar"}`)
	if !changed.Paused || changed.MaxPlays != 3 || changed.Name != "Cellar" || changed.Rev <= st.Rev {
		t.Errorf("changed before it joins: %+v", changed)
	}
	if got := <-held; got.Rev <= st.Rev || got.Name != "Cellar" {
		t.Errorf("held until: %+v", got)
	}
	// On Windows the token every user may read, in control.json, reads the
	// status and is refused choosing a server.
	if twoControlFiles {
		b, err := os.ReadFile(filepath.Join(dir, ControlFile)) //nolint:gosec // G304: the test's own file
		var user ControlInfo
		if err != nil || json.Unmarshal(b, &user) != nil || user.Token == "" || user.Token == info.Token {
			t.Fatalf("the users' control.json: %s %v", b, err)
		}
		if code, _ := call(http.MethodGet, "/status", user.Token, ""); code != http.StatusOK {
			t.Errorf("the status with the users' token: %d", code)
		}
		if code, _ := call(http.MethodPost, "/server", user.Token, `{"address":"http://192.0.2.17:27587"}`); code != http.StatusForbidden {
			t.Errorf("choosing a server with the users' token: %d", code)
		}
	}

	refused(http.MethodPost, "/settings", `{"maxPlays":99}`, http.StatusUnprocessableEntity, "invalid")
	refused(http.MethodPost, "/settings", `{"name":"requests"}`, http.StatusUnprocessableEntity, "invalid")
	refused(http.MethodPost, "/settings", `{"name":`, http.StatusBadRequest, "invalid")
	refused(http.MethodPost, "/server", `{}`, http.StatusUnprocessableEntity, "invalid")
	refused(http.MethodPost, "/server", `{"address":"http://192.0.2.17:27587/api"}`, http.StatusUnprocessableEntity, "invalid")
	if st := status(http.MethodPost, "/server", `{"address":"http://192.0.2.17:27587"}`); st.State != Finding || st.Server == nil || st.Server.Address != "http://192.0.2.17:27587" {
		t.Errorf("following another server: %+v", st)
	}
	if st := status(http.MethodPost, "/ask-again", ""); st.State != Asking {
		t.Errorf("asking again: %+v", st)
	}
	if st := status(http.MethodPost, "/retest", ""); st.State != Asking {
		t.Errorf("testing again, not running: %+v", st)
	}
	if st := status(http.MethodPost, "/leave", ""); st.State != Finding || st.Server != nil {
		t.Errorf("leaving: %+v", st)
	}

	cancel()
	eventually(t, "control.json stayed once it stopped", func() bool {
		_, err := os.Stat(file)
		return errors.Is(err, os.ErrNotExist)
	})
}

// A request for the status is held up to pollWait when nothing changes,
// and answered at once when something does.
func TestControlStatusHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
		h := controlHandler(c, "token", "")
		get := func(after uint64) (ControlStatus, time.Duration) {
			req := httptest.NewRequest(http.MethodGet, ControlPrefix+"/status?after="+strconv.FormatUint(after, 10), nil)
			req.Header.Set("Authorization", "Bearer token")
			rec := httptest.NewRecorder()
			start := time.Now()
			h.ServeHTTP(rec, req)
			var st ControlStatus
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &st) != nil {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			return st, time.Since(start)
		}
		rev := c.Status().Rev
		if st, took := get(rev); took != pollWait || st.Rev != rev {
			t.Errorf("unchanged: rev %d after %v", st.Rev, took)
		}
		go func() {
			time.Sleep(time.Second)
			c.set(func(st *ControlStatus) { st.State = Asking })
		}()
		if st, took := get(rev); took != time.Second || st.Rev != rev+1 || st.State != Asking {
			t.Errorf("changed: %+v after %v", st, took)
		}
		if st, took := get(rev); took != 0 || st.Rev != rev+1 {
			t.Errorf("already past: rev %d after %v", st.Rev, took)
		}
	})
}

// The token every user of a Windows PC may read reads the status, changes
// settings and retests; asking again, choosing a server and leaving take
// the administrators' token.
func TestControlUserToken(t *testing.T) {
	t.Parallel()
	c := NewClient(ClientConfig{Name: "attic", Version: "test", Caps: nvenc})
	h := controlHandler(c, "admin", "user")
	call := func(method, path, token string) int {
		req := httptest.NewRequest(method, ControlPrefix+path, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, path := range []string{"/settings", "/retest"} {
		if status := call(http.MethodPost, path, "user"); status != http.StatusOK {
			t.Errorf("%s with the user's token: %d", path, status)
		}
	}
	if status := call(http.MethodGet, "/status", "user"); status != http.StatusOK {
		t.Errorf("the status with the user's token: %d", status)
	}
	for _, path := range []string{"/ask-again", "/server", "/leave", "/update", "/redeem"} {
		if status := call(http.MethodPost, path, "user"); status != http.StatusForbidden {
			t.Errorf("%s with the user's token: %d", path, status)
		}
	}
	if status := call(http.MethodPost, "/ask-again", "admin"); status != http.StatusOK {
		t.Errorf("asking again with the administrators' token: %d", status)
	}
	if status := call(http.MethodGet, "/status", "neither"); status != http.StatusUnauthorized {
		t.Errorf("another token: %d", status)
	}
}
