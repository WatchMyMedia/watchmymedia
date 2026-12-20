package worker

import (
	"os"
	"time"
)

// fresh: path is there, and was written at another time than since (any
// time, when since is zero). A program writes its control file anew each
// time it starts.
func fresh(path string, since time.Time) bool {
	fi, err := os.Stat(path)
	return err == nil && (since.IsZero() || !fi.ModTime().Equal(since))
}

// written is when path was last written, or zero.
func written(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// retryWait is the longest the app waits before it tries a program that
// doesn't answer again, when nothing it watches has told it to sooner.
const retryWait = time.Minute
