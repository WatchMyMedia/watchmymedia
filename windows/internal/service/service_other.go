//go:build !windows

package service

import "errors"

// Run is Windows only; the package's portable parts are tested everywhere.
func Run(string, Options) error { return errors.New("the service is Windows only") }
