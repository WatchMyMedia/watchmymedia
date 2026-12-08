//go:build !linux && !darwin

package stallreset

import (
	"errors"
	"syscall"
)

var errUnsupported = errors.New("stallreset: this platform's kernel doesn't say what has moved")

type kernelInfo struct{}

// read is unsupported here, so Start watches nothing. Windows has
// SIO_TCP_INFO, which could be used the same way.
func read(syscall.RawConn) (sample, error) { return sample{}, errUnsupported }

func (kernelInfo) attrs() []any { return nil }
