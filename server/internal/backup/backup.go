// Package backup writes and prunes archives of the data directory: a
// consistent copy of the SQLite database, the config file, and the subtitles
// downloaded from online providers (each cost a download from the day's
// quota). Artwork and converted subtitles are left out since they can be
// made again, as is the database's cache of intro and credits fingerprints,
// and so are the server's kept log and the Plex connection's grants
// (plexsync.CredentialsDir): a restored server connects Plex again. The AI
// keys (keystore.Dir), the server's and each person's own, are left out
// too: after a restore each is added again by whoever it belongs to. So are
// a Windows service's sign-ins for network shares (shares.Dir), sealed for
// the service's account: after a restore an admin enters them again. Nor do
// archives keep signed-in sessions or the media token key: after a restore
// everyone signs in again.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"watchmymedia/server/internal/settings"

	_ "modernc.org/sqlite" // the "sqlite" driver, for scrubbing the copy
)

const prefix = "watchmymedia-backup-"

// DownloadedSubtitlesDir is where online subtitles are kept, under the data
// directory, and their folder in an archive.
const DownloadedSubtitlesDir = "subtitles-downloaded"

// ArtworkDir is where the pictures admins chose are kept, under the data
// directory.
const ArtworkDir = "artwork"

// ConfigName is the config file's name in an archive, and in the data
// directory when the server reads it from there.
const ConfigName = "config.yaml"

// ConfigElsewhere is configFile when the server reads its config file from
// somewhere other than the data directory, and "" when it does not: a
// restore unpacks into the data directory, so the archive's copy then has
// to be put back there by hand.
func ConfigElsewhere(dataDir, configFile string) string {
	if configFile == "" || filepath.Clean(configFile) == filepath.Join(dataDir, ConfigName) {
		return ""
	}
	return configFile
}

