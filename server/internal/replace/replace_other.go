//go:build !windows

package replace

import (
	"os"
	"time"
)

// rename is os.Rename, which replaces a file others have open.
func rename(tmp, path string, _ func(time.Duration)) error {
	return os.Rename(tmp, path) //nolint:gosec // G703: the caller's own file
}
