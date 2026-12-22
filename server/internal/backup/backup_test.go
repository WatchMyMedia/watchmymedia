package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/settings"
)

func TestWriteAndSave(t *testing.T) {
	dir := t.TempDir()
	conn, q := dbtest.Open(t)
	ctx := t.Context()
	if _, err := q.UpsertLibrary(ctx, db.UpsertLibraryParams{Type: "movie", Name: "M", Path: "/m"}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("port: 1\n"), 0o600)
	// A picture an admin chose and a downloaded subtitle can't be fetched
	// again, so both go in.
	for _, name := range []string{ArtworkDir + "/c-0123456789abcdef01234567.jpg", DownloadedSubtitlesDir + "/1/en.srt"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("kept"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for range 3 {
		if _, err := Save(ctx, conn, dir, "", 2); err != nil {
			t.Fatal(err)
		}
	}
	list := List(dir)
	if len(list) != 2 {
		t.Fatalf("kept %d backups, want 2", len(list))
	}
	f, _ := os.Open(filepath.Join(dir, "backups", list[0].Name))
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	names := map[string]int64{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names[h.Name] = h.Size
	}
	if names["watchmymedia.db"] == 0 || names["config.yaml"] != 8 ||
		names[ArtworkDir+"/c-0123456789abcdef01234567.jpg"] != 4 || names[DownloadedSubtitlesDir+"/1/en.srt"] != 4 {
		t.Errorf("archive members = %v", names)
	}
	// The snapshot is a usable database.
	tmp := filepath.Join(t.TempDir(), "restore.db")
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	gz2, _ := gzip.NewReader(f)
	tr = tar.NewReader(gz2)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if h.Name == "watchmymedia.db" {
			out, _ := os.Create(tmp)
			_, _ = io.CopyN(out, tr, h.Size)
			_ = out.Close()
		}
	}
	rconn, err := db.Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rconn.Close() }()
	libs, err := db.New(rconn).ListLibraries(ctx)
	if err != nil || len(libs) != 1 || libs[0].Name != "M" {
		t.Errorf("restored libraries = %+v %v", libs, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) > 8 {
		t.Errorf("temp dirs left behind: %v", entries)
	}
}

// The config file the server loaded is saved as config.yaml, wherever it is
// and whatever it is called, in place of one left in the data directory: the
// Linux packages keep theirs in /etc/watchmymedia.
func TestWriteSavesTheNamedConfigFile(t *testing.T) {
	dir := t.TempDir()
	conn, _ := dbtest.Open(t)
	loaded := filepath.Join(t.TempDir(), "server.yaml")
	if err := os.WriteFile(loaded, []byte("port: 27599\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ConfigName), []byte("port: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(configFile string) map[string]string {
		t.Helper()
		var buf bytes.Buffer
		if err := Write(t.Context(), conn, dir, configFile, &buf); err != nil {
			t.Fatal(err)
		}
		gz, err := gzip.NewReader(&buf)
		if err != nil {
			t.Fatal(err)
		}
		members := map[string]string{}
		for tr := tar.NewReader(gz); ; {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				return members
			}
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			members[h.Name] = string(body)
		}
	}
	if m := read(loaded); m[ConfigName] != "port: 27599\n" || len(m) != 2 {
		t.Errorf("with the loaded file named: %v", m)
	}
	if m := read(""); m[ConfigName] != "port: 1\n" {
		t.Errorf("with none named, the data directory's: %v", m)
	}
	if m := read(filepath.Join(t.TempDir(), "missing.yaml")); len(m) != 1 || m["watchmymedia.db"] == "" {
		t.Errorf("with a file that is not there: %v", m)
	}
}

// Only a config file outside the data directory has to be put back by hand
// after a restore.
func TestConfigElsewhere(t *testing.T) {
	data := filepath.Join(string(filepath.Separator), "var", "lib", "watchmymedia")
	etc := filepath.Join(string(filepath.Separator), "etc", "watchmymedia", "config.yaml")
	for _, tc := range []struct{ configFile, want string }{
		{"", ""},
		{filepath.Join(data, ConfigName), ""},
		{filepath.Join(data, ".", ConfigName), ""},
		{etc, etc},
		{filepath.Join(data, "server.yaml"), filepath.Join(data, "server.yaml")},
	} {
		if got := ConfigElsewhere(data, tc.configFile); got != tc.want {
			t.Errorf("ConfigElsewhere(%q) = %q, want %q", tc.configFile, got, tc.want)
		}
	}
}

// Archives hold password hashes and API keys: the folder and the files are
// the server's alone, and a folder made wider before is tightened.
func TestSaveIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permission bits")
	}
	dir := t.TempDir()
	conn, _ := dbtest.Open(t)
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o755); err != nil {
		t.Fatal(err)
	}
	path, err := Save(t.Context(), conn, dir, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s: mode %v, want %v", filepath.Base(p), got, want)
		}
	}
}

