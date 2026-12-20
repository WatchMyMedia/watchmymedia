package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// LibraryFile is a server's library in its data folder: what an uninstall
// keeps unless asked.
const LibraryFile = "watchmymedia.db"

// Uninstalled is what uninstalling WatchMyMedia does for the worker of
// an account whose data is in dataDir: LeaveOnUninstall, logging to the
// worker's log when it opens, then ClearWithoutLibrary. Each step is done
// whatever the others did, and their errors are said together.
func Uninstalled(ctx context.Context, exe, dataDir, install string, keys KeyStore) error {
	dir := filepath.Join(dataDir, "Worker")
	var errs []error
	var log io.Writer = io.Discard
	var f *os.File
	if _, err := os.Stat(filepath.Join(dir, FollowedFile)); err == nil {
		logs := filepath.Join(dir, "Logs")
		f, err = os.OpenFile(filepath.Join(logs, "worker.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrNotExist) {
			if err = os.MkdirAll(logs, 0o700); err == nil {
				f, err = os.OpenFile(filepath.Join(logs, "worker.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			}
		}
		if err == nil {
			log = f
		}
		errs = append(errs, err)
	}
	errs = append(errs, LeaveOnUninstall(ctx, exe, dir, install, keys, log))
	if f != nil {
		errs = append(errs, f.Close()) // Windows removes no folder with a file open in it
	}
	return errors.Join(append(errs, ClearWithoutLibrary(dataDir))...)
}

// LeaveOnUninstall has the server dir's worker joined forget this PC, as
// WatchMyMedia is uninstalled (LeaveNow), then forgets the key and the
// server whatever its answer: uninstalled, the PC keeps no key to come
// back with, even one kept without a server. The machine's id stays
// (Forget). A server that wasn't told, because it didn't answer or the
// program couldn't run, still lists the PC, which log says.
func LeaveOnUninstall(ctx context.Context, exe, dir, install string, keys KeyStore, log io.Writer) error {
	if _, err := os.Stat(filepath.Join(dir, FollowedFile)); err != nil {
		return Forget(dir, keys) // never told a server: no one to tell
	}
	key, err := keys.Load()
	offline := false
	if err == nil {
		offline, err = LeaveNow(ctx, exe, dir, install, key, log)
	}
	switch {
	case err != nil:
		fmt.Fprintf(log, "WatchMyMedia couldn't tell its server it was uninstalled (%v); remove this PC on the server's Transcoding page.\n", err)
	case offline:
		fmt.Fprintln(log, "WatchMyMedia was uninstalled without telling its server, which didn't answer; remove this PC on the server's Transcoding page.")
	}
	return Forget(dir, keys)
}

// ClearWithoutLibrary removes what the app keeps in dataDir for a worker,
// as WatchMyMedia is uninstalled from an account with no library there:
// the worker's folder (its logs and the machine's id) and the role setup
// chose, then dataDir itself once nothing else is in it. An account with
// a library, which an uninstall keeps unless asked, keeps everything.
func ClearWithoutLibrary(dataDir string) error {
	if _, err := os.Stat(filepath.Join(dataDir, LibraryFile)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err := os.RemoveAll(filepath.Join(dataDir, "Worker"))
	if e := os.Remove(filepath.Join(dataDir, RoleFile)); e != nil && !errors.Is(e, os.ErrNotExist) {
		err = errors.Join(err, e)
	}
	if left, e := os.ReadDir(dataDir); e == nil && len(left) == 0 {
		err = errors.Join(err, os.Remove(dataDir))
	}
	return err
}
