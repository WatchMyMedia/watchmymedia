package replace

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func rename(tmp, path string, wait func(time.Duration)) error {
	pause := firstWait
	for i := 1; ; i++ {
		err := os.Rename(tmp, path) //nolint:gosec // G703: the caller's own file
		if err == nil || i == tries || !refused(err) {
			return err
		}
		wait(pause)
		pause = min(2*pause, lastWait)
	}
}

// refused is Windows saying that another handle has path open, or is
// renaming it, now.
func refused(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