// Saving keeps the newest archives up to keep and deletes older ones,
// leaving other files in the folder alone.
func TestSavePrunes(t *testing.T) {
	dir := t.TempDir()
	conn, _ := dbtest.Open(t)
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	for i, name := range []string{prefix + "a.tar.gz", prefix + "b.tar.gz", prefix + "c.tar.gz", "notes.txt", prefix + "d.zip"} {
		p := filepath.Join(backups, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := old.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	path, err := Save(t.Context(), conn, dir, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range List(dir) {
		names = append(names, b.Name)
	}
	if want := []string{filepath.Base(path), prefix + "c.tar.gz"}; !slices.Equal(names, want) {
		t.Errorf("kept %v, want %v", names, want)
	}
	for _, other := range []string{"notes.txt", prefix + "d.zip"} {
		if _, err := os.Stat(filepath.Join(backups, other)); err != nil {
			t.Errorf("%s: %v", other, err)
		}
	}
}

// An archive holds no Plex grant and its database refers to none: the
// grant folder is left out, and the copy's connection has no credential
// reference and sync off, so a restore has to connect Plex again. The live
// database keeps its reference.
func TestArchiveHoldsNoPlexGrant(t *testing.T) {
	dir := t.TempDir()
	conn, q := dbtest.Open(t)
	ctx := t.Context()
	ref := "0123456789abcdef0123456789abcdef"
	if _, err := q.InsertPlexConnection(ctx, db.InsertPlexConnectionParams{MachineIdentifier: "fictional-machine", Origin: "http://192.0.2.10:32400",
		CredentialRef: &ref, OwnerPlexID: 701, HistoryCapability: "unknown"}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE plex_connections SET sync_enabled = 1"); err != nil {
		t.Fatal(err)
	}
	const secret = "synthetic-device-seed-and-client"
	grants := filepath.Join(dir, "plex-credentials")
	if err := os.MkdirAll(grants, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(grants, ref+".json"), []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := Save(ctx, conn, dir, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	restored := filepath.Join(t.TempDir(), "restore.db")
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(h.Name, "plex-credentials") || bytes.Contains(data, []byte(secret)) || bytes.Contains(data, []byte(ref)) {
			t.Errorf("archive member %s holds the grant or its reference", h.Name)
		}
		if h.Name == "watchmymedia.db" {
			if err := os.WriteFile(restored, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	rconn, err := db.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rconn.Close() }()
	got, err := db.New(rconn).GetPlexConnectionByMachine(ctx, "fictional-machine")
	if err != nil || got.CredentialRef != nil || got.SyncEnabled != 0 || got.Problem != "restored_from_backup" {
		t.Fatalf("restored connection = %+v %v", got, err)
	}
	live, _ := q.GetPlexConnectionByMachine(ctx, "fictional-machine")
	if live.CredentialRef == nil || *live.CredentialRef != ref || live.SyncEnabled != 1 || live.Problem != "" {
		t.Fatalf("the live connection changed: %+v", live)
	}
}

// An archive keeps no signed-in session and no media token key: with both,
// its holder could sign media and cast tokens for every live session. Nor
// does it keep the Web Push key or browsers' subscriptions, with which its
// holder could send to those browsers. The accounts and their password
// hashes stay, so people can sign in again after a restore, and the live
// database keeps its sessions, keys and subscriptions.
func TestArchiveHoldsNoSessionsOrMediaKey(t *testing.T) {
	dir := t.TempDir()
	conn, q := dbtest.Open(t)
	ctx := t.Context()
	a := auth.New(q, time.Hour, false)
	if _, err := a.CreateUser(ctx, "Robin", "fictional-pass", true); err != nil {
		t.Fatal(err)
	}
	var tokens []string
	for _, c := range []auth.Client{{UserAgent: "browser"}, {Kind: auth.KindDevice, DeviceKey: "fictional-device", Name: "Living room"}} {
		_, grant, err := a.Login(ctx, auth.Credentials{Name: "Robin", Password: "fictional-pass"}, c)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, grant.Token)
	}
	key := auth.NewMediaKey()
	store := settings.New(q)
	if err := store.Set(ctx, settings.KeyMediaTokenKey, key); err != nil {
		t.Fatal(err)
	}
	pushKey := "fictional-web-push-key-0123456789abcdef"
	if err := store.Set(ctx, settings.KeyWebPushKey, pushKey); err != nil {
		t.Fatal(err)
	}
	// An ordinary setting stays in: a restored server keeps its address.
	if err := store.Set(ctx, settings.KeyOutsideAddress, "https://tv.example.net"); err != nil {
		t.Fatal(err)
	}
	browserSession := sha256.Sum256([]byte(tokens[0]))
	endpoint, p256dh, pushAuth := "https://push.example.test/fictional-endpoint-4f1c", "fictional-p256dh-9a7e", "fictional-auth-3b2d"
	if _, err := conn.ExecContext(ctx, `INSERT INTO push_subscriptions (public_id, user_id, session_hash, endpoint, p256dh, auth, label, after_arrival, created_at)
		SELECT 'sub1', id, ?, ?, ?, ?, 'Laptop', 0, '2026-12-01T00:00:00.000Z' FROM users WHERE name = 'Robin'`,
		hex.EncodeToString(browserSession[:]), endpoint, p256dh, pushAuth); err != nil {
		t.Fatal(err)
	}
	// A restore key the device sign-in enrolled.
	deviceSession := sha256.Sum256([]byte(tokens[1]))
	restoreKey := "fictional-restore-public-key-7c5e"
	if _, err := conn.ExecContext(ctx, `INSERT INTO restore_keys (id, user_id, credential_id, public_key, algorithm, origin, rp_id)
		SELECT 1, id, X'0102030405', ?, -7, 'android:apk-key-hash:fictional', 'fictional-server' FROM users WHERE name = 'Robin'`, restoreKey); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO restore_key_sessions (key_id, session_hash) VALUES (1, ?)`, hex.EncodeToString(deviceSession[:])); err != nil {
		t.Fatal(err)
	}

	path, err := Save(ctx, conn, dir, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	restored := filepath.Join(t.TempDir(), "restore.db")
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		// Not even in the file's free pages.
		secrets := []string{key, pushKey, endpoint, p256dh, pushAuth, restoreKey}
		for _, tok := range tokens {
			sum := sha256.Sum256([]byte(tok))
			secrets = append(secrets, hex.EncodeToString(sum[:]))
		}
		for _, s := range secrets {
			if bytes.Contains(data, []byte(s)) {
				t.Errorf("archive member %s holds %s…", h.Name, s[:8])
			}
		}
		if h.Name == "watchmymedia.db" {
			if err := os.WriteFile(restored, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	rconn, err := db.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rconn.Close() }()
	if got := settings.New(db.New(rconn)).OutsideAddress(ctx); got != "https://tv.example.net" {
		t.Errorf("the restored outside address = %q", got)
	}
	var sessions, keys, subscriptions, restoreKeys, users int
	if err := rconn.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM sessions), (SELECT count(*) FROM settings WHERE key IN (?, ?)),
		(SELECT count(*) FROM push_subscriptions), (SELECT count(*) FROM restore_keys) + (SELECT count(*) FROM restore_key_sessions),
		(SELECT count(*) FROM users WHERE name = 'Robin' AND password_hash <> '')`,
		settings.KeyMediaTokenKey, settings.KeyWebPushKey).Scan(&sessions, &keys, &subscriptions, &restoreKeys, &users); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || keys != 0 || subscriptions != 0 || restoreKeys != 0 || users != 1 {
		t.Errorf("archive has %d sessions, %d keys, %d push subscriptions, %d restore key rows, %d of the account; want 0, 0, 0, 0, 1",
			sessions, keys, subscriptions, restoreKeys, users)
	}
	for _, tok := range tokens {
		if _, err := a.Authenticate(ctx, tok); err != nil {
			t.Errorf("the live session was signed out: %v", err)
		}
	}
	if live, _ := store.Get(ctx, settings.KeyMediaTokenKey, ""); live != key {
		t.Error("the live media token key changed")
	}
	if live, _ := store.Get(ctx, settings.KeyWebPushKey, ""); live != pushKey {
		t.Error("the live Web Push key changed")
	}
	var live int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM push_subscriptions`).Scan(&live); err != nil || live != 1 {
		t.Errorf("the live subscriptions: %d, %v", live, err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM restore_key_sessions`).Scan(&live); err != nil || live != 1 {
		t.Errorf("the live restore key: %d, %v", live, err)
	}
}
