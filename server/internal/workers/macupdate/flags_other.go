//go:build unix && !darwin

package macupdate

// clearFlags does nothing off macOS: the installer runs there alone, and
// its tests elsewhere have no file flags.
func clearFlags(string) {}
