package api

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/danielgtaylor/huma/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/workers"
)

// fictionalWorkersKey is the configuration's workers key in these tests.
const fictionalWorkersKey = "fictional-workers-key-for-tests"

// workersEnv is a test server with transcoding workers: its pool, the
// pool's routes for workers to join at, and what the server logged.
type workersEnv struct {
	*testEnv
	pool *workers.Server
	join *httptest.Server
	log  *syncBuffer
}

// newWorkersServer starts a server whose version is v3.3.0, with the
// configuration's key when configKey is set, and placement as the
// configuration's when it is set. adjust changes the rest of Deps.
func newWorkersServer(t *testing.T, configKey string, placement workers.Placement, adjust func(*Deps)) *workersEnv {
	t.Helper()
	env := &workersEnv{log: &syncBuffer{}}
	log := slog.New(slog.NewTextHandler(env.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	env.testEnv = newTestServerWith(t, func(d *Deps) {
		d.Version, d.Log = "v3.3.0", log
		keys, err := workers.NewKeyring(t.Context(), d.Queries, configKey)
		if err != nil {
			t.Fatal(err)
		}
		env.pool, err = workers.NewServer(t.Context(), workers.Options{Keys: keys, Queries: d.Queries, Settings: d.Settings, Version: d.Version, Log: log,
			Local: func(*http.Request) bool { return true }, Placement: placement, Bus: d.Bus})
		if err != nil {
			t.Fatal(err)
		}
		d.Workers = env.pool
		if adjust != nil {
			adjust(d)
		}
	})
	env.join = httptest.NewServer(env.pool)
	t.Cleanup(env.join.Close)
	t.Cleanup(env.pool.Close)
	return env
}

// joinWorker joins a worker called name, converting with libx264, as a
// worker of the version before the server's does: with the key itself,
// which such a worker sends in place of a proof (the workers package tests
// the proof). It is listed as needing an update, and stays joined for as
// long as a worker that stops asking for orders is, 15 seconds.
func joinWorker(t *testing.T, e *workersEnv, name string) {
	t.Helper()
	caps, err := playback.MarshalCapabilities(playback.Capabilities{Encoder: "libx264", HWAccel: "software"})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"key": fictionalWorkersKey, "name": name, "version": "v3.2.9", "capabilities": json.RawMessage(caps)})
	if r := doJSON(t, nil, http.MethodPost, e.join.URL+workers.Prefix+"/join", string(body), nil); r.StatusCode != http.StatusOK {
		t.Fatalf("join: %d %s", r.StatusCode, r.Body)
	}
}

func workerURL(srv *testEnv, name string, rest ...string) string {
	return srv.URL + "/api/settings/workers/" + url.PathEscape(name) + strings.Join(rest, "")
}

// A server that never had a workers key answers the hub from memory with
// this server alone, which is the page as it was.
func TestWorkersHubWithNoKey(t *testing.T) {
	t.Parallel()
	pm := playback.NewManager("ffmpeg", t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 3, slog.New(slog.DiscardHandler))
	t.Cleanup(pm.StopAll)
	srv := newWorkersServer(t, "", "", func(d *Deps) { d.Playback = pm })
	var hub WorkersHub
	if r := doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub); r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	if hub.HasKey || len(hub.Workers) != 0 || len(hub.Keys) != 0 || hub.Placement != "workers_first" || hub.PlacementFromConfig ||
		hub.Server.Name != "" || !hub.Server.Converts || hub.Server.Limit != 3 || hub.Server.Used != 0 ||
		hub.Server.Capabilities == nil || hub.Server.Capabilities.Encoder != "libx264" ||
		hub.Version != "v3.3.0" || hub.Image != "ghcr.io/watchmymedia/watchmymedia:3.3.0" {
		t.Errorf("%+v", hub)
	}
	// The addresses offered are this server's own on the local network.
	for _, a := range hub.Addresses {
		if !strings.HasPrefix(a, "http://") || strings.Contains(a, "127.0.0.1") {
			t.Errorf("address %q", a)
		}
	}
	// The lines name the server by its ID, an address and its key, which
	// the worker pins before it asks.
	if len(hub.Addresses) > 0 {
		want := srv.pool.ID() + "," + hub.Addresses[0] + "," + srv.pool.PublicKey()
		if c := hub.Commands; c == nil || srv.pool.PublicKey() == "" || !strings.HasSuffix(c.Linux, " --server "+want) ||
			!strings.Contains(c.Docker, "WATCHMYMEDIA_WORKER_SERVER="+want+" ") {
			t.Errorf("the lines don't name the server by its key: %+v", hub.Commands)
		}
	}
	// A server built without workers answers the same.
	plain := newTestServer(t)
	if r := doJSON(t, plain.client, "GET", plain.URL+"/api/settings/workers", "", &hub); r.StatusCode != 200 || hub.HasKey || len(hub.Workers) != 0 {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	for _, path := range []string{"/settings/workers/attic", "/settings/worker-placement"} {
		if r := doJSON(t, plain.client, "PUT", plain.URL+"/api"+path, `{"placement":"server_first"}`, nil); r.StatusCode != http.StatusServiceUnavailable && r.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s without workers: %d %s", path, r.StatusCode, r.Body)
		}
	}
}

