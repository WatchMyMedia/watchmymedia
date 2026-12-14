//go:build !windows

package main

import "errors"

// isService is false off Windows: launchd and systemd run the server as a
// plain process.
func isService() (bool, error) { return false, nil }

func runService() error { return errors.New("not a Windows service") }

// portHeldByOther is false off Windows, where a listen fails on a port
// another program has.
func portHeldByOther(int) bool { return false }
