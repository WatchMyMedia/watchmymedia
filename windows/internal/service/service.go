// Package service runs the bundled server as a Windows service: installed
// under a virtual account of its own (NT SERVICE\WatchMyMedia), with its data
// in %ProgramData%\WatchMyMedia, read access granted folder by folder, and
// started, stopped and removed through the Service Control Manager.
//
// This is a development prototype, driven by the tray app's -service flag:
// the installer and the tray's menu don't offer it yet.
package service

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

const (
	// Name is the service's name. Its virtual account's SID is derived from
	// it, so grants made to the account outlive removing and reinstalling the
	// service.
	Name    = "WatchMyMedia"
	Account = `NT SERVICE\` + Name
	// dbFile marks a data folder that already holds a server.
	dbFile = "watchmymedia.db"
)

// Options are the -service flag's inputs.
type Options struct {
	Server      string // watchmymedia-server.exe, beside the tray app
	DataDir     string // the service's data folder; default %ProgramData%\WatchMyMedia
	Port        int
	MigrateFrom string // a per-user data folder to copy in on install
	Path        string // the folder -service grant gives read access to
	Out         io.Writer
}

// DefaultDataDir is the machine's data folder for the service.
func DefaultDataDir() (string, error) {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		return "", errors.New("windows did not provide ProgramData")
	}
	return filepath.Join(pd, Name), nil
}

// Environment is what the service's process gets on top of the machine's
// environment: the same variables the tray app gives a server it starts.
func Environment(dataDir, bin string, port int) []string {
	return []string{
		"WATCHMYMEDIA_DATA_DIR=" + dataDir,
		"WATCHMYMEDIA_PORT=" + strconv.Itoa(port),
		"WATCHMYMEDIA_FFMPEG_PATH=" + filepath.Join(bin, "ffmpeg.exe"),
		"WATCHMYMEDIA_FFPROBE_PATH=" + filepath.Join(bin, "ffprobe.exe"),
		"WATCHMYMEDIA_INSTALL=windows-app",
	}
}

// skipped are what a per-user data folder holds that belongs to that
// install, not to the server: its playback scratch space, logs, the tray's
// own port and first-run markers.
var skipped = map[string]bool{"transcode": true, "Logs": true, "processes": true, "tray-port": true, "setup-opened": true}

// Migrate copies a per-user server's data into the service's folder, which
// must not hold a server of its own: two databases are never merged, and an
// earlier service install's data is never overwritten. The source is left as
// it was, so going back to the per-user app loses nothing. Its server must
// be stopped first.
func Migrate(from, to string) error {
	if _, err := os.Stat(filepath.Join(from, dbFile)); err != nil {
		return fmt.Errorf("no server data in %s: %w", from, err)
	}
	if _, err := os.Stat(filepath.Join(to, dbFile)); err == nil {
		return fmt.Errorf("%s already holds a server's data: choose which to keep before switching", to)
	}
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skipped[rel] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(p, dst)
	})
}

// copyFile writes a new file, so it takes the destination folder's
// permissions rather than the per-user folder's.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