// Members are refused every workers route, as every admin route is.
func TestWorkersRoutesRefuseMembers(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, fictionalWorkersKey, "", nil)
	member, _ := securityTestUser(t, srv.testEnv, "member")
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/settings/workers", ""},
		{"GET", "/settings/workers/attic", ""},
		{"PATCH", "/settings/workers/attic", `{"paused":true}`},
		{"POST", "/settings/workers/attic/test", ""},
		{"DELETE", "/settings/workers/attic", ""},
		{"PUT", "/settings/worker-placement", `{"placement":"server_first"}`},
		{"POST", "/settings/worker-keys", `{"name":"Den","how":"docker","gpu":"intel","server":"http://192.168.1.10:27587"}`},
		{"POST", "/settings/worker-files", `{"key":"` + fictionalWorkersKey + `","how":"docker","gpu":"intel","server":"http://192.168.1.10:27587"}`},
		{"DELETE", "/settings/worker-keys/1", ""},
		{"GET", "/settings/workers/requests", ""},
		{"POST", "/settings/workers/requests/abc/approve", `{"code":"K7PX"}`},
		{"POST", "/settings/workers/requests/abc/turn-away", ""},
		{"POST", "/settings/workers/requests/abc/grant", `{}`},
		{"DELETE", "/settings/workers/requests/abc/grant", ""},
		{"DELETE", "/settings/workers/holds/abc", ""},
	} {
		r := doJSON(t, member, c.method, srv.URL+"/api"+c.path, c.body, nil)
		if _, detail := problemOf(r); r.StatusCode != http.StatusForbidden || detail != "admin only" {
			t.Errorf("%s %s: %d %s", c.method, c.path, r.StatusCode, r.Body)
		}
	}
}

// Making a key gives it once, with the file that starts a worker with it:
// the key is in neither the database in clear nor the log. An address
// workers can't join from is refused before any key is made.
func TestMakeWorkerKey(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, "", "", nil)
	keys := func() []WorkerKey {
		var hub WorkersHub
		doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
		return hub.Keys
	}
	const lan = `"server":"http://192.168.1.10:27587"`
	for _, c := range []struct{ body, want string }{
		{`{"name":"Den","how":"docker","gpu":"intel","server":"http://203.0.113.9:27587"}`, workerAddressType},
		{`{"name":"Den","how":"docker","gpu":"intel","server":"http://100.101.102.103:27587"}`, workerAddressType},
		{`{"name":"Den","how":"docker","gpu":"intel","server":"http://192.168.1.10:27587/web"}`, workerAddressType},
		{`{"name":"Den","how":"kubernetes-dri","gpu":"nvidia",` + lan + `}`, ""},
		{`{"name":"Den","how":"nomad","gpu":"intel",` + lan + `}`, ""},
		{`{"name":"","how":"docker","gpu":"intel",` + lan + `}`, ""},
		{`{"name":"   ","how":"docker","gpu":"intel",` + lan + `}`, ""},
		{`{"name":"Den","how":"docker","gpu":"intel",` + lan + `,"library":true,"paths":[{"server":"/m","worker":"relative"}]}`, ""},
	} {
		r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/worker-keys", c.body, nil)
		if typ, _ := problemOf(r); r.StatusCode != http.StatusUnprocessableEntity || c.want != "" && typ != c.want {
			t.Errorf("%s: %d %s", c.body, r.StatusCode, r.Body)
		}
	}
	if k := keys(); len(k) != 0 {
		t.Fatalf("a refused request made a key: %+v", k)
	}

	var made MadeWorkerKey
	body := `{"name":"Den","how":"kubernetes","gpu":"nvidia","server":"192.168.1.10:27587","library":true,"paths":[{"server":"/m","worker":"/mnt/movies"}]}`
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/worker-keys", body, &made); r.StatusCode != http.StatusCreated {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	f := made.File
	if !strings.HasPrefix(made.Key, workers.KeyPrefix) || made.Info.Name != "Den" || made.Info.ID == 0 || made.Info.Configured || made.Info.Created == nil ||
		f.Name != "watchmymedia-workers.yaml" || f.Command != "kubectl apply -f watchmymedia-workers.yaml" ||
		!strings.Contains(f.Content, "key: "+`"`+made.Key+`"`) || !strings.Contains(f.Content, `"http://192.168.1.10:27587"`) ||
		!strings.Contains(f.Content, "ghcr.io/watchmymedia/watchmymedia:3.3.0") || !strings.Contains(f.Content, "nvidia.com/gpu: 1") ||
		!strings.Contains(f.Content, `mountPath: "/m"`) || !strings.Contains(f.Content, `path: "/mnt/movies"`) {
		t.Errorf("%+v\n%s", made, f.Content)
	}
	if k := keys(); len(k) != 1 || k[0].ID != made.Info.ID || k[0].Workers != 0 || k[0].Revoked != nil {
		t.Errorf("keys %+v", k)
	}
	if strings.Contains(srv.log.String(), made.Key) {
		t.Error("the key is in the log")
	}
	var clear int
	if err := srv.conn.QueryRowContext(t.Context(), `SELECT count(*) FROM worker_keys WHERE CAST(hash AS TEXT) LIKE ? OR name LIKE ?`, "%"+made.Key+"%", "%"+made.Key+"%").Scan(&clear); err != nil || clear != 0 {
		t.Errorf("the key is in the database in clear: %d, %v", clear, err)
	}

	// The same key, written for another way of starting the worker.
	var file WorkerFile
	body = `{"key":"` + made.Key + `","how":"compose","gpu":"intel","server":"http://192.168.1.10:27587"}`
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/worker-files", body, &file); r.StatusCode != 200 ||
		file.Name != "watchmymedia-worker.yaml" || !strings.Contains(file.Content, made.Key) || !strings.Contains(file.Content, "/dev/dri") {
		t.Errorf("%d %+v", r.StatusCode, file)
	}
	for _, body := range []string{
		`{"key":"wmw_not-one-of-ours","how":"compose","gpu":"intel","server":"http://192.168.1.10:27587"}`,
		`{"key":"` + made.Key + `","how":"compose","gpu":"intel","server":"http://198.51.100.20:27587"}`,
		`{"key":"` + made.Key + `","how":"kubernetes-dri","gpu":"none","server":"http://192.168.1.10:27587"}`,
	} {
		if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/worker-files", body, nil); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, r.StatusCode, r.Body)
		}
	}

	// Revoked, the key is listed as revoked and writes no file.
	if r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/settings/worker-keys/"+itoa(made.Info.ID), "", nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", r.StatusCode, r.Body)
	}
	if k := keys(); len(k) != 1 || k[0].Revoked == nil {
		t.Errorf("revoked %+v", k)
	}
	body = `{"key":"` + made.Key + `","how":"compose","gpu":"intel","server":"http://192.168.1.10:27587"}`
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/worker-files", body, nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a revoked key's file: %d", r.StatusCode)
	}
	// Revoking it again changes nothing; a key that isn't there is not found.
	if r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/settings/worker-keys/"+itoa(made.Info.ID), "", nil); r.StatusCode != http.StatusNoContent {
		t.Errorf("again: %d", r.StatusCode)
	}
	for _, id := range []string{"0", "999"} {
		if r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/settings/worker-keys/"+id, "", nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("key %s: %d %s", id, r.StatusCode, r.Body)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Away from home, making and revoking a key ask for the password; at home
// they don't.
func TestWorkerKeysAskForThePasswordAway(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, fictionalWorkersKey, "", remoteAdminDeps)
	makeBody := `{"name":"Den","how":"docker","gpu":"amd","server":"http://192.168.1.10:27587"}`
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/settings/worker-keys", makeBody},
		{"DELETE", "/settings/worker-keys/1", ""},
	} {
		r := doJSON(t, srv.client, c.method, srv.URL+"/api"+c.path, c.body, nil, remoteHTTPS...)
		if typ, _ := problemOf(r); r.StatusCode != http.StatusForbidden || typ != confirmPasswordType {
			t.Errorf("%s %s away: %d %s", c.method, c.path, r.StatusCode, r.Body)
		}
	}
	// The other workers routes don't ask.
	if r := doJSON(t, srv.client, "PUT", srv.URL+"/api/settings/worker-placement", `{"placement":"server_first"}`, nil, remoteHTTPS...); r.StatusCode != 200 {
		t.Errorf("placement away: %d %s", r.StatusCode, r.Body)
	}
	// At home, nothing is asked.
	var made MadeWorkerKey
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/worker-keys", makeBody, &made); r.StatusCode != http.StatusCreated {
		t.Fatalf("at home: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/auth/confirm", `{"password":"password1"}`, nil, remoteHTTPS...); r.StatusCode != 204 {
		t.Fatalf("confirm: %s", r.Body)
	}
	var again MadeWorkerKey
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/worker-keys", makeBody, &again, remoteHTTPS...); r.StatusCode != http.StatusCreated || again.Key == made.Key {
		t.Fatalf("confirmed: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/settings/worker-keys/"+itoa(again.Info.ID), "", nil, remoteHTTPS...); r.StatusCode != http.StatusNoContent {
		t.Fatalf("confirmed revoke: %d %s", r.StatusCode, r.Body)
	}
	// The configuration's key is changed in the configuration.
	r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/settings/worker-keys/0", "", nil)
	if typ, _ := problemOf(r); r.StatusCode != http.StatusConflict || typ != workerKeyConfiguredType {
		t.Errorf("the configuration's key: %d %s", r.StatusCode, r.Body)
	}
}