// Write streams a .tar.gz of the database and config to w. configFile is
// the config file the server loaded (config.Config.File), saved as
// config.yaml whatever it is called and wherever it is: the Linux packages
// keep it in /etc/watchmymedia. Empty means config.yaml
// in the data directory.
func Write(ctx context.Context, conn *sql.DB, dataDir, configFile string, w io.Writer) error {
	tmp, err := os.MkdirTemp(dataDir, ".backup-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	copied := filepath.Join(tmp, "copy.db")
	// VACUUM INTO produces a consistent copy without stopping writers.
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", copied); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	snapshot := filepath.Join(tmp, "watchmymedia.db")
	if err := scrub(ctx, copied, snapshot); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	if err := addFile(tw, snapshot, "watchmymedia.db"); err != nil {
		return err
	}
	if configFile == "" {
		configFile = filepath.Join(dataDir, ConfigName)
	}
	if exists(configFile) {
		if err := addFile(tw, configFile, ConfigName); err != nil {
			return err
		}
	}
	// What cannot be fetched again: downloaded subtitles, and the pictures
	// admins chose in place of TMDB's.
	for _, name := range []string{DownloadedSubtitlesDir, ArtworkDir} {
		err = filepath.WalkDir(filepath.Join(dataDir, name), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(dataDir, path)
			if err != nil {
				return err
			}
			return addFile(tw, path, filepath.ToSlash(rel))
		})
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// scrubbed is what the archive's copy of the database must not keep. Only
// the copy changes, never the live database.
//
//   - The Plex grants stay out of the archive, so the copy must not refer to
//     them or have sync on: restoring it leaves the connection waiting for a
//     new sign-in.
//   - The AI keys stay out of the archive too, so the copy keeps no record
//     of them: not where a person's key is from, its model or its last four
//     characters. The switches, each person's access, the limit and the
//     counts stay.
//   - Signed-in sessions and the media token key. Media, cast and offline
//     tokens are signed with the key over the SHA-256 of a session's token,
//     which is exactly what sessions.token_hash holds, so an archive with
//     both would let its holder make tokens for every live session (device
//     sessions last a year, and a cast token renews itself while its
//     session lives). Without them a restored server makes a new key when it
//     starts, and everyone signs in again with their password; the password
//     hashes stay so they can.
//   - Browsers' Web Push subscriptions and the server's Web Push key. A
//     subscription's address and keys are what let anyone with the key
//     send to that browser, and each ends with its sign-in, which the copy
//     no longer has (the copy is changed without foreign keys on, so they
//     are deleted here, not by the sessions'). A restored server makes a
//     new key, and people turn notifications on again in each browser.
//   - Restore keys. Each ends with the device sign-ins that held it, which
//     the copy no longer has; without them a restored server would still
//     let a phone holding one sign in. The apps enrol their keys again
//     once people have signed in.
//   - The log's key, and detailed logging, which it goes with: both are for
//     the hour somebody is watching.
var scrubbed = []string{
	`UPDATE plex_connections SET credential_ref = NULL, sync_enabled = 0, problem = 'restored_from_backup'`,
	`DELETE FROM ai_keys`,
	`DELETE FROM push_subscriptions`,
	`DELETE FROM restore_key_sessions`,
	`DELETE FROM restore_keys`,
	`DELETE FROM sessions`,
	`DELETE FROM log_key`,
	`DELETE FROM settings WHERE key IN ('` + settings.KeyMediaTokenKey + `', '` + settings.KeyWebPushKey + `', '` + settings.KeyDetailedLog + `')`,
}

// cached is what the archive's copy of the database leaves out because a
// restored server does without it:
//
//   - The intro and credits fingerprints, which take up most of the
//     database (about 64 KB an episode, 2 GB for 30,000 episodes) and would
//     be most of every archive. The intros and credits found stay; a file's
//     fingerprints are made again (about a second of CPU an episode) only
//     when its season needs them, as when an episode is added.
//   - The server's kept log, up to 30 MB of what went on in the days before
//     the archive, with what was found in it. A play's own lines stay, as
//     its page in Activity shows them.
var cached = []string{
	`DELETE FROM audio_fingerprints`,
	`DELETE FROM log_lines`,
	`DELETE FROM log_found`,
	`DELETE FROM log_runs`,
}

// scrub takes what scrubbed and cached name out of the copy of the
// database at copied, and writes the result, compacted, to snapshot.
func scrub(ctx context.Context, copied, snapshot string) error {
	conn, err := sql.Open("sqlite", copied)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	conn.SetMaxOpenConns(1)
	// Nothing secret: the pages need no overwriting, and compacting the
	// copy leaves them behind.
	for _, stmt := range cached {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	// Deleted rows otherwise stay readable in the file's free pages, which
	// compacting leaves behind too; this is so they are never in a file.
	if _, err := conn.ExecContext(ctx, "PRAGMA secure_delete = ON"); err != nil {
		return err
	}
	for _, stmt := range scrubbed {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	// A new file with only the pages in use: deleting rows alone leaves the
	// file as large as before.
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", snapshot); err != nil {
		return err
	}
	return conn.Close()
}

// Save writes an archive into <dataDir>/backups and prunes older ones
// beyond keep. It returns the archive path. configFile is as for Write.
//
// An archive holds password hashes, the *arr API keys and webhook tokens,
// the OpenSubtitles password and the other keys saved in Settings (though
// not sessions, the media token key or the Web Push key and subscriptions,
// which scrub removes), so the folder
// is the server's alone (0700, tightened if it was made wider) and so is
// each archive (0600).
func Save(ctx context.Context, conn *sql.DB, dataDir, configFile string, keep int) (string, error) {
	dir := filepath.Join(dataDir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	//nolint:gosec // G302: a folder, which needs its x bit; 0700 is its owner alone.
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	name := prefix + strings.ReplaceAll(time.Now().UTC().Format("20060102-150405.000"), ".", "-") + ".tar.gz"
	path := filepath.Join(dir, name)
	for i := 1; exists(path); i++ {
		path = filepath.Join(dir, strings.TrimSuffix(name, ".tar.gz")+fmt.Sprintf("-%d.tar.gz", i))
	}
	f, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	if err := f.Chmod(0o600); err != nil { // a leftover from before was made wider
		_ = f.Close()
		return "", err
	}
	if err := Write(ctx, conn, dataDir, configFile, f); err != nil {
		_ = f.Close()
		_ = os.Remove(path + ".tmp")
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return "", err
	}
	if keep > 0 {
		prune(dir, keep)
	}
	return path, nil
}

// List returns existing archives, newest first.
func List(dataDir string) []Info {
	entries, _ := os.ReadDir(filepath.Join(dataDir, "backups"))
	var out []Info
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || !strings.HasSuffix(e.Name(), ".tar.gz") {
			continue
		}
		if st, err := e.Info(); err == nil {
			out = append(out, Info{Name: e.Name(), Size: st.Size(), ModTime: st.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	return out
}

type Info struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

func prune(dir string, keep int) {
	list := List(filepath.Dir(dir))
	for i := keep; i < len(list); i++ {
		_ = os.Remove(filepath.Join(dir, list[i].Name))
	}
}

// RunNightly saves a backup shortly after start and then once a day.
func RunNightly(ctx context.Context, conn *sql.DB, dataDir, configFile string, keep func() int, log *slog.Logger) {
	first := time.After(5 * time.Minute)
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-ticker.C:
		}
		k := keep()
		if k <= 0 {
			continue
		}
		if path, err := Save(ctx, conn, dataDir, configFile, k); err != nil {
			log.Error("nightly backup failed", "err", err)
		} else {
			log.Info("backup written", "path", path)
		}
	}
}

func addFile(tw *tar.Writer, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: st.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
