//go:build !unix

package macupdate

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// Only a Mac installs this way; these let the rules be tested everywhere.

func openNoFollow(path string) (*os.File, error) { return os.Open(path) } //nolint:gosec // G304: tests' files

func createNew(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: tests' files
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func mapFile(path string, length int64) ([]byte, func(), error) {
	f, err := os.Open(path) //nolint:gosec // G304: tests' files
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, length+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(b)) != length {
		return nil, nil, fmt.Errorf("%d bytes, not %d", len(b), length)
	}
	return b, func() {}, nil
}

func syncDir(string) error { return nil }