// The placement is the admin's, unless the configuration sets it.
func TestWorkerPlacement(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, fictionalWorkersKey, "", nil)
	var got WorkerPlacementBody
	if r := doJSON(t, srv.client, "PUT", srv.URL+"/api/settings/worker-placement", `{"placement":"workers_only"}`, &got); r.StatusCode != 200 || got.Placement != "workers_only" || got.PlacementFromConfig {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	var hub WorkersHub
	doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
	if hub.Placement != "workers_only" || !hub.HasKey || hub.Server.Converts || hub.Server.Name == "" || len(hub.Keys) != 1 || !hub.Keys[0].Configured {
		t.Errorf("%+v", hub)
	}
	if r := doJSON(t, srv.client, "PUT", srv.URL+"/api/settings/worker-placement", `{"placement":"anywhere"}`, nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("anywhere: %d", r.StatusCode)
	}

	fixed := newWorkersServer(t, fictionalWorkersKey, workers.ServerFirst, nil)
	r := doJSON(t, fixed.client, "PUT", fixed.URL+"/api/settings/worker-placement", `{"placement":"workers_only"}`, nil)
	if typ, _ := problemOf(r); r.StatusCode != http.StatusConflict || typ != placementConfiguredType {
		t.Errorf("configured: %d %s", r.StatusCode, r.Body)
	}
	doJSON(t, fixed.client, "GET", fixed.URL+"/api/settings/workers", "", &hub)
	if hub.Placement != "server_first" || !hub.PlacementFromConfig {
		t.Errorf("%+v", hub)
	}
}

