//go:build unix && !darwin

package macupdate

// clearACL: only a Mac's folders carry access lists the installer clears.
func clearACL(string) error { return nil }
