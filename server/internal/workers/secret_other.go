//go:build !windows

package workers

// secureFile: a file's mode, 0600 as it is written, keeps it to the
// worker's own account here; a worker's app runs as that account.
func secureFile(string, bool) error { return nil }

// twoControlFiles: off Windows, the app that reads control.json runs as
// the worker's account, and one file says all.
const twoControlFiles = false