// A worker that isn't listed is not found by any of its routes.
func TestNoSuchWorker(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, fictionalWorkersKey, "", nil)
	for _, c := range []struct{ method, rest, body string }{
		{"GET", "", ""}, {"PATCH", "", `{"paused":true}`}, {"PATCH", "", `{"maxPlays":2}`}, {"PATCH", "", `{"allowSoftware":true}`},
		{"POST", "/test", ""}, {"DELETE", "", ""},
	} {
		if r := doJSON(t, srv.client, c.method, workerURL(srv.testEnv, "Nobody's", c.rest), c.body, nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: %d %s", c.method, c.rest, r.StatusCode, r.Body)
		}
	}
	// Plays at once is 0 (Automatic) to 16, as every app offers it.
	if r := doJSON(t, srv.client, "PATCH", workerURL(srv.testEnv, "attic"), `{"maxPlays":17}`, nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a limit of 17: %d", r.StatusCode)
	}
	if r := doJSON(t, srv.client, "PATCH", workerURL(srv.testEnv, "attic"), `{"maxPlays":16}`, nil); r.StatusCode == http.StatusUnprocessableEntity {
		t.Errorf("a limit of 16 refused: %s", r.Body)
	}
}

// A worker joins with the configuration's key and converts a play: the
// hub, the worker's page and the key's counts say so, and the worker is
// changed, tested and, once gone, removed through the API.
func TestWorkerConvertsAPlay(t *testing.T) {
	path, encoded := adaptiveSample(t, 6)
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	pm := playback.NewManager(ffmpeg, t.TempDir(), playback.Capabilities{Encoder: "libx264"}, time.Minute, 2, slog.New(slog.DiscardHandler))
	t.Cleanup(pm.StopAll)
	srv := newWorkersServer(t, fictionalWorkersKey, "", func(d *Deps) {
		d.Playback = pm
		d.Activity = activity.New(d.Conn, d.Bus, nil, activity.Options{Sessions: pm})
	})
	pm.SetPlacer(srv.pool)
	file := adaptiveLibraryFile(t, srv.testEnv, path, encoded)

	const name = "Rack 1 GPU · den?"
	caps := playback.Detect(t.Context(), ffmpeg, "software", slog.New(slog.DiscardHandler))
	client := workers.NewClient(workers.ClientConfig{Server: srv.join.URL, Key: fictionalWorkersKey, Name: name, Version: "v3.3.0", Dir: t.TempDir(),
		FFmpeg: ffmpeg, Caps: caps, Max: 2, Log: slog.New(slog.DiscardHandler)})
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if err := client.Run(ctx); ctx.Err() == nil {
			t.Errorf("the worker stopped: %v", err)
		}
	}()
	stop := func() { cancel(); <-stopped }
	t.Cleanup(stop)

	worker := func() (w WorkerDetail) {
		t.Helper()
		if r := doJSON(t, srv.client, "GET", workerURL(srv.testEnv, name), "", &w); r.StatusCode != 200 {
			t.Fatalf("worker: %d %s", r.StatusCode, r.Body)
		}
		return w
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	waitFor("the worker did not join", func() bool {
		var w WorkerDetail
		return doJSON(t, srv.client, "GET", workerURL(srv.testEnv, name), "", &w).StatusCode == 200 && w.Joined
	})
	// It converts on its processor, which it does only once let.
	if w := worker(); w.State != "no_gpu" || !w.Software || w.Reason == "" || w.KeyID != 0 || w.KeyName != "Set in configuration" || w.Address == "" || w.Capabilities == nil {
		t.Fatalf("joined: %+v", w.Worker)
	}
	var w Worker
	if r := doJSON(t, srv.client, "PATCH", workerURL(srv.testEnv, name), `{"allowSoftware":true,"maxPlays":1}`, &w); r.StatusCode != 200 ||
		w.State != "ready" || w.Reason != "" || !w.AllowSoftware || w.MaxPlays != 1 || w.Limit != 1 || w.Automatic != 2 {
		t.Fatalf("let: %d %+v", r.StatusCode, w)
	}
	if r := doJSON(t, srv.client, "PUT", srv.URL+"/api/settings/worker-placement", `{"placement":"workers_only"}`, nil); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}

	var d playback.Decision
	if r := doJSON(t, srv.client, "POST", file, `{"playlist":"vod","profile":{"containers":["mp4"],"videoCodecs":["h264"],"audioCodecs":["aac"]}}`, &d); r.StatusCode != 200 || d.Mode != playback.ModeTranscode {
		t.Fatalf("play: %d %s", r.StatusCode, r.Body)
	}
	detail := worker()
	if detail.Used != 1 || len(detail.Plays) != 1 || detail.Plays[0].Stream.Mode != string(playback.ModeTranscode) || detail.Plays[0].User.Name != "admin" {
		t.Errorf("converting: %+v", detail)
	}
	var hub WorkersHub
	doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
	if len(hub.Workers) != 1 || hub.Workers[0].Used != 1 || hub.Server.Used != 0 || hub.Server.Converts ||
		len(hub.Keys) != 1 || hub.Keys[0].Workers != 1 || hub.Keys[0].Joined != 1 || hub.Keys[0].Plays != 1 || hub.Keys[0].Limit != 1 {
		t.Errorf("hub: %+v", hub)
	}
	// It has the file at the same path, so it reads it itself.
	waitFor("the worker never read the file", func() bool {
		f := worker().Folders
		return len(f) == 1 && f[0].Reads == "direct" && f[0].Why == ""
	})
	var live LiveActivity
	doJSON(t, srv.client, "GET", srv.URL+"/api/activity", "", &live)
	if len(live.Plays) != 1 || live.Plays[0].Transcode == nil || live.Plays[0].Transcode.Machine != name || live.Plays[0].Transcode.Reads != "direct" ||
		live.Transcoder.Sessions != 0 || live.Transcoder.ServerTakesPlays == nil || *live.Transcoder.ServerTakesPlays ||
		len(live.Transcoder.Workers) != 1 || live.Transcoder.Workers[0] != (WorkerLoad{Name: name, State: "ready", Encoder: caps.Encoder, HWAccel: caps.HWAccel, Limit: 1, Used: 1}) {
		t.Errorf("activity: %+v %+v", live.Transcoder, live.Plays)
	}
	// A member sees their own plays, and never which machine converts them.
	member, _ := securityTestUser(t, srv.testEnv, "member")
	var theirs LiveActivity
	doJSON(t, member, "GET", srv.URL+"/api/activity", "", &theirs)
	if theirs.Transcoder.Workers != nil || theirs.Transcoder.ServerTakesPlays != nil || len(theirs.Plays) != 0 {
		t.Errorf("a member's activity: %+v", theirs)
	}

	// Taking no new plays, it finishes this one.
	if r := doJSON(t, srv.client, "PATCH", workerURL(srv.testEnv, name), `{"paused":true}`, &w); r.StatusCode != 200 || w.State != "paused" || !w.Paused || w.Reason == "" {
		t.Errorf("paused: %d %+v", r.StatusCode, w)
	}
	// Testing on its processor can be over before the reply is written, so
	// the reply says testing or paused again; the workers package's own
	// tests hold the testing state itself.
	if r := doJSON(t, srv.client, "POST", workerURL(srv.testEnv, name, "/test"), "", &w); r.StatusCode != 200 || (w.State != "testing" && w.State != "paused") {
		t.Errorf("test: %d %+v", r.StatusCode, w)
	}
	waitFor("the worker never finished testing", func() bool { return worker().State == "paused" })
	r := doJSON(t, srv.client, "DELETE", workerURL(srv.testEnv, name), "", nil)
	if typ, _ := problemOf(r); r.StatusCode != http.StatusConflict || typ != workerJoinedType {
		t.Errorf("remove while joined: %d %s", r.StatusCode, r.Body)
	}

	// Gone, it is listed as not answering, can't be tested, and is removed.
	if r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/playback/"+d.SessionID, "", nil); r.StatusCode >= 300 {
		t.Errorf("stop the play: %d %s", r.StatusCode, r.Body)
	}
	stop()
	waitFor("the worker is still joined", func() bool { return !worker().Joined })
	if w := worker(); w.State != "not_answering" || w.Used != 0 || w.Address != "" || len(w.Plays) != 0 {
		t.Errorf("gone: %+v", w)
	}
	if r := doJSON(t, srv.client, "POST", workerURL(srv.testEnv, name, "/test"), "", nil); r.StatusCode != http.StatusConflict {
		t.Errorf("test gone: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "DELETE", workerURL(srv.testEnv, name), "", nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("remove: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "GET", workerURL(srv.testEnv, name), "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("after remove: %d", r.StatusCode)
	}
	if errors.Is(ctx.Err(), context.Canceled) && strings.Contains(srv.log.String(), fictionalWorkersKey) {
		t.Error("the key is in the log")
	}
}

