//go:build !windows

package shares

import (
	"errors"
	"os"
)

// Only a Windows service keeps sign-ins; elsewhere none are made.
var errNotWindows = errors.New("share sign-ins are for a Windows service")

type systemConnector struct{}

func (systemConnector) connect(string, string, Secret) error { return errNotWindows }
func (systemConnector) cancel(string) error                  { return nil }

type systemSealer struct{}

func (systemSealer) seal([]byte) ([]byte, error) { return nil, errNotWindows }
func (systemSealer) open([]byte) ([]byte, error) { return nil, errNotWindows }

func securePath(path string, dir bool) error {
	if dir {
		//nolint:gosec // G302: a folder, which needs its x bit; 0700 is its owner alone.
		return os.Chmod(path, 0o700)
	}
	return os.Chmod(path, 0o600)
}

// MappedDrive is always false: only Windows has drive letters.
func MappedDrive(string) bool { return false }
