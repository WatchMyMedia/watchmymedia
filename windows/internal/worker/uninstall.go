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

// LeaveOnUninstall has the server dir's worker joined forget this PC, as
// WatchMyMedia is uninstalled (LeaveNow), then forgets the key and the
// server whatever its answer: uninstalled, the PC keeps no key to come
// back with. The machine's id stays (Forget). A server that wasn't told,
// because it didn't answer or the program couldn't run, still lists the
// PC, which log says.
func LeaveOnUninstall(ctx context.Context, exe, dir, install string, keys KeyStore, log io.Writer) error {
	if _, err := os.Stat(filepath.Join(dir, FollowedFile)); err != nil {
		return nil // never told a server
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