// A server that never had a workers key reads nothing for the Transcoding
// page or Activity: with its database closed, both still answer.
func TestWorkersReadNothingWithoutAKey(t *testing.T) {
	t.Parallel()
	deps := noKeyDeps(t)
	hub, err := workersHub(t.Context(), deps)
	if err != nil || hub.HasKey || hub.Server.Name != "" || len(hub.Workers) != 0 || len(hub.Keys) != 0 {
		t.Fatalf("%+v %v", hub, err)
	}
	var live LiveActivity
	workersActivity(deps, &live)
	if live.Transcoder.Workers != nil || live.Transcoder.ServerTakesPlays != nil {
		t.Errorf("%+v", live.Transcoder)
	}
}

// noKeyDeps are a server's that never had a workers key, with its database
// closed.
func noKeyDeps(tb testing.TB) Deps {
	tb.Helper()
	conn, q := dbtest.Open(tb)
	keys, err := workers.NewKeyring(context.Background(), q, "")
	if err != nil {
		tb.Fatal(err)
	}
	pool, err := workers.NewServer(context.Background(), workers.Options{Keys: keys, Queries: q, Settings: settings.New(q), Version: "v3.3.0", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		tb.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		tb.Fatal(err)
	}
	return Deps{Version: "v3.3.0", Queries: q, Settings: settings.New(q), Workers: pool}
}

// What the Transcoding page and Activity cost a server that never had a
// workers key.
func BenchmarkWorkersWithoutAKey(b *testing.B) {
	deps := noKeyDeps(b)
	b.Run("hub", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := workersHub(context.Background(), deps); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("activity", func(b *testing.B) {
		b.ReportAllocs()
		live := LiveActivity{Plays: make([]activity.LivePlay, 4)}
		for b.Loop() {
			workersActivity(deps, &live)
		}
	})
}

// askToJoin has a machine called name ask to join the env's server, as
// the worker program does, and returns its request's ID, code and secret.
func askToJoin(t *testing.T, e *workersEnv, name string) (id, code, secret string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"name": name, "version": "v3.3.0", "install": "deb", "system": map[string]string{"os": "linux", "arch": "amd64"},
		"machineId": hex.EncodeToString(public[:16]), "publicKey": base64.RawURLEncoding.EncodeToString(public)})
	if body, err = workers.SignAsk(body, private); err != nil {
		t.Fatal(err)
	}
	var made struct{ ID, Code, Secret string }
	if r := doJSON(t, nil, http.MethodPost, e.join.URL+workers.Prefix+"/ask", string(body), &made); r.StatusCode != http.StatusOK {
		t.Fatalf("ask: %d %s", r.StatusCode, r.Body)
	}
	return made.ID, made.Code, made.Secret
}

