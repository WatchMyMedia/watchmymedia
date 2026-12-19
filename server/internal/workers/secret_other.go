//go:build !windows

package workers

import "os"

// createFile makes path new, 0600 from the start: the worker's own
// account only, which its app runs as.
func createFile(path string, _ bool) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: the worker's own folder
}

// twoControlFiles: off Windows, the app that reads control.json runs as
// the worker's account, and one file says all.
const twoControlFiles = false
