//go:build !windows

package config

import (
	"os"
	"syscall"
	"testing"
)

// dupFD is a copy of f's descriptor, which f's Close leaves open.
func dupFD(t *testing.T, f *os.File) uintptr {
	t.Helper()
	fd, err := syscall.Dup(int(f.Fd())) //nolint:gosec // G115: a descriptor
	if err != nil {
		t.Fatal(err)
	}
	return uintptr(fd)
}
