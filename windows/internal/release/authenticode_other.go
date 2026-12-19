//go:build !windows

package release

import "errors"

// Authenticode checks a file's Authenticode signature, which only Windows
// can.
func Authenticode(string) error { return errors.New("only Windows checks an installer's signature") }

// FileVersion reads a file's version resource, which only Windows can.
func FileVersion(string) (string, error) {
	return "", errors.New("only Windows reads an installer's version")
}
