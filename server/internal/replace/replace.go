// Package replace replaces a file whole, by renaming a finished one over
// it, where a reader may have it open: a run's playlist a worker sends,
// which a session claims to read, and the files a worker writes for its
// app.
package replace

import (
	"os"
	"time"
)

// File renames tmp over path. Elsewhere that is os.Rename. Windows refuses
// a rename over a file that is open, or being renamed away, at that moment
// (ERROR_ACCESS_DENIED, ERROR_SHARING_VIOLATION). The readers here read the
// whole file and close it at once, or rename it away first, so a refusal
// is tried again, waiting a little longer each time, for about a third of
// a second in all. A refusal after that, or any other error, is returned,
// and tmp is left for the caller to remove.
func File(tmp, path string) error {
	return rename(tmp, path, time.Sleep)
}

// SyncFolder writes a folder's names to the disk, so that a file renamed
// into it is still there after a power cut. Where a folder can't be written
// out this way, as on Windows, it does nothing.
func SyncFolder(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// tries is how many times File renames before it gives up; the waits
// between start at firstWait and double up to lastWait.
const (
	tries     = 8
	firstWait = 5 * time.Millisecond
	lastWait  = 100 * time.Millisecond
)