// A request's ID, which an approval link carries, changes nothing by
// itself: the machine's routes take the request's secret or its key's
// signature as well, the admin's need an admin signed in, and approving
// needs the code typed besides. A grant made with it approves nothing.
func TestARequestIDAloneApprovesNothing(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, "", "", nil)
	id, _, _ := askToJoin(t, srv, "cellar")
	base := srv.URL + "/api/settings/workers/requests/" + id
	for _, c := range []struct{ method, url, body string }{
		{"POST", base + "/approve", `{}`},
		{"POST", base + "/grant", `{}`},
		{"DELETE", base + "/grant", ""},
		{"POST", base + "/turn-away", ""},
	} {
		if r := doJSON(t, nil, c.method, c.url, c.body, nil); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("signed out, %s %s: %d %s", c.method, c.url, r.StatusCode, r.Body)
		}
	}
	ask := srv.join.URL + workers.Prefix + "/ask/" + id
	for _, c := range []struct{ method, url, body string }{
		{"GET", ask, ""},
		{"DELETE", ask, ""},
		{"POST", ask + "/redeem", `{"grant":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","signature":""}`},
	} {
		if r := doJSON(t, nil, c.method, c.url, c.body, nil); r.StatusCode/100 != 4 {
			t.Errorf("without its secret or key, %s %s: %d %s", c.method, c.url, r.StatusCode, r.Body)
		}
	}
	if r := doJSON(t, srv.client, "POST", base+"/approve", `{}`, nil); r.StatusCode/100 != 4 {
		t.Errorf("approving with no code: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "POST", base+"/grant", `{}`, nil); r.StatusCode != http.StatusOK {
		t.Errorf("granting: %d %s", r.StatusCode, r.Body)
	}
	var hub WorkersHub
	doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
	if len(hub.Requests) != 1 || hub.Requests[0].ID != id || len(hub.Workers) != 0 {
		t.Errorf("after all that, requests %+v, workers %+v", hub.Requests, hub.Workers)
	}
}

