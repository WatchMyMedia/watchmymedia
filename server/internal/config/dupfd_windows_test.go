//go:build windows

package config

import (
	"os"
	"syscall"
	"testing"
)

// dupFD is a copy of f's handle, which f's Close leaves open.
func dupFD(t *testing.T, f *os.File) uintptr {
	t.Helper()
	p, err := syscall.GetCurrentProcess()
	if err != nil {
		t.Fatal(err)
	}
	var h syscall.Handle
	if err := syscall.DuplicateHandle(p, syscall.Handle(f.Fd()), p, &h, 0, false, syscall.DUPLICATE_SAME_ACCESS); err != nil {
		t.Fatal(err)
	}
	return uintptr(h)
}
