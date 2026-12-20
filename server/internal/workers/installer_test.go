package workers

import "testing"

// What the Mac app's installer reads: the version update.json names, and
// nothing while automatic updates are off.
func TestUpdateTo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := NewClient(ClientConfig{Name: "attic", Version: "3.3.0", Install: InstallMacApp, Dir: dir, Caps: nvenc})
	if v := UpdateTo(dir); v != "" {
		t.Errorf("before any: %q", v)
	}
	signed(c, "3.3.1")
	if v := UpdateTo(dir); v != "3.3.1" {
		t.Errorf("once told: %q", v)
	}
	saveAutoUpdate(dir, false, testLog)
	if v := UpdateTo(dir); v != "" {
		t.Errorf("with automatic updates off: %q", v)
	}
}
