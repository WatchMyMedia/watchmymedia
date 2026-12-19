// Package files writes files whole: a reader finds the old one or the new
// one, never half of either.
package files

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// Replace writes b to path through a file made new beside it, then
// renamed over path. A file left at the new file's name, by a write cut
// short or by someone else, is removed and never written into: what is
// written never takes a file someone else made, with their permissions or
// a link to another file.
func Replace(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// rename retries a moment while a reader holds the old file open, which
// Windows refuses a rename over.
func rename(from, to string) error {
	var err error
	for i := 0; i < 10; i++ {
		if err = os.Rename(from, to); err == nil || !errors.Is(err, fs.ErrPermission) {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}
