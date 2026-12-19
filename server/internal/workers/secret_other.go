//go:build !windows

package workers

import "os"

// createFile makes path new, 0600 from the start: the worker's own
// account only, which its app runs as.
func createFile(path string, _ bool) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: the worker's own folder
}

// MakeFolder makes the worker's folder, dir, the worker's own account's
// alone.
func MakeFolder(dir string) error {
	return os.MkdirAll(dir, 0o700)
}

// twoControlFiles: off Windows, the app that reads control.json runs as
// the worker's account, and one file says all.
const twoControlFiles = false

// replaceFile renames tmp over path.
func replaceFile(tmp, path string) error {
	return os.Rename(tmp, path) //nolint:gosec // G703: one of the run's own names (fileLimit)
}
