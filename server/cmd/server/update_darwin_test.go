package main

import "testing"

// worker-update installs only the version update.json names, either of
// them stamped as a release build is (v3.3.1) or bare, and nothing when it
// names none.
func TestWorkerUpdateTakesOnlyTheNamedVersion(t *testing.T) {
	for _, tc := range []struct {
		named, asked string
		ok           bool
	}{
		{"3.3.1", "3.3.1", true},
		{"3.3.1", "v3.3.1", true},
		{"v3.3.1", "3.3.1", true},
		{"v3.3.1", "v3.3.1", true},
		{"3.3.1", "3.3.2", false},
		{"3.3.1", "vv3.3.1", false},
		{"", "", false},
		{"", "3.3.1", false},
	} {
		if got := namesUpdate(tc.named, tc.asked); got != tc.ok {
			t.Errorf("update.json names %q, asked for %q: %v", tc.named, tc.asked, got)
		}
	}
}
