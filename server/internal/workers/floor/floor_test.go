package floor

import "testing"

// A release's version is three numbers and perhaps a pre-release, none of
// them with a leading zero, bare; Reached adds the floor.
func TestRelease(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"3.3.0", "0.1.0", "0.0.0", "10.0.0", "3.10.20", "3.4.0-beta.1", "3.4.0-alpha.0", "3.3.0-rc.10"} {
		if !Release(v) {
			t.Errorf("%q isn't a release's version", v)
		}
	}
	for _, v := range []string{"03.3.0", "3.03.0", "3.3.00", "00.1.0", "3.3.0-beta.01", "3.3.0-rc.00",
		"v3.3.0", "3.3", "3.3.0.0", "3.3.0+build", " 3.3.0", "3.3.0 ", "3.3.0-beta", "3.3.0-gamma.1", "3.3.0-beta.1.2", "", "-1.0.0"} {
		if Release(v) {
			t.Errorf("%q is a release's version", v)
		}
	}
	for v, want := range map[string]bool{"3.3.0": true, "3.3.0-beta.1": true, "3.3.1": true, "4.0.0": true, "3.2.9": false,
		"0.1.0": false, "03.3.0": false, "3.03.0": false, "3.3.00": false, "03.4.0": false, "3.4.0-beta.01": false} {
		if Reached(v) != want {
			t.Errorf("Reached(%q) = %v", v, !want)
		}
	}
}