// Machines asking to join are listed on the hub, approved
// (asking for the password away from home) or turned away; an approved
// worker is listed with a key of its own, which the hub's keys leave out,
// is renamed, and removing it revokes the key.
func TestWorkerRequests(t *testing.T) {
	t.Parallel()
	srv := newWorkersServer(t, "", "", remoteAdminDeps)
	// A new ask from an address replaces the one waiting from it, so each
	// machine here asks in turn.
	id, code, _ := askToJoin(t, srv, "cellar")

	var hub WorkersHub
	if r := doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub); r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	if len(hub.Requests) != 1 || hub.Requests[0].ID != id || hub.Requests[0].Install != "deb" ||
		hub.Requests[0].System.OS != "linux" || hub.Requests[0].Address == "" || hub.HasKey {
		t.Errorf("hub's requests: %+v", hub.Requests)
	}
	if strings.Contains(string(doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", nil).Body), code) {
		t.Error("the hub gives the code the machine shows: the admin types it")
	}
	if c := hub.Commands; c == nil || !strings.HasPrefix(c.Linux, "curl -fsSL https://downloads.watchmy.media/worker | sudo sh") ||
		!strings.HasSuffix(c.Docker, " ghcr.io/watchmymedia/watchmymedia:3.3.0 worker") || strings.Contains(c.Docker, "KEY") ||
		c.DockerGPU == nil || !strings.Contains(c.DockerGPU.NVIDIA, " --gpus all ") || c.Update == nil || c.Update.Deb != "sudo apt install watchmymedia-worker=3.3.0" {
		t.Errorf("commands: %+v", hub.Commands)
	}
	var list struct{ Requests []WorkerRequest }
	if r := doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers/requests", "", &list); r.StatusCode != 200 || len(list.Requests) != 1 {
		t.Errorf("requests: %d %s", r.StatusCode, r.Body)
	}
	// An approval link names the request by its ID, which the list gives
	// wherever the page is: no address says the page is on the machine
	// that asks. No route takes a code in its address, where the server's
	// request log, a proxy's and the browser's history would keep it.
	if r := doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers/requests", "", &list, remoteHTTPS...); r.StatusCode != 200 ||
		len(list.Requests) != 1 || list.Requests[0].ID != id || strings.Contains(string(r.Body), "sameAddress") {
		t.Errorf("requests, away: %d %s", r.StatusCode, r.Body)
	}
	for path, item := range srv.api.OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Get, item.Head, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil || !strings.Contains(path, "/workers") {
				continue
			}
			for _, param := range op.Parameters {
				if strings.Contains(strings.ToLower(param.Name), "code") {
					t.Errorf("%s takes a code in its address (%s)", op.OperationID, param.Name)
				}
			}
		}
	}

	// A grant, for the machine to finish its approval itself: asked for
	// with an empty JSON object, since an approval link names the request
	// alone; the password away from home, and nothing approved by it.
	grantURL := srv.URL + "/api/settings/workers/requests/" + id + "/grant"
	if r := doJSON(t, srv.client, "POST", grantURL, `{}`, nil, remoteHTTPS...); r.StatusCode != http.StatusForbidden {
		t.Errorf("granting away: %d %s", r.StatusCode, r.Body)
	} else if typ, _ := problemOf(r); typ != confirmPasswordType {
		t.Errorf("granting away: %s", r.Body)
	}
	// Only a JSON object, sent as JSON: never with no body or as a form
	// or text, which another site's page sends with no preflight, and no
	// longer with a code.
	var said []string // every body the routes answered, to look for grants in
	for _, c := range []struct{ what, body, contentType string }{
		{"with no body", "", ""},
		{"with no body, as JSON", "", "application/json"},
		{"as a form", "code=" + code, "application/x-www-form-urlencoded"},
		{"as text", "{}", "text/plain"},
		{"with no content type", "{}", ""},
		{"with a code", `{"code":"` + code + `"}`, "application/json"},
		{"with a list", `[]`, "application/json"},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, grantURL, strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		if c.contentType != "" {
			req.Header.Set("Content-Type", c.contentType)
		}
		res, err := srv.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		said = append(said, string(b))
		if res.StatusCode/100 != 4 {
			t.Errorf("granting %s: %d %s", c.what, res.StatusCode, b)
		}
	}
	changes, stop := srv.bus.Subscribe()
	defer stop()
	type grantReply struct {
		Grant     string
		ExpiresAt time.Time
	}
	var granted, replaced grantReply
	if r := doJSON(t, srv.client, "POST", grantURL, `{}`, &replaced); r.StatusCode != 200 || len(replaced.Grant) != 43 ||
		time.Until(replaced.ExpiresAt) > 2*time.Minute || time.Until(replaced.ExpiresAt) < time.Minute {
		t.Errorf("granting: %d %s", r.StatusCode, r.Body)
	}
	// One live grant a request: a second call replaces the first.
	if r := doJSON(t, srv.client, "POST", grantURL, `{}`, &granted); r.StatusCode != 200 || len(granted.Grant) != 43 || granted.Grant == replaced.Grant {
		t.Errorf("granting again: %d %s", r.StatusCode, r.Body)
	}
	grants := []string{replaced.Grant, granted.Grant}
	if r := doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers/requests", "", &list); len(list.Requests) != 1 || list.Requests[0].ID != id {
		t.Errorf("a grant approved the request: %s", r.Body)
	}

	// Taken back: with no password away from home, as it only takes
	// something away; 204 whether a grant was out or not, and the request
	// waits as it was. Admins' pages are told.
	if r := doJSON(t, srv.client, "DELETE", grantURL, "", nil, remoteHTTPS...); r.StatusCode != http.StatusNoContent {
		t.Errorf("cancelling the grant away: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "DELETE", grantURL, "", nil); r.StatusCode != http.StatusNoContent {
		t.Errorf("cancelling with no grant out: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "DELETE", srv.URL+"/api/settings/workers/requests/0123456789abcdef/grant", "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("cancelling for no request: %d %s", r.StatusCode, r.Body)
	} else {
		said = append(said, string(r.Body))
	}
	if r := doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers/requests", "", &list); len(list.Requests) != 1 || list.Requests[0].ID != id ||
		!list.Requests[0].ExpiresAt.Equal(hub.Requests[0].ExpiresAt) {
		t.Errorf("after the grant was cancelled: %s", r.Body)
	}
	var told int
	for len(changes) > 0 {
		e := <-changes
		b, _ := json.Marshal(e)
		said = append(said, string(b))
		if e.Type == workers.ChangedEvent {
			told++
		}
	}
	if told < 2 {
		t.Errorf("cancelling a grant told admins' pages %d times", told)
	}
	// A grant is in the reply that gives it and nowhere else: no event,
	// listing, refusal or log line.
	said = append(said, string(doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", nil).Body), srv.log.String())
	for _, g := range grants {
		for _, s := range said {
			if strings.Contains(s, g) {
				t.Errorf("a grant was given out again: %s", s)
			}
		}
	}
	if r := doJSON(t, srv.client, "POST", grantURL, `{}`, &granted); r.StatusCode != 200 {
		t.Errorf("granting after a cancel: %d %s", r.StatusCode, r.Body)
	}

	// Away from home, approving asks for the password; turning away doesn't.
	approve := srv.URL + "/api/settings/workers/requests/" + id + "/approve"
	typed := `{"code":"` + strings.ToLower(code) + `"}`
	if r := doJSON(t, srv.client, "POST", approve, typed, nil, remoteHTTPS...); r.StatusCode != http.StatusForbidden {
		t.Errorf("approving away: %d %s", r.StatusCode, r.Body)
	} else if typ, _ := problemOf(r); typ != confirmPasswordType {
		t.Errorf("approving away: %s", r.Body)
	}
	// The admin types the code the machine shows.
	wrong := "2222"
	if code == wrong {
		wrong = "3333"
	}
	if r := doJSON(t, srv.client, "POST", approve, `{"code":"`+wrong+`"}`, nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("approving with another code: %d %s", r.StatusCode, r.Body)
	} else if typ, _ := problemOf(r); typ != wrongCodeType {
		t.Errorf("approving with another code: %s", r.Body)
	}
	if r := doJSON(t, srv.client, "POST", approve, "", nil); r.StatusCode/100 != 4 {
		t.Errorf("approving with no code: %d %s", r.StatusCode, r.Body)
	}
	var approved WorkerDetail
	if r := doJSON(t, srv.client, "POST", approve, typed, &approved); r.StatusCode != 200 {
		t.Fatalf("approving: %d %s", r.StatusCode, r.Body)
	}
	if approved.Name != "cellar" || !approved.OwnKey || approved.Joined || approved.State != "not_answering" || approved.Install != "deb" ||
		approved.System == nil || approved.System.Arch != "amd64" || approved.KeyName != "cellar" || !strings.Contains(approved.Reason, "approved") ||
		approved.ApprovedBy != "admin" || approved.ApprovedAt == nil || time.Since(*approved.ApprovedAt) > time.Minute {
		t.Errorf("approved: %+v", approved)
	}
	if r := doJSON(t, srv.client, "POST", approve, typed, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("approved twice: %d", r.StatusCode)
	}
	// The request has gone: there is no grant to cancel, or to make.
	if r := doJSON(t, srv.client, "DELETE", grantURL, "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("cancelling the grant of a request approved: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "POST", grantURL, `{}`, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("granting for a request approved: %d %s", r.StatusCode, r.Body)
	}
	otherID, _, _ := askToJoin(t, srv, "garage")
	turnAway := srv.URL + "/api/settings/workers/requests/" + otherID + "/turn-away"
	if r := doJSON(t, srv.client, "POST", turnAway, "", nil, remoteHTTPS...); r.StatusCode != http.StatusNoContent {
		t.Errorf("turning away: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "POST", turnAway, "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("turned away twice: %d", r.StatusCode)
	}
	// Listed, and lifted with no password away from home, as turning away
	// asks none: the machine may ask again at once.
	doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
	if len(hub.TurnedAway) != 1 || hub.TurnedAway[0].ID != otherID || hub.TurnedAway[0].Name != "garage" || hub.TurnedAway[0].Machine.Arch != "amd64" ||
		hub.TurnedAway[0].Address == "" || time.Until(hub.TurnedAway[0].Until) < 23*time.Hour {
		t.Errorf("held: %+v", hub.TurnedAway)
	}
	lift := srv.URL + "/api/settings/workers/holds/" + otherID
	if r := doJSON(t, srv.client, "DELETE", lift, "", nil, remoteHTTPS...); r.StatusCode != http.StatusNoContent {
		t.Errorf("lifting away: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "DELETE", lift, "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("lifted twice: %d", r.StatusCode)
	}
	doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
	if len(hub.TurnedAway) != 0 {
		t.Errorf("held once lifted: %+v", hub.TurnedAway)
	}
	againID, _, _ := askToJoin(t, srv, "garage")
	if r := doJSON(t, srv.client, "POST", srv.URL+"/api/settings/workers/requests/"+againID+"/turn-away", "", nil); r.StatusCode != http.StatusNoContent {
		t.Errorf("turning away once more: %d %s", r.StatusCode, r.Body)
	}
	doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
	if !hub.HasKey || len(hub.Keys) != 0 || len(hub.Workers) != 1 || !hub.Workers[0].OwnKey || len(hub.Requests) != 0 {
		t.Errorf("hub once approved: keys %+v workers %+v requests %+v", hub.Keys, hub.Workers, hub.Requests)
	}

	// The code went to the machine and came back in the approve call
	// alone: the server's log never names it.
	if named := regexp.MustCompile(`(^|[^A-Za-z0-9])` + code + `([^A-Za-z0-9]|$)`); named.MatchString(srv.log.String()) {
		t.Errorf("the log names the code %s", code)
	}

	// Renamed.
	var renamed Worker
	if r := doJSON(t, srv.client, "PATCH", workerURL(srv.testEnv, "cellar"), `{"name":"Basement"}`, &renamed); r.StatusCode != 200 || renamed.Name != "Basement" || !renamed.OwnKey {
		t.Errorf("renaming: %d %s", r.StatusCode, r.Body)
	}
	if r := doJSON(t, srv.client, "GET", workerURL(srv.testEnv, "cellar"), "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("its old name: %d", r.StatusCode)
	}
	for _, bad := range []string{"requests", "..", "."} {
		if r := doJSON(t, srv.client, "PATCH", workerURL(srv.testEnv, "Basement"), `{"name":"`+bad+`"}`, nil); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%q, a name a worker can't have: %d %s", bad, r.StatusCode, r.Body)
		}
	}

	// Removed: its key no longer joins. It revokes a key, so away from
	// home it asks for the password.
	if r := doJSON(t, srv.client, "DELETE", workerURL(srv.testEnv, "Basement"), "", nil, remoteHTTPS...); r.StatusCode != http.StatusForbidden {
		t.Errorf("removing away: %d %s", r.StatusCode, r.Body)
	} else if typ, _ := problemOf(r); typ != confirmPasswordType {
		t.Errorf("removing away: %s", r.Body)
	}
	if r := doJSON(t, srv.client, "DELETE", workerURL(srv.testEnv, "Basement"), "", nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("removing: %d %s", r.StatusCode, r.Body)
	}
	doJSON(t, srv.client, "GET", srv.URL+"/api/settings/workers", "", &hub)
	if hub.HasKey || len(hub.Workers) != 0 {
		t.Errorf("hub once removed: %+v", hub)
	}
}
